package app

import (
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// Pages a source makes up itself: what its Home shows, and any other, opened
// from a link, a section's "see all" or an entry it adds to the sidebar. A page
// goes in rows of a list, built only as they scroll into view: a library's
// albums can be thousands.

// chartFresh keeps Last.fm tag charts cached on disk for 12 hours; plugin-backed
// chart pages keep a short 15s RAM sync window so background SWR updates written
// to the plugin's disk cache become visible in the same session without restart.
const chartFresh = 12 * time.Hour

func chartFreshFor(page string) time.Duration {
	if strings.HasPrefix(page, "chart-entry?") {
		return 30 * 24 * time.Hour
	}
	if strings.HasPrefix(page, "chart?source=") {
		return 15 * time.Second
	}
	return listsFresh
}

// browseData is what the app has of a page, kept as it loads anew.
type browseData struct {
	page                      *music.Browse
	at                        time.Time // when page came
	loading                   bool
	following                 bool
	err                       string
	bgFailed                  bool // a background cover lookup failed; user click still retries
	releases                  *releaseFeedState
	chartEditing, chartSaving bool
	chartText                 *ui.Signal[string]
	chartErr                  string
}

// loadBrowse loads a page, unless it has, or again. One loaded longer than
// listsFresh ago is asked for anew, as it may change as the app plays, such
// as songs played lately, and shows as it was while it is.
func (a *app) loadBrowse(lib *library, page string, again bool) {
	a.loadBrowseMode(lib, page, again, false)
}

func (a *app) prefetchChartEntry(lib *library, page string) {
	a.loadBrowseMode(lib, page, false, true)
}

func (a *app) loadBrowseMode(lib *library, page string, again, bg bool) {
	if lib == nil {
		return
	}
	isChart := strings.HasPrefix(page, "chart?source=") || strings.HasPrefix(page, "chart-entry?")
	d := lib.browses[page]
	if d == nil {
		d = &browseData{chartText: ui.NewSignal("")}
		lib.browses[page] = d
		if !isChart {
			trimCache(lib.browses, 24, page)
		}
	}
	fresh := listsFresh
	if isChart {
		fresh = chartFreshFor(page)
	}
	if d.loading || d.following || d.chartSaving || d.page != nil && !again && time.Since(d.at) <= fresh {
		return
	}
	if bg && d.bgFailed {
		return
	}
	d.loading, d.err = true, ""
	if !bg {
		d.bgFailed = false
		bump(lib.pageRev)
	}
	chartEntry := strings.HasPrefix(page, "chart-entry?")
	if chartEntry && bg {
		lib.chartLookups++
		lib.chartLookupNext = time.Now().Add(350 * time.Millisecond)
	}
	fetch := func() (*music.Browse, error) { return lib.src.Browse(page) }
	if tag := lastFMChartTag(lib.id, page); tag != "" {
		client, key := a.lastfm.client, a.lastfmCreds().APIKey
		cachePath := ""
		if a.settings.path != "" {
			cachePath = lastFMChartCachePath(a.settings.path)
		}
		fallback := fetch
		fetch = func() (*music.Browse, error) { return lastFMChartCached(client, key, tag, cachePath, again, fallback) }
	}
	go func() {
		started := time.Now()
		b, err := answered(fetch())
		fastHit := time.Since(started) < 40*time.Millisecond
		a.post(func() {
			if chartEntry && bg {
				lib.chartLookups--
				if err == nil {
					if fastHit {
						lib.chartLookupNext = time.Time{}
					} else if a.win != nil {
						if wait := time.Until(lib.chartLookupNext); wait > 0 {
							time.AfterFunc(wait+10*time.Millisecond, func() {
								if !a.closing.Load() {
									a.post(func() { bump(lib.pageRev) })
								}
							})
						}
					}
				}
			}
			d.loading = false
			if err != nil {
				if bg {
					d.bgFailed = true
					lib.chartLookupNext = time.Now().Add(20 * time.Second)
					return
				}
				if isChart && d.page != nil {
					return
				}
				d.err = a.problem(lib, err, T("Couldn't load this page"))
				bump(lib.pageRev)
				return
			}
			d.bgFailed = false
			d.at = time.Now()
			if d.releases != nil && b.Releases != nil {
				d.releases.pending = b
				bump(lib.pageRev)
				return
			}
			d.page = b
			if b.AlbumID != "" && lib.browses[page] == d &&
				a.route.Peek() == (route{page: pageBrowse, src: lib.id, id: page}) {
				a.show(route{page: pageAlbum, src: lib.id, id: b.AlbumID})
			}
			if b.Releases != nil {
				d.releases = &releaseFeedState{}
			} else {
				d.releases = nil
			}
			bump(lib.pageRev)
		})
	}()
}

func (a *app) browsePage() {
	lib := a.library
	id := a.route.Peek().id
	ui.Dynamic(func() {
		lib.pageRev.Get()
		d := lib.browses[id]
		if d == nil || d.page == nil {
			if d != nil && !d.loading {
				a.centered(d.err, func() { a.loadBrowse(lib, id, true) })
				return
			}
			a.trackSkeleton(a.pageShimmer(), true, func() {})
			return
		}
		if d.page.Releases != nil {
			a.releaseFeed(lib, d)
			return
		}
		var action func()
		if follower, ok := lib.src.(music.UserFollower); ok && lib.src.Can("followUser") &&
			d.page.User != nil && d.page.User.ID != lib.listener() {
			action = func() { a.browseFollowButton(lib, id, d, follower) }
		}
		if d.page.ChartImport != "" {
			action = func() { a.browseChartActions(lib, id, d) }
		}
		page := d.page
		if d.chartEditing && len(page.Sections) == 1 && page.Sections[0].Empty != "" {
			shown := *page
			shown.Sections = nil
			page = &shown
		}
		a.browseRows(page, id, func() { a.browseHeader(page, action) })
	})
}

// browseHeader heads a page the source made up: its title, and what it says
// of it, a line to each line. With a picture, it's of someone, and headed as
// an artist's page is.
func (a *app) browseHeader(page *music.Browse, action func()) {
	p := a.pal
	var lines []string
	for line := range strings.SplitSeq(page.Description, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	about := func() {
		for i, line := range lines {
			t := ui.Text(line).Key(i).Style(style.FontSize(13), style.TextColor(p.muted), style.MaxLines(2), style.LineHeight(1.45))
			if i == 0 {
				t.Style(style.Margin(2, 0, 0, 0))
			}
		}
		if action != nil {
			ui.Box().Key("profile-action").Children(action)
		}
	}
	if page.ImageURL == "" {
		if len(lines) == 0 && action == nil {
			if page.Title != "" {
				a.heading(page.Title, page.Subtitle)
			}
			return
		}
		ui.Column().Style(style.Gap(4), style.Margin(0, 0, 18, 0)).Children(func() {
			if page.Subtitle != "" {
				ui.Text(page.Subtitle).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(p.muted), style.LetterSpacing(0.4))
			}
			ui.Text(page.Title).Style(style.FontSize(30), style.FontWeight(700), style.LetterSpacing(-0.6))
			about()
		})
		return
	}
	// As far below as an artist's sections are, as its first title keeps
	// none of its own.
	ui.Row().Style(style.Gap(28), style.Align(style.End), style.Margin(0, 0, 34, 0)).Children(func() {
		ui.Box().Style(style.Width(artistPhotoSize), style.Height(artistPhotoSize), style.Radius(artistPhotoSize/2), style.Shadow(style.BoxShadow{X: 0, Y: 18, Blur: 40, Spread: -10, Color: p.cardShade})).Children(func() {
			a.coverFill(page.ImageURL, 600, artistPhotoSize/2)
		})
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(8)).Children(func() {
			if page.Subtitle != "" {
				ui.Text(page.Subtitle).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(p.accent))
			}
			ui.Text(page.Title).Style(style.FontSize(30), style.FontWeight(800), style.LetterSpacing(-0.6), style.MaxLines(2), style.LineHeight(1.2))
			about()
		})
	})
}

func (a *app) browseFollowButton(lib *library, pageID string, d *browseData, follower music.UserFollower) {
	user := d.page.User
	icon, label, target := iconPlus, T("Follow"), T("Follow")
	if user.Following {
		icon, label, target = iconCheck, T("Following"), T("Unfollow")
	}
	p := a.pal
	button := pillButton(icon, label, p.subtle, p.text).Label(target).Tooltip(target).
		Style(style.AlignSelf(style.Start), style.Margin(6, 0, 0, 0)).Disabled(d.loading || d.following)
	button.OnClick(func() {
		if lib.signedOut() {
			a.promptSignIn(lib)
			return
		}
		d.following = true
		bump(lib.pageRev)
		on := !user.Following
		go func() {
			err := follower.FollowUser(user.ID, on)
			a.post(func() {
				d.following = false
				if lib.browses[pageID] != d {
					return
				}
				if err != nil {
					bump(lib.pageRev)
					a.actionFailed(lib, err, T("That didn't work. Try again later."))
					return
				}
				user.Following = on
				bump(lib.pageRev)
			})
		}()
	})
}

// A browseRow is a row of a page: a section's title, or its tracks one to a
// row, or its cards so many to a row.
type browseRow struct {
	kind     rowKind
	section  int
	from, to int
}

type rowKind int

const (
	rowFeature rowKind = iota
	rowTitle
	rowTrack
	rowAlbums
	rowArtists
	rowPlaylists
	rowShows
	rowStations
	rowLinks
	rowLink
	rowEmpty
)

// browseLayout lays out page in rows. The first section of Home, if tracks, is
// the card that leads it.
func browseLayout(page *music.Browse, pageID string, cols int) []browseRow {
	var rows []browseRow
	cards := func(kind rowKind, s, n int) {
		for from := 0; from < n; from += cols {
			rows = append(rows, browseRow{kind, s, from, min(from+cols, n)})
		}
	}
	for s := range page.Sections {
		sec := &page.Sections[s]
		if s == 0 && pageID == "" && len(sec.Tracks) > 0 {
			rows = append(rows, browseRow{rowFeature, s, 0, 0})
			if len(sec.Albums)+len(sec.Artists)+len(sec.Playlists)+len(sec.Shows)+len(sec.Stations)+len(sec.Links) == 0 {
				continue
			}
		} else if sec.Title != "" || sec.MorePage != "" {
			rows = append(rows, browseRow{rowTitle, s, 0, 0})
		}
		if s != 0 || pageID != "" {
			for i := range sec.Tracks {
				rows = append(rows, browseRow{rowTrack, s, i, i})
			}
		}
		cards(rowAlbums, s, len(sec.Albums))
		cards(rowArtists, s, len(sec.Artists))
		cards(rowPlaylists, s, len(sec.Playlists))
		cards(rowShows, s, len(sec.Shows))
		cards(rowStations, s, len(sec.Stations))
		if sec.LinkList {
			for i := range sec.Links {
				rows = append(rows, browseRow{rowLink, s, i, i})
			}
		} else {
			cards(rowLinks, s, len(sec.Links))
		}
		if sec.Empty != "" && len(sec.Tracks)+len(sec.Albums)+len(sec.Artists)+len(sec.Playlists)+len(sec.Shows)+len(sec.Stations)+len(sec.Links) == 0 {
			rows = append(rows, browseRow{rowEmpty, s, 0, 0})
		}
	}
	return rows
}

type browseListItem struct {
	header      bool
	row         browseRow
	cols        int
	featureNext bool
}

// browseRows shows a page under a header, which scrolls with it.
func (a *app) browseRows(page *music.Browse, pageID string, header func()) {
	c := ui.Current()
	top, bottom := a.insets()
	now := c.Now()
	minWidth := float32(156)
	if len(page.Sections) != 0 && len(page.Sections[0].Links) != 0 && page.Sections[0].Links[0].ChartCover != "" {
		minWidth = 168
	}
	items := ui.NewMemoFunc(func() []browseListItem {
		cols := a.columns(minWidth)
		layout := browseLayout(page, pageID, cols)
		out := make([]browseListItem, 0, len(layout)+1)
		out = append(out, browseListItem{header: true, cols: cols})
		for i, r := range layout {
			nextSame := i+1 < len(layout) && layout[i+1].section == r.section
			out = append(out, browseListItem{row: r, cols: cols, featureNext: nextSame})
		}
		return out
	}, nil)

	l := ui.List(items, func(it browseListItem) browseListItem { return it }, func(it browseListItem, _ ui.ListRow) {
		if it.header {
			ui.Column().Style(style.Padding(0, 12, 0, 12)).Children(header)
			return
		}
		r := it.row
		sec := &page.Sections[r.section]
		switch r.kind {
		case rowFeature:
			// What else its section has follows it untitled, as the card has
			// the title, so the card keeps it off as rows of cards keep apart.
			below := float32(0)
			if it.featureNext {
				below = cardRowGap
			}
			ui.Box().Style(style.Padding(0, 12, below, 12)).Children(func() { a.featureCard(sec, pageID, r.section, now) })
		case rowTitle:
			a.browseTitle(sec, r.section == 0)
		case rowTrack:
			a.trackRow(sec.Tracks, r.from, true, "")
		case rowLink:
			a.browseLinkRow(sec.Links[r.from])
		case rowEmpty:
			ui.Column().Style(style.Margin(0, 12, cardRowGap, 12)).Children(func() { a.empty(sec.Empty) })
		default:
			a.cardRow(sec, r, it.cols)
		}
	}).RowStyle(style.Width(style.Fill)).Style(
		style.Grow(1),
		style.Padding(top+pageGap, pagePad-12, bottom+32, pagePad-12),
	)
	l.Key(a.route.Peek()).TrackScroll(a.pageScroll).ScrollbarInsets(style.Pad(top, 0, bottom, 0))
}

// browseTitle is a section's title, with a way to all of it if there's more.
func (a *app) browseTitle(sec *music.Section, first bool) {
	margin := float32(34)
	if first {
		margin = 0
	}
	ui.Row().Style(style.Margin(margin, 12, 14, 12), style.Align(style.Baseline)).Children(func() {
		ui.Text(sec.Title).Style(style.FontSize(19), style.FontWeight(700), style.LetterSpacing(-0.3), style.Grow(1), style.Shrink(1), style.MinWidth(0))
		if sec.MorePage != "" {
			more := ui.ButtonBase().Key("more").Style(
				style.Padding(2, 8), style.Radius(6),
				style.Hover(style.Background(a.pal.hover)),
			).FocusRing(false).Label(T("See All"))
			more.Children(func() {
				ui.Text(T("See All")).Style(style.FontSize(13), style.TextColor(a.pal.muted))
			})
			more.OnClick(func() {
				a.open(route{page: pageBrowse, id: sec.MorePage})
			})
		}
	})
}

func (a *app) browseLinkRow(link music.Link) {
	p := a.pal
	b := ui.ButtonBase().Label(link.Title).Style(
		style.Margin(0, 12, 3, 12), style.Padding(10, 12),
		style.Radius(8), style.Align(style.Center), style.Gap(12),
		style.Hover(style.Background(p.hover)),
	)
	b.Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Text(link.Title).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(p.text), style.MaxLines(2))
			if link.Subtitle != "" {
				ui.Text(link.Subtitle).Style(style.FontSize(12), style.TextColor(p.muted), style.MaxLines(1))
			}
		})
		arrow := "›"
		if link.URL != "" {
			arrow = "↗"
		}
		ui.Text(arrow).Style(style.FontSize(15), style.TextColor(p.muted))
	})
	b.OnClick(func() {
		a.openBrowseLink(link)
	})
}

func (a *app) openBrowseLink(link music.Link) {
	if link.URL != "" {
		u, err := url.Parse(link.URL)
		if err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil {
			err = openExternalURL(u.String())
			if err == nil {
				return
			}
		}
		a.toast.Set(T("That didn't work. Try again later."))
	} else if link.Page != "" {
		a.open(route{page: pageBrowse, id: link.Page})
	}
}

// cardRowGap is the room under a row of cards.
const cardRowGap = 28

// cardRow is a row of a section's cards, which keep their columns whatever
// the number in the last row.
func (a *app) cardRow(sec *music.Section, r browseRow, cols int) {
	ui.Box().Style(style.Columns(style.Repeat(cols, style.Fr(1))), style.GapX(20), style.Margin(0, 12, cardRowGap, 12)).Children(func() {
		for i := r.from; i < r.to; i++ {
			switch r.kind {
			case rowAlbums:
				a.albumCard(&sec.Albums[i])
			case rowArtists:
				a.artistCard(&sec.Artists[i])
			case rowPlaylists:
				a.playlistCard(&sec.Playlists[i])
			case rowShows:
				a.showCard(&sec.Shows[i])
			case rowStations:
				a.stationCard(&sec.Stations[i])
			case rowLinks:
				l := sec.Links[i]
				a.browseLinkCard(l, func() {
					a.openBrowseLink(l)
				}).Key(i)
			}
		}
	})
}

// sectionOf finds the section a section's page shows.
func (a *app) sectionOf(r route) *music.Section {
	page := a.library.home
	if r.id != "" {
		if d := a.library.browses[r.id]; d != nil {
			page = d.page
		}
	}
	at, err := strconv.Atoi(r.query)
	if page == nil || err != nil || at < 0 || at >= len(page.Sections) {
		return nil
	}
	return &page.Sections[at]
}

// sectionPage lists the tracks of a section the feature card shows only a few
// of. It's headed as the card is: the day over the first cover's colors, and
// the day's date over the title.
func (a *app) sectionPage() {
	c := ui.Current()
	r := a.route.Peek()
	lib := a.library
	now := c.Now()
	ui.Dynamic(func() {
		lib.homeRev.Get()
		lib.pageRev.Get()
		sec := a.sectionOf(r)
		if sec == nil {
			a.centered(T("This page is gone"), nil)
			return
		}
		p := a.pal
		title := sec.PageTitle
		if title == "" {
			title = sec.Title
		}
		about := i18n.Songs(len(sec.Tracks))
		if sec.Subtitle != "" {
			about += " · " + sec.Subtitle
		}
		a.trackRows(sec.Tracks, true, func() {
			ui.Row().Style(style.Gap(28), style.Align(style.End), style.Padding(0, 0, 26, 0)).Children(func() {
				a.dayCover(sec.Tracks, now)
				ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(8)).Children(func() {
					ui.Text(i18n.Today(now)).Style(style.FontSize(12), style.FontWeight(600), style.LetterSpacing(0.3), style.TextColor(p.muted), style.MaxLines(1))
					ui.Text(title).Style(style.FontSize(30), style.FontWeight(800), style.LetterSpacing(-0.6), style.MaxLines(2), style.LineHeight(1.2))
					ui.Text(about).Style(style.FontSize(13), style.TextColor(p.muted), style.MaxLines(2))
					ui.Row().Style(style.Gap(10), style.Margin(8, 0, 0, 0)).Children(func() { a.playButtons(sec.Tracks) })
				})
			})
		})
	})
}
