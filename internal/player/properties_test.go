package player

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"mygo-music/internal/music"
)

func TestPropertyPlayNextPreservesOrderInvariants(t *testing.T) {
	rng := rand.New(rand.NewPCG(0x91a7, 0x04))
	for trial := range 100 {
		n := 1 + rng.IntN(20)
		queue := make([]music.Track, n)
		order := make([]int, n)
		for i := range n {
			queue[i] = music.Track{ID: fmt.Sprintf("t-%d-%d", trial, i), Name: fmt.Sprintf("Song %d", i)}
			order[i] = i
		}
		// Randomize play order (simulating shuffle mode).
		if rng.IntN(2) == 0 {
			rng.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
		}
		at := rng.IntN(n)
		p := &Player{queue: queue, order: order, at: at}
		currentID := p.queue[p.order[p.at]].ID

		inserts := 1 + rng.IntN(5)
		for k := range inserts {
			nextTrack := music.Track{ID: fmt.Sprintf("next-%d-%d", trial, k), Name: "Next"}
			p.PlayNext([]music.Track{nextTrack})

			if len(p.queue) != len(p.order) {
				t.Fatalf("trial %d insert %d: queue len %d != order len %d", trial, k, len(p.queue), len(p.order))
			}
			// p.order must always be a valid permutation of 0..len(p.queue)-1.
			seen := make([]bool, len(p.queue))
			for pos, idx := range p.order {
				if idx < 0 || idx >= len(p.queue) || seen[idx] {
					t.Fatalf("trial %d insert %d: invalid permutation at pos %d -> %d (%v)", trial, k, pos, idx, p.order)
				}
				seen[idx] = true
			}
			// Current track remains untouched at p.at.
			if got := p.queue[p.order[p.at]].ID; got != currentID {
				t.Fatalf("trial %d insert %d: current track changed from %q to %q", trial, k, currentID, got)
			}
			// Inserted track is always immediately next at p.at+1.
			if got := p.queue[p.order[p.at+1]].ID; got != nextTrack.ID {
				t.Fatalf("trial %d insert %d: next track is %q, want %q", trial, k, got, nextTrack.ID)
			}
		}
	}
}

func TestPropertyScrobbleCountsOnlyPlayedSamplesWithoutDuplicates(t *testing.T) {
	rng := rand.New(rand.NewPCG(0x5c20, 0x05))
	for trial := range 40 {
		s := listeningSource{heard: make(chan time.Duration, 4)}
		p := &Player{
			track:  &music.Track{ID: fmt.Sprintf("tr-%d", trial), Source: "s"},
			Source: func(string) music.Source { return s },
		}
		w := &watched{stream: listeningStream{}, now: time.Now}
		p.watch = w

		var expectedSamples int
		steps := 1 + rng.IntN(6)
		for range steps {
			frames := 48000 * (1 + rng.IntN(5)) // 1..5s of stereo float32 (2 samples/frame)
			buf := make([]float32, frames*2)
			n, _ := w.Read(buf)
			expectedSamples += n
			// Random seek must never add to listened duration.
			w.SetPosition(int64(rng.IntN(48000 * 300)))
		}

		p.scrobble()
		want := time.Duration(expectedSamples/2) * time.Second / 48000
		select {
		case got := <-s.heard:
			if got != want {
				t.Fatalf("trial %d: listened %v, want %v", trial, got, want)
			}
		case <-time.After(time.Second):
			t.Fatalf("trial %d: missing scrobble report", trial)
		}

		// Calling scrobble again with no new audio read must never duplicate the submission.
		p.scrobble()
		select {
		case dup := <-s.heard:
			t.Fatalf("trial %d: duplicate scrobble reported (%v)", trial, dup)
		default:
		}
	}
}
