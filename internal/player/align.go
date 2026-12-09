package player

import (
	"context"
	"io"
	"os"
	"path/filepath"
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
	dl, _ := p.stream.source()
	if dl == nil || !dl.share() {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.alignCancel = cancel
	base := p.sourceLyrics
	analyze := p.vocalActive
	duration := p.track.Duration
	focus := p.Position()
	cache := p.LyricCacheDir
	go func() {
		defer dl.release()
		if analyze {
			defer p.post(func() {
				if gen == p.gen && ctx.Err() == nil {
					p.vocalActive = false
					p.stateChanged()
				}
			})
		}
		if !lyrics.HasTimedWords(base) {
			a, err := openShared(dl, duration)
			if err == nil {
				aligned := alignAudioLyrics(a, base, func() bool { return ctx.Err() != nil })
				a.Close()
				if aligned != nil {
					p.post(func() {
						if gen == p.gen && ctx.Err() == nil {
							p.lyrics = aligned
							p.stateChanged()
						}
					})
				}
			}
		}
		if cache == "" || ctx.Err() != nil {
			return
		}
		if !analyze {
			matches, _ := filepath.Glob(filepath.Join(cache, "ctc-*.json"))
			if len(matches) == 0 {
				return
			}
		}
		root, err := os.UserCacheDir()
		if err != nil {
			return
		}
		model := filepath.Join(root, "MyGo Music Custom", "vocal-align", "model.onnx")
		if _, err := os.Stat(model); analyze && err != nil {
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
		runVocalAlignment(ctx, model, path, cache, base, focus, analyze, func(row vocalRow) {
			p.post(func() {
				if gen != p.gen || ctx.Err() != nil {
					return
				}
				if updated := applyVocalRow(p.lyrics, row); updated != nil {
					p.lyrics = updated
					p.stateChanged()
				}
			})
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
