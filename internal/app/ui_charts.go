package app

import (
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

func chartMatchedCover(p *music.Browse) string {
	if p == nil || len(p.Sections) == 0 {
		return ""
	}
	sec := p.Sections[0]
	if len(sec.Albums) > 0 && sec.Albums[0].ImageURL != "" {
		return sec.Albums[0].ImageURL
	}
	if len(sec.Tracks) > 0 && sec.Tracks[0].Album.ImageURL != "" {
		return sec.Tracks[0].Album.ImageURL
	}
	return ""
}

func (a *app) browseLinkCard(c *ui.Context, link music.Link) bool {
	if strings.HasPrefix(link.Page, "chart-entry?") {
		lib := a.library
		d := lib.browses[link.Page]
		lowRes := strings.Contains(link.ImageURL, "/album_small_")
		art := a.art.get(sized(link.ImageURL, 400), false)
		failed := art != nil && art.failed
		if failed {
			link.ImageURL = ""
		}
		if matched := chartMatchedCover(func() *music.Browse {
			if d != nil {
				return d.page
			}
			return nil
		}()); matched != "" && (link.ImageURL == "" || lowRes) {
			link.ImageURL = matched
		} else if (link.ImageURL == "" || lowRes) && d == nil {
			if lib.chartLookups == 0 && !c.Now().Before(lib.chartLookupNext) {
				a.prefetchChartEntry(lib, link.Page)
			}
		}
	}
	var cover func(*ui.Context)
	fallback := iconAlbum
	if link.ChartCover != "" {
		fallback = nil
		cover = func(c *ui.Context) { chartCover(c, link.ChartCover, link.Page, link.Title, link.Subtitle) }
	} else if link.Rank > 0 {
		rank := link.Rank
		cover = func(c *ui.Context) { rankBadge(c, rank) }
	}
	return a.coverCardArt(c, link.Title, link.ImageURL, fallback, link.Subtitle, nil, cover, link.ChartCover != "")
}

func rankBadge(c *ui.Context, rank int) {
	fg := white
	rim := ui.RGBA(255, 255, 255, 0.16)
	bg := ui.RGBA(14, 15, 19, 0.80)
	switch rank {
	case 1:
		fg = ui.Hex("#ffd166")
		rim = ui.RGBA(255, 209, 102, 0.45)
		bg = ui.RGBA(24, 19, 10, 0.86)
	case 2:
		fg = ui.Hex("#e5e7eb")
		rim = ui.RGBA(229, 231, 235, 0.38)
	case 3:
		fg = ui.Hex("#f4a261")
		rim = ui.RGBA(244, 162, 97, 0.40)
	}
	ui.Box(c).Absolute().Top(9).Left(9).MinWidth(28).Height(26).PaddingX(7).Radius(8).
		Background(bg).Border(1, rim).Center().PassThrough().Children(func() {
		ui.Text(c, strconv.Itoa(rank)).TextColor(fg).FontWeight(700).FontSize(12.5).FontFeatures("tnum")
	})
}

type chartTheme struct {
	from, to, glow, accent ui.Color
	ink                    ui.Color // primary text color on the card
	pillBG, pillRim        ui.Color
	scrim                  ui.Color // bottom legibility scrim color
	badge, monogram        string
	motif                  string
}

func themeForChart(source, page, name, subtitle string) chartTheme {
	darkPill := ui.RGBA(255, 255, 255, 0.16)
	darkRim := ui.RGBA(255, 255, 255, 0.28)
	darkScrim := ui.RGBA(0, 0, 0, 0.42)
	variant := strings.TrimPrefix(page, "chart?source=")

	switch source {
	case "pitchfork":
		return chartTheme{
			from: ui.Hex("#e11d38"), to: ui.Hex("#6b0a1c"),
			glow: ui.Hex("#ff6b7a"), accent: ui.Hex("#ffffff"),
			ink: white, pillBG: ui.RGBA(12, 10, 12, 0.36), pillRim: ui.RGBA(255, 255, 255, 0.32),
			scrim: ui.RGBA(20, 4, 8, 0.52),
			badge: "PITCHFORK", monogram: "P4K", motif: "pitchfork",
		}
	case "stereogum":
		return chartTheme{
			from: ui.Hex("#c026d3"), to: ui.Hex("#3b0764"),
			glow: ui.Hex("#f472b6"), accent: ui.Hex("#fbcfe8"),
			ink: white, pillBG: darkPill, pillRim: darkRim, scrim: darkScrim,
			badge: "STEREOGUM", monogram: "SG", motif: "vinyl",
		}
	case "quietus":
		// Bold post-punk print zine: warm off-white paper with stark ink & vermilion red!
		return chartTheme{
			from: ui.Hex("#f5f0e4"), to: ui.Hex("#e3dac8"),
			glow: ui.Hex("#e11d48"), accent: ui.Hex("#dc2626"),
			ink: ui.Hex("#141418"), pillBG: ui.RGBA(20, 20, 24, 0.10), pillRim: ui.RGBA(20, 20, 24, 0.22),
			scrim: ui.RGBA(245, 240, 228, 0),
			badge: "THE QUIETUS", monogram: "tQ", motif: "zine",
		}
	case "bandcamp":
		return chartTheme{
			from: ui.Hex("#0891b2"), to: ui.Hex("#083344"),
			glow: ui.Hex("#38bdf8"), accent: ui.Hex("#a5f3fc"),
			ink: white, pillBG: darkPill, pillRim: darkRim, scrim: darkScrim,
			badge: "BANDCAMP", monogram: "BC", motif: "bandcamp",
		}
	case "bea":
		th := chartTheme{
			from: ui.Hex("#4338ca"), to: ui.Hex("#1e1b4b"),
			glow: ui.Hex("#fbbf24"), accent: ui.Hex("#fde047"),
			ink: white, pillBG: darkPill, pillRim: darkRim, scrim: darkScrim,
			badge: "BEST EVER", monogram: "№1", motif: "monolith",
		}
		switch variant {
		case "bea-year":
			th.from, th.to = ui.Hex("#2563eb"), ui.Hex("#172554")
			th.glow, th.accent = ui.Hex("#facc15"), ui.Hex("#fde047")
			th.monogram = "NOW"
		case "bea-prev-year":
			th.from, th.to = ui.Hex("#1d4ed8"), ui.Hex("#0f172a")
			th.glow, th.accent = ui.Hex("#fb923c"), ui.Hex("#fdba74")
			th.monogram = chartYearToken(name, "YR")
		case "bea-tracks-year", "bea-tracks-all":
			th.from, th.to = ui.Hex("#6d28d9"), ui.Hex("#1e1b4b")
			th.glow, th.accent = ui.Hex("#f472b6"), ui.Hex("#f9a8d4")
			th.monogram = "TRK"
		case "bea-2020s":
			th.from, th.to = ui.Hex("#4f46e5"), ui.Hex("#1e1b4b")
			th.glow, th.accent = ui.Hex("#38bdf8"), ui.Hex("#7dd3fc")
			th.monogram = "20s"
		case "bea-2010s":
			th.from, th.to = ui.Hex("#0e7490"), ui.Hex("#1e1b4b")
			th.glow, th.accent = ui.Hex("#2dd4bf"), ui.Hex("#99f6e4")
			th.monogram = "10s"
		case "bea-2000s":
			th.from, th.to = ui.Hex("#0369a1"), ui.Hex("#0f172a")
			th.glow, th.accent = ui.Hex("#60a5fa"), ui.Hex("#bae6fd")
			th.monogram = "00s"
		case "bea-1990s":
			th.from, th.to = ui.Hex("#7e22ce"), ui.Hex("#1e1b4b")
			th.glow, th.accent = ui.Hex("#fb7185"), ui.Hex("#fda4af")
			th.monogram = "90s"
		case "bea-1980s":
			th.from, th.to = ui.Hex("#9333ea"), ui.Hex("#311042")
			th.glow, th.accent = ui.Hex("#f472b6"), ui.Hex("#f0abfc")
			th.monogram = "80s"
		case "bea-1970s":
			th.from, th.to = ui.Hex("#b45309"), ui.Hex("#291d3a")
			th.glow, th.accent = ui.Hex("#fbbf24"), ui.Hex("#fde68a")
			th.monogram = "70s"
		case "bea-1960s":
			th.from, th.to = ui.Hex("#047857"), ui.Hex("#0f2937")
			th.glow, th.accent = ui.Hex("#34d399"), ui.Hex("#a7f3d0")
			th.monogram = "60s"
		case "bea-jp":
			th.from, th.to = ui.Hex("#be123c"), ui.Hex("#1e1b4b")
			th.glow, th.accent = ui.Hex("#fda4af"), ui.Hex("#fecdd3")
			th.monogram = "JP"
		case "bea-uk":
			th.from, th.to = ui.Hex("#1d4ed8"), ui.Hex("#1e1b4b")
			th.glow, th.accent = ui.Hex("#ef4444"), ui.Hex("#fca5a5")
			th.monogram = "UK"
		case "bea-us":
			th.from, th.to = ui.Hex("#1e3a8a"), ui.Hex("#0f172a")
			th.glow, th.accent = ui.Hex("#f59e0b"), ui.Hex("#fde047")
			th.monogram = "US"
		}
		return th
	case "lastfm":
		th := chartTheme{
			from: ui.Hex("#dc2626"), to: ui.Hex("#7f1d1d"),
			glow: ui.Hex("#fb7185"), accent: ui.Hex("#fecdd3"),
			ink: white, pillBG: ui.RGBA(0, 0, 0, 0.24), pillRim: ui.RGBA(255, 255, 255, 0.28),
			scrim: ui.RGBA(30, 4, 8, 0.44),
			badge: "LAST.FM", monogram: "", motif: "lastfm",
		}
		switch variant {
		case "lastfm-ambient":
			th.from, th.to = ui.Hex("#be123c"), ui.Hex("#4c0519")
			th.glow, th.accent = ui.Hex("#c084fc"), ui.Hex("#e9d5ff")
		case "lastfm-jazz":
			th.from, th.to = ui.Hex("#b91c1c"), ui.Hex("#451a03")
			th.glow, th.accent = ui.Hex("#fbbf24"), ui.Hex("#fde68a")
		case "lastfm-experimental":
			th.from, th.to = ui.Hex("#e11d48"), ui.Hex("#3b0764")
			th.glow, th.accent = ui.Hex("#f472b6"), ui.Hex("#fbcfe8")
		case "lastfm-post-punk":
			th.from, th.to = ui.Hex("#991b1b"), ui.Hex("#18181b")
			th.glow, th.accent = ui.Hex("#f87171"), ui.Hex("#fca5a5")
		case "lastfm-hip-hop":
			th.from, th.to = ui.Hex("#c2410c"), ui.Hex("#7f1d1d")
			th.glow, th.accent = ui.Hex("#facc15"), ui.Hex("#fef08a")
		case "lastfm-electronic":
			th.from, th.to = ui.Hex("#db2777"), ui.Hex("#701a75")
			th.glow, th.accent = ui.Hex("#38bdf8"), ui.Hex("#bae6fd")
		}
		return th
	case "rym":
		return chartTheme{
			from: ui.Hex("#1d4ed8"), to: ui.Hex("#0f172a"),
			glow: ui.Hex("#38bdf8"), accent: ui.Hex("#93c5fd"),
			ink: white, pillBG: darkPill, pillRim: darkRim, scrim: darkScrim,
			badge: "RYM", monogram: "RYM", motif: "histogram",
		}
	case "aoty":
		return chartTheme{
			from: ui.Hex("#d97706"), to: ui.Hex("#78350f"),
			glow: ui.Hex("#fde047"), accent: ui.Hex("#fef08a"),
			ink: white, pillBG: ui.RGBA(0, 0, 0, 0.22), pillRim: ui.RGBA(255, 255, 255, 0.28),
			scrim: ui.RGBA(32, 14, 2, 0.46),
			badge: "AOTY", monogram: "", motif: "gauge",
		}
	case "ra":
		// Berlin club poster: stark obsidian + searing acid lime!
		return chartTheme{
			from: ui.Hex("#121316"), to: ui.Hex("#09090b"),
			glow: ui.Hex("#bef264"), accent: ui.Hex("#bef264"),
			ink: white, pillBG: ui.RGBA(190, 242, 100, 0.16), pillRim: ui.RGBA(190, 242, 100, 0.48),
			scrim: ui.RGBA(0, 0, 0, 0.48),
			badge: "RA", monogram: "RA", motif: "eq",
		}
	case "uk":
		return chartTheme{
			from: ui.Hex("#1e40af"), to: ui.Hex("#172554"),
			glow: ui.Hex("#ef4444"), accent: ui.Hex("#f87171"),
			ink: white, pillBG: darkPill, pillRim: darkRim, scrim: darkScrim,
			badge: "UK CHARTS", monogram: "UK", motif: "ribbons",
		}
	default:
		badge := strings.ToUpper(strings.TrimSpace(subtitle))
		if badge == "" {
			badge = "CHART"
		}
		return chartTheme{
			from: ui.Hex("#059669"), to: ui.Hex("#064e3b"),
			glow: ui.Hex("#6ee7b7"), accent: ui.Hex("#a7f3d0"),
			ink: white, pillBG: darkPill, pillRim: darkRim, scrim: darkScrim,
			badge: badge, monogram: "TOP", motif: "monolith",
		}
	}
}

func chartYearToken(name, fallback string) string {
	for i := 0; i+4 <= len(name); i++ {
		if (name[i] == '1' || name[i] == '2') &&
			name[i+1] >= '0' && name[i+1] <= '9' &&
			name[i+2] >= '0' && name[i+2] <= '9' &&
			name[i+3] >= '0' && name[i+3] <= '9' {
			return name[i : i+4]
		}
	}
	return fallback
}

func chartCover(c *ui.Context, source, page, name, subtitle string) {
	th := themeForChart(source, page, name, subtitle)
	const radius = float32(10)

	ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Radius(radius).PassThrough().
		Draw(func(p *ui.Painter, r ui.Rect) {
			// 1. Vivid Oklab diagonal poster gradient.
			p.FillGradient(r, ui.LinearGradient{
				From: th.from, To: th.to, Angle: 138, Oklab: true,
			}, radius)

			// 2. Dramatic luminous spotlight in upper-right quadrant.
			glowAlpha := float32(0.46)
			if th.motif == "zine" {
				glowAlpha = 0.18
			}
			p.FillRadialGradient(r, ui.RadialGradient{
				Center: ui.Point{X: 0.85, Y: 0.16},
				Radius: r.W * 0.98,
				Oklab:  true,
				Stops: []ui.GradientStop{
					{Color: th.glow.Alpha(glowAlpha), At: 0},
					{Color: th.glow.Alpha(glowAlpha * 0.28), At: 0.48},
					{Color: th.glow.Alpha(0), At: 1},
				},
			}, radius)

			// 3. Bold editorial graphic centerpiece.
			drawChartMotif(p, r, th)

			// 4. Bottom legibility scrim (for rich dark/vivid posters).
			if th.scrim.A > 0 {
				p.FillGradient(r, ui.LinearGradient{
					Angle: 180,
					Stops: []ui.GradientStop{
						{Color: ui.RGBA(0, 0, 0, 0), At: 0.36},
						{Color: th.scrim, At: 1},
					},
				}, radius)
			}

			// 5. Crisp inner rim highlight.
			rim := ui.RGBA(255, 255, 255, 0.22)
			if th.motif == "zine" {
				rim = ui.RGBA(20, 20, 24, 0.16)
			}
			p.Stroke(ui.Rect{X: r.X + 0.5, Y: r.Y + 0.5, W: r.W - 1, H: r.H - 1}, rim, radius, 1)
		}).Children(func() {
		// Oversized typographic watermark or iconic Last.fm mark.
		if th.motif == "lastfm" {
			ui.Icon(c, iconLastFM).Absolute().Top(14).Right(12).Size(68, 68).TextColor(white.Alpha(0.24))
		} else if th.monogram != "" {
			wmColor := white.Alpha(0.14)
			if th.motif == "zine" {
				wmColor = th.accent.Alpha(0.16)
			} else if th.motif == "eq" {
				wmColor = th.accent.Alpha(0.18)
			}
			wmSize := float32(46)
			if len(th.monogram) >= 4 {
				wmSize = 36
			}
			ui.Text(c, th.monogram).Absolute().Top(6).Right(10).
				FontSize(wmSize).FontWeight(900).LetterSpacing(-2.0).TextColor(wmColor).SingleLine().PassThrough()
		}

		// Top-left crisp brand badge pill.
		badgeColor := th.ink
		if th.motif == "eq" {
			badgeColor = th.accent
		}
		ui.Box(c).Absolute().Top(12).Left(12).Padding(3, 8).Radius(999).
			Background(th.pillBG).Border(0.75, th.pillRim).PassThrough().Children(func() {
			ui.Text(c, th.badge).FontSize(9.5).FontWeight(800).LetterSpacing(0.9).TextColor(badgeColor).SingleLine()
		})

		// Bottom bold editorial title lockup with thick accent bar.
		ui.Column(c).Absolute().Left(13).Right(13).Bottom(13).Gap(6).PassThrough().Children(func() {
			ui.Box(c).Width(26).Height(3.5).Radius(2).Background(th.accent)
			ui.Text(c, name).FontSize(18.5).FontWeight(800).LetterSpacing(-0.4).
				TextColor(th.ink).MaxLines(2).LineHeight(1.13)
		})
	})
}

func drawChartMotif(p *ui.Painter, r ui.Rect, th chartTheme) {
	switch th.motif {
	case "pitchfork":
		// Bold diagonal obsidian ink ribbons cutting across the red poster.
		band1 := (&ui.Path{}).
			MoveTo(r.X+r.W*0.58, r.Y+r.H*0.04).LineTo(r.X+r.W*0.76, r.Y+r.H*0.04).
			LineTo(r.X+r.W*0.50, r.Y+r.H*0.56).LineTo(r.X+r.W*0.32, r.Y+r.H*0.56).Close()
		p.FillPath(band1, ui.RGBA(12, 8, 12, 0.34))
		slash := (&ui.Path{}).MoveTo(r.X+r.W*0.80, r.Y+r.H*0.06).LineTo(r.X+r.W*0.56, r.Y+r.H*0.56)
		p.StrokePath(slash, 3, ui.RGBA(255, 255, 255, 0.42))

	case "vinyl":
		// Bold concentric vinyl disc & glowing label ring.
		cx, cy := r.X+r.W*0.72, r.Y+r.H*0.30
		outer := r.W * 0.24
		p.Fill(ui.Rect{X: cx - outer, Y: cy - outer, W: outer * 2, H: outer * 2}, ui.RGBA(15, 5, 25, 0.36), outer)
		for _, frac := range []float32{0.24, 0.18, 0.12} {
			rad := r.W * frac
			p.Stroke(ui.Rect{X: cx - rad, Y: cy - rad, W: rad * 2, H: rad * 2}, th.accent.Alpha(0.36), rad, 1.5)
		}
		hub := r.W * 0.055
		p.Fill(ui.Rect{X: cx - hub, Y: cy - hub, W: hub * 2, H: hub * 2}, th.glow.Alpha(0.85), hub)

	case "zine":
		// Brutalist Swiss editorial print grid + bold vermilion block.
		p.Fill(ui.Rect{X: r.X + r.W*0.64, Y: r.Y + r.H*0.14, W: r.W * 0.26, H: r.H * 0.26}, th.accent.Alpha(0.90), 4)
		for i := range 4 {
			y := r.Y + r.H*(0.16+float32(i)*0.11)
			p.Fill(ui.Rect{X: r.X + r.W*0.08, Y: y, W: r.W * 0.50, H: 1}, ui.RGBA(20, 20, 24, 0.14), 0)
		}
		// Crisp white geometric cutout inside the red block.
		cx, cy := r.X+r.W*0.77, r.Y+r.H*0.27
		d := r.W * 0.075
		cut := (&ui.Path{}).MoveTo(cx, cy-d).LineTo(cx+d, cy).LineTo(cx, cy+d).LineTo(cx-d, cy).Close()
		p.FillPath(cut, th.from)

	case "bandcamp":
		// Iconic bold Bandcamp tilted parallelogram centerpiece + crisp echo.
		x0, y0 := r.X+r.W*0.34, r.Y+r.H*0.20
		w, h, skew := r.W*0.44, r.H*0.30, r.W*0.14
		para := (&ui.Path{}).
			MoveTo(x0+skew, y0).LineTo(x0+w+skew, y0).
			LineTo(x0+w, y0+h).LineTo(x0, y0+h).Close()
		p.FillPath(para, th.accent.Alpha(0.34))
		p.StrokePath(para, 2, th.accent.Alpha(0.75))
		// Offset shadow echo parallelogram.
		echo := (&ui.Path{}).
			MoveTo(x0+skew-8, y0+8).LineTo(x0+w+skew-8, y0+8).
			LineTo(x0+w-8, y0+h+8).LineTo(x0-8, y0+h+8).Close()
		p.StrokePath(echo, 1.2, white.Alpha(0.24))

	case "monolith":
		// Bold radiant gold podium / rank monoliths.
		bars := []struct{ x, w, h, a float32 }{
			{0.52, 0.10, 0.20, 0.30},
			{0.65, 0.10, 0.34, 0.58},
			{0.78, 0.10, 0.26, 0.40},
		}
		baseY := r.Y + r.H*0.52
		for _, b := range bars {
			bh := r.H * b.h
			p.Fill(ui.Rect{X: r.X + r.W*b.x, Y: baseY - bh, W: r.W * b.w, H: bh}, th.accent.Alpha(b.a), 4)
		}

	case "histogram":
		// Architectural RYM rating distribution bars + baseline rule.
		heights := []float32{0.08, 0.13, 0.20, 0.30, 0.36, 0.25}
		bw := r.W * 0.065
		gap := r.W * 0.025
		startX := r.X + r.W*0.38
		baseY := r.Y + r.H*0.52
		for i, hf := range heights {
			bh := r.H * hf
			alpha := float32(0.26)
			if i >= 4 {
				alpha = 0.62
			}
			p.Fill(ui.Rect{X: startX + float32(i)*(bw+gap), Y: baseY - bh, W: bw, H: bh}, th.accent.Alpha(alpha), 3)
		}
		p.Fill(ui.Rect{X: startX - 4, Y: baseY + 3, W: r.W * 0.56, H: 1.5}, white.Alpha(0.28), 1)

	case "gauge":
		// Iconic bold AOTY critic-score ring gauge.
		rad := r.W * 0.21
		cx, cy := r.X+r.W*0.72, r.Y+r.H*0.31
		p.Stroke(ui.Rect{X: cx - rad, Y: cy - rad, W: rad * 2, H: rad * 2}, ui.RGBA(0, 0, 0, 0.28), rad, 7)
		arc := &ui.Path{}
		const steps = 32
		for i := 0; i <= steps; i++ {
			ang := (-math.Pi / 2) + (float64(i)/float64(steps))*(1.65*math.Pi)
			px := cx + rad*float32(math.Cos(ang))
			py := cy + rad*float32(math.Sin(ang))
			if i == 0 {
				arc.MoveTo(px, py)
			} else {
				arc.LineTo(px, py)
			}
		}
		p.StrokePath(arc, 7, th.accent.Alpha(0.92))
		// Inner bright dot highlight.
		dot := r.W * 0.045
		p.Fill(ui.Rect{X: cx - dot, Y: cy - dot, W: dot * 2, H: dot * 2}, th.accent.Alpha(0.32), dot)

	case "eq":
		// High-voltage acid-lime club equalizer monoliths on pitch black.
		heights := []float32{0.16, 0.34, 0.22, 0.40, 0.28, 0.14}
		bw := r.W * 0.055
		gap := r.W * 0.032
		startX := r.X + r.W*0.40
		baseY := r.Y + r.H*0.54
		for i, hf := range heights {
			bh := r.H * hf
			alpha := float32(0.45)
			if i == 1 || i == 3 {
				alpha = 0.88
			}
			p.Fill(ui.Rect{X: startX + float32(i)*(bw+gap), Y: baseY - bh, W: bw, H: bh}, th.accent.Alpha(alpha), bw/2)
		}

	case "ribbons":
		// Bold British pop-chart crimson & white ascending speed ribbons.
		ribbons := []struct {
			w, y float32
			col  ui.Color
		}{
			{0.52, 0.18, ui.Hex("#ef4444").Alpha(0.88)},
			{0.38, 0.28, white.Alpha(0.78)},
			{0.26, 0.38, ui.Hex("#ef4444").Alpha(0.60)},
		}
		for _, rb := range ribbons {
			w := r.W * rb.w
			p.Fill(ui.Rect{X: r.X + r.W - w - r.W*0.08, Y: r.Y + r.H*rb.y, W: w, H: 9}, rb.col, 4.5)
		}
	}
}

func (a *app) browseChartActions(c *ui.Context, lib *library, id string, d *browseData) {
	p := a.pal
	importer, canImport := lib.src.(music.ChartImporter)
	canImport = canImport && lib.src.Can("importChart") && d.page.ChartImport != ""
	if !canImport {
		return
	}
	if !d.chartEditing {
		if pillButton(c.Key("import"), iconPlus, T("Import Local Chart"), p.hover.Over(p.bg), p.text).
			AlignSelf(ui.Start).Margin(8, 0, 0, 0).Disabled(d.loading).Clicked() {
			d.chartEditing = true
		}
		return
	}
	ui.Column(c.Key("chart-input")).MaxWidth(640).Gap(8).Margin(8, 0, 0, 0).Children(func() {
		label := T("Paste Chart Entries")
		ui.Text(c, T("Paste artist and title columns, with rank first if available. You can also enter Artist — Title on each line.")).
			FontSize(13).TextColor(p.muted)
		ui.TextArea(c.Key("entries"), &d.chartText).Placeholder(label).Label(label).
			Lines(4, 8).AutoFocus().Radius(8).Background(p.hover.Over(p.bg)).Disabled(d.chartSaving)
		if d.chartErr != "" {
			ui.Text(c, d.chartErr).FontSize(13).TextColor(p.text)
		}
		ui.Row(c).Gap(8).Children(func() {
			saveLabel := T("Save Chart")
			if len(d.page.Sections) > 0 && len(d.page.Sections[0].Links) > 0 {
				saveLabel = T("Replace Local Chart")
			}
			if pillButton(c.Key("save"), nil, saveLabel, p.accent, p.onAccent).
				Disabled(d.chartSaving || strings.TrimSpace(d.chartText) == "").Clicked() {
				source, input := d.page.ChartImport, d.chartText
				d.chartSaving, d.chartErr = true, ""
				go func() {
					err := importer.ImportChart(source, input)
					a.post(func() {
						d.chartSaving = false
						if err != nil {
							d.chartErr = a.problem(lib, err, T("Couldn't import chart"))
							return
						}
						d.chartEditing, d.chartText = false, ""
						a.loadBrowse(lib, id, true)
					})
				}()
			}
			if pillButton(c.Key("cancel"), nil, T("Cancel"), ui.Transparent, p.text).Disabled(d.chartSaving).Clicked() {
				d.chartEditing, d.chartText, d.chartErr = false, "", ""
			}
		})
	})
}
