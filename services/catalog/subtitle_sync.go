package catalog

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

const syncSeconds = 480

// Estimate a single offset locally. Activity is a noisy proxy for speech,
// so require an unambiguous peak and agreement across two parts of the sample.
func (s *Service) alignSubtitle(ctx context.Context, v *localVideo, raw string) (string, string) {
	const skipped = "Kept provider timing. No reliable audio alignment."
	body := subtitleVTT(raw)
	if strings.Count(body, " --> ") < 8 {
		return raw, skipped
	}
	f, err := v.open(s.library)
	if err != nil {
		return raw, skipped
	}
	defer f.Close()
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	select {
	case probeSlots <- struct{}{}:
		defer func() { <-probeSlots }()
	case <-ctx.Done():
		return raw, skipped
	}
	pcm, err := mediaOutput(ctx, f, syncSeconds*16000, "ffmpeg", "-nostdin", "-threads", "1", "-i", "/proc/self/fd/3", "-map", "0:a:0", "-vn", "-sn", "-t", "480", "-ac", "1", "-ar", "8000", "-f", "s16le", "pipe:1")
	if err != nil {
		return raw, skipped
	}
	offset, ok := subtitleOffset(body, pcm)
	if !ok {
		return raw, skipped
	}
	if offset == 0 {
		return raw, "Audio estimate suggests no correction."
	}
	result := shiftCues(body, offset)
	if result == "" {
		return raw, skipped
	}
	return result, fmt.Sprintf("Adjusted timing by %+.1f s from local audio.", float64(offset)/1000)
}

func cueMillis(stamp string) int {
	var h, m, s, ms int
	fmt.Sscanf(stamp, "%d:%d:%d.%d", &h, &m, &s, &ms)
	return ((h*60+m)*60+s)*1000 + ms
}

func shiftCues(body string, delta int) string {
	stamp := func(t int) string {
		return fmt.Sprintf("%02d:%02d:%02d.%03d", t/3600000, t/60000%60, t/1000%60, t%1000)
	}
	blocks := strings.Split(body, "\n\n")
	for i, b := range blocks {
		if i == 0 || b == "" {
			continue
		}
		line, text, _ := strings.Cut(b, "\n")
		m := cueTiming.FindStringSubmatch(line)
		if m == nil {
			return ""
		}
		start, end := cueMillis(m[1])+delta, cueMillis(m[2])+delta
		if start < 0 || end >= 3600000000 {
			return ""
		}
		blocks[i] = stamp(start) + " --> " + stamp(end) + "\n" + text
	}
	out := strings.Join(blocks, "\n\n")
	if len(out) > maxSubtitle {
		return ""
	}
	return out
}

func subtitleOffset(body string, pcm []byte) (int, bool) {
	// 800 signed 16-bit samples per 100 ms bin. Estimate the noise floor
	// separately for every video rather than assuming a recording level.
	n := len(pcm) / 1600
	if n < 300 {
		return 0, false
	}
	power := make([]float64, n)
	for i := range power {
		for j := i * 1600; j < (i+1)*1600; j += 2 {
			a := float64(int16(binary.LittleEndian.Uint16(pcm[j:])))
			power[i] += a * a / 800
		}
	}
	sorted := slices.Clone(power)
	slices.Sort(sorted)
	low, high := sorted[n/10], sorted[9*n/10]
	if high < 100 || high < low*4 {
		return 0, false
	}
	gate := max(low*2, high*.025)
	cues := make([]bool, n)
	count := 0
	for block := range strings.SplitSeq(body, "\n\n") {
		line, _, _ := strings.Cut(block, "\n")
		m := cueTiming.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		a, b := cueMillis(m[1])/100, min(n, (cueMillis(m[2])+99)/100)
		if a >= b {
			continue
		}
		count++
		for i := a; i < b; i++ {
			cues[i] = true
		}
	}
	if count < 8 {
		return 0, false
	}
	const radius = 100
	score := func(start, end, lag int) float64 {
		var shown, loud, both float64
		for i := start; i < end; i++ {
			if cues[i] {
				shown++
			}
			if power[i+lag] > gate {
				loud++
				if cues[i] {
					both++
				}
			}
		}
		total := float64(end - start)
		if min(shown, loud, total-shown, total-loud) < 20 {
			return -1
		}
		return (both*total - shown*loud) / math.Sqrt(shown*loud*(total-shown)*(total-loud))
	}
	scores := make([]float64, 2*radius+1)
	for i := range scores {
		scores[i] = score(radius, n-radius, i-radius)
	}
	best := slices.Max(scores)
	lag := slices.Index(scores, best) - radius
	if best < .55 {
		return 0, false
	}
	for i, v := range scores {
		if absBins(i-radius-lag) >= 10 && v > best-.08 {
			return 0, false
		}
	}
	if absBins(lag) <= 1 {
		return 0, true
	}
	if best-scores[radius] < .12 {
		return 0, false
	}
	for _, bounds := range [][2]int{{radius, n / 2}, {n / 2, n - radius}} {
		a, b := bounds[0], bounds[1]
		aligned := score(a, b, lag)
		if aligned < .4 || aligned < score(a, b, 0)+.05 {
			return 0, false
		}
		for shift := -radius; shift <= radius; shift++ {
			if absBins(shift-lag) >= 5 && score(a, b, shift) > aligned+.03 {
				return 0, false
			}
		}
	}
	return lag * 100, true
}

func absBins(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
