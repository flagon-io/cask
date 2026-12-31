package processing

import (
	"math"
	"strconv"
	"strings"
)

// Progress is in media time. Duration may be absent on streamed inputs.
type Progress struct {
	Disc, Discs int
	Seconds     float64
	Duration    float64
	Speed       float64
}

// FFmpeg writes key=value records in arbitrary chunks. Never retain raw
// stderr, unbounded lines, file paths or metadata.
type progressWriter struct {
	line   [128]byte
	n      int
	value  Progress
	report func(Progress)
}

func (p *progressWriter) Write(data []byte) (int, error) {
	for _, c := range data {
		if c != '\n' {
			if p.n < len(p.line) {
				p.line[p.n] = c
				p.n++
			}
			continue
		}
		if p.n < len(p.line) {
			key, value, _ := strings.Cut(strings.TrimSpace(string(p.line[:p.n])), "=")
			switch key {
			case "out_time_us":
				if n, err := strconv.ParseInt(value, 10, 64); err == nil && n >= 0 {
					p.value.Seconds = float64(n) / 1e6
				}
			case "speed":
				p.value.Speed = positiveNumber(strings.TrimSuffix(value, "x"))
			case "progress":
				if value == "continue" || value == "end" {
					p.report(p.value)
				}
			}
		}
		p.n = 0
	}
	return len(data), nil
}

func positiveNumber(raw string) float64 {
	n, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || n <= 0 || math.IsNaN(n) || math.IsInf(n, 0) {
		return 0
	}
	return n
}
