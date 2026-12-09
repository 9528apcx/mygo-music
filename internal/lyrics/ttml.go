package lyrics

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const amllBaseURL = "https://raw.githubusercontent.com/Steve-xmh/amll-ttml-db/main/ncm-lyrics/"

// ParseTTML parses Apple Music / AMLL word-timed TTML lyrics into timed Lines.
// Inter-span spaces are preserved so spaced languages (English, Korean, etc.)
// keep exact word spacing alongside millisecond-accurate word boundaries.
func ParseTTML(data string) []Line {
	dec := xml.NewDecoder(strings.NewReader(data))
	var out []Line
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "p" {
			continue
		}
		line, ok := parseTTMLParagraph(dec, se)
		if ok {
			out = append(out, line)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At < out[j].At })
	for i := range out {
		l := &out[i]
		if len(l.Words) > 0 {
			l.Words = normalizeWords(l.Words)
			l.At = min(l.At, l.Words[0].Start)
			l.End = max(l.End, l.Words[len(l.Words)-1].End)
		} else {
			if l.End <= l.At {
				l.End = l.At + 6*time.Second
				if i+1 < len(out) {
					l.End = min(l.End, out[i+1].At)
				}
			}
			l.Words = SpreadWords(l.Text, l.At, l.End)
		}
	}
	return out
}

func parseTTMLParagraph(dec *xml.Decoder, start xml.StartElement) (Line, bool) {
	lineStart, okStart := parseTTMLTime(attrVal(start.Attr, "begin"))
	lineEnd, _ := parseTTMLTime(attrVal(start.Attr, "end"))

	var words []Word
	var plain strings.Builder
	var translation string
	var translationZh string

	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return Line{}, false
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local != "span" {
				depth++
				continue
			}
			role := attrVal(t.Attr, "role")
			lang := strings.ToLower(attrVal(t.Attr, "lang"))
			beginAttr := attrVal(t.Attr, "begin")
			endAttr := attrVal(t.Attr, "end")
			spanText := readInnerText(dec)
			switch role {
			case "x-translation":
				tr := strings.TrimSpace(spanText)
				if tr != "" {
					if strings.HasPrefix(lang, "zh") {
						if translationZh == "" {
							translationZh = tr
						}
					} else if translation == "" {
						translation = tr
					}
				}
			case "x-roman", "x-bg":
				// Skip romanization and background vocal overlays from the primary line.
			default:
				if beginAttr != "" {
					ws, okS := parseTTMLTime(beginAttr)
					we, okE := parseTTMLTime(endAttr)
					if okS {
						if !okE || we < ws {
							we = ws
						}
						if strings.TrimSpace(spanText) == "" {
							if len(words) > 0 {
								words[len(words)-1].Text += spanText
							}
						} else {
							trimmed := strings.TrimLeft(spanText, " \t")
							if len(trimmed) < len(spanText) && len(words) > 0 {
								words[len(words)-1].Text += spanText[:len(spanText)-len(trimmed)]
								spanText = trimmed
							}
							words = append(words, Word{Text: spanText, Start: ws, End: we})
						}
					}
				} else if strings.TrimSpace(spanText) != "" {
					plain.WriteString(spanText)
				}
			}
		case xml.CharData:
			if depth == 1 {
				s := string(t)
				if len(words) > 0 && strings.TrimSpace(s) == "" && strings.ContainsAny(s, " \t") {
					if !strings.HasSuffix(words[len(words)-1].Text, " ") {
						words[len(words)-1].Text += " "
					}
				} else if strings.TrimSpace(s) != "" {
					plain.WriteString(s)
				}
			}
		case xml.EndElement:
			depth--
		}
	}

	if translationZh != "" {
		translation = translationZh
	}
	var text string
	if len(words) > 0 {
		var b strings.Builder
		for _, w := range words {
			b.WriteString(w.Text)
		}
		text = strings.TrimSpace(b.String())
		if !okStart {
			lineStart = words[0].Start
			okStart = true
		}
		if lineEnd < words[len(words)-1].End {
			lineEnd = words[len(words)-1].End
		}
	} else {
		text = strings.TrimSpace(plain.String())
	}
	if !okStart || text == "" {
		return Line{}, false
	}
	return Line{
		At:          lineStart,
		End:         max(lineEnd, lineStart),
		Text:        text,
		Translation: translation,
		Words:       words,
		Timed:       len(words) > 0,
	}, true
}

func readInnerText(dec *xml.Decoder) string {
	var b strings.Builder
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
		case xml.EndElement:
			depth--
		case xml.CharData:
			b.Write(t)
		}
	}
	return b.String()
}

func attrVal(attrs []xml.Attr, local string) string {
	for _, a := range attrs {
		if a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}

// parseTTMLTime parses TTML clock values: "HH:MM:SS.mmm", "MM:SS.mmm", "SS.mmm", "12.5s", "1250ms".
func parseTTMLTime(raw string) (time.Duration, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	if strings.HasSuffix(s, "ms") {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "ms"), 64)
		if err != nil || v < 0 {
			return 0, false
		}
		return time.Duration(v * float64(time.Millisecond)), true
	}
	if strings.HasSuffix(s, "s") {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "s"), 64)
		if err != nil || v < 0 {
			return 0, false
		}
		return time.Duration(v * float64(time.Second)), true
	}
	parts := strings.Split(s, ":")
	if len(parts) > 3 {
		return 0, false
	}
	var total float64
	for i, part := range parts {
		v, err := strconv.ParseFloat(part, 64)
		if err != nil || v < 0 {
			return 0, false
		}
		if i < len(parts)-1 {
			total = total*60 + v
		} else {
			total = total*60 + v
		}
	}
	return time.Duration(total * float64(time.Second)), true
}

// FetchAMLL fetches word-timed TTML lyrics for a NetEase song ID from the
// community AMLL TTML database, caching hits and 404 misses in cacheDir.
func FetchAMLL(ctx context.Context, client *http.Client, ncmID, cacheDir string) ([]Line, error) {
	if !isDigits(ncmID) {
		return nil, errors.New("lyrics: invalid netease id")
	}
	cacheFile := ""
	missFile := ""
	if cacheDir != "" {
		cacheFile = filepath.Join(cacheDir, "amll-"+ncmID+".ttml")
		missFile = filepath.Join(cacheDir, "amll-"+ncmID+".miss")
		if b, err := os.ReadFile(cacheFile); err == nil && len(b) > 0 {
			if lines := ParseTTML(string(b)); len(lines) > 0 {
				return lines, nil
			}
		}
		if info, err := os.Stat(missFile); err == nil && time.Since(info.ModTime()) < 7*24*time.Hour {
			return nil, os.ErrNotExist
		}
	}
	if client == nil {
		client = &http.Client{Timeout: 3 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, amllBaseURL+ncmID+".ttml", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "MyGoMusicCustom/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		if missFile != "" {
			_ = os.MkdirAll(cacheDir, 0o700)
			_ = os.WriteFile(missFile, []byte("404"), 0o600)
		}
		return nil, os.ErrNotExist
	}
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New(resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	lines := ParseTTML(string(body))
	if len(lines) == 0 {
		return nil, os.ErrNotExist
	}
	if cacheFile != "" {
		_ = os.MkdirAll(cacheDir, 0o700)
		_ = os.WriteFile(cacheFile, body, 0o600)
		_ = os.Remove(missFile)
	}
	return lines, nil
}

func isDigits(s string) bool {
	if s == "" || len(s) > 20 {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// MergeTranslations fills missing translations on primary from fallback lines
// matched by nearest timestamp within 1.5 seconds.
func MergeTranslations(primary, fallback []Line) {
	for i := range primary {
		if primary[i].Translation != "" {
			continue
		}
		best, bestGap := -1, 1500*time.Millisecond
		for j := range fallback {
			if fallback[j].Translation == "" {
				continue
			}
			gap := primary[i].At - fallback[j].At
			if gap < 0 {
				gap = -gap
			}
			if gap < bestGap {
				best, bestGap = j, gap
			}
		}
		if best >= 0 {
			primary[i].Translation = fallback[best].Translation
		}
	}
}
