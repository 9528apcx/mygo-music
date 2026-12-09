package app

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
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
		trimCache(lib.albums, 24, id)
	}
	if d.album != nil || d.loading {
		return
	}
	d.loading, d.err = true, ""
	bump(lib.pageRev)
	go func() {
		al, err := answered(lib.src.Album(id))
		a.post(func() {
			d.loading = false
			if err != nil {
				d.err = a.problem(lib, err, T("Couldn't load this album"))
				bump(lib.pageRev)
				return
			}
			if slices.ContainsFunc(lib.savedAlbums, func(saved music.Album) bool { return saved.ID == id }) {
				al.Album.Saved = true
			}
			d.album = al
			bump(lib.pageRev)
		})
	}()
}

func (a *app) albumPage() {
	id := a.route.Peek().id
	lib := a.library
	if lib.albums[id] == nil {
		a.loadAlbum(lib, id)
	}
	ui.Dynamic(func() {
		lib.pageRev.Get()
		d := lib.albums[id]
		if d == nil || d.album == nil {
			if d != nil && !d.loading {
				a.centered(d.err, func() { a.loadAlbum(lib, id) })
				return
			}
			s := a.pageShimmer()
			a.trackSkeleton(s, false, func() { a.playlistHeaderSkeleton(s) })
			return
		}
		source, _ := lib.src.(music.AlbumCommentSource)
		if !d.album.HasComments {
			source = nil
		}
		if source == nil && d.tab == collectionDiscussion {
			d.tab = collectionSongs
		}
		d.collectionCommentState.init()
		top, _ := a.insets()
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.MinHeight(0), style.Padding(top+pageGap, 0, 0, 0)).Children(func() {
			ui.Column().Key("album-header").Style(style.Padding(0, pagePad-12, 0, pagePad-12)).Children(func() {
				a.albumHeader(d)
				total := func() *int {
					d.collectionCommentState.rev.Get()
					if d.commentsTotal != nil {
						return d.commentsTotal
					}
					return d.album.CommentCount
				}
				a.collectionTabs(lib, &d.tab, len(d.album.Tracks), total, source != nil, T("Album Details"))
			})
			if d.tab == collectionSongs {
				a.trackRows(d.album.Tracks, false, nil)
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
				a.collectionComments(lib, id, &d.collectionCommentState, actions)
				return
			}
			a.collectionDescription(d.album.Description, T("No album description"))
		})
	})
}

func (a *app) collectionTabs(lib *library, active *int, songs int, totalFn func() *int, hasComments bool, details string) {
	p := a.pal
	tabs := []struct {
		label string
		kind  int
	}{
		{T("Songs"), collectionSongs},
		{T("Comments"), collectionDiscussion},
		{details, collectionDetails},
	}
	ui.Row().Key("tabs").Role(ui.RoleTabList).Style(style.Gap(14), style.Padding(0, 0, 14, 0)).Children(func() {
		for _, item := range tabs {
			tab := item.kind
			if tab == collectionDiscussion && !hasComments {
				continue
			}
			selected := *active == tab
			hovered := ui.NewSignal(false)
			fgFn := func() style.Color {
				if selected || hovered.Get() {
					return p.text
				}
				return p.muted
			}
			weight := style.Weight(400)
			if selected {
				weight = 700
			}
			button := ui.ButtonBase().Key(tab).Role(ui.RoleTab).Label(item.label).AccessSelected(selected).Style(
				style.Direction(style.Vertical), style.Gap(5), style.Padding(5, 8, 0, 8), style.Align(style.Center),
			).OnHover(func(in bool) { hovered.Set(in) })
			button.Children(func() {
				ui.Row().Style(style.Gap(4), style.Align(style.Start)).Children(func() {
					ui.Text(item.label).Style(style.FontSize(15), style.FontWeight(weight), style.TextColor(fgFn))
					switch tab {
					case collectionSongs:
						ui.Text(strconv.Itoa(songs)).Style(style.FontSize(11), style.TextColor(fgFn))
					case collectionDiscussion:
						ui.Show(func() bool { return totalFn != nil && totalFn() != nil }, func() {
							ui.Text(func() string {
								if t := totalFn(); t != nil {
									return strconv.Itoa(*t)
								}
								return ""
							}).Style(style.FontSize(11), style.TextColor(fgFn))
						})
					}
				})
				line := ui.Box().Style(style.Width(16), style.Height(2), style.Radius(1))
				if selected {
					line.Style(style.Background(p.accent))
				}
			})
			button.OnClick(func() {
				if !selected {
					*active = tab
					a.pageScroll.ScrollTo(0, 0)
					bump(lib.pageRev)
					bump(lib.plRev)
				}
			})
		}
	})
}

func (a *app) albumHeader(d *albumData) {
	c := ui.Current()
	sz := c.Size()
	p := a.pal
	lib := a.library
	al := &d.album.Album
	tracks := d.album.Tracks
	coverSizeFn := func() style.Length {
		if sz.Get().Width < 940 {
			return 192
		}
		return 212
	}
	ui.Row().Style(style.Gap(28), style.Align(style.End), style.Padding(0, 0, 26, 0)).Children(func() {
		ui.Box().Style(style.Width(coverSizeFn), style.Height(coverSizeFn), style.Radius(14), style.Shadow(style.BoxShadow{X: 0, Y: 18, Blur: 40, Spread: -10, Color: p.cardShade})).Children(func() {
			a.coverFill(al.ImageURL, 600, 14)
		})
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(8)).Children(func() {
			ui.Text(T("Album")).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(p.accent))
			ui.Text(al.Name).Style(style.FontSize(30), style.FontWeight(800), style.LetterSpacing(-0.6), style.MaxLines(2), style.LineHeight(1.2)).
				Selectable().ContextMenu(func(m *ui.Menu) {
				m.Item(T("Copy Album Name")).OnClick(func() {
					copyText(al.Name)
				})
				m.Separator()
				m.EditItems()
			})
			ui.RichText(func() {
				for i, ar := range al.Artists {
					if i > 0 {
						ui.Text(", ")
					}
					if ar.ID != "" && a.can("artist") {
						a.link(ar.Name, p.muted, p.text, route{page: pageArtist, id: ar.ID})
					} else {
						ui.Text(ar.Name).Key(i).ContextMenu(artistNameMenu(ar.Name))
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
				ui.Text(sep + strings.Join(meta, " · "))
			}).Style(style.FontSize(13), style.TextColor(p.muted))
			ui.Row().Style(style.Wrap(true), style.Gap(10), style.Align(style.Center), style.Margin(10, 0, 0, 0)).Children(func() {
				a.playButtons(tracks)
				if a.can("saveAlbum") {
					pillButtonDyn(
						func() *ui.SVG {
							lib.pageRev.Get()
							if al.Saved {
								return iconCheck
							}
							return iconPlus
						},
						func() string {
							lib.pageRev.Get()
							if al.Saved {
								return T("Saved")
							}
							return TC("Save", "library")
						},
						p.subtle, p.text,
					).Key("save-album").OnClick(func() {
						a.toggleAlbumSaved(lib, d)
					})
				}
				if writer := noteWriter(lib); writer != nil && al.ID != "" && !strings.HasPrefix(al.ID, "show:") {
					pillButton(iconShare, "", p.subtle, p.text).Key("share-note").Style(
						style.Width(36), style.Padding(0, 0, 0, 0), style.Justify(style.Center),
					).Label(T("Share to Music Notes")).OnClick(func() {
						a.openMusicNote(lib, writer, "album", al.ID, al.Name)
					})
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
	bump(lib.pageRev)
	id := al.ID
	go func() {
		err := lib.src.SaveAlbum(id, save)
		a.post(func() {
			d.saving = false
			if err != nil {
				al.Saved = !save
				bump(lib.pageRev)
				a.actionFailed(lib, err, T("That didn't work. Try again later."))
				return
			}
			// Their page lists it, or doesn't, once it loads anew.
			lib.forgetSavedAlbums()
			bump(lib.pageRev)
			if r := a.route.Peek(); r.page == pageSavedAlbums && r.src == lib.id {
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
	bump(lib.pageRev)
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
				bump(lib.pageRev)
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
			bump(lib.pageRev)
		})
	}()
}

// savedAlbumsPage lists the albums the listener saved.
func (a *app) savedAlbumsPage() {
	lib := a.library
	a.scrollPage(func() {
		ui.Box().Style(style.Padding(0, 12, 0, 12)).Children(func() { a.heading(a.builtinTitle("savedAlbums"), "") })
		ui.Dynamic(func() {
			lib.pageRev.Get()
			ui.Box().Style(style.Padding(0, 12, 0, 12)).Children(func() { a.albumGrid(lib.savedAlbums) })
			if lib.savedAlbumsPaged.loaded && len(lib.savedAlbums) == 0 {
				a.empty(T("Albums you save will show here"))
			}
		})
		a.pageFoot(func() paged { lib.pageRev.Get(); return lib.savedAlbumsPaged }, func() { a.loadSavedAlbums(lib, false) })
	})
}

// albumGrid shows albums as cards, each opening its page.
func (a *app) albumGrid(albums []music.Album) {
	ui.Box().Style(
		style.Dynamic(func() style.Attr { return style.Columns(style.Repeat(a.columns(156), style.Fr(1))) }),
		style.GapX(20), style.GapY(28),
	).Children(func() {
		for i := range albums {
			a.albumCard(&albums[i])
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
func (a *app) albumCard(al *music.Album) {
	p := a.pal
	id := al.ID
	hovered := ui.NewSignal(false)
	card := ui.ButtonBase().Key(id).Style(style.Direction(style.Vertical), style.Gap(10), style.Align(style.Stretch), style.Justify(style.Start)).FocusRing(false).Label(al.Name)
	card.OnHover(func(in bool) { hovered.Set(in) })
	card.Children(func() {
		art := ui.Box().Style(
			style.AspectRatio(1), style.Radius(10),
			style.Dynamic(func() style.Attr {
				if hovered.Get() {
					return style.Of(
						style.Y(-3),
						style.Shadow(style.BoxShadow{X: 0, Y: 12, Blur: 28, Spread: -6, Color: p.cardShade}),
					)
				}
				return style.Of(
					style.Y(0),
					style.Shadow(style.BoxShadow{X: 0, Y: 2, Blur: 8, Spread: -2, Color: p.cardShade}),
				)
			}),
			cardLiftAnim,
		)
		art.Children(func() { a.coverFill(al.ImageURL, 400, 10) })
		ui.Text(al.Name).Style(style.FontSize(13), style.FontWeight(500), style.MaxLines(2), style.LineHeight(1.35))
		r := a.route.Peek()
		var meta []string
		if r.page != pageArtist && len(al.Artists) > 0 {
			meta = append(meta, artistNames(al.Artists))
		}
		chartEdition := r.page == pageBrowse && strings.HasPrefix(r.id, "chart-entry?") && al.TrackCount > 0
		if len(al.Released) >= 4 && !chartEdition {
			meta = append(meta, al.Released[:4])
		}
		ui.Text(strings.Join(meta, " · ")).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true), style.Margin(-6, 0, 0, 0))
		if chartEdition {
			edition := i18n.Songs(al.TrackCount)
			if al.Released != "" {
				edition += " · " + al.Released
			}
			ui.Text(edition).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true), style.Margin(-8, 0, 0, 0))
		}
	})
	card.OnClick(func() {
		if a.can("album") {
			a.open(route{page: pageAlbum, id: id})
		}
	})
}
