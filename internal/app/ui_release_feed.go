package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

type releaseFeedState struct {
	scroll    *ui.ScrollState
	loading   bool
	err       string
	refreshAt time.Time
	pending   *music.Browse
}

func (s *releaseFeedState) init() {
	if s.scroll == nil {
		s.scroll = ui.NewScrollState()
	}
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
	bump(lib.pageRev)
	go func() {
		page, err := answered(lib.src.Browse(next))
		a.post(func() {
			state.loading = false
			if d.page.Releases != feed {
				return
			}
			if err != nil {
				state.err = a.problem(lib, err, T("Couldn't load this page"))
				bump(lib.pageRev)
				return
			}
			if page.Releases == nil {
				state.err = T("Couldn't load this page")
				bump(lib.pageRev)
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
			bump(lib.pageRev)
		})
	}()
}

type releaseListItem struct {
	kind int // 0 header, 1 release, 2 footer
	idx  int
	key  string
	name string
}

func (a *app) releaseFeed(lib *library, d *browseData) {
	c := ui.Current()
	state := d.releases
	state.init()
	// Wait until the list returns to the top before replacing the page.
	ui.Watch(func() bool {
		return state.scroll.Y() <= 0.5
	}, func(atTop, _ bool) {
		if atTop && state.pending != nil {
			d.page, state.pending = state.pending, nil
			bump(lib.pageRev)
		}
	})
	atTop := ui.Untrack(state.scroll.Y) <= 0.5
	if atTop && state.pending != nil {
		d.page, state.pending = state.pending, nil
	}
	now := c.Now()
	if state.refreshAt.IsZero() {
		state.refreshAt = now.Add(releaseFeedRefresh)
	}
	if atTop && !d.loading && !state.loading {
		if !now.Before(state.refreshAt) {
			state.refreshAt = now.Add(releaseFeedRefresh)
			a.loadBrowse(lib, a.route.Peek().id, true)
		}
		wait := max(time.Second, state.refreshAt.Sub(now))
		cancel := c.After(wait, func() { bump(lib.pageRev) })
		ui.OnCleanup(cancel)
	}

	feed := d.page.Releases
	p := a.pal
	top, bottom := a.insets()
	items := make([]releaseListItem, 0, len(feed.Items)+2)
	items = append(items, releaseListItem{kind: 0, key: "header"})
	for i, rel := range feed.Items {
		name := ""
		if rel.Album != nil {
			name = rel.Album.Name
		} else if rel.Track != nil {
			name = rel.Track.Name
		}
		items = append(items, releaseListItem{kind: 1, idx: i, key: releaseKey(rel), name: name})
	}
	items = append(items, releaseListItem{kind: 2, key: "footer"})

	ui.Box().Key("releases").Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		l := ui.List(items, func(it releaseListItem) releaseListItem { return it }, func(it releaseListItem, _ ui.ListRow) {
			switch it.kind {
			case 0:
				ui.Column().Style(style.Padding(0, 12, 0, 12)).Children(func() {
					a.browseHeader(d.page, nil)
				})
			case 1:
				a.releaseRow(lib, feed.Items[it.idx])
			default:
				ui.Column().Style(style.Padding(12), style.Gap(8), style.Align(style.Start)).Children(func() {
					switch {
					case state.err != "":
						ui.Text(state.err).Style(style.TextColor(p.muted))
						ui.Button(T("Retry")).Key("retry").OnClick(func() {
							a.loadOlderReleases(lib, d)
						})
					case state.loading:
						a.empty(T("Loading more…"))
					case len(feed.Items) == 0 && feed.NextPage == "":
						a.empty(feed.Empty)
					}
				})
			}
		}).RowStyle(style.Width(style.Fill)).NearEnd(3).EndReached(func(int) {
			if state.err == "" {
				a.loadOlderReleases(lib, d)
			}
		}).Style(
			style.Width(style.Fill), style.Height(style.Fill),
			style.Padding(top+pageGap, pagePad-12, bottom+32, pagePad-12),
		)
		l.Key(a.route.Peek()).TrackScroll(state.scroll).ScrollbarInsets(style.Pad(top, 0, bottom, 0))

		a.backToTop(state.scroll, bottom, func() {
			if state.pending != nil {
				d.page, state.pending = state.pending, nil
				bump(lib.pageRev)
			}
		})
	})
}

func (a *app) releaseRow(lib *library, release music.Release) {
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

	row := ui.ButtonBase().Key(releaseKey(release)).Label(name).Style(
		style.Height(64), style.Padding(0, 12, 0, 12),
		style.Gap(12), style.Radius(10), style.Align(style.Center),
		style.Hover(style.Background(p.hover)),
	).FocusRing(false)
	switch {
	case release.Track != nil:
		track := release.Track
		row.ContextMenu(a.songItems(track, ""))
		if track.Unavailable {
			row.Style(style.Opacity(0.52))
		}
	case release.Album != nil:
		row.ContextMenu(a.albumItems(lib, release.Album))
	}
	row.Children(func() {
		a.cover(cover, 96, 44, 7)
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(4)).Children(func() {
			ui.Text(name).Style(style.FontSize(14), style.FontWeight(600), style.SingleLine(true))
			ui.RichText(func() {
				for i, artist := range artists {
					if i > 0 {
						ui.Text(", ")
					}
					if artist.ID != "" && a.can("artist") {
						a.link(artist.Name, p.muted, p.text, route{page: pageArtist, id: artist.ID})
					} else {
						ui.Text(artist.Name).Key(i).ContextMenu(artistNameMenu(artist.Name))
					}
				}
				if len(artists) > 0 && release.Kind != "" {
					ui.Text(" · ")
				}
				ui.Text(release.Kind)
			}).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true))
		})
		ui.Text(release.Released).Style(style.FontSize(12), style.FontFeatures("tnum"), style.TextColor(p.muted), style.SingleLine(true))
	})
	row.OnClick(func() {
		if release.Album != nil && a.can("album") {
			a.open(route{page: pageAlbum, id: release.Album.ID})
		} else if track := release.Track; track != nil && !track.Unavailable {
			a.pl.PlayTrack([]music.Track{*track}, 0)
		}
	})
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
		m.Item(T("Copy Album Name")).OnClick(func() {
			copyText(al.Name)
		})
		if names := albumArtistNames(al); names != "" {
			m.Item(T("Copy Album and Artists")).OnClick(func() {
				copyText(al.Name + " - " + names)
			})
		}
		if writer := noteWriter(lib); writer != nil && al.ID != "" && !strings.HasPrefix(al.ID, "show:") {
			m.Separator()
			m.Item(T("Share to Music Notes")).OnClick(func() {
				a.openMusicNote(lib, writer, "album", al.ID, al.Name)
			})
		}
		linked := al.ID != "" && lib.can("album")
		for _, ar := range al.Artists {
			linked = linked || ar.ID != "" && lib.can("artist")
		}
		if linked {
			m.Separator()
		}
		for _, ar := range al.Artists {
			ar := ar
			if ar.ID != "" && lib.can("artist") {
				m.Item(Tf("Go to Artist: %s", ar.Name)).OnClick(func() {
					a.openArtist(lib.id, ar.ID)
				})
			}
		}
		if al.ID != "" && lib.can("album") {
			m.Item(Tf("Go to Album: %s", al.Name)).OnClick(func() {
				a.openPage(route{page: pageAlbum, src: lib.id, id: al.ID})
			})
		}
	}
}
