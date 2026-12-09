package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

var prewarmChartPages = []string{
	"charts",
	"chart?source=pitchfork-new",
	"chart?source=pitchfork-year",
	"chart?source=stereogum-year",
	"chart?source=quietus-year",
	"chart?source=quietus-month",
	"chart?source=bandcamp-recent",
	"chart?source=bea-all",
	"chart?source=bea-year",
	"chart?source=bea-prev-year",
	"chart?source=bea-tracks-year",
	"chart?source=bea-2020s",
	"chart?source=bea-2010s",
	"chart?source=bea-2000s",
	"chart?source=bea-1990s",
	"chart?source=bea-1980s",
	"chart?source=bea-1970s",
	"chart?source=bea-1960s",
	"chart?source=bea-jp",
	"chart?source=bea-uk",
	"chart?source=bea-us",
}

// prewarmEntryCharts lists charts whose upstream pages have no covers or only
// 75x75 thumbnails, so gently prewarming their NetEase matches in the background
// makes large charts (like The Quietus 100) open with full HD covers and zero 405.
var prewarmEntryCharts = map[string]bool{
	"chart?source=quietus-year":  true,
	"chart?source=quietus-month": true,
	"chart?source=bea-all":       true,
	"chart?source=bea-year":      true,
}

// prewarmCharts silently warms the plugin's persistent SWR cache and desktop
// memory cache shortly after startup so opening charts feels instant and works
// offline without ever blocking the UI or surfacing errors.
func (a *app) prewarmCharts() {
	lib := a.libOf("netease-cloud-music")
	if lib == nil {
		return
	}
	go a.runChartPrewarm(lib, prewarmChartPages, 3*time.Second, 350*time.Millisecond)
}

func (a *app) runChartPrewarm(lib *library, pages []string, initialDelay, gap time.Duration) {
	if !a.sleepPrewarm(initialDelay) {
		return
	}
	var entryQueue []string
	for _, page := range pages {
		if a.closing.Load() {
			return
		}
		b, err := answered(lib.src.Browse(page))
		if err == nil && b != nil {
			p, res := page, b
			a.post(func() {
				d := lib.browses[p]
				if d == nil {
					d = &browseData{chartText: ui.NewSignal("")}
					lib.browses[p] = d
				}
				if d.page == nil && !d.loading {
					d.page = res
					d.at = time.Now()
					d.err = ""
					bump(lib.pageRev)
				}
			})
			if prewarmEntryCharts[page] {
				entryQueue = append(entryQueue, collectUncoveredEntries(b)...)
			}
		}
		if !a.sleepPrewarm(gap) {
			return
		}
	}
	// Gently re-sync chart pages from the plugin's local disk cache once any
	// startup SWR refreshes have settled (~6s), so updated charts show in the
	// same session without requiring an app restart.
	if gap > 0 && a.sleepPrewarm(6*time.Second) {
		for _, page := range pages {
			if a.closing.Load() || !strings.HasPrefix(page, "chart?source=") {
				continue
			}
			b, err := answered(lib.src.Browse(page))
			if err == nil && b != nil {
				p, res := page, b
				a.post(func() {
					d := lib.browses[p]
					if d == nil {
						d = &browseData{chartText: ui.NewSignal("")}
						lib.browses[p] = d
					}
					if !d.loading {
						d.page = res
						d.at = time.Now()
						d.err = ""
						bump(lib.pageRev)
					}
				})
			}
		}
	}
	// Gently prewarm uncached album/track matches (1 every 1.2s) so large charts
	// populate persistent cache without ever tripping NetEase 405 rate limits.
	if gap <= 0 || len(entryQueue) == 0 {
		return
	}
	const entryGap = 1200 * time.Millisecond
	for _, entryPage := range entryQueue {
		if a.closing.Load() {
			return
		}
		started := time.Now()
		b, err := answered(lib.src.Browse(entryPage))
		if err != nil {
			// Stop entry prewarm immediately on rate-limit or offline errors.
			return
		}
		if b != nil {
			p, res := entryPage, b
			a.post(func() {
				d := lib.browses[p]
				if d == nil {
					d = &browseData{chartText: ui.NewSignal("")}
					lib.browses[p] = d
				}
				if d.page == nil && !d.loading {
					d.page = res
					d.at = time.Now()
					d.err = ""
					bump(lib.pageRev)
				}
			})
		}
		// Only pace when it actually hit the network; local cache hits advance right away.
		if time.Since(started) >= 40*time.Millisecond {
			if !a.sleepPrewarm(entryGap) {
				return
			}
		}
	}
}

func collectUncoveredEntries(b *music.Browse) []string {
	var out []string
	for _, sec := range b.Sections {
		for _, link := range sec.Links {
			if !strings.HasPrefix(link.Page, "chart-entry?") {
				continue
			}
			if link.ImageURL == "" || strings.Contains(link.ImageURL, "/album_small_") {
				out = append(out, link.Page)
			}
		}
	}
	return out
}

func (a *app) sleepPrewarm(d time.Duration) bool {
	if d <= 0 {
		return !a.closing.Load()
	}
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if a.closing.Load() {
			return false
		}
		step := min(250*time.Millisecond, time.Until(deadline))
		if step > 0 {
			time.Sleep(step)
		}
	}
	return !a.closing.Load()
}
