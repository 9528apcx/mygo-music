package app

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

type shareStep int

const (
	chooseShare shareStep = iota
	writeNote
	pickFriend
	writeMessage
)

type noteDialog struct {
	step             *ui.Signal[shareStep]
	private          music.FriendSharer
	message, query   *ui.Signal[string]
	friends          []music.ShareFriend
	target           music.ShareFriend
	owner            string
	next, generation int
	loading          bool
	lib              *library
	writer           music.NoteSharer
	kind, id, name   string
	text             *ui.Signal[string]
	open             *ui.Signal[bool]
	busy             bool
	err              string
	rev              *ui.Signal[int]
}

func (d *noteDialog) init() {
	if d.text == nil {
		d.text = ui.NewSignal("")
		d.step = ui.NewSignal(writeNote)
		d.message = ui.NewSignal("")
		d.query = ui.NewSignal("")
	}
	if d.open == nil {
		d.open = ui.NewSignal(false)
	}
	if d.rev == nil {
		d.rev = ui.NewSignal(0)
	}
}

func friendWriter(lib *library) music.FriendSharer {
	if w, ok := lib.src.(music.FriendSharer); ok && lib.src.Can("shareFriends") && lib.src.Can("shareFriend") {
		return w
	}
	return nil
}
func shareLabel(lib *library) string {
	if friendWriter(lib) != nil {
		return T("Share")
	}
	return T("Share to Music Notes")
}
func noteWriter(lib *library) music.NoteSharer {
	if lib == nil {
		return nil
	}
	writer, ok := lib.src.(music.NoteSharer)
	if ok && lib.src.Can("shareNote") {
		return writer
	}
	return nil
}

func (a *app) openMusicNote(lib *library, writer music.NoteSharer, kind, id, name string) {
	a.note.init()
	if a.note.busy {
		return
	}
	if lib.signedOut() {
		a.promptSignIn(lib)
		return
	}
	d := &a.note
	d.generation++
	d.private = friendWriter(lib)
	d.message.Set("")
	d.query.Set("")
	d.friends = nil
	d.target = music.ShareFriend{}
	d.owner, d.next, d.loading = "", 0, false
	if d.private != nil {
		d.step.Set(chooseShare)
	} else {
		d.step.Set(writeNote)
	}
	a.note.lib = lib
	a.note.writer = writer
	a.note.kind = kind
	a.note.id = id
	a.note.name = name
	a.note.err = ""
	a.note.text.Set("")
	a.note.open.Set(true)
	bump(a.note.rev)
}

func (a *app) noteShareDialog() {
	p, d := a.pal, &a.note
	d.init()
	ui.DialogBase(d.open, func(backdrop, panel ui.Element) {
		backdrop.Style(style.Background(style.RGBA(0, 0, 0, 0.35)))
		panel.Key("music-note").Style(
			style.Width(func() style.Length {
				if d.step.Get() == writeNote {
					return 430
				}
				return 344
			}), style.Padding(16), style.Radius(16), style.Gap(8),
			style.Background(p.bg), style.BorderWidth(1), style.BorderColor(p.hairline),
			style.Shadow(style.BoxShadow{X: 0, Y: 24, Blur: 60, Spread: -12, Color: style.RGBA(0, 0, 0, 0.4)}),
			dialogAnim,
			style.Enter(style.Opacity(0), style.Scale(0.94)),
			style.Exit(style.Opacity(0), style.Scale(0.96)),
		)
		ui.Text(func() string {
			switch d.step.Get() {
			case writeNote:
				return T("Share to Music Notes")
			case pickFriend, writeMessage:
				return T("Share with NetEase friends")
			}
			return T("Share")
		}).Style(style.FontSize(18), style.FontWeight(700))
		ui.Text(func() string { d.rev.Get(); return d.name }).Style(style.FontSize(13), style.TextColor(p.muted), style.MaxLines(1))
		ui.DynamicOn(d.step.Get, func(step shareStep) {
			switch step {
			case chooseShare:
				pillButton(nil, T("Share to Music Notes"), p.subtle, p.text).OnClick(func() { d.step.Set(writeNote) })
				pillButton(nil, T("Share with NetEase friends"), p.subtle, p.text).OnClick(func() { d.step.Set(pickFriend); a.loadShareFriends() })
			case pickFriend:
				a.friendPicker()
			case writeNote, writeMessage:
				hint, draft := T("Write a note…"), d.text
				if step == writeMessage {
					hint, draft = T("Add a message…"), d.message
					ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
						a.shareRecipient(d.target)
					})
				}
				ta := ui.TextArea(draft).Placeholder(hint).Lines(3, 6)
				ta.Key("text").Label(hint).AutoFocus().Disabled(func() bool { d.rev.Get(); return d.busy }).Style(style.Radius(10), style.BorderWidth(0), style.Background(p.subtle))
				if step == writeNote {
					ui.Text(T("This will publish to NetEase Music Notes.")).Style(style.FontSize(12), style.TextColor(p.muted))
				}
			}
		})
		ui.Show(func() bool { d.rev.Get(); return d.err != "" }, func() {
			ui.Text(func() string { d.rev.Get(); return d.err }).Style(style.FontSize(13), style.TextColor(p.text))
		})
		ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
			busy := func() bool { d.rev.Get(); return d.busy }
			pillButton(nil, T("Cancel"), style.Transparent, p.text).Key("cancel").Disabled(busy).OnClick(func() { d.open.Set(false) })
			ui.Show(func() bool { return d.step.Get() != chooseShare && d.private != nil }, func() {
				pillButton(nil, T("Back"), p.subtle, p.text).Disabled(busy).OnClick(func() {
					d.err = ""
					if d.step.Peek() == writeMessage {
						d.step.Set(pickFriend)
					} else {
						d.generation++
						d.loading = false
						d.step.Set(chooseShare)
					}
					bump(d.rev)
				})
			})
			ui.Show(func() bool { return d.step.Get() == writeNote || d.step.Get() == writeMessage }, func() {
				pillButtonDyn(nil, func() string {
					d.rev.Get()
					if d.step.Get() == writeMessage {
						if d.busy {
							return T("Sending…")
						}
						return T("Send")
					}
					if d.busy {
						return T("Publishing Note…")
					}
					return T("Publish Note")
				}, p.accent, p.onAccent).Key("publish").Disabled(busy).OnClick(a.publishMusicNote)
			})
		})
	})
}

func (a *app) loadShareFriends() {
	d := &a.note
	if d.loading || (d.owner != "" && d.next == 0) {
		return
	}
	d.loading, d.err = true, ""
	bump(d.rev)
	writer, generation, offset := d.private, d.generation, d.next
	go func() {
		page, err := writer.ShareFriends(offset)
		a.post(func() {
			if generation != d.generation {
				return
			}
			d.loading = false
			defer bump(d.rev)
			if err != nil {
				d.err = a.problem(d.lib, err, T("Couldn't load friends"))
				return
			}
			if page.Owner == "" || (d.owner != "" && page.Owner != d.owner) {
				d.err = T("Couldn't load friends")
				return
			}
			d.owner, d.next = page.Owner, page.Next
			seen := map[string]bool{}
			for _, f := range d.friends {
				seen[f.ID] = true
			}
			for _, f := range page.Friends {
				if f.ID != "" && !seen[f.ID] {
					d.friends = append(d.friends, f)
					seen[f.ID] = true
				}
			}
		})
	}()
}

func (a *app) shareRecipient(f music.ShareFriend) {
	a.avatar(f.AvatarURL, 24, a.pal.subtle)
	ui.Text(f.Name).Style(style.FontSize(14), style.FontWeight(600), style.SingleLine(true), style.TextColor(a.pal.text))
}

func (a *app) friendPicker() {
	p, d := a.pal, &a.note
	ui.TextInput(d.query).Placeholder(T("Search friends")).Label(T("Search friends")).AutoFocus()
	matches := ui.NewMemoFunc(func() []music.ShareFriend {
		d.rev.Get()
		q := strings.ToLower(strings.TrimSpace(d.query.Get()))
		var out []music.ShareFriend
		for _, f := range d.friends {
			if strings.Contains(strings.ToLower(f.Name), q) {
				out = append(out, f)
			}
		}
		return out
	}, slices.Equal)
	const rowHeight, visibleRows = 32, 5
	scroll := ui.NewScrollState()
	// Keep a row above and below the viewport ready without fetching the entire page of avatars.
	first := ui.NewMemo(func() int { return max(0, int(scroll.Y())/rowHeight-1) })
	visible := ui.NewMemoFunc(func() []music.ShareFriend {
		list := matches.Get()
		start := min(first.Get(), len(list))
		return list[start:min(len(list), start+visibleRows+3)]
	}, slices.Equal)
	ui.ScrollView().TrackScroll(scroll).Style(style.Height(func() style.Length {
		return style.Length(rowHeight * max(1, min(visibleRows, len(matches.Get()))))
	})).Children(func() {
		ui.Column().Children(func() {
			ui.Box().Style(style.Height(func() style.Length { return style.Length(rowHeight * min(first.Get(), len(matches.Get()))) }))
			ui.For(visible, func(f music.ShareFriend) string { return f.ID }, func(f music.ShareFriend) {
				button := ui.ButtonBase().Label(f.Name).Style(
					style.Align(style.Center), style.Justify(style.Start), style.Gap(8),
					style.Height(rowHeight), style.Radius(7), style.Padding(0, 10, 0, 10),
					style.Hover(style.Background(p.subtle)),
				).OnClick(func() {
					if d.target.ID != f.ID {
						d.message.Set("")
					}
					d.generation++
					d.loading = false
					d.target = f
					d.err = ""
					d.step.Set(writeMessage)
					bump(d.rev)
				})
				button.Children(func() { a.shareRecipient(f) })
			})
			ui.Box().Style(style.Height(func() style.Length {
				return style.Length(rowHeight * max(0, len(matches.Get())-first.Get()-len(visible.Get())))
			}))
			ui.Show(func() bool { d.rev.Get(); return !d.loading && d.err == "" && len(matches.Get()) == 0 }, func() { ui.Text(T("No matches in loaded follows")) })
		})
	})
	ui.Show(func() bool { d.rev.Get(); return d.loading || d.next > 0 || d.err != "" }, func() {
		pillButtonDyn(nil, func() string {
			d.rev.Get()
			if d.loading {
				return T("Loading…")
			}
			if d.err != "" {
				return T("Retry")
			}
			return T("Load more follows")
		}, p.subtle, p.text).Disabled(func() bool { d.rev.Get(); return d.loading }).OnClick(a.loadShareFriends)
	})
}

func (a *app) publishMusicNote() {
	d := &a.note
	d.init()
	if d.busy || !d.open.Peek() || (d.step.Peek() != writeNote && d.step.Peek() != writeMessage) {
		return
	}
	private, owner, target := d.private, d.owner, d.target.ID
	direct := d.step.Peek() == writeMessage
	if direct && (private == nil || owner == "" || target == "") {
		return
	}
	d.busy, d.err = true, ""
	bump(d.rev)
	text := strings.TrimSpace(d.text.Peek())
	writer, lib, kind, id := d.writer, d.lib, d.kind, d.id
	fail, success := T("Couldn't confirm publication. Check Music Notes before retrying."), T("Note published")
	if direct {
		text = strings.TrimSpace(d.message.Peek())
		fail, success = T("Check your private messages before retrying."), T("Message sent")
	}
	go func() {
		var err error
		if direct {
			err = private.ShareFriend(owner, target, kind, id, text)
		} else {
			err = writer.ShareNote(kind, id, text)
		}
		a.post(func() {
			d.busy = false
			if err != nil {
				d.err = a.problem(lib, err, fail)
				bump(d.rev)
				return
			}
			d.lib, d.writer, d.kind, d.id, d.name, d.err = nil, nil, "", "", "", ""
			d.text.Set("")
			d.open.Set(false)
			bump(d.rev)
			d.message.Set("")
			a.toast.Set(success)
		})
	}()
}
