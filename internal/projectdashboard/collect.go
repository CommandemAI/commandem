package projectdashboard

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/activity"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/cache"
	"github.com/CommandemAI/commandem/internal/chatchecks"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/runhistory"
	"github.com/CommandemAI/commandem/internal/support"
)

const sourceByteLimit = 8 << 20

// livenessBudget is the overall deadline for all run-liveness (ps) checks in one read.
const livenessBudget = 3 * time.Second

// Paths is explicit so fixture collectors never consult the owner's store.
// InspectionPath intentionally avoids normal startup's support migration.
type Paths struct {
	Snapshot string
	Lanes    string
	Runs     string
	Receipts string
}

// approvalsDir is the support dir's approvals/ sibling of the snapshot file
// (every Paths member lives in one support dir); read, never pruned.
func (p Paths) approvalsDir() string {
	if p.Snapshot == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(p.Snapshot), "approvals")
}

func InspectionPaths() Paths {
	return Paths{Snapshot: support.InspectionPath("snapshot-cache.json"), Lanes: support.InspectionPath("chat_processes.json"), Runs: support.InspectionPath("agents.json"), Receipts: support.InspectionPath("receipts.jsonl")}
}
func readBounded(path string) ([]byte, Source) {
	if path == "" {
		return nil, unavailable("Storage path unavailable.")
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, Source{Status: "missing", Reason: "No saved observation exists."}
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > sourceByteLimit {
		return nil, Source{Status: "invalid", Reason: "Saved source is unreadable, non-regular, or exceeds the 8 MiB read bound."}
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, Source{Status: "invalid", Reason: "Saved source cannot be opened."}
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return nil, Source{Status: "invalid", Reason: "Opened source is not a regular file."}
	}
	data, err := io.ReadAll(io.LimitReader(f, sourceByteLimit+1))
	if err != nil || len(data) > sourceByteLimit {
		return nil, Source{Status: "invalid", Reason: "Saved source cannot be read within the 8 MiB bound."}
	}
	at := fi.ModTime().UTC()
	return data, Source{Status: "available", AsOf: &at, Reason: "Saved local observation; no live probe performed."}
}
func readJSON(path string, into any) Source {
	data, s := readBounded(path)
	if s.Status != "available" {
		return s
	}
	if !utf8.Valid(data) || len(bytes.TrimSpace(data)) == 0 || bytes.TrimSpace(data)[0] != '{' || json.Unmarshal(data, into) != nil {
		return Source{Status: "invalid", Reason: "Saved JSON source is invalid; original bytes were left untouched."}
	}
	return s
}

// Collect reads existing typed stored shapes; it never calls quarantine,
// reconciliation, provider quota RPC, queue/fleet fanout, health checks or fixes.
func Collect(ctx context.Context, cfg registry.ProjectConfig, paths Paths, now time.Time) Dashboard {
	in := Inputs{Identity: Identity{Name: cfg.Name, WorkingDir: cfg.WorkingDir}, Now: now}
	var cached cache.Entry
	in.SnapshotSource = readJSON(paths.Snapshot, &cached)
	if available(in.SnapshotSource) {
		if cached.SchemaVersion > cache.CurrentSchemaVersion {
			in.SnapshotSource = unavailable("Saved snapshot schema is newer than this reader.")
		} else {
			if !cached.Timestamp.IsZero() {
				at := cached.Timestamp.UTC()
				in.SnapshotSource.AsOf = &at
				if now.Sub(at) > 30*time.Second {
					in.SnapshotSource.Status = "stale"
				}
			}
			for _, p := range cached.Projects {
				if p.Name == cfg.Name && p.WorkingDir == cfg.WorkingDir {
					p := p
					in.Snapshot = &p
					break
				}
			}
		}
	}
	in.Lanes, _ = chatlanes.Read(paths.Lanes)
	in.LaneSource = Source{Status: in.Lanes.SourceStatus, Reason: "Stored lane ledger only; processes and delivery are unverified."}
	if fi, e := os.Stat(paths.Lanes); e == nil {
		at := fi.ModTime().UTC()
		in.LaneSource.AsOf = &at
	}
	// The store envelope is the documented agents.json v2 shape; record fields
	// reuse AgentRun, never the mutating/reconciling agents.LoadStore API.
	var stored struct {
		SchemaVersion int               `json:"schema_version"`
		Runs          []agents.AgentRun `json:"runs"`
	}
	in.RunSource = readJSON(paths.Runs, &stored)
	if available(in.RunSource) {
		if stored.SchemaVersion > 2 {
			in.RunSource = unavailable("Saved run schema is newer than this reader.")
		} else if len(stored.Runs) > 8192 {
			in.RunSource = unavailable("Saved run count exceeds 8192; no partial run projection returned.")
		} else {
			in.Runs = stored.Runs
		}
	}
	in.ApprovalSource = Source{Status: "unavailable", Reason: "Approvals directory unavailable."}
	if dir := paths.approvalsDir(); dir != "" {
		if entries, st, err := approvals.ListReadOnlyStats(dir); err != nil {
			in.ApprovalSource = Source{Status: "invalid", Reason: "Saved approvals cannot be read."}
		} else {
			in.Approvals = entries
			in.ApprovalSource = Source{Status: "available", Reason: "Pending approvals with a live owner; nothing pruned."}
			if st.Incomplete() {
				var why []string
				if st.Unreadable > 0 {
					why = append(why, fmt.Sprintf("%d file(s) unreadable", st.Unreadable))
				}
				if st.PSFailed > 0 {
					why = append(why, fmt.Sprintf("%d owner check(s) failed", st.PSFailed))
				}
				if st.CountCapped {
					why = append(why, "more files than the read bound")
				}
				in.ApprovalSource = Source{Status: "partial", Reason: strings.Join(why, ", ")}
			}
		}
	}
	// Read-only worker liveness (the verdict ReconcileStaleRuns would write), under ONE
	// overall deadline. Past it, or when ps itself fails, a run is counted as unverified
	// (Needs-you turns partial) instead of being guessed alive or gone.
	liveCtx, cancelLive := context.WithTimeout(ctx, livenessBudget)
	defer cancelLive()
	unverified := 0
	in.WorkerGone = func(r agents.AgentRun) bool {
		if !(r.PID > 0 && (r.Phase == agents.Planning || r.Phase == agents.Executing || r.Phase == agents.WaitingQuota)) {
			return false
		}
		if liveCtx.Err() != nil {
			unverified++
			return false
		}
		failed := false
		gone := agents.RunWorkerGone(r, agents.PIDAlive, func(pid int) string {
			st := agents.ProcLstartCtx(liveCtx, pid)
			if st == "" && liveCtx.Err() != nil {
				failed = true
			}
			return st
		})
		if failed {
			unverified++
			return false
		}
		return gone
	}
	in.WorkerUnverified = func() int { return unverified }
	// Verified alive: same probes as WorkerGone, but true only when every probe
	// completed and agreed. Anything undecided is false (shown as unknown).
	in.WorkerAlive = func(r agents.AgentRun) bool {
		if r.PID <= 0 || r.ProcStarted == "" || liveCtx.Err() != nil {
			return false
		}
		if !agents.PIDAlive(r.PID) {
			return false
		}
		st := agents.ProcLstartCtx(liveCtx, r.PID)
		return st != "" && st == r.ProcStarted
	}
	// Trust an app lifecycle observation only when the recorded live owner and
	// proxy generations match, and the OS still reports that parent-child
	// relationship. A different viewing app must not rebind another app's lane.
	// No transcript or hot chat state is read; this adds no delivery authority.
	births := map[int]string{}
	birth := func(pid int) string {
		if value, ok := births[pid]; ok {
			return value
		}
		value := agents.ProcLstartCtx(liveCtx, pid)
		births[pid] = value
		return value
	}
	in.LaneOwned = func(l chatlanes.Entry) bool {
		if liveCtx.Err() != nil || l.OwnerPID == nil || *l.OwnerPID <= 0 ||
			l.OwnerLstart == nil || *l.OwnerLstart == "" || l.PID == nil || *l.PID <= 0 ||
			l.Lstart == nil || *l.Lstart == "" {
			return false
		}
		owner, pid := int(*l.OwnerPID), int(*l.PID)
		if !agents.PIDAlive(owner) || !agents.PIDAlive(pid) {
			return false
		}
		if birth(owner) != *l.OwnerLstart || birth(pid) != *l.Lstart {
			return false
		}
		out, err := exec.CommandContext(liveCtx, "ps", "-p", strconv.Itoa(pid), "-o", "ppid=").Output()
		parent, parseErr := strconv.Atoi(strings.TrimSpace(string(out)))
		return err == nil && parseErr == nil && parent == owner && liveCtx.Err() == nil
	}
	data, s := readBounded(paths.Receipts)
	in.ReceiptSource = s
	if available(s) {
		valid := true
		lines := bytes.Split(bytes.TrimSpace(data), []byte{'\n'})
		if len(lines) > 8192 {
			valid = false
		}
		if len(data) == 0 {
			lines = nil
		}
		for _, line := range lines {
			var r agents.Receipt
			if len(line) > 256<<10 || json.Unmarshal(line, &r) != nil {
				valid = false
				break
			}
			in.Receipts = append(in.Receipts, r)
		}
		if !valid {
			in.Receipts = nil
			in.ReceiptSource = Source{Status: "invalid", Reason: "Receipt source exceeds record bounds or contains invalid JSON; no partial receipt projection returned."}
		}
	}
	// Archived segments (written when history rolls over) are read-only,
	// bounded and corrupt-tolerant; a bad one is skipped with a note.
	if live := paths.Receipts; live != "" && in.ReceiptSource.Status != "invalid" {
		older, rep := runhistory.Read[agents.Receipt](runhistory.ReceiptPaths(live)[1:], runhistory.Bounds{MaxRecords: 4096})
		merged := make([]agents.Receipt, 0, len(older)+len(in.Receipts))
		for i := len(older) - 1; i >= 0; i-- {
			merged = append(merged, older[i])
		}
		in.Receipts = append(merged, in.Receipts...)
		if n := rep.Note(); n != "" {
			in.ReceiptSource.Reason = strings.TrimSpace(in.ReceiptSource.Reason + " Archive note: " + n + ".")
		}
	}
	// Reuse the canonical read-only manifest decoder and task state vocabulary.
	// The ordinary loader has no writes; admission rejects absent/special/large
	// sources first. It is not a descriptor-bound filesystem race guarantee.
	manifest := registry.ManifestPath(cfg.WorkingDir)
	_, in.MissionSource = readBounded(manifest)
	if available(in.MissionSource) {
		m, err := registry.LoadManifest(cfg.WorkingDir)
		if err != nil {
			in.MissionSource = Source{Status: "invalid", Reason: "Project manifest cannot be decoded."}
		} else {
			in.Missions = m.Missions
		}
	}
	// GatherProject is already exact-project, byte/record bounded and performs
	// local Git reads only. Its legacy support.Path call must not migrate state
	// on this read-only route: refuse that collector when inspection selected
	// the retired polaris directory rather than the canonical/explicit root.
	in.NewsSource = unavailable("Activity source unavailable without a support migration; no migration performed.")
	supportRoot := support.InspectionPath()
	if filepath.Base(supportRoot) != "polaris" && supportRoot != "" {
		newsCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		events, err := activity.GatherProject(newsCtx, cfg, 50)
		if err != nil {
			in.NewsSource = unavailable("Exact-project activity read failed or exceeded its bounded collection; no partial news returned.")
		} else {
			in.News = events
			in.NewsSource = Source{Status: "available", Reason: "Exact-project bounded retained activity; no lifetime total or unread acknowledgement."}
			if len(events) > 0 {
				at := events[0].TS
				in.NewsSource.AsOf = &at
			}
		}
	}
	if paths.Snapshot != "" {
		history := chatchecks.Store{Root: filepath.Join(filepath.Dir(paths.Snapshot), "chat-checks")}
		summary, _ := history.Summary(cfg.Name, cfg.WorkingDir)
		in.ChatChecks = &summary
	}
	return Build(in)
}
