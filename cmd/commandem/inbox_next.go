package main

// `commandem inbox --next` is the navigation-only walk over what is waiting on
// you: the existing inbox ranking merged with the existing stalled-session
// list and failing checks, each row carrying a short why. It adds no data
// source and writes nothing. The app's next-item shortcut and Home read the
// same --json so every shell sees one ordering. Ordering, wraparound and
// wording live in internal/nextitem (pure, tested); this file only gathers.
//
// MUTE: ack/snooze hide stalled and failing-check rows (they are per-project
// conditions the owner can mute). Approvals and plans IGNORE mute on purpose:
// each blocks a turn and the inbox has never applied mute to them. The JSON
// reports how many rows mute hid (`muted_count`); it counts stalled claude
// sessions and failing-check projects only, so it undercounts codex/gemini/
// local stalled rows and the PR summary row (which skips muted projects).

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/nextitem"
	"github.com/CommandemAI/commandem/internal/ownerask"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/snapshot"
)

// nextSources are the inputs, injectable so each can be made to fail in tests.
type nextSources struct {
	inbox    func(ctx context.Context, cutoff time.Time, noPRs bool) ([]inboxItem, map[string]error)
	snapshot func(ctx context.Context) (*snapshot.Snapshot, error)
	state    func() *State
	agents   func(snap *snapshot.Snapshot, st *State, now time.Time) []StalledSession
	// ownerSteps enriches owner-step rows with their Mission, note and chat
	// anchor. nil reads the real roadmaps.
	ownerSteps func(now time.Time) []rules.OwnerStep
}

func realNextSources() nextSources {
	return nextSources{
		inbox: func(ctx context.Context, cutoff time.Time, noPRs bool) ([]inboxItem, map[string]error) {
			return gatherInboxStatus(ctx, cutoff, "", noPRs)
		},
		snapshot: snapshot.Fetch,
		state: func() *State {
			st, _ := loadState()
			if st == nil {
				st = &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
			}
			return st
		},
		agents: collectStalledAgents,
	}
}

// waitingResult is everything the verb reports.
type waitingResult struct {
	Items      []nextitem.Item
	Sources    map[string]nextitem.Source
	MutedCount int
	// OutOfWorkspace counts waiting items hidden by the active workspace.
	OutOfWorkspace int
}

// errText is a short, redacted error description safe to print or emit.
func errText(err error) string {
	return clipLine(secrets.Apply(err.Error()), 120)
}

func okSource(n int) nextitem.Source { return nextitem.Source{Status: nextitem.SourceOK, Count: n} }

func errSource(err error) nextitem.Source {
	return nextitem.Source{Status: nextitem.SourceError, Error: errText(err)}
}

// gatherWaiting gathers the merged, ordered list. Killed runs are left out:
// every kill is the owner's own action (see urgencyKilled), an FYI rather than
// something waiting on a decision. A source that cannot be read is reported in
// Sources and is never silently an empty list.
func gatherWaiting(ctx context.Context, src nextSources, cutoff time.Time, noPRs bool) waitingResult {
	res := waitingResult{Sources: map[string]nextitem.Source{}}
	ctx, hiddenN := withInboxHiddenCounter(ctx)
	raw, errs := src.inbox(ctx, cutoff, noPRs)
	res.OutOfWorkspace = *hiddenN
	approvalRows, runRows, recoveryRows := 0, 0, 0
	now := time.Now()
	inbox := []nextitem.Item{}
	for _, it := range raw {
		if it.PrivacyRecovery != nil {
			recoveryRows++
		}
		switch it.Kind {
		case "approval":
			approvalRows++
		case "plan", "blocked", "run", "killed":
			runRows++
		}
		tier, ok := nextitem.InboxTier(it.Kind, it.Detail)
		if !ok {
			continue
		}
		// Titles can carry task text or a command: redact and bound them. An
		// approval's Title is "<tool>: <command>"; only the tool name goes in
		// the reason, the (redacted, bounded) command goes in Detail.
		title, detail := clipLine(secrets.Apply(it.Title), 80), ""
		if it.Kind == "approval" {
			tool, cmd, found := strings.Cut(it.Title, ": ")
			title = clipLine(secrets.Apply(tool), 40)
			if found {
				detail = clipLine(secrets.Apply(cmd), 200)
			}
		}
		reason, rk := nextitem.InboxReason(it.Kind, title, it.Detail, it.Age)
		if it.Failure != nil {
			tier = nextitem.TierBlocked
			reason = it.Failure.Message
			detail = it.Failure.Message
			if it.Count > 1 {
				reason = fmt.Sprintf("%d runs: %s", it.Count, reason)
			}
		}
		id := it.Kind + ":" + it.Project + ":" + it.Ref
		if it.GroupID != "" {
			id = it.Kind + ":group:" + it.GroupID
		}
		var stepFields func(*nextitem.Item)
		if it.Kind == kindOwnerStep {
			// The reason is the step's own title; its note, Mission and chat
			// anchor ride along as additive fields (redacted and bounded).
			reason, rk, detail = clipLine(secrets.Apply(it.Title), 120), nextitem.ReasonWaitingOnYou, ""
			stepFields = ownerStepFields(src, it, now)
		}
		inbox = append(inbox, nextitem.Item{
			ID: id, Source: "inbox", Kind: it.Kind, Tier: tier,
			Project: it.Project, Urgency: it.Urgency, Reason: reason, ReasonKind: rk,
			Failure: it.Failure, Count: it.Count, RunIDs: it.RunIDs, Age: it.Age, Detail: detail, Ref: it.Ref, Action: it.Action, URL: it.URL, Node: it.Node,
		})
		if stepFields != nil {
			stepFields(&inbox[len(inbox)-1])
		}
	}
	for _, name := range []string{"approvals", "runs", "privacy_recovery"} {
		n := approvalRows
		if name == "runs" {
			n = runRows
		} else if name == "privacy_recovery" {
			n = recoveryRows
		}
		if err := errs[name]; err != nil {
			res.Sources[name] = errSource(err)
		} else {
			res.Sources[name] = okSource(n)
		}
	}

	// Scope failures are independent of readable approval/run stores.
	for name, err := range errs {
		if name != "approvals" && name != "runs" && err != nil {
			res.Sources[name] = errSource(err)
		}
	}

	others, checks, attn := []nextitem.Item{}, []nextitem.Item{}, []nextitem.Item{}
	prTotal, stalledRows := 0, 0
	snap, err := src.snapshot(ctx)
	if err != nil {
		res.Sources["snapshot"] = errSource(err)
		res.Sources["stalled"] = errSource(fmt.Errorf("needs the project snapshot: %w", err))
	} else {
		st := src.state()
		now := time.Now()
		rows := collectStalled(snap, st, now)
		rows = append(rows, src.agents(snap, st, now)...)
		for _, s := range rows {
			// A finished reply that asked nothing is a quiet "your turn", not
			// an inbox item (rules.Bucket files it under Active), so Bridge
			// and the Inbox agree. A reply that ASKS is added below.
			if s.State == rules.StateIdleAfterReply {
				continue
			}
			stalledRows++
			srcName := s.Source
			if srcName == "" {
				srcName = "claude"
			}
			others = append(others, nextitem.Item{
				ID:     "stalled:" + s.Project + ":" + srcName + ":" + s.SessionID,
				Source: "stalled", Kind: "stalled", Tier: nextitem.TierStalled, Project: s.Project,
				Urgency: nextitem.StalledUrgency(s.State),
				Reason:  s.Reason, ReasonKind: s.ReasonKind,
				Age: s.Idle, Ref: s.SessionID, Action: s.Suggestion,
			})
		}
		for _, p := range snap.Projects {
			if !p.AttentionExcluded && rules.AsksOwner(p) {
				if muted, _ := isMuted(p, st, now); !muted {
					stalledRows++
					idle := formatDuration(rules.StallElapsed(p))
					others = append(others, nextitem.Item{
						ID:     "asked:" + p.Name,
						Source: "stalled", Kind: "stalled", Tier: nextitem.TierBlocked, Project: p.Name,
						Urgency: nextitem.UrgencyStalledIdleReply,
						Reason:  nextitem.AskedReason(idle), ReasonKind: nextitem.ReasonWaitingOnYou,
						Age: idle, Action: rules.Suggest(p),
						// Go to chat: the last assistant message asks; show its
						// question (and options as chips) on the row.
						Anchor: rules.AnchorLastAsk,
						// A project can have several chats (Claude, Codex, ...):
						// the saved tail lets the app mark only the tab whose
						// transcript contains the asking message.
						AskExcerpt: ownerask.Excerpt(p.Claude.LastAssistantTail),
					}.WithAsked(askedForRow(p.Claude.LastAssistantTail)))
				}
			}
			if muted, _ := isMuted(p, st, now); muted {
				if rules.SessionState(p, now) != rules.StateParked {
					res.MutedCount++
				}
				if rules.FailingChecks(p) {
					res.MutedCount++
				}
				continue
			}
			// A project excluded from attention (a research fixture, or a
			// registration in a temp or missing folder) never needs you:
			// raw FailingChecks used to ignore that, so the Needs you list
			// disagreed with the attention bucket the sidebar reads.
			if p.AttentionExcluded {
				continue
			}
			if rules.FailingChecks(p) {
				n := 0
				for _, c := range p.CheckResults {
					if !c.OK && !c.Acknowledged {
						n++
					}
				}
				checks = append(checks, nextitem.Item{
					ID: "check:" + p.Name, Source: "snapshot", Kind: "check", Tier: nextitem.TierCheck,
					Project: p.Name, Urgency: 50, Reason: nextitem.CheckReason(n),
					ReasonKind: nextitem.ReasonWaitingOnYou, Action: "commandem check " + p.Name,
				})
			}
			if p.GH != nil {
				prTotal += p.GH.AwaitingMyReview
			}
			// Every project the attention bucket flags is a Needs you row,
			// so the sidebar, Home and the badge are one set. Failing checks
			// have their own row above; the rest (an error, broken links, a
			// workbench to land, a down monitor ...) were invisible here.
			if reason := rules.AttentionReason(p); reason != rules.ReasonNone && reason != rules.ReasonKilled && !rules.FailingChecks(p) {
				attn = append(attn, nextitem.Item{
					ID: "attention:" + p.Name, Source: "snapshot", Kind: "attention", Tier: nextitem.TierCheck,
					Project: p.Name, Urgency: rules.Urgency(p), Reason: attentionSentence(reason),
					ReasonKind: nextitem.ReasonWaitingOnYou, Action: "commandem status",
				})
			}
		}
		res.Sources["snapshot"] = okSource(len(snap.Projects))
		res.Sources["stalled"] = okSource(stalledRows)
	}
	// With the PR fan-out skipped the inbox holds no PR rows, so the snapshot's
	// cached per-repo "awaiting my review" counts stand in as ONE fleet-wide
	// row. (review_total is not a PR count: it is the PR-less inbox size, whose
	// rows are already listed individually.) With the fan-out on, the inbox
	// lists each PR itself.
	if noPRs && prTotal > 0 {
		others = append(others, nextitem.Item{
			ID: "review:prs", Source: "snapshot", Kind: "review", Tier: nextitem.TierReview,
			Urgency: 60, Reason: nextitem.PRReason(prTotal), ReasonKind: nextitem.ReasonWaitingOnYou,
			Action: "commandem reviews",
		})
	}
	// Finished/failed run rows for a project the snapshot does not list (an
	// agent-workbench lane, hidden by default like in status and Home, or an
	// unregistered project) cannot be opened as a project, so the walk skips
	// them; the inbox still lists them. Decisions (approvals, plans, blocked
	// asks) are never skipped. Only applied when the snapshot was readable.
	if snap != nil && err == nil {
		visible := map[string]bool{}
		for _, p := range snap.Projects {
			visible[p.Name] = true
		}
		kept := inbox[:0:0]
		for _, it := range inbox {
			if it.Kind == "run" && it.Node == "" && it.Project != "" && !visible[it.Project] {
				continue
			}
			kept = append(kept, it)
		}
		inbox = kept
	}
	merged := nextitem.Merge(inbox, others)
	// An attention row stands only for a project with no other row: a stalled
	// session, an approval or a failing check already says why it needs you.
	listed := map[string]bool{}
	for _, it := range merged {
		listed[it.Project] = true
	}
	for _, c := range checks {
		listed[c.Project] = true
	}
	for _, a := range attn {
		if !listed[a.Project] {
			checks = append(checks, a)
		}
	}
	res.Items = nextitem.FoldChecks(merged, checks)
	return res
}

func cmdInboxNext(asJSON, noPRs bool, after, sinceStr string) int {
	cutoff := time.Now().Add(-48 * time.Hour)
	if sinceStr != "" {
		d, err := time.ParseDuration(sinceStr)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: --since: %v\n", err)
			return 2
		}
		cutoff = time.Now().Add(-d)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res := gatherWaiting(ctx, realNextSources(), cutoff, noPRs)
	return emitNext(res, asJSON, after)
}

// nextPayload is the --json body: pure so the contract is testable.
func nextPayload(res waitingResult, after string) map[string]any {
	item, idx, total, ok := nextitem.After(res.Items, after)
	line := nextitem.LineFor(idx, total, item.Reason, nextitem.Failed(res.Sources))
	var next any // null when nothing is waiting
	if ok {
		next = item
	}
	out := map[string]any{
		"next": next, "index": idx, "total": total, "line": line, "items": res.Items,
		"sources": res.Sources, "muted_count": res.MutedCount,
		// Additive: waiting items hidden by the active workspace (0 when none).
		"out_of_workspace": res.OutOfWorkspace,
	}
	if res.OutOfWorkspace > 0 {
		out["line"] = nextLineWithHidden(line, total, res.OutOfWorkspace)
	}
	if after != "" {
		found := false
		for _, it := range res.Items {
			if it.ID == after {
				found = true
				break
			}
		}
		out["after_found"] = found
	}
	return out
}

// emitNext prints the result. The exit code is 0 whatever the sources' state:
// a broken source is reported in the output (and the line), not by failing.
func emitNext(res waitingResult, asJSON bool, after string) int {
	payload := nextPayload(res, after)
	if asJSON {
		return emitJSON(payload)
	}
	fmt.Println(payload["line"])
	if item, ok := payload["next"].(nextitem.Item); ok {
		fmt.Printf("  %s  %s\n", item.Project, item.Kind)
		if item.Action != "" {
			fmt.Printf("  -> %s\n", item.Action)
		}
	}
	return 0
}

// nextLineWithHidden appends the out-of-workspace disclosure to the one-line
// summary Home and the quick-jump read.
func nextLineWithHidden(line string, total, hidden int) string {
	if total == 0 {
		return fmt.Sprintf("Nothing waiting in this workspace (%d more in other workspaces).", hidden)
	}
	return fmt.Sprintf("%s (%d more in other workspaces)", line, hidden)
}

// attentionSentence words an attention reason as a plain sentence (the
// Needs you row's text). Closed set: an unknown reason reads generically.
func attentionSentence(r rules.Reason) string {
	switch r {
	case rules.ReasonMonitorDown:
		return "a monitored endpoint is down"
	case rules.ReasonVulnCritical:
		return "a critical dependency vulnerability was found"
	case rules.ReasonCodeScan:
		return "a high-severity code issue was found"
	case rules.ReasonLinks:
		return "broken links were found"
	case rules.ReasonInstructions:
		return "an agent instruction file changed and is waiting for your review"
	case rules.ReasonBudget:
		return "an agent run is near or over its budget"
	case rules.ReasonAgentPlan:
		return "an agent plan is waiting for approval"
	case rules.ReasonReview:
		return "a pull request is waiting for your review"
	case rules.ReasonError:
		return "the last run ended with an error"
	case rules.ReasonFinishedRun:
		return "a run finished and needs your review"
	case rules.ReasonWorkbench:
		return "finished workbench work is waiting to be landed"
	default:
		return "needs your attention"
	}
}

// ownerStepFields returns the enrichment for one owner-step inbox row.
func ownerStepFields(src nextSources, it inboxItem, now time.Time) func(*nextitem.Item) {
	lookup := src.ownerSteps
	if lookup == nil {
		lookup = func(now time.Time) []rules.OwnerStep {
			steps, _, _ := collectOwnerSteps("", false, now)
			return steps
		}
	}
	return func(out *nextitem.Item) {
		out.Category = rules.CategoryYourSteps
		out.Note = clipLine(secrets.Apply(it.Detail), 400)
		for _, s := range lookup(now) {
			ref := s.TaskID
			if ref == "" {
				ref = fmt.Sprintf("%s#%d", s.MissionID, s.TaskIndex)
			}
			if s.Project == it.Project && ref == it.Ref {
				out.MissionID, out.MissionTitle = s.MissionID, s.MissionTitle
				out.ChatSession, out.Anchor = s.ChatSession, s.Anchor
				out.AskExcerpt, out.AskExcerptAt, out.AnchorNote = s.AskExcerpt, s.AskExcerptAt, s.AnchorNote
				out.StepKind, out.AnsweredAt = s.StepKind, s.AnsweredAt
				out.AnswerExcerpt = clipLine(secrets.Apply(s.AnswerExcerpt), 400)
				out.AnswerStatus, out.AnswerNote = s.AnswerStatus, s.AnswerNote
				return
			}
		}
	}
}

// askedForRow is rules.AskedQuestion with every string redacted and bounded
// for the wire (the tail can quote a command or a key).
func askedForRow(tail string) (string, []string) {
	q, opts := rules.AskedQuestion(tail)
	for i := range opts {
		opts[i] = clipLine(secrets.Apply(opts[i]), 120)
	}
	if len(opts) > 8 {
		opts = opts[:8]
	}
	return clipLine(secrets.Apply(q), 160), opts
}
