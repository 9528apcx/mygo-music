package app

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// commentState is the comments of the song or episode Now Playing shows,
// loaded a page at a time as they scroll, for a source that has them.
type commentState struct {
	track   string // whose comments they are: its source and ID
	lib     *library
	id      string // its ID
	list    []music.Comment
	total   int
	more    bool
	loaded  bool
	loading bool
	err     string
	scroll  *ui.ScrollState
	commentComposer
	likesPending map[string]bool
	rev          *ui.Signal[int]
}

func (cs *commentState) init() {
	if cs.scroll == nil {
		cs.scroll = ui.NewScrollState()
	}
	cs.commentComposer.init()
	if cs.rev == nil {
		cs.rev = ui.NewSignal(0)
	}
}

// commentsFor makes the comments those of tr, loading their first page
// once it changed: Now Playing does it as it shows, for the count on the
// pane's tab.
func (a *app) commentsFor(tr *music.Track) *commentState {
	cs := &a.comments
	cs.init()
	if key := tr.Source + "\x00" + tr.ID; cs.track != key {
		rev := cs.rev
		comp := cs.commentComposer
		comp.draft.Set("")
		comp.replyDraft.Set("")
		comp.replyID, comp.replyAuthor, comp.posting, comp.focus = "", "", false, false
		bump(comp.rev)
		*cs = commentState{
			track:           key,
			lib:             a.trackLib(tr),
			id:              tr.ID,
			scroll:          ui.NewScrollState(),
			commentComposer: comp,
			rev:             rev,
		}
		bump(cs.rev)
		if cs.lib.can("comments") {
			a.loadComments()
		}
	}
	return cs
}

// loadComments loads the next page of comments.
func (a *app) loadComments() {
	cs := &a.comments
	if cs.loading || cs.lib == nil {
		return
	}
	lib, track, id, offset := cs.lib, cs.track, cs.id, len(cs.list)
	cs.loading, cs.err = true, ""
	bump(cs.rev)
	go func() {
		page, err := answered(lib.src.Comments(id, offset))
		a.post(func() {
			if cs.track != track {
				return
			}
			cs.loading = false
			if err != nil {
				cs.err = a.problem(lib, err, T("Couldn't load the comments"))
				bump(cs.rev)
				return
			}
			cs.loaded = true
			// New comments shift the pages: those already shown come again.
			seen := make(map[string]bool, len(cs.list))
			for _, cm := range cs.list {
				seen[cm.ID] = true
			}
			for _, cm := range page.Comments {
				if !seen[cm.ID] {
					cs.list = append(cs.list, cm)
				}
			}
			cs.total, cs.more = page.Total, page.More && len(page.Comments) > 0
			if cs.total < len(cs.list) {
				cs.total = len(cs.list)
			}
			bump(cs.rev)
		})
	}()
}

// topComments are the comments most liked, for the quiet parts of a song.
func (cs *commentState) topComments() []*music.Comment {
	var top []*music.Comment
	for i := range cs.list {
		if cs.list[i].Likes > 0 {
			top = append(top, &cs.list[i])
		}
	}
	slices.SortStableFunc(top, func(x, y *music.Comment) int { return y.Likes - x.Likes })
	return top[:min(len(top), 10)]
}

// commentCount is the count the comments' tab shows: the last song's
// while the next one's loads, so that it rolls from one to the other.
func (a *app) commentCount() int {
	switch cs := &a.comments; {
	case cs.loaded:
		return cs.total
	case cs.err != "":
		return 0
	}
	return a.tabCount.n
}

// rollState tracks the count last shown on the comments' tab.
type rollState struct {
	n int
}

// rollCount shows the comments tab's count, rolling digits as it changes.
func (a *app) rollCount(fg func() style.Color) {
	text := ui.NewMemo(func() string {
		if a.comments.rev != nil {
			a.comments.rev.Get()
		}
		n := a.commentCount()
		a.tabCount.n = n
		if n > 0 {
			return " " + count(n)
		}
		return ""
	})
	roll := ui.Animation{Spring: ui.SpringOptions{Duration: 420 * time.Millisecond, Bounce: 0.15}}
	ui.Text(text.Get).Style(
		style.FontSize(13),
		style.FontWeight(600),
		style.FontFeatures("tnum"),
		style.TextColor(fg),
	).ContentTransition(ui.ContentTransition{Numeric: true, Animation: roll})
}

// count formats a count shortly, as people read it in the listener's language.
func count(n int) string { return i18n.Count(n) }

// commentsPane lists the comments of tr, which load on as they scroll into
// view, under a place to write one, if the source takes them.
func (a *app) commentsPane(tr *music.Track) {
	c := ui.Current()
	cs := &a.comments
	cs.init()
	lib := a.trackLib(tr)
	canReplyFn := func() bool {
		cs.rev.Get()
		_, ok := lib.src.(music.TrackCommentReplier)
		return ok && lib.src.Can("replyComment")
	}
	ui.Show(func() bool {
		cs.commentComposer.rev.Get()
		return lib.can("postComment") || canReplyFn() && cs.replyID != ""
	}, func() {
		ui.Column().Key("composer").Style(style.Padding(0, 8, 0, 0)).Children(func() {
			commentBox(&cs.commentComposer, white, white.Alpha(0.65), white.Alpha(0.14), func() bool { return false }, func(text, replyID string) {
				a.postComment(cs, text, replyID)
			})
		})
	})

	mode := ui.NewMemo(func() int {
		cs.rev.Get()
		if len(cs.list) > 0 {
			return 3
		}
		if cs.loading || !cs.loaded && cs.err == "" {
			return 0
		}
		if cs.err != "" {
			return 1
		}
		return 2
	})

	ui.DynamicOn(mode.Get, func(m int) {
		switch m {
		case 0:
			ui.Column().Style(style.Grow(1), style.Padding(4, 8, 0, 0), style.Gap(2)).Children(func() {
				s := npShimmer()
				s.text(13, 1.3).Style(style.Width(56), style.Margin(18, 12, 6, 12))
				commentSkeleton(s, 6)
			})
		case 1:
			ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(14)).Children(func() {
				ui.Text(func() string { cs.rev.Get(); return cs.err }).Style(style.FontSize(15), style.TextColor(white.Alpha(0.5)))
				pillButton(iconComment, T("Retry"), white.Alpha(0.14), white).OnClick(func() {
					a.loadComments()
				})
			})
		case 2:
			ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(14)).Children(func() {
				ui.Icon(iconComment).Style(style.Width(40), style.Height(40), style.TextColor(white.Alpha(0.3)))
				ui.Text(T("No comments yet")).Style(style.FontSize(17), style.FontWeight(600), style.TextColor(white.Alpha(0.45)))
			})
		case 3:
			now := c.Now()
			ids := ui.NewMemoFunc(func() []string {
				cs.rev.Get()
				out := make([]string, len(cs.list))
				for i := range cs.list {
					out[i] = cs.list[i].ID
				}
				return out
			}, slices.Equal)
			scroll := ui.ScrollView().Key("comments").Style(style.Grow(1), style.Padding(4, 8, 48, 0)).TrackScroll(cs.scroll)
			scroll.Children(func() {
				ui.Column().Style(style.Gap(2)).Children(func() {
					ui.For(ids, func(id string) string { return id }, func(id string) {
						if cm := cs.find(id); cm != nil {
							a.commentRow(*cm, now, canReplyFn)
						}
					})
					ui.Show(func() bool { cs.rev.Get(); return cs.loading }, func() {
						commentSkeleton(npShimmer(), 2)
					})
					foot := ui.Row().Key("foot").Style(style.Height(56), style.Align(style.Center), style.Justify(style.Center))
					foot.Children(func() {
						footMode := ui.NewMemo(func() int {
							cs.rev.Get()
							switch {
							case cs.loading:
								return 0
							case cs.err != "":
								return 1
							case !cs.more:
								return 2
							default:
								return 0
							}
						})
						ui.DynamicOn(footMode.Get, func(fm int) {
							switch fm {
							case 1:
								retry := ui.ButtonBase().Key("retry").Style(style.Padding(6, 14), style.Radius(999), style.Background(white.Alpha(0.1))).Label(T("Retry"))
								retry.Children(func() {
									ui.Text(T("Couldn't load. Click to try again.")).Style(style.FontSize(12.5), style.TextColor(white.Alpha(0.7)))
								})
								retry.OnClick(func() {
									a.loadComments()
								})
							case 2:
								ui.Text(T("That's all the comments")).Style(style.FontSize(12), style.TextColor(white.Alpha(0.35)))
							}
						})
					})
					inView := foot.InView(ui.InViewOptions{Margin: style.Pad(800, 0, 800, 0)})
					ui.Watch(func() bool {
						cs.rev.Get()
						return inView.Get() && cs.more && !cs.loading && cs.err == ""
					}, func(want, _ bool) {
						if want {
							a.loadComments()
						}
					})
				})
			})
		}
	})
}

// The two tabs share the composer, with a separate draft for the selected reply.
type commentComposer struct {
	draft, replyDraft    *ui.Signal[string]
	replyID, replyAuthor string
	posting, focus       bool
	rev                  *ui.Signal[int]
}

func (cs *commentComposer) init() {
	if cs.draft == nil {
		cs.draft = ui.NewSignal("")
	}
	if cs.replyDraft == nil {
		cs.replyDraft = ui.NewSignal("")
	}
	if cs.rev == nil {
		cs.rev = ui.NewSignal(0)
	}
}

func (cs *commentComposer) sent(replyID string) {
	cs.init()
	if replyID != "" {
		cs.replyID, cs.replyAuthor = "", ""
		cs.replyDraft.Set("")
	} else {
		cs.draft.Set("")
	}
	bump(cs.rev)
}

func commentBox(cs *commentComposer, fg, muted, surface style.Color, loading func() bool, submit func(text, replyID string)) {
	cs.init()
	replyKey := ui.NewMemo(func() string {
		cs.rev.Get()
		return cs.replyID
	})
	ui.DynamicOn(replyKey.Get, func(replyID string) {
		draft, placeholder := cs.draft, T("Write a comment…")
		if replyID != "" {
			draft, placeholder = cs.replyDraft, T("Write a reply…")
		}
		ui.Column().Style(style.Gap(4), style.Padding(8, 0, 12, 0)).Children(func() {
			if replyID != "" {
				label := T("Reply")
				if cs.replyAuthor != "" {
					label = Tf("Replying to %s", cs.replyAuthor)
				}
				ui.Text(label).Style(style.FontSize(12), style.TextColor(muted), style.SingleLine(true))
			}
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				doSubmit := func() {
					text := strings.TrimSpace(draft.Peek())
					if text != "" && !cs.posting && (loading == nil || !loading()) {
						submit(text, replyID)
					}
				}
				in := ui.TextInput(draft).Placeholder(placeholder).OnSubmit(doSubmit).
					Key("draft").Label(placeholder).
					Style(
						style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Height(36),
						style.Radius(10), style.BorderWidth(0), style.Background(surface),
						style.TextColor(fg), style.PlaceholderColor(muted),
					)
				if cs.focus {
					cs.focus = false
					in.AutoFocus(ui.FocusOptions{PreventScroll: true})
				}
				disabled := ui.NewMemo(func() bool {
					cs.rev.Get()
					busy := cs.posting || (loading != nil && loading())
					return busy || strings.TrimSpace(draft.Get()) == ""
				})
				send := pillButton(nil, T("Post"), surface, fg).Key("send").Disabled(disabled.Get).Style(
					style.Opacity(func() float32 {
						if disabled.Get() {
							return 0.5
						}
						return 1
					}),
				)
				send.OnClick(doSubmit)
				if replyID != "" {
					cancel := pillButton(nil, T("Cancel"), style.Transparent, muted).Key("cancel").
						Disabled(func() bool { cs.rev.Get(); return cs.posting })
					cancel.OnClick(func() {
						cs.sent(replyID)
						cs.focus = true
						bump(cs.rev)
					})
				}
			})
		})
	})
}

const commentActionSize = 16

func (a *app) commentReplyButton(lib *library, cs *commentComposer, id string, author func() string, color style.Color) {
	if id == "" {
		return
	}
	cs.init()
	b := iconButton(iconComment, commentActionSize, color, T("Reply")).Key("reply").
		Disabled(func() bool { cs.rev.Get(); return cs.posting })
	b.OnClick(func() {
		if lib.signedOut() {
			a.promptSignIn(lib)
			return
		}
		cs.replyID, cs.replyAuthor, cs.focus = id, author(), true
		bump(cs.rev)
	})
}

// postComment posts what the listener wrote, showing it first of the comments
// once the source took it.
func (a *app) postComment(cs *commentState, text, replyID string) {
	cs.init()
	lib, track, id := cs.lib, cs.track, cs.id
	if text == "" || cs.posting || lib == nil {
		return
	}
	if lib.signedOut() {
		a.promptSignIn(lib)
		return
	}
	cs.posting = true
	bump(cs.commentComposer.rev)
	bump(cs.rev)
	go func() {
		var cm *music.Comment
		var err error
		if replyID != "" {
			cm, err = lib.src.(music.TrackCommentReplier).ReplyComment(id, replyID, text)
		} else {
			cm, err = lib.src.PostComment(id, text)
		}
		a.post(func() {
			if cs.track != track {
				return
			}
			cs.posting = false
			bump(cs.commentComposer.rev)
			if err != nil {
				bump(cs.rev)
				a.actionFailed(lib, err, T("Couldn't post your comment. Try again later."))
				return
			}
			cs.sent(replyID)
			if cm != nil {
				cs.list = append([]music.Comment{*cm}, cs.list...)
				cs.total++
			}
			bump(cs.rev)
		})
	}()
}

// commentRow is a comment: who wrote it, what, when, and how many liked it,
// with a thumb to like it too.
func (a *app) commentRow(cm music.Comment, now time.Time, canReply func() bool) {
	ui.Row().Style(style.Padding(12), style.Gap(12), style.Radius(12), style.Align(style.Start)).Children(func() {
		a.avatar(cm.AvatarURL, 34, white.Alpha(0.1))
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(6)).Children(func() {
			a.commentAuthor(a.comments.lib, &cm, white.Alpha(0.6), white)
			ui.Text(cm.Text).Style(style.FontSize(15), style.LineHeight(1.55), style.TextColor(white.Alpha(0.92)))
			ui.Row().Key("comment-meta").Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				if cm.Time > 0 {
					ui.Text(i18n.Ago(time.UnixMilli(cm.Time), now)).Style(style.FontSize(11.5), style.TextColor(white.Alpha(0.38)))
				}
				cs := &a.comments
				lib, track, trackID, id := cs.lib, cs.track, cs.id, cm.ID
				color := white.Alpha(0.65)
				ui.Spacer()
				a.commentLikeButton(cs.rev, func() *music.Comment { return cs.find(id) }, color, lib.can("likeComment"), func() bool {
					return cs.likesPending[id]
				}, func() {
					if cur := cs.find(id); cur != nil {
						a.toggleCommentLike(lib, cur, &cs.likesPending, func() *music.Comment {
							if cs.track != track {
								return nil
							}
							return findComment(cs.list, id)
						}, func(on bool) error { return lib.src.LikeComment(trackID, id, on) }, func() { bump(cs.rev) })
					}
				})
				ui.Show(canReply, func() {
					a.commentReplyButton(lib, &cs.commentComposer, id, func() string {
						if cur := cs.find(id); cur != nil {
							return cur.Author
						}
						return cm.Author
					}, color)
				})
			})
		})
	})
}

func (a *app) commentAuthor(lib *library, cm *music.Comment, color, hover style.Color) {
	ui.RichText(func() {
		if cm.AuthorPage != "" && lib != nil && lib.can("browse") {
			a.link(cm.Author, color, hover, route{page: pageBrowse, src: lib.id, id: cm.AuthorPage})
		} else {
			ui.Text(cm.Author)
		}
	}).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(color), style.SingleLine(true))
}

// commentLikeButton uses the same borderless target and icon size as Reply.
func (a *app) commentLikeButton(rev *ui.Signal[int], get func() *music.Comment, fg style.Color, can bool, pending func() bool, onClick func()) {
	type likeSnap struct {
		id      string
		liked   bool
		likes   int
		pending bool
	}
	state := ui.NewMemo(func() likeSnap {
		if rev != nil {
			rev.Get()
		}
		cm := get()
		if cm == nil {
			return likeSnap{}
		}
		return likeSnap{id: cm.ID, liked: cm.Liked, likes: cm.Likes, pending: pending != nil && pending()}
	})
	initSt := state.Peek()
	canLike := can && initSt.id != ""
	if !canLike && initSt.likes == 0 {
		return
	}
	b := ui.ButtonBase().Key("like").Style(
		style.Height(commentActionSize+16),
		style.Width(func() style.Length {
			st := state.Get()
			if st.likes > 0 {
				n := count(st.likes)
				w := ui.ShapeText(n, style.Of(style.FontSize(12)), 0).Width
				return style.Length(commentActionSize + 20 + w)
			}
			return style.Length(commentActionSize + 16)
		}),
		style.Gap(4), style.Align(style.Center), style.Justify(style.Center),
		style.Radius(999),
		style.TextColor(func() style.Color {
			if state.Get().liked {
				return a.pal.accent
			}
			return fg
		}),
		style.Background(style.Transparent),
		style.Hover(style.Background(style.RGBA(128, 128, 128, 0.14))),
		style.Pressed(style.Scale(0.88)),
		roundBtnTransition,
	).Label(func() string {
		if state.Get().liked {
			return T("Unlike")
		}
		return T("Like")
	}).Disabled(func() bool {
		st := state.Get()
		return !can || st.id == "" || st.pending
	})
	b.Children(func() {
		ui.Icon(func() *ui.SVG {
			if state.Get().liked {
				return iconThumbFill
			}
			return iconThumb
		}).Style(style.Width(commentActionSize), style.Height(commentActionSize))
		ui.Show(func() bool { return state.Get().likes > 0 }, func() {
			ui.Text(func() string { return count(state.Get().likes) }).Style(style.FontSize(12), style.FontFeatures("tnum"))
		})
	})
	b.OnClick(onClick)
}

// Keep each comment's likes in order and bring back the old state if it fails.
func (a *app) toggleCommentLike(lib *library, cm *music.Comment, pending *map[string]bool, find func() *music.Comment, request func(bool) error, onChange func()) {
	if lib.signedOut() {
		a.promptSignIn(lib)
		return
	}
	if *pending == nil {
		*pending = make(map[string]bool)
	}
	queue, id := *pending, cm.ID
	if queue[id] {
		return
	}
	queue[id] = true
	was := cm.Liked
	setCommentLiked(cm, !was)
	if onChange != nil {
		onChange()
	}
	go func() {
		err := request(!was)
		a.post(func() {
			delete(queue, id)
			if err != nil {
				if current := find(); current != nil {
					setCommentLiked(current, was)
					a.actionFailed(lib, err, T("That didn't work. Try again later."))
				}
			}
			if onChange != nil {
				onChange()
			}
		})
	}()
}

// find returns the comment id, or nil.
func (cs *commentState) find(id string) *music.Comment {
	return findComment(cs.list, id)
}

func findComment(list []music.Comment, id string) *music.Comment {
	for i := range list {
		if list[i].ID == id {
			return &list[i]
		}
	}
	return nil
}

func setCommentLiked(cm *music.Comment, on bool) {
	if cm.Liked == on {
		return
	}
	cm.Liked = on
	if on {
		cm.Likes++
	} else {
		cm.Likes = max(cm.Likes-1, 0)
	}
}

// collectionCommentState is shared by album and playlist discussions.
type collectionCommentState struct {
	comments      []music.Comment
	commentsPaged paged
	commentsTotal *int
	commentOffset int
	commentComposer
	likesPending map[string]bool
	rev          *ui.Signal[int]
}

func (d *collectionCommentState) init() {
	d.commentComposer.init()
	if d.rev == nil {
		d.rev = ui.NewSignal(0)
	}
}

type collectionCommentActions struct {
	load func(string, int) (*music.CommentPage, error)
	post func(string, string, string) (*music.Comment, error)
	like func(string, string, bool) error
}

func (a *app) collectionComments(lib *library, id string, d *collectionCommentState, actions collectionCommentActions) {
	d.init()
	if actions.post != nil {
		p := a.pal
		ui.Column().Key("composer").Style(style.Padding(0, pagePad-12, 0, pagePad-12)).Children(func() {
			commentBox(&d.commentComposer, p.text, p.muted, p.subtle, func() bool {
				d.rev.Get()
				return d.commentsPaged.loading
			}, func(text, replyID string) {
				a.postCollectionComment(lib, d, actions, id, text, replyID)
			})
		})
	}
	a.collectionScroll("comment-scroll", func() {
		a.collectionCommentList(lib, d, id, actions)
	})
}

func (a *app) collectionDescription(text, empty string) {
	a.collectionScroll("details-scroll", func() {
		if text = strings.TrimSpace(text); text != "" {
			ui.Text(text).Style(style.FontSize(14), style.LineHeight(1.5), style.TextColor(a.pal.muted)).Selectable()
		} else {
			a.empty(empty)
		}
	})
}

func (a *app) collectionScroll(key string, contents func()) {
	_, bottom := a.insets()
	ui.ScrollView().Key(key).TrackScroll(a.pageScroll).Style(
		style.Grow(1), style.MinHeight(0),
		style.Padding(0, pagePad-12, bottom+32, pagePad-12),
	).ScrollbarInsets(style.Pad(0, 0, bottom, 0)).Children(contents)
}

func (a *app) collectionCommentList(lib *library, d *collectionCommentState, id string, actions collectionCommentActions) {
	d.init()
	pg := &d.commentsPaged
	next := func() {
		if d.posting || pg.loading {
			return
		}
		pg.loading, pg.err = true, ""
		bump(d.rev)
		offset := d.commentOffset
		go func() {
			page, err := answered(actions.load(id, offset))
			a.post(func() {
				pg.loading = false
				if err != nil {
					pg.err = a.problem(lib, err, T("Couldn't load comments"))
					bump(d.rev)
					return
				}
				d.commentOffset += len(page.Comments)
				seen := make(map[string]bool, len(d.comments))
				for _, cm := range d.comments {
					seen[cm.ID] = true
				}
				for _, cm := range page.Comments {
					if !seen[cm.ID] {
						d.comments = append(d.comments, cm)
						seen[cm.ID] = true
					}
				}
				total := max(page.Total, len(d.comments))
				d.commentsTotal = &total
				pg.loaded, pg.more = true, page.More && len(page.Comments) > 0
				bump(d.rev)
			})
		}()
	}
	if !pg.loaded && !pg.loading && pg.err == "" {
		next()
	}
	ids := ui.NewMemoFunc(func() []string {
		d.rev.Get()
		out := make([]string, len(d.comments))
		for i := range d.comments {
			out[i] = d.comments[i].ID
		}
		return out
	}, slices.Equal)
	ui.Watch(func() bool {
		d.rev.Get()
		if !pg.loaded || !pg.more || pg.loading || pg.err != "" || len(d.comments) == 0 {
			return false
		}
		maxY := a.pageScroll.MaxY()
		y := a.pageScroll.Y()
		return maxY > 0 && maxY-y <= 800
	}, func(want, _ bool) {
		if want {
			next()
		}
	})
	ui.Column().Key("comment-list").Children(func() {
		ui.For(ids, func(cid string) string { return cid }, func(cid string) {
			if cm := findComment(d.comments, cid); cm != nil {
				a.collectionCommentRow(lib, d, id, *cm, actions)
			}
		})
		ui.Row().Key("foot").Style(style.Width(style.Fill), style.Height(56), style.Gap(12), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Dynamic(func() {
				d.rev.Get()
				switch {
				case pg.loading:
					ui.Text(T("Loading…")).Style(style.FontSize(12.5), style.TextColor(a.pal.muted))
				case pg.err != "":
					ui.Text(pg.err).Style(style.FontSize(12.5), style.TextColor(a.pal.muted))
					ui.Button(T("Retry")).Key("retry").OnClick(func() {
						next()
					})
				}
			})
		})
		ui.Show(func() bool {
			d.rev.Get()
			return !pg.loading && pg.err == "" && !pg.more && pg.loaded && len(d.comments) == 0
		}, func() {
			a.empty(T("No comments yet"))
		})
	})
}

func (a *app) collectionCommentRow(lib *library, d *collectionCommentState, id string, cm music.Comment, actions collectionCommentActions) {
	p := a.pal
	cid := cm.ID
	ui.Row().Key(cid).Style(
		style.Gap(14), style.Padding(16, 0, 10, 0),
		style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.hairline),
		style.Align(style.Start),
	).Children(func() {
		a.avatar(cm.AvatarURL, 36, p.subtle)
		ui.Column().Key("body").Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(6)).Children(func() {
			a.commentAuthor(lib, &cm, p.text, p.accent)
			ui.Text(cm.Text).Style(style.FontSize(15), style.LineHeight(1.5), style.TextColor(p.text))
			ui.Row().Key("meta").Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				if cm.Time > 0 {
					ui.Text(i18n.Date(time.UnixMilli(cm.Time).Local())).Style(style.FontSize(12), style.TextColor(p.muted))
				}
				ui.Spacer()
				a.commentLikeButton(d.rev, func() *music.Comment { return findComment(d.comments, cid) }, p.muted, actions.like != nil, func() bool {
					return d.likesPending[cid]
				}, func() {
					if cur := findComment(d.comments, cid); cur != nil {
						a.toggleCommentLike(lib, cur, &d.likesPending,
							func() *music.Comment { return findComment(d.comments, cid) },
							func(on bool) error { return actions.like(id, cid, on) },
							func() { bump(d.rev) })
					}
				})
				if actions.post != nil {
					a.commentReplyButton(lib, &d.commentComposer, cid, func() string {
						if cur := findComment(d.comments, cid); cur != nil {
							return cur.Author
						}
						return cm.Author
					}, p.muted)
				}
			})
		})
	})
}

func (a *app) postCollectionComment(lib *library, d *collectionCommentState, actions collectionCommentActions, id, text, replyID string) {
	d.init()
	if lib.signedOut() {
		a.promptSignIn(lib)
		return
	}
	d.posting = true
	bump(d.commentComposer.rev)
	bump(d.rev)
	origin := a.route.Peek()
	go func() {
		cm, err := answered(actions.post(id, text, replyID))
		a.post(func() {
			d.posting = false
			bump(d.commentComposer.rev)
			if err != nil {
				bump(d.rev)
				a.actionFailed(lib, err, T("Couldn't post your comment. Try again later."))
				return
			}
			d.sent(replyID)
			if findComment(d.comments, cm.ID) == nil {
				d.comments = slices.Insert(d.comments, 0, *cm)
				total := len(d.comments)
				if d.commentsTotal != nil {
					total = max(total, *d.commentsTotal+1)
				}
				d.commentsTotal = &total
			}
			bump(d.rev)
			if a.route.Peek() == origin {
				a.pageScroll.ScrollTo(0, 0)
			}
		})
	}()
}
