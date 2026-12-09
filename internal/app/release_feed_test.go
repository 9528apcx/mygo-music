package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// The newest releases appear while the listener stays on the page.
func TestReleaseFeedRefreshesWhileOpen(t *testing.T) {
	a, ch, asked := browseApp()
	title := "First Release"
	fake(a).browse = func(page string) (*music.Browse, error) {
		asked <- page
		items := make([]music.Release, 23)
		items[0].Album = &music.Album{ID: "1", Name: title}
		for i := 1; i < len(items); i++ {
			items[i].Album = &music.Album{ID: fmt.Sprint(i + 1), Name: fmt.Sprintf("Older release %d", i)}
		}
		return &music.Browse{Releases: &music.ReleaseFeed{Items: items}}, nil
	}
	a.open(route{page: pageBrowse, id: "new-music"})
	wait(t, asked, "the first page")
	runPost(t, ch)
	tt := ui.NewTester(a.view, 1200, 720)
	if !tt.HasText("First Release") {
		t.Fatal("the first release is missing")
	}
	title = "Newly Scanned Release"
	tt.Advance(5*time.Minute + time.Second)
	wait(t, asked, "a refresh of the open page")
	tt.Scroll(ui.Point{X: 700, Y: 500}, 0, 1100)
	tt.Frame()
	runPost(t, ch)
	tt.Frame()
	if got := a.library.browses[a.route.Peek().id].page.Releases.Items[0].Album.Name; got != "First Release" {
		t.Fatal("the page changed while the listener was reading older releases")
	}
	if err := tt.Click("Back to Top"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Newly Scanned Release") {
		t.Fatal("the page did not show the new release")
	}
}

// Scrolling appends older releases to the same page and the floating arrow returns to the header.
func TestReleaseFeedScrollsAndReturnsToTop(t *testing.T) {
	a, ch, asked := browseApp()
	list := make([]music.Release, 28)
	for i := range list {
		list[i] = music.Release{
			Album: &music.Album{ID: fmt.Sprint(i + 1), Name: fmt.Sprintf("Release %02d", i+1)},
			Kind:  "EP", Released: "2026-11-19",
		}
	}
	fake(a).browse = func(page string) (*music.Browse, error) {
		asked <- page
		releases := &music.ReleaseFeed{Items: list[:20], NextPage: "older"}
		if page == "older" {
			releases = &music.ReleaseFeed{Items: list[19:]}
		}
		return &music.Browse{Title: "New Music", Releases: releases}, nil
	}
	a.open(route{page: pageBrowse, id: "new-music"})
	wait(t, asked, "the first page")
	runPost(t, ch)
	tt := ui.NewTester(a.view, 1200, 720)
	tt.Frame()
	if !tt.HasText("2026-11-19") {
		t.Fatal("release date is missing")
	}
	if len(asked) > 0 {
		t.Fatal("loaded older releases at the top")
	}
	tt.Scroll(ui.Point{X: 700, Y: 500}, 0, 1100)
	tt.Frame()
	if got := wait(t, asked, "older releases"); got != "older" {
		t.Fatalf("requested %q instead of loading older releases", got)
	}
	runPost(t, ch)
	tt.Frame()
	if a.route.Peek().id != "new-music" || len(a.library.browses[a.route.Peek().id].page.Releases.Items) != len(list) {
		t.Fatal("older releases did not append to the open page without duplicates")
	}
	if err := tt.Click("Back to Top"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Release 01") {
		t.Fatal("the arrow did not return to the first release")
	}
}

// Each credited artist opens their own page without activating the release row.
func TestReleaseFeedArtistCreditOpensArtist(t *testing.T) {
	a, ch, asked := browseApp()
	fake(a).browse = func(page string) (*music.Browse, error) {
		asked <- page
		return &music.Browse{Releases: &music.ReleaseFeed{Items: []music.Release{
			{Album: &music.Album{ID: "14", Name: "Album", Artists: []music.Artist{
				{ID: "6", Name: "First Artist"}, {ID: "7", Name: "Second Artist"},
			}}},
		}}}, nil
	}
	a.open(route{page: pageBrowse, id: "new-music"})
	wait(t, asked, "the first page")
	runPost(t, ch)
	tt := ui.NewTester(a.view, 1200, 720)
	if err := tt.Click("Second Artist"); err != nil {
		t.Fatal(err)
	}
	if a.route.Peek().page != pageArtist || a.route.Peek().id != "7" {
		t.Fatalf("clicked artist credit opened %+v", a.route.Peek())
	}
}

// Grouped single or album release rows also expose a context menu.
func TestReleaseFeedAlbumRowContextMenu(t *testing.T) {
	a, ch, asked := browseApp()
	fake(a).browse = func(page string) (*music.Browse, error) {
		asked <- page
		return &music.Browse{Releases: &music.ReleaseFeed{Items: []music.Release{
			{
				Kind: "Single",
				Album: &music.Album{
					ID:   "99",
					Name: "THE SESSIONIST",
					Artists: []music.Artist{
						{ID: "6", Name: "Bongani Sessionist"},
					},
				},
			},
		}}}, nil
	}
	var copied string
	prevCopy := copyText
	copyText = func(text string) error { copied = text; return nil }
	defer func() { copyText = prevCopy }()

	a.open(route{page: pageBrowse, id: "new-music"})
	wait(t, asked, "the first page")
	runPost(t, ch)
	tt := ui.NewTester(a.view, 1200, 720)
	if err := tt.RightClick("THE SESSIONIST"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Copy Album and Artists"); err != nil {
		t.Fatalf("%v; the menu shows %q", err, tt.Menu())
	}
	if copied != "THE SESSIONIST - Bongani Sessionist" {
		t.Fatalf("copied %q", copied)
	}
	if err := tt.RightClick("THE SESSIONIST"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Go to Album: THE SESSIONIST"); err != nil {
		t.Fatalf("%v; the menu shows %q", err, tt.Menu())
	}
	if a.route.Peek().page != pageAlbum || a.route.Peek().id != "99" {
		t.Fatalf("menu opened %+v", a.route.Peek())
	}
}
