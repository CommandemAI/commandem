package buildslot

import (
	"bufio"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
)

// Wait log. Trigger: 2026-11-25, capacity decisions had no data (nobody could
// say how long jobs waited or ran). Every `slot run` that took a slot appends
// one record when its command ends. A wrapper killed outright writes nothing
// (the kernel still frees the slot), so the log undercounts those, never
// invents. Append-only, capped to the newest lines.

const runLogCap = 20000

// Record is one runs.jsonl line (v 1, additive).
type Record struct {
	V           int       `json:"v"`
	Label       string    `json:"label"`
	Lane        string    `json:"lane"` // "general" or "fast"
	Slot        int       `json:"slot"` // 1-based
	Slots       int       `json:"slots"`
	Priority    Priority  `json:"priority"`
	Mechanism   string    `json:"mechanism,omitempty"` // how priority was applied: "nice10"; empty when none
	QueuedAt    time.Time `json:"queued_at"`
	StartedAt   time.Time `json:"started_at"`
	FinishedAt  time.Time `json:"finished_at"`
	WaitSeconds float64   `json:"wait_seconds"`
	RunSeconds  float64   `json:"run_seconds"`
	ExitCode    int       `json:"exit_code"`
	LoadQueue   float64   `json:"load_queue"`
	LoadStart   float64   `json:"load_start"`
	// CWD and Command say where and what ran, so a "done" claim can be
	// checked against the test runs of its own worktree. Additive; older
	// lines have neither and never count as a receipt.
	CWD     string `json:"cwd,omitempty"`
	Command string `json:"command,omitempty"`
	// Load hold (additive): why a job waited and how it was admitted.
	HoldReason    string  `json:"hold_reason,omitempty"`  // "load"
	HoldOutcome   string  `json:"hold_outcome,omitempty"` // "load dropped", "sole job", "starvation guard"
	HoldLoad      float64 `json:"hold_load,omitempty"`
	HoldThreshold float64 `json:"hold_threshold,omitempty"`
	HoldRunning   int     `json:"hold_running,omitempty"`
	// SlotDirFallback is why the receipt lives in the account default support
	// dir instead of the caller's configured one (temp, worktree or relative).
	SlotDirFallback string   `json:"slot_dir_fallback,omitempty"`
	Argv            []string `json:"argv,omitempty"` // split Go suite steps need the complete package list
}

func runLogPath() string { return filepath.Join(Dir(), "runs.jsonl") }

// AppendRecord writes one record.
func AppendRecord(r Record) error {
	r.V = 1
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		return err
	}
	return store.AppendLineCapped(runLogPath(), b, 0o644, runLogCap)
}

// ReadRecords returns records that finished at or after since (zero: all).
// Unparseable lines are skipped.
func ReadRecords(since time.Time) []Record {
	f, err := os.Open(runLogPath())
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []Record
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var r Record
		if json.Unmarshal(sc.Bytes(), &r) != nil || r.V < 1 {
			continue
		}
		if !since.IsZero() && r.FinishedAt.Before(since) {
			continue
		}
		out = append(out, r)
	}
	return out
}

// Group is the percentile summary of one label or priority.
type Group struct {
	Name    string  `json:"name"`
	Count   int     `json:"count"`
	WaitP50 float64 `json:"wait_p50"`
	WaitP95 float64 `json:"wait_p95"`
	RunP50  float64 `json:"run_p50"`
	RunP95  float64 `json:"run_p95"`
}

// Stats is the summary `slot stats` prints.
type Stats struct {
	Count      int     `json:"count"`
	Overall    Group   `json:"overall"`
	ByLabel    []Group `json:"by_label"`
	ByPriority []Group `json:"by_priority"`
}

// Percentile is nearest-rank over unsorted values; 0 for none.
func Percentile(vals []float64, p float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	s := append([]float64(nil), vals...)
	sort.Float64s(s)
	k := int(math.Ceil(p/100*float64(len(s)))) - 1
	if k < 0 {
		k = 0
	}
	if k >= len(s) {
		k = len(s) - 1
	}
	return s[k]
}

func summarize(name string, rs []Record) Group {
	var w, r []float64
	for _, x := range rs {
		w = append(w, x.WaitSeconds)
		r = append(r, x.RunSeconds)
	}
	return Group{Name: name, Count: len(rs), WaitP50: Percentile(w, 50), WaitP95: Percentile(w, 95),
		RunP50: Percentile(r, 50), RunP95: Percentile(r, 95)}
}

// Summarize groups records by label and by priority class.
func Summarize(recs []Record) Stats {
	byL := map[string][]Record{}
	byP := map[string][]Record{}
	for _, r := range recs {
		l := r.Label
		if l == "" {
			l = "-"
		}
		byL[l] = append(byL[l], r)
		byP[string(r.Priority)] = append(byP[string(r.Priority)], r)
	}
	st := Stats{Count: len(recs), Overall: summarize("all", recs), ByLabel: []Group{}, ByPriority: []Group{}}
	for k, v := range byL {
		st.ByLabel = append(st.ByLabel, summarize(k, v))
	}
	for k, v := range byP {
		st.ByPriority = append(st.ByPriority, summarize(k, v))
	}
	sort.Slice(st.ByLabel, func(i, j int) bool { return st.ByLabel[i].Name < st.ByLabel[j].Name })
	sort.Slice(st.ByPriority, func(i, j int) bool { return st.ByPriority[i].Name < st.ByPriority[j].Name })
	return st
}
