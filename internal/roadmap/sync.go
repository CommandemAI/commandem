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
	"time"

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

// ValidateTaskBlock refuses ambiguous managed boundaries without guessing
// which checklist or prose the owner meant to replace.
func ValidateTaskBlock(body string) error {
	starts, ends := strings.Count(body, taskBlockStartPrefix), strings.Count(body, taskBlockEnd)
	if starts == 0 && ends == 0 {
		return nil
	}
	if starts != 1 || ends != 1 || strings.Index(body, taskBlockEnd) < strings.Index(body, taskBlockStartPrefix) {
		return fmt.Errorf("malformed managed task markers: expected one ordered start/end pair; repair the issue markers before syncing")
	}
	if _, ok := managedTaskBlock(body); !ok {
		return fmt.Errorf("malformed managed task block: repair the issue markers before syncing")
	}
	return nil
}

// UpsertTaskBlock rewrites the managed checklist block inside an issue body
// from the given tasks, preserving all prose outside it byte-for-byte. With no
// block present it appends one (before the status footer when that is the
// body's tail, so promote-composed bodies keep note -> tasks -> footer order).
// An empty task list removes the block.
func UpsertTaskBlock(body string, tasks []registry.MissionTask) string {
	if ValidateTaskBlock(body) != nil {
		return body
	} // preserve owner bytes; sync reports the validation error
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

// dueFooterRe extracts the due date out of a status footer line, the inverse of
// RenderStatusFooter's ", due %s)." suffix. Only the DUE round-trips through the
// footer (the "earlier date wins" rule needs GitHub's view of it, which
// IssueSide doesn't otherwise carry); the STATUS word in the footer is
// machine-written DISPLAY, never read back as authoritative -- status stays
// app-owned (see the status rule in mergeMission).
var dueFooterRe = regexp.MustCompile(`, due (\d{4}-\d{2}-\d{2})\)\.?\s*$`)

// ParseStatusFooterDue returns the due date encoded in an issue body's status
// footer, or "" when there is no footer or it carries no due. Mirrors
// footerLineIndex's footer detection, then reads only the date.
func ParseStatusFooterDue(body string) string {
	i := footerLineIndex(body)
	if i < 0 {
		return ""
	}
	line := body[i:]
	if nl := strings.IndexByte(line, '\n'); nl >= 0 {
		line = line[:nl]
	}
	if m := dueFooterRe.FindStringSubmatch(line); m != nil {
		return m[1]
	}
	return ""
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
	// Due is GitHub's view of the mission's due date, parsed from the body's
	// status footer (ParseStatusFooterDue). The caller (ghIssueView) fills it;
	// it is the only field that round-trips THROUGH the footer, for the due
	// "earlier date wins" rule. "" = no due visible on GitHub.
	Due string
}

// Conflict field-kind tokens. task_state is the ONLY kind that yields a true
// conflict today (the SAME task moved to two DIFFERENT non-done states on both
// sides -- see mergeTasks); title/due/status are auto-resolved by rule
// (app-wins / earlier-wins / closed-wins) and never card. The remaining tokens
// are reserved so a future conflict class slots into RememberedRules + the
// store + the inbox card without a wire change.
const (
	ConflictTaskState = "task_state"
	ConflictTitle     = "title"  // reserved; title auto-resolves app-wins + preserve
	ConflictDue       = "due"    // reserved; due auto-resolves earlier-wins
	ConflictStatus    = "status" // reserved; status is app-owned
)

// Conflict resolution sides.
const (
	ConflictSideApp    = "app"
	ConflictSideGitHub = "github"
)

// FieldConflict is one unresolved TRUE conflict: the SAME field changed on both
// sides since the baseline, to genuinely different values that no deterministic
// rule resolves. The merge collects these instead of silently picking a side;
// the engine aggregates every mission's conflicts into ONE batched inbox card
// per sync pass (the owner decision: "auto-merge with rules + one batched card
// for true conflicts"). Value summaries are short and human-readable, never
// secrets.
type FieldConflict struct {
	// Field is a conflict field-kind token (ConflictTaskState today).
	Field string
	// Key is a stable per-conflict identity (mission-scoped) a one-shot
	// resolution can target; also the inbox card's stable ref.
	Key string
	// MissionID / MissionTitle / Issue identify the mission for the card.
	MissionID    string
	MissionTitle string
	Issue        int
	// TaskTitle names the task in conflict (task_state kind).
	TaskTitle string
	// Local / GitHub are the two conflicting value summaries.
	Local  string
	GitHub string
}

// RememberedRules resolves a conflict WITHOUT asking the human again -- the
// owner's stated concern, verbatim, is "users do not want to manually resolve
// repeatedly". ByKind is a PERSISTENT per-field-kind decision (a field kind is
// asked at most once ever); ByConflict is a ONE-SHOT decision keyed to a
// specific conflict, cleared after the next sync applies it. Reconcile stays
// PURE: the caller loads these from the rules store and passes them in; the
// roadmap package never reads a file.
type RememberedRules struct {
	ByKind     map[string]string // field kind -> app|github (persistent)
	ByConflict map[string]string // conflict key -> app|github (one-shot)
}

// resolve returns the remembered side for a conflict, preferring a one-shot
// (per-conflict) decision over the persistent per-kind one. oneShot reports
// whether a ByConflict entry was the source (so the caller can clear it).
func (r RememberedRules) resolve(kind, key string) (side string, ok, oneShot bool) {
	if s := r.ByConflict[key]; s == ConflictSideApp || s == ConflictSideGitHub {
		return s, true, true
	}
	if s := r.ByKind[kind]; s == ConflictSideApp || s == ConflictSideGitHub {
		return s, true, false
	}
	return "", false, false
}

// SyncAction is Reconcile's decision for one linked mission under the
// FIELD-LEVEL three-way merge (local vs GitHub vs the SyncBaseline). Both
// directions can land in one pass: a GitHub checkbox toggle and a local due
// edit both apply, no conflict, no card.
type SyncAction struct {
	// Push: rewrite the OPEN issue from the MERGED state (title + checklist +
	// footer). False when the issue is CLOSED (sync never pushes to or reopens a
	// closed issue) and false when an unresolved true conflict exists (don't
	// clobber GitHub's conflicting side).
	Push bool
	// Close: the merged mission is done and the issue is open -> close it.
	Close bool
	// Changed: the local manifest must be rewritten (a merged field changed,
	// a GitHub title was preserved as a comment, or the stamp/baseline advanced).
	Changed bool
	// MarkDone: the merge moved status to done because the issue closed (drives
	// the "-> done" sync message; informational).
	MarkDone bool
	// Merged is the mission AFTER applying every resolvable field rule, with
	// SyncHash + SyncBaseline REFRESHED to the merged state -- but ONLY on a
	// conflict-free pass. On a conflict (or a closed+reactivated divergence) the
	// safe auto-merges still land in Merged while SyncHash/SyncBaseline stay at
	// the mission's prior values, so the conflict/divergence re-surfaces until
	// resolved. The caller writes Merged's syncable fields back wholesale.
	Merged registry.Mission
	// Conflicts are THIS mission's unresolved true conflicts. The engine folds
	// every mission's conflicts into one inbox card per pass.
	Conflicts []FieldConflict
	// ResolvedConflictKeys names the one-shot ByConflict keys consumed this pass,
	// so the caller clears them from the rules store after a successful write.
	ResolvedConflictKeys []string
	// GitHubTitlePreserved, when non-empty, is a GitHub-side title the merge kept
	// as a Mission comment (already appended into Merged.Comments) -- surfaced
	// for the sync message only.
	GitHubTitlePreserved string
}

// Reconcile decides, for one linked mission against its fetched issue, what the
// sync does -- a FIELD-LEVEL three-way merge against the mission's SyncBaseline.
// The policy, in full (the owner decision 2026-10-13, "auto-merge with rules +
// one batched card for true conflicts"):
//
//   - Different fields changed by different sides in the same pass BOTH apply
//     automatically (a local due edit and a GitHub checkbox toggle both land).
//   - TASK CHECKBOX: done wins, from EITHER side, full stop -- even if the other
//     side moved the task elsewhere. Two DIFFERENT non-done states on both sides
//     is the one true conflict -> batched card (unless a remembered rule
//     resolves it first).
//   - ISSUE CLOSED -> mission done, replacing the old silent no-op. The ONE
//     exception, preserved: a mission the app independently REACTIVATED away
//     from done while the issue stays closed is NOT reverted (a local-only
//     divergence); sync still never reopens or pushes to a closed issue. Crucially,
//     a closed pass no longer DROPS every other field -- task/due/title still
//     reconcile.
//   - STATUS (now/next/later): the app wins (GitHub's only real status signal is
//     open/closed, fully owned by the closed rule; the footer status word is
//     display, never read back as authoritative). Mostly a completeness no-op.
//   - TITLE/BODY: the app wins; when BOTH sides changed the title since baseline,
//     GitHub's title is PRESERVED as a Mission comment (nothing silently lost).
//     (Body prose outside the managed checklist is already preserved by
//     UpsertTaskBlock/UpsertStatusFooter; this rule is specifically the TITLE.)
//   - DUE: the EARLIER of the two dates wins when both changed (a concrete date
//     is earlier than an empty/no-due).
//
// A nil SyncBaseline means the mission was synced only under the OLD one-hash
// scheme (migration): we cannot ATTRIBUTE a per-field change, so for that one
// pass we do NOT detect conflicts (treat GitHub as unknown-but-not-conflicting)
// and fall to app-wins for the attributed fields, while the baseline-free rules
// (done-wins, closed-wins) still apply; a clean pass then SEEDS the baseline.
// This mirrors the "an older binary dropping the stamp merely re-pushes -- benign
// by construction" doctrine (registry.Mission.SyncHash).
//
// Reconcile is PURE: remembered rules are passed in, never read from a file.
func Reconcile(mission registry.Mission, gh IssueSide, remembered RememberedRules) SyncAction {
	baseline := mission.SyncBaseline
	baselineKnown := baseline != nil
	firstSync := baseline == nil && mission.SyncHash == ""
	// Migration "touched" proxy: synced under the one-hash scheme, local now
	// differs from that stamp. Carries the pre-baseline "local changed" signal.
	migratedTouched := baseline == nil && mission.SyncHash != "" && MissionFingerprint(mission) != mission.SyncHash
	// Migration PULL: synced under the old one-hash scheme and UNTOUCHED since
	// that stamp -> GitHub-side edits apply back (the long-standing --pull half).
	// Without a per-field baseline this is the only signal we have, so the merge
	// mirrors the old whole-mission behavior for a no-baseline mission:
	// untouched -> take GitHub, touched/first-sync -> app wins. This is the case
	// a freshly `--promote`d mission is in on its next sync (promote stamps
	// SyncHash but seeds no baseline), so a GitHub checkbox tick still pulls.
	migrationPull := baseline == nil && mission.SyncHash != "" && !migratedTouched

	githubTasks := ParseTaskList(gh.Body)

	// --- field merges (each pure, each resilient to a nil baseline) ---
	mergedTasks, taskConflicts, resolvedKeys := mergeTasks(mission, githubTasks, baseline, baselineKnown, migrationPull, remembered)
	mergedDue := mergeDue(mission.Due, gh.Due, baselineDue(baseline), baselineKnown)
	mergedTitle, preservedTitle := mergeTitle(mission.Title, gh.Title, baselineTitle(baseline), baselineKnown)

	merged := mission
	merged.Title = mergedTitle
	merged.Due = mergedDue
	merged.Tasks = mergedTasks
	if preservedTitle != "" {
		merged.Comments = append(append([]registry.MissionComment(nil), mission.Comments...),
			registry.MissionComment{Text: "GitHub edit preserved: " + preservedTitle, At: nowStamp()})
	}

	hasConflict := len(taskConflicts) > 0

	// Whether the LOCAL side changed any field since the baseline (drives push:
	// app-wins means a local edit rewrites the open issue). firstSync and the
	// migration proxy both count as "touched".
	localTouched := firstSync || migratedTouched || localChangedSinceBaseline(mission, baseline)

	if gh.Closed {
		// Closed issues: never push, never reopen. Reactivation (the app moved
		// status away from a done baseline) is a preserved local-only divergence.
		reactivated := (baselineKnown && baseline.Status == "done" && mission.Status != "done") || migratedTouched
		act := SyncAction{Conflicts: taskConflicts, ResolvedConflictKeys: resolvedKeys, GitHubTitlePreserved: preservedTitle}
		if reactivated {
			// Keep local status; still apply the safe task/due/title merges
			// (the fix: a closed pass no longer drops every other field). Do NOT
			// advance the stamp/baseline, so the divergence stays visible until
			// the human reopens the issue or marks the mission done.
			merged.SyncHash = mission.SyncHash
			merged.SyncBaseline = mission.SyncBaseline
			act.Merged = merged
			act.Changed = mergedDiffersLocally(mission, merged)
			return act
		}
		// Not reactivated: closed wins -> done.
		if merged.Status != "done" {
			merged.Status = "done"
			act.MarkDone = true
		}
		if hasConflict {
			// A task conflict blocks advancing the baseline (it must re-surface),
			// but closed-wins status + the safe merges still land locally.
			merged.SyncHash = mission.SyncHash
			merged.SyncBaseline = mission.SyncBaseline
			act.Merged = merged
			act.Changed = act.MarkDone || mergedDiffersLocally(mission, merged)
			return act
		}
		advanceBaseline(&merged)
		act.Merged = merged
		// !baselineKnown: a mission on the old one-hash scheme whose merged
		// fingerprint equals its old SyncHash (a quiet pass) otherwise computes
		// Changed=false and the write-back discards the baseline advanceBaseline
		// just seeded -- so it would never migrate. Force the write so the
		// nil->populated baseline persists exactly once.
		act.Changed = act.MarkDone || mergedDiffersLocally(mission, merged) || merged.SyncHash != mission.SyncHash || preservedTitle != "" || !baselineKnown
		return act
	}

	// --- open issue ---
	act := SyncAction{Conflicts: taskConflicts, ResolvedConflictKeys: resolvedKeys, GitHubTitlePreserved: preservedTitle}
	if hasConflict {
		// Auto-merge the resolvable fields locally; DON'T push (would clobber
		// GitHub's conflicting side) and DON'T advance the baseline (so the
		// conflict re-surfaces until resolved). The card carries the conflict.
		merged.SyncHash = mission.SyncHash
		merged.SyncBaseline = mission.SyncBaseline
		act.Merged = merged
		act.Changed = mergedDiffersLocally(mission, merged)
		return act
	}
	advanceBaseline(&merged)
	act.Merged = merged
	act.Push = localTouched || remoteOwnedFieldsDiffer(merged, gh, githubTasks)
	act.Close = localTouched && merged.Status == "done"
	// !baselineKnown forces the write so a migration mission's freshly seeded
	// baseline persists even on a quiet pass (see the closed-branch note).
	act.Changed = act.Push || mergedDiffersLocally(mission, merged) || merged.SyncHash != mission.SyncHash || preservedTitle != "" || !baselineKnown
	return act
}

// mergeTasks applies the task-checkbox rule per title-matched task (done wins
// from either side; same-non-done-both-changed is a true conflict unless a
// remembered rule resolves it). Matching mirrors MergeGitHubTasks: first
// unconsumed GitHub occurrence by title. A local task with no GitHub match keeps
// its state (app owns it; a title drift just means the next push rewrites it).
func mergeTasks(mission registry.Mission, github []registry.MissionTask, baseline *registry.MissionSyncBaseline, baselineKnown, migrationPull bool, remembered RememberedRules) (merged []registry.MissionTask, conflicts []FieldConflict, resolvedKeys []string) {
	local := mission.Tasks
	out := make([]registry.MissionTask, len(local))
	copy(out, local)
	used := make([]bool, len(github))
	for i := range out {
		ls := out[i].TaskState()
		baselineTask := taskBaseline(baseline, local, i)
		gj := -1
		for j := range github {
			if !used[j] && github[j].Title == out[i].Title {
				gj = j
				break
			}
		}
		if gj < 0 && baselineTask != nil && baselineTask.Id != "" && baselineTask.Title != out[i].Title {
			// The last agreed local ID identifies the old title after an app rename.
			// Remote bodies keep their existing privacy contract: no local IDs sent.
			for j := range github {
				if !used[j] && github[j].Title == baselineTask.Title {
					gj = j
					break
				}
			}
		}
		if gj < 0 {
			continue // no GitHub counterpart: app keeps local
		}
		used[gj] = true
		gs := github[gj].TaskState()
		if ls == gs {
			continue
		}
		if !baselineKnown {
			// No per-field baseline (never-synced or the old one-hash scheme), so
			// we cannot attribute a change to a side. The owner's "done wins from
			// either side, full stop" applies; a NON-done GitHub edit pulls only
			// while the mission is UNTOUCHED (migrationPull, the old --pull half),
			// otherwise the app wins (push).
			switch {
			case ls == registry.TaskStateDone || gs == registry.TaskStateDone:
				registry.SetTaskState(&out[i], registry.TaskStateDone)
			case migrationPull:
				registry.SetTaskState(&out[i], gs)
			}
			continue
		}
		bs := registry.TaskStatePending
		if baselineTask != nil {
			bs = baseStateOrPending(baselineTask.State)
		}
		// An ATTRIBUTABLE app uncheck: the app moved a task AWAY from a done
		// baseline while GitHub still holds it at that same done value. The app is
		// the authoring surface, so its deliberate uncheck is honored over
		// GitHub's stale done -- the Fix-1 regression this closes (done-wins used
		// to revert it). NOT the mirror case (GitHub unchecks a locally-unchanged
		// done task): there the app still shows done, so done wins and the app's
		// value is kept -- app wins, GitHub's stale uncheck ignored.
		appUncheckOverStaleDone := bs == registry.TaskStateDone && ls != registry.TaskStateDone && gs == registry.TaskStateDone
		if !appUncheckOverStaleDone && (ls == registry.TaskStateDone || gs == registry.TaskStateDone) {
			registry.SetTaskState(&out[i], registry.TaskStateDone) // done wins, either side
			continue
		}
		if appUncheckOverStaleDone {
			continue // keep local (the uncheck); GitHub's stale done does not revert it
		}
		// Both sides non-done and differ.
		localChanged := ls != bs
		githubChanged := gs != bs
		switch {
		case localChanged && !githubChanged:
			// only local changed -> take local (already in out)
		case githubChanged && !localChanged:
			registry.SetTaskState(&out[i], gs)
		case localChanged && githubChanged:
			// Both sides changed the SAME task to two different NON-done states:
			// the one true conflict, unless a remembered rule resolves it.
			key := conflictKey(mission, ConflictTaskState, out[i].Title)
			if side, ok, oneShot := remembered.resolve(ConflictTaskState, key); ok {
				if side == ConflictSideGitHub {
					registry.SetTaskState(&out[i], gs)
				}
				if oneShot {
					resolvedKeys = append(resolvedKeys, key)
				}
			} else {
				conflicts = append(conflicts, FieldConflict{
					Field: ConflictTaskState, Key: key,
					MissionID: mission.Id, MissionTitle: mission.Title, Issue: mission.Issue,
					TaskTitle: out[i].Title, Local: ls, GitHub: gs,
				})
			}
		}
	}
	return out, conflicts, resolvedKeys
}

// mergeDue applies the due rule: earlier wins when both sides changed; otherwise
// the side that changed wins; a nil/unknown baseline means app wins (migration).
func mergeDue(local, github, base string, baselineKnown bool) string {
	if !baselineKnown {
		return local
	}
	localChanged := local != base
	githubChanged := github != base
	switch {
	case localChanged && githubChanged:
		return earlierDate(local, github)
	case githubChanged && !localChanged:
		return github
	default:
		return local
	}
}

// mergeTitle applies the title rule: the app ALWAYS wins; when BOTH sides
// changed the title since baseline (and GitHub's differs from local), GitHub's
// title is returned for preservation as a Mission comment. A nil baseline means
// app wins with no comment (migration).
func mergeTitle(local, github, base string, baselineKnown bool) (title, preserve string) {
	if baselineKnown && local != base && github != base && github != local {
		return local, github
	}
	return local, ""
}

// earlierDate returns the earlier of two YYYY-MM-DD dates; an empty date is "no
// deadline" and loses to any concrete date. ISO dates sort lexicographically.
func earlierDate(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	case a <= b:
		return a
	default:
		return b
	}
}

// advanceBaseline refreshes a merged mission's SyncHash + SyncBaseline to its
// own current syncable state -- called only on a conflict-free, non-diverged
// pass, so the recorded baseline is the newly-agreed state.
func advanceBaseline(m *registry.Mission) {
	m.SyncBaseline = &registry.MissionSyncBaseline{
		Title: m.Title, Status: m.Status, Due: m.Due, Tasks: baselineTasksOf(m.Tasks),
	}
	m.SyncHash = MissionFingerprint(*m)
}

// baselineTasksOf snapshots local identity, title and state without exporting
// that identity into a GitHub checklist.
func baselineTasksOf(tasks []registry.MissionTask) []registry.MissionTaskBaseline {
	if len(tasks) == 0 {
		return nil
	}
	out := make([]registry.MissionTaskBaseline, len(tasks))
	for i, t := range tasks {
		out[i] = registry.MissionTaskBaseline{Id: t.Id, Title: t.Title, State: t.TaskState()}
	}
	return out
}

func baselineTitle(b *registry.MissionSyncBaseline) string {
	if b == nil {
		return ""
	}
	return b.Title
}

func baselineDue(b *registry.MissionSyncBaseline) string {
	if b == nil {
		return ""
	}
	return b.Due
}

// taskBaseline matches durable local identity first. Legacy baselines have
// no IDs, so equal-title tasks retain the established occurrence ordering.
// A legacy rename without identity cannot safely be inferred from position.
func taskBaseline(b *registry.MissionSyncBaseline, local []registry.MissionTask, index int) *registry.MissionTaskBaseline {
	if b == nil {
		return nil
	}
	task := local[index]
	if task.Id != "" {
		for i := range b.Tasks {
			if b.Tasks[i].Id == task.Id {
				return &b.Tasks[i]
			}
		}
	}
	occurrence := 0
	for _, prior := range local[:index] {
		if prior.Title == task.Title {
			occurrence++
		}
	}
	for i := range b.Tasks {
		if b.Tasks[i].Title == task.Title {
			if occurrence == 0 {
				return &b.Tasks[i]
			}
			occurrence--
		}
	}
	return nil
}

// localChangedSinceBaseline reports whether any syncable field differs from the
// known baseline. Only meaningful when baseline != nil (callers gate firstSync /
// migration separately).
func localChangedSinceBaseline(m registry.Mission, b *registry.MissionSyncBaseline) bool {
	if b == nil {
		return false
	}
	if m.Title != b.Title || m.Status != b.Status || m.Due != b.Due {
		return true
	}
	if len(m.Tasks) != len(b.Tasks) {
		return true
	}
	for i := range m.Tasks {
		if m.Tasks[i].Title != b.Tasks[i].Title || m.Tasks[i].TaskState() != baseStateOrPending(b.Tasks[i].State) {
			return true
		}
	}
	return false
}

func baseStateOrPending(s string) string {
	if s == "" {
		return registry.TaskStatePending
	}
	return s
}

// mergedDiffersLocally reports whether the merged mission's syncable content (or
// its comment thread) differs from the current local mission -- i.e. whether the
// local manifest actually needs rewriting.
func mergedDiffersLocally(local, merged registry.Mission) bool {
	if local.Title != merged.Title || local.Status != merged.Status || local.Due != merged.Due {
		return true
	}
	if len(local.Comments) != len(merged.Comments) {
		return true
	}
	if len(local.Tasks) != len(merged.Tasks) {
		return true
	}
	for i := range local.Tasks {
		if local.Tasks[i].TaskState() != merged.Tasks[i].TaskState() {
			return true
		}
	}
	return false
}

// conflictKey is a stable per-conflict identity, mission-scoped so it survives
// across passes (the store keys resolutions by it). Prefers the durable mission
// Id, falling back to the issue number.
func conflictKey(m registry.Mission, kind, taskTitle string) string {
	return ConflictKeyPrefix(m) + kind + ":" + taskTitle
}

// ConflictKeyPrefix is the mission-scoped prefix conflictKey builds on, exported
// so a caller can prune every stale one-shot rule for a mission (e.g. on a
// clean pass, where a one-shot the two sides converged past before the next
// sync would otherwise linger and silently resolve a LATER unrelated conflict)
// without reaching into per-field-kind details.
func ConflictKeyPrefix(m registry.Mission) string {
	id := m.Id
	if id == "" {
		id = fmt.Sprintf("issue-%d", m.Issue)
	}
	return id + ":"
}

// nowStamp is the RFC3339 time for a preserved-title comment. Indirected so a
// test can pin it.
var nowStamp = func() string { return time.Now().UTC().Format(time.RFC3339) }

// App-owned fields may diverge because GitHub alone changed. Keeping the app
// value locally is not convergence until the remote side receives it too.
func remoteOwnedFieldsDiffer(merged registry.Mission, gh IssueSide, remote []registry.MissionTask) bool {
	if gh.Title != "" && gh.Title != merged.Title {
		return true
	}
	if gh.Due != merged.Due {
		return true
	}
	if _, managed := managedTaskBlock(gh.Body); managed && len(remote) != len(merged.Tasks) {
		return true
	}
	used := make([]bool, len(remote))
	for _, local := range merged.Tasks {
		found := false
		for i, task := range remote {
			if !used[i] && task.Title == local.Title {
				used[i] = true
				found = true
				if task.TaskState() != local.TaskState() {
					return true
				}
				break
			}
		}
		if !found {
			return true
		}
	}
	return false
}
