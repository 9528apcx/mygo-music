package app

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// albumData is what the app has of an album.
type albumData struct {
	tab     int
	album   *music.AlbumPage
	loading bool
	saving  bool
	err     string
	collectionCommentState
}

const (
	collectionSongs = iota
	collectionDiscussion
	collectionDetails
)

func (a *app) loadAlbum(lib *library, id string) {
	d := lib.albums[id]
	if d == nil {
		d = &albumData{}
		lib.albums[id] = d
	}
	if d.album != nil || d.loading {
		return
	}
	d.loading, d.err = true, ""
	go func() {
		al, err := answered(lib.src.Album(id))
		a.post(func() {
			d.loading = false
			if err != nil {
				d.err = a.problem(lib, err, T("Couldn't load this album"))
				return
			}
			if slices.ContainsFunc(lib.savedAlbums, func(saved music.Album) bool { return saved.ID == id }) {
				al.Album.Saved = true
			}
			d.album = al
		})
	}()
}

func (a *app) albumPage(c *ui.Context) {
	id := a.route.id
	lib := a.library
	d := a.albums[id]
	if d == nil {
		a.loadAlbum(lib, id)
		d = a.albums[id]
	}
	if d.album == nil {
		if !d.loading {
			a.centered(c, d.err, func() { a.loadAlbum(lib, id) })
			return
		}
		s := a.pageShimmer(c)
		a.trackSkeleton(c, s, false, func(c *ui.Context) { a.playlistHeaderSkeleton(c, s) })
		return
	}
	source, _ := lib.src.(music.AlbumCommentSource)
	if !d.album.HasComments {
		source = nil
	}
	if source == nil && d.tab == collectionDiscussion {
		d.tab = collectionSongs
	}
	top, _ := a.insets(c)
	ui.Column(c).Grow(1).MinHeight(0).Padding(top+pageGap, 0, 0, 0).Children(func() {
		ui.Column(c.Key("album-header")).PaddingX(pagePad - 12).Children(func() {
			a.albumHeader(c, d)
			total := d.commentsTotal
			if total == nil {
				total = d.album.CommentCount
			}
			a.collectionTabs(c.Key("tabs"), &d.tab, len(d.album.Tracks), total, source != nil, T("Album Details"))
		})
		if d.tab == collectionSongs {
			a.trackRows(c, d.album.Tracks, false, nil)
			return
		}

		if d.tab == collectionDiscussion {
			actions := collectionCommentActions{load: source.AlbumComments}
			if writer, ok := source.(music.AlbumCommentWriter); ok && lib.src.Can("postAlbumComment") {
				actions.post = writer.PostAlbumComment
			}
			if liker, ok := source.(music.AlbumCommentLiker); ok && lib.src.Can("likeAlbumComment") {
				actions.like = liker.LikeAlbumComment
			}
			a.collectionComments(c, lib, id, &d.collectionCommentState, actions)
			return
		}
		a.collectionDescription(c, d.album.Description, T("No album description"))

	})
}

func (a *app) collectionTabs(c *ui.Context, active *int, songs int, total *int, hasComments bool, details string) {
	p := a.pal
	tabs := []struct {
		label string
		total *int
	}{
		{T("Songs"), &songs}, {T("Comments"), total}, {details, nil},
	}
	ui.Row(c).Role(ui.RoleTabList).Gap(14).Padding(0, 0, 14, 0).Children(func() {
		for tab, item := range tabs {
			if tab == collectionDiscussion && !hasComments {
				continue
			}
			selected := *active == tab
			fg, weight := p.muted, 400
			if selected {
				fg, weight = p.text, 700
			}
			button := ui.ButtonBase(c.Key(tab)).Role(ui.RoleTab).Label(item.label).AccessSelected(selected).Column().Gap(5).Padding(5, 8, 0, 8).AlignItems(ui.Center)
			if button.Hovered() {
				fg = p.text
			}
			button.Children(func() {
				ui.Row(c).Gap(4).AlignItems(ui.Start).Children(func() {
					ui.Text(c, item.label).FontSize(15).FontWeight(weight).TextColor(fg)
					if item.total != nil {
						ui.Text(c, strconv.Itoa(*item.total)).FontSize(11).TextColor(fg)
					}
				})
				line := ui.Box(c).Size(16, 2).Radius(1)
				if selected {
					line.Background(p.accent)
				}
			})
			if button.Clicked() && !selected {
				*active = tab
				a.pageScroll.ScrollTo(0, 0, ui.Animation{})
				a.trackList.ScrollTo(0, ui.Start)
			}
		}
	})
}

func (a *app) albumHeader(c *ui.Context, d *albumData) {
	p := a.pal
	al := &d.album.Album
	tracks := d.album.Tracks
	coverSize := float32(212)
	if w, _ := c.Size(); w < 940 {
		coverSize = 192
	}
	ui.Row(c).Gap(28).AlignItems(ui.End).Padding(0, 0, 26, 0).Children(func() {
		ui.Box(c).Size(coverSize, coverSize).Radius(14).Shadow(0, 18, 40, -10, p.cardShade).Children(func() {
			a.coverFill(c, al.ImageURL, 600, 14)
		})
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(8).Children(func() {
			ui.Text(c, T("Album")).FontSize(12).FontWeight(600).TextColor(p.accent)
			ui.Text(c, al.Name).FontSize(30).FontWeight(800).LetterSpacing(-0.6).MaxLines(2).LineHeight(1.2).
				Selectable().ContextMenu(func(m *ui.Menu) {
				if m.Item(T("Copy Album Name")).Chosen() {
					copyText(al.Name)
				}
				m.Separator()
				m.EditItems()
			})
			ui.RichText(c).FontSize(13).TextColor(p.muted).Children(func() {
				for i, ar := range al.Artists {
					if i > 0 {
						ui.Text(c, ", ")
					}
					if ar.ID != "" && a.can("artist") {
						a.link(c.Key(i), ar.Name, p.muted, p.text, route{page: pageArtist, id: ar.ID})
					} else {
						ui.Text(c.Key(i), ar.Name).ContextMenu(artistNameMenu(ar.Name))
					}
				}
				meta := []string{i18n.Songs(len(tracks))}
				var duration int64
				for _, track := range tracks {
					if track.Duration <= 0 {
						duration = 0
						break
					}
					duration += track.Duration
				}
				if duration > 0 {
					meta = append(meta, clock(time.Duration(duration)*time.Millisecond))
				}
				if al.Released != "" {
					meta = append([]string{al.Released}, meta...)
				}
				sep := ""
				if len(al.Artists) > 0 {
					sep = " · "
				}
				ui.Text(c, sep+strings.Join(meta, " · "))
			})
			ui.Row(c).Wrap().Gap(10).AlignItems(ui.Center).Margin(10, 0, 0, 0).Children(func() {
				a.playButtons(c, tracks)
				buttonBG := p.hover.Over(p.bg)
				if a.can("saveAlbum") {
					icon, label := iconPlus, TC("Save", "library")
					if al.Saved {
						icon, label = iconCheck, T("Saved")
					}
					if pillButton(c.Key("save"), icon, label, buttonBG, p.text).Clicked() {
						a.toggleAlbumSaved(a.library, d)
					}
				}
				if writer := noteWriter(a.library); writer != nil && al.ID != "" && !strings.HasPrefix(al.ID, "show:") {
					if pillButton(c.Key("share-note"), iconShare, "", buttonBG, p.text).Width(36).PaddingX(0).Justify(ui.Center).
						Label(T("Share to Music Notes")).Clicked() {
						a.openMusicNote(a.library, writer, "album", al.ID, al.Name)
					}
				}
			})
		})
	})
}

// toggleAlbumSaved saves an album or lets it go, at once in the app and then
// with its source, going back if it refuses.
func (a *app) toggleAlbumSaved(lib *library, d *albumData) {
	if lib.signedOut() {
		a.promptSignIn(lib)
		return
	}
	if d.saving {
		return
	}
	al := &d.album.Album
	save := !al.Saved
	al.Saved, d.saving = save, true
	id := al.ID
	go func() {
		err := lib.src.SaveAlbum(id, save)
		a.post(func() {
			d.saving = false
			if err != nil {
				al.Saved = !save
				a.actionFailed(lib, err, T("That didn't work. Try again later."))
				return
			}
			// Their page lists it, or doesn't, once it loads anew.
			lib.forgetSavedAlbums()
			if a.route.page == pageSavedAlbums && a.route.src == lib.id {
				a.loadSavedAlbums(lib, false)
			}
		})
	}()
}

// loadSavedAlbums loads the next page or updates the portion already shown.
func (a *app) loadSavedAlbums(lib *library, refresh bool) {
	if lib.savedAlbumsPaged.loading {
		return
	}
	lib.savedAlbumsPaged.loading, lib.savedAlbumsPaged.err = true, ""
	loaded, generation := len(lib.savedAlbums), lib.savedAlbumsGeneration
	offset := loaded
	if refresh {
		offset = 0
	}
	go func() {
		var albums []music.Album
		var more bool
		var err error
		for {
			var page *music.AlbumList
			page, err = answered(lib.src.SavedAlbums(offset + len(albums)))
			if err != nil {
				break
			}
			albums = append(albums, page.Albums...)
			more = page.More && len(page.Albums) > 0
			if !refresh || !more || len(albums) >= loaded {
				break
			}
		}
		a.post(func() {
			if lib.savedAlbumsGeneration != generation {
				return
			}
			lib.savedAlbumsPaged.loading = false
			if err != nil {
				if !refresh {
					lib.savedAlbumsPaged.err = a.problem(lib, err, T("Couldn't load your albums"))
				}
				return
			}
			if refresh {
				// Only a complete list can confirm an album was removed.
				if !more {
					for _, al := range lib.savedAlbums {
						if d := lib.albums[al.ID]; d != nil && d.album != nil && !d.saving {
							d.album.Album.Saved = false
						}
					}
				}
				lib.savedAlbums = albums
			} else {
				lib.savedAlbums = append(lib.savedAlbums, albums...)
			}
			for _, al := range albums {
				if d := lib.albums[al.ID]; d != nil && d.album != nil && !d.saving {
					d.album.Album.Saved = true
				}
			}
			lib.savedAlbumsPaged.loaded, lib.savedAlbumsPaged.more = true, more
		})
	}()
}

// savedAlbumsPage lists the albums the listener saved.
func (a *app) savedAlbumsPage(c *ui.Context) {
	lib := a.library
	a.scrollPage(c, func() {
		ui.Box(c).PaddingX(12).Children(func() { a.heading(c, a.builtinTitle("savedAlbums"), "") })
		ui.Box(c).PaddingX(12).Children(func() { a.albumGrid(c, lib.savedAlbums) })
		a.pageFoot(c, &lib.savedAlbumsPaged, func() { a.loadSavedAlbums(lib, false) })
		if lib.savedAlbumsPaged.loaded && len(lib.savedAlbums) == 0 {
			a.empty(c, T("Albums you save will show here"))
		}
	})
}

// albumGrid shows albums as cards, each opening its page.
func (a *app) albumGrid(c *ui.Context, albums []music.Album) {
	ui.Grid(c).Columns(a.columns(c, 156)).GapX(20).GapY(28).Children(func() {
		for i := range albums {
			a.albumCard(c.Key(albums[i].ID), &albums[i])
		}
	})
}

// artistNames joins the names of an album's artists.
func artistNames(artists []music.Artist) string {
	names := make([]string, len(artists))
	for i, ar := range artists {
		names[i] = ar.Name
	}
	return strings.Join(names, ", ")
}

// albumCard is an album's cover, lifting under the pointer, over its name
// and the year it came out.
func (a *app) albumCard(c *ui.Context, al *music.Album) {
	p := a.pal
	card := ui.ButtonBase(c).Column().Gap(10).AlignItems(ui.Stretch).FocusRing(false).Label(al.Name)
	hovered := card.Hovered()
	card.Children(func() {
		art := ui.Box(c).AspectRatio(1).Radius(10)
		lift := ui.Pose{}
		if hovered {
			lift = ui.Pose{Y: -3}
			art.Shadow(0, 12, 28, -6, p.cardShade)
		} else {
			art.Shadow(0, 2, 8, -2, p.cardShade)
		}
		art.AnimatePose(lift, ui.Snappy)
		art.Children(func() { a.coverFill(c, al.ImageURL, 400, 10) })
		ui.Text(c, al.Name).FontSize(13).FontWeight(500).MaxLines(2).LineHeight(1.35)
		var meta []string
		if a.route.page != pageArtist && len(al.Artists) > 0 {
			meta = append(meta, artistNames(al.Artists))
		}
		chartEdition := a.route.page == pageBrowse && strings.HasPrefix(a.route.id, "chart-entry?") && al.TrackCount > 0
		if len(al.Released) >= 4 && !chartEdition {
			meta = append(meta, al.Released[:4])
		}
		ui.Text(c, strings.Join(meta, " · ")).FontSize(12).TextColor(p.muted).SingleLine().Margin(-6, 0, 0, 0)
		if chartEdition {
			edition := i18n.Songs(al.TrackCount)
			if al.Released != "" {
				edition += " · " + al.Released
			}
			ui.Text(c, edition).FontSize(12).TextColor(p.muted).SingleLine().Margin(-8, 0, 0, 0)
		}
	})
	if card.Clicked() && a.can("album") {
		a.open(route{page: pageAlbum, id: al.ID})
	}
}
