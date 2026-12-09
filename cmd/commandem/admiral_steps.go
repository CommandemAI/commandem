package main

// `commandem admiral steps|asked|relay|register`: the Admiral resolves every
// owner step (Mission m-e35424b8, owner decision 2026-11-26). Gathering, order
// and the relay flow are deterministic Go in internal/admiral and
// internal/ownerask; this file is wiring. The app posts what `steps` returns
// and records the post with `asked`; nothing here calls a model.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/admiral"
	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/ownerask"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/support"
)

// admiralRegisteredName is the stable @name agents use to reach the Admiral.
const admiralRegisteredName = "admiral"

// admiralPanelKeySuffix ends the preference key of the app's Admiral chat
// namespace (host + "\x01admiral", menubar AdmiralTab.ensureNamespace).
const admiralPanelKeySuffix = "\x01admiral"

// admiralChatDir is the working directory whose transcripts hold the Admiral
// chat: the host project (the one that files the Admiral's own steps).
func admiralChatDir() string {
	configs, err := registry.Load()
	if err != nil {
		return ""
	}
	want := admiralStepProject()
	for _, c := range configs {
		if c.Name == want {
			return c.WorkingDir
		}
	}
	return ""
}

func admiralSteps(jsonOut bool) int {
	now := time.Now()
	open, _, errs, code := collectOwnerStepsAll("", false, now)
	if code != 0 {
		return code
	}
	q := admiral.BuildStepQueueActive(open, now, admiral.Label, admiralStrandedLookup(), projectLastActivity())
	annotateIncomplete(&q)
	if jsonOut {
		view := admiralAlertProjection(now)
		type withAlerts struct {
			admiral.StepQueue
			Alerts      []admiral.LiveAlert `json:"alerts"`
			HiddenCount int                 `json:"hidden_count"`
			Hidden      []admiral.AlertItem `json:"hidden"`
		}
		out := map[string]any{"admiral_steps": withAlerts{
			StepQueue: q, Alerts: view.Visible, HiddenCount: view.HiddenCount(), Hidden: view.Hidden,
		}}
		if len(errs) > 0 {
			out["source_errors"] = errs
		}
		return emitJSON(out)
	}
	if q.Count == 0 {
		fmt.Println("No owner steps waiting.")
	}
	for _, r := range q.Steps {
		fmt.Printf("%-10s %-12s %-9s %-8s %s\n", r.TaskID, r.Project, r.Status, r.Kind, r.Title)
		if r.Stranded != "" {
			fmt.Printf("           note: %s\n", r.Stranded)
		}
		if r.Incomplete != "" {
			fmt.Printf("           note: %s\n", r.Incomplete)
		}
		if r.Stale != "" {
			fmt.Printf("           note: %s\n", r.Stale)
		}
	}
	if q.NextID != "" {
		fmt.Printf("Next to ask: %s\n", q.NextID)
	}
	for name, e := range errs {
		fmt.Fprintf(os.Stderr, "commandem: could not read the roadmap of %s: %s\n", name, e)
	}
	return 0
}

// findAdmiralPost returns the uuid of the newest user turn in the Admiral chat
// transcript that carries the step's post marker (or, with a uuid, checks the
// turn exists).
func findAdmiralPost(dir, sid, taskID, wantUUID string) (string, error) {
	path, ok := claude.SessionPath(dir, sid)
	if !ok {
		return "", fmt.Errorf("the Admiral chat transcript was not found under %s", dir)
	}
	turns, err := claude.VisibleTranscriptTail(path, 0, 8<<20)
	if err != nil {
		return "", err
	}
	marker := strings.ToLower(admiral.StepMarkPrefix + taskID + "]")
	for i := len(turns) - 1; i >= 0; i-- {
		t := turns[i]
		if wantUUID != "" {
			if t.UUID == wantUUID {
				return t.UUID, nil
			}
			continue
		}
		if t.Role == "user" && t.UUID != "" && strings.Contains(strings.ToLower(t.Text), marker) {
			return t.UUID, nil
		}
	}
	if wantUUID != "" {
		return "", fmt.Errorf("anchor %s is not in the Admiral chat transcript", wantUUID)
	}
	return "", fmt.Errorf("the post for step %s is not in the Admiral chat transcript yet; retry in a moment", taskID)
}

// admiralPostMention returns when the step's marker last appears anywhere in
// the Admiral chat transcript, as a user turn or embedded in a tool result
// (the mid-turn delivery Claude Code folds into the running turn). A zero time
// with ok false means the marker is not there. It reads one bounded tail.
func admiralPostMention(dir, sid, taskID string) (time.Time, bool) {
	at, _, ok := admiralPostMentionLine(dir, sid, taskID)
	return at, ok
}

// admiralPostMentionLine is admiralPostMention plus the uuid of the newest
// transcript record that carries the marker.
func admiralPostMentionLine(dir, sid, taskID string) (time.Time, string, bool) {
	path, ok := claude.SessionPath(dir, sid)
	if !ok {
		return time.Time{}, "", false
	}
	f, err := os.Open(path)
	if err != nil {
		return time.Time{}, "", false
	}
	defer f.Close()
	const window = 8 << 20
	info, err := f.Stat()
	if err != nil {
		return time.Time{}, "", false
	}
	start := int64(0)
	if info.Size() > window {
		start = info.Size() - window
	}
	buf := make([]byte, info.Size()-start)
	if _, err := f.ReadAt(buf, start); err != nil && !errors.Is(err, io.EOF) {
		return time.Time{}, "", false
	}
	marker := strings.ToLower(admiral.StepMarkPrefix + taskID + "]")
	var newest time.Time
	uuid := ""
	found := false
	for _, line := range strings.Split(string(buf), "\n") {
		if !strings.Contains(strings.ToLower(line), marker) {
			continue
		}
		found = true
		var rec struct {
			Timestamp string `json:"timestamp"`
			UUID      string `json:"uuid"`
		}
		if json.Unmarshal([]byte(line), &rec) == nil {
			if at, err := time.Parse(time.RFC3339, rec.Timestamp); err == nil && !at.Before(newest) {
				newest = at
				if rec.UUID != "" {
					uuid = rec.UUID
				}
			}
		}
	}
	return newest, uuid, found
}

// findAdmiralEmbeddedPost anchors a step whose post reached the Admiral chat
// inside a tool result (a mid-turn delivery), where no user turn carries the
// marker. The anchor is the newest visible turn at or before the mention, else
// the record itself, so the owner's reply is still the first user turn after it.
func findAdmiralEmbeddedPost(dir, sid, taskID string) (string, bool) {
	at, uuid, ok := admiralPostMentionLine(dir, sid, taskID)
	if !ok || uuid == "" {
		return "", false
	}
	if path, found := claude.SessionPath(dir, sid); found {
		if turns, err := claude.VisibleTranscriptTail(path, 0, 8<<20); err == nil {
			best := ""
			for _, t := range turns {
				if t.UUID == uuid {
					return uuid, true
				}
				if t.UUID != "" && !t.TS.IsZero() && !t.TS.After(at) {
					best = t.UUID
				}
			}
			if best != "" {
				return best, true
			}
		}
	}
	return uuid, true
}

// admiralChatSession resolves the registered @admiral chat to its session.
func admiralChatSession() string {
	b, err := announce.LookupName(admiralRegisteredName)
	if err != nil {
		return ""
	}
	ledger, err := chatlanes.Read(support.InspectionPath("chat_processes.json"))
	if err != nil {
		return ""
	}
	for _, l := range ledger.Lanes {
		if l.Project != nil && l.PreferenceKey != nil && l.SessionID != nil &&
			*l.Project == b.Project && announce.SameLaneKey(*l.PreferenceKey, b.PreferenceKey) {
			return *l.SessionID
		}
	}
	return ""
}

// admiralStrandedLookup finds, for the step that would be asked next, when its
// marker last reached the Admiral chat transcript. It reads the transcript only
// for pending candidates, in queue order, and only when the @admiral name
// resolves to a chat with a session.
func admiralStrandedLookup() admiral.StrandedPost {
	sid, dir := admiralChatSession(), admiralChatDir()
	if sid == "" || dir == "" {
		return nil
	}
	return func(r admiral.StepRow) (time.Time, bool) {
		return admiralPostMention(dir, sid, r.TaskID)
	}
}

// admiralStrandedAsks feeds T12: owner steps whose post is already in the
// Admiral chat transcript yet were never recorded as asked. The queue skips
// them (bounded retry) so the rest of the owner steps are not held; T12 keeps
// them visible. Read-only, nothing here writes.
func admiralStrandedAsks() ([]rules.AdmStrandedAsk, error) {
	now := time.Now()
	open, _, _, code := collectOwnerStepsAll("", false, now)
	if code != 0 {
		return nil, fmt.Errorf("owner steps could not be read")
	}
	lookup := admiralStrandedLookup()
	if lookup == nil {
		return nil, nil
	}
	q := admiral.BuildStepQueueActive(open, now, admiral.Label, lookup, projectLastActivity())
	var out []rules.AdmStrandedAsk
	for _, r := range q.Steps {
		if r.Status != admiral.StepPending {
			continue
		}
		if r.Stranded != "" {
			if at, ok := lookup(r); ok {
				out = append(out, rules.AdmStrandedAsk{Project: r.Project, StepID: r.ID, Title: r.Title, PostedAt: at})
			}
			continue
		}
		if r.ID == q.NextID {
			// Inside the grace: not yet skipped, but reported so the trigger
			// can stay quiet exactly until the grace passes.
			if at, ok := lookup(r); ok {
				out = append(out, rules.AdmStrandedAsk{Project: r.Project, StepID: r.ID, Title: r.Title, PostedAt: at})
			}
		}
	}
	return out, nil
}

func admiralAsked(args []string, anchor, chat string, jsonOut bool) int {
	bad := func(format string, a ...any) int {
		fmt.Fprintf(os.Stderr, "commandem: "+format+"\n", a...)
		return 2
	}
	if len(args) < 2 {
		return bad("admiral asked needs the owner step id")
	}
	if strings.TrimSpace(anchor) == "" {
		return bad("admiral asked needs --anchor (the posted message's uuid, or latest)")
	}
	if strings.TrimSpace(chat) == "" {
		return bad("admiral asked needs --chat (the Admiral chat's address)")
	}
	if ownerStepsUnattended() {
		fmt.Fprintln(os.Stderr, "commandem: admiral asked is refused inside an unattended agent run or a plugin; the app records it when it posts a step.")
		return 1
	}
	now := time.Now()
	step, code := findOwnerStep(args[1], "", now)
	if code != 0 {
		return code
	}
	agent, sid := ownerask.LookupSession(chat)
	if sid == "" {
		// The address the app passed went stale (a relaunch gives the chat a
		// new one); the registered @admiral binding still names the chat.
		if reg := admiralChatSession(); reg != "" {
			agent, sid = "claude", reg
		}
	}
	if sid == "" {
		fmt.Fprintf(os.Stderr, "commandem: the chat %s is not in the lane ledger; no step was changed.\n", chat)
		return 1
	}
	if agent != "claude" {
		fmt.Fprintf(os.Stderr, "commandem: the Admiral chat must be a Claude chat to detect your answer (got %q); no step was changed.\n", agent)
		return 1
	}
	dir := admiralChatDir()
	if dir == "" {
		fmt.Fprintf(os.Stderr, "commandem: the Admiral host project %q is not registered; no step was changed.\n", admiralStepProject())
		return 1
	}
	want := strings.TrimPrefix(strings.TrimSpace(anchor), ownerask.AnchorPrefix)
	if want == "latest" {
		want = ""
	}
	uuid, err := findAdmiralPost(dir, sid, step.TaskID, want)
	if err != nil && want == "" {
		// The post can arrive inside a tool result (a mid-turn delivery), never
		// as a user turn; record it from there so the queue stops naming it.
		if emb, ok := findAdmiralEmbeddedPost(dir, sid, step.TaskID); ok {
			uuid, err = emb, nil
		}
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	p, c := resolveProject(step.Project)
	if p == nil {
		return c
	}
	if rc := guardWriteTarget(p.WorkingDir, p.Name, false); rc != 0 {
		return rc
	}
	release, err := registry.LockRoadmap(p.WorkingDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: lock roadmap: %v\n", err)
		return 1
	}
	defer release()
	cfg, err := registry.LoadManifest(p.WorkingDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	missions := cfg.Missions
	mi, ti := step.MissionIndex-1, step.TaskIndex-1
	if mi < 0 || mi >= len(missions) || ti < 0 || ti >= len(missions[mi].Tasks) ||
		missions[mi].Id != step.MissionID || missions[mi].Tasks[ti].Id != step.TaskID {
		fmt.Fprintln(os.Stderr, "commandem: the roadmap changed while recording the ask; nothing was written. Try again.")
		return 1
	}
	t := &missions[mi].Tasks[ti]
	if t.AskedBy != rules.AskedByAdmiral {
		t.AskedBy = rules.AskedByAdmiral
		t.OrigChatSession, t.OrigAnchor = t.ChatSession, t.Anchor
		if t.ChatSession != "" {
			_, t.OrigSessionID = ownerask.LookupSession(t.ChatSession)
		}
		if t.OrigSessionID == "" {
			// The address may be stale by now (an app relaunch); the session
			// recorded at creation still names the lane.
			t.OrigSessionID = t.ChatSessionID
		}
	}
	t.ChatSession, t.Anchor = chat, ownerask.AnchorPrefix+uuid
	if err := registry.WriteRoadmap(p.WorkingDir, registry.Roadmap{Campaigns: cfg.Campaigns, Missions: missions}); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: write roadmap: %v\n", err)
		return 1
	}
	if jsonOut {
		return emitJSON(map[string]any{"admiral_asked": map[string]any{
			"step_id": step.ID(), "chat": chat, "anchor": t.Anchor, "origin": t.OrigChatSession}})
	}
	fmt.Printf("%s asked: %s (%s)\n", admiral.Label, step.Title, step.Project)
	return 0
}

// RelayRow is one entry of `admiral relay --json`.
type relayRow struct {
	StepID      string `json:"step_id"`
	Project     string `json:"project"`
	Title       string `json:"title"`
	Lane        string `json:"lane,omitempty"`
	Status      string `json:"status"`
	Attempts    int    `json:"attempts"`
	DeliveredAt string `json:"delivered_at,omitempty"`
	Error       string `json:"error,omitempty"`
}

func relayDeps() ownerask.RelayDeps {
	var routed map[string]bool
	return ownerask.RelayDeps{
		Now:            time.Now,
		ProcessMatches: admiralProcessMatches,
		Lanes: func() chatlanes.Snapshot {
			snap, _ := chatlanes.Read(support.InspectionPath("chat_processes.json"))
			return snap
		},
		Stage: announce.Write,
		Routed: func(id string) bool {
			if routed == nil {
				routed = map[string]bool{}
				entries, _, _ := announce.ReadArchive(announce.ArchiveStaged)
				for _, e := range entries {
					if e.Reason != announce.ArchiveRouted {
						continue
					}
					var rec struct {
						ID string `json:"id"`
					}
					if json.Unmarshal(e.Record, &rec) == nil && rec.ID != "" {
						routed[rec.ID] = true
					}
				}
			}
			return routed[id]
		},
		Staged: func(id string) bool {
			recs, _ := announce.List()
			for _, r := range recs {
				if r.ID == id {
					return true
				}
			}
			return false
		},
		Unstage: func(id string) { _ = announce.RemoveArchived(id, announce.ArchiveExpired) },
		NewID:   newAnnounceID,
	}
}

// admiralRelayRun detects answers (which records the relay entries), sends each
// undelivered answer to its lane, persists the outcome and prunes delivered
// entries whose step is gone. With dry it only reports what is pending.
func admiralRelayRun(dry bool) ([]relayRow, int) {
	now := time.Now()
	open, closed, _, code := collectOwnerStepsAll("", true, now)
	if code != 0 {
		return nil, code
	}
	if !dry {
		// Empty steps go back to the lane that raised them (bounded).
		returnEmptySteps(admiral.BuildStepQueue(open, now, admiral.Label), liveReturnDeps())
	}
	live := map[string]bool{}
	for _, s := range append(append([]rules.OwnerStep{}, open...), closed...) {
		live[s.ID()] = true
	}
	side := ownerask.ReadAnswers()
	ids := make([]string, 0, len(side.Answers))
	for id, e := range side.Answers {
		if e.Relay != nil && e.Relay.DeliveredAt == "" {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	rows := []relayRow{}
	updated := map[string]ownerask.RelayEntry{}
	deps := relayDeps()
	for _, id := range ids {
		r := *side.Answers[id].Relay
		status := "pending"
		errText := ""
		if !dry {
			res := ownerask.RunRelayEntry(deps, &r)
			status, errText = res.Status, res.Error
			updated[id] = r
		}
		lane := r.Lane
		if r.SentTo != "" {
			lane = r.SentTo
		}
		rows = append(rows, relayRow{StepID: id, Project: r.Project, Title: r.Title, Lane: lane, Status: status,
			Attempts: r.Attempts, DeliveredAt: r.DeliveredAt, Error: errText})
	}
	if !dry {
		_ = ownerask.MutateAnswers(func(f *ownerask.AnswersFile) bool {
			changed := false
			for id, r := range updated {
				if cur, ok := f.Answers[id]; ok && cur.Relay != nil {
					rr := r
					cur.Relay = &rr
					f.Answers[id] = cur
					changed = true
				}
			}
			for id, e := range f.Answers {
				if e.Relay != nil && e.Relay.DeliveredAt != "" && !live[id] {
					delete(f.Answers, id)
					changed = true
				}
			}
			return changed
		})
	}
	return rows, 0
}

// admiralRelayHandled records a relay as delivered out of band.
func admiralRelayHandled(id, note string, jsonOut bool) int {
	if ownerStepsUnattended() {
		fmt.Fprintln(os.Stderr, "commandem: admiral relay --handled is refused inside an unattended agent run or a plugin; settling a relay is the owner's call.")
		return 1
	}
	if strings.TrimSpace(note) == "" {
		fmt.Fprintln(os.Stderr, "commandem: admiral relay --handled needs --note saying how the lane was told.")
		return 2
	}
	by := strings.TrimSpace(os.Getenv("COMMANDEM_CHAT_ADDRESS"))
	if by == "" {
		by = "terminal"
	}
	stepID, rec, err := ownerask.MarkHandled(strings.TrimSpace(id), by, strings.TrimSpace(note), time.Now())
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if jsonOut {
		return emitJSON(map[string]any{"admiral_relay_handled": map[string]any{
			"step_id": stepID, "handled_by": rec.HandledBy, "handled_at": rec.HandledAt, "note": rec.HandledNote}})
	}
	fmt.Printf("Relay for %s settled out of band (%s).\n", stepID, rec.HandledNote)
	return 0
}

func admiralRelay(dry, jsonOut bool) int {
	if ownerStepsUnattended() {
		fmt.Fprintln(os.Stderr, "commandem: admiral relay is refused inside an unattended agent run or a plugin; it sends notes to lanes.")
		return 1
	}
	rows, code := admiralRelayRun(dry)
	if code != 0 {
		return code
	}
	if jsonOut {
		return emitJSON(map[string]any{"admiral_relay": map[string]any{"relayed": rows, "dry_run": dry}})
	}
	if len(rows) == 0 {
		fmt.Println("No answered owner steps to relay.")
	}
	for _, r := range rows {
		fmt.Printf("%-10s %-12s %-9s %s %s\n", r.StepID, r.Project, r.Status, r.Title, r.Error)
	}
	return 0
}

// admiralRelayQuiet is the Lookout tick's hook: best effort, silent.
func admiralRelayQuiet() {
	if ownerStepsUnattended() {
		return
	}
	_, _ = admiralRelayRun(false)
}

// admiralAnsweredSteps feeds T11 from the relay records.
func admiralAnsweredSteps() ([]rules.AdmAnsweredStep, error) {
	return ownerask.UndeliveredAnswered(ownerask.ReadAnswers(), time.Now(), admiral.RelayGrace), nil
}

// admiralRegister binds the stable name @admiral to the Admiral chat's tab so
// `announce --to @admiral` reaches it. A name is create-only: a second tab
// cannot take it. A call from inside a chat lane is refused, so an agent cannot
// claim the name; the app (or the owner at a terminal) registers it.
func admiralRegister(chat string, jsonOut bool) int {
	if strings.TrimSpace(chat) == "" {
		fmt.Fprintln(os.Stderr, "commandem: admiral register needs --chat (the Admiral chat's address)")
		return 2
	}
	if ownerStepsUnattended() || strings.TrimSpace(os.Getenv("COMMANDEM_CHAT_ADDRESS")) != "" {
		fmt.Fprintln(os.Stderr, "commandem: admiral register is refused from inside a chat lane or an unattended run; the app registers the Admiral chat.")
		return 1
	}
	address := normalizeAnnounceAddress(chat)
	if !announce.ValidLaneAddress(address) {
		fmt.Fprintln(os.Stderr, "commandem: admiral register needs one exact provider@UUID ledger address; no name was changed.")
		return 2
	}
	ledger, err := chatlanes.Read(support.InspectionPath("chat_processes.json"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: read chat lane ledger: invalid or unreadable source; no name was changed.")
		return 1
	}
	var matches []chatlanes.Entry
	for _, l := range ledger.Lanes {
		if l.Address != nil && normalizeAnnounceAddress(*l.Address) == address {
			matches = append(matches, l)
		}
	}
	if len(matches) != 1 || matches[0].Project == nil || matches[0].PreferenceKey == nil || *matches[0].Project == "" || *matches[0].PreferenceKey == "" {
		fmt.Fprintln(os.Stderr, "commandem: the address must identify one unique tab with project and full preference key in the lane ledger; no name was changed.")
		return 1
	}
	want := announce.NameBinding{Name: admiralRegisteredName, Project: *matches[0].Project, PreferenceKey: *matches[0].PreferenceKey}
	b, err := announce.SetName(want)
	if err != nil && strings.HasSuffix(want.PreferenceKey, admiralPanelKeySuffix) {
		// The Admiral chat lives in its own panel namespace now; a binding made
		// while it was a strip tab (2026-11-27: tab:23) names a dead tab and
		// left @admiral and the step record pointing nowhere. Only the app's
		// own Admiral namespace may take the name over.
		b, err = announce.RebindName(want)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: register @%s: %v\n", admiralRegisteredName, err)
		return 1
	}
	if jsonOut {
		return emitJSON(map[string]any{"admiral_register": map[string]any{"name": b.Name, "project": b.Project, "preference_key": b.PreferenceKey}})
	}
	fmt.Printf("@%s reaches the %s chat (project %q).\n", b.Name, admiral.Label, b.Project)
	return 0
}

// adoptUnrecordedAdmiralPosts handles an owner step whose post reached the
// Admiral chat but was never recorded as asked (the record failed, or the
// queue skipped it as stranded). Its roadmap anchor still names the asking
// lane's chat, so detection read the wrong transcript (transcript_missing, or
// no reply ever found) and the owner's typed answer in the Admiral chat was
// never matched or relayed. Such a step is read as asked by the Admiral: its
// chat and anchor become the Admiral chat and the post, and the asking lane
// moves to the Orig* fields, exactly as `admiral asked` would have written.
// The copy is in memory; nothing is written to the roadmap.
func adoptUnrecordedAdmiralPosts(steps []rules.OwnerStep) []rules.OwnerStep {
	var pending []int
	for i, st := range steps {
		if st.TaskID != "" && st.AnsweredAt == "" && st.AskedBy != rules.AskedByAdmiral {
			pending = append(pending, i)
		}
	}
	if len(pending) == 0 {
		return steps
	}
	sid, dir := admiralChatSession(), admiralChatDir()
	if sid == "" || dir == "" {
		return steps
	}
	posts := admiralPostAnchors(dir, sid)
	if len(posts) == 0 {
		return steps
	}
	out := append([]rules.OwnerStep(nil), steps...)
	for _, i := range pending {
		uuid, ok := posts[strings.ToLower(out[i].TaskID)]
		if !ok {
			continue
		}
		st := out[i]
		st.AskedBy = rules.AskedByAdmiral
		st.OrigChatSession, st.OrigAnchor = st.ChatSession, st.Anchor
		if st.ChatSession != "" {
			_, st.OrigSessionID = ownerask.LookupSession(st.ChatSession)
		}
		if st.OrigSessionID == "" {
			st.OrigSessionID = st.ChatSessionID
		}
		st.ChatSession, st.Anchor = sid, ownerask.AnchorPrefix+uuid
		out[i] = st
	}
	return out
}

// admiralPostAnchors maps each owner step id (lower case) posted in the
// Admiral chat transcript to the anchor of its newest post: the visible turn
// at or before the mention, as findAdmiralEmbeddedPost picks it. One bounded
// read for all steps.
func admiralPostAnchors(dir, sid string) map[string]string {
	path, ok := claude.SessionPath(dir, sid)
	if !ok {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	const window = 8 << 20
	info, err := f.Stat()
	if err != nil {
		return nil
	}
	start := int64(0)
	if info.Size() > window {
		start = info.Size() - window
	}
	buf := make([]byte, info.Size()-start)
	if _, err := f.ReadAt(buf, start); err != nil && !errors.Is(err, io.EOF) {
		return nil
	}
	prefix := strings.ToLower(admiral.StepMarkPrefix)
	type mention struct {
		at   time.Time
		uuid string
	}
	found := map[string]mention{}
	for _, line := range strings.Split(string(buf), "\n") {
		low := strings.ToLower(line)
		j := strings.Index(low, prefix)
		if j < 0 {
			continue
		}
		var rec struct {
			Timestamp string `json:"timestamp"`
			UUID      string `json:"uuid"`
		}
		_ = json.Unmarshal([]byte(line), &rec)
		at, _ := time.Parse(time.RFC3339, rec.Timestamp)
		for ; j >= 0; j = strings.Index(low, prefix) {
			low = low[j+len(prefix):]
			end := strings.IndexByte(low, ']')
			if end <= 0 || end > 64 {
				continue
			}
			id := low[:end]
			if cur, ok := found[id]; !ok || !at.Before(cur.at) {
				found[id] = mention{at: at, uuid: rec.UUID}
			}
		}
	}
	if len(found) == 0 {
		return nil
	}
	var turns []claude.Turn
	if t, err := claude.VisibleTranscriptTail(path, 0, window); err == nil {
		turns = t
	}
	out := map[string]string{}
	for id, m := range found {
		if m.uuid == "" {
			continue
		}
		anchor := m.uuid
		best, visible := "", false
		for _, t := range turns {
			if t.UUID == m.uuid {
				visible = true
				break
			}
			if t.UUID != "" && !t.TS.IsZero() && !t.TS.After(m.at) {
				best = t.UUID
			}
		}
		if !visible && best != "" {
			anchor = best
		}
		out[id] = anchor
	}
	return out
}
