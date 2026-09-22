package roadmap

// The app-first roadmap<->GitHub sync's PURE half: checklist rendering and
// parsing (issue-body task list <-> [[mission.task]] states), the issue-body
// managed-block upserts, the per-mission sync fingerprint, and the conflict
// policy (Reconcile). No gh, no I/O -- cmd/commandem/roadmapsync.go owns the
// shelling; everything here is unit-tested without a network.
//
// Doctrine (roadmap mission "App-first roadmap-GitHub sync"): mission=ticket,
// tasks=checklist; THE APP WINS conflicts (single-user, the app is the
// authoring surface); GitHub-side edits apply back only while the mission is
// untouched since the last sync, tracked by the per-mission SyncHash stamp next
// to the canonical Issue link. GitHub stays the sharing surface, never the
// system of record.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"

	"github.com/CommandemAI/commandem/internal/registry"
)

// Issue-body managed-block markers. HTML comments so GitHub renders none of
// them; the checklist between them is commandem-managed (rewritten wholesale on
// every push), while prose OUTSIDE the block is preserved byte-for-byte --
// the same managed-block contract as the manifest's roadmap block. Detection
// keys on the stable prefix so the descriptive text can evolve without
// orphaning blocks already written to issues.
const (
	taskBlockStart       = "<!-- >>> commandem tasks (managed by the Commandem roadmap; check a box to sync it back) >>> -->"
	taskBlockStartPrefix = "<!-- >>> commandem tasks"
	taskBlockEnd         = "<!-- <<< commandem tasks <<< -->"
)

// Beyond-checkbox task states (ask/skip) ride in an HTML comment GitHub hides;
// checking the box in the GitHub UI edits only the "[ ]", so the marker
// survives a round-trip. A GitHub-side CHECK wins over a marker (checking an
// ask task means it's done).
const (
	taskMarkerAsk  = "<!-- commandem:ask -->"
	taskMarkerSkip = "<!-- commandem:skip -->"
)

// Issue-body status footer. The legacy prefix is what pre-rename promotes
// wrote; the upsert recognizes both and rewrites to the current brand.
const (
	footerPrefix          = "Commandem roadmap Mission (status: "
	legacyFooterPrefix    = "Polaris roadmap phase (status: "
	legacyCommandemPrefix = "Commandem roadmap phase (status: "
)

// RenderTaskList renders a mission's checklist as a GitHub task list, one
// "- [ ]"/"- [x]" line per task, ask/skip carried in a hidden marker comment.
func RenderTaskList(tasks []registry.MissionTask) string {
	var b strings.Builder
	for _, t := range tasks {
		box := " "
		if t.Done {
			box = "x"
		}
		b.WriteString("- [" + box + "] " + t.Title)
		switch t.TaskState() {
		case registry.TaskStateAsk:
			b.WriteString(" " + taskMarkerAsk)
		case registry.TaskStateSkip:
			b.WriteString(" " + taskMarkerSkip)
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

var taskLineRe = regexp.MustCompile(`^\s*[-*] \[([ xX])\] (.*)$`)

// ParseTaskList parses the managed tasks block of an issue body back into
// task states -- the inverse of RenderTaskList, tolerant of GitHub-side
// checkbox toggles. Returns nil when the body has no managed block: parsing
// is deliberately strict to the block, so prose task lists elsewhere in an
// issue are never mistaken for roadmap state.
func ParseTaskList(body string) []registry.MissionTask {
	block, ok := managedTaskBlock(body)
	if !ok {
		return nil
	}
	var out []registry.MissionTask
	for _, line := range strings.Split(block, "\n") {
		m := taskLineRe.FindStringSubmatch(strings.TrimRight(line, "\r"))
		if m == nil {
			continue
		}
		checked := m[1] != " "
		title := strings.TrimSpace(m[2])
		state := registry.TaskStatePending
		switch {
		case strings.HasSuffix(title, taskMarkerAsk):
			title = strings.TrimSpace(strings.TrimSuffix(title, taskMarkerAsk))
			state = registry.TaskStateAsk
		case strings.HasSuffix(title, taskMarkerSkip):
			title = strings.TrimSpace(strings.TrimSuffix(title, taskMarkerSkip))
			state = registry.TaskStateSkip
		}
		if checked { // a GitHub-side check wins over a marker
			state = registry.TaskStateDone
		}
		var t registry.MissionTask
		t.Title = title
		registry.SetTaskState(&t, state)
		out = append(out, t)
	}
	return out
}

// managedTaskBlock returns the text between the managed markers (exclusive),
// and whether a well-formed block exists.
func managedTaskBlock(body string) (string, bool) {
	start := strings.Index(body, taskBlockStartPrefix)
	if start < 0 {
		return "", false
	}
	nl := strings.IndexByte(body[start:], '\n')
	if nl < 0 {
		return "", false
	}
	rest := body[start+nl+1:]
	end := strings.Index(rest, taskBlockEnd)
	if end < 0 {
		return "", false
	}
	return rest[:end], true
}

// UpsertTaskBlock rewrites the managed checklist block inside an issue body
// from the given tasks, preserving all prose outside it byte-for-byte. With no
// block present it appends one (before the status footer when that is the
// body's tail, so promote-composed bodies keep note -> tasks -> footer order).
// An empty task list removes the block.
func UpsertTaskBlock(body string, tasks []registry.MissionTask) string {
	rendered := ""
	if len(tasks) > 0 {
		rendered = taskBlockStart + "\n" + RenderTaskList(tasks) + "\n" + taskBlockEnd
	}
	start := strings.Index(body, taskBlockStartPrefix)
	if start >= 0 {
		if end := strings.Index(body[start:], taskBlockEnd); end >= 0 {
			after := body[start+end+len(taskBlockEnd):]
			before := body[:start]
			if rendered == "" {
				return strings.TrimRight(before, "\n") + after
			}
			return before + rendered + after
		}
	}
	if rendered == "" {
		return body
	}
	// No block yet: insert before the footer paragraph if the body ends with
	// one, else append.
	if i := footerLineIndex(body); i >= 0 {
		head := strings.TrimRight(body[:i], "\n")
		// The footer conventionally sits under a "---" rule; keep it attached.
		if strings.HasSuffix(head, "---") {
			head = strings.TrimRight(strings.TrimSuffix(head, "---"), "\n")
			return joinPara(head, rendered) + "\n\n---\n" + body[i:]
		}
		return joinPara(head, rendered) + "\n\n" + body[i:]
	}
	return joinPara(body, rendered)
}

// RenderStatusFooter renders the issue-body footer line naming the mission's
// status (and due date, when set).
func RenderStatusFooter(status, due string) string {
	if due != "" {
		return fmt.Sprintf("%s%s, due %s).", footerPrefix, status, due)
	}
	return fmt.Sprintf("%s%s).", footerPrefix, status)
}

// UpsertStatusFooter rewrites the body's status footer line (either brand
// spelling) in place, or appends a "---" rule + footer when absent.
func UpsertStatusFooter(body, status, due string) string {
	if i := footerLineIndex(body); i >= 0 {
		lineEnd := strings.IndexByte(body[i:], '\n')
		if lineEnd < 0 {
			lineEnd = len(body) - i
		}
		return body[:i] + RenderStatusFooter(status, due) + body[i+lineEnd:]
	}
	return joinPara(body, "---\n"+RenderStatusFooter(status, due))
}

// footerLineIndex returns the byte offset of the status footer line, or -1.
func footerLineIndex(body string) int {
	for _, p := range []string{footerPrefix, legacyCommandemPrefix, legacyFooterPrefix} {
		if strings.HasPrefix(body, p) {
			return 0
		}
		if i := strings.Index(body, "\n"+p); i >= 0 {
			return i + 1
		}
	}
	return -1
}

// joinPara joins two markdown fragments with a blank line, tolerating empty
// halves.
func joinPara(a, b string) string {
	a = strings.TrimRight(a, "\n")
	if a == "" {
		return b
	}
	return a + "\n\n" + b
}

// Fingerprint hashes the SYNCABLE slice of a mission -- title, status, due, and
// each task's title + effective state -- into the short stable stamp stored as
// sync_hash next to the issue link. The note is deliberately excluded: body
// prose is not reconciled, so GitHub-side prose edits never mark a mission
// "locally touched".
func Fingerprint(title, status, due string, tasks []registry.MissionTask) string {
	h := sha256.New()
	ws := func(s string) { h.Write([]byte(s)); h.Write([]byte{0}) }
	ws(title)
	ws(status)
	ws(due)
	for _, t := range tasks {
		ws(t.Title)
		ws(t.TaskState())
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// MissionFingerprint is Fingerprint over a registry.Mission.
func MissionFingerprint(mission registry.Mission) string {
	return Fingerprint(mission.Title, mission.Status, mission.Due, mission.Tasks)
}

// MergeGitHubTasks applies GitHub-side checkbox/marker states onto the local
// tasks. Matching is by title (first unconsumed occurrence, so duplicate
// titles resolve in order); a GitHub line whose title was edited no longer
// matches and is ignored -- the next push rewrites it (app wins). Local tasks
// absent from the parsed body keep their state. Returns the merged list and
// whether any state changed.
func MergeGitHubTasks(local, github []registry.MissionTask) ([]registry.MissionTask, bool) {
	out := make([]registry.MissionTask, len(local))
	copy(out, local)
	used := make([]bool, len(github))
	changed := false
	for i := range out {
		for j := range github {
			if used[j] || github[j].Title != out[i].Title {
				continue
			}
			used[j] = true
			if gs := github[j].TaskState(); gs != out[i].TaskState() {
				registry.SetTaskState(&out[i], gs)
				changed = true
			}
			break
		}
	}
	return out, changed
}

// IssueSide is the linked GitHub issue's fetched state, as sync sees it.
type IssueSide struct {
	Closed bool
	Title  string
	Body   string
}

// SyncAction is Reconcile's decision for one linked mission.
type SyncAction struct {
	// Push: rewrite the OPEN issue from local state (title + managed checklist
	// + status footer) -- the app-wins half.
	Push bool
	// Close: the mission is locally done and the issue open -- close it after
	// the edit.
	Close bool
	// Pull half (only when !Push): Tasks is the merged local task list to
	// store (nil = leave tasks untouched); MarkDone moves the mission to done
	// because the issue closed.
	Tasks    []registry.MissionTask
	MarkDone bool
	// Changed: sync must write the manifest (task states, status, or the
	// stamp itself changed). NewStamp is the sync_hash to store on success
	// ("" = leave the stamp alone).
	Changed  bool
	NewStamp string
}

// Reconcile decides, for one linked mission against its fetched issue, what the
// sync does. The conflict policy, in full:
//
//   - THE APP WINS. A mission whose fingerprint differs from its SyncHash stamp
//     was edited locally since the last sync, so its state PUSHES to the open
//     issue (body checklist + footer rewritten, title updated, closed when
//     locally done). A never-synced mission (empty stamp) seeds the same way.
//   - GitHub-side edits apply back only while the mission is UNTOUCHED since the
//     stamp: checkbox toggles merge into task states, and a closed issue moves
//     the mission to done (the long-standing --pull semantics; an unstamped
//     mission also honors closed->done, preserving pre-sync behavior).
//   - Outward writes never target a CLOSED issue, and sync never reopens one:
//     a mission re-activated locally while its issue is closed simply diverges
//     (nothing pulled, stamp untouched, the app keeps its state) until you
//     reopen the issue on GitHub or mark the mission done. Reopening is the one
//     surprising outward write, so it stays a human decision.
//
// Granularity is PER PHASE (one stamp), not per task: any local edit to the
// mission makes the whole mission app-wins for that sync round.
func Reconcile(mission registry.Mission, gh IssueSide) SyncAction {
	local := MissionFingerprint(mission)
	touched := mission.SyncHash != "" && local != mission.SyncHash

	if gh.Closed {
		if touched {
			return SyncAction{} // diverged; the app keeps its state, the closed issue keeps its
		}
		act := SyncAction{}
		tasks := mission.Tasks
		if merged, chg := MergeGitHubTasks(mission.Tasks, ParseTaskList(gh.Body)); chg {
			act.Tasks, tasks = merged, merged
			act.Changed = true
		}
		status := mission.Status
		if status != "done" {
			act.MarkDone = true
			act.Changed = true
			status = "done"
		}
		act.NewStamp = Fingerprint(mission.Title, status, mission.Due, tasks)
		if act.NewStamp != mission.SyncHash {
			act.Changed = true // stamp seed/refresh alone still writes
		}
		return act
	}

	if touched || mission.SyncHash == "" {
		return SyncAction{Push: true, Close: mission.Status == "done", Changed: true, NewStamp: local}
	}

	// Local untouched since the stamp: GitHub-side checkbox edits apply.
	merged, chg := MergeGitHubTasks(mission.Tasks, ParseTaskList(gh.Body))
	if !chg {
		return SyncAction{} // both sides quiet; stamp already == local fingerprint
	}
	return SyncAction{
		Tasks:    merged,
		Changed:  true,
		NewStamp: Fingerprint(mission.Title, mission.Status, mission.Due, merged),
	}
}
