package player

import (
	"context"
	"io"
	"slices"
	"strings"
	"time"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// upgradeLyricsWithAMLL checks the AMLL TTML community database in the
// background for NetEase songs that only provided line-level LRC, then falls
// back to real-audio acoustic forced alignment if no TTML is available.
func (p *Player) upgradeLyrics(gen int, t music.Track, base []lyrics.Line) {
	if len(base) == 0 || lyrics.HasTimedWords(base) || t.ShowID != "" {
		return
	}
	if t.Source == "netease-cloud-music" && p.LyricCacheDir != "" {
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
						p.lyrics = ttmlLines
						p.stateChanged()
					}
				})
				return
			}
			// No AMLL TTML found: align the LRC words directly to the song's vocal audio.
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

// maybeAlignLyrics runs language-agnostic acoustic vocal forced alignment once
// both LRC-only lyrics and the decoded audio stream are available.
func (p *Player) maybeAlignLyrics(gen int) {
	if !p.AlignLyrics || gen != p.gen || p.alignedGen == gen {
		return
	}
	if !p.lyricsLoaded || len(p.lyrics) == 0 || lyrics.HasTimedWords(p.lyrics) || p.stream == nil {
		return
	}
	if p.track != nil && p.track.ShowID != "" {
		return
	}
	a, err := p.OpenAudio()
	if err != nil {
		return
	}
	p.alignedGen = gen
	snapshot := slices.Clone(p.lyrics)
	go func() {
		defer a.Close()
		aligned := alignAudioLyrics(a, snapshot, func() bool {
			return p.genAtomic.Load() != int64(gen)
		})
		if aligned == nil {
			return
		}
		p.post(func() {
			if gen == p.gen && !lyrics.HasTimedWords(p.lyrics) {
				p.lyrics = aligned
				p.stateChanged()
			}
		})
	}()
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
