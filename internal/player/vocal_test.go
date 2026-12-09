package player

import (
	"testing"
	"time"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// A new row can refine a native timestamp without mutating the source or changing neighboring rows.
func TestVocalRowRefinesNativeTimes(t *testing.T) {
	lines := []lyrics.Line{{At: time.Second, Text: "one", Timed: true, Words: []lyrics.Word{{Text: "one", Start: time.Second, End: 2 * time.Second}}}, {At: 3 * time.Second}}
	got := applyVocalRow(lines, vocalRow{Index: 0, Times: [][2]int64{{850, 1800}}})
	if got == nil || got[0].At != 850*time.Millisecond || got[0].Words[0].Start != got[0].At || lines[0].Words[0].Start != time.Second {
		t.Fatal(got)
	}
	for _, times := range [][][2]int64{nil, {{3000, 4000}}, {{850, 800}}, {{-1, 800}}} {
		if applyVocalRow(lines, vocalRow{Index: 0, Times: times}) != nil {
			t.Fatalf("accepted invalid times %v", times)
		}
	}
}

// A repeat play restores calibrated timing without opening the recording, even without Python.
func TestCachedVocalLookupNeedsNoModels(t *testing.T) {
	t.Setenv("PATH", "")
	dir := t.TempDir()
	track := music.Track{ID: "song", Source: "test", Duration: 4000}
	base := lyrics.Build("[00:01.00]Hello world", "")
	calibrated := applyVocalRow(base, vocalRow{0, [][2]int64{{950, 1200}, {1430, 1900}}})
	path := timingCachePath(dir, track, nil, base)
	saveTimings(path, base, calibrated)
	if path == timingCachePath(dir, track, nil, lyrics.Build("[00:01.00]Other words", "")) {
		t.Fatal("different lyrics shared a cache file")
	}
	posts := make(chan func(), 1)
	p := Player{AlignLyrics: true, LyricCacheDir: dir, track: &track, stream: listeningStream{}, lyrics: base, sourceLyrics: base, lyricsLoaded: true, post: func(f func()) { posts <- f }}
	p.maybeAlignLyrics(p.gen)
	defer p.CancelLyricAlignment()
	select {
	case f := <-posts:
		f()
	case <-time.After(time.Second):
		t.Fatal("timing cache not restored")
	}
	if !p.lyrics[0].Timed || p.lyrics[0].Words[1].Start != 1430*time.Millisecond || base[0].Timed {
		t.Fatal(p.lyrics)
	}
}

// The position crosses the estimated word at the measured attack. Silence, broadband
// noise, missing audio around a seek and precise timestamps retain their original timing.
func TestEstimatedWordFollowsBufferedAttack(t *testing.T) {
	s := newSpectrum(51200)
	lines := lyrics.Build("[00:02.00]hello", "")
	for i := 90; i < 110; i++ {
		s.ring[i].chunk = int64(i)
		if i >= 97 {
			for b := 8; b < 18; b++ {
				s.ring[i].bands[b] = 0.8
			}
		}
	}
	at := 1950 * time.Millisecond
	if got := s.lyricPosition(lines, at, 0); got != lines[0].At {
		t.Fatalf("crossed word at %v, want %v", got, lines[0].At)
	}
	prev := time.Duration(0)
	for pos := at - 200*time.Millisecond; pos < at+250*time.Millisecond; pos += time.Millisecond {
		next := s.lyricPosition(lines, pos, 0)
		if next < prev {
			t.Fatalf("clock reversed at %v", pos)
		}
		prev = next
	}
	lines[0].Timed = true
	if got := s.lyricPosition(lines, at, 0); got != at {
		t.Fatal("changed authored timing")
	}
	lines[0].Timed = false
	s.ring[99].chunk = -1
	if got := s.lyricPosition(lines, at, 0); got != at {
		t.Fatal("used incomplete window")
	}
	s.ring[99].chunk = 99
	for i := 97; i < 110; i++ {
		for b := range Bands {
			s.ring[i].bands[b] = 0.8
		}
	}
	if got := s.lyricPosition(lines, at, 0); got != at {
		t.Fatal("followed broadband onset")
	}
}

func BenchmarkEstimatedLyricPosition(b *testing.B) {
	s := newSpectrum(51200)
	lines := lyrics.Build("[00:02.00]hello world", "")
	for i := 90; i < 110; i++ {
		s.ring[i].chunk = int64(i)
		if i >= 97 {
			for j := 8; j < 18; j++ {
				s.ring[i].bands[j] = 0.8
			}
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		s.lyricPosition(lines, 1950*time.Millisecond, 0)
	}
}
