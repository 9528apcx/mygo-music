package app

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/local"
	"mygo-music/internal/music"
)

// One chart-card click opens the matched album and Back returns to the chart.
func TestChartAlbumOpensDirectly(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	const chartID, entry = "example-chart", "chart-entry?title=Matched"
	view := route{page: pageBrowse, src: a.library.id, id: chartID}
	a.route.Set(view)
	a.browses[chartID] = &browseData{page: &music.Browse{Sections: []music.Section{{
		Links: []music.Link{{Title: "Matched", Page: entry, Rank: 1}},
	}}}, at: time.Now()}
	fake(a).browse = func(page string) (*music.Browse, error) {
		return &music.Browse{AlbumID: "47", Sections: []music.Section{{
			Albums: []music.Album{{ID: "47", Name: "Matched", ImageURL: "https://example.invalid/cover.jpg"}},
		}}}, nil
	}
	fake(a).album = func(id string) (*music.AlbumPage, error) {
		return &music.AlbumPage{Album: music.Album{ID: id, Name: "Matched"}}, nil
	}
	tt := ui.NewTester(a.view, 1180, 780)
	tt.Frame()
	if a.browses[entry] == nil {
		t.Fatal("the visible chart card did not ask for its missing cover")
	}
	if err := tt.Click("Matched"); err != nil {
		t.Fatal(err)
	}
	runPost(t, ch)
	if a.route.Peek().page != pageAlbum || a.route.Peek().id != "47" {
		t.Fatalf("first click landed on %+v", a.route.Peek())
	}
	if len(a.history) == 0 || a.history[len(a.history)-1] != view {
		t.Fatalf("chart was not the previous page: %+v", a.history)
	}
	runPost(t, ch)
}

// A background cover prefetch failure must not leave a clicked chart album broken with an error.
func TestChartClickRetriesAfterBackgroundLookupFailure(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	const chartID, entry = "example-chart", "chart-entry?title=Later&artist=Band&kind=albums"
	a.route.Set(route{page: pageBrowse, src: a.library.id, id: chartID})
	a.browses[chartID] = &browseData{page: &music.Browse{Sections: []music.Section{{
		Links: []music.Link{{Title: "Later", Subtitle: "Band", Page: entry, Rank: 88}},
	}}}, at: time.Now()}
	calls := 0
	fake(a).browse = func(page string) (*music.Browse, error) {
		calls++
		if calls == 1 {
			return nil, music.ErrUnavailable
		}
		return &music.Browse{AlbumID: "88", Sections: []music.Section{{
			Albums: []music.Album{{ID: "88", Name: "Later"}},
		}}}, nil
	}
	fake(a).album = func(id string) (*music.AlbumPage, error) {
		return &music.AlbumPage{Album: music.Album{ID: id, Name: "Later"}}, nil
	}
	tt := ui.NewTester(a.view, 1180, 780)
	tt.Frame()
	runPost(t, ch)
	if !a.browses[entry].bgFailed || a.browses[entry].err != "" {
		t.Fatalf("expected silent background failure, got %+v", a.browses[entry])
	}
	if err := tt.Click("Later"); err != nil {
		t.Fatal(err)
	}
	runPost(t, ch)
	if a.route.Peek().page != pageAlbum || a.route.Peek().id != "88" {
		t.Fatalf("click after background failure landed on %+v (err=%q)", a.route.Peek(), a.browses[entry].err)
	}
}

// Clicking a chart's web link opens its HTTPS URL while leaving the Browse page in place.
func TestBrowseOpensExternalChart(t *testing.T) {
	a := newTestApp()
	target := "https://rateyourmusic.com/charts/top/album/all-time/"
	a.home = &music.Browse{Sections: []music.Section{{
		Title: "Rate Your Music", LinkList: true,
		Links: []music.Link{{Title: "All-time albums", URL: target}, {Title: "Invalid target", URL: "file:///C:/Windows"}},
	}}}
	var opened []string
	prev := openExternalURL
	openExternalURL = func(url string) error { opened = append(opened, url); return nil }
	defer func() { openExternalURL = prev }()
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	for _, label := range []string{"All-time albums", "Invalid target"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	if a.route.Peek().page != pageHome || len(opened) != 1 || opened[0] != target {
		t.Fatalf("opened %v, route %+v", opened, a.route.Peek())
	}
}

type chartTestSource struct {
	*fakeSource
	imported chan [2]string
}

func (s *chartTestSource) ImportChart(source, text string) error {
	s.imported <- [2]string{source, text}
	return nil
}

// Saving a pasted chart submits the current source and reloads its entries.
func TestBrowseImportsLocalChart(t *testing.T) {
	a := newTestApp()
	const id = "community-chart"
	const target = "https://rateyourmusic.com/charts/top/album/all-time/"
	chart := &music.Browse{Title: "Top Albums", ChartImport: target}
	ch := posts(a)
	source := &chartTestSource{fakeSource: fake(a), imported: make(chan [2]string, 1)}
	source.caps["importChart"] = true
	source.browse = func(string) (*music.Browse, error) {
		return &music.Browse{Title: chart.Title, ChartImport: target, Sections: []music.Section{{
			Links: []music.Link{{Title: "Imported album", Rank: 1, Page: "album-match"}},
		}}}, nil
	}
	a.library.src = source
	a.route.Set(route{page: pageBrowse, id: id, src: a.library.id})
	a.browses[id] = &browseData{page: chart, at: time.Now()}
	tt := ui.NewTester(a.view, 1180, 780)
	tt.Frame()
	if err := tt.Click("Import Local Chart"); err != nil {
		t.Fatal(err)
	}
	const entries = "1\tArtist\tImported album"
	tt.Type(entries)
	if err := tt.Click("Save Chart"); err != nil {
		t.Fatal(err)
	}
	if got := wait(t, source.imported, "the chart import"); got != [2]string{target, entries} {
		t.Fatalf("imported %q", got)
	}
	runPost(t, ch)
	runPost(t, ch)
	if a.browses[id].chartEditing || a.browses[id].page.Sections[0].Links[0].Title != "Imported album" {
		t.Fatal("chart entries did not reload after import")
	}
}

// localApp has only the built-in source, keeping its data in a directory of
// the test's, with no folders yet.
func localApp(t *testing.T) *app {
	t.Helper()
	a := newTestApp()
	a.local = local.New(t.TempDir())
	a.libs = nil
	a.allLibs = nil
	a.library = addFake(a, a.local)
	a.libSig.Set(a.library)
	a.route.Set(route{page: pageHome, src: local.ID})
	return a
}

// A source's own Home shows what it makes up, as a card's click shows: its
// first section of tracks as the feature card, and the rest as shelves.
func TestHomeShowsTheSourcesSections(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	fake(a).home = func() (*music.Browse, error) {
		return &music.Browse{Sections: []music.Section{
			{Title: "For You", Tracks: []music.Track{song("1", "一")}},
			{Title: "New Albums", Albums: []music.Album{{ID: "8", Name: "迷跡波"}}},
			{Title: "Popular", Playlists: []music.Playlist{{ID: "42", Name: "飙升榜"}}},
		}}, nil
	}
	a.loadHome(a.library)
	runPost(t, ch)
	tt := ui.NewTester(a.view, 1200, 1400)
	tt.Frame()
	if _, ok := tt.Find("For You"); !ok {
		t.Fatal("no feature card")
	}
	if err := tt.Click("迷跡波"); err != nil {
		t.Fatal(err)
	}
	if a.route.Peek() != (route{page: pageAlbum, src: "fake", id: "8"}) {
		t.Fatalf("the album's card opened %+v", a.route.Peek())
	}
	tt.Key(0, ui.KeyBack)
	tt.Frame()
	if err := tt.Click("飙升榜"); err != nil {
		t.Fatal(err)
	}
	if a.route.Peek() != (route{page: pagePlaylist, src: "fake", id: "42"}) {
		t.Fatalf("the playlist's card opened %+v", a.route.Peek())
	}
}

// browseApp's source answers with a page of what a page is called, which the
// test finds in asked.
// The profile button sends both actions and keeps the confirmed state after failure.
func TestBrowseCanFollowUser(t *testing.T) {
	a := newTestApp()
	a.account = &music.Account{ID: "7"}
	ch := posts(a)
	calls := make(chan bool, 3)
	a.library.src = &testUserFollower{Source: a.library.src, calls: calls}
	const pageID = "user?id=73"
	profile := &music.BrowseUser{ID: "73"}
	a.library.browses[pageID] = &browseData{page: &music.Browse{Title: "Listener", User: profile}}
	a.route.Set(route{page: pageBrowse, src: "fake", id: pageID})
	tt := ui.NewTester(a.view, 880, 660)
	tt.Frame()
	if err := tt.Click("Follow"); err != nil {
		t.Fatal(err)
	}
	if !wait(t, calls, "follow request") {
		t.Fatal("asked to unfollow")
	}
	runPost(t, ch)
	tt.Frame()
	if !profile.Following {
		t.Fatal("the confirmed follow was not shown")
	}
	if err := tt.Click("Unfollow"); err != nil {
		t.Fatal(err)
	}
	if wait(t, calls, "unfollow request") {
		t.Fatal("asked to follow again")
	}
	runPost(t, ch)
	if !profile.Following {
		t.Fatal("a rejected unfollow changed the confirmed state")
	}
}

type testUserFollower struct {
	music.Source
	calls chan bool
}

func (s *testUserFollower) Can(what string) bool {
	return what == "followUser" || s.Source.Can(what)
}

func (s *testUserFollower) FollowUser(id string, on bool) error {
	s.calls <- on
	if id != "73" || !on {
		return music.ErrUnavailable
	}
	return nil
}

func browseApp() (*app, chan func(), chan string) {
	a := newTestApp()
	ch := posts(a)
	without(a, "isLiked")
	asked := make(chan string, 8)
	fake(a).browse = func(page string) (*music.Browse, error) {
		asked <- page
		return &music.Browse{Title: "Page " + page, Sections: []music.Section{{Tracks: []music.Track{song(page+"-1", "Song of "+page)}}}}, nil
	}
	return a, ch, asked
}

// A section's See All opens the page with the rest of it, once, which back
// and forward go to and from without asking again.
func TestSeeAllOpensBrowsePage(t *testing.T) {
	a, ch, asked := browseApp()
	a.home = &music.Browse{Sections: []music.Section{{Title: "New Albums", Albums: []music.Album{{ID: "8", Name: "迷跡波"}}, MorePage: "albums"}}}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("See All"); err != nil {
		t.Fatal(err)
	}
	browse := route{page: pageBrowse, src: "fake", id: "albums"}
	if a.route.Peek() != browse {
		t.Fatalf("opened %+v", a.route.Peek())
	}
	if page := wait(t, asked, "the page"); page != "albums" {
		t.Fatalf("asked for %q", page)
	}
	runPost(t, ch)
	tt.Frame()
	if _, ok := tt.Find("Page albums"); !ok {
		t.Fatalf("the page shows %q", tt.Texts())
	}

	tt.Key(0, ui.KeyBack)
	tt.Frame()
	if a.route.Peek() != (route{page: pageHome, src: "fake"}) {
		t.Fatalf("back went to %+v", a.route.Peek())
	}
	tt.Key(0, ui.KeyForward)
	tt.Frame()
	if a.route.Peek() != browse {
		t.Fatalf("forward went to %+v", a.route.Peek())
	}
	if _, ok := tt.Find("Page albums"); !ok || len(asked) > 0 {
		t.Errorf("shows %q, asked %d more", tt.Texts(), len(asked))
	}
}

// A page a source made up, opened again a while after it loaded, is asked
// for anew, showing as it was until the answer comes. It was kept until the
// app restarted, so a page of songs played lately never caught up.
func TestBrowsePageFreshensWhenOpenedLater(t *testing.T) {
	a, ch, asked := browseApp()
	a.home = &music.Browse{Sections: []music.Section{{Title: "New Albums", Albums: []music.Album{{ID: "8", Name: "迷跡波"}}, MorePage: "albums"}}}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("See All"); err != nil {
		t.Fatal(err)
	}
	wait(t, asked, "the page")
	runPost(t, ch)
	tt.Key(0, ui.KeyBack)
	tt.Frame()
	a.library.browses["albums"].at = time.Now().Add(-listsFresh - time.Second)
	tt.Key(0, ui.KeyForward)
	tt.Frame()
	if page := wait(t, asked, "the page again"); page != "albums" {
		t.Fatalf("asked for %q", page)
	}
	if _, ok := tt.Find("Page albums"); !ok {
		t.Errorf("showed %q while asking again", tt.Texts())
	}
	runPost(t, ch)
}

// A section's Link opens the page it names, on a page that a link led to too,
// and a track listed on such a page plays from there.
func TestLinkOpensBrowsePage(t *testing.T) {
	a, ch, asked := browseApp()
	a.home = &music.Browse{Sections: []music.Section{{Title: "Moods", Links: []music.Link{{Title: "Calm", Page: "calm"}}}}}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("Calm"); err != nil {
		t.Fatal(err)
	}
	if a.route.Peek() != (route{page: pageBrowse, src: "fake", id: "calm"}) {
		t.Fatalf("opened %+v", a.route.Peek())
	}
	wait(t, asked, "the page")
	runPost(t, ch)
	tt.Frame()
	if err := tt.Click("Song of calm"); err != nil {
		t.Fatal(err)
	}
	if cur := a.pl.Current(); cur == nil || cur.ID != "calm-1" {
		t.Errorf("playing %+v", cur)
	}
}

// An entry a source adds to the sidebar opens the page it names, and is gone
// with the capability of browsing.
func TestNavItemOpensBrowsePage(t *testing.T) {
	a, _, asked := browseApp()
	fake(a).info.Navigation = []music.NavItem{{Title: "Top Songs", Page: "top", Icon: "chart"}}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("Top Songs"); err != nil {
		t.Fatal(err)
	}
	if a.route.Peek() != (route{page: pageBrowse, src: "fake", id: "top"}) {
		t.Fatalf("opened %+v", a.route.Peek())
	}
	if page := wait(t, asked, "the page"); page != "top" {
		t.Fatalf("asked for %q", page)
	}
	without(a, "browse")
	bump(a.libsRev)
	tt.Frame()
	if _, ok := tt.Find("Top Songs"); ok {
		t.Error("the entry stayed without browsing")
	}
}

// A source's Navigation is its sidebar, in its order and by its names, leaving out
// what it doesn't list and what it can't do; with none it gets the app's pages.
func TestNavigationIsTheSidebar(t *testing.T) {
	a, _, _ := browseApp()
	f := fake(a)
	f.caps["stations"], f.caps["liked"], f.caps["shows"] = true, true, true
	f.info.Navigation = []music.NavItem{
		{Title: "Top Songs", Page: "top", Icon: "chart"},
		{Title: "My FM", Builtin: "stations"},
		{Builtin: "home"},
		{Title: "Not Possible", Builtin: "savedAlbums"},
		{Title: "Nonsense", Builtin: "nope"},
	}
	a.library.caps = probeCaps(f)
	without(a, "savedAlbums")
	got := func() []string {
		var labels []string
		for _, item := range a.sidebarItems() {
			labels = append(labels, item.label)
		}
		return labels
	}
	if labels := strings.Join(got(), ","); labels != "Top Songs,My FM,Home" {
		t.Fatalf("sidebar: %s", labels)
	}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("My FM"); err != nil {
		t.Fatal(err)
	}
	if a.route.Peek().page != pageStations {
		t.Fatalf("opened %+v", a.route.Peek())
	}
	if _, ok := tt.Find("Liked Songs"); ok {
		t.Error("an entry the source didn't list")
	}
	f.info.Navigation = nil
	if labels := strings.Join(got(), ","); labels != "Home,Liked Songs,Radio,Podcasts" {
		t.Fatalf("default sidebar: %s", labels)
	}
}

// With no Home of its own, a source's shows what it played lately, which plays,
// and its playlists, which open.
func TestHomeFallsBackToRecentAndPlaylists(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	without(a, "home", "isLiked")
	fake(a).recent = func() ([]music.Track, error) { return []music.Track{song("1", "一")}, nil }
	fake(a).playlists = func() ([]music.Playlist, error) { return []music.Playlist{{ID: "10", Name: "通勤", Mine: true}}, nil }
	a.loadHome(a.library)
	a.loadMine(a.library)
	until(t, ch, func() bool { return len(a.recent) > 0 && len(a.mine) > 0 })
	a.mineCollapsed.Set(true) // for the card to be the one thing showing it
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("一"); err != nil {
		t.Fatal(err)
	}
	if cur := a.pl.Current(); cur == nil || cur.ID != "1" {
		t.Fatalf("playing %+v", cur)
	}
	if err := tt.Click("通勤"); err != nil {
		t.Fatal(err)
	}
	if a.route.Peek() != (route{page: pagePlaylist, src: "fake", id: "10"}) {
		t.Errorf("opened %+v", a.route.Peek())
	}
}

// A source's own Home, slower than its playlists, has them show nowhere on it
// meanwhile: they showed as the fallback Home, which its sections then took the
// place of, moving everything at each launch.
func TestHomeWaitsForTheSourcesOwn(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	without(a, "isLiked")
	answer := make(chan struct{})
	fake(a).home = func() (*music.Browse, error) {
		<-answer
		return &music.Browse{Sections: []music.Section{{Title: "推荐歌单", Playlists: []music.Playlist{{ID: "20", Name: "夜跑"}}}}}, nil
	}
	fake(a).playlists = func() ([]music.Playlist, error) { return []music.Playlist{{ID: "10", Name: "通勤", Mine: true}}, nil }
	a.mineCollapsed.Set(true) // for the sidebar not to list it either
	a.loadHome(a.library)
	a.loadMine(a.library)
	until(t, ch, func() bool { return len(a.mine) > 0 })
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if tt.HasText("通勤") {
		t.Error("the playlists show while Home loads")
	}
	close(answer)
	until(t, ch, func() bool { return a.home != nil })
	tt.Frame()
	if !tt.HasText("夜跑") || tt.HasText("通勤") {
		t.Error("Home isn't the source's own")
	}
}

// A source's Home that has no sections falls back as one that has no Home does.
func TestHomeWithoutSectionsFallsBack(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	fake(a).home = func() (*music.Browse, error) { return &music.Browse{}, nil }
	fake(a).recent = func() ([]music.Track, error) { return []music.Track{song("1", "一")}, nil }
	a.loadHome(a.library)
	runPost(t, ch)
	if a.home != nil || len(a.recent) != 1 {
		t.Errorf("home %+v, recent %+v", a.home, a.recent)
	}
}

// With nothing at all to show, Home says so rather than loading on: and a
// source to sign in to offers that.
func TestHomeEmptyState(t *testing.T) {
	a := newTestApp()
	without(a, "signIn")
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if _, ok := tt.Find("Nothing here yet"); !ok {
		t.Fatalf("Home shows %q", tt.Texts())
	}

	a = newTestApp()
	tt = ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("Sign In"); err != nil {
		t.Fatal(err)
	}
	if !a.signIn.open.Peek() || a.signIn.lib != a.library {
		t.Errorf("the dialog is %+v", a.signIn)
	}
}

// The local files' empty Home asks for a music folder, by the dialog that tests
// replace.
func TestLocalEmptyHomeAddsFolder(t *testing.T) {
	asked := 0
	real := pickFolders
	pickFolders = func(*app, func([]string)) { asked++ }
	defer func() { pickFolders = real }()

	a := localApp(t)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("Add a Music Folder"); err != nil {
		t.Fatal(err)
	}
	if asked != 1 {
		t.Errorf("asked for folders %d times", asked)
	}
}

// Home loads anew once it's been showing a while, but not while it's fresh.
func TestHomeFreshens(t *testing.T) {
	asked := make(chan struct{}, 4)
	a := newTestApp()
	fake(a).home = func() (*music.Browse, error) { asked <- struct{}{}; return nil, nil }

	a.homeAt = time.Now().Add(-homeFresh / 2)
	a.freshenHome()
	if a.homeLoading {
		t.Fatal("loaded Home anew while fresh")
	}
	a.homeAt = time.Now().Add(-2 * homeFresh)
	a.freshenHome()
	wait(t, asked, "Home")
}

// A plugin's Home stays as it was while it loads anew, and a browse page shown
// loads anew when its source says what it lists changed.
func TestLibraryChangedReloadsWhatShows(t *testing.T) {
	a, ch, asked := browseApp()
	a.browses["top"] = &browseData{page: &music.Browse{Title: "Old"}}
	a.browses["other"] = &browseData{page: &music.Browse{Title: "Other"}}
	a.home = &music.Browse{Sections: []music.Section{{Title: "Old Home"}}}
	a.route.Set(route{page: pageBrowse, src: "fake", id: "top"})

	a.libraryChanged(a.library)
	if a.home == nil || a.browses["top"].page == nil || a.browses["top"].page.Title != "Old" {
		t.Errorf("what shows went: home %+v, page %+v", a.home, a.browses["top"].page)
	}
	if a.browses["other"] != nil {
		t.Error("a page not showing was kept")
	}
	if page := wait(t, asked, "the page shown"); page != "top" {
		t.Fatalf("asked for %q", page)
	}
	until(t, ch, func() bool { return a.browses["top"].page.Title == "Page top" })
}

func TestChartStaleOfflineKeepsCachedPageSilently(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	fake(a).browse = func(string) (*music.Browse, error) {
		return nil, errors.New("offline")
	}
	pageID := "chart?source=bea-all"
	cached := &music.Browse{Title: "Top Albums of All Time"}
	a.browses[pageID] = &browseData{
		page: cached,
		at:   time.Now().Add(-2 * chartFreshFor(pageID)),
	}

	a.loadBrowse(a.library, pageID, false)
	runPost(t, ch)

	d := a.browses[pageID]
	if d.page != cached {
		t.Fatalf("cached chart page was lost: %+v", d.page)
	}
	if d.err != "" {
		t.Fatalf("expected zero error when serving cached chart offline, got %q", d.err)
	}
}

func TestPrewarmChartsAndLastFMTags(t *testing.T) {
	for _, tag := range []string{"shoegaze", "ambient", "jazz", "experimental", "post-punk", "hip-hop", "electronic"} {
		if got := lastFMChartTag("netease-cloud-music", "chart?source=lastfm-"+tag); got != tag {
			t.Fatalf("lastFMChartTag(%q) = %q", tag, got)
		}
	}

	a := newTestApp()
	ch := posts(a)
	fake(a).browse = func(page string) (*music.Browse, error) {
		if page == "chart?source=fail" {
			return nil, errors.New("network error")
		}
		return &music.Browse{Title: "Warmed " + page}, nil
	}

	done := make(chan struct{})
	go func() {
		a.runChartPrewarm(a.library, []string{"chart?source=bea-all", "chart?source=fail"}, 0, 0)
		close(done)
	}()
	until(t, ch, func() bool {
		d := a.browses["chart?source=bea-all"]
		return d != nil && d.page != nil && d.page.Title == "Warmed chart?source=bea-all"
	})
	<-done
	if d := a.browses["chart?source=fail"]; d != nil && d.err != "" {
		t.Fatalf("prewarm should stay silent on failure, got err %q", d.err)
	}
}

func TestChartMatchedCoverHelper(t *testing.T) {
	p := &music.Browse{
		Sections: []music.Section{{
			Albums: []music.Album{{ID: "1", ImageURL: "https://p1.music.126.net/hi.jpg"}},
		}},
	}
	if got := chartMatchedCover(p); got != "https://p1.music.126.net/hi.jpg" {
		t.Fatalf("chartMatchedCover = %q", got)
	}
}
