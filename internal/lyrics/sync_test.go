package lyrics

import (
	"fmt"
	"math"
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

func TestPropertyAcousticVocalAlignmentSnapsToVocalBursts(t *testing.T) {
	rng := rand.New(rand.NewPCG(0xac05, 0x77))
	const sr = 48000

	for trial := range 25 {
		wordCount := 3 + rng.IntN(3) // 3..5 words
		// Synthesize a 6.5s stereo track with a wide-panned quiet bed and centered vocal-band bursts
		// at known ground-truth word starts inside [1.0s .. ~3.4s], followed by ~3s of instrumental gap.
		totalSec := 7
		pcm := make([]float32, sr*totalSec*2)

		// Add low-level wide-panned stereo accompaniment (canceled out by mid-side isolation).
		for i := range sr * totalSec {
			side := float32(0.06 * math.Sin(2*math.Pi*440*float64(i)/sr))
			bass := float32(0.15 * math.Sin(2*math.Pi*90*float64(i)/sr))
			pcm[2*i] = bass + side
			pcm[2*i+1] = bass - side
		}

		// Place centered vocal-band bursts (800 Hz + 1400 Hz) at ground-truth timestamps.
		truthStarts := make([]time.Duration, wordCount)
		curMs := 1150 + rng.IntN(150) // slight vocal lead-in after LRC [00:01.00]
		for wi := range wordCount {
			truthStarts[wi] = time.Duration(curMs) * time.Millisecond
			burstMs := 320 + rng.IntN(260)
			startSample := curMs * sr / 1000
			endSample := min(sr*totalSec, (curMs+burstMs)*sr/1000)
			for i := startSample; i < endSample; i++ {
				env := 1.0
				if i-startSample < 480 {
					env = float64(i-startSample) / 480.0
				}
				if endSample-i < 960 {
					env = min(env, float64(endSample-i)/960.0)
				}
				v := float32(0.45 * env * (math.Sin(2*math.Pi*780*float64(i)/sr) + 0.6*math.Sin(2*math.Pi*1450*float64(i)/sr)))
				pcm[2*i] += v
				pcm[2*i+1] += v
			}
			curMs += burstMs + 60 + rng.IntN(100)
		}
		truthEnd := time.Duration(curMs) * time.Millisecond

		builder := NewEnvelopeBuilder(sr, 2)
		builder.Push(pcm)
		env := builder.Finish()

		words := make([]string, wordCount)
		for i := range wordCount {
			words[i] = fmt.Sprintf("la%d", i)
		}
		lrc := fmt.Sprintf("[00:01.00]%s\n[00:06.50]next line\n", strings.Join(words, " "))
		lines := Build(lrc, "")
		// Also include a native YRC line that must remain completely untouched.
		nativeLine := Line{
			At:    6500 * time.Millisecond,
			End:   6900 * time.Millisecond,
			Text:  "native",
			Words: []Word{{Text: "native", Start: 6500 * time.Millisecond, End: 6900 * time.Millisecond}},
			Timed: true,
		}
		lines[1] = nativeLine

		aligned := AlignLines(lines, env)
		if len(aligned[0].Words) != wordCount {
			t.Fatalf("trial %d: word count %d != %d", trial, len(aligned[0].Words), wordCount)
		}
		// 1. Native Timed line must never be modified.
		if aligned[1].Words[0] != nativeLine.Words[0] {
			t.Fatalf("trial %d: native timed line was overwritten", trial)
		}
		// 2. Strictly monotonic word timings.
		for i, w := range aligned[0].Words {
			if w.End <= w.Start {
				t.Fatalf("trial %d word %d: non-positive duration %+v", trial, i, w)
			}
			if i > 0 && w.Start < aligned[0].Words[i-1].End {
				t.Fatalf("trial %d word %d: overlapping words %+v", trial, i, aligned[0].Words)
			}
		}
		// 3. Trailing instrumental silence (~3s) must be trimmed near truthEnd (within 250ms).
		endErr := aligned[0].End - truthEnd
		if endErr < 0 {
			endErr = -endErr
		}
		if endErr > 250*time.Millisecond {
			t.Fatalf("trial %d: vocal end %v too far from truth %v (err %v)", trial, aligned[0].End, truthEnd, endErr)
		}
		// 4. Average word-start alignment error must stay tight (< 140ms).
		var totalErr time.Duration
		for i, w := range aligned[0].Words {
			d := w.Start - truthStarts[i]
			if d < 0 {
				d = -d
			}
			totalErr += d
		}
		avgErr := totalErr / time.Duration(wordCount)
		if avgErr > 140*time.Millisecond {
			t.Fatalf("trial %d: avg word start error %v > 140ms (aligned=%+v truth=%v)", trial, avgErr, aligned[0].Words, truthStarts)
		}
	}
}

// The row and the first word follow the voice on either side of a manual marker.
func TestLineFollowsVocalAttack(t *testing.T) {
	env := VocalEnvelope{FrameDur: 10 * time.Millisecond, Energy: make([]float32, 300), Onset: make([]float32, 300)}
	for i := 100; i < 170; i++ {
		env.Energy[i] = 1
	}
	for _, stamp := range []string{"00:00.80", "00:01.30"} {
		line := AlignLines(Build("["+stamp+"]la", ""), env)[0]
		if !line.Timed || line.At != line.Words[0].Start || line.At < 980*time.Millisecond || line.At > time.Second {
			t.Fatalf("marker %s: %+v", stamp, line)
		}
	}
}
