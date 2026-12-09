package app

import (
	"errors"
	"fmt"
	"image"
	"image/draw"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// searchRequest is a search asked of a source.
type searchRequest struct {
	query  string
	kind   music.SearchKind
	offset int
}

// fakeSearch makes the source's search report what it was asked, and find
// nothing, which lands nowhere without a window.
func fakeSearch(a *app) chan searchRequest {
	asked := make(chan searchRequest, 8)
	fake(a).search = func(q string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
		asked <- searchRequest{q, kind, offset}
		return nil, errors.New("offline")
	}
	return asked
}

// Enter searches songs for the query typed; a tab searches it for another
// kind, which the next search keeps, and back leaves the search.
func TestSearchKinds(t *testing.T) {
	a := newTestApp()
	asked := fakeSearch(a)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("Search"); err != nil {
		t.Fatal(err)
	}
	tt.Type("迷星叫")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := wait(t, asked, "the search"); got != (searchRequest{"迷星叫", music.SearchTracks, 0}) {
		t.Fatalf("searched %+v", got)
	}

	if err := tt.Click("Artists"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := wait(t, asked, "the artists"); got != (searchRequest{"迷星叫", music.SearchArtists, 0}) {
		t.Fatalf("searched %+v", got)
	}
	a.search("壱雫空")
	if got := wait(t, asked, "the next search"); got.kind != music.SearchArtists {
		t.Errorf("the next search looked for %q", got.kind)
	}
	if !slices.Equal(a.settings.SearchHistory, []string{"壱雫空", "迷星叫"}) {
		t.Errorf("history %q", a.settings.SearchHistory)
	}

	tt.Key(0, ui.KeyBack)
	tt.Key(0, ui.KeyBack)
	if a.route.Peek().page != pageHome {
		t.Errorf("back went to %+v", a.route.Peek())
	}
}

// The tabs over a search's songs switch it to another kind: it crashed,
// the list's state reset as the list built the tabs in its header.
func TestSearchKindFromSongs(t *testing.T) {
	a := catalogApp()
	asked := fakeSearch(a)
	a.open(route{page: pageSearch, query: "MyGO", kind: music.SearchTracks})
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("Artists"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.route.Peek().kind != music.SearchArtists {
		t.Fatalf("on %+v", a.route.Peek())
	}
	if len(asked) > 0 {
		t.Error("the artists found were searched for again")
	}
}

// The Playlists tab searches playlists, and a playlist it found opens its
// page.
func TestSearchPlaylists(t *testing.T) {
	a := catalogApp()
	asked := fakeSearch(a)
	a.open(route{page: pageSearch, query: "MyGO", kind: music.SearchTracks})
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("Playlists"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := wait(t, asked, "the playlists"); got != (searchRequest{"MyGO", music.SearchPlaylists, 0}) {
		t.Fatalf("searched %+v", got)
	}

	a.searches[a.route.Peek()] = &searchData{
		res:  music.SearchResult{Playlists: []music.Playlist{{ID: "42", Name: "迷途人偶", TrackCount: 52}}},
		page: paged{loaded: true},
	}
	bump(a.pageRev)
	a.playlists["42"] = &music.Playlist{ID: "42", Name: "迷途人偶"} // so its page loads nothing
	tt.Frame()
	if err := tt.Click("迷途人偶"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.route.Peek() != (route{page: pagePlaylist, src: "fake", id: "42"}) {
		t.Errorf("clicked through to %+v", a.route.Peek())
	}
}

// A search's next page loads once its foot comes into view, from where the
// last ended, and a search done again loads from its start.
func TestSearchLoadsMore(t *testing.T) {
	a := newTestApp()
	asked := fakeSearch(a)
	r := route{page: pageSearch, src: "fake", query: "迷星叫", kind: music.SearchPlaylists}
	a.searches[r] = &searchData{
		res:  music.SearchResult{Playlists: []music.Playlist{{ID: "1", Name: "甲"}, {ID: "2", Name: "乙"}}, More: true},
		page: paged{loaded: true, more: true},
	}
	a.open(r)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Frame()
	if got := wait(t, asked, "the next page"); got != (searchRequest{"迷星叫", music.SearchPlaylists, 2}) {
		t.Fatalf("asked for %+v", got)
	}

	a.search("迷星叫")
	if got := wait(t, asked, "the search again"); got.offset != 0 {
		t.Errorf("searched again from %d", got.offset)
	}
}

// A search before, from the empty field's popup, searches again, clicked
// or chosen with the arrows; it was lost when its option was keyed anew.
func TestSearchHistoryChoice(t *testing.T) {
	for _, keys := range []bool{false, true} {
		a := newTestApp()
		asked := fakeSearch(a)
		a.settings.SearchHistory = []string{"迷星叫", "壱雫空"}
		tt := ui.NewTester(a.view, 1200, 800)
		tt.Frame()
		if err := tt.Click("Search"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if keys {
			tt.Key(0, ui.KeyDown)
			tt.Key(0, ui.KeyDown)
			tt.Key(0, ui.KeyEnter)
		} else if err := tt.Click("壱雫空"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if got := wait(t, asked, "the search"); got.query != "壱雫空" || a.query.Peek() != "壱雫空" {
			t.Fatalf("keys %v: searched %+v, field %q", keys, got, a.query.Peek())
		}
		if !slices.Equal(a.settings.SearchHistory, []string{"壱雫空", "迷星叫"}) {
			t.Errorf("keys %v: history %q", keys, a.settings.SearchHistory)
		}
	}
}

// A click anywhere on the sidebar's search field focuses it: only the text
// in the middle took the click, not the icon, the padding or the edges.
func TestSearchFieldClickFocuses(t *testing.T) {
	for _, at := range []struct {
		name   string
		dx, dy float32 // from the field's center
	}{
		{"icon", -(sidebarWidth-28)/2 + 12, 0},
		{"end", (sidebarWidth-28)/2 - 4, 0},
		{"top", 0, -13},
		{"bottom", 0, 13},
	} {
		a := newTestApp()
		tt := ui.NewTester(a.view, 1200, 800)
		tt.Frame()
		r, ok := tt.Find("Search")
		if !ok {
			t.Fatal("no search field")
		}
		tt.ClickAt(ui.Point{X: sidebarWidth/2 + at.dx, Y: r.Y + r.H/2 + at.dy})
		tt.Frame()
		tt.Type("迷星叫")
		tt.Frame()
		if a.query.Peek() != "迷星叫" {
			t.Errorf("a click on the field's %s left it unfocused", at.name)
		}
	}
}

// The × in the search field empties it and takes Search Results out of the
// sidebar, leaving the results' page for Home, but not another page.
func TestClearSearch(t *testing.T) {
	for _, onPage := range []bool{true, false} {
		a := newTestApp()
		fakeSearch(a)
		tt := ui.NewTester(a.view, 1200, 800)
		tt.Frame()
		tt.Click("Search")
		tt.Type("迷星叫")
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if !onPage {
			a.open(route{page: pageLiked})
		}
		before := a.route.Peek()
		tt.Frame()
		if err := tt.Click("Clear Search"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if tt.HasText("Search Results") || a.query.Peek() != "" {
			t.Errorf("on page %v: the results stay in the sidebar, field %q", onPage, a.query.Peek())
		}
		want := before
		if onPage {
			want = route{page: pageHome, src: "fake"}
		}
		if a.route.Peek() != want {
			t.Errorf("on page %v: showing %+v, want %+v", onPage, a.route.Peek(), want)
		}
	}
}

// Clear Recent Searches in the empty field's popup forgets the searches
// before, and closes the popup without searching.
func TestClearRecentSearches(t *testing.T) {
	a := newTestApp()
	asked := fakeSearch(a)
	a.settings.SearchHistory = []string{"迷星叫", "壱雫空"}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("Search"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Clear Recent Searches"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if len(a.settings.SearchHistory) != 0 {
		t.Errorf("history %q", a.settings.SearchHistory)
	}
	if tt.HasText("迷星叫") {
		t.Error("the popup still lists the searches before")
	}
	select {
	case got := <-asked:
		t.Errorf("clearing searched %+v", got)
	default:
	}
}

// With MM_FRAMES set, saves the search field's popup, with the searches
// before and with suggestions, light and dark.
func TestSearchPopupFrames(t *testing.T) {
	dir := os.Getenv("MM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	for _, dark := range []bool{false, true} {
		for _, typed := range []bool{false, true} {
			a := newTestApp()
			ch := posts(a)
			a.settings.SearchHistory = []string{"迷星叫", "壱雫空", "a"}
			fake(a).suggest = func(q string) ([]string, error) { return []string{"迷跡波", "迷跡波 Live"}, nil }
			tt := ui.NewTester(a.view, 1000, 600)
			tt.SetDark(dark)
			tt.Frame()
			tt.Click("Search")
			if typed {
				tt.Type("迷跡")
				tt.Frame()
				runPost(t, ch)
			}
			tt.Advance(time.Second)
			tt.Frame()
			img := tt.Image()
			s := float32(img.Bounds().Dx()) / 1000
			crop := image.Rect(0, 0, int((sidebarWidth+80)*s), int(300*s))
			out := image.NewRGBA(image.Rect(0, 0, crop.Dx(), crop.Dy()))
			draw.Draw(out, out.Bounds(), img, crop.Min, draw.Src)
			name := fmt.Sprintf("search-dark%v-typed%v.png", dark, typed)
			saveFrame(t, dir, name, out)
		}
	}
}

// Typing asks for suggestions once it pauses, and a suggestion searches for
// what it says, remembering that.
func TestSuggestionSearches(t *testing.T) {
	asked := make(chan string, 4)
	a := newTestApp()
	ch := posts(a)
	fake(a).suggest = func(q string) ([]string, error) { asked <- q; return []string{"迷跡波 Live"}, nil }
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Click("Search")
	tt.Type("迷跡")
	tt.Frame()
	if q := wait(t, asked, "suggestions"); q != "迷跡" {
		t.Fatalf("suggestions for %q", q)
	}
	runPost(t, ch)
	tt.Frame()
	if err := tt.Click("迷跡波 Live"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.route.Peek().page != pageSearch || a.route.Peek().query != "迷跡波 Live" || !slices.Equal(a.settings.SearchHistory, []string{"迷跡波 Live"}) {
		t.Fatalf("opened %+v, history %q", a.route.Peek(), a.settings.SearchHistory)
	}
}

// A click on an episode plays the show's episodes from it, and Now Playing
// shows what it is about in place of lyrics.
func TestPlayEpisode(t *testing.T) {
	a := newTestApp()
	ep := func(id, name string) music.Track {
		return music.Track{ID: id, Name: name, Duration: 600000, ShowID: "5", Description: name + "的简介"}
	}
	a.shows["5"] = &showData{
		show:     &music.Show{ID: "5", Name: "夜航", Publisher: "主播"},
		episodes: []music.Track{ep("1", "第三期"), ep("2", "第二期"), ep("3", "第一期")},
		page:     paged{loaded: true},
	}
	a.open(route{page: pageShow, id: "5"})
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("第一期"); err != nil {
		t.Fatal(err)
	}
	cur := a.pl.Current()
	if cur == nil || cur.ID != "3" || cur.ShowID != "5" || len(a.pl.Queue()) != 3 {
		t.Fatalf("playing %+v of %d", cur, len(a.pl.Queue()))
	}
	a.pl.SetLyrics(nil)
	tt.Advance(time.Second)
	tt.Frame()
	if err := tt.Click("About This Episode"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if !a.nowPlaying.Peek() || a.npPane.Peek() != paneShow || !tt.HasText("第一期的简介") {
		t.Fatalf("Now Playing open %v on pane %d", a.nowPlaying.Peek(), a.npPane.Peek())
	}
}

// An episode's host in Now Playing opens its show's page, closing Now
// Playing, though that is the page it covers: it did nothing, as the page
// was open.
func TestEpisodeOpensShow(t *testing.T) {
	a := catalogApp()
	a.open(route{page: pageShow, id: "5"})
	d := a.shows["5"]
	a.playEpisodes(d)
	a.pl.SetLyrics(nil)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneShow)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Advance(time.Second)
	tt.Frame()
	r, ok := tt.Find(d.show.Publisher)
	if !ok {
		t.Fatal("no host")
	}
	tt.ClickAt(ui.Point{X: r.X + 4, Y: r.Y + r.H/2})
	tt.Frame()
	if a.nowPlaying.Peek() || a.route.Peek() != (route{page: pageShow, src: "fake", id: "5"}) {
		t.Fatalf("Now Playing open %v over %+v", a.nowPlaying.Peek(), a.route.Peek())
	}
}

// Who publishes a show, on its page, opens the page the source has of them.
func TestShowOpensPublisher(t *testing.T) {
	a := newTestApp()
	a.shows["5"] = &showData{
		show: &music.Show{ID: "5", Name: "夜航", Publisher: "主播", PublisherPage: "user:7", EpisodeCount: 3},
		page: paged{loaded: true},
	}
	a.open(route{page: pageShow, id: "5"})
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	r, ok := tt.Find("主播")
	if !ok {
		t.Fatal("no publisher")
	}
	tt.ClickAt(ui.Point{X: r.X + 4, Y: r.Y + r.H/2})
	tt.Frame()
	if want := (route{page: pageBrowse, src: "fake", id: "user:7"}); a.route.Peek() != want {
		t.Fatalf("route %+v", a.route.Peek())
	}
}

// The sidebar's Podcasts opens the shows the listener subscribes to, which
// it asks of the source then.
func TestPodcastsPageLoads(t *testing.T) {
	asked := make(chan struct{}, 4)
	a := newTestApp()
	fake(a).shows = func() ([]music.Show, error) { asked <- struct{}{}; return nil, errors.New("offline") }
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("Podcasts"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.route.Peek().page != pageShows {
		t.Fatalf("opened %+v", a.route.Peek())
	}
	wait(t, asked, "the shows")
}

// A show's card opens its page; the button on its cover plays its first
// episode instead, and leaves the page open.
func TestShowCard(t *testing.T) {
	a := catalogApp()
	a.open(route{page: pageShows})
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	r, ok := tt.Find("夜航电台")
	if !ok {
		t.Fatal("no card")
	}
	// The button shows under the pointer, in the corner of the square
	// cover.
	x, y := r.X+r.W-29, r.Y+r.W-29
	tt.MoveTo(ui.Point{X: x, Y: y})
	tt.Advance(time.Second)
	tt.Frame()
	tt.ClickAt(ui.Point{X: x, Y: y})
	tt.Frame()
	if cur := a.pl.Current(); cur == nil || cur.ID != "40" || a.route.Peek().page != pageShows {
		t.Fatalf("playing %+v on %+v", cur, a.route.Peek())
	}
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.W/2})
	tt.Frame()
	if a.route.Peek() != (route{page: pageShow, src: "fake", id: "5"}) {
		t.Fatalf("opened %+v", a.route.Peek())
	}
}

// Subscribe subscribes to a show at once and asks the source to, listing it
// with those subscribed once it took it; a change it refuses goes back.
func TestSubscribeShow(t *testing.T) {
	type call struct {
		id string
		on bool
	}
	calls := make(chan call, 4)
	var answer error
	a := catalogApp()
	ch := posts(a)
	fake(a).subscribe = func(id string, on bool) error { calls <- call{id, on}; return answer }
	without(a, "isLiked")
	a.account = &music.Account{ID: "1"}
	a.subscribed = nil
	a.open(route{page: pageShow, id: "5"})
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("Subscribe"); err != nil {
		t.Fatal(err)
	}
	show := a.shows["5"].show
	if c := wait(t, calls, "the subscription"); c != (call{"5", true}) || !show.Subscribed {
		t.Fatalf("asked for %+v, subscribed %v", c, show.Subscribed)
	}
	runPost(t, ch)
	if len(a.subscribed) != 1 || a.subscribed[0].ID != "5" {
		t.Errorf("subscribed to %+v", a.subscribed)
	}
	tt.Frame()

	answer = errors.New("offline")
	if err := tt.Click("Subscribed"); err != nil {
		t.Fatal(err)
	}
	if c := wait(t, calls, "the end of it"); c != (call{"5", false}) || show.Subscribed {
		t.Fatalf("asked for %+v, subscribed %v", c, show.Subscribed)
	}
	runPost(t, ch)
	if !show.Subscribed || len(a.subscribed) != 1 {
		t.Errorf("a change the source refused stayed: subscribed %v, listed %+v", show.Subscribed, a.subscribed)
	}
}

// Subscribing signed out asks the listener to sign in, not the source.
func TestSubscribeSignedOut(t *testing.T) {
	a := catalogApp()
	fake(a).subscribe = func(string, bool) error { t.Error("asked the source"); return nil }
	a.open(route{page: pageShow, id: "5"})
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("Subscribe"); err != nil {
		t.Fatal(err)
	}
	if !a.signIn.open.Peek() || a.shows["5"].show.Subscribed {
		t.Errorf("dialog open %v, subscribed %v", a.signIn.open.Peek(), a.shows["5"].show.Subscribed)
	}
}

// A song row's album opens its page, not playing the song as the row's
// click would.
func TestAlbumLinkInRow(t *testing.T) {
	a := newTestApp()
	tr := music.Track{ID: "2", Name: "起风了", Artists: []music.Artist{{ID: "13", Name: "丙"}}, Album: music.Album{ID: "8", Name: "迷跡波"}, Duration: 200000}
	a.artists["13"] = &artistData{page: &music.ArtistPage{Artist: music.Artist{ID: "13", Name: "丙"}, Tracks: []music.Track{tr}}}
	a.open(route{page: pageArtist, id: "13"})
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	// Its name, at the start of the column it fills.
	r, ok := tt.Find("迷跡波")
	if !ok {
		t.Fatal("no album")
	}
	tt.ClickAt(ui.Point{X: r.X + 8, Y: r.Y + r.H/2})
	tt.Frame()
	if a.route.Peek() != (route{page: pageAlbum, src: "fake", id: "8"}) || a.pl.Current() != nil {
		t.Fatalf("opened %+v, playing %+v", a.route.Peek(), a.pl.Current())
	}
}

// The album header supports copying either the selected text or the whole name.
func TestAlbumHeaderCopiesName(t *testing.T) {
	const name = "迷跡波 — Live Edition"
	a := catalogApp()
	a.albums["8"].album.Album.Name = name
	a.open(route{page: pageAlbum, id: "8"})
	tt := ui.NewTester(a.view, 1200, 800)
	if err := tt.Click(name); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if got := tt.Clipboard(); got != name {
		t.Errorf("copying selected text gave %q", got)
	}

	var copied string
	real := copyText
	copyText = func(text string) error { copied = text; return nil }
	defer func() { copyText = real }()
	if err := tt.RightClick(name); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Copy Album Name"); err != nil {
		t.Fatal(err)
	}
	if copied != name {
		t.Fatalf("the menu copied %q, want %q", copied, name)
	}
}

// Artist names copy from album credits and from the artist heading, while a
// left click on linked credits still opens the artist.
func TestCopyArtistName(t *testing.T) {
	a := catalogApp()
	const name = "Solo Artist"
	a.albums["8"].album.Album.Artists = []music.Artist{{ID: "7", Name: name}, {Name: "Guest Artist"}}
	a.artists["7"].page.Artist.Name = name
	var copied string
	real := copyText
	copyText = func(text string) error { copied = text; return nil }
	t.Cleanup(func() { copyText = real })
	a.open(route{page: pageAlbum, id: "8"})
	tt := ui.NewTester(a.view, 1200, 800)
	checkMenu := func(want string) {
		t.Helper()
		if err := tt.ChooseMenuItem("Copy Artist Name"); err != nil {
			t.Fatal(err)
		}
		if copied != want {
			t.Fatalf("copied %q, want %q", copied, want)
		}
		copied = ""
	}
	if err := tt.RightClick(name); err != nil {
		t.Fatal(err)
	}
	checkMenu(name)
	credit, ok := tt.Find(name)
	if !ok {
		t.Fatal("no linked artist")
	}
	tt.RightClickAt(ui.Point{X: credit.X + credit.W + 20, Y: credit.Y + credit.H/2})
	checkMenu("Guest Artist")
	if err := tt.Click(name); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.route.Peek().page != pageArtist || a.route.Peek().id != "7" {
		t.Fatalf("artist link opened %+v", a.route.Peek())
	}
	if err := tt.Click(name); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if got := tt.Clipboard(); got != name {
		t.Fatalf("copied selected artist name %q, want %q", got, name)
	}
	if err := tt.RightClick(name); err != nil {
		t.Fatal(err)
	}
	checkMenu(name)
}

// Opening a saved album uses the list's status even when its details omit it.
func TestOpenSavedAlbumCanRemoveIt(t *testing.T) {
	for _, cached := range []bool{false, true} {
		t.Run(fmt.Sprintf("cached=%t", cached), func(t *testing.T) {
			a := catalogApp()
			ch := posts(a)
			asked := make(chan bool, 1)
			al := a.albums["8"].album
			if !cached {
				delete(a.albums, "8")
			}
			fake(a).album = func(id string) (*music.AlbumPage, error) { return al, nil }
			fake(a).savedAlbums = func(int) (*music.AlbumList, error) {
				return &music.AlbumList{Albums: []music.Album{{ID: "8", Name: al.Album.Name}}}, nil
			}
			fake(a).saveAlbum = func(_ string, on bool) error { asked <- on; return nil }
			a.account = &music.Account{ID: "1"}
			without(a, "isLiked")
			a.open(route{page: pageSavedAlbums})
			runPost(t, ch)
			tt := ui.NewTester(a.view, 1200, 800)
			tt.Frame()
			if err := tt.Click(al.Album.Name); err != nil {
				t.Fatal(err)
			}
			if !cached {
				runPost(t, ch)
			}
			tt.Frame()
			if err := tt.Click("Saved"); err != nil {
				t.Fatal(err)
			}
			if wait(t, asked, "the removal") || a.albums["8"].album.Album.Saved {
				t.Fatal("the action did not remove the album from saved")
			}
			runPost(t, ch)
		})
	}
}

// Save on an album saves it at once and asks the source to, and the list of
// those saved loads anew once it took it.
func TestSaveAlbum(t *testing.T) {
	asked := make(chan bool, 4)
	a := catalogApp()
	ch := posts(a)
	fake(a).saveAlbum = func(id string, on bool) error { asked <- on; return nil }
	without(a, "isLiked")
	a.account = &music.Account{ID: "1"}
	a.savedAlbums, a.savedAlbumsPaged = []music.Album{{ID: "20"}}, paged{loaded: true}
	a.open(route{page: pageAlbum, id: "8"})
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	if !wait(t, asked, "the saving") || !a.albums["8"].album.Album.Saved {
		t.Fatal("not saved")
	}
	runPost(t, ch)
	if a.savedAlbums != nil || a.savedAlbumsPaged.loaded {
		t.Errorf("the albums saved stayed as they were: %+v", a.savedAlbums)
	}
}

// catalogApp is an app with an artist, album and show loaded, and searches
// for each kind, to look at.
func catalogApp() *app {
	a := newTestApp()
	band := music.Artist{ID: "7", Name: "MyGO!!!!!"}
	al := music.Album{ID: "8", Name: "迷跡波"}
	var songs []music.Track
	for i, name := range []string{"詩超絆", "迷星叫", "壱雫空", "碧天伴走", "音一会", "栞"} {
		songs = append(songs, music.Track{ID: fmt.Sprint(i + 1), Name: name, Artists: []music.Artist{band}, Album: al, Duration: int64(210000 + 16000*i)})
	}
	var albums []music.Album
	for i, name := range []string{"迷跡波", "跡暖空", "壱雫空", "音一会", "迷星叫", "焚音打"} {
		albums = append(albums, music.Album{ID: fmt.Sprint(20 + i), Name: name, Artists: []music.Artist{band}, Released: "2026-10-01"})
	}
	a.artists["7"] = &artistData{page: &music.ArtistPage{Artist: band, Tracks: songs, Albums: albums}}
	a.albums["8"] = &albumData{album: &music.AlbumPage{Album: music.Album{ID: "8", Name: "迷跡波", Artists: []music.Artist{band}, Released: "2026-10-01"}, Tracks: songs}}
	show := &music.Show{ID: "5", Name: "夜航电台", Publisher: "主播", EpisodeCount: 120, Description: "每晚陪你说说话。"}
	var episodes []music.Track
	for i := range 4 {
		episodes = append(episodes, music.Track{
			ID: fmt.Sprint(40 + i), Name: fmt.Sprintf("第 %d 期：晚安", 120-i), Duration: 1800000, ShowID: "5",
			Artists: []music.Artist{{Name: show.Publisher}}, Album: music.Album{Name: show.Name}, Published: "2026-10-01",
		})
	}
	a.shows["5"] = &showData{show: show, episodes: episodes, page: paged{loaded: true}}
	a.subscribed, a.subscribedOnce = []music.Show{*show}, true
	for _, res := range []struct {
		kind music.SearchKind
		res  music.SearchResult
	}{
		{music.SearchTracks, music.SearchResult{Tracks: songs}},
		{music.SearchArtists, music.SearchResult{Artists: []music.Artist{band, {ID: "10", Name: "Ave Mujica"}}}},
		{music.SearchAlbums, music.SearchResult{Albums: albums}},
		{music.SearchShows, music.SearchResult{Shows: []music.Show{*show}}},
	} {
		a.searches[route{page: pageSearch, src: "fake", query: "MyGO", kind: res.kind}] = &searchData{res: res.res, page: paged{loaded: true}}
	}
	return a
}

// catalogScenes are the pages of catalogApp.
var catalogScenes = []struct {
	name string
	r    route
	tab  int
}{
	{"search-songs", route{page: pageSearch, query: "MyGO", kind: music.SearchTracks}, 0},
	{"search-artists", route{page: pageSearch, query: "MyGO", kind: music.SearchArtists}, 0},
	{"search-albums", route{page: pageSearch, query: "MyGO", kind: music.SearchAlbums}, 0},
	{"search-shows", route{page: pageSearch, query: "MyGO", kind: music.SearchShows}, 0},
	{"artist", route{page: pageArtist, id: "7"}, artistSongs},
	{"artist-albums", route{page: pageArtist, id: "7"}, artistAlbums},
	{"album", route{page: pageAlbum, id: "8"}, 0},
	{"show", route{page: pageShow, id: "5"}, 0},
	{"shows", route{page: pageShows}, 0},
}

// With MM_FRAMES set, saves the pages of searches, artists, albums and shows
// in the light and the dark.
func TestCatalogFrames(t *testing.T) {
	dir := os.Getenv("MM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	for _, s := range catalogScenes {
		for _, dark := range []bool{false, true} {
			a := catalogApp()
			a.artists["7"].tab = s.tab
			a.open(s.r)
			tt := ui.NewTester(a.view, 1200, 800)
			tt.SetDark(dark)
			tt.Advance(time.Second)
			tt.Frame()
			name := s.name
			if dark {
				name += "-dark"
			}
			saveFrame(t, dir, "catalog-"+name+".png", tt.Image())
		}
	}
}

// The pages of searches, artists, albums and shows ask for no frames once
// shown.
func TestCatalogFrameBudget(t *testing.T) {
	for _, s := range catalogScenes {
		a := catalogApp()
		a.artists["7"].tab = s.tab
		a.open(s.r)
		tt := ui.NewTester(a.view, 1200, 800)
		tt.Advance(time.Second)
		tt.Frame()
		tt.Advance(time.Second)
		if tt.FrameRequested() {
			t.Errorf("%s asks for frames while idle", s.name)
		}
	}
}

// Album comments load the next page when scrolled down and retry a failed page.
func TestAlbumComments(t *testing.T) {
	a := catalogApp()
	ch := posts(a)
	source := &testAlbumCommentSource{Source: a.library.src, offsets: make(chan int, 3), failMore: true}
	a.library.src = source
	d := a.albums["8"]
	total := 392
	d.album.HasComments, d.album.CommentCount = true, &total
	a.open(route{page: pageAlbum, id: "8"})
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if _, ok := tt.Find("詩超絆"); !ok {
		t.Fatal("album did not start on Songs")
	}
	if dir := os.Getenv("MM_FRAMES"); dir != "" {
		saveFrame(t, dir, "album-tabs.png", tt.Image())
	}
	if err := tt.Click("Comments"); err != nil {
		t.Fatal(err)
	}
	until(t, ch, func() bool { return len(d.comments) == 50 })
	if offset := wait(t, source.offsets, "first comment page"); offset != 0 {
		t.Fatalf("first offset = %d", offset)
	}
	tt.Frame()
	if _, ok := tt.Find("詩超絆"); ok {
		t.Fatal("songs are still visible on the Comments tab")
	}
	if _, ok := tt.Find("迷跡波"); !ok {
		t.Fatal("the album header should stay visible")
	}
	if _, ok := tt.Find("392"); !ok {
		t.Fatal("comment total is missing from the tab")
	}
	if len(source.offsets) != 0 {
		t.Fatal("requested the next page while the end was far below the viewport")
	}
	tt.Scroll(ui.Point{X: 650, Y: 540}, 0, 5000)
	tt.Advance(time.Second)
	tt.Frame()
	if offset := wait(t, source.offsets, "the next page after scrolling"); offset != 50 {
		t.Fatalf("next offset = %d", offset)
	}
	until(t, ch, func() bool { return d.commentsPaged.err != "" })
	tt.Frame()
	if len(source.offsets) != 0 {
		t.Fatal("automatically retried a failed page")
	}
	tt.Scroll(ui.Point{X: 650, Y: 540}, 0, 3000)
	tt.Advance(time.Second)
	if err := tt.Click("Retry"); err != nil {
		t.Fatal(err)
	}
	until(t, ch, func() bool { return len(d.comments) == 51 })
	if offset := wait(t, source.offsets, "the retried page"); offset != 50 || d.commentsPaged.more {
		t.Fatalf("next offset = %d, comments = %v, more = %v", offset, d.comments, d.commentsPaged.more)
	}
}

type testAlbumCommentSource struct {
	music.Source
	offsets  chan int
	sent     chan string
	failMore bool
}

func (s *testAlbumCommentSource) AlbumComments(id string, offset int) (*music.CommentPage, error) {
	if id != "8" {
		return nil, fmt.Errorf("unexpected album ID: %s", id)
	}
	s.offsets <- offset
	if offset != 0 && s.failMore {
		s.failMore = false
		return nil, errors.New("offline")
	}
	comments := []music.Comment{{ID: fmt.Sprint(offset), Text: "A comment"}}
	if offset == 0 {
		for i := 1; i < 50; i++ {
			comments = append(comments, music.Comment{ID: fmt.Sprint(i), Text: "Another comment"})
		}
	}
	return &music.CommentPage{Comments: comments, Total: 392, More: offset == 0}, nil
}

// A reply addresses the selected comment and appears as soon as the source confirms it.
func TestReplyToAlbumComment(t *testing.T) {
	a := catalogApp()
	ch := posts(a)
	src := &testAlbumCommentSource{Source: a.library.src, offsets: make(chan int, 2), sent: make(chan string, 1)}
	a.library.src = src
	a.account = &music.Account{ID: "7"}
	d := a.albums["8"]
	d.album.HasComments = true
	d.comments = []music.Comment{{ID: "17", Author: "Listener", Text: "A comment"}}
	for i := range 20 {
		d.comments = append(d.comments, music.Comment{ID: fmt.Sprint(100 + i), Text: "Another album comment"})
	}
	d.commentsPaged.loaded = true
	before := len(d.comments)
	a.open(route{page: pageAlbum, id: "8"})
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("Comments"); err != nil {
		t.Fatal(err)
	}
	composer, ok := tt.Find("Write a comment…")
	if !ok {
		t.Fatal("missing composer")
	}
	tt.Scroll(ui.Point{X: 650, Y: 555}, 0, 900)
	tt.Advance(time.Second)
	tt.Frame()
	if moved, ok := tt.Find("Write a comment…"); !ok || moved.Y != composer.Y || a.pageScroll.Y() < 100 {
		t.Fatalf("composer moved with the list: %v, %v", moved, a.pageScroll.Y())
	}
	tt.Scroll(ui.Point{X: 650, Y: 555}, 0, -2000)
	tt.Advance(time.Second)
	tt.Frame()
	if err := tt.Click("Reply"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("Replying to Listener"); !ok {
		t.Fatal("reply target is not shown in the composer")
	}
	if _, ok := tt.Find("Write a comment…"); ok {
		t.Fatal("a second composer is visible")
	}
	if err := tt.Click("Write a reply…"); err != nil {
		t.Fatal(err)
	}
	tt.Type(" Good point! ")
	tt.Key(0, ui.KeyEnter)
	if got := wait(t, src.sent, "album reply"); got != "8/17/Good point!" {
		t.Errorf("posted %q", got)
	}
	until(t, ch, func() bool { return !d.posting })
	tt.Frame()
	if len(d.comments) != before+1 || d.comments[0].ID != "18" || !tt.HasText("Good point!") {
		t.Fatal("the confirmed reply was not shown alongside the existing comments")
	}
}

func (s *testAlbumCommentSource) Can(what string) bool {
	return what == "postAlbumComment" || s.Source.Can(what)
}

func (s *testAlbumCommentSource) PostAlbumComment(id, text, replyTo string) (*music.Comment, error) {
	s.sent <- id + "/" + replyTo + "/" + text
	return &music.Comment{ID: "18", Text: text}, nil
}

// Album tabs must stay usable even when the full introduction is scrolled.
func TestAlbumTabsStayAvailableAfterScrollingDetails(t *testing.T) {
	a := catalogApp()
	d := a.albums["8"]
	d.album.HasComments = true
	d.album.Description = strings.Repeat("A line of the album introduction.\n", 55)
	d.comments = []music.Comment{{ID: "17", Text: "An album comment"}}
	d.commentsPaged.loaded = true
	a.library.src = &testAlbumCommentSource{Source: a.library.src}
	a.open(route{page: pageAlbum, id: "8"})
	tt := ui.NewTester(a.view, 880, 660)
	tt.Frame()
	if err := tt.Click("Album Details"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("Show More"); ok {
		t.Fatal("description still has an expand button")
	}
	if _, ok := tt.Find(strings.TrimSpace(d.album.Description)); !ok {
		t.Fatal("full description is not present")
	}
	tt.Scroll(ui.Point{X: 650, Y: 520}, 0, 630)
	tt.Advance(time.Second)
	tt.Frame()
	if a.pageScroll.Y() < 200 {
		t.Fatal("test did not scroll into the long description")
	}
	if dir := os.Getenv("MM_FRAMES"); dir != "" {
		saveFrame(t, dir, "album-scrolled-details.png", tt.Image())
	}
	if err := tt.Click("Comments"); err != nil {
		t.Fatal(err)
	}
	if d.tab != collectionDiscussion {
		t.Fatal("did not switch from scrolled details to comments")
	}
	if _, ok := tt.Find("An album comment"); !ok {
		t.Fatal("comment tab did not show comments")
	}
	if err := tt.Click("Songs"); err != nil {
		t.Fatal(err)
	}
	if d.tab != collectionSongs {
		t.Fatal("did not switch back to songs")
	}
}

// Likes stay with the selected album comment and undo a rejected change.
func TestLikeAlbumComment(t *testing.T) {
	a := catalogApp()
	ch := posts(a)
	calls := make(chan [3]string, 2)
	a.library.src = &testAlbumLiker{Source: a.library.src, sent: calls}
	a.account = &music.Account{ID: "7"}
	d := a.albums["8"]
	d.album.HasComments, d.commentsPaged.loaded = true, true
	d.comments = []music.Comment{{ID: "17", Author: "Listener", Text: "An album comment", Likes: 3}}
	a.open(route{page: pageAlbum, id: "8"})
	tt := ui.NewTester(a.view, 880, 700)
	tt.Frame()
	if err := tt.Click("Comments"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Like"); err != nil {
		t.Fatal(err)
	}
	if got := wait(t, calls, "album like"); got != ([3]string{"8", "17", "true"}) {
		t.Fatalf("posted %+v", got)
	}
	if cm := d.comments[0]; !cm.Liked || cm.Likes != 4 {
		t.Fatalf("like was not applied locally: %+v", cm)
	}
	until(t, ch, func() bool { return !d.likesPending["17"] })
	tt.Frame()
	if err := tt.Click("Unlike"); err != nil {
		t.Fatal(err)
	}
	if got := wait(t, calls, "album unlike"); got != ([3]string{"8", "17", "false"}) {
		t.Fatalf("posted %+v", got)
	}
	until(t, ch, func() bool { return !d.likesPending["17"] })
	if cm := d.comments[0]; !cm.Liked || cm.Likes != 4 {
		t.Fatalf("rejected unlike was not reverted: %+v", cm)
	}
}

type testAlbumLiker struct {
	music.Source
	sent chan [3]string
}

func (s *testAlbumLiker) Can(what string) bool {
	return what == "likeAlbumComment" || s.Source.Can(what)
}

func (s *testAlbumLiker) AlbumComments(string, int) (*music.CommentPage, error) {
	return &music.CommentPage{}, nil
}

func (s *testAlbumLiker) LikeAlbumComment(id, commentID string, on bool) error {
	s.sent <- [3]string{id, commentID, fmt.Sprint(on)}
	if !on {
		return errors.New("offline")
	}
	return nil
}

// Opening the share dialog only prepares a note. Publish sends the selected album and its draft.
func TestAlbumShareNote(t *testing.T) {
	a := catalogApp()
	ch := posts(a)
	src := &testNoteSharer{Source: a.library.src, sent: make(chan [3]string, 1)}
	a.library.src = src
	a.account = &music.Account{ID: "7"}
	a.open(route{page: pageAlbum, id: "8"})
	tt := ui.NewTester(a.view, 880, 700)
	tt.Frame()
	if err := tt.Click("Share to Music Notes"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	if a.note.open.Peek() || len(src.sent) != 0 {
		t.Fatal("cancel should close the draft without publishing")
	}
	if err := tt.Click("Share to Music Notes"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Write a note…"); err != nil {
		t.Fatal(err)
	}
	tt.Type("My favorite album")
	if err := tt.Click("Publish Note"); err != nil {
		t.Fatal(err)
	}
	if got := wait(t, src.sent, "published note"); got != ([3]string{"album", "8", "My favorite album"}) {
		t.Fatalf("shared %+v", got)
	}
	until(t, ch, func() bool { return a.toast.Peek() == "Note published" })
	tt.Frame()
	if err := tt.RightClick("詩超絆"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Share to Music Notes"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Publish Note"); err != nil {
		t.Fatal(err)
	}
	if got := wait(t, src.sent, "published song note"); got != ([3]string{"song", "1", ""}) {
		t.Fatalf("shared %+v", got)
	}
	until(t, ch, func() bool { return !a.note.busy })
}

type testNoteSharer struct {
	music.Source
	sent chan [3]string
}

func (s *testNoteSharer) Can(what string) bool {
	return what == "shareNote" || s.Source.Can(what)
}

func (s *testNoteSharer) ShareNote(kind, id, text string) error {
	s.sent <- [3]string{kind, id, text}
	return nil
}

// Returning from an album opened out of Saved Albums restores where the list was scrolled.
func TestSavedAlbumsBackRestoresScroll(t *testing.T) {
	a := newTestApp()
	ch := make(chan func(), 32)
	a.postFn = func(fn func()) { ch <- fn }
	a.library.caps["savedAlbums"] = true
	a.library.caps["album"] = true
	albums := make([]music.Album, 40)
	for i := range albums {
		albums[i] = music.Album{
			ID:   fmt.Sprintf("al-%d", i+1),
			Name: fmt.Sprintf("Saved Album %02d", i+1),
		}
	}
	a.library.savedAlbums = albums
	a.library.savedAlbumsPaged.loaded = true
	a.library.albums = map[string]*albumData{
		"al-25": {album: &music.AlbumPage{Album: albums[24]}},
	}

	a.open(route{page: pageSavedAlbums})
	tt := ui.NewTester(a.view, 1180, 700)
	tt.Frame()
	tt.Scroll(ui.Point{X: 600, Y: 400}, 0, 500)
	tt.Frame()
	before := a.pageScroll.Y()
	if before < 200 {
		t.Fatalf("saved albums did not scroll: Y=%v", before)
	}

	a.open(route{page: pageAlbum, id: "al-25"})
	tt.Frame()
	if a.route.Peek().page != pageAlbum || a.pageScroll.Y() != 0 {
		t.Fatalf("opened album on %+v with Y=%v, want top", a.route.Peek(), a.pageScroll.Y())
	}

	a.back()
	tt.Frame()
	if a.route.Peek().page != pageSavedAlbums {
		t.Fatalf("back went to %+v, want savedAlbums", a.route.Peek())
	}
	if a.pageScroll.Y() != before {
		t.Fatalf("saved albums scroll restored to %v, want %v", a.pageScroll.Y(), before)
	}
}
