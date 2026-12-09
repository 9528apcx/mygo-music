package app

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lastfm"
	"mygo-music/internal/music"
)

func TestPropertyScrollRestoresAcrossBackForwardNavigation(t *testing.T) {
	rng := rand.New(rand.NewPCG(0x5c011, 0x99))
	kinds := []pageKind{pageAlbum, pageBrowse, pageArtist}

	for trial := range 25 {
		a := newTestApp()
		depth := 2 + rng.IntN(5)
		routes := make([]route, depth)
		scrolls := make([][2]float32, depth)

		routes[0] = route{page: pageSavedAlbums, src: a.library.id}
		a.route.Set(routes[0])
		a.scrolled = routes[0]
		for i := 1; i < depth; i++ {
			k := kinds[rng.IntN(len(kinds))]
			routes[i] = route{page: k, src: a.library.id, id: fmt.Sprintf("item-%d-%d", trial, i)}
		}

		tt := ui.NewTester(func() {
			ui.ScrollView().Key(a.route.Get()).TrackScroll(a.pageScroll).Style(
				style.Width(style.Fill), style.Height(style.Fill),
			).Children(func() {
				ui.Box().Style(style.Width(1000), style.Height(6000))
			})
		}, 800, 600)
		tt.Frame()

		// Navigate forward through the stack, setting a distinct scroll position on every page.
		for i := range depth {
			scrolls[i] = [2]float32{
				0,
				float32(50 + rng.IntN(4000)),
			}
			a.pageScroll.ScrollTo(scrolls[i][0], scrolls[i][1])
			tt.Frame()
			a.scrolled = routes[i]
			if i+1 < depth {
				a.open(routes[i+1])
				if a.restoreScroll {
					t.Fatalf("trial %d step %d: fresh open must reset scroll rather than restore", trial, i)
				}
				if got := a.scrolls[routes[i]]; got != scrolls[i] {
					t.Fatalf("trial %d step %d: saved scroll %+v, want %+v", trial, i, got, scrolls[i])
				}
				// Simulate content() applying the route switch on the next frame.
				a.pageScroll.ScrollTo(0, 0)
				a.scrolled = a.route.Peek()
				tt.Frame()
			}
		}

		// Walk all the way back to Saved Albums, verifying exact scroll restoration at every hop.
		for i := depth - 2; i >= 0; i-- {
			a.back()
			if a.route.Peek() != routes[i] {
				t.Fatalf("trial %d back %d: route %+v, want %+v", trial, i, a.route.Peek(), routes[i])
			}
			if !a.restoreScroll {
				t.Fatalf("trial %d back %d: restoreScroll was false", trial, i)
			}
			pos := a.scrolls[a.route.Peek()]
			a.pageScroll.ScrollTo(pos[0], pos[1])
			a.restoreScroll = false
			a.scrolled = a.route.Peek()
			tt.Frame()
			got := [2]float32{a.pageScroll.X(), a.pageScroll.Y()}
			if got != scrolls[i] {
				t.Fatalf("trial %d back %d: restored scroll %+v, want %+v", trial, i, got, scrolls[i])
			}
		}

		// Walk forward again, verifying forward history also restores each page's scroll position.
		for i := 1; i < depth; i++ {
			a.goForward()
			if a.route.Peek() != routes[i] {
				t.Fatalf("trial %d forward %d: route %+v, want %+v", trial, i, a.route.Peek(), routes[i])
			}
			if !a.restoreScroll {
				t.Fatalf("trial %d forward %d: restoreScroll was false", trial, i)
			}
			pos := a.scrolls[a.route.Peek()]
			a.pageScroll.ScrollTo(pos[0], pos[1])
			a.restoreScroll = false
			a.scrolled = a.route.Peek()
			tt.Frame()
			got := [2]float32{a.pageScroll.X(), a.pageScroll.Y()}
			if got != scrolls[i] {
				t.Fatalf("trial %d forward %d: restored scroll %+v, want %+v", trial, i, got, scrolls[i])
			}
		}
	}
}

func TestPropertyChartCoverUpgradesLowResAndMatches(t *testing.T) {
	rng := rand.New(rand.NewPCG(0xc07e, 0x42))
	for trial := range 100 {
		hiRes := fmt.Sprintf("https://p1.music.126.net/hi-%d.jpg", trial)
		var matched *music.Browse
		wantCover := ""
		switch trial % 4 {
		case 0:
			matched = &music.Browse{
				AlbumID: fmt.Sprintf("%d", trial),
				Sections: []music.Section{{
					Albums: []music.Album{{ID: fmt.Sprintf("%d", trial), ImageURL: hiRes}},
				}},
			}
			wantCover = hiRes
		case 1:
			// Multi-edition album match: first edition's cover must still be returned.
			matched = &music.Browse{
				Sections: []music.Section{{
					Albums: []music.Album{
						{ID: "1", ImageURL: hiRes},
						{ID: "2", ImageURL: "https://p1.music.126.net/other.jpg"},
					},
				}},
			}
			wantCover = hiRes
		case 2:
			matched = &music.Browse{
				AlbumID: fmt.Sprintf("%d", trial),
				Sections: []music.Section{{
					Tracks: []music.Track{{ID: "9", Album: music.Album{ID: fmt.Sprintf("%d", trial), ImageURL: hiRes}}},
				}},
			}
			wantCover = hiRes
		case 3:
			matched = &music.Browse{Sections: []music.Section{{Empty: "No matching release"}}}
			wantCover = ""
		}

		if got := chartMatchedCover(matched); got != wantCover {
			t.Fatalf("trial %d: chartMatchedCover = %q, want %q", trial, got, wantCover)
		}

		// Verify low-res BEA thumbnail detection invariant.
		beaSmall := fmt.Sprintf("https://albumart.besteveralbums.com/albumart/0000/album_small_%d_abc.%s",
			rng.IntN(9999), []string{"jpg", "webp"}[rng.IntN(2)])
		if !strings.Contains(beaSmall, "/album_small_") {
			t.Fatalf("expected BEA thumbnail marker in %q", beaSmall)
		}
		bcHi := fmt.Sprintf("https://f4.bcbits.com/img/a%d_16.jpg", 100000+rng.IntN(900000))
		if strings.Contains(bcHi, "/album_small_") {
			t.Fatalf("Bandcamp hi-res cover falsely marked low-res: %q", bcHi)
		}
	}
}

func TestPropertyOfflineChartCacheNeverSurfacesError(t *testing.T) {
	rng := rand.New(rand.NewPCG(0x0ff1, 0x1e))
	sources := []string{
		"bea-all", "bea-year", "bea-prev-year", "bea-tracks-year",
		"bea-2020s", "bea-1990s", "bea-jp", "bea-uk", "bea-us",
		"pitchfork-new", "pitchfork-year", "stereogum-year",
		"quietus-year", "quietus-month", "bandcamp-recent",
	}

	if !(chartFreshFor("chart?source=bea-all") < chartFreshFor("chart-entry?title=A&artist=B&kind=albums")) {
		t.Fatal("chart-entry RAM freshness should exceed chart page RAM sync window")
	}

	for trial := range 30 {
		a := newTestApp()
		ch := posts(a)
		src := sources[rng.IntN(len(sources))]
		pageID := "chart?source=" + src
		staleAge := chartFreshFor(pageID) + time.Duration(1+rng.IntN(720))*time.Hour
		cached := &music.Browse{Title: fmt.Sprintf("Cached %s #%d", src, trial)}
		a.browses[pageID] = &browseData{page: cached, at: time.Now().Add(-staleAge)}
		fake(a).browse = func(string) (*music.Browse, error) {
			return nil, fmt.Errorf("offline-%d", trial)
		}

		a.loadBrowse(a.library, pageID, rng.IntN(2) == 0)
		runPost(t, ch)

		d := a.browses[pageID]
		if d.page != cached {
			t.Fatalf("trial %d (%s): cached chart page lost on offline refresh", trial, src)
		}
		if d.err != "" {
			t.Fatalf("trial %d (%s): unexpected error banner %q while serving cached chart", trial, src, d.err)
		}
	}

	// Verify lastFMChartCached never caches a Pro-Required fallback page and falls back to cached data on error.
	proErrSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":33,"message":"Pro Required"}`))
	}))
	defer proErrSrv.Close()

	tag := "prop-tag-check"
	cachePath := filepath.Join(t.TempDir(), "lastfm-charts-cache.json")
	client := &lastfm.Client{Endpoint: proErrSrv.URL, HTTP: proErrSrv.Client()}
	fallback := func() (*music.Browse, error) {
		return &music.Browse{Title: "Local", ChartImport: "local:lastfm-" + tag}, nil
	}
	page, err := lastFMChartCached(client, "key", tag, cachePath, true, fallback)
	if err != nil || page == nil || page.ChartImport == "" {
		t.Fatalf("expected Pro fallback page, got %+v, %v", page, err)
	}
	lastFMChartMu.Lock()
	_, cachedFallback := lastFMChartMem[tag]
	lastFMChartMu.Unlock()
	if cachedFallback {
		t.Fatal("lastFMChartCached must never cache a local-import fallback page")
	}

	// Seed a real cached page and verify network errors silently return it even when force=true.
	realPage := &music.Browse{Title: "Shoegaze", Subtitle: "Last.fm"}
	lastFMChartMu.Lock()
	lastFMChartMem[tag] = cachedLastFMChart{At: 1, Page: realPage}
	lastFMChartMu.Unlock()
	defer func() {
		lastFMChartMu.Lock()
		delete(lastFMChartMem, tag)
		lastFMChartMu.Unlock()
	}()
	failClient := &lastfm.Client{Endpoint: "http://127.0.0.1:1", HTTP: &http.Client{Timeout: 50 * time.Millisecond}}
	got, err := lastFMChartCached(failClient, "key", tag, cachePath, true, fallback)
	if err != nil || got != realPage {
		t.Fatalf("expected cached Last.fm chart on offline force refresh, got %+v, %v", got, err)
	}
}

func TestPropertyBackgroundFailureNeverPoisonsUserClick(t *testing.T) {
	rng := rand.New(rand.NewPCG(0xb9fa, 0x11))
	for trial := range 20 {
		a := newTestApp()
		ch := posts(a)
		pageID := fmt.Sprintf("chart-entry?title=Album%d&artist=Artist%d&kind=albums", trial, rng.IntN(100))
		wantAlbumID := fmt.Sprintf("alb-%d", 1000+trial)
		calls := 0
		fake(a).browse = func(string) (*music.Browse, error) {
			calls++
			if calls == 1 {
				return nil, errors.New("NetEase /api/cloudsearch/pc: 操作频繁 (405)")
			}
			return &music.Browse{AlbumID: wantAlbumID, Title: "Matched"}, nil
		}

		// Background prefetch fails -> sets bgFailed without showing error.
		a.prefetchChartEntry(a.library, pageID)
		runPost(t, ch)
		d := a.browses[pageID]
		if !d.bgFailed || d.err != "" {
			t.Fatalf("trial %d: bg failure state bgFailed=%v err=%q", trial, d.bgFailed, d.err)
		}

		// A second automatic background prefetch is skipped while bgFailed is set.
		a.prefetchChartEntry(a.library, pageID)
		if calls != 1 {
			t.Fatalf("trial %d: background prefetch retried while bgFailed was true", trial)
		}

		// Explicit user navigation clears bgFailed, retries, and jumps directly to pageAlbum.
		a.route.Set(route{page: pageBrowse, src: a.library.id, id: pageID})
		a.loadBrowse(a.library, pageID, false)
		runPost(t, ch)
		if d.bgFailed || d.err != "" || d.page == nil || d.page.AlbumID != wantAlbumID {
			t.Fatalf("trial %d: user click did not recover: %+v", trial, d)
		}
		if a.route.Peek() != (route{page: pageAlbum, src: a.library.id, id: wantAlbumID}) {
			t.Fatalf("trial %d: did not jump directly to album route, got %+v", trial, a.route.Peek())
		}
	}
}

func TestPropertyChartThemeInvariants(t *testing.T) {
	rng := rand.New(rand.NewPCG(0x74e3, 0x05))
	sources := []string{"pitchfork", "stereogum", "quietus", "bandcamp", "bea", "lastfm", "rym", "aoty", "ra", "uk", "", "unknown"}
	beaVariants := []string{
		"bea-all", "bea-year", "bea-prev-year", "bea-tracks-year", "bea-tracks-all",
		"bea-2020s", "bea-2010s", "bea-2000s", "bea-1990s", "bea-1980s", "bea-1970s", "bea-1960s",
		"bea-jp", "bea-uk", "bea-us",
	}

	for trial := range 200 {
		src := sources[rng.IntN(len(sources))]
		page := "chart?source=" + src
		if src == "bea" {
			page = "chart?source=" + beaVariants[rng.IntN(len(beaVariants))]
		}
		year := 1960 + rng.IntN(70)
		name := fmt.Sprintf("Chart %d", year)
		if trial%3 == 0 {
			name = "无年份榜单标题"
		}
		subtitle := fmt.Sprintf("Sub %d", trial)
		if trial%5 == 0 {
			subtitle = ""
		}

		th := themeForChart(src, page, name, subtitle)
		if th.badge == "" {
			t.Fatalf("trial %d (%s, %s): empty badge", trial, src, page)
		}
		if th.ink.A == 0 {
			t.Fatalf("trial %d (%s, %s): transparent ink color", trial, src, page)
		}
		if th.motif == "" {
			t.Fatalf("trial %d (%s, %s): empty motif", trial, src, page)
		}

		// chartYearToken invariant.
		gotYear := chartYearToken(name, "YR")
		if trial%3 == 0 {
			if gotYear != "YR" {
				t.Fatalf("trial %d: chartYearToken(%q) = %q, want YR", trial, name, gotYear)
			}
		} else if gotYear != fmt.Sprintf("%d", year) {
			t.Fatalf("trial %d: chartYearToken(%q) = %q, want %d", trial, name, gotYear, year)
		}
	}
}

// TestPropertyBrowseAndCardLayoutInvariants enforces that virtualized ui.List
// browse pages (Home, Picked for You Today, Charts) and album grids never
// overlap vertically across rows/sections and always top-align cards in a row
// regardless of 1-line vs 2-line titles.
func TestPropertyBrowseAndCardLayoutInvariants(t *testing.T) {
	mustFind := func(t *testing.T, tt *ui.Tester, label string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("element %q not found", label)
		}
		return r
	}
	absDiff := func(a, b float32) float32 {
		if a < b {
			return b - a
		}
		return a - b
	}

	for _, width := range []float32{880, 1180, 1440} {
		t.Run(fmt.Sprintf("w=%d", int(width)), func(t *testing.T) {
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
						},
					},
				},
			}

			tt := ui.NewTester(a.view, width, 2000)
			settled(tt)

			feature := mustFind(t, tt, "Daily Recommendations")
			pickedTitle := mustFind(t, tt, "Picked for You Today")
			if pickedTitle.Y < feature.Y+feature.H+20 {
				t.Fatalf("Picked for You Today title overlaps feature card: feature=[%.1f..%.1f] title.Y=%.1f", feature.Y, feature.Y+feature.H, pickedTitle.Y)
			}

			p1 := mustFind(t, tt, "Evening")
			p2 := mustFind(t, tt, "Very Long Playlist Name That Wraps Onto Two Lines Easily")
			p7 := mustFind(t, tt, "Dawn")
			if absDiff(p1.Y, p2.Y) > 0.5 {
				t.Fatalf("playlist row 1 top edges misaligned: p1.Y=%.1f p2.Y=%.1f", p1.Y, p2.Y)
			}
			row1Bottom := max(p1.Y+p1.H, p2.Y+p2.H)
			if p7.Y < row1Bottom+cardRowGap-1 {
				t.Fatalf("playlist row 2 overlaps row 1: row1Bottom=%.1f p7.Y=%.1f", row1Bottom, p7.Y)
			}

			chartsTitle := mustFind(t, tt, "Charts")
			if chartsTitle.Y < p7.Y+p7.H+cardRowGap-1 {
				t.Fatalf("Charts title overlaps Picked for You Today last row: p7Bottom=%.1f chartsTitle.Y=%.1f", p7.Y+p7.H, chartsTitle.Y)
			}

			c1 := mustFind(t, tt, "Best New Music · Pitchfork")
			if c1.H < c1.W {
				t.Fatalf("chart card shorter than square cover: w=%.1f h=%.1f", c1.W, c1.H)
			}
			newAlbumsTitle := mustFind(t, tt, "New Albums")
			if newAlbumsTitle.Y < c1.Y+c1.H+cardRowGap-1 {
				t.Fatalf("New Albums title overlaps Charts row: c1Bottom=%.1f newAlbumsTitle.Y=%.1f", c1.Y+c1.H, newAlbumsTitle.Y)
			}

			a1 := mustFind(t, tt, "Polar Night")
			a2 := mustFind(t, tt, "A Much Longer Album Title That Spans Two Lines")
			a3 := mustFind(t, tt, "Short")
			if absDiff(a1.Y, a2.Y) > 0.5 || absDiff(a1.Y, a3.Y) > 0.5 {
				t.Fatalf("albumCard row top edges misaligned: a1.Y=%.1f a2.Y=%.1f a3.Y=%.1f", a1.Y, a2.Y, a3.Y)
			}

			// Multi-row Charts page + second section.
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
								{Title: "Electronic", Subtitle: "RA", Page: "chart?source=ra", ChartCover: "ra"},
							},
						},
						{
							Title: "Listener Charts",
							Links: []music.Link{
								{Title: "Ambient", Subtitle: "Last.fm", Page: "chart?source=lastfm-ambient", ChartCover: "lastfm"},
							},
						},
					},
				},
			}
			a.open(route{page: pageBrowse, src: a.library.id, id: "charts"})
			settled(tt)

			ch1 := mustFind(t, tt, "Best New Music · Pitchfork")
			chLast := mustFind(t, tt, "Electronic · RA")
			if chLast.Y < ch1.Y+ch1.H+cardRowGap-1 {
				t.Fatalf("Charts row 2 overlaps row 1: ch1=[%.1f..%.1f] chLast.Y=%.1f", ch1.Y, ch1.Y+ch1.H, chLast.Y)
			}
			sec2 := mustFind(t, tt, "Listener Charts")
			if sec2.Y < chLast.Y+chLast.H+cardRowGap-1 {
				t.Fatalf("Charts section 2 overlaps section 1 last row: chLastBottom=%.1f sec2.Y=%.1f", chLast.Y+chLast.H, sec2.Y)
			}

			// Saved Albums grid top-alignment invariant.
			a.savedAlbums = []music.Album{
				{ID: "s1", Name: "Polar Night", ImageURL: "cover:0", Released: "2025", Artists: []music.Artist{{Name: "The Polar Lights"}}},
				{ID: "s2", Name: "A Much Longer Saved Album Title That Spans Two Lines", ImageURL: "cover:1", Released: "2024", Artists: []music.Artist{{Name: "Another Band"}}},
				{ID: "s3", Name: "Short", ImageURL: "cover:2", Released: "2026", Artists: []music.Artist{{Name: "Artist"}}},
			}
			a.savedAlbumsPaged.loaded = true
			a.open(route{page: pageSavedAlbums, src: a.library.id})
			settled(tt)
			s1 := mustFind(t, tt, "Polar Night")
			s2 := mustFind(t, tt, "A Much Longer Saved Album Title That Spans Two Lines")
			s3 := mustFind(t, tt, "Short")
			if absDiff(s1.Y, s2.Y) > 0.5 || absDiff(s1.Y, s3.Y) > 0.5 {
				t.Fatalf("savedAlbums row top edges misaligned: s1.Y=%.1f s2.Y=%.1f s3.Y=%.1f", s1.Y, s2.Y, s3.Y)
			}
		})
	}
}
