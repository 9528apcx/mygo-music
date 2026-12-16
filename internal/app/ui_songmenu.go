package app

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// copyText puts text on the clipboard; tests replace it.
var copyText = func(text string) error { return mygo.Clipboard.Write(transfer.TextData(text)) }

// songMenu is three dots that open the menu of tr.
func (a *app) songMenu(tr *music.Track, size float32, color s.Color) ui.Element {
	b := iconButton(iconMore, size, color, T("More"))
	b.Menu(func(m *ui.Menu) {
		m.Item(T("Copy Title")).OnClick(func() {
			copyText(tr.Name)
		})
		if names := tr.ArtistNames(); names != "" {
			m.Item(T("Copy Title and Artists")).OnClick(func() {
				copyText(tr.Name + " - " + names)
			})
		}
		m.Separator()
		a.songItems(tr, "")(m)
	})
	return b
}

// songItems builds the actions available for a track, including playlist
// actions for pid when the track is listed in a playlist.
func (a *app) songItems(tr *music.Track, pid string) func(m *ui.Menu) {
	return func(m *ui.Menu) {
		lib := a.trackLib(tr)
		// Into the queue, but the song playing, already there.
		if cur := a.pl.Current(); !tr.Unavailable && (cur == nil || !sameTrack(cur, tr)) {
			m.Item(T("Play Next")).OnClick(func() {
				a.pl.PlayNext([]music.Track{*tr})
				a.toast.Set(T("Playing next"))
			})
			m.Item(T("Add to Queue")).OnClick(func() {
				a.pl.Enqueue([]music.Track{*tr})
				a.toast.Set(T("Added to the queue"))
			})
			m.Separator()
		}
		if tr.URL != "" {
			m.Item(T("Copy Link")).OnClick(func() {
				copyText(tr.URL)
			})
		}
		if writer := noteWriter(lib); writer != nil && tr.ID != "" && tr.ShowID == "" {
			m.Separator()
			m.Item(shareLabel(lib)).OnClick(func() {
				a.openMusicNote(lib, writer, "song", tr.ID, tr.Name)
			})
		}
		if a.canDownload(tr) {
			m.Separator()
			m.Item(T("Download…")).OnClick(func() {
				a.download(*tr)
			})
		}
		// Its artists', album's and show's pages, those the source has.
		linked := tr.Album.ID != "" && lib.can("album") || tr.ShowID != "" && lib.can("show")
		for _, ar := range tr.Artists {
			linked = linked || ar.ID != "" && lib.can("artist")
		}
		if linked {
			m.Separator()
		}
		if tr.ShowID != "" && lib.can("show") {
			m.Item(T("Go to Podcast")).OnClick(func() {
				a.openPage(route{page: pageShow, src: lib.id, id: tr.ShowID})
			})
		}
		for _, ar := range tr.Artists {
			ar := ar
			if ar.ID != "" && lib.can("artist") {
				m.Item(Tf("Go to Artist: %s", ar.Name)).OnClick(func() {
					a.openArtist(lib.id, ar.ID)
				})
			}
		}
		if tr.Album.ID != "" && lib.can("album") {
			m.Item(Tf("Go to Album: %s", tr.Album.Name)).OnClick(func() {
				a.openPage(route{page: pageAlbum, src: lib.id, id: tr.Album.ID})
			})
		}
		a.playlistItems(m, tr, pid)
	}
}
