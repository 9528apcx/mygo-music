package player

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// Prefer published word times for NetEase tracks with line-only lyrics.
func (p *Player) upgradeLyrics(gen int, t music.Track, base []lyrics.Line) {
	if len(base) == 0 || t.ShowID != "" {
		return
	}
	if t.Source == "netease-cloud-music" && p.LyricCacheDir != "" && !lyrics.HasTimedWords(base) {
		ncmID := strings.TrimSpace(t.ID)
		snapshot := slices.Clone(base)
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			ttmlLines, err := lyrics.FetchAMLL(ctx, nil, ncmID, p.LyricCacheDir)
			if err == nil && len(ttmlLines) > 0 && lyrics.HasTimedWords(ttmlLines) {
				lyrics.MergeTranslations(ttmlLines, snapshot)
				p.post(func() {
					if gen == p.gen {
						requested := p.vocalActive
						p.CancelLyricAlignment()
						p.vocalActive = requested
						p.lyrics = ttmlLines
						p.sourceLyrics = ttmlLines
						p.maybeAlignLyrics(gen)
						p.stateChanged()
					}
				})
				return
			}
			// Keep source timing estimates when no published word timing is available.
			p.post(func() {
				if gen == p.gen {
					p.maybeAlignLyrics(gen)
				}
			})
		}()
		return
	}
	p.maybeAlignLyrics(gen)
}

// CancelLyricAlignment stops the active decoder and inference worker on track change or exit.
func (p *Player) CancelLyricAlignment() {
	p.vocalActive = false
	if p.alignCancel != nil {
		p.alignCancel()
		p.alignCancel = nil
	}
}

// AnalyzeVocals starts model inference only for the current song, on explicit request.
func (p *Player) AnalyzeVocals() {
	if !p.CanAnalyzeVocals() || p.vocalActive {
		return
	}
	p.CancelLyricAlignment()
	p.vocalActive = true
	p.maybeAlignLyrics(p.gen)
	if p.alignCancel == nil {
		p.vocalActive = false
	}
	p.stateChanged()
}

func (p *Player) CanAnalyzeVocals() bool {
	return p.AlignLyrics && p.stream != nil && p.track != nil && p.track.ShowID == "" && len(p.sourceLyrics) > 0
}

func (p *Player) AnalyzingVocals() bool { return p.vocalActive }

func (p *Player) maybeAlignLyrics(gen int) {
	if !p.AlignLyrics || gen != p.gen || p.alignCancel != nil || !p.lyricsLoaded || len(p.lyrics) == 0 || p.stream == nil || p.track == nil || p.track.ShowID != "" {
		return
	}
	base := p.sourceLyrics
	if p.LyricCacheDir == "" || len(base) == 0 {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.alignCancel = cancel
	track, info, cache := *p.track, p.info, p.LyricCacheDir
	focus := p.Position()

	// The default path reads a single timing file and never opens the audio.
	if !p.vocalActive {
		go func() {
			path := timingCachePath(cache, track, info, base)
			data, err := os.ReadFile(path)
			if err != nil || ctx.Err() != nil {
				return
			}
			var rows []vocalRow
			if json.Unmarshal(data, &rows) != nil {
				return
			}
			lines := slices.Clone(base)
			changed := false
			for _, row := range rows {
				if applyVocalRowInPlace(lines, row) {
					changed = true
				}
			}
			if changed {
				p.post(func() {
					if gen == p.gen && ctx.Err() == nil {
						p.lyrics = lines
						p.stateChanged()
					}
				})
			}
		}()
		return
	}
	dl, _ := p.stream.source()
	if dl == nil || !dl.share() {
		p.CancelLyricAlignment()
		return
	}
	go func() {
		defer dl.release()
		defer p.post(func() {
			if gen == p.gen && ctx.Err() == nil {
				p.vocalActive = false
				p.stateChanged()
			}
		})
		calibrated := slices.Clone(base)
		if !lyrics.HasTimedWords(base) {
			a, err := openShared(dl, track.Duration)
			if err == nil {
				aligned := alignAudioLyrics(a, base, func() bool { return ctx.Err() != nil })
				a.Close()
				if aligned != nil {
					calibrated = slices.Clone(aligned)
					p.post(func() {
						if gen == p.gen && ctx.Err() == nil {
							p.lyrics = aligned
							p.stateChanged()
						}
					})
				}
			}
		}
		if ctx.Err() != nil {
			return
		}
		// Also keep the low-cost acoustic results if optional inference is unavailable.
		defer func() {
			if ctx.Err() == nil {
				saveTimings(timingCachePath(cache, track, info, base), base, calibrated)
			}
		}()
		root, err := os.UserCacheDir()
		if err != nil {
			return
		}
		model := filepath.Join(root, "MyGo Music Custom", "vocal-align", "model.onnx")
		if _, err := os.Stat(model); err != nil {
			return
		}
		dl.waitFor(1 << 62)
		if ctx.Err() != nil {
			return
		}
		path, release, err := vocalAudioPath(dl)
		if err != nil {
			return
		}
		defer release()
		runVocalAlignment(ctx, model, path, cache, base, focus, func(row vocalRow) {
			if !applyVocalRowInPlace(calibrated, row) {
				return
			}
			p.post(func() {
				if gen == p.gen && ctx.Err() == nil {
					if updated := applyVocalRow(p.lyrics, row); updated != nil {
						p.lyrics = updated
						p.stateChanged()
					}
				}
			})
		})
	}()
}

// Identify the recording and source timestamps without reading the media payload.
func timingCachePath(dir string, track music.Track, info *music.Stream, lines []lyrics.Line) string {
	var quality, format string
	var size, modified int64
	if info != nil {
		quality, format, size = info.Quality, info.Type, info.Size
		if path, ok := music.PathOf(info.URL); ok {
			if stat, err := os.Stat(path); err == nil {
				size, modified = stat.Size(), stat.ModTime().UnixNano()
			}
		}
	}
	digest := sha256.New()
	_ = json.NewEncoder(digest).Encode([]any{track.Source, track.ID, track.Duration, quality, format, size, modified, lines})
	return filepath.Join(dir, fmt.Sprintf("timing-%x.json", digest.Sum(nil)))
}

func saveTimings(path string, base, aligned []lyrics.Line) {
	var rows []vocalRow
	for i, l := range aligned {
		if !l.Timed || len(l.Words) == 0 || slices.Equal(l.Words, base[i].Words) && l.At == base[i].At && l.End == base[i].End {
			continue
		}
		row := vocalRow{Index: i, Times: make([][2]int64, len(l.Words))}
		for j, w := range l.Words {
			row.Times[j] = [2]int64{w.Start.Milliseconds(), w.End.Milliseconds()}
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return
	}
	dir := filepath.Dir(path)
	if os.MkdirAll(dir, 0700) != nil {
		return
	}
	f, err := os.CreateTemp(dir, "timing-*.tmp")
	if err != nil {
		return
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(rows)
	if closeErr := f.Close(); err == nil && closeErr == nil {
		_ = os.Rename(f.Name(), path)
	}
}

// The player already measures a spectrum for each decoded 1024-sample block.
// Only estimated words may borrow an attack, within half their distance to
// the next word. Authored and calibrated timestamps follow the clock directly.
const lyricWindow = 140 * time.Millisecond

func (p *Player) LyricPosition(offset time.Duration) time.Duration {
	pos := p.Position() + offset
	if p.stream == nil || p.track == nil || p.track.ShowID != "" || len(p.lyrics) == 0 {
		return pos
	}
	_, spec := p.stream.source()
	if spec == nil {
		return pos
	}
	return spec.lyricPosition(p.lyrics, pos, offset)
}

func (s *spectrum) lyricPosition(lines []lyrics.Line, pos, offset time.Duration) time.Duration {
	cur := lyrics.Index(lines, pos)
	for i := max(0, cur); i <= min(len(lines)-1, cur+1); i++ {
		l := &lines[i]
		if l.Timed || len(l.Words) == 0 || l.At-pos > lyricWindow {
			continue
		}
		j := sort.Search(len(l.Words), func(j int) bool { return l.Words[j].Start >= pos })
		for k := max(0, j-1); k <= min(len(l.Words)-1, j); k++ {
			at := l.Words[k].Start
			radius := lyricWindow
			if k > 0 {
				radius = min(radius, (at-l.Words[k-1].Start)/2)
			} else if i > 0 {
				prev := lines[i-1]
				last := prev.At
				if n := len(prev.Words); n > 0 {
					last = prev.Words[n-1].Start
				}
				radius = min(radius, (at-last)/2)
			}
			if k+1 < len(l.Words) {
				radius = min(radius, (l.Words[k+1].Start-at)/2)
			} else if i+1 < len(lines) {
				radius = min(radius, (lines[i+1].At-at)/2)
			}
			d := pos - at
			if d <= -radius || d >= radius || lyrics.IsCredit(l.Text) {
				continue
			}
			shift := s.lyricAttack(at-offset, radius/2)
			if shift == 0 {
				continue
			}
			// Map the attack to the word start and rejoin the original clock
			// at both ends of the window. This keeps adjacent words ordered.
			if d <= shift {
				return at - radius + (d+radius)*radius/(shift+radius)
			}
			return at + (d-shift)*radius/(radius-shift)
		}
	}
	return pos
}

// Read a complete window from the existing ring. Gaps after seeks, weak
// changes and broadband percussion leave the estimated word where it was.
func (s *spectrum) lyricAttack(at, span time.Duration) time.Duration {
	step := time.Duration(fftSize) * time.Second / time.Duration(s.rate)
	if span < step || at < span+step {
		return 0
	}
	first, last := int64((at-span)/step), int64((at+span)/step)
	s.mu.RLock()
	defer s.mu.RUnlock()
	best := float32(.067)
	var delta time.Duration
	for c := first; c <= last; c++ {
		a, b := &s.ring[(c-1)%int64(len(s.ring))], &s.ring[c%int64(len(s.ring))]
		if a.chunk != c-1 || b.chunk != c {
			return 0
		}
		var voice, other float32
		for j := 0; j < Bands; j++ {
			rise := max(float32(0), b.bands[j]-a.bands[j])
			if j >= 8 && j < 18 {
				voice += rise
			} else {
				other += rise
			}
		}
		score := voice/10 - other/14
		stamp := time.Duration(c)*step + step/2
		if score > best && stamp >= at-span && stamp <= at+span {
			best, delta = score, stamp-at
		}
	}
	return delta
}

// Wake once ahead of an estimated boundary, then within one display frame
// of the audible attack. Long pauses need no continuous polling.
func EstimatedLyricWait(wait time.Duration) time.Duration {
	if wait > lyricWindow {
		return wait - lyricWindow
	}
	return min(wait, 16*time.Millisecond)
}

func alignAudioLyrics(a Audio, lines []lyrics.Line, cancelled func() bool) []lyrics.Line {
	builder := lyrics.NewEnvelopeBuilder(a.SampleRate(), a.Channels())
	buf := make([]float32, 16384*max(a.Channels(), 1))
	for {
		if cancelled() {
			return nil
		}
		n, err := a.Read(buf)
		if n > 0 {
			builder.Push(buf[:n])
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil
		}
	}
	if cancelled() {
		return nil
	}
	env := builder.Finish()
	return lyrics.AlignLines(lines, env)
}
