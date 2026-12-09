package app

import (
	"net/url"
	"strconv"
	"strings"
	"time"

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
	chartText, chartErr       string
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
	d := lib.browses[page]
	if d == nil {
		d = &browseData{}
		lib.browses[page] = d
	}
	isChart := strings.HasPrefix(page, "chart?source=") || strings.HasPrefix(page, "chart-entry?")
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
									a.post(func() {})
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
				return
			}
			d.bgFailed = false
			d.at = time.Now()
			if d.releases != nil && b.Releases != nil {
				d.releases.pending = b
				return
			}
			d.page = b
			if b.AlbumID != "" && lib.browses[page] == d &&
				a.route == (route{page: pageBrowse, src: lib.id, id: page}) {
				a.show(route{page: pageAlbum, src: lib.id, id: b.AlbumID})
			}
			if b.Releases != nil {
				d.releases = &releaseFeedState{}
			} else {
				d.releases = nil
			}
		})
	}()
}

func (a *app) browsePage(c *ui.Context) {
	lib := a.library
	id := a.route.id
	d := lib.browses[id]
	if d == nil || d.page == nil {
		if d != nil && !d.loading {
			a.centered(c, d.err, func() { a.loadBrowse(lib, id, true) })
			return
		}
		a.trackSkeleton(c, a.pageShimmer(c), true, func(c *ui.Context) {})
		return
	}
	if d.page.Releases != nil {
		a.releaseFeed(c, lib, d)
		return
	}
	var action func(*ui.Context)
	if follower, ok := lib.src.(music.UserFollower); ok && lib.src.Can("followUser") &&
		d.page.User != nil && d.page.User.ID != lib.listener() {
		action = func(c *ui.Context) { a.browseFollowButton(c, lib, id, d, follower) }
	}
	if d.page.ChartImport != "" {
		action = func(c *ui.Context) { a.browseChartActions(c, lib, id, d) }
	}
	page := d.page
	if d.chartEditing && len(page.Sections) == 1 && page.Sections[0].Empty != "" {
		shown := *page
		shown.Sections = nil
		page = &shown
	}
	a.browseRows(c, page, id, func(c *ui.Context) { a.browseHeader(c, page, action) })
}

// browseHeader heads a page the source made up: its title, and what it says
// of it, a line to each line. With a picture, it's of someone, and headed as
// an artist's page is.
func (a *app) browseHeader(c *ui.Context, page *music.Browse, action func(*ui.Context)) {
	p := a.pal
	var lines []string
	for line := range strings.SplitSeq(page.Description, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	about := func() {
		for i, line := range lines {
			t := ui.Text(c.Key(i), line).FontSize(13).TextColor(p.muted).MaxLines(2).LineHeight(1.45)
			if i == 0 {
				t.Margin(2, 0, 0, 0)
			}
		}
		if action != nil {
			action(c.Key("profile-action"))
		}
	}
	if page.ImageURL == "" {
		if len(lines) == 0 && action == nil {
			if page.Title != "" {
				a.heading(c, page.Title, page.Subtitle)
			}
			return
		}
		ui.Column(c).Gap(4).Margin(0, 0, 18, 0).Children(func() {
			if page.Subtitle != "" {
				ui.Text(c, page.Subtitle).FontSize(12).FontWeight(600).TextColor(p.muted).LetterSpacing(0.4)
			}
			ui.Text(c, page.Title).FontSize(30).FontWeight(700).LetterSpacing(-0.6)
			about()
		})
		return
	}
	// As far below as an artist's sections are, as its first title keeps
	// none of its own.
	ui.Row(c).Gap(28).AlignItems(ui.End).Margin(0, 0, 34, 0).Children(func() {
		ui.Box(c).Size(artistPhotoSize, artistPhotoSize).Radius(artistPhotoSize/2).Shadow(0, 18, 40, -10, p.cardShade).Children(func() {
			a.coverFill(c, page.ImageURL, 600, artistPhotoSize/2)
		})
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(8).Children(func() {
			if page.Subtitle != "" {
				ui.Text(c, page.Subtitle).FontSize(12).FontWeight(600).TextColor(p.accent)
			}
			ui.Text(c, page.Title).FontSize(30).FontWeight(800).LetterSpacing(-0.6).MaxLines(2).LineHeight(1.2)
			about()
		})
	})
}

func (a *app) browseFollowButton(c *ui.Context, lib *library, pageID string, d *browseData, follower music.UserFollower) {
	user := d.page.User
	icon, label, target := iconPlus, T("Follow"), T("Follow")
	if user.Following {
		icon, label, target = iconCheck, T("Following"), T("Unfollow")
	}
	p := a.pal
	button := pillButton(c, icon, label, p.hover.Over(p.bg), p.text).Label(target).Tooltip(target).
		AlignSelf(ui.Start).Margin(6, 0, 0, 0).Disabled(d.loading || d.following)
	if !button.Clicked() {
		return
	}
	if lib.signedOut() {
		a.promptSignIn(lib)
		return
	}
	d.following = true
	on := !user.Following
	go func() {
		err := follower.FollowUser(user.ID, on)
		a.post(func() {
			d.following = false
			if lib.browses[pageID] != d {
				return
			}
			if err != nil {
				a.actionFailed(lib, err, T("That didn't work. Try again later."))
				return
			}
			user.Following = on
		})
	}()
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

// browseRows shows a page under a header, which scrolls with it.
func (a *app) browseRows(c *ui.Context, page *music.Browse, pageID string, header func(c *ui.Context)) {
	minWidth := float32(156)
	if len(page.Sections) != 0 && len(page.Sections[0].Links) != 0 && page.Sections[0].Links[0].ChartCover != "" {
		minWidth = 168
	}
	cols := a.columns(c, minWidth)
	layout := browseLayout(page, pageID, cols)
	top, bottom := a.insets(c)
	a.underTop, a.underBottom = true, true
	rows := len(layout) + 1
	now := c.Now()
	ui.List(c.Key(a.route), &a.trackList, rows, func(i int) {
		if i == 0 {
			ui.Column(c).PaddingX(12).Children(func() {
				a.startMark(c)
				header(c)
			})
			return
		}
		if i == rows-1 {
			defer a.endMark(c)
		}
		r := layout[i-1]
		sec := &page.Sections[r.section]
		switch r.kind {
		case rowFeature:
			// What else its section has follows it untitled, as the card has
			// the title, so the card keeps it off as rows of cards keep apart.
			below := float32(0)
			if i < len(layout) && layout[i].section == r.section {
				below = cardRowGap
			}
			ui.Box(c).Padding(0, 12, below, 12).Children(func() { a.featureCard(c, sec, pageID, r.section, now) })
		case rowTitle:
			a.browseTitle(c, sec, r.section == 0)
		case rowTrack:
			a.trackRow(c, sec.Tracks, r.from, true, "")
		case rowLink:
			a.browseLinkRow(c, sec.Links[r.from])
		case rowEmpty:
			ui.Column(c).Margin(0, 12, cardRowGap, 12).Children(func() { a.empty(c, sec.Empty) })
		default:
			a.cardRow(c, sec, r, cols)
		}
	}).Grow(1).Padding(top+pageGap, pagePad-12, bottom+32, pagePad-12).ScrollbarInsets(top, 0, bottom, 0)
}

// browseTitle is a section's title, with a way to all of it if there's more.
func (a *app) browseTitle(c *ui.Context, sec *music.Section, first bool) {
	margin := float32(34)
	if first {
		margin = 0
	}
	ui.Row(c).Margin(margin, 12, 14, 12).AlignItems(ui.Baseline).Children(func() {
		ui.Text(c, sec.Title).FontSize(19).FontWeight(700).LetterSpacing(-0.3).Grow(1).Shrink(1).MinWidth(0)
		if sec.MorePage != "" {
			more := ui.ButtonBase(c.Key("more")).Padding(2, 8).Radius(6).FocusRing(false).Label(T("See All"))
			if more.Hovered() {
				more.Background(a.pal.hover)
			}
			more.Children(func() { ui.Text(c, T("See All")).FontSize(13).TextColor(a.pal.muted) })
			if more.Clicked() {
				a.open(route{page: pageBrowse, id: sec.MorePage})
			}
		}
	})
}

func (a *app) browseLinkRow(c *ui.Context, link music.Link) {
	p := a.pal
	b := ui.ButtonBase(c).Label(link.Title).Margin(0, 12, 3, 12).Padding(10, 12).
		Radius(8).AlignItems(ui.Center).Gap(12)
	if b.Hovered() {
		b.Background(p.hover)
	}
	b.Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, link.Title).FontSize(14).FontWeight(600).TextColor(p.text).MaxLines(2)
			if link.Subtitle != "" {
				ui.Text(c, link.Subtitle).FontSize(12).TextColor(p.muted).MaxLines(1)
			}
		})
		arrow := "›"
		if link.URL != "" {
			arrow = "↗"
		}
		ui.Text(c, arrow).FontSize(15).TextColor(p.muted)
	})
	if b.Clicked() {
		a.openBrowseLink(link)
	}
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
		a.toast = T("That didn't work. Try again later.")
	} else if link.Page != "" {
		a.open(route{page: pageBrowse, id: link.Page})
	}
}

// cardRowGap is the room under a row of cards.
const cardRowGap = 28

// cardRow is a row of a section's cards, which keep their columns whatever
// the number in the last row.
func (a *app) cardRow(c *ui.Context, sec *music.Section, r browseRow, cols int) {
	ui.Grid(c).Columns(cols).GapX(20).Margin(0, 12, cardRowGap, 12).Children(func() {
		for i := r.from; i < r.to; i++ {
			switch r.kind {
			case rowAlbums:
				a.albumCard(c.Key(sec.Albums[i].ID), &sec.Albums[i])
			case rowArtists:
				a.artistCard(c.Key(sec.Artists[i].ID), &sec.Artists[i])
			case rowPlaylists:
				a.playlistCard(c.Key(sec.Playlists[i].ID), &sec.Playlists[i])
			case rowShows:
				a.showCard(c.Key(sec.Shows[i].ID), &sec.Shows[i])
			case rowStations:
				a.stationCard(c.Key(sec.Stations[i].ID), &sec.Stations[i])
			case rowLinks:
				l := &sec.Links[i]
				if a.browseLinkCard(c.Key(i), *l) {
					a.openBrowseLink(*l)
				}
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
func (a *app) sectionPage(c *ui.Context) {
	sec := a.sectionOf(a.route)
	if sec == nil {
		a.centered(c, T("This page is gone"), nil)
		return
	}
	p := a.pal
	now := c.Now()
	title := sec.PageTitle
	if title == "" {
		title = sec.Title
	}
	about := i18n.Songs(len(sec.Tracks))
	if sec.Subtitle != "" {
		about += " · " + sec.Subtitle
	}
	a.trackRows(c, sec.Tracks, true, func(c *ui.Context) {
		ui.Row(c).Gap(28).AlignItems(ui.End).Padding(0, 0, 26, 0).Children(func() {
			a.dayCover(c, sec.Tracks, now)
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(8).Children(func() {
				ui.Text(c, i18n.Today(now)).FontSize(12).FontWeight(600).LetterSpacing(0.3).TextColor(p.muted).MaxLines(1)
				ui.Text(c, title).FontSize(30).FontWeight(800).LetterSpacing(-0.6).MaxLines(2).LineHeight(1.2)
				ui.Text(c, about).FontSize(13).TextColor(p.muted).MaxLines(2)
				ui.Row(c).Gap(10).Margin(8, 0, 0, 0).Children(func() { a.playButtons(c, sec.Tracks) })
			})
		})
	})
}
