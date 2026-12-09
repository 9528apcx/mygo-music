package lastfm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestSignDeterministicAndExcludesFormat(t *testing.T) {
	sig1 := Sign(map[string]string{
		"method":  "auth.getToken",
		"api_key": "key123",
		"format":  "json",
	}, "secret456")
	sig2 := Sign(map[string]string{
		"api_key":  "key123",
		"method":   "auth.getToken",
		"callback": "cb",
	}, "secret456")
	if sig1 != sig2 {
		t.Fatalf("signatures differ: %q vs %q", sig1, sig2)
	}
	if len(sig1) != 32 {
		t.Fatalf("expected 32-char md5 hex, got %q", sig1)
	}
}

func TestShouldScrobbleRules(t *testing.T) {
	cases := []struct {
		name     string
		trackLen time.Duration
		elapsed  time.Duration
		want     bool
	}{
		{"too short track", 25 * time.Second, 25 * time.Second, false},
		{"30s track half listened", 30 * time.Second, 15 * time.Second, true},
		{"3m track under half", 3 * time.Minute, 89 * time.Second, false},
		{"3m track half listened", 3 * time.Minute, 90 * time.Second, true},
		{"10m track 4m listened", 10 * time.Minute, 4 * time.Minute, true},
		{"10m track 3m59s listened", 10 * time.Minute, 3*time.Minute + 59*time.Second, false},
		{"unknown length 30s", 0, 30 * time.Second, true},
		{"unknown length 29s", 0, 29 * time.Second, false},
	}
	for _, tc := range cases {
		if got := ShouldScrobble(tc.trackLen, tc.elapsed); got != tc.want {
			t.Errorf("%s: ShouldScrobble(%v, %v) = %v, want %v", tc.name, tc.trackLen, tc.elapsed, got, tc.want)
		}
	}
}

func TestTagAlbumsUsesOnlyThePublicAPIKey(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != http.MethodGet || q.Get("api_key") != "test-key" ||
			q.Get("method") != "tag.getTopAlbums" || q.Get("tag") != "shoegaze" ||
			q.Has("sk") || q.Has("api_sig") {
			t.Errorf("unexpected chart request: %s %v", r.Method, q)
		}
		io.WriteString(w, `{"albums":{"album":[{"name":"Loveless","artist":{"name":"my bloody valentine"},"image":[{"#text":"https://lastfm.freetls.fastly.net/i/u/test.png"}]}]}}`)
	}))
	defer server.Close()
	client := &Client{Endpoint: server.URL, HTTP: server.Client()}
	albums, err := client.TagAlbums(context.Background(), "test-key", "shoegaze")
	if err != nil || len(albums) != 1 || albums[0].Title != "Loveless" ||
		albums[0].Artist != "my bloody valentine" || albums[0].ImageURL == "" {
		t.Fatalf("TagAlbums returned %+v, %v", albums, err)
	}
}

func TestAuthAndNowPlayingFlow(t *testing.T) {
	var seenNowPlaying bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		method := r.FormValue("method")
		// Verify signature on every request.
		params := map[string]string{}
		for k, vals := range r.Form {
			if k == "api_sig" || k == "format" {
				continue
			}
			params[k] = vals[0]
		}
		if got, want := r.FormValue("api_sig"), Sign(params, "shh"); got != want {
			t.Fatalf("method %s: bad api_sig %q, want %q", method, got, want)
		}
		w.Header().Set("Content-Type", "application/json")
		switch method {
		case "auth.getToken":
			json.NewEncoder(w).Encode(map[string]string{"token": "tok-1"})
		case "auth.getSession":
			if r.FormValue("token") != "tok-1" {
				t.Fatalf("unexpected token %q", r.FormValue("token"))
			}
			json.NewEncoder(w).Encode(map[string]any{
				"session": map[string]string{"name": "Glllam", "key": "sk-abc"},
			})
		case "track.updateNowPlaying":
			if r.FormValue("sk") != "sk-abc" || r.FormValue("artist") != "Kanye West" || r.FormValue("track") != "Runaway" || r.FormValue("album") != "MBDTF" {
				t.Fatalf("unexpected now playing form: %v", r.Form)
			}
			seenNowPlaying = true
			json.NewEncoder(w).Encode(map[string]any{"nowplaying": map[string]any{}})
		default:
			t.Fatalf("unexpected method %q", method)
		}
	}))
	defer srv.Close()

	client := &Client{Endpoint: srv.URL, HTTP: srv.Client()}
	creds := Credentials{APIKey: "ak", SharedSecret: "shh"}
	tok, err := client.GetToken(context.Background(), creds)
	if err != nil || tok != "tok-1" {
		t.Fatalf("GetToken = %q, %v", tok, err)
	}
	sess, err := client.GetSession(context.Background(), creds, tok)
	if err != nil || sess.Name != "Glllam" || sess.Key != "sk-abc" {
		t.Fatalf("GetSession = %+v, %v", sess, err)
	}
	creds.SessionKey = sess.Key
	if err := client.UpdateNowPlaying(context.Background(), creds, Track{
		Artist: "Kanye West", Title: "Runaway", Album: "MBDTF", DurationSec: 547,
	}); err != nil {
		t.Fatalf("UpdateNowPlaying: %v", err)
	}
	if !seenNowPlaying {
		t.Fatal("NowPlaying endpoint was not called")
	}
}

func TestQueuePersistsAndRetriesTransientFailure(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if r.FormValue("method") != "track.scrobble" {
			t.Fatalf("unexpected method %q", r.FormValue("method"))
		}
		w.Header().Set("Content-Type", "application/json")
		if attempts.Add(1) == 1 {
			json.NewEncoder(w).Encode(map[string]any{"error": ErrCodeTemporarilyUnavailable, "message": "try again"})
			return
		}
		if r.FormValue("artist[0]") != "Miles Davis" || r.FormValue("track[0]") != "So What" || r.FormValue("album[0]") != "Kind of Blue" {
			t.Fatalf("unexpected batch payload: %v", r.Form)
		}
		json.NewEncoder(w).Encode(map[string]any{"scrobbles": map[string]any{}})
	}))
	defer srv.Close()

	qPath := filepath.Join(t.TempDir(), "lastfm-queue.json")
	client := &Client{Endpoint: srv.URL, HTTP: srv.Client()}
	creds := Credentials{APIKey: "ak", SharedSecret: "shh", SessionKey: "sk-1"}

	q := NewQueue(qPath, client)
	q.Enqueue(Track{Artist: "Miles Davis", Title: "So What", Album: "Kind of Blue", DurationSec: 562, Timestamp: 1795700000})

	sent, err := q.Flush(context.Background(), creds)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || !apiErr.Retryable() || sent != 0 {
		t.Fatalf("first flush: sent=%d err=%v", sent, err)
	}

	// Reload from disk to verify offline persistence.
	reloaded := NewQueue(qPath, client)
	if reloaded.Len() != 1 {
		t.Fatalf("reloaded queue len = %d, want 1", reloaded.Len())
	}
	sent, err = reloaded.Flush(context.Background(), creds)
	if err != nil || sent != 1 || reloaded.Len() != 0 {
		t.Fatalf("second flush: sent=%d len=%d err=%v", sent, reloaded.Len(), err)
	}
}
