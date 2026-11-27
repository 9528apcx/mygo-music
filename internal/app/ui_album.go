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
	tab           int
	album         *music.AlbumPage
	loading       bool
	saving        bool
	err           string
	comments      []music.Comment
	commentsPaged paged
	commentComposer
	likesPending map[string]bool
}

const (
	albumSongs = iota
	albumComments
	albumDetails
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
	top, bottom := a.insets(c)
	ui.Column(c).Grow(1).MinHeight(0).Padding(top+pageGap, 0, 0, 0).Children(func() {
		ui.Column(c.Key("album-header")).PaddingX(pagePad - 12).Children(func() {
			a.albumHeader(c, d)
			a.albumTabs(c.Key("tabs"), d, source != nil)
		})
		if d.tab == albumSongs {
			a.trackRows(c, d.album.Tracks, false, nil)
			return
		}

		writer, canPost := source.(music.AlbumCommentWriter)
		canPost = canPost && lib.src.Can("postAlbumComment")
		if d.tab == albumComments && canPost {
			ui.Column(c.Key("composer")).PaddingX(pagePad - 12).Children(func() {
				p := a.pal
				commentBox(c, &d.commentComposer, p.text, p.muted, p.hover.Over(p.bg), d.commentsPaged.loading, func(text, replyID string) {
					a.postAlbumComment(lib, d, writer, id, text, replyID)
				})
			})
		}

		// Only the active tab's body scrolls, so its navigation and composer stay reachable.
		ui.Scroll(c.Key(d.tab)).TrackScroll(&a.pageScroll).Grow(1).MinHeight(0).Padding(0, pagePad-12, bottom+32, pagePad-12).ScrollbarInsets(0, 0, bottom, 0).Children(func() {
			defer a.endMark(c)
			if d.tab == albumComments {
				a.albumCommentList(c.Key("comment-list"), lib, d, id, source, canPost)
			} else if text := strings.TrimSpace(d.album.Description); text != "" {
				ui.Text(c.Key("description"), text).FontSize(14).LineHeight(1.5).TextColor(a.pal.muted)
			} else {
				a.empty(c, T("No album description"))
			}
		})
	})
}

func (a *app) albumTabs(c *ui.Context, d *albumData, hasComments bool) {
	p := a.pal
	songs := len(d.album.Tracks)
	tabs := []struct {
		label string
		total *int
	}{
		{T("Songs"), &songs}, {T("Comments"), d.album.CommentCount}, {T("Album Details"), nil},
	}
	ui.Row(c).Role(ui.RoleTabList).Gap(14).Padding(0, 0, 14, 0).Children(func() {
		for tab, item := range tabs {
			if tab == albumComments && !hasComments {
				continue
			}
			selected := d.tab == tab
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
				d.tab = tab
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

func (a *app) albumCommentList(c *ui.Context, lib *library, d *albumData, id string, source music.AlbumCommentSource, canPost bool) {
	pg := &d.commentsPaged
	next := func() {
		pg.loading, pg.err = true, ""
		offset := len(d.comments)
		go func() {
			page, err := answered(source.AlbumComments(id, offset))
			a.post(func() {
				pg.loading = false
				if err != nil {
					pg.err = a.problem(lib, err, T("Couldn't load comments"))
					return
				}
				d.comments = append(d.comments, page.Comments...)
				if page.Total > 0 || len(d.comments) == 0 {
					d.album.CommentCount = &page.Total
				}
				pg.loaded, pg.more = true, page.More && len(page.Comments) > 0
			})
		}()
	}
	if !pg.loaded && !pg.loading && pg.err == "" {
		next()
	}
	liker, canLike := source.(music.AlbumCommentLiker)
	canLike = canLike && lib.src.Can("likeAlbumComment")
	for i := range d.comments {
		a.albumCommentRow(c.Key(i), lib, d, &d.comments[i], canPost, liker, canLike)
	}
	switch {
	case pg.loading:
		a.empty(c, T("Loading…"))
	case pg.err != "":
		ui.Text(c, pg.err).TextColor(a.pal.muted)
		if pillButton(c.Key("retry"), nil, T("Retry"), ui.Transparent, a.pal.muted).Disabled(d.posting).Clicked() {
			next()
		}
	case pg.more:
		if pillButton(c.Key("more"), nil, T("Load More"), ui.Transparent, a.pal.muted).Disabled(d.posting).Clicked() {
			next()
		}
	case pg.loaded && len(d.comments) == 0:
		a.empty(c, T("No comments yet"))
	}
}

func (a *app) albumCommentRow(c *ui.Context, lib *library, d *albumData, cm *music.Comment, canPost bool, liker music.AlbumCommentLiker, canLike bool) {
	p := a.pal
	ui.Row(c).Gap(14).Padding(16, 0, 10, 0).BorderWidth(0, 0, 1, 0).BorderColor(p.hairline).AlignItems(ui.Start).Children(func() {
		a.avatar(c.Key("avatar"), cm.AvatarURL, 36, p.hover.Over(p.bg))
		ui.Column(c.Key("body")).Grow(1).Shrink(1).MinWidth(0).Gap(6).Children(func() {
			ui.Text(c, cm.Author).FontSize(14).FontWeight(600).TextColor(p.text)
			ui.Text(c, cm.Text).FontSize(15).LineHeight(1.5).TextColor(p.text)
			ui.Row(c.Key("meta")).Gap(6).AlignItems(ui.Center).Children(func() {
				if cm.Time > 0 {
					ui.Text(c, i18n.Date(time.UnixMilli(cm.Time).Local())).FontSize(12).TextColor(p.muted)
				}
				ui.Spacer(c)
				if a.commentLike(c.Key("like"), cm, p.muted, canLike, d.likesPending[cm.ID]) {
					albumID, commentID := d.album.Album.ID, cm.ID
					a.toggleCommentLike(lib, cm, &d.likesPending,
						func() *music.Comment { return findComment(d.comments, commentID) },
						func(on bool) error { return liker.LikeAlbumComment(albumID, commentID, on) })
				}
				if canPost {
					a.commentReplyButton(c.Key("reply"), lib, &d.commentComposer, cm, p.muted)
				}
			})
		})
	})
}

func (a *app) postAlbumComment(lib *library, d *albumData, writer music.AlbumCommentWriter, id, text, replyID string) {
	if lib.signedOut() {
		a.promptSignIn(lib)
		return
	}
	d.posting = true
	go func() {
		_, err := writer.PostAlbumComment(id, text, replyID)
		a.post(func() {
			d.posting = false
			if err != nil {
				a.actionFailed(lib, err, T("Couldn't post your comment. Try again later."))
				return
			}
			d.sent(replyID)
			d.comments, d.commentsPaged = nil, paged{}
		})
	}()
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
				a.loadSavedAlbums(lib)
			}
		})
	}()
}

// loadSavedAlbums loads the next page of the albums the listener saved.
func (a *app) loadSavedAlbums(lib *library) {
	if lib.savedAlbumsPaged.loading {
		return
	}
	lib.savedAlbumsPaged.loading, lib.savedAlbumsPaged.err = true, ""
	offset, generation := len(lib.savedAlbums), lib.savedAlbumsGeneration
	go func() {
		page, err := answered(lib.src.SavedAlbums(offset))
		a.post(func() {
			if lib.savedAlbumsGeneration != generation {
				return
			}
			lib.savedAlbumsPaged.loading = false
			if err != nil {
				lib.savedAlbumsPaged.err = a.problem(lib, err, T("Couldn't load your albums"))
				return
			}
			lib.savedAlbums = append(lib.savedAlbums, page.Albums...)
			for _, al := range page.Albums {
				if d := lib.albums[al.ID]; d != nil && d.album != nil && !d.saving {
					d.album.Album.Saved = true
				}
			}
			lib.savedAlbumsPaged.loaded, lib.savedAlbumsPaged.more = true, page.More && len(page.Albums) > 0
		})
	}()
}

// savedAlbumsPage lists the albums the listener saved.
func (a *app) savedAlbumsPage(c *ui.Context) {
	lib := a.library
	a.scrollPage(c, func() {
		ui.Box(c).PaddingX(12).Children(func() { a.heading(c, a.builtinTitle("savedAlbums"), "") })
		ui.Box(c).PaddingX(12).Children(func() { a.albumGrid(c, lib.savedAlbums) })
		a.pageFoot(c, &lib.savedAlbumsPaged, func() { a.loadSavedAlbums(lib) })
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
		if len(al.Released) >= 4 {
			meta = append(meta, al.Released[:4])
		}
		ui.Text(c, strings.Join(meta, " · ")).FontSize(12).TextColor(p.muted).SingleLine().Margin(-6, 0, 0, 0)
	})
	if card.Clicked() && a.can("album") {
		a.open(route{page: pageAlbum, id: al.ID})
	}
}
