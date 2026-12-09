package lyrics

import (
	"math"
	"slices"
	"time"
)

// VocalEnvelope holds a 10ms-resolution vocal-band energy and syllable-onset
// curve extracted from a song's audio for language-agnostic forced alignment.
type VocalEnvelope struct {
	FrameDur time.Duration
	Energy   []float32 // center-channel vocal-band (280–3200 Hz) RMS energy
	Onset    []float32 // smoothed positive log-energy flux (syllable attack strength)
}

// EnvelopeBuilder accumulates interleaved stereo (or mono) float32 PCM chunks
// into a VocalEnvelope using center-channel vocal isolation and 2nd-order
// Butterworth vocal-band filtering (280 Hz – 3200 Hz).
type EnvelopeBuilder struct {
	sampleRate   int
	channels     int
	frameSamples int
	frameDur     time.Duration

	midHP, midLP   biquad
	sideHP, sideLP biquad

	accMid   float64
	accSide  float64
	accCount int
	energy   []float32
}

// NewEnvelopeBuilder prepares a streaming 10ms vocal-band analyzer for audio
// at sampleRate Hz with channels interleaved channels.
func NewEnvelopeBuilder(sampleRate, channels int) *EnvelopeBuilder {
	if sampleRate <= 0 {
		sampleRate = 48000
	}
	if channels <= 0 {
		channels = 2
	}
	const frameDur = 10 * time.Millisecond
	frameSamples := max(1, sampleRate/100)
	return &EnvelopeBuilder{
		sampleRate:   sampleRate,
		channels:     channels,
		frameSamples: frameSamples,
		frameDur:     frameDur,
		midHP:        highpassBiquad(float64(sampleRate), 280),
		midLP:        lowpassBiquad(float64(sampleRate), 3200),
		sideHP:       highpassBiquad(float64(sampleRate), 280),
		sideLP:       lowpassBiquad(float64(sampleRate), 3200),
	}
}

// Push feeds interleaved float32 PCM samples into the analyzer.
func (b *EnvelopeBuilder) Push(pcm []float32) {
	ch := b.channels
	frames := len(pcm) / ch
	for i := range frames {
		base := i * ch
		var mid, side float64
		if ch >= 2 {
			l, r := float64(pcm[base]), float64(pcm[base+1])
			mid = 0.5 * (l + r)
			side = 0.5 * (l - r)
		} else {
			mid = float64(pcm[base])
		}
		mv := b.midLP.step(b.midHP.step(mid))
		b.accMid += mv * mv
		if ch >= 2 {
			sv := b.sideLP.step(b.sideHP.step(side))
			b.accSide += sv * sv
		}
		b.accCount++
		if b.accCount >= b.frameSamples {
			mRMS := math.Sqrt(b.accMid / float64(b.accCount))
			sRMS := math.Sqrt(b.accSide / float64(b.accCount))
			// Lead vocals are predominantly centered; attenuate wide stereo instruments.
			vocal := max(0.0, mRMS-0.45*sRMS)
			b.energy = append(b.energy, float32(vocal))
			b.accMid, b.accSide, b.accCount = 0, 0, 0
		}
	}
}

// Finish completes the envelope and computes smoothed vocal syllable onset flux.
func (b *EnvelopeBuilder) Finish() VocalEnvelope {
	if b.accCount > 0 {
		mRMS := math.Sqrt(b.accMid / float64(b.accCount))
		sRMS := math.Sqrt(b.accSide / float64(b.accCount))
		b.energy = append(b.energy, float32(max(0.0, mRMS-0.45*sRMS)))
		b.accMid, b.accSide, b.accCount = 0, 0, 0
	}
	n := len(b.energy)
	if n == 0 {
		return VocalEnvelope{FrameDur: b.frameDur}
	}
	// Smooth raw vocal energy slightly (30ms triangle window) and compute
	// half-wave rectified log-energy rise for vocal/syllable onset peaks.
	smooth := make([]float32, n)
	for i := range n {
		sum, w := float64(b.energy[i])*2, 2.0
		if i > 0 {
			sum += float64(b.energy[i-1])
			w++
		}
		if i+1 < n {
			sum += float64(b.energy[i+1])
			w++
		}
		smooth[i] = float32(sum / w)
	}
	onset := make([]float32, n)
	const gain = 60.0
	for i := 2; i < n; i++ {
		cur := math.Log1p(gain * float64(smooth[i]))
		prev := math.Log1p(gain * float64(smooth[i-2]))
		if cur > prev {
			onset[i] = float32(cur - prev)
		}
	}
	return VocalEnvelope{FrameDur: b.frameDur, Energy: smooth, Onset: onset}
}

type biquad struct {
	b0, b1, b2, a1, a2 float64
	z1, z2             float64
}

func (f *biquad) step(x float64) float64 {
	y := f.b0*x + f.z1
	f.z1 = f.b1*x - f.a1*y + f.z2
	f.z2 = f.b2*x - f.a2*y
	return y
}

func highpassBiquad(sr, cutoff float64) biquad {
	cutoff = min(cutoff, sr*0.45)
	w0 := 2 * math.Pi * cutoff / sr
	cosW := math.Cos(w0)
	alpha := math.Sin(w0) / math.Sqrt2
	a0 := 1 + alpha
	return biquad{
		b0: ((1 + cosW) / 2) / a0,
		b1: (-(1 + cosW)) / a0,
		b2: ((1 + cosW) / 2) / a0,
		a1: (-2 * cosW) / a0,
		a2: (1 - alpha) / a0,
	}
}

func lowpassBiquad(sr, cutoff float64) biquad {
	cutoff = min(cutoff, sr*0.45)
	w0 := 2 * math.Pi * cutoff / sr
	cosW := math.Cos(w0)
	alpha := math.Sin(w0) / math.Sqrt2
	a0 := 1 + alpha
	return biquad{
		b0: ((1 - cosW) / 2) / a0,
		b1: (1 - cosW) / a0,
		b2: ((1 - cosW) / 2) / a0,
		a1: (-2 * cosW) / a0,
		a2: (1 - alpha) / a0,
	}
}

// AlignLines refines word timings of untimed (LRC-only) lyric lines against the
// song's vocal-band envelope using Viterbi dynamic programming. Lines that
// already carry native YRC/TTML word timings (Timed == true) or credits are
// returned untouched.
func AlignLines(lines []Line, env VocalEnvelope) []Line {
	if len(lines) == 0 || len(env.Energy) < 10 || env.FrameDur <= 0 {
		return lines
	}
	// Compute song-wide vocal dynamic range (25th & 95th percentile).
	sortedE := slices.Clone(env.Energy)
	slices.Sort(sortedE)
	floorE := float64(sortedE[len(sortedE)/4])
	peakE := float64(sortedE[min(len(sortedE)-1, len(sortedE)*95/100)])
	dynRange := peakE - floorE
	if dynRange < 1e-4 {
		// Silent or completely flat signal: preserve phonetic syllable timings.
		return lines
	}

	sortedO := slices.Clone(env.Onset)
	slices.Sort(sortedO)
	peakO := max(1e-4, float64(sortedO[min(len(sortedO)-1, len(sortedO)*96/100)]))

	out := make([]Line, len(lines))
	copy(out, lines)

	frameOf := func(d time.Duration) int {
		if d <= 0 {
			return 0
		}
		f := int(d / env.FrameDur)
		return min(f, len(env.Energy)-1)
	}
	timeOf := func(f int) time.Duration {
		return time.Duration(f) * env.FrameDur
	}

	// Find the start of a voiced run crossing a late line marker. Require
	// preceding quiet and keep the search within this line's neighborhood.
	for i := range out {
		l := &out[i]
		if l.Timed || IsCredit(l.Text) || len(l.Words) == 0 {
			continue
		}
		at := frameOf(l.At)
		lo := max(0, at-int(700*time.Millisecond/env.FrameDur))
		if i > 0 {
			prev := out[i-1]
			bound := prev.At + (l.At-prev.At)/2
			if prev.Timed {
				bound = max(bound, prev.End)
			}
			lo = max(lo, frameOf(bound)+1)
		}
		threshold := float32(floorE + 0.14*dynRange)
		f := at
		for f > lo && env.Energy[f] >= threshold {
			f--
		}
		if at-f >= 2 && f > lo && f >= 3 && env.Energy[f-1] < threshold && env.Energy[f-2] < threshold {
			l.At = timeOf(f + 1)
		}
	}

	for i := range out {
		l := &out[i]
		if l.Timed || IsCredit(l.Text) || len(l.Words) == 0 {
			continue
		}
		winEnd := l.At + 12*time.Second
		if i+1 < len(out) && out[i+1].At > l.At {
			winEnd = min(winEnd, out[i+1].At)
		}
		if winEnd <= l.At+120*time.Millisecond {
			continue
		}

		fStart := frameOf(l.At)
		fEnd := frameOf(winEnd)
		if fEnd-fStart < 12 {
			continue
		}

		// 1. Detect true vocal active window [vStart, vEnd] inside [fStart, fEnd].
		// Normalize energy locally within this line's window blended with global floor.
		localMax := floorE
		for f := fStart; f < fEnd; f++ {
			if float64(env.Energy[f]) > localMax {
				localMax = float64(env.Energy[f])
			}
		}
		if localMax-floorE < dynRange*0.08 {
			// Quiet/instrumental gap with no vocal energy; keep phonetic timings.
			continue
		}
		thresh := floorE + 0.18*(localMax-floorE)

		weights, pauses, totalWeight := wordWeights(l.Words)
		// Minimum plausible vocal duration (fast singing ~95ms/syllable) & natural cap.
		minFrames := max(10, int((totalWeight*95.0)/float64(env.FrameDur/time.Millisecond)))
		minFrames = min(minFrames, fEnd-fStart)

		// Snap vocal start forward slightly (at most 500ms or 22% of window) if LRC leads silence.
		vStart := fStart
		maxLead := min(fStart+50, fStart+(fEnd-fStart)*22/100)
		for f := fStart; f < maxLead && fEnd-f > minFrames; f++ {
			if float64(env.Energy[f]) >= thresh {
				vStart = max(fStart, f-2) // keep 20ms attack margin
				break
			}
		}

		// Detect vocal end: scan backward from fEnd to trim trailing instrumental silence.
		vEnd := fEnd
		for f := fEnd - 1; f > vStart+minFrames; f-- {
			if float64(env.Energy[f]) >= thresh {
				vEnd = min(fEnd, f+6) // keep 60ms release tail
				break
			}
		}
		if vEnd-vStart < minFrames {
			vEnd = min(fEnd, vStart+minFrames)
		}

		// 2. Viterbi DP alignment of M words across [vStart, vEnd].
		m := len(l.Words)
		if m == 1 {
			ws := slices.Clone(l.Words)
			ws[0].Start = timeOf(vStart)
			ws[0].End = timeOf(vEnd)
			l.Words = ws
			l.At = ws[0].Start
			l.End = max(ws[0].End, l.At)
			l.Timed = true
			continue
		}

		aligned := viterbiAlignWords(l.Words, weights, pauses, totalWeight, vStart, vEnd, env, floorE, localMax, peakO)
		l.Words = aligned
		l.At = aligned[0].Start
		l.End = max(aligned[len(aligned)-1].End, l.At)
		l.Timed = true
	}
	return out
}

func viterbiAlignWords(
	words []Word,
	weights, pauses []float64,
	totalWeight float64,
	vStart, vEnd int,
	env VocalEnvelope,
	floorE, localMax, peakO float64,
) []Word {
	m := len(words)
	span := vEnd - vStart
	if span <= m || totalWeight <= 0 {
		out := slices.Clone(words)
		for i := range out {
			out[i].Start = time.Duration(vStart+span*i/m) * env.FrameDur
			out[i].End = time.Duration(vStart+span*(i+1)/m) * env.FrameDur
		}
		return out
	}

	// Prefix sums of normalized vocal energy for O(1) segment sustain scoring.
	normRange := max(1e-5, localMax-floorE)
	prefE := make([]float64, span+1)
	onsetScore := make([]float64, span+1)
	for k := range span {
		e := max(0.0, (float64(env.Energy[vStart+k])-floorE)/normRange)
		prefE[k+1] = prefE[k] + min(1.0, e)
		onsetScore[k] = min(1.5, float64(env.Onset[vStart+k])/peakO)
	}

	// Expected frame slot (word + trailing pause) per word.
	slotPrior := make([]float64, m)
	for i := range m {
		slotPrior[i] = float64(span) * (weights[i] + pauses[i]) / totalWeight
	}

	// dp[i][k] = best score placing boundary i (end of word i-1 / start of word i) at offset k in [0..span].
	const negInf = -1e18
	dp := make([][]float64, m+1)
	back := make([][]int, m+1)
	for i := range m + 1 {
		dp[i] = make([]float64, span+1)
		back[i] = make([]int, span+1)
		for k := range span + 1 {
			dp[i][k] = negInf
		}
	}
	dp[0][0] = 0

	// Prefix expected positions to bound the search beam cleanly.
	cumPrior := make([]float64, m+1)
	for i := range m {
		cumPrior[i+1] = cumPrior[i] + slotPrior[i]
	}

	for i := range m {
		prior := max(1.0, slotPrior[i])
		minDur := max(1, int(math.Floor(prior*0.20)))
		maxDur := max(minDur+1, int(math.Ceil(prior*3.5)))
		remWords := m - 1 - i

		// Restrict candidate start kPrev around prior beam for O(M * span) speed.
		for kEnd := i + 1; kEnd <= span-remWords; kEnd++ {
			if i == m-1 && kEnd != span {
				continue
			}
			lo := max(i, kEnd-maxDur)
			hi := min(kEnd-minDur, span-remWords-1)
			if i == 0 {
				lo, hi = 0, 0
				if kEnd < minDur || kEnd > maxDur {
					continue
				}
			}
			bestScore := negInf
			bestPrev := -1
			for kPrev := lo; kPrev <= hi; kPrev++ {
				prevScore := dp[i][kPrev]
				if prevScore <= negInf/2 {
					continue
				}
				dur := float64(kEnd - kPrev)
				// Smooth quadratic duration elasticity penalty around phonetic prior.
				rel := (dur - prior) / prior
				score := prevScore - 1.35*rel*rel
				// Gentle drift anchor so accumulated error stays bounded.
				drift := (float64(kEnd) - cumPrior[i+1]) / float64(span)
				score -= 0.45 * drift * drift
				// Reward vocal onset attack at word start (for words after the first).
				if i > 0 {
					score += 2.8 * onsetScore[kPrev]
				}
				// Reward active vocal energy during the sung portion of this word.
				sungFrames := max(1, int(math.Round(dur*weights[i]/(weights[i]+pauses[i]))))
				sungEnd := min(kEnd, kPrev+sungFrames)
				meanE := (prefE[sungEnd] - prefE[kPrev]) / float64(max(1, sungEnd-kPrev))
				score += 0.40 * meanE
				if score > bestScore {
					bestScore = score
					bestPrev = kPrev
				}
			}
			if bestPrev >= 0 {
				dp[i+1][kEnd] = bestScore
				back[i+1][kEnd] = bestPrev
			}
		}
	}

	// Fall back to proportional prior if hard bounds prevented reaching span.
	if dp[m][span] <= negInf/2 {
		out := slices.Clone(words)
		at := float64(vStart)
		for i := range m {
			next := at + slotPrior[i]
			sung := at + slotPrior[i]*weights[i]/(weights[i]+pauses[i])
			out[i].Start = time.Duration(math.Round(at)) * env.FrameDur
			out[i].End = max(out[i].Start+env.FrameDur, time.Duration(math.Round(sung))*env.FrameDur)
			at = next
		}
		return out
	}

	// Backtrack optimal boundaries.
	bounds := make([]int, m+1)
	bounds[m] = span
	for i := m; i > 0; i-- {
		bounds[i-1] = back[i][bounds[i]]
	}
	out := slices.Clone(words)
	for i := range m {
		slotStart := vStart + bounds[i]
		slotEnd := vStart + bounds[i+1]
		wordEnd := slotEnd
		if pauses[i] > 0 && slotEnd-slotStart > 2 {
			sungFrac := weights[i] / (weights[i] + pauses[i])
			wordEnd = max(slotStart+1, slotStart+int(math.Round(float64(slotEnd-slotStart)*sungFrac)))
		}
		out[i].Start = time.Duration(slotStart) * env.FrameDur
		out[i].End = time.Duration(wordEnd) * env.FrameDur
	}
	return out
}
