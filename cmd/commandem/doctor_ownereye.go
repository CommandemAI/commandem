package main

// `commandem doctor --owner-eye` is Mission 801's audit surface: three
// checks that catch what the owner would otherwise have to notice by hand
// (notification volume, truthful failure presentation, and render
// sentinels like a leaked zero-time or a mismatched count) over REAL local
// state. It is read-only end to end -- it never writes a file and never
// spends a model call -- and it is layered the same way doctor/health
// already are: the scoring logic lives in internal/ownereye (pure,
// fixture-tested, no I/O); this file is the thin, impure gathering layer
// that reads real board/inbox/activity/status/queue/roadmap state and real
// session transcripts, then hands plain data to the scorers.
//
// `commandem health` surfaces a cheap SUBSET of the same audit (the
// notification-budget check only, built from in-process data with no
// subprocess fan-out) as an additive `owner_eye` signal, so a routine
// health run gets a taste of this without paying for the full sweep (which
// shells five --json verbs plus scans real session transcripts). The full
// picture is always `commandem doctor --owner-eye`.
//
// See docs/owners-eye.md for the checks' design, scope, and the known
// cross-lane RED/GREEN dependency (zero-time fields are also being fixed
// at the source by a parallel lane; this audit must see that bug today and
// see it fixed once that lands).

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/board"
	"github.com/CommandemAI/commandem/internal/notifications"
	"github.com/CommandemAI/commandem/internal/ownereye"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sources/claude"
)

// Bounds for the transcript sample: representative, not exhaustive. Real
// local state across every registered project would mean thousands of
// file opens for one audit invocation; this samples the most recently
// active slice instead.
//
// ownerEyeSelfExecTimeout is generous (measured, not guessed): on a
// fleet-wide registry under real concurrent load, `commandem status --json`
// alone fans out git/gh/claude across every registered project and was
// observed taking ~28-39s even for the cheaper roadmap/status surfaces
// (2026-10-14, ~260 registered projects, several parallel agent lanes
// active). The five surfaces are gathered CONCURRENTLY (see
// gatherOwnerEyeSurfaces) so the real wall-clock cost is close to the
// slowest one, not their sum.
const (
	ownerEyeMaxProjectsScanned    = 15
	ownerEyeMaxSessionsPerProject = 2
	ownerEyeMaxToolFailureSamples = 2000
	ownerEyeSelfExecTimeout       = 60 * time.Second
)

// cmdDoctorOwnerEye runs the full owner's-eye audit against real local
// state and prints/returns it. Exit code mirrors the rest of doctor: 1 if
// anything failed, 0 if every check passed.
func cmdDoctorOwnerEye(asJSON bool) int {
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: load registry: %v\n", err)
		return 1
	}

	surfaces, gatherErrs := gatherOwnerEyeSurfaces(ctx)
	events := gatherOwnerEyeNotificationEvents(surfaces)
	claims := gatherOwnerEyeCountClaims(surfaces)
	samples := gatherToolFailureSamples(configs, ownerEyeMaxProjectsScanned, ownerEyeMaxSessionsPerProject, ownerEyeMaxToolFailureSamples)

	budget := ownerEyeNotificationBudget(events, surfaces, time.Now())
	truthful := ownereye.ScoreTruthfulStatus(samples, ownerEyeSurfaceDisclosures())
	sentinels := ownerEyeRenderSentinels(surfaceJSONList(surfaces), claims, gatherErrs)

	report := ownereye.BuildReport(time.Now(), budget, truthful, sentinels)

	if asJSON {
		out, _ := json.MarshalIndent(report, "", "  ")
		fmt.Println(string(out))
		if report.Status == ownereye.StatusFail {
			return 1
		}
		return 0
	}

	fmt.Printf("commandem: owner's-eye audit -- %s\n\n", report.Status)
	for _, c := range report.Checks {
		fmt.Printf("[%s] %s: %s\n", c.Status, c.Name, c.Message)
		for _, f := range c.Findings {
			if f.Status == ownereye.StatusPass {
				continue
			}
			fmt.Printf("  %s %s: %s\n", glyphFor(string(f.Status)), f.Name, f.Message)
			if f.Fix != "" {
				fmt.Printf("      fix: %s\n", f.Fix)
			}
		}
		fmt.Println()
	}
	if report.Status == ownereye.StatusFail {
		return 1
	}
	return 0
}

// Assemble only already-gathered sentinel evidence; gather warnings participate
// in this check's verdict without altering the shared scorer or report builder.
func ownerEyeRenderSentinels(surfaces []ownereye.SurfaceJSON, claims []ownereye.CountClaim, gatherErrs []string) ownereye.Check {
	check := ownereye.ScoreRenderSentinels(surfaces, claims)
	if len(gatherErrs) == 0 {
		return check
	}
	for _, e := range gatherErrs {
		check.Findings = append(check.Findings, ownereye.Finding{
			Name: "gather", Status: ownereye.StatusWarn, Message: e,
		})
	}
	var failed, warned int
	for _, finding := range check.Findings {
		switch finding.Status {
		case ownereye.StatusFail:
			failed++
		case ownereye.StatusWarn:
			warned++
		}
	}
	passed := len(check.Findings) - failed - warned
	if failed > 0 {
		check.Status = ownereye.StatusFail
		check.Message = fmt.Sprintf("%d failing, %d warning, %d passing", failed, warned, passed)
	} else {
		check.Status = ownereye.StatusWarn
		check.Message = fmt.Sprintf("%d warning, %d passing", warned, passed)
	}
	return check
}

// ownerEyeSurfaceDisclosures states, as a plain fact about the real
// codebase today, which real surfaces that present failed tool results
// distinguish failure_kind.
//
// internal/sessiontrace.Event now carries a FailureKind (populated via
// agents.ClassifyToolFailure, same as the live chat transcript), and
// `commandem trace`/`trace --stats` render it: an ordinary command exit
// (exit/not_found) gets a neutral mark instead of "x", every errored event
// shows its kind, and the "(N errored)" headline breaks out how many were
// ordinary. Fixed 2026-10 as the direct follow-up to the real-data finding
// below (Mission 800/801): a `commandem doctor --owner-eye` run over the
// real registry found trace/sessiontrace presenting 174/468 (37%) ordinary
// exits identically to 294 real failures. The live chat transcript
// (ChatEvent, internal/agents/chat.go) was the one surface that already
// carried failure_kind, per the earlier 877f660b fix; trace/sessiontrace
// now matches it.
func ownerEyeSurfaceDisclosures() []ownereye.SurfaceDisclosure {
	return []ownereye.SurfaceDisclosure{
		{Surface: "trace / sessiontrace.Trace.Errors", DistinguishesFailureKind: true},
	}
}

// ownerEyeSurface is one gathered --json surface: its name, the raw bytes
// (for the sentinel scan), and a gather error (if the self-exec failed --
// recorded as a warning finding rather than aborting the whole audit).
type ownerEyeSurface struct {
	name string
	raw  []byte
}

// gatherOwnerEyeSurfaces self-execs the real commandem binary for every
// --json surface this audit covers, exactly as the apps read them. `stream`
// is deliberately NOT separately shelled: its "snapshot" event reuses the
// identical internal/snapshot.Fetch pipeline `status` already calls
// (CLAUDE.md: "the fetch half... was later extracted to internal/snapshot...
// shared with cmdStatus"), so auditing status's wire output covers the
// shared data model. `board` is read in-process (internal/board.Open) since
// it isn't one of the enumerated sentinel surfaces, only a notification
// source.
func gatherOwnerEyeSurfaces(ctx context.Context) ([]ownerEyeSurface, []string) {
	specs := []struct {
		name string
		args []string
	}{
		{"status", []string{"status", "--json"}},
		{"inbox", []string{"inbox", "--no-prs", "--json"}},
		{"queue", []string{"queue", "--json"}},
		{"activity", []string{"activity", "-n", "500", "--json"}},
		{"roadmap", []string{"roadmap", "--json"}},
	}
	raws := make([][]byte, len(specs))
	errs := make([]error, len(specs))

	// Fan out concurrently: each surface is an independent self-exec, and
	// the slow ones (status/roadmap fan out across the whole registry
	// themselves) dominate wall-clock time if run serially.
	g, gctx := errgroup.WithContext(ctx)
	for i, spec := range specs {
		i, spec := i, spec
		g.Go(func() error {
			raw, err := ownerEyeSelfExecJSON(gctx, spec.args...)
			raws[i], errs[i] = raw, err
			return nil // never abort the group; a partial failure is a finding, not a crash
		})
	}
	_ = g.Wait()

	var surfaces []ownerEyeSurface
	var errMsgs []string
	for i, spec := range specs {
		if errs[i] != nil {
			errMsgs = append(errMsgs, fmt.Sprintf("%s: %v", spec.name, errs[i]))
			continue
		}
		surfaces = append(surfaces, ownerEyeSurface{name: spec.name, raw: raws[i]})
	}
	return surfaces, errMsgs
}

func ownerEyeSelfExecJSON(ctx context.Context, args ...string) ([]byte, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("resolve self binary: %w", err)
	}
	cctx, cancel := context.WithTimeout(ctx, ownerEyeSelfExecTimeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, exe, args...)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("commandem %s: %w", strings.Join(args, " "), err)
	}
	return out, nil
}

func surfaceJSONList(surfaces []ownerEyeSurface) []ownereye.SurfaceJSON {
	out := make([]ownereye.SurfaceJSON, 0, len(surfaces))
	for _, s := range surfaces {
		out = append(out, ownereye.SurfaceJSON{Surface: s.name, JSON: s.raw})
	}
	return out
}

func findSurface(surfaces []ownerEyeSurface, name string) []byte {
	for _, s := range surfaces {
		if s.name == name {
			return s.raw
		}
	}
	return nil
}

// --- notification events (board + inbox + activity failures) ---

// Missing or invalid wire flags remain visible conservatively. They establish
// neither observed eligibility nor proof that an OS notification was delivered.
func ownerEyeNotificationBudget(events []ownereye.NotificationEvent, surfaces []ownerEyeSurface, now time.Time) ownereye.Check {
	budget := ownereye.ScoreNotificationBudget(events, now, nil)
	var inbox inboxWireOwnerEye
	if raw := findSurface(surfaces, "inbox"); raw == nil || json.Unmarshal(raw, &inbox) != nil {
		return budget
	}
	unknown := 0
	for _, item := range inbox.Items {
		if _, known := item.notifyEligibility(); !known {
			unknown++
		}
	}
	if unknown == 0 {
		return budget
	}
	budget.Findings = append(budget.Findings, ownereye.Finding{
		Name:    "legacy_inbox_eligibility",
		Status:  ownereye.StatusWarn,
		Message: fmt.Sprintf("%d inbox row(s) have missing or invalid notify Boolean: eligibility and delivery UNKNOWN; conservatively included as provisional budget inputs", unknown),
		Fix:     "Use the current inbox JSON producer so each row records its notify classification.",
		Evidence: map[string]any{
			"items": unknown, "eligibility": "unknown", "delivery": "unknown", "count_policy": "conservative",
		},
	})
	// BuildReport consumes the check's status, not its appended findings. Keep
	// both the status and its summary coherent without downgrading any FAIL.
	if budget.Status != ownereye.StatusFail {
		budget.Status = ownereye.StatusWarn
	}
	var failed, warned, passed int
	for _, finding := range budget.Findings {
		switch finding.Status {
		case ownereye.StatusFail:
			failed++
		case ownereye.StatusWarn:
			warned++
		case ownereye.StatusPass:
			passed++
		}
	}
	budget.Message = fmt.Sprintf("%d failing, %d warning, %d passing", failed, warned, passed)
	return budget
}

type inboxItemWire struct {
	Kind    string          `json:"kind"`
	Project string          `json:"project"`
	Title   string          `json:"title"`
	Created time.Time       `json:"created"`
	Notify  json.RawMessage `json:"notify"`
}

// Decode this additive field independently: malformed future values must not
// discard valid siblings. Only an exact JSON false excludes a row; unknown
// eligibility stays provisional and is disclosed by the actual budget builder.
func (item inboxItemWire) notifyEligibility() (eligible, known bool) {
	switch strings.TrimSpace(string(item.Notify)) {
	case "true":
		return true, true
	case "false":
		return false, true
	default:
		return true, false
	}
}

type inboxWireOwnerEye struct {
	Total  int             `json:"total"`
	ByKind map[string]int  `json:"by_kind"`
	Items  []inboxItemWire `json:"items"`
}

type activityEventWireOwnerEye struct {
	Kind    string    `json:"kind"`
	Project string    `json:"project"`
	Title   string    `json:"title"`
	TS      time.Time `json:"ts"`
	OK      *bool     `json:"ok,omitempty"`
}

type activityWireOwnerEye struct {
	Count  int                         `json:"count"`
	Events []activityEventWireOwnerEye `json:"events"`
}

// gatherOwnerEyeNotificationEvents builds the NotificationBudget check's
// input from real local state: notification-eligible board and inbox rows,
// with legacy omitted eligibility conservatively retained, and only the
// FAILING activity events (a successful commit or a passing check is not
// a notification; a failing check/run/deploy is).
func gatherOwnerEyeNotificationEvents(surfaces []ownerEyeSurface) []ownereye.NotificationEvent {
	var events []ownereye.NotificationEvent

	if s, err := board.Open(); err == nil {
		if msgs, err := s.List(0); err == nil {
			for _, m := range msgs {
				at, _ := time.Parse(time.RFC3339Nano, m.At)
				kind := m.Kind
				if kind == "" {
					kind = board.KindNote
				}
				if !notifications.ClassifyBoardMessage(kind) {
					continue
				}
				proj := m.From
				if proj == "" {
					proj = m.To
				}
				events = append(events, ownereye.NotificationEvent{
					Source: "board", Kind: kind, Project: proj, Title: m.Body, At: at,
				})
			}
		}
	}

	if raw := findSurface(surfaces, "inbox"); raw != nil {
		var w inboxWireOwnerEye
		if json.Unmarshal(raw, &w) == nil {
			for _, it := range w.Items {
				if eligible, _ := it.notifyEligibility(); !eligible {
					continue
				}
				events = append(events, ownereye.NotificationEvent{
					Source: "inbox", Kind: it.Kind, Project: it.Project, Title: it.Title, At: it.Created,
				})
			}
		}
	}

	if raw := findSurface(surfaces, "activity"); raw != nil {
		var w activityWireOwnerEye
		if json.Unmarshal(raw, &w) == nil {
			for _, ev := range w.Events {
				if ev.OK == nil || *ev.OK {
					continue // success/neutral is not a notification
				}
				events = append(events, ownereye.NotificationEvent{
					Source: "activity", Kind: ev.Kind + "_fail", Project: ev.Project, Title: ev.Title, At: ev.TS,
				})
			}
		}
	}

	return events
}

// --- count claims (self-reported count vs the actual count in the same payload) ---

type statusSummaryOwnerEye struct {
	Attention         int      `json:"attention"`
	AttentionProjects []string `json:"attention_projects"`
	ReviewTotal       int      `json:"review_total"`
}

type statusWireOwnerEye struct {
	Summary statusSummaryOwnerEye `json:"summary"`
}

type roadmapProjectWireOwnerEye struct {
	Project       string `json:"project"`
	Now           string `json:"now"`
	MissionsDone  int    `json:"missions_done"`
	MissionsTotal int    `json:"missions_total"`
}

type roadmapWireOwnerEye struct {
	Active        int                          `json:"active"`
	MissionsDone  int                          `json:"missions_done"`
	MissionsTotal int                          `json:"missions_total"`
	Projects      []roadmapProjectWireOwnerEye `json:"projects"`
}

func gatherOwnerEyeCountClaims(surfaces []ownerEyeSurface) []ownereye.CountClaim {
	var claims []ownereye.CountClaim

	var statusReviewTotal int
	haveStatusReviewTotal := false
	if raw := findSurface(surfaces, "status"); raw != nil {
		var w statusWireOwnerEye
		if json.Unmarshal(raw, &w) == nil {
			claims = append(claims, ownereye.CountClaim{
				Surface: "status", Field: "summary.attention",
				Claimed: w.Summary.Attention, Actual: len(w.Summary.AttentionProjects),
			})
			statusReviewTotal, haveStatusReviewTotal = w.Summary.ReviewTotal, true
		}
	}

	if raw := findSurface(surfaces, "inbox"); raw != nil {
		var w inboxWireOwnerEye
		if json.Unmarshal(raw, &w) == nil {
			sumByKind := 0
			for _, n := range w.ByKind {
				sumByKind += n
			}
			claims = append(claims,
				ownereye.CountClaim{Surface: "inbox", Field: "total_vs_items", Claimed: w.Total, Actual: len(w.Items)},
				ownereye.CountClaim{Surface: "inbox", Field: "total_vs_by_kind", Claimed: w.Total, Actual: sumByKind},
			)
			// CROSS-surface claim (the bell-vs-inbox count-mismatch fix,
			// mission "one number for needs you"): status --json's
			// summary.review_total and inbox --json's total are computed by
			// the SAME reviewQueueTotal/gatherInbox aggregation (48h cutoff,
			// noPRs=true -- both self-execs above use --no-prs / the status
			// verb's internal noPRs=true), from two INDEPENDENT subprocess
			// invocations. They have no reason to diverge; if they do, one of
			// the two call sites drifted (a cutoff, a kind filter, a noPRs
			// flag) without the other being updated. This is the ONE claim
			// in this file that joins two DIFFERENT surfaces rather than a
			// surface's own self-reported total against its own list -- the
			// same "count disagrees with the thing it's counting" class,
			// just spanning a process boundary instead of a single payload.
			if haveStatusReviewTotal {
				claims = append(claims, ownereye.CountClaim{
					Surface: "status", Field: "summary.review_total_vs_inbox.total",
					Claimed: statusReviewTotal, Actual: w.Total,
				})
			}
		}
	}

	if raw := findSurface(surfaces, "activity"); raw != nil {
		var w activityWireOwnerEye
		if json.Unmarshal(raw, &w) == nil {
			claims = append(claims, ownereye.CountClaim{
				Surface: "activity", Field: "count", Claimed: w.Count, Actual: len(w.Events),
			})
		}
	}

	if raw := findSurface(surfaces, "roadmap"); raw != nil {
		var w roadmapWireOwnerEye
		if json.Unmarshal(raw, &w) == nil {
			sumDone, sumTotal, activeN := 0, 0, 0
			for _, p := range w.Projects {
				sumDone += p.MissionsDone
				sumTotal += p.MissionsTotal
				if strings.TrimSpace(p.Now) != "" {
					activeN++
				}
			}
			claims = append(claims,
				ownereye.CountClaim{Surface: "roadmap", Field: "missions_done", Claimed: w.MissionsDone, Actual: sumDone},
				ownereye.CountClaim{Surface: "roadmap", Field: "missions_total", Claimed: w.MissionsTotal, Actual: sumTotal},
				ownereye.CountClaim{Surface: "roadmap", Field: "active", Claimed: w.Active, Actual: activeN},
			)
		}
	}

	return claims
}

// --- tool-result failure sampling (real session transcripts) ---

// gatherToolFailureSamples scans a bounded, recent slice of REAL claude
// session transcripts across registered projects, extracts every failed
// tool_result's text, and classifies it through the exact same closed
// vocabulary the live chat proxy uses (agents.ClassifyToolFailure) --
// never a re-derived heuristic. Bounded by design: a representative sample
// of real local state, not an exhaustive re-index of every transcript ever
// written (that would be thousands of file opens for one audit run).
func gatherToolFailureSamples(configs []registry.ProjectConfig, maxProjects, maxSessionsPerProject, maxSamples int) []ownereye.ToolResultSample {
	var samples []ownereye.ToolResultSample
	scanned := 0
	for _, c := range configs {
		if scanned >= maxProjects || len(samples) >= maxSamples {
			break
		}
		sessions, err := claude.Sessions(c.WorkingDir)
		if err != nil || len(sessions) == 0 {
			continue
		}
		scanned++
		if len(sessions) > maxSessionsPerProject {
			sessions = sessions[:maxSessionsPerProject]
		}
		for _, s := range sessions {
			if len(samples) >= maxSamples {
				break
			}
			samples = append(samples, scanSessionToolFailures(s.Path, maxSamples-len(samples))...)
		}
	}
	return samples
}

// scanSessionToolFailures reads one session jsonl and extracts up to limit
// classified ToolResultSamples from its failed tool_result blocks. A
// string-contains prefilter skips the unmarshal cost for the vast majority
// of lines (prompts, assistant text, successful tool_use/tool_result)
// before paying for JSON decoding.
func scanSessionToolFailures(path string, limit int) []ownereye.ToolResultSample {
	if limit <= 0 {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	var out []ownereye.ToolResultSample
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for sc.Scan() {
		if len(out) >= limit {
			break
		}
		line := sc.Bytes()
		if !bytes.Contains(line, []byte(`"tool_result"`)) || !bytes.Contains(line, []byte(`"is_error":true`)) {
			continue
		}
		var tl struct {
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &tl) != nil || len(tl.Message.Content) == 0 {
			continue
		}
		var blocks []struct {
			Type    string          `json:"type"`
			IsError bool            `json:"is_error"`
			Content json.RawMessage `json:"content"`
		}
		if json.Unmarshal(tl.Message.Content, &blocks) != nil {
			continue
		}
		for _, b := range blocks {
			if b.Type != "tool_result" || !b.IsError {
				continue
			}
			text := ownerEyeToolResultText(b.Content)
			kind := agents.ClassifyToolFailure(text, nil)
			out = append(out, ownereye.ToolResultSample{Kind: kind})
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}

// ownerEyeToolResultText extracts a tool_result block's text, claude's two
// content encodings (a bare string, or a list of {type:"text", text:...}
// blocks) -- the same shape sessiontrace's decodeContent handles, kept
// independent here because sessiontrace's block type does not carry text.
func ownerEyeToolResultText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) == nil {
		var parts []string
		for _, b := range blocks {
			if b.Type == "text" && b.Text != "" {
				parts = append(parts, b.Text)
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}
