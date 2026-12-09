package app

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

type noteDialog struct {
	lib           *library
	writer        music.NoteSharer
	kind, id, name string
	text          *ui.Signal[string]
	open          *ui.Signal[bool]
	busy          bool
	err           string
	rev           *ui.Signal[int]
}

func (d *noteDialog) init() {
	if d.text == nil {
		d.text = ui.NewSignal("")
	}
	if d.open == nil {
		d.open = ui.NewSignal(false)
	}
	if d.rev == nil {
		d.rev = ui.NewSignal(0)
	}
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
			style.Width(430), style.Padding(24), style.Radius(18), style.Gap(12),
			style.Background(p.bg), style.BorderWidth(1), style.BorderColor(p.hairline),
			style.Shadow(style.BoxShadow{X: 0, Y: 24, Blur: 60, Spread: -12, Color: style.RGBA(0, 0, 0, 0.4)}),
			dialogAnim,
			style.Enter(style.Opacity(0), style.Scale(0.94)),
			style.Exit(style.Opacity(0), style.Scale(0.96)),
		)
		ui.Text(T("Share to Music Notes")).Style(style.FontSize(18), style.FontWeight(700))
		ui.Text(func() string {
			d.rev.Get()
			return d.name
		}).Style(style.FontSize(15), style.FontWeight(600), style.MaxLines(2))
		hint := T("Write a note…")
		ta := ui.TextArea(d.text).Placeholder(hint).Lines(3, 6)
		ta.Key("text").Label(hint).AutoFocus().Disabled(func() bool { d.rev.Get(); return d.busy }).
			Style(style.Radius(10), style.BorderWidth(0), style.Background(p.subtle))
		ui.Text(T("This will publish to NetEase Music Notes.")).Style(style.FontSize(12), style.TextColor(p.muted))
		ui.Show(func() bool { d.rev.Get(); return d.err != "" }, func() {
			ui.Text(func() string { d.rev.Get(); return d.err }).Style(style.FontSize(13), style.TextColor(p.text))
		})
		ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
			pillButton(nil, T("Cancel"), style.Transparent, p.text).Key("cancel").
				Disabled(func() bool { d.rev.Get(); return d.busy }).OnClick(func() {
				d.open.Set(false)
			})
			pillButtonDyn(nil, func() string {
				d.rev.Get()
				if d.busy {
					return T("Publishing Note…")
				}
				return T("Publish Note")
			}, p.accent, p.onAccent).Key("publish").Disabled(func() bool { d.rev.Get(); return d.busy }).OnClick(func() {
				a.publishMusicNote()
			})
		})
	})
}

func (a *app) publishMusicNote() {
	d := &a.note
	d.init()
	d.busy, d.err = true, ""
	bump(d.rev)
	text := strings.TrimSpace(d.text.Peek())
	writer, lib, kind, id := d.writer, d.lib, d.kind, d.id
	go func() {
		err := writer.ShareNote(kind, id, text)
		a.post(func() {
			d.busy = false
			if err != nil {
				d.err = a.problem(lib, err, T("Couldn't confirm publication. Check Music Notes before retrying."))
				bump(d.rev)
				return
			}
			d.lib, d.writer, d.kind, d.id, d.name, d.err = nil, nil, "", "", "", ""
			d.text.Set("")
			d.open.Set(false)
			bump(d.rev)
			a.toast.Set(T("Note published"))
		})
	}()
}
