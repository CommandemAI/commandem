// Package linkcoverage measures how many finished-run receipts are linked to
// a run id, a Mission choice, a base project and a binary stamp (architecture
// stage 1, "Links"). It is a read-only instrument: it never writes, never
// spends, and never changes an exit code.
//
// It decodes receipts through agents.Receipt, the typed reader that now owns the
// additive link fields (receipt_id, mission_id, ...). Absent means UNKNOWN,
// which this instrument counts as unlinked after the epoch.
package linkcoverage

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

// Reason codes, in the order they are reported per row.
const (
	ReasonNoReceiptID     = "no_receipt_id"
	ReasonNoRun           = "no_run"
	ReasonNoMissionChoice = "no_mission_choice"
	ReasonNoBaseProject   = "no_base_project"
	ReasonNoBinaryStamp   = "no_binary_stamp"
)

// MaxRows caps each listed row set in the JSON/text output.
const MaxRows = 50

// NotRecorded names the surfaces that write no receipt yet, so a reader does
// not mistake their absence for coverage.
var NotRecorded = []string{
	"chat turns",
	"ask/approve <project>",
	"one-shot nudge",
	"managed session ends",
}

// Receipt is the subset of a receipt row the instrument reads.
type Receipt struct {
	ReceiptID    string    `json:"receipt_id"`
	RunID        string    `json:"run_id"`
	RunOrphan    bool      `json:"run_orphan"`
	MissionID    string    `json:"mission_id"`
	MissionRef   string    `json:"mission_ref"` // legacy "<project>@m-id"; all-time line only
	MissionBasis string    `json:"mission_basis"`
	BaseProject  string    `json:"base_project"`
	BinaryVer    string    `json:"binary_version"`
	Privacy      string    `json:"privacy"`
	StartCommit  string    `json:"start_commit"`
	ParentRunID  string    `json:"parent_run_id"`
	Worktree     string    `json:"worktree"`
	Project      string    `json:"project"`
	Kind         string    `json:"kind"`
	FinishedAt   time.Time `json:"finished_at"`
}

// Run is the subset of a run record the instrument reads.
type Run struct {
	RunID   string
	Project string
	Kind    string
	Phase   string
	EndedAt time.Time
	// Link fields as stored on the run, to detect an older binary's
	// read-modify-write having stripped them.
	Privacy, StartCommit, ParentRunID, Worktree string
}

// Stripped names a run record that lacks a link field its own receipt carries.
type Stripped struct {
	RunID  string   `json:"run_id"`
	Fields []string `json:"fields"`
}

// UnlinkedRow names one receipt that failed the link test and why.
type UnlinkedRow struct {
	ReceiptID  string    `json:"receipt_id"`
	RunID      string    `json:"run_id"`
	Project    string    `json:"project"`
	Kind       string    `json:"kind"`
	FinishedAt time.Time `json:"finished_at"`
	Reasons    []string  `json:"reasons"`
}

// RunWithoutReceipt is a finished run no receipt points at.
type RunWithoutReceipt struct {
	RunID   string `json:"run_id"`
	Project string `json:"project"`
	Kind    string `json:"kind"`
	Phase   string `json:"phase"`
}

// AllTime counts every receipt regardless of epoch.
type AllTime struct {
	Total   int `json:"total"`
	Run     int `json:"run"`
	Mission int `json:"mission"`
}

// Report is the `links` object of `doctor --links --json`.
type Report struct {
	// Epoch is the finished_at of the earliest receipt carrying a receipt_id;
	// nil when no link-aware receipt exists yet.
	Epoch        *time.Time `json:"epoch"`
	Total        int        `json:"total"`
	Linked       int        `json:"linked"`
	Mission      int        `json:"mission"`
	DeclaredNone int        `json:"declared_none"`
	Unlinked     int        `json:"unlinked"`
	Percent      int        `json:"percent"`
	AllTime      AllTime    `json:"all_time"`

	RunsWithoutReceipt          []RunWithoutReceipt `json:"runs_without_receipt"`
	RunsWithoutReceiptCount     int                 `json:"runs_without_receipt_count"`
	RunsWithoutReceiptByPhase   map[string]int      `json:"runs_without_receipt_by_phase"`
	UnlinkedRows                []UnlinkedRow       `json:"unlinked_rows"`
	UnlinkedTruncated           int                 `json:"unlinked_truncated"`
	RunsWithoutReceiptTruncated int                 `json:"runs_without_receipt_truncated"`
	ReasonCounts                map[string]int      `json:"reason_counts"`
	// PrivacyCounts, WithStartCommit, WithParentRun and OnLane count the
	// receipts since the epoch that carry each field.
	PrivacyCounts   map[string]int `json:"privacy_counts"`
	WithStartCommit int            `json:"with_start_commit"`
	WithParentRun   int            `json:"with_parent_run"`
	OnLane          int            `json:"on_lane"`
	// Stripped lists runs whose record lacks a field their receipt has.
	Stripped      []Stripped `json:"stripped"`
	StrippedCount int        `json:"stripped_count"`
	NotRecorded   []string   `json:"not_recorded"`
	// SkippedLines counts receipt lines that could not be decoded (torn or
	// corrupt). Missing history is reported, never read as success.
	SkippedLines int `json:"skipped_lines"`
}

// Reasons returns the failing checks for one receipt, in report order.
func Reasons(r Receipt) []string {
	var out []string
	if r.ReceiptID == "" {
		out = append(out, ReasonNoReceiptID)
	}
	if r.RunID == "" || r.RunOrphan {
		out = append(out, ReasonNoRun)
	}
	if r.MissionID == "" && r.MissionBasis != "none" {
		out = append(out, ReasonNoMissionChoice)
	}
	if r.BaseProject == "" {
		out = append(out, ReasonNoBaseProject)
	}
	if r.BinaryVer == "" {
		out = append(out, ReasonNoBinaryStamp)
	}
	return out
}

// Compute builds the report. Pure: no I/O.
func Compute(receipts []Receipt, runs []Run) Report {
	rep := Report{
		RunsWithoutReceipt:        []RunWithoutReceipt{},
		RunsWithoutReceiptByPhase: map[string]int{},
		UnlinkedRows:              []UnlinkedRow{},
		ReasonCounts:              map[string]int{},
		PrivacyCounts:             map[string]int{},
		Stripped:                  []Stripped{},
		NotRecorded:               NotRecorded,
	}
	rs := append([]Receipt(nil), receipts...)
	sort.SliceStable(rs, func(i, j int) bool { return rs[i].FinishedAt.Before(rs[j].FinishedAt) })

	// Epoch: earliest receipt that has a receipt_id.
	for _, r := range rs {
		if r.ReceiptID != "" {
			t := r.FinishedAt
			rep.Epoch = &t
			break
		}
	}

	have := map[string]bool{}
	for _, r := range rs {
		rep.AllTime.Total++
		if r.RunID != "" && !r.RunOrphan {
			rep.AllTime.Run++
			have[r.RunID] = true
		}
		// An id alone is not a Mission link: "none" is a choice, not a link.
		if r.MissionID != "" || r.MissionRef != "" {
			rep.AllTime.Mission++
		}
		if rep.Epoch == nil || r.FinishedAt.Before(*rep.Epoch) {
			continue
		}
		rep.Total++
		p := r.Privacy
		if p == "" {
			p = "unknown"
		}
		rep.PrivacyCounts[p]++
		if r.StartCommit != "" {
			rep.WithStartCommit++
		}
		if r.ParentRunID != "" {
			rep.WithParentRun++
		}
		if r.Worktree != "" {
			rep.OnLane++
		}
		reasons := Reasons(r)
		if len(reasons) == 0 {
			rep.Linked++
			if r.MissionID != "" {
				rep.Mission++
			} else {
				rep.DeclaredNone++
			}
			continue
		}
		rep.Unlinked++
		for _, c := range reasons {
			rep.ReasonCounts[c]++
		}
		if len(rep.UnlinkedRows) < MaxRows {
			rep.UnlinkedRows = append(rep.UnlinkedRows, UnlinkedRow{
				ReceiptID: r.ReceiptID, RunID: r.RunID, Project: r.Project,
				Kind: r.Kind, FinishedAt: r.FinishedAt, Reasons: reasons,
			})
		} else {
			rep.UnlinkedTruncated++
		}
	}
	if rep.Total > 0 {
		rep.Percent = rep.Linked * 100 / rep.Total
	}

	// Stripping: a field on the receipt that its run record no longer has.
	runByID := map[string]Run{}
	for _, run := range runs {
		runByID[run.RunID] = run
	}
	for _, r := range rs {
		if rep.Epoch == nil || r.FinishedAt.Before(*rep.Epoch) || r.RunID == "" || r.RunOrphan {
			continue
		}
		run, ok := runByID[r.RunID]
		if !ok {
			continue
		}
		var lost []string
		if r.Privacy != "" && r.Privacy != "unknown" && run.Privacy == "" {
			lost = append(lost, "privacy")
		}
		if r.StartCommit != "" && run.StartCommit == "" {
			lost = append(lost, "start_commit")
		}
		if r.ParentRunID != "" && run.ParentRunID == "" {
			lost = append(lost, "parent_run_id")
		}
		if r.Worktree != "" && run.Worktree == "" {
			lost = append(lost, "worktree")
		}
		if len(lost) > 0 {
			rep.StrippedCount++
			if len(rep.Stripped) < MaxRows {
				rep.Stripped = append(rep.Stripped, Stripped{RunID: r.RunID, Fields: lost})
			}
		}
	}

	seen := map[string]bool{}
	for _, run := range runs {
		switch run.Phase {
		case "done", "failed", "killed":
		default:
			continue
		}
		if run.RunID == "" || have[run.RunID] || seen[run.RunID] {
			continue
		}
		// With an epoch, only runs that finished after it are comparable.
		if rep.Epoch != nil && (run.EndedAt.IsZero() || run.EndedAt.Before(*rep.Epoch)) {
			continue
		}
		seen[run.RunID] = true
		rep.RunsWithoutReceiptCount++
		rep.RunsWithoutReceiptByPhase[run.Phase]++
		if len(rep.RunsWithoutReceipt) < MaxRows {
			rep.RunsWithoutReceipt = append(rep.RunsWithoutReceipt, RunWithoutReceipt{
				RunID: run.RunID, Project: run.Project, Kind: run.Kind, Phase: run.Phase,
			})
		} else {
			rep.RunsWithoutReceiptTruncated++
		}
	}
	return rep
}

func fromAgents(a agents.Receipt) Receipt {
	return Receipt{
		ReceiptID: a.ReceiptID, RunID: a.RunID, RunOrphan: a.RunOrphan,
		MissionID: a.MissionID, MissionRef: a.MissionRef, MissionBasis: a.MissionBasis,
		BaseProject: a.BaseProject, BinaryVer: a.BinaryVersion,
		Privacy: a.Privacy, StartCommit: a.StartCommit, ParentRunID: a.ParentRunID, Worktree: a.Worktree,
		Project: a.Project, Kind: a.Kind, FinishedAt: a.FinishedAt,
	}
}

// LoadReceipts reads receipts.jsonl and its archive segments under dir
// (oldest segment first), decoding each line by key. Missing files are empty;
// undecodable lines are counted, not fatal. Read-only, takes no lock.
func LoadReceipts(dir string) ([]Receipt, int, error) {
	active := filepath.Join(dir, "receipts.jsonl")
	paths, err := filepath.Glob(active + ".archive-*")
	if err != nil {
		return nil, 0, err
	}
	sort.Strings(paths)
	paths = append(paths, active)
	var out []Receipt
	skipped := 0
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return out, skipped, err
		}
		for _, line := range bytes.Split(data, []byte("\n")) {
			if len(bytes.TrimSpace(line)) == 0 {
				continue
			}
			// The TYPED reader: agents.Receipt owns these keys, so renaming one
			// there breaks this decode (and TestInstrumentKeysExistOnTheTypedReceipt)
			// instead of silently reading as "unlinked".
			var ar agents.Receipt
			if json.Unmarshal(line, &ar) != nil {
				skipped++
				continue
			}
			out = append(out, fromAgents(ar))
		}
	}
	return out, skipped, nil
}

// Line renders the one-line plain-doctor signal.
func (r Report) Line() string {
	if r.Epoch == nil {
		return "links: no link-aware receipts yet; all time: run " + itoa(r.AllTime.Run) + " of " + itoa(r.AllTime.Total) +
			", Mission " + itoa(r.AllTime.Mission) + " of " + itoa(r.AllTime.Total) + "."
	}
	return "links: " + itoa(r.Linked) + " of " + itoa(r.Total) + " receipts since " + r.Epoch.Format("2006-01-02") +
		" are linked (" + itoa(r.Percent) + "%)."
}

// Text renders the full human report.
func (r Report) Text() string {
	var b strings.Builder
	b.WriteString(r.Line() + "\n")
	if r.Epoch != nil {
		b.WriteString("       Mission " + itoa(r.Mission) + ", no Mission by choice " + itoa(r.DeclaredNone) +
			", not linked " + itoa(r.Unlinked) + ". All time: run " + itoa(r.AllTime.Run) + " of " + itoa(r.AllTime.Total) +
			", Mission " + itoa(r.AllTime.Mission) + " of " + itoa(r.AllTime.Total) + ".\n")
	}
	if r.Epoch != nil {
		var pc []string
		for _, k := range []string{"standard", "incognito", "strict", "unknown"} {
			if n := r.PrivacyCounts[k]; n > 0 {
				pc = append(pc, k+" "+itoa(n))
			}
		}
		b.WriteString("       privacy: " + strings.Join(pc, ", ") + "; start_commit " + itoa(r.WithStartCommit) +
			", parent_run " + itoa(r.WithParentRun) + ", on a lane " + itoa(r.OnLane) + ".\n")
		if r.StrippedCount > 0 {
			b.WriteString("       " + itoa(r.StrippedCount) + " run record(s) stripped of a link field their receipt has (an older binary rewrote them).\n")
		}
	}
	if r.RunsWithoutReceiptCount > 0 {
		var ph []string
		for _, k := range []string{"done", "failed", "killed"} {
			if n := r.RunsWithoutReceiptByPhase[k]; n > 0 {
				ph = append(ph, k+" "+itoa(n))
			}
		}
		b.WriteString("       " + itoa(r.RunsWithoutReceiptCount) + " finished run(s) with no receipt (" + strings.Join(ph, ", ") + ").\n")
	}
	if r.SkippedLines > 0 {
		b.WriteString("       " + itoa(r.SkippedLines) + " receipt line(s) could not be read.\n")
	}
	b.WriteString("       not recorded yet: " + strings.Join(r.NotRecorded, ", ") + ".\n")
	return b.String()
}

// Detail renders Text plus every listed unlinked row.
func (r Report) Detail() string {
	var b strings.Builder
	b.WriteString(r.Text())
	if len(r.ReasonCounts) > 0 {
		keys := make([]string, 0, len(r.ReasonCounts))
		for k := range r.ReasonCounts {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			if r.ReasonCounts[keys[i]] != r.ReasonCounts[keys[j]] {
				return r.ReasonCounts[keys[i]] > r.ReasonCounts[keys[j]]
			}
			return keys[i] < keys[j]
		})
		b.WriteString("\nreasons:\n")
		for _, k := range keys {
			b.WriteString("  " + k + "  " + itoa(r.ReasonCounts[k]) + "\n")
		}
	}
	if len(r.UnlinkedRows) > 0 {
		b.WriteString("\nunlinked receipts (finished_at  project  kind  run_id  reasons):\n")
		for _, u := range r.UnlinkedRows {
			id := u.RunID
			if id == "" {
				id = "-"
			}
			b.WriteString("  " + u.FinishedAt.Format("2006-01-02T15:04:05Z") + "  " + u.Project + "  " + u.Kind + "  " + id +
				"  " + strings.Join(u.Reasons, ",") + "\n")
		}
		if r.UnlinkedTruncated > 0 {
			b.WriteString("  ... " + itoa(r.UnlinkedTruncated) + " more not shown\n")
		}
	}
	if len(r.RunsWithoutReceipt) > 0 {
		b.WriteString("\nfinished runs with no receipt (run_id  project  kind  phase):\n")
		for _, u := range r.RunsWithoutReceipt {
			k := u.Kind
			if k == "" {
				k = "-"
			}
			b.WriteString("  " + u.RunID + "  " + u.Project + "  " + k + "  " + u.Phase + "\n")
		}
		if r.RunsWithoutReceiptTruncated > 0 {
			b.WriteString("  ... " + itoa(r.RunsWithoutReceiptTruncated) + " more not shown\n")
		}
	}
	return b.String()
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
