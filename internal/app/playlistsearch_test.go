package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// Long details scroll on their own, and a playlist discussion can open its author's profile.
func TestPlaylistDetailsAndComments(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	without(a, "isLiked")
	a.library.src = &testPlaylistDiscussion{Source: a.library.src}
	pl := a.playlists["10"]
	pl.Description = strings.Repeat("A longer line of the playlist description.\n", 45) + "End of introduction."
	tt := ui.NewTester(a.view, 880, 660)
	tt.Frame()
	if err := tt.Click("Playlist Details"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find(pl.Description); !ok {
		t.Fatal("the full description is missing")
	}
	tt.Scroll(ui.Point{X: 650, Y: 495}, 0, 630)
	tt.Advance(time.Second)
	tt.Frame()
	if a.pageScroll.Y() < 200 {
		t.Fatal("the long description would not scroll")
	}
	if err := tt.Click("Comments"); err != nil {
		t.Fatal(err)
	}
	runPost(t, ch)
	tt.Frame()
	if err := tt.Click("Write a comment…"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Great playlist")
	tt.Key(0, ui.KeyEnter)
	runPost(t, ch)
	tt.Frame()
	if !tt.HasText("Great playlist") {
		t.Fatal("the playlist did not show the posted comment")
	}
	author, ok := tt.Find("Other listener")
	if !ok {
		t.Fatal("the author is missing")
	}
	tt.ClickAt(ui.Point{X: author.X + 4, Y: author.Y + author.H/2})
	tt.Frame()
	if a.route.Peek().page != pageBrowse || a.route.Peek().id != "user?id=73" {
		t.Fatalf("opened %+v instead of the author's profile", a.route.Peek())
	}
}

type testPlaylistDiscussion struct{ music.Source }

func (s *testPlaylistDiscussion) Can(what string) bool {
	return what == "playlistComments" || what == "postPlaylistComment" || s.Source.Can(what)
}

func (s *testPlaylistDiscussion) PlaylistComments(id string, offset int) (*music.CommentPage, error) {
	if id != "10" || offset != 0 {
		return nil, fmt.Errorf("unexpected playlist comment request: %s/%d", id, offset)
	}
	return &music.CommentPage{Total: 1, Comments: []music.Comment{
		{ID: "5", Text: "Good selection", Author: "Other listener", AuthorPage: "user?id=73"},
	}}, nil
}

func (s *testPlaylistDiscussion) PostPlaylistComment(id, text, replyTo string) (*music.Comment, error) {
	if id != "10" || text != "Great playlist" || replyTo != "" {
		return nil, fmt.Errorf("unexpected playlist comment: %s/%s/%s", id, text, replyTo)
	}
	return &music.Comment{ID: "6", Author: "Me", Text: text}, nil
}

func (s *testPlaylistDiscussion) LikePlaylistComment(string, string, bool) error {
	return music.ErrUnsupported
}

// The floating arrow brings a long playlist back to its first row.
func TestPlaylistBackToTop(t *testing.T) {
	a := editTestApp()
	pl := a.playlists["10"]
	for i := 3; i <= 50; i++ {
		pl.Tracks = append(pl.Tracks, song(fmt.Sprint(i), fmt.Sprintf("Track %d", i)))
	}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Scroll(ui.Point{X: 700, Y: 500}, 0, 1500)
	tt.Frame()
	if err := tt.Click("Back to Top"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("一张相片"); !ok {
		t.Fatal("the arrow did not return to the first song")
	}
}

// Searching can find a song by artist and play it in the original list.
func TestPlaylistSearch(t *testing.T) {
	a := editTestApp()
	pl := a.playlists["10"]
	pl.Tracks[1].Artists = []music.Artist{{Name: "Forest Band"}}
	pl.Tracks = append(pl.Tracks, song("3", "第三首"))
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("Search Playlist"); err != nil {
		t.Fatal(err)
	}
	tt.Type("forest band")
	tt.Frame()
	if _, ok := tt.Find("一张相片"); ok {
		t.Fatal("a song that did not match is still visible")
	}
	if err := tt.Click("宝船"); err != nil {
		t.Fatal(err)
	}
	if current := a.pl.Current(); current == nil || current.ID != "2" || len(a.pl.Queue()) != 3 {
		t.Fatalf("search result played with the wrong queue: %v", a.pl.Queue())
	}
	if err := tt.Click("Close Playlist Search"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("一张相片"); !ok {
		t.Fatal("closing the search did not restore the playlist")
	}
	if err := tt.Click("Search Playlist"); err != nil {
		t.Fatal(err)
	}
	tt.Type("no such song")
	tt.Frame()
	if _, ok := tt.Find("No matching songs"); !ok {
		t.Fatal("a search with no matches did not say so")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if _, ok := tt.Find("一张相片"); !ok {
		t.Fatal("Escape did not restore the playlist")
	}
}
