package app

import (
	"context"
	"errors"
	"log"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lastfm"
	"mygo-music/internal/music"
)

// openExternalURL opens a link in the listener's browser; tests replace it.
var openExternalURL = mygo.Shell.OpenExternal

// lastfmPollInterval is how often desktop auth checks whether the user approved
// the browser request; tests shorten it.
var lastfmPollInterval = 2500 * time.Millisecond

type lastfmState struct {
	client      *lastfm.Client
	queue       *lastfm.Queue
	authCancel  context.CancelFunc
	authWaiting bool
	authErr     string
	status      string
	flushing    bool
	apiKeyBuf   *ui.Signal[string]
	secretBuf   *ui.Signal[string]
	bufsLoaded  bool
	rev         *ui.Signal[int]
}

func (l *lastfmState) init() {
	if l.rev == nil {
		l.rev = ui.NewSignal(0)
	}
}

func (a *app) initLastFM() {
	a.lastfm.init()
	if a.lastfm.client == nil {
		a.lastfm.client = &lastfm.Client{}
	}
	if a.lastfm.queue == nil {
		path := ""
		if a.settings.path != "" {
			path = filepath.Join(filepath.Dir(a.settings.path), "lastfm-queue.json")
		}
		a.lastfm.queue = lastfm.NewQueue(path, a.lastfm.client)
	}
	if a.lastfmReady() && a.lastfm.queue.Len() > 0 {
		a.flushLastFM()
	}
}

func (a *app) lastfmCreds() lastfm.Credentials {
	return lastfm.Credentials{
		APIKey:       strings.TrimSpace(a.settings.LastFMAPIKey),
		SharedSecret: strings.TrimSpace(a.settings.LastFMSharedSecret),
		SessionKey:   strings.TrimSpace(a.settings.LastFMSessionKey),
	}
}

func (a *app) lastfmReady() bool {
	c := a.lastfmCreds()
	return a.settings.LastFMEnabled && c.APIKey != "" && c.SharedSecret != "" && c.SessionKey != ""
}

func toLastFMTrack(t music.Track, startedAt time.Time) lastfm.Track {
	albumArtist := albumArtistNames(&t.Album)
	durSec := int(t.Length().Seconds())
	if durSec < 0 {
		durSec = 0
	}
	return lastfm.Track{
		Artist:      t.ArtistNames(),
		Title:       t.Name,
		Album:       t.Album.Name,
		AlbumArtist: albumArtist,
		DurationSec: durSec,
		Timestamp:   startedAt.Unix(),
	}
}

func (a *app) lastfmNowPlaying(t music.Track) {
	if t.ShowID != "" || !a.lastfmReady() {
		return
	}
	if a.lastfm.client == nil {
		a.initLastFM()
	}
	creds := a.lastfmCreds()
	lt := toLastFMTrack(t, time.Now())
	if lt.Artist == "" || lt.Title == "" {
		return
	}
	client := a.lastfm.client
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		if err := client.UpdateNowPlaying(ctx, creds, lt); err != nil {
			log.Printf("last.fm now playing: %v", err)
			var apiErr *lastfm.APIError
			if errors.As(err, &apiErr) && apiErr.Code == lastfm.ErrCodeInvalidSessionKey {
				a.post(func() {
					a.lastfm.status = T("Last.fm session expired. Please sign in again.")
					bump(a.lastfm.rev)
				})
			}
		}
	}()
}

func (a *app) lastfmScrobble(t music.Track, startedAt time.Time, elapsed time.Duration) {
	if t.ShowID != "" || !a.lastfmReady() {
		return
	}
	if !lastfm.ShouldScrobble(t.Length(), elapsed) {
		return
	}
	if a.lastfm.queue == nil {
		a.initLastFM()
	}
	lt := toLastFMTrack(t, startedAt)
	if lt.Artist == "" || lt.Title == "" {
		return
	}
	a.lastfm.queue.Enqueue(lt)
	bump(a.lastfm.rev)
	a.flushLastFM()
}

func (a *app) flushLastFM() {
	if a.lastfm.flushing || a.lastfm.queue == nil || a.lastfm.queue.Len() == 0 || !a.lastfmReady() {
		return
	}
	a.lastfm.flushing = true
	bump(a.lastfm.rev)
	creds := a.lastfmCreds()
	queue := a.lastfm.queue
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		sent, err := queue.Flush(ctx, creds)
		a.post(func() {
			a.lastfm.flushing = false
			if err != nil {
				log.Printf("last.fm scrobble: %v", err)
				var apiErr *lastfm.APIError
				if errors.As(err, &apiErr) && apiErr.Code == lastfm.ErrCodeInvalidSessionKey {
					a.lastfm.status = T("Last.fm session expired. Please sign in again.")
					bump(a.lastfm.rev)
					return
				}
				a.lastfm.status = T("Waiting to retry queued scrobbles")
				bump(a.lastfm.rev)
				return
			}
			if sent > 0 {
				a.lastfm.status = Tf("Synced %s", time.Now().Format("15:04"))
			}
			bump(a.lastfm.rev)
		})
	}()
}

func (a *app) startLastFMAuth() {
	a.lastfm.init()
	a.commitLastFMInputs()
	creds := a.lastfmCreds()
	if creds.APIKey == "" || creds.SharedSecret == "" {
		a.lastfm.authErr = T("Enter both API Key and Shared Secret first")
		bump(a.lastfm.rev)
		return
	}
	if a.lastfm.client == nil {
		a.initLastFM()
	}
	a.cancelLastFMAuth()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	a.lastfm.authCancel = cancel
	a.lastfm.authWaiting = true
	a.lastfm.authErr = ""
	a.lastfm.status = ""
	bump(a.lastfm.rev)
	client := a.lastfm.client
	pollEvery := lastfmPollInterval

	go func() {
		defer cancel()
		token, err := client.GetToken(ctx, creds)
		if err != nil {
			a.post(func() {
				if !a.lastfm.authWaiting {
					return
				}
				a.lastfm.authWaiting = false
				a.lastfm.authCancel = nil
				a.lastfm.authErr = Tf("Couldn't start Last.fm sign-in: %s", err.Error())
				bump(a.lastfm.rev)
			})
			return
		}
		if err := openExternalURL(lastfm.AuthURL(creds.APIKey, token)); err != nil {
			a.post(func() {
				if !a.lastfm.authWaiting {
					return
				}
				a.lastfm.authWaiting = false
				a.lastfm.authCancel = nil
				a.lastfm.authErr = Tf("Couldn't open browser: %s", err.Error())
				bump(a.lastfm.rev)
			})
			return
		}

		ticker := time.NewTicker(pollEvery)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				a.post(func() {
					if !a.lastfm.authWaiting {
						return
					}
					a.lastfm.authWaiting = false
					a.lastfm.authCancel = nil
					if errors.Is(ctx.Err(), context.DeadlineExceeded) {
						a.lastfm.authErr = T("Last.fm sign-in timed out")
					}
					bump(a.lastfm.rev)
				})
				return
			case <-ticker.C:
				sess, err := client.GetSession(ctx, creds, token)
				if err != nil {
					var apiErr *lastfm.APIError
					if errors.As(err, &apiErr) && apiErr.Code == lastfm.ErrCodeTokenNotAuthorized {
						continue
					}
					a.post(func() {
						if !a.lastfm.authWaiting {
							return
						}
						a.lastfm.authWaiting = false
						a.lastfm.authCancel = nil
						a.lastfm.authErr = Tf("Last.fm sign-in failed: %s", err.Error())
						bump(a.lastfm.rev)
					})
					return
				}
				a.post(func() {
					a.lastfm.authWaiting = false
					a.lastfm.authCancel = nil
					a.lastfm.authErr = ""
					a.lastfm.status = ""
					a.settings.LastFMUser = sess.Name
					a.settings.LastFMSessionKey = sess.Key
					a.settings.LastFMEnabled = true
					a.settings.save()
					bump(a.settingsRev)
					bump(a.lastfm.rev)
					a.flushLastFM()
				})
				return
			}
		}
	}()
}

func (a *app) cancelLastFMAuth() {
	if a.lastfm.authCancel != nil {
		a.lastfm.authCancel()
		a.lastfm.authCancel = nil
	}
	a.lastfm.authWaiting = false
	bump(a.lastfm.rev)
}

func (a *app) disconnectLastFM() {
	a.cancelLastFMAuth()
	a.settings.LastFMUser = ""
	a.settings.LastFMSessionKey = ""
	a.lastfm.authErr = ""
	a.lastfm.status = ""
	a.settings.save()
	bump(a.settingsRev)
	bump(a.lastfm.rev)
}

func (a *app) commitLastFMInputs() {
	if !a.lastfm.bufsLoaded {
		return
	}
	key := strings.TrimSpace(a.lastfm.apiKeyBuf.Peek())
	secret := strings.TrimSpace(a.lastfm.secretBuf.Peek())
	if key != a.settings.LastFMAPIKey || secret != a.settings.LastFMSharedSecret {
		a.settings.LastFMAPIKey = key
		a.settings.LastFMSharedSecret = secret
		a.settings.save()
		bump(a.settingsRev)
		bump(a.lastfm.rev)
	}
}

func (a *app) ensureLastFMInputs() {
	a.lastfm.init()
	if a.lastfm.apiKeyBuf == nil {
		a.lastfm.apiKeyBuf = ui.NewSignal(a.settings.LastFMAPIKey)
	}
	if a.lastfm.secretBuf == nil {
		a.lastfm.secretBuf = ui.NewSignal(a.settings.LastFMSharedSecret)
	}
	a.lastfm.bufsLoaded = true
}

func (a *app) lastfmSettings(row settingsRow, block settingsBlock, p palette) {
	a.ensureLastFMInputs()

	row(T("Scrobble to Last.fm"), T("Automatically send played songs and album info to Last.fm across all music sources"), func() {
		settingsSwitch("lastfm-enabled", T("Scrobble to Last.fm"),
			func() bool { a.settingsRev.Get(); return a.settings.LastFMEnabled },
			nil,
			func(v bool) {
				a.settings.LastFMEnabled = v
				a.settings.save()
				bump(a.settingsRev)
				if a.lastfmReady() {
					a.flushLastFM()
				}
			})
	})

	block(T("Last.fm Account")+" "+T("Sign in via your browser to link your Last.fm account"), func() {
		ui.Dynamic(func() {
			a.lastfm.rev.Get()
			a.settingsRev.Get()
			signedIn := a.settings.LastFMSessionKey != "" && a.settings.LastFMUser != ""
			accDesc := T("Sign in via your browser to link your Last.fm account")
			if signedIn {
				accDesc = Tf("Signed in as %s", a.settings.LastFMUser)
				if a.lastfm.status != "" {
					accDesc += " · " + a.lastfm.status
				}
			} else if a.lastfm.authWaiting {
				accDesc = T("Approve access in your browser; MyGo will finish automatically…")
			} else if a.lastfm.authErr != "" {
				accDesc = a.lastfm.authErr
			}

			settingsRowView(p, T("Last.fm Account"), accDesc, func() {
				switch {
				case signedIn:
					ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						if a.lastfm.queue != nil && a.lastfm.queue.Len() > 0 {
							ui.Button(Tf("Sync (%d)", a.lastfm.queue.Len())).Key("lastfm-flush").
								Disabled(a.lastfm.flushing).OnClick(func() {
								a.flushLastFM()
							})
						}
						ui.Button(T("Sign Out")).Key("lastfm-sign-out").OnClick(func() {
							a.disconnectLastFM()
						})
					})
				case a.lastfm.authWaiting:
					ui.Button(T("Cancel")).Key("lastfm-cancel").OnClick(func() {
						a.cancelLastFMAuth()
					})
				default:
					ui.PrimaryButton(T("Sign In")).Key("lastfm-sign-in").Disabled(func() bool {
						return strings.TrimSpace(a.lastfm.apiKeyBuf.Get()) == "" || strings.TrimSpace(a.lastfm.secretBuf.Get()) == ""
					}).OnClick(func() {
						a.startLastFMAuth()
					})
				}
			})
		})
	})

	hideKey := ui.NewSignal(true)
	hideSecret := ui.NewSignal(true)
	secretField := func(key, label string, buf *ui.Signal[string], hidden *ui.Signal[bool]) {
		ui.Column().Style(style.Gap(4)).Children(func() {
			ui.Text(label).Style(style.FontSize(12.5), style.FontWeight(500))
			ui.Row().Style(style.Align(style.Center), style.Gap(6), style.AlignSelf(style.Start), style.MaxWidth(style.Percent(100))).Children(func() {
				ui.TextInput(buf).Password(hidden).OnSubmit(a.commitLastFMInputs).
					Key(key).Label(label).
					Style(style.Width(340), style.Shrink(1), style.MinWidth(0), style.FontSize(13)).
					OnFocusLeave(a.commitLastFMInputs)
				toggleLabel := func() string {
					if hidden.Get() {
						return Tf("Show %s", label)
					}
					return Tf("Hide %s", label)
				}
				iconButtonDyn(
					func() *ui.SVG {
						if hidden.Get() {
							return iconEyeOff
						}
						return iconEye
					},
					15,
					func() style.Color { return p.muted },
					toggleLabel,
				).Key(key + "-toggle").Tooltip(toggleLabel).OnClick(func() {
					hidden.Set(!hidden.Peek())
				})
			})
		})
	}

	block(T("API Key")+" "+T("Shared Secret")+" Last.fm", func() {
		ui.Column().Style(style.Padding(12, 16), style.Gap(12)).Children(func() {
			secretField("lastfm-api-key", T("API Key"), a.lastfm.apiKeyBuf, hideKey)
			secretField("lastfm-secret", T("Shared Secret"), a.lastfm.secretBuf, hideSecret)
			ui.Text(T("Credentials are stored locally in settings.json and never committed. Podcasts are excluded from scrobbling.")).
				Style(style.FontSize(11.5), style.TextColor(p.muted), style.LineHeight(1.4))
		})
	})
}
