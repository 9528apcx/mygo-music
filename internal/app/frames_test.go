package app

import (
	"fmt"
	"image"
	"os"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/local"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// framesDir is where MM_FRAMES says to save a look at the views, which a test
// skips without.
func framesDir(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("MM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	return dir
}

// With MM_FRAMES set, saves Home as it greets a listener with no music yet.
func TestHomeEmptyFrame(t *testing.T) {
	dir := framesDir(t)
	a := localApp(t)
	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	saveFrame(t, dir, "home-empty.png", tt.Image())
}

// framesTracks are songs with covers, by an invented band.
func framesTracks(a *app) []music.Track {
	covers := []struct{ from, to s.Color }{
		{s.RGB(40, 90, 170), s.RGB(220, 120, 160)},
		{s.RGB(230, 150, 70), s.RGB(120, 40, 90)},
		{s.RGB(30, 130, 110), s.RGB(210, 220, 140)},
	}
	band := music.Artist{ID: "1", Name: "The Polar Lights"}
	var tracks []music.Track
	for i, name := range []string{"Northern Lights", "Slow Tide", "A Long Way North", "Paper Boats", "The Harbor at Night", "Quiet Hours", "Last Ferry Home", "Snowfield"} {
		url := fmt.Sprintf("cover:%d", i%len(covers))
		giveCover(a, url, coverImage(covers[i%len(covers)].from, covers[i%len(covers)].to))
		tracks = append(tracks, music.Track{
			ID: fmt.Sprint(i + 1), Source: "fake", Name: name, Artists: []music.Artist{band},
			Album:    music.Album{ID: fmt.Sprint(10 + i%len(covers)), Name: "Polar Night", ImageURL: url},
			Duration: int64(180000 + 21000*i),
		})
	}
	return tracks
}

// With MM_FRAMES set, saves a playlist's page.
func TestPlaylistFrame(t *testing.T) {
	dir := framesDir(t)
	a := newTestApp()
	a.account = &music.Account{ID: "1", Name: "Alex"}
	tracks := framesTracks(a)
	a.mine = []music.Playlist{
		{ID: "10", Name: "Evening Walks", ImageURL: "cover:0", Mine: true},
		{ID: "11", Name: "Focus", ImageURL: "cover:1", Mine: true},
	}
	a.saved = []music.Playlist{{ID: "20", Name: "Staff Picks", ImageURL: "cover:2", Saved: true}}
	a.playlists["10"] = &music.Playlist{ID: "10", Name: "Evening Walks", Owner: "Alex", Description: "For the long way home.", ImageURL: "cover:0", Mine: true, Tracks: tracks}
	a.route.Set(route{page: pagePlaylist, src: "fake", id: "10"})
	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	saveFrame(t, dir, "playlist.png", tt.Image())
	tt = ui.NewTester(a.view, 880, 780)
	settled(tt)
	if err := tt.Click("Search Playlist"); err != nil {
		t.Fatal(err)
	}
	tt.Type("slow")
	settled(tt)
	saveFrame(t, dir, "playlist-search.png", tt.Image())
}

// With MM_FRAMES set, saves Now Playing with lyrics following a song.
func TestNowPlayingFrame(t *testing.T) {
	dir := framesDir(t)
	a := newTestApp()
	a.account = &music.Account{ID: "1", Name: "Alex"}
	tracks := framesTracks(a)
	a.pl.Cue(tracks)
	a.pl.SetLyrics(lyrics.Build(
		"[00:04.00]The sky goes green at the edges\n[00:09.00]And everyone stops to look\n[00:14.00]Nobody says a word\n[00:19.00]Nobody needs to\n[00:24.00]We stand out on the ice\n[00:29.00]Until the light goes home",
		"",
	))
	a.pl.Hold(10 * time.Second)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneLyrics)
	tt := ui.NewTester(a.view, 1180, 780)
	tt.SetDark(true)
	tt.Advance(2 * time.Second)
	tt.Frame()
	saveFrame(t, dir, "now-playing.png", tt.Image())
}

// With MM_FRAMES set, saves Now Playing for a local song with no cover.
func TestNowPlayingNoCoverFrame(t *testing.T) {
	dir := framesDir(t)
	a := newTestApp()
	tracks := framesTracks(a)
	for i := range tracks {
		tracks[i].Album.ImageURL = ""
	}
	a.pl.Cue(tracks)
	a.pl.Hold(10 * time.Second)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneQueue)
	tt := ui.NewTester(a.view, 1180, 780)
	tt.SetDark(true)
	tt.Advance(2 * time.Second)
	tt.Frame()
	saveFrame(t, dir, "now-playing-no-cover.png", tt.Image())
}

// With MM_FRAMES set, saves Now Playing growing out of the player bar's
// cover, a frame every 50 ms, and shrinking back into it, in a sheet each.
func TestNowPlayingMotionFrames(t *testing.T) {
	dir := framesDir(t)
	a := newTestApp()
	a.pl.Cue(framesTracks(a))
	a.pl.SetLyrics(nil)
	a.pl.Hold(10 * time.Second)
	a.npPane.Set(paneQueue)
	tt := ui.NewTester(a.view, 1180, 780)
	tt.SetDark(true)
	settled(tt)
	sheet := func(name string) {
		var shots []image.Image
		for range 12 {
			shots = append(shots, tt.Image())
			tt.Advance(50 * time.Millisecond)
		}
		saveFrame(t, dir, name, contactSheet(shots, 4))
	}
	if err := tt.Click("Open Now Playing"); err != nil {
		t.Fatal(err)
	}
	sheet("np-open.png")
	settled(tt)
	a.nowPlaying.Set(false)
	tt.Frame()
	sheet("np-close.png")

	// Pulled down halfway, then let go to fall into the bar.
	a.nowPlaying.Set(true)
	settled(tt)
	tt.Press(ui.Point{X: 450, Y: 300}, 0)
	tt.Frame()
	for i := 1; i <= 10; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.MoveTo(ui.Point{X: 450, Y: 300 + float32(i)*24})
		tt.Frame()
	}
	saveFrame(t, dir, "np-pulled.png", tt.Image())
	tt.Release(ui.Point{X: 450, Y: 540})
	tt.Frame()
	sheet("np-let-go.png")
}

// contactSheet lays shots out in rows of cols, each a third of its size.
func contactSheet(shots []image.Image, cols int) image.Image {
	b := shots[0].Bounds()
	cw, ch := b.Dx()/3, b.Dy()/3
	rows := (len(shots) + cols - 1) / cols
	out := image.NewRGBA(image.Rect(0, 0, cw*cols, ch*rows))
	for i, shot := range shots {
		x0, y0 := (i%cols)*cw, (i/cols)*ch
		for y := range ch {
			for x := range cw {
				out.Set(x0+x, y0+y, shot.At(x*3, y*3))
			}
		}
	}
	return out
}

// With MM_FRAMES set, saves the Plugins page as it lists the sources: the local
// files, a plugin that asks for a couple of things, and one just installed.
func TestPluginsFrame(t *testing.T) {
	dir := framesDir(t)
	a := newTestApp()
	a.libs = nil
	a.local = local.New(t.TempDir())
	addFake(a, a.local)
	plugin := newFakeSource("radio-garden")
	plugin.info.Name = "Example Source"
	plugin.info.Version = "1.2.0"
	plugin.info.Settings = []music.Setting{
		{Key: "apiKey", Label: "API Key", Help: "Keys are free for personal use.", Link: "https://example.com/keys"},
		{Key: "region", Label: "Region"},
	}
	plugin.vals["region"] = "Nordics"
	a.library = addFake(a, plugin)
	a.account = &music.Account{ID: "1", Name: "Alex"}
	a.needsSetup = true
	// GH, from GitHub with no icon of its own, shows its owner's picture.
	wasAvatar := ownerAvatar
	defer func() { ownerAvatar = wasAvatar }()
	ownerAvatar = func(owner string) string { return "avatar:" + owner }
	a.art.art[sized("avatar:o", pluginTileSize*3)] = &artwork{bmp: ui.NewBitmap(coverImage(s.RGB(20, 20, 30), s.RGB(90, 200, 170)))}
	gh := addFake(a, githubPlugin(t))
	a.settings.PluginUpdates = map[string]string{gh.id: "v0.2.0"}
	tools := &guardedSource{fakeSource: newFakeSource("tools")}
	tools.info.Name = "Podcast Tools"
	tools.perms.Process = []string{"ffmpeg"}
	tools.perms.Network = []string{"api.example.com"}
	addFake(a, tools)
	a.local.AddFolders(t.TempDir())
	a.installer.marked = gh.id // as it shows just installed
	tt := pluginsView(a, 1100)
	settled(tt)
	saveFrame(t, dir, "plugins.png", tt.Image())
}

// With MM_FRAMES set, saves Now Playing with and without a radio: the
// radio chip used to lift the cover almost against the tabs.
func TestNowPlayingRadioFrames(t *testing.T) {
	dir := framesDir(t)
	for _, size := range [][2]int{{880, 580}, {900, 650}, {1200, 800}, {1400, 900}, {600, 1400}} {
		for _, radio := range []bool{false, true} {
			a := newTestApp()
			a.pl.Cue(framesTracks(a))
			a.pl.Hold(10 * time.Second)
			if radio {
				a.pl.AttachRadio(radioName("fake", &music.Station{ID: "station", Name: "Evening Radio"}), func(func([]music.Track)) {})
			}
			a.nowPlaying.Set(true)
			a.npPane.Set(paneQueue)
			tt := ui.NewTester(a.view, float32(size[0]), float32(size[1]))
			tt.SetDark(true)
			settled(tt)
			tt.MoveTo(ui.Point{X: float32(size[0]) / 2, Y: 70})
			settled(tt)
			saveFrame(t, dir, fmt.Sprintf("np-radio-%t-%dx%d.png", radio, size[0], size[1]), tt.Image())
		}
	}
}

// With MM_FRAMES set, saves Now Playing in each retro player style, a third
// of the way through a song, playing and paused.
func TestRetroPlayerFrames(t *testing.T) {
	dir := framesDir(t)
	for _, style := range playerStyles[1:] {
		for _, playing := range []bool{true, false} {
			a := newTestApp()
			a.settings.PlayerStyle = style.id
			a.pl.Cue(framesTracks(a))
			a.pl.SetLyrics(nil)
			a.pl.Seek(60 * time.Second)
			name := "retro-" + style.id + "-paused.png"
			if playing {
				a.pl.Hold(60 * time.Second)
				name = "retro-" + style.id + ".png"
			}
			a.nowPlaying.Set(true)
			a.npPane.Set(paneQueue)
			tt := ui.NewTester(a.view, 1180, 780)
			tt.SetDark(true)
			settled(tt)
			saveFrame(t, dir, name, tt.Image())
		}
	}
}

func TestHomeAndChartsFrames(t *testing.T) {
	dir := framesDir(t)
	a := newTestApp()
	tracks := framesTracks(a)
	a.home = &music.Browse{
		Sections: []music.Section{
			{
				Title:  "Daily Recommendations",
				Tracks: tracks,
			},
			{
				Title: "Picked for You Today",
				Playlists: []music.Playlist{
					{ID: "p1", Name: "Evening", ImageURL: "cover:0", TrackCount: 12},
					{ID: "p2", Name: "Very Long Playlist Name That Wraps Onto Two Lines Easily", ImageURL: "cover:1", TrackCount: 24, Owner: "Alex"},
					{ID: "p3", Name: "Focus", ImageURL: "cover:2", TrackCount: 8},
					{ID: "p4", Name: "Night", ImageURL: "cover:0", TrackCount: 18},
					{ID: "p5", Name: "Coffee", ImageURL: "cover:1", TrackCount: 15},
					{ID: "p6", Name: "Rain", ImageURL: "cover:2", TrackCount: 10},
					{ID: "p7", Name: "Dawn", ImageURL: "cover:0", TrackCount: 9},
				},
			},
			{
				Title:    "Charts",
				MorePage: "charts",
				Links: []music.Link{
					{Title: "Best New Music", Subtitle: "Pitchfork", Page: "chart?source=pitchfork-new", ChartCover: "pitchfork"},
					{Title: "Best Albums of 2025", Subtitle: "Pitchfork", Page: "chart?source=pitchfork-year", ChartCover: "pitchfork"},
					{Title: "Albums of the Year", Subtitle: "The Quietus", Page: "chart?source=quietus-year", ChartCover: "quietus"},
					{Title: "Essential Releases", Subtitle: "Bandcamp Daily", Page: "chart?source=bandcamp-recent", ChartCover: "bandcamp"},
				},
			},
			{
				Title: "New Albums",
				Albums: []music.Album{
					{ID: "a1", Name: "Polar Night", ImageURL: "cover:0", Released: "2025", Artists: []music.Artist{{Name: "The Polar Lights"}}},
					{ID: "a2", Name: "A Much Longer Album Title That Spans Two Lines", ImageURL: "cover:1", Released: "2024", Artists: []music.Artist{{Name: "Another Band"}}},
					{ID: "a3", Name: "Short", ImageURL: "cover:2", Released: "2026", Artists: []music.Artist{{Name: "Artist"}}},
					{ID: "a4", Name: "Harbor", ImageURL: "cover:0", Released: "2023", Artists: []music.Artist{{Name: "Sea"}}},
					{ID: "a5", Name: "Tide", ImageURL: "cover:1", Released: "2022", Artists: []music.Artist{{Name: "Moon"}}},
				},
			},
		},
	}
	tt := ui.NewTester(a.view, 1180, 1400)
	settled(tt)
	saveFrame(t, dir, "home-cards.png", tt.Image())

	a.browses["charts"] = &browseData{
		at: time.Now(),
		page: &music.Browse{
			Title: "Charts",
			Sections: []music.Section{
				{
					Title: "Editorial",
					Links: []music.Link{
						{Title: "Best New Music", Subtitle: "Pitchfork", Page: "chart?source=pitchfork-new", ChartCover: "pitchfork"},
						{Title: "Best Albums of 2025", Subtitle: "Pitchfork", Page: "chart?source=pitchfork-year", ChartCover: "pitchfork"},
						{Title: "Albums of the Year", Subtitle: "The Quietus", Page: "chart?source=quietus-year", ChartCover: "quietus"},
						{Title: "Essential Releases", Subtitle: "Bandcamp Daily", Page: "chart?source=bandcamp-recent", ChartCover: "bandcamp"},
						{Title: "Top Albums of All Time", Subtitle: "Best Ever Albums", Page: "chart?source=bea-all", ChartCover: "bea"},
						{Title: "Top Albums of 2026", Subtitle: "Best Ever Albums", Page: "chart?source=bea-year", ChartCover: "bea"},
					},
				},
				{
					Title: "Listener Charts",
					Links: []music.Link{
						{Title: "Ambient", Subtitle: "Last.fm", Page: "chart?source=lastfm-ambient", ChartCover: "lastfm"},
						{Title: "Jazz", Subtitle: "Last.fm", Page: "chart?source=lastfm-jazz", ChartCover: "lastfm"},
					},
				},
			},
		},
	}
	a.open(route{page: pageBrowse, src: a.library.id, id: "charts"})
	settled(tt)
	saveFrame(t, dir, "charts-cards.png", tt.Image())

	a.savedAlbums = []music.Album{
		{ID: "s1", Name: "Polar Night", ImageURL: "cover:0", Released: "2025", Artists: []music.Artist{{Name: "The Polar Lights"}}},
		{ID: "s2", Name: "A Much Longer Saved Album Title That Spans Two Lines", ImageURL: "cover:1", Released: "2024", Artists: []music.Artist{{Name: "Another Band"}}},
		{ID: "s3", Name: "Short", ImageURL: "cover:2", Released: "2026", Artists: []music.Artist{{Name: "Artist"}}},
		{ID: "s4", Name: "Harbor", ImageURL: "cover:0", Released: "2023", Artists: []music.Artist{{Name: "Sea"}}},
		{ID: "s5", Name: "Tide", ImageURL: "cover:1", Released: "2022", Artists: []music.Artist{{Name: "Moon"}}},
		{ID: "s6", Name: "Row Two", ImageURL: "cover:2", Released: "2021", Artists: []music.Artist{{Name: "Wind"}}},
	}
	a.savedAlbumsPaged.loaded = true
	a.open(route{page: pageSavedAlbums, src: a.library.id})
	settled(tt)
	saveFrame(t, dir, "saved-albums.png", tt.Image())
}
