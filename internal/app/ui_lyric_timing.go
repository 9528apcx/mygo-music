package app

import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mygo-music/internal/music"
)

func (a *app) lyricOffset(tr *music.Track) time.Duration {
	if tr == nil || tr.ShowID != "" {
		return 0
	}
	return time.Duration(a.settings.LyricOffsets[tr.Source+"\x00"+tr.ID]) * time.Millisecond
}

func (a *app) lyricPosition(tr *music.Track) time.Duration {
	return a.pl.LyricPosition(a.lyricOffset(tr))
}

func (a *app) setLyricOffset(tr *music.Track, offset time.Duration) {
	if tr == nil {
		return
	}
	key := tr.Source + "\x00" + tr.ID
	if offset == 0 {
		delete(a.settings.LyricOffsets, key)
	} else {
		if a.settings.LyricOffsets == nil {
			a.settings.LyricOffsets = make(map[string]int64)
		}
		a.settings.LyricOffsets[key] = offset.Milliseconds()
	}
	a.lyricAt = -2
	a.settings.save()
	bump(a.settingsRev)
}

func (a *app) lyricTimingControls() ui.Element {
	offsetFn := func() time.Duration {
		a.settingsRev.Get()
		return a.lyricOffset(a.ps.track.Get())
	}
	row := ui.Row().Key("lyric-timing").Style(style.Gap(2), style.Align(style.Center), style.AlignSelf(style.End))
	row.Children(func() {
		ui.Show(func() bool { a.ps.rev.Get(); return a.pl.CanAnalyzeVocals() }, func() {
			ui.DynamicOn(func() bool { a.ps.rev.Get(); return a.pl.AnalyzingVocals() }, func(active bool) {
				label, icon := T("Analyze vocals for this song"), iconPodcast
				if active {
					label, icon = T("Stop vocal analysis"), iconX
				}
				btn := iconButton(icon, 20, white.Alpha(0.7), label).Key("vocal-analysis").Tooltip(label)
				btn.OnClick(func() {
					if active {
						a.pl.CancelLyricAlignment()
						a.syncPlayer()
					} else {
						a.pl.AnalyzeVocals()
					}
				})
			})
		})
		for _, step := range []struct {
			key, label, hint string
			icon             *ui.SVG
			delta            time.Duration
		}{
			{"earlier", N("Lyrics earlier by 0.25 s"), "- 0.25s", iconLyricsEarlier, 250 * time.Millisecond},
			{"later", N("Lyrics later by 0.25 s"), "+ 0.25s", iconLyricsLater, -250 * time.Millisecond},
		} {
			step := step
			b := iconButtonDyn(
				func() *ui.SVG { return step.icon },
				20,
				func() style.Color {
					directionalOffset := offsetFn()
					if step.delta < 0 {
						directionalOffset = -directionalOffset
					}
					alpha := float32(0.35)
					if directionalOffset > 0 {
						alpha = min(0.8, 0.5+float32(directionalOffset.Seconds())*0.2)
					}
					return white.Alpha(alpha)
				},
				func() string { return T(step.label) },
			).Key(step.key).Tooltip(step.hint)
			b.OnClick(func() {
				tr := a.ps.track.Peek()
				if tr == nil {
					return
				}
				next := a.lyricOffset(tr) + step.delta
				a.setLyricOffset(tr, next)
				switch {
				case next > 0:
					a.toast.Set(Tf("Earlier %.2f s", next.Seconds()))
				case next < 0:
					a.toast.Set(Tf("Later %.2f s", -next.Seconds()))
				default:
					a.toast.Set(T("Lyrics timing reset"))
				}
			})
		}
		reset := iconButton(iconRefresh, 20, white.Alpha(0.7), T("Reset lyrics timing")).Key("reset").
			Tooltip(T("Reset lyrics timing")).Disabled(func() bool { return offsetFn() == 0 })
		reset.OnClick(func() {
			tr := a.ps.track.Peek()
			if tr == nil {
				return
			}
			a.setLyricOffset(tr, 0)
			a.toast.Set(T("Lyrics timing reset"))
		})
	})
	return row
}
