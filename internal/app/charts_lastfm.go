package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"mygo-music/internal/lastfm"
	"mygo-music/internal/music"
)

type cachedLastFMChart struct {
	At   int64         `json:"at"`
	Page *music.Browse `json:"page"`
}

var (
	lastFMChartMu      sync.Mutex
	lastFMChartMem     = map[string]cachedLastFMChart{}
	lastFMChartLoaded  = map[string]bool{}
	lastFMChartRefresh = map[string]bool{}
)

func lastFMChartCachePath(settingsPath string) string {
	return filepath.Join(filepath.Dir(settingsPath), "lastfm-charts-cache.json")
}

func loadLastFMChartCache(path string) {
	if path == "" || lastFMChartLoaded[path] {
		return
	}
	lastFMChartLoaded[path] = true
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var disk map[string]cachedLastFMChart
	if json.Unmarshal(b, &disk) == nil {
		for k, v := range disk {
			if v.Page != nil {
				lastFMChartMem[k] = v
			}
		}
	}
}

func saveLastFMChartCache(path string) {
	if path == "" {
		return
	}
	b, err := json.Marshal(lastFMChartMem)
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	_ = os.WriteFile(path, b, 0o600)
}

var lastFMChartTitles = map[string]string{
	"shoegaze":     "Shoegaze",
	"ambient":      "Ambient",
	"jazz":         "Jazz",
	"experimental": "Experimental",
	"post-punk":    "Post-Punk",
	"hip-hop":      "Hip-Hop",
	"electronic":   "Electronic",
}

var lastFMChartOrder = []string{
	"shoegaze",
	"ambient",
	"jazz",
	"experimental",
	"post-punk",
	"hip-hop",
	"electronic",
}

func lastFMChartTag(source, page string) string {
	if source != "netease-cloud-music" || !strings.HasPrefix(page, "chart?source=lastfm-") {
		return ""
	}
	tag := strings.TrimPrefix(page, "chart?source=lastfm-")
	if _, ok := lastFMChartTitles[tag]; ok {
		return tag
	}
	return ""
}

func lastFMChartCached(client *lastfm.Client, apiKey, tag, cachePath string, force bool, fallback func() (*music.Browse, error)) (*music.Browse, error) {
	var cached *music.Browse
	if apiKey != "" {
		lastFMChartMu.Lock()
		loadLastFMChartCache(cachePath)
		entry, ok := lastFMChartMem[tag]
		if ok && entry.Page != nil {
			cached = entry.Page
		}
		stale := ok && time.Since(time.UnixMilli(entry.At)) >= chartFresh
		needRefresh := !force && stale && !lastFMChartRefresh[tag]
		if needRefresh {
			lastFMChartRefresh[tag] = true
		}
		lastFMChartMu.Unlock()
		if !force && cached != nil {
			if needRefresh {
				go func() {
					defer func() {
						lastFMChartMu.Lock()
						delete(lastFMChartRefresh, tag)
						lastFMChartMu.Unlock()
					}()
					if fresh, err := lastFMChart(client, apiKey, tag, fallback); err == nil && fresh != nil && fresh.ChartImport == "" {
						lastFMChartMu.Lock()
						lastFMChartMem[tag] = cachedLastFMChart{At: time.Now().UnixMilli(), Page: fresh}
						saveLastFMChartCache(cachePath)
						lastFMChartMu.Unlock()
					}
				}()
			}
			return cached, nil
		}
	}
	page, err := lastFMChart(client, apiKey, tag, fallback)
	if err != nil {
		if cached != nil {
			return cached, nil
		}
		return nil, err
	}
	if page != nil && page.ChartImport == "" && apiKey != "" {
		lastFMChartMu.Lock()
		lastFMChartMem[tag] = cachedLastFMChart{At: time.Now().UnixMilli(), Page: page}
		saveLastFMChartCache(cachePath)
		lastFMChartMu.Unlock()
	}
	return page, nil
}

// The chart uses the app's API key without exposing it to the music plugin.
func lastFMChart(client *lastfm.Client, apiKey, tag string, fallback func() (*music.Browse, error)) (*music.Browse, error) {
	var notice string
	if apiKey == "" {
		notice = T("Live Last.fm charts need an API key in Settings.")
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		albums, err := client.TagAlbums(ctx, apiKey, tag)
		if err == nil {
			section := music.Section{Empty: T("No albums found for this tag.")}
			for i, album := range albums {
				if album.Title == "" || album.Artist == "" {
					continue
				}
				query := url.Values{
					"artist": {album.Artist}, "title": {album.Title}, "kind": {"albums"},
				}
				section.Links = append(section.Links, music.Link{
					Title: album.Title, Subtitle: album.Artist, ImageURL: album.ImageURL,
					Rank: i + 1, Page: "chart-entry?" + query.Encode(),
				})
			}
			return &music.Browse{
				Title:    lastFMChartTitles[tag],
				Subtitle: "Last.fm", Sections: []music.Section{section},
			}, nil
		}
		var apiErr *lastfm.APIError
		if !errors.As(err, &apiErr) || apiErr.Code != lastfm.ErrCodeProRequired {
			return nil, err
		}
		notice = T("Live Last.fm charts require Pro on the account that owns the API key.")
	}
	page, err := fallback()
	if err == nil && page != nil {
		page.Description = notice + "\n" + page.Description
	}
	return page, err
}
