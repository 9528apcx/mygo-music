package lastfm

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPropertyShouldScrobbleMonotonicityAndBounds(t *testing.T) {
	rng := rand.New(rand.NewPCG(0x1af7, 0x01))
	for trial := range 250 {
		trackSec := rng.IntN(900) // 0..899s (includes 0 unknown and <30s short tracks)
		elapsedSec := rng.IntN(900)
		trackLen := time.Duration(trackSec) * time.Second
		elapsed := time.Duration(elapsedSec) * time.Second
		got := ShouldScrobble(trackLen, elapsed)

		var want bool
		switch {
		case trackLen == 0:
			want = elapsed >= 30*time.Second
		case trackLen < 30*time.Second:
			want = false
		default:
			threshold := min(trackLen/2, 4*time.Minute)
			want = elapsed >= threshold
		}
		if got != want {
			t.Fatalf("trial %d: ShouldScrobble(%v, %v) = %v, want %v", trial, trackLen, elapsed, got, want)
		}

		// Monotonicity in elapsed time: listening longer can never flip true back to false.
		if got {
			longer := elapsed + time.Duration(1+rng.IntN(120))*time.Second
			if !ShouldScrobble(trackLen, longer) {
				t.Fatalf("trial %d: monotonicity violated for trackLen=%v elapsed=%v -> %v", trial, trackLen, elapsed, longer)
			}
		}
	}
}

func TestPropertySignInvariants(t *testing.T) {
	rng := rand.New(rand.NewPCG(0x5194, 0x02))
	keys := []string{"method", "api_key", "sk", "artist", "track", "album", "timestamp"}
	for trial := range 100 {
		secret := fmt.Sprintf("sec-%d-%x", trial, rng.Uint32())
		base := map[string]string{}
		for _, k := range keys {
			if rng.IntN(3) != 0 {
				base[k] = fmt.Sprintf("val-%d-%s", rng.IntN(1000), k)
			}
		}
		sigBase := Sign(base, secret)
		if len(sigBase) != 32 {
			t.Fatalf("trial %d: invalid md5 hex length %d", trial, len(sigBase))
		}
		for _, ch := range sigBase {
			if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
				t.Fatalf("trial %d: non-hex char %q in signature %q", trial, ch, sigBase)
			}
		}

		// Adding format/callback must never change the signature.
		withIgnored := map[string]string{"format": "json", "callback": "cb"}
		for k, v := range base {
			withIgnored[k] = v
		}
		if sigIgnored := Sign(withIgnored, secret); sigIgnored != sigBase {
			t.Fatalf("trial %d: ignored params altered signature: %q vs %q", trial, sigIgnored, sigBase)
		}

		// Changing secret must change signature.
		if sigOther := Sign(base, secret+"-diff"); sigOther == sigBase {
			t.Fatalf("trial %d: distinct secrets produced identical signature", trial)
		}
	}
}

func TestPropertyQueuePersistenceAndErrorRedaction(t *testing.T) {
	rng := rand.New(rand.NewPCG(0x90e0, 0x03))
	for trial := range 25 {
		path := filepath.Join(t.TempDir(), fmt.Sprintf("q-%d.json", trial))
		q := NewQueue(path, &Client{})
		n := 1 + rng.IntN(40)
		for i := range n {
			q.Enqueue(Track{
				Artist:      fmt.Sprintf("Artist-%d", i),
				Title:       fmt.Sprintf("Track-%d", rng.IntN(1000)),
				Album:       fmt.Sprintf("Album-%d", i),
				DurationSec: 60 + rng.IntN(300),
				Timestamp:   int64(1790000000 + i),
			})
		}
		if q.Len() != n {
			t.Fatalf("trial %d: len=%d, want %d", trial, q.Len(), n)
		}
		reloaded := NewQueue(path, &Client{})
		if reloaded.Len() != n {
			t.Fatalf("trial %d: reloaded len=%d, want %d", trial, reloaded.Len(), n)
		}
	}

	// Transport errors must never leak the raw api_key in the error string.
	for trial := range 15 {
		apiKey := fmt.Sprintf("SECRET_KEY_%d_%x", trial, rng.Uint32())
		client := &Client{
			Endpoint: "http://127.0.0.1:1/2.0/",
			HTTP:     &http.Client{Timeout: 50 * time.Millisecond},
		}
		_, err := client.TagAlbums(context.Background(), apiKey, "shoegaze")
		if err == nil {
			t.Fatalf("trial %d: expected transport error", trial)
		}
		if strings.Contains(err.Error(), apiKey) {
			t.Fatalf("trial %d: error leaked api_key %q: %v", trial, apiKey, err)
		}
	}
}
