package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lastfm"
	"mygo-music/internal/music"
)

func TestLastFMAuthAndScrobbleFlow(t *testing.T) {
	var sessionPolls atomic.Int32
	var nowPlayingGot, scrobbleGot atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.FormValue("method") {
		case "auth.getToken":
			json.NewEncoder(w).Encode(map[string]string{"token": "tok-xyz"})
		case "auth.getSession":
			if sessionPolls.Add(1) == 1 {
				json.NewEncoder(w).Encode(map[string]any{"error": lastfm.ErrCodeTokenNotAuthorized, "message": "not yet"})
				return
			}
			json.NewEncoder(w).Encode(map[string]any{
				"session": map[string]string{"name": "Glllam", "key": "sk-live"},
			})
		case "track.updateNowPlaying":
			if r.FormValue("artist") == "Kanye West, Ye" && r.FormValue("track") == "OUT OF MY MIND" && r.FormValue("album") == "OUT OF MY MIND" {
				nowPlayingGot.Store(true)
			}
			json.NewEncoder(w).Encode(map[string]any{"nowplaying": map[string]any{}})
		case "track.scrobble":
			if r.FormValue("artist[0]") == "Kanye West, Ye" && r.FormValue("track[0]") == "OUT OF MY MIND" {
				scrobbleGot.Store(true)
			}
			json.NewEncoder(w).Encode(map[string]any{"scrobbles": map[string]any{}})
		default:
			t.Fatalf("unexpected method %q", r.FormValue("method"))
		}
	}))
	defer srv.Close()

	var openedURL string
	prevOpen := openExternalURL
	prevPoll := lastfmPollInterval
	openExternalURL = func(u string) error { openedURL = u; return nil }
	lastfmPollInterval = 10 * time.Millisecond
	defer func() {
		openExternalURL = prevOpen
		lastfmPollInterval = prevPoll
	}()

	a := newTestApp()
	ch := make(chan func(), 32)
	a.postFn = func(fn func()) { ch <- fn }
	a.settings.LastFMAPIKey = "api-1"
	a.settings.LastFMSharedSecret = "sec-1"
	a.lastfm.client = &lastfm.Client{Endpoint: srv.URL, HTTP: srv.Client()}
	a.lastfm.queue = lastfm.NewQueue("", a.lastfm.client)

	a.settingsPage.Set("lastfm")
	tt := ui.NewTester(a.settingsView, 820, 560)
	tt.Frame()
	if err := tt.Click("Sign In"); err != nil {
		t.Fatal(err)
	}
	runPost(t, ch)
	if !strings.Contains(openedURL, "token=tok-xyz") {
		t.Fatalf("openedURL = %q, want token=tok-xyz", openedURL)
	}
	if a.settings.LastFMUser != "Glllam" || a.settings.LastFMSessionKey != "sk-live" || !a.settings.LastFMEnabled {
		t.Fatalf("auth did not persist session: user=%q key=%q enabled=%v", a.settings.LastFMUser, a.settings.LastFMSessionKey, a.settings.LastFMEnabled)
	}

	// Podcasts must be ignored.
	a.lastfmScrobble(music.Track{
		Name: "Ep 1", ShowID: "show:1", Duration: 180_000,
		Artists: []music.Artist{{Name: "Host"}},
	}, time.Now(), 120*time.Second)
	if a.lastfm.queue.Len() != 0 {
		t.Fatal("podcast episode was queued for Last.fm")
	}

	// Normal song triggers Now Playing and Scrobble.
	track := music.Track{
		ID:       "1",
		Name:     "OUT OF MY MIND",
		Artists:  []music.Artist{{Name: "Kanye West"}, {Name: "Ye"}},
		Album:    music.Album{Name: "OUT OF MY MIND"},
		Duration: 200_000,
	}
	a.lastfmNowPlaying(track)
	a.lastfmScrobble(track, time.Now().Add(-2*time.Minute), 120*time.Second)
	runPost(t, ch)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && (!nowPlayingGot.Load() || !scrobbleGot.Load()) {
		time.Sleep(10 * time.Millisecond)
	}
	if !nowPlayingGot.Load() || !scrobbleGot.Load() {
		t.Fatalf("nowPlaying=%v scrobble=%v", nowPlayingGot.Load(), scrobbleGot.Load())
	}
}

func TestLastFMInitThenOpenSettingsPreservesCredentials(t *testing.T) {
	a := newTestApp()
	a.settings.LastFMAPIKey = "saved-api-key"
	a.settings.LastFMSharedSecret = "saved-shared-secret"
	a.settings.LastFMUser = "Glllam"
	a.settings.LastFMSessionKey = "sk-existing"
	a.settings.LastFMEnabled = true

	// Simulate real app startup: initLastFM runs before settings are ever opened.
	a.initLastFM()

	a.settingsPage.Set("lastfm")
	tt := ui.NewTester(a.settingsView, 820, 560)
	tt.Frame()

	if got := a.lastfm.apiKeyBuf.Peek(); got != "saved-api-key" {
		t.Fatalf("apiKeyBuf = %q, want %q", got, "saved-api-key")
	}
	if got := a.lastfm.secretBuf.Peek(); got != "saved-shared-secret" {
		t.Fatalf("secretBuf = %q, want %q", got, "saved-shared-secret")
	}

	// Simulating focus leave must not wipe saved credentials.
	a.commitLastFMInputs()
	if a.settings.LastFMAPIKey != "saved-api-key" || a.settings.LastFMSharedSecret != "saved-shared-secret" {
		t.Fatalf("commitLastFMInputs clobbered credentials: key=%q secret=%q", a.settings.LastFMAPIKey, a.settings.LastFMSharedSecret)
	}

	// Unsaved in-progress edits survive subsequent ensureLastFMInputs calls.
	a.lastfm.apiKeyBuf.Set("edited-key")
	a.ensureLastFMInputs()
	if got := a.lastfm.apiKeyBuf.Peek(); got != "edited-key" {
		t.Fatalf("ensureLastFMInputs overwrote in-progress edit: got %q, want %q", got, "edited-key")
	}
}

func TestLastFMCredentialVisibilityToggle(t *testing.T) {
	a := newTestApp()
	a.settings.LastFMAPIKey = "demo-api-key-12345678"
	a.settings.LastFMSharedSecret = "demo-shared-secret-87654321"
	a.settings.LastFMUser = "Glllam"
	a.settings.LastFMSessionKey = "sk-existing"
	a.settings.LastFMEnabled = true
	a.initLastFM()

	a.settingsPage.Set("lastfm")
	tt := ui.NewTester(a.settingsView, 820, 560)
	tt.Frame()

	// Both fields start masked: toggle buttons offer "Show ..." and neither
	// plaintext credential appears in rendered text.
	if _, ok := tt.Find("Show API Key"); !ok {
		t.Fatal("missing Show API Key toggle")
	}
	if _, ok := tt.Find("Show Shared Secret"); !ok {
		t.Fatal("missing Show Shared Secret toggle")
	}
	if dir := os.Getenv("MM_FRAMES"); dir != "" {
		saveFrame(t, dir, "lastfm-masked.png", tt.Image())
	}

	// Clicking API Key eye opens only API Key; Shared Secret stays masked.
	if err := tt.Click("Show API Key"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if dir := os.Getenv("MM_FRAMES"); dir != "" {
		saveFrame(t, dir, "lastfm-revealed.png", tt.Image())
	}
	if _, ok := tt.Find("Hide API Key"); !ok {
		t.Fatal("API Key toggle did not switch to Hide API Key")
	}
	if _, ok := tt.Find("Show Shared Secret"); !ok {
		t.Fatal("Shared Secret toggle should remain Show Shared Secret")
	}

	// Clicking Shared Secret eye opens it too; clicking API Key eye closes it back.
	if err := tt.Click("Show Shared Secret"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Hide API Key"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("Show API Key"); !ok {
		t.Fatal("API Key toggle did not switch back to Show API Key")
	}
	if _, ok := tt.Find("Hide Shared Secret"); !ok {
		t.Fatal("Shared Secret toggle did not switch to Hide Shared Secret")
	}
	if a.settings.LastFMAPIKey != "demo-api-key-12345678" || a.settings.LastFMSharedSecret != "demo-shared-secret-87654321" {
		t.Fatal("toggling visibility altered saved credentials")
	}
}
