package lyrics

import (
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"mygo-music/internal/music"
)

func TestParseTTMLMultilingual(t *testing.T) {
	xmlData := `<tt xmlns="http://www.w3.org/ns/ttml" xmlns:ttm="http://www.w3.org/ns/ttml#metadata">
<body><div>
<p begin="1.372" end="2.705"><span begin="1.372" end="1.749">夢</span><span begin="1.749" end="1.972">な</span><span begin="1.972" end="2.137">ら</span><span begin="2.137" end="2.524">ば</span><span ttm:role="x-translation" xml:lang="zh-CN">如果只是一场梦</span><span ttm:role="x-roman">yu me na ra ba</span></p>
<p begin="00:10.000" end="00:12.000"><span begin="00:10.000" end="00:10.800">Hold</span> <span begin="00:10.800" end="00:12.000">on</span></p>
<p begin="00:29.231" end="00:32.723"><span begin="00:29.231" end="00:30.472">故事的</span><span begin="00:30.472" end="00:32.723">小黄花</span></p>
</div></body></tt>`

	lines := ParseTTML(xmlData)
	if len(lines) != 3 {
		t.Fatalf("got %d lines: %+v", len(lines), lines)
	}
	// Japanese line: translation kept, romanization excluded, Timed=true.
	if lines[0].Text != "夢ならば" || lines[0].Translation != "如果只是一场梦" || !lines[0].Timed || len(lines[0].Words) != 4 {
		t.Fatalf("line 0 = %+v", lines[0])
	}
	// English line: inter-span whitespace preserved between words.
	if lines[1].Text != "Hold on" || len(lines[1].Words) != 2 || lines[1].Words[0].Text != "Hold " || lines[1].Words[1].Text != "on" {
		t.Fatalf("line 1 = %+v", lines[1])
	}
	// Multi-char Chinese TTML tokens subdivided into per-character timings.
	if lines[2].Text != "故事的小黄花" || len(lines[2].Words) != 6 {
		t.Fatalf("line 2 = %+v", lines[2])
	}
}

func TestSubdivideCJKYRCTokensKeepsSmallKana(t *testing.T) {
	lines := FromSource(&music.Lyrics{Lines: []music.LyricLine{{
		Start: 1000,
		End:   2200,
		Words: []music.LyricWord{{Start: 1000, End: 2200, Text: "でしょう"}},
	}}})
	if len(lines) != 1 {
		t.Fatalf("lines = %+v", lines)
	}
	got := make([]string, len(lines[0].Words))
	for i, w := range lines[0].Words {
		got[i] = w.Text
	}
	if strings.Join(got, "|") != "で|しょ|う" {
		t.Fatalf("mora split = %q, want で|しょ|う", strings.Join(got, "|"))
	}
}

func TestPropertyPhoneticSpreadMultilingual(t *testing.T) {
	rng := rand.New(rand.NewPCG(0x1721, 0x09))
	samples := []string{
		"When you were here before",
		"Whispers gentle lullabies to me",
		"I'm super shy, super shy",
		"夢ならばどれほどよかったでしょう",
		"떨리는 지금도 You're on my mind",
		"故事的小黄花，从出生那年就飘着",
		"Sous le ciel de Paris, s'envole une chanson",
		"Ночь тиха, пустыня внемлет богу",
	}

	// Phonetic weighting: "beautiful" (3 syllables) must outweigh "through" (1 syllable).
	if phoneticWeight("beautiful") <= phoneticWeight("through") {
		t.Fatalf("expected beautiful (%v) > through (%v)", phoneticWeight("beautiful"), phoneticWeight("through"))
	}

	for trial := range 120 {
		text := samples[rng.IntN(len(samples))]
		start := time.Duration(rng.IntN(60000)) * time.Millisecond
		gap := time.Duration(1200+rng.IntN(8000)) * time.Millisecond
		ws := SpreadWords(text, start, start+gap)
		if len(ws) == 0 {
			t.Fatalf("trial %d (%q): empty words", trial, text)
		}
		if ws[0].Start != start {
			t.Fatalf("trial %d: start %v != %v", trial, ws[0].Start, start)
		}
		for i, w := range ws {
			if w.End < w.Start {
				t.Fatalf("trial %d word %d: End < Start (%+v)", trial, i, w)
			}
			if i > 0 && w.Start < ws[i-1].End {
				t.Fatalf("trial %d word %d: overlap %+v vs %+v", trial, i, ws[i-1], w)
			}
		}
		if ws[len(ws)-1].End > start+gap {
			t.Fatalf("trial %d: word exceeded line end", trial)
		}
	}

	// Comma phrase pause check: "I'm super shy, super shy" must leave a real gap after "shy,".
	ws := SpreadWords("I'm super shy, super shy", 0, 4*time.Second)
	var shyIdx int
	for i, w := range ws {
		if strings.HasPrefix(w.Text, "shy,") {
			shyIdx = i
			break
		}
	}
	if ws[shyIdx+1].Start <= ws[shyIdx].End {
		t.Fatalf("expected phrase pause after comma: %+v", ws)
	}
}
