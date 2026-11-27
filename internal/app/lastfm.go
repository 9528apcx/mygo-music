package app

import (
	"context"
	"errors"
	"log"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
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
	client       *lastfm.Client
	queue        *lastfm.Queue
	authCancel   context.CancelFunc
	authWaiting  bool
	authErr      string
	status       string
	flushing     bool
	apiKeyBuf    string
	secretBuf    string
	bufsLoaded   bool
}

func (a *app) initLastFM() {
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
	a.flushLastFM()
}

func (a *app) flushLastFM() {
	if a.lastfm.flushing || a.lastfm.queue == nil || a.lastfm.queue.Len() == 0 || !a.lastfmReady() {
		return
	}
	a.lastfm.flushing = true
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
					return
				}
				a.lastfm.status = T("Waiting to retry queued scrobbles")
				return
			}
			if sent > 0 {
				a.lastfm.status = Tf("Synced %s", time.Now().Format("15:04"))
			}
		})
	}()
}

func (a *app) startLastFMAuth() {
	a.commitLastFMInputs()
	creds := a.lastfmCreds()
	if creds.APIKey == "" || creds.SharedSecret == "" {
		a.lastfm.authErr = T("Enter both API Key and Shared Secret first")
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
}

func (a *app) disconnectLastFM() {
	a.cancelLastFMAuth()
	a.settings.LastFMUser = ""
	a.settings.LastFMSessionKey = ""
	a.lastfm.authErr = ""
	a.lastfm.status = ""
	a.settings.save()
}

func (a *app) commitLastFMInputs() {
	if !a.lastfm.bufsLoaded {
		return
	}
	key := strings.TrimSpace(a.lastfm.apiKeyBuf)
	secret := strings.TrimSpace(a.lastfm.secretBuf)
	if key != a.settings.LastFMAPIKey || secret != a.settings.LastFMSharedSecret {
		a.settings.LastFMAPIKey = key
		a.settings.LastFMSharedSecret = secret
		a.settings.save()
	}
}

func (a *app) lastfmSettings(c *ui.Context, row settingsRow, block settingsBlock, p palette) {
	if !a.lastfm.bufsLoaded {
		a.lastfm.apiKeyBuf = a.settings.LastFMAPIKey
		a.lastfm.secretBuf = a.settings.LastFMSharedSecret
		a.lastfm.bufsLoaded = true
	}

	row(T("Scrobble to Last.fm"), T("Automatically send played songs and album info to Last.fm across all music sources"), func() {
		if ui.Switch(c.Key("lastfm-enabled"), &a.settings.LastFMEnabled).Label(T("Scrobble to Last.fm")).Changed() {
			a.settings.save()
			if a.lastfmReady() {
				a.flushLastFM()
			}
		}
	})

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

	row(T("Last.fm Account"), accDesc, func() {
		switch {
		case signedIn:
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if a.lastfm.queue != nil && a.lastfm.queue.Len() > 0 {
					if ui.Button(c.Key("lastfm-flush"), Tf("Sync (%d)", a.lastfm.queue.Len())).Disabled(a.lastfm.flushing).Clicked() {
						a.flushLastFM()
					}
				}
				if ui.Button(c.Key("lastfm-sign-out"), T("Sign Out")).Clicked() {
					a.disconnectLastFM()
				}
			})
		case a.lastfm.authWaiting:
			if ui.Button(c.Key("lastfm-cancel"), T("Cancel")).Clicked() {
				a.cancelLastFMAuth()
			}
		default:
			ready := strings.TrimSpace(a.lastfm.apiKeyBuf) != "" && strings.TrimSpace(a.lastfm.secretBuf) != ""
			if ui.PrimaryButton(c.Key("lastfm-sign-in"), T("Sign In")).Disabled(!ready).Clicked() {
				a.startLastFMAuth()
			}
		}
	})

	block(T("API Key")+" "+T("Shared Secret")+" Last.fm", func() {
		ui.Column(c).Padding(12, 16).Gap(12).Children(func() {
			ui.Column(c).Gap(4).Children(func() {
				ui.Text(c, T("API Key")).FontSize(12.5).FontWeight(500)
				in := ui.TextInput(c.Key("lastfm-api-key"), &a.lastfm.apiKeyBuf).AlignSelf(ui.Start).Width(340).MaxWidthPercent(100).Label(T("API Key")).FontSize(13)
				if in.Submitted() || (!in.Focused() && strings.TrimSpace(a.lastfm.apiKeyBuf) != a.settings.LastFMAPIKey) {
					a.commitLastFMInputs()
				}
			})
			ui.Column(c).Gap(4).Children(func() {
				ui.Text(c, T("Shared Secret")).FontSize(12.5).FontWeight(500)
				in := ui.TextInput(c.Key("lastfm-secret"), &a.lastfm.secretBuf).AlignSelf(ui.Start).Width(340).MaxWidthPercent(100).Label(T("Shared Secret")).FontSize(13)
				if in.Submitted() || (!in.Focused() && strings.TrimSpace(a.lastfm.secretBuf) != a.settings.LastFMSharedSecret) {
					a.commitLastFMInputs()
				}
			})
			ui.Text(c, T("Credentials are stored locally in settings.json and never committed. Podcasts are excluded from scrobbling.")).
				FontSize(11.5).TextColor(p.muted).LineHeight(1.4)
		})
	})
}
