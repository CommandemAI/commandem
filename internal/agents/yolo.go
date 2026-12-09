package agents

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/agentpolicy"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/timedgrant"
)

// YOLO in the chat process (Mission m-9f0d252a, plan YO-3/YO-5).
//
// Authority is memory only: a gate is in YOLO because a grant was armed in
// this process from the owner's channel (spawn arguments or a stdin control
// line), never because of a file. The record in yolo_grants.json can only
// tighten: a missing, ended or unreadable record turns a live grant off.
// Expiry is checked from the in-memory deadline on every decision, and when
// a grant ends the gate is simply back on its own Custom auto path.

type yoloState struct {
	mu       sync.Mutex
	store    *timedgrant.Store
	now      func() time.Time
	grant    *timedgrant.Grant
	lastBeat time.Time
}

func newYOLOState(st *timedgrant.Store, now func() time.Time) *yoloState {
	if now == nil {
		now = time.Now
	}
	return &yoloState{store: st, now: now}
}

// yoloAdmitted mirrors approveAllAdmitted: an interactive Custom auto tab
// with a live owner, never an unattended run, an agent run or a plugin.
func yoloAdmitted(opts ChatOpts) bool {
	if !opts.InteractiveApproval || opts.Unattended || opts.Autonomy != AutonomyFull {
		return false
	}
	return strings.TrimSpace(os.Getenv("COMMANDEM_AGENT_RUN")) == "" &&
		strings.TrimSpace(os.Getenv("COMMANDEM_PLUGIN")) == ""
}

// arm turns a grant on in memory. The caller has already checked admission.
func (y *yoloState) arm(g timedgrant.Grant) error {
	if g.ID == "" {
		return errors.New("YOLO grant needs an id")
	}
	y.mu.Lock()
	defer y.mu.Unlock()
	y.grant, y.lastBeat = &g, y.now()
	return nil
}

// beat records the owner's presence for an until-I-leave grant.
func (y *yoloState) beat() {
	y.mu.Lock()
	y.lastBeat = y.now()
	y.mu.Unlock()
}

// off ends the grant now, in memory and in the record.
func (y *yoloState) off(reason string) {
	y.mu.Lock()
	g := y.grant
	y.grant = nil
	y.mu.Unlock()
	if g != nil && y.store != nil {
		_ = y.store.End(g.ID, reason)
	}
}

// check reports whether YOLO is live now and whether the publishing opt-in
// is. ended is non-empty exactly once, on the call that found it over.
func (y *yoloState) check() (live, publishing bool, ended string) {
	y.mu.Lock()
	defer y.mu.Unlock()
	if y.grant == nil {
		return false, false, ""
	}
	now := y.now()
	active, reason := y.grant.Status(now, y.lastBeat)
	if active && y.store != nil {
		rec, ok := y.record(y.grant.ID)
		switch {
		case !ok:
			active, reason = false, timedgrant.EndOwnerOff
		case rec.EndedAt != nil:
			active, reason = false, rec.EndReason
		}
	}
	if !active {
		if reason == "" {
			reason = timedgrant.EndOwnerOff
		}
		id := y.grant.ID
		y.grant = nil
		if y.store != nil {
			_ = y.store.End(id, reason)
		}
		return false, false, reason
	}
	return true, y.grant.PublishingActive(now, y.lastBeat), ""
}

func (y *yoloState) record(id string) (timedgrant.Grant, bool) {
	doc, err := y.store.Load()
	if err != nil {
		return timedgrant.Grant{}, false
	}
	for _, g := range doc.Grants {
		if g.ID == id {
			return g, true
		}
	}
	return timedgrant.Grant{}, false
}

// yoloEndNotice is the transcript line when a grant ends.
func yoloEndNotice(reason string) string {
	return strings.ReplaceAll(agentpolicy.YOLOLabels()["notice_end"], "{reason}", reason)
}

// yoloLine is the app's control line on the chat process's stdin, the same
// owner channel approval decisions use. The approval socket never carries it.
type yoloLine struct {
	Type  string           `json:"type"` // "yolo"
	Op    string           `json:"op"`   // "on" | "off" | "beat"
	Grant timedgrant.Grant `json:"grant"`
}

// handleYOLOLine applies one control line. It returns false when line is not
// a YOLO line. "on" needs admission and a matching record (the record cannot
// grant, but a missing one means the owner's grant was not written).
func handleYOLOLine(line []byte, opts ChatOpts, gate *permGate, emit func(ChatEvent)) bool {
	var l yoloLine
	if json.Unmarshal(line, &l) != nil || l.Type != "yolo" {
		return false
	}
	if gate == nil || gate.yolo == nil {
		emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "YOLO is not available in this chat: it needs Custom auto with the approval gate."})
		return true
	}
	switch l.Op {
	case "on":
		if !yoloAdmitted(opts) {
			emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "YOLO refused: it needs an interactive Custom auto tab, and an agent run or plugin can never turn it on."})
			return true
		}
		// The owner's line is the authority; the record it leaves is what other
		// surfaces read, and removing or ending it turns this gate off.
		g := l.Grant
		if why := yoloLineRefusal(g, time.Now()); why != "" {
			emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "YOLO refused: " + why})
			return true
		}
		g.Project, g.Conversation = opts.Project, opts.approvalConversation
		if g.Scope == "" {
			g.Scope = timedgrant.ScopeTab
		}
		if g.CreatedAt.IsZero() {
			g.CreatedAt = time.Now().UTC()
		}
		g.EndedAt, g.EndReason = nil, ""
		// The line cannot carry the publishing opt-in or until-I-leave yet:
		// neither has its own confirmation or heartbeat in this build.
		g.Publishing, g.UntilILeave = timedgrant.Publishing{}, false
		if err := gate.yolo.store.Add(g); err != nil {
			emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "YOLO refused: the grant record could not be written: " + err.Error()})
			return true
		}
		if err := gate.yolo.arm(g); err != nil {
			emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "YOLO refused: " + err.Error()})
			return true
		}
		emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: yoloStartNotice(g)})
	case "off":
		gate.yolo.off(timedgrant.EndOwnerOff)
		emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: yoloEndNotice(timedgrant.EndOwnerOff)})
	case "beat":
		gate.yolo.beat()
	}
	return true
}

// yoloMaxDeadline is the longest deadline the app offers (4 hours) plus a
// minute for clock skew between the app and this process.
const yoloMaxDeadline = 4*time.Hour + time.Minute

// yoloLineRefusal checks the grant a stdin line asks for (Fable B2,
// 2026-12-08). Only this tab is ever affected, so only tab scope is
// recorded. until_i_leave needs a heartbeat this build does not send, and
// clearing the flag had turned it into a grant that never expires. A
// deadline must be in the future and within the app's longest choice. No
// deadline is the owner's own "When I turn it off" choice and stays allowed.
func yoloLineRefusal(g timedgrant.Grant, now time.Time) string {
	if g.Scope != "" && g.Scope != timedgrant.ScopeTab {
		return "it applies to this tab only, so scope " + strconv.Quote(g.Scope) + " cannot be recorded."
	}
	if g.UntilILeave {
		return "\"until I leave\" needs a heartbeat this version does not send. Choose 1 hour, 4 hours, or until you turn it off."
	}
	if g.ExpiresAt != nil {
		if !now.Before(*g.ExpiresAt) {
			return "its end time has already passed."
		}
		if g.ExpiresAt.Sub(now) > yoloMaxDeadline {
			return "its end time is more than 4 hours away, the longest choice offered."
		}
	}
	return ""
}

func yoloStartNotice(g timedgrant.Grant) string {
	until := "you turn it off"
	switch {
	case g.UntilILeave:
		until = "you leave"
	case g.ExpiresAt != nil:
		until = g.ExpiresAt.Local().Format("3:04 PM")
	}
	return strings.ReplaceAll(agentpolicy.YOLOLabels()["notice_start"], "{time}", until)
}

// yoloDecide runs before the gate's floor and ask logic while a grant is
// live. It returns true when it wrote the decision. A card verdict returns
// false: the call goes on to the gate's own approval-list card.
func (g *permGate) yoloDecide(tool, command, filePath string, eff policy.Effective, sourceErr error, repairReason string, actions ...policy.GrantAction) (handled bool, d permDecision, entry auditEntry) {
	if g.yolo == nil {
		return false, d, entry
	}
	live, publishing, ended := g.yolo.check()
	if ended != "" {
		g.emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: yoloEndNotice(ended)})
	}
	if !live {
		return false, d, entry
	}
	if sourceErr != nil {
		g.yolo.off(timedgrant.EndPolicyUnreadable)
		g.emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: yoloEndNotice(timedgrant.EndPolicyUnreadable)})
		return false, d, entry
	}
	home, _ := os.UserHomeDir()
	q := agentpolicy.ProtectedQuery{
		PostureQuery: agentpolicy.PostureQuery{SupportDir: support.Dir(), Home: home, Cwd: g.workingDir,
			Tool: tool, FilePath: filePath, Command: command},
		ProjectRoot:    g.workingDir,
		OwnWorkbenches: ownWorkbenches(g.workingDir),
	}
	in := agentpolicy.YOLOInput{
		Hits:            agentpolicy.ClassifyProtected(q),
		PublishingOptIn: publishing,
		Lifted:          eff.NamedLifted,
	}
	if tool == "Bash" {
		in.Publishing = agentpolicy.PublishingMatch("Bash", command)
	}
	_, in.OwnerAsk = policyAskMatch(eff, tool, command)
	// An owner Deny beats YOLO on its own, not only because an earlier gate
	// step refused it: the session's rules and the live policy both count.
	// actions are the gate's own (sharedActions): WebFetch and file targets
	// count, not only a raw Bash command.
	all := append([]policy.GrantAction(nil), actions...)
	query := command
	if tool == "WebFetch" {
		query = "WebFetch" // the gate's own policy query for this tool
	}
	if query != "" {
		in.OwnerDenied = explicitCommandDenied(eff, query)
		all = append(all, policy.GrantAction{Kind: "command", Resource: query})
	}
	if !in.OwnerDenied && g.workingDir != "" && len(all) > 0 {
		in.OwnerDenied = sharedDenied(g.workingDir, all)
	}
	if repairReason != "" {
		return false, d, entry // a policy repair goes to the owner as usual
	}
	r := agentpolicy.YOLODecision(in)
	switch r.Verdict {
	case agentpolicy.YOLOAllow:
		entry = auditEntry{TS: time.Now().UTC().Format(time.RFC3339), Project: g.project, Tool: tool, Preview: command,
			Kind: "gate", Decision: "allow", Reason: "YOLO", Cause: r.Cause,
			Causes: append([]string{r.Cause}, r.Past...), Decider: "yolo"}
		return true, permDecision{Decision: "allow", Reason: "YOLO: allowed and logged"}, entry
	case agentpolicy.YOLORefuse:
		if r.Cause == agentpolicy.YOLOCauseDeny {
			return true, permDecision{Decision: "deny", Reason: "Explicit project/global deny rule (YOLO never overrides a Deny)"}, entry
		}
		return true, permDecision{Decision: "deny", Reason: agentpolicy.YOLOLabels()["refusal_publishing"] + " (publishing: " + r.Rule + ")"}, entry
	}
	return false, d, entry
}

// newChatYOLOState is the YOLO state a chat's gate starts with: off, and only
// for a tab where YOLO could ever be admitted (an interactive Custom auto tab).
func newChatYOLOState(opts ChatOpts, supportDir string) *yoloState {
	if opts.Mode != "bypassPermissions" || !yoloAdmitted(opts) {
		return nil
	}
	return newYOLOState(timedgrant.NewStore(filepath.Join(supportDir, "yolo_grants.json"), nil), nil)
}

// endChat ends this chat's grant when the chat process exits, so its record
// never reads as live after the tab is gone.
func (y *yoloState) endChat() {
	if y != nil {
		y.off(timedgrant.EndChatEnded)
	}
}
