// Package diag holds the app-lag and app-memory instruments: a reader and trend
// detector for the memory log the app writes, and a lag capture (process sample
// plus CPU snapshot). Instruments only; nothing here fixes what it finds.
package diag

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
)

// Sample is one line of <support>/diagnostics/memory.jsonl, written by the app
// every five minutes. Field names are the wire contract with the Swift writer.
type Sample struct {
	TS             string  `json:"ts"`
	UptimeSec      float64 `json:"uptime_sec"`
	ResidentBytes  int64   `json:"resident_bytes"`
	FootprintBytes int64   `json:"footprint_bytes"`
}

// Options tunes the sustained-rise rule. Zero values take the defaults.
type Options struct {
	MinSamples   int     // fewer samples than this never flags (default 12, one hour)
	MinRiseBytes int64   // median(last third) - median(first third) (default 64 MiB)
	MinSlopeHour float64 // Theil-Sen slope in bytes per hour (default 32 MiB/h)
	MinUpFrac    float64 // share of steps that rose, ties dropped (default 0.6)
}

// Trend is the verdict over the footprint series.
type Trend struct {
	Samples       int     `json:"samples"`
	Rising        bool    `json:"rising"`
	RiseBytes     int64   `json:"rise_bytes"`
	SlopePerHour  float64 `json:"slope_bytes_per_hour"`
	UpFraction    float64 `json:"up_fraction"`
	FirstTS       string  `json:"first_ts"`
	LastTS        string  `json:"last_ts"`
	LastFootprint int64   `json:"last_footprint_bytes"`
	Reason        string  `json:"reason"`
}

// ReadSamples reads the memory log. A missing file is no samples, not an error;
// a corrupt line is skipped so one torn write never hides the rest.
func ReadSamples(path string) ([]Sample, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Sample
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		var s Sample
		if json.Unmarshal(sc.Bytes(), &s) == nil && s.TS != "" {
			out = append(out, s)
		}
	}
	return out, sc.Err()
}

func median(v []int64) int64 {
	c := append([]int64(nil), v...)
	sort.Slice(c, func(i, j int) bool { return c[i] < c[j] })
	return c[len(c)/2]
}

// Analyze applies the sustained-rise rule documented in docs/verb-index.md
// (diag memory). All three must hold: the last-third median exceeds the
// first-third median by MinRiseBytes, the Theil-Sen slope (median of all
// pairwise slopes, robust to spikes) reaches MinSlopeHour, and at least
// MinUpFrac of the non-flat steps rose. Samples are taken as evenly spaced
// by index; the hourly scale uses the timestamps' mean spacing via UptimeSec.
func Analyze(samples []Sample, o Options) Trend {
	if o.MinSamples <= 0 {
		o.MinSamples = 12
	}
	if o.MinRiseBytes <= 0 {
		o.MinRiseBytes = 64 << 20
	}
	if o.MinSlopeHour <= 0 {
		o.MinSlopeHour = 32 << 20
	}
	if o.MinUpFrac <= 0 {
		o.MinUpFrac = 0.6
	}
	tr := Trend{Samples: len(samples)}
	if len(samples) == 0 {
		tr.Reason = "no samples"
		return tr
	}
	tr.FirstTS, tr.LastTS = samples[0].TS, samples[len(samples)-1].TS
	v := make([]int64, len(samples))
	for i, s := range samples {
		v[i] = s.FootprintBytes
		if v[i] == 0 {
			v[i] = s.ResidentBytes
		}
	}
	tr.LastFootprint = v[len(v)-1]
	if len(v) < o.MinSamples {
		tr.Reason = fmt.Sprintf("only %d samples; need %d (about %d minutes) before judging", len(v), o.MinSamples, o.MinSamples*5)
		return tr
	}
	third := len(v) / 3
	tr.RiseBytes = median(v[len(v)-third:]) - median(v[:third])

	// Hours between first and last sample, from uptime when present.
	hours := (samples[len(samples)-1].UptimeSec - samples[0].UptimeSec) / 3600
	if hours <= 0 {
		hours = float64(len(v)-1) * 5.0 / 60
	}
	perStep := hours / float64(len(v)-1)
	var slopes []float64
	for i := 0; i < len(v); i++ {
		for j := i + 1; j < len(v); j++ {
			slopes = append(slopes, float64(v[j]-v[i])/(float64(j-i)*perStep))
		}
	}
	sort.Float64s(slopes)
	tr.SlopePerHour = slopes[len(slopes)/2]

	up, down := 0, 0
	for i := 1; i < len(v); i++ {
		switch {
		case v[i] > v[i-1]:
			up++
		case v[i] < v[i-1]:
			down++
		}
	}
	if up+down > 0 {
		tr.UpFraction = float64(up) / float64(up+down)
	}
	tr.Rising = tr.RiseBytes >= o.MinRiseBytes && tr.SlopePerHour >= o.MinSlopeHour && tr.UpFraction >= o.MinUpFrac
	if tr.Rising {
		tr.Reason = fmt.Sprintf("sustained rise: %+d MiB across the window, %+.0f MiB/h, %.0f%% of steps up", tr.RiseBytes>>20, tr.SlopePerHour/(1<<20), tr.UpFraction*100)
	} else {
		tr.Reason = "no sustained rise (needs rise >= 64 MiB, slope >= 32 MiB/h and >= 60% of steps up)"
	}
	return tr
}
