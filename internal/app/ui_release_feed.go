package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

type releaseFeedState struct {
	list      ui.ListState
	loading   bool
	err       string
	refreshAt time.Time
	pending   *music.Browse
}

const releaseFeedRefresh = 5 * time.Minute

func releaseKey(release music.Release) string {
	if release.Album != nil {
		return "album:" + release.Album.ID
	}
	if release.Track != nil {
		if release.Track.Album.ID != "" {
			return "album:" + release.Track.Album.ID
		}
		return "track:" + release.Track.ID
	}
	return ""
}

func (a *app) loadOlderReleases(lib *library, d *browseData) {
	feed, state := d.page.Releases, d.releases
	next := feed.NextPage
	if next == "" || state.loading || d.loading {
		return
	}
	state.loading, state.err = true, ""
	go func() {
		page, err := answered(lib.src.Browse(next))
		a.post(func() {
			state.loading = false
			if d.page.Releases != feed {
				return
			}
			if err != nil {
				state.err = a.problem(lib, err, T("Couldn't load this page"))
				return
			}
			if page.Releases == nil {
				state.err = T("Couldn't load this page")
				return
			}
			seen := make(map[string]bool, len(feed.Items))
			for _, release := range feed.Items {
				seen[releaseKey(release)] = true
			}
			for _, release := range page.Releases.Items {
				key := releaseKey(release)
				if key != "" && !seen[key] {
					seen[key] = true
					feed.Items = append(feed.Items, release)
				}
			}
			feed.NextPage = page.Releases.NextPage
			if feed.NextPage == next {
				feed.NextPage = ""
			}
		})
	}()
}

func (a *app) releaseFeed(c *ui.Context, lib *library, d *browseData) {
	state := d.releases
	first, last := state.list.Visible()
	// Wait until the list returns to the top before replacing the page.
	if first == 0 && state.pending != nil {
		d.page, state.pending = state.pending, nil
		last = -1
	}
	now := c.Now()
	if state.refreshAt.IsZero() {
		state.refreshAt = now.Add(releaseFeedRefresh)
	}
	if first == 0 && !d.loading && !state.loading {
		if !now.Before(state.refreshAt) {
			state.refreshAt = now.Add(releaseFeedRefresh)
			a.loadBrowse(lib, a.route.id, true)
		}
		c.After(state.refreshAt.Sub(now))
	}

	feed := d.page.Releases
	if last >= 0 && last >= len(feed.Items)-3 && state.err == "" {
		a.loadOlderReleases(lib, d)
	}

	p := a.pal
	top, bottom := a.insets(c)
	a.underTop, a.underBottom = true, true
	ui.Box(c.Key("releases")).Grow(1).Children(func() {
		ui.List(c.Key(a.route), &state.list, len(feed.Items)+2, func(i int) {
			switch {
			case i == 0:
				ui.Column(c).PaddingX(12).Children(func() {
					a.startMark(c)
					a.browseHeader(c, d.page)
				})
			case i <= len(feed.Items):
				a.releaseRow(c, lib, feed.Items[i-1])
			default:
				ui.Column(c).Padding(12).Gap(8).AlignItems(ui.Start).Children(func() {
					switch {
					case state.err != "":
						ui.Text(c, state.err).TextColor(p.muted)
						if ui.Button(c.Key("retry"), T("Retry")).Clicked() {
							a.loadOlderReleases(lib, d)
						}
					case state.loading:
						a.empty(c, T("Loading more…"))
					case len(feed.Items) == 0 && feed.NextPage == "":
						a.empty(c, feed.Empty)
					}
				})
				a.endMark(c)
			}
		}).Fill().Padding(top+pageGap, pagePad-12, bottom+32, pagePad-12).ScrollbarInsets(top, 0, bottom, 0)

		if first > 0 {
			label := T("Back to Top")
			back := ui.ButtonBase(c.Key("back-to-top")).Absolute().Right(pagePad).Bottom(bottom+19).
				Size(40, 40).Radius(20).Center().Label(label).Tooltip(label).Cursor(ui.CursorPointer).
				Background(p.bg).Shadow(0, 3, 12, 0, p.cardShade)
			if back.Hovered() {
				back.Background(p.press)
			}
			back.Children(func() { ui.Icon(c, iconDown).Size(19, 19).Rotate(180).TextColor(p.text) })
			if back.Clicked() {
				state.list.ScrollTo(0, ui.Start)
			}
		}
	})
}

func (a *app) releaseRow(c *ui.Context, lib *library, release music.Release) {
	p := a.pal
	var name, cover string
	var artists []music.Artist
	switch {
	case release.Album != nil:
		album := release.Album
		name, cover, artists = album.Name, album.ImageURL, album.Artists
	case release.Track != nil:
		track := release.Track
		name, cover, artists = track.Name, track.Album.ImageURL, track.Artists
	default:
		return
	}

	row := ui.ButtonBase(c.Key(releaseKey(release))).Label(name).Height(64).PaddingX(12).
		Gap(12).Radius(10).AlignItems(ui.Center).FocusRing(false)
	if row.Hovered() {
		row.Background(p.hover)
	}
	switch {
	case release.Track != nil:
		track := release.Track
		row.ContextMenu(a.songItems(track, ""))
		if track.Unavailable {
			row.Opacity(0.52)
		}
	case release.Album != nil:
		row.ContextMenu(a.albumItems(lib, release.Album))
	}
	row.Children(func() {
		a.cover(c, cover, 96, 44, 7)
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
			ui.Text(c, name).FontSize(14).FontWeight(600).SingleLine()
			ui.RichText(c).FontSize(12).TextColor(p.muted).SingleLine().Children(func() {
				for i, artist := range artists {
					if i > 0 {
						ui.Text(c, ", ")
					}
					if artist.ID != "" && a.can("artist") {
						a.link(c.Key(i), artist.Name, p.muted, p.text, route{page: pageArtist, id: artist.ID})
					} else {
						ui.Text(c.Key(i), artist.Name).ContextMenu(artistNameMenu(artist.Name))
					}
				}
				if len(artists) > 0 && release.Kind != "" {
					ui.Text(c, " · ")
				}
				ui.Text(c, release.Kind)
			})
		})
		ui.Text(c, release.Released).FontSize(12).FontFeatures("tnum").TextColor(p.muted).SingleLine()
	})
	if row.Clicked() {
		if release.Album != nil && a.can("album") {
			a.open(route{page: pageAlbum, id: release.Album.ID})
		} else if track := release.Track; track != nil && !track.Unavailable {
			a.pl.PlayTrack([]music.Track{*track}, 0)
		}
	}
}

func albumArtistNames(al *music.Album) string {
	names := make([]string, 0, len(al.Artists))
	for _, ar := range al.Artists {
		if ar.Name != "" {
			names = append(names, ar.Name)
		}
	}
	return strings.Join(names, ", ")
}

// albumItems builds the context menu for an album or grouped single release row.
func (a *app) albumItems(lib *library, al *music.Album) func(m *ui.Menu) {
	return func(m *ui.Menu) {
		if m.Item(T("Copy Album Name")).Chosen() {
			copyText(al.Name)
		}
		if names := albumArtistNames(al); names != "" && m.Item(T("Copy Album and Artists")).Chosen() {
			copyText(al.Name + " - " + names)
		}
		if writer := noteWriter(lib); writer != nil && al.ID != "" && !strings.HasPrefix(al.ID, "show:") {
			m.Separator()
			if m.Item(T("Share to Music Notes")).Chosen() {
				a.openMusicNote(lib, writer, "album", al.ID, al.Name)
			}
		}
		linked := al.ID != "" && lib.can("album")
		for _, ar := range al.Artists {
			linked = linked || ar.ID != "" && lib.can("artist")
		}
		if linked {
			m.Separator()
		}
		for _, ar := range al.Artists {
			if ar.ID != "" && lib.can("artist") && m.Item(Tf("Go to Artist: %s", ar.Name)).Chosen() {
				a.openArtist(lib.id, ar.ID)
			}
		}
		if al.ID != "" && lib.can("album") && m.Item(Tf("Go to Album: %s", al.Name)).Chosen() {
			a.openPage(route{page: pageAlbum, src: lib.id, id: al.ID})
		}
	}
}
