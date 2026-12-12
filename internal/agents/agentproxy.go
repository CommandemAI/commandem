package agents

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/CommandemAI/commandem/internal/chatchecks"
	"github.com/CommandemAI/commandem/internal/childenv"
	"github.com/CommandemAI/commandem/internal/safegit"
	"github.com/CommandemAI/commandem/internal/worktree"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/CommandemAI/commandem/internal/acpagent"
	"github.com/CommandemAI/commandem/internal/agentspec"
	"github.com/CommandemAI/commandem/internal/chathistorywire"
	"github.com/CommandemAI/commandem/internal/cliupdate"
	"github.com/CommandemAI/commandem/internal/codexbin"
	"github.com/CommandemAI/commandem/internal/codextier"
	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/geminibin"
	"github.com/CommandemAI/commandem/internal/incognito"
	"github.com/CommandemAI/commandem/internal/localchat"
	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/reseed"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/sources/antigravity"
	"github.com/CommandemAI/commandem/internal/sources/codex"
	"github.com/CommandemAI/commandem/internal/sources/copilot"
	"github.com/CommandemAI/commandem/internal/sources/gemini"
	"github.com/CommandemAI/commandem/internal/sources/grok"
	"github.com/CommandemAI/commandem/internal/stashguard"
	"github.com/CommandemAI/commandem/internal/support"
)

// historicalDisplayEvent removes only Commandem's complete, leading
// compaction seed from a replayed user message. The provider still retains the
// seed in its canonical transcript and context; this is a display projection.
// Seed-only turns produce no user bubble. Live events and every other role are
// byte-for-byte unchanged.
func historicalDisplayEvent(event ChatEvent) (ChatEvent, bool) {
	if event.Historical && event.Event == "message" && strings.EqualFold(event.Role, "user") {
		event.Text = reseed.StripLeadingGeneratedSeed(event.Text)
		if strings.TrimSpace(event.Text) == "" {
			return ChatEvent{}, false
		}
	}
	return event, true
}

type sessionHandoffRecorder struct {
	once        sync.Once
	project     string
	parent      string
	parentAgent string
	childAgent  string
}

type sessionRoadmapRecorder struct {
	checkScopeID string
	mu           sync.Mutex
	project      string
	source       string
	account      string
	pending      []string
}

func newSessionRoadmapRecorder(project, source, account string) *sessionRoadmapRecorder {
	return &sessionRoadmapRecorder{project: strings.TrimSpace(project), source: strings.TrimSpace(source), account: strings.TrimSpace(account)}
}

// enqueue preserves one FIFO slot for every accepted turn, including turns
// without valid metadata, so later result events cannot attach the next turn's
// phase to the wrong session.
func (r *sessionRoadmapRecorder) enqueue(raw string) {
	if r == nil {
		return
	}
	ref, _ := sessiongraph.NormalizeMissionRef(r.project, raw)
	r.mu.Lock()
	r.pending = append(r.pending, ref)
	r.mu.Unlock()
}

func (r *sessionRoadmapRecorder) complete(session string, succeeded bool) {
	if r == nil {
		return
	}
	r.mu.Lock()
	if len(r.pending) == 0 {
		r.mu.Unlock()
		return
	}
	ref := r.pending[0]
	r.pending = r.pending[1:]
	r.mu.Unlock()
	if r.checkScopeID != "" && succeeded {
		if err := chatchecks.Default().BindTurn(r.checkScopeID, r.project, r.source, r.account, session, true); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: isolated chat remains Unverified:", err)
		}
	}
	if succeeded && ref != "" && strings.TrimSpace(session) != "" {
		_ = sessiongraph.RecordAnchor(sessiongraph.Anchor{
			Project: r.project, Session: session, Source: r.source, Account: r.account, MissionRef: ref,
		})
	}
}

func recordSessionRoadmap(project, session, source, account, raw string) {
	ref, ok := sessiongraph.NormalizeMissionRef(project, raw)
	if !ok || strings.TrimSpace(session) == "" {
		return
	}
	_ = sessiongraph.RecordAnchor(sessiongraph.Anchor{
		Project: project, Session: session, Source: source, Account: account, MissionRef: ref,
	})
}

// recordLastChatSessionForAgent is the resume-per-turn proxy's analog of
// chat.go's inline SetLastChatSession calls: mission 607 task 8's
// "owned-session continuation" (commandem nudge, and any future desktop
// resume-in-place) needs to resolve the right session for a NON-claude
// agent too. Claude's own key format is untouched (ChatSessionStoreKey's
// claude branch matches chat.go byte-for-byte); this only adds a
// namespaced key per non-claude agent so two agents in one project never
// collide on the same last-chat pointer. Best-effort: a store load/save
// failure here must never fail the turn that already completed.
func recordLastChatSessionForAgent(project, agent, account, session, privacy string) {
	if strings.TrimSpace(session) == "" {
		return
	}
	store, err := LoadStore()
	if err != nil || store == nil {
		return
	}
	_ = store.SetLastChatSessionPrivacy(ChatSessionStoreKey(project, agent, account), session, privacy)
}

// setChatWaitingInputForAgent records only neutral waiting metadata, never
// the Claude transcript's stall inputs. Failures cannot fail a completed turn.
func setChatWaitingInputForAgent(project, agent, owner string, waiting bool) {
	store, err := LoadStore()
	if err == nil && store != nil {
		_ = store.SetChatWaitingInput(project, agent, waiting, owner)
	}
}

func newSessionHandoffRecorder(opts ChatOpts, childAgent string) *sessionHandoffRecorder {
	parent := strings.TrimSpace(opts.HandoffFromSession)
	if parent == "" {
		return nil
	}
	return &sessionHandoffRecorder{
		project: opts.Project, parent: parent,
		parentAgent: strings.TrimSpace(opts.HandoffFromAgent),
		childAgent:  strings.TrimSpace(childAgent),
	}
}

func (r *sessionHandoffRecorder) record(child string) {
	if r == nil || child == "" || child == r.parent {
		return
	}
	r.once.Do(func() {
		_ = sessiongraph.Record(sessiongraph.Branch{
			Project: r.project, Parent: r.parent, Child: child, Kind: "handoff",
			ParentSource: r.parentAgent, ChildSource: r.childAgent,
		})
	})
}

// TurnAgent drives a coding-agent CLI in the RESUME-PER-TURN model: unlike
// claude's persistent stream-json stdin process (chat.go), each user turn is a
// fresh headless invocation that resumes the prior session id and streams its
// own events. codex and gemini work this way. An adapter maps the agent's
// native stream to the shared ChatEvent protocol, so the same UI (the desktop
// Chat pane / `commandem chat`) consumes every agent identically.
//
// The agent CLIs' on-disk / stream formats are EXTERNAL contracts (like claude's
// stream-json); re-verify an adapter on an agent-CLI upgrade.
type TurnAgent interface {
	// Name is the routing id ("codex", "gemini").
	Name() string
	// Command builds one headless turn. resumeID is "" for a session's first
	// turn, else the prior session id to resume; prompt is the user's message;
	// mode is the commandem permission mode ("plan" => run the agent READ-ONLY via
	// its own sandbox, anything else => the full-access default); effort is the
	// PROVIDER's reasoning-effort value ("" / "default" = vendor default) --
	// codex maps its own model_reasoning_effort vocabulary, adapters without a
	// verified effort control ignore it (cmdChat refuses it upstream so it is
	// never silently dropped). The command must stream JSONL events to stdout
	// and run in workingDir.
	Command(ctx context.Context, workingDir, resumeID, prompt, model, mode, effort string) *exec.Cmd
	// MapEvent parses one stdout JSONL line into zero or more ChatEvents and,
	// when the line carries the session id, returns it (so the proxy resumes the
	// next turn against it). A result event's Session is filled by the proxy.
	MapEvent(line []byte, now time.Time) (events []ChatEvent, sessionID string)
}

// LookupTurnAgent returns the resume-per-turn adapter for a non-claude agent.
// The bool is false for an unknown or not-yet-supported agent.
func LookupTurnAgent(name string) (TurnAgent, bool) {
	trimmed := strings.TrimSpace(name)
	switch strings.ToLower(trimmed) {
	case "codex":
		return codexAgent{}, true
	case "antigravity":
		return &antigravityAgent{}, true
	case "gemini":
		return geminiAgent{}, true
	case "goose":
		return &gooseAgent{}, true
	case "local":
		return localAgent{}, true
	case "grok":
		// EXPERIMENTAL (Mission m-0dbd288f): see grokacp.go for the admission
		// gate this registration makes reachable. Native-agent routing id,
		// distinct from any future model-only "Grok Code Fast" API profile
		// (which would route via the separate "api:<name>" namespace below,
		// never this bare name).
		return grokTurnAgent{}, true
	case "muse":
		// EXPERIMENTAL: see museengine.go and the muse adapter design note (internal).
		return museTurnAgent{}, true
	}
	if strings.HasPrefix(strings.ToLower(trimmed), "api:") && len(trimmed) > len("api:") {
		return newAPIProviderAgent(trimmed[len("api:"):]), true
	}
	// acp:<name> routes to a user-declared custom ACP CLI (internal/acpagent,
	// roadmap Mission 806) -- resolved here, not cached, so an edit to
	// acp_agents.toml takes effect on the next chat start without a restart.
	// An unregistered name falls through to false, same "unknown/not-yet-
	// supported" contract every other branch uses. The prefix match is
	// case-insensitive like "api:" above; the profile name keeps its
	// original case (acpagent.Profile names are validated lowercase-only,
	// so a differently-cased name simply will not be found by Get).
	if strings.HasPrefix(strings.ToLower(trimmed), "acp:") && len(trimmed) > len("acp:") {
		name := trimmed[len("acp:"):]
		if _, err := acpagent.Get(name); err == nil {
			return newACPCustomAgent(name), true
		}
	}
	return nil, false
}

// GeminiKeyReady reports API-key availability; cached CLI login is separate.
func GeminiKeyReady() bool {
	return os.Getenv("GEMINI_API_KEY") != "" || os.Getenv("GOOGLE_AI_STUDIO_API_KEY") != ""
}

// ChatViaAgent is the live chat proxy for a resume-per-turn agent. It mirrors
// Chat's contract exactly -- reads commandem user-turn lines ({"text":"..."}) from
// in, emits ChatEvent NDJSON on out (hello -> ready -> per-turn message/tool/result, or
// error) -- so the same client drives claude and these agents interchangeably.
// Each turn takes the per-project single-flight quota lock (like autopilot),
// serializing against other agent work on the project.
func ChatViaAgent(ctx context.Context, agent TurnAgent, opts ChatOpts, in io.Reader, out io.Writer) error {
	if agent.Name() == "gemini" && opts.Mode == "plan" {
		return ErrGeminiPlanUnavailable
	}
	ctx = WithPrivacy(ctx, ChatPrivacy(opts)) // exported to every provider child (applyRunID)
	ctx = withChatSessionPolicy(ctx, opts.WorkingDir)
	_, customACP := agent.(*acpCustomAgent)
	switch agent.(type) {
	case *acpCustomAgent, grokTurnAgent:
		opts.acpPeerOwner = &acpPeerOwner{ctx: ctx}
		defer opts.acpPeerOwner.close()
	}
	if _, ok := agent.(museTurnAgent); ok {
		opts.musePeerOwner = &musePeerOwner{ctx: ctx}
		defer opts.musePeerOwner.close()
	}
	if err := effectiveChatSessionPolicy(ctx, opts.WorkingDir).ReadError(); err != nil {
		return err
	}
	opts, out = preparePrivacyOverrideOutput(opts, out)
	if opts.Incognito {
		support := incognito.ProviderSupport(agent.Name())
		return fmt.Errorf("incognito unavailable for %s: %s", support.Provider, support.Reason)
	}
	var emitMu sync.Mutex
	enc := json.NewEncoder(out)
	emit := func(e ChatEvent) {
		e = classifyChatError(agent.Name(), e, nil)
		emitMu.Lock()
		_ = enc.Encode(e)
		emitMu.Unlock()
	}

	opts.approvalConversation = approvalConversation()
	markWaiting := func(waiting bool) {
		if !opts.Incognito {
			setChatWaitingInputForAgent(opts.Project, agent.Name(), opts.approvalConversation, waiting)
		}
	}
	defer markWaiting(false)
	interactive := (agent.Name() == "codex" && CodexApprovalEnabled(opts)) ||
		(agent.Name() == "gemini" && GeminiApprovalEnabled(opts)) ||
		(agent.Name() == "local" && LocalToolEnabled(opts)) ||
		(agent.Name() == "antigravity" && AntigravityApprovalEnabled(opts)) ||
		(agent.Name() == "grok" && GrokApprovalEnabled(opts)) ||
		(strings.HasPrefix(agent.Name(), "acp:") && customACPApprovalEnabled(opts)) ||
		(agent.Name() == "muse" && MuseApprovalEnabled(opts)) ||
		APIProviderToolEnabled(agent.Name(), opts)
	// Watched provider ACP images require this peer to advertise image
	// support. This per-turn route does not change the hello capabilities.
	_, grokACP := agent.(grokTurnAgent)
	watchedGeminiACP := agent.Name() == "gemini" && GeminiApprovalEnabled(opts)
	negotiatedACPImages := customACP || watchedGeminiACP || (grokACP && interactive)
	if negotiatedACPImages {
		// Use the synchronized chat writer, never a turn-local callback:
		// a peer can disconnect while the composer is idle.
		opts.acpCapabilityEmit = emit
	}
	capabilities := []string{"interrupt"}
	if chatImagesSupported(agent, opts) {
		capabilities = append(capabilities, "images")
	}
	if interactive {
		capabilities = append(capabilities, "approvals")
	}
	steering := agent.Name() == "codex" && !opts.Unattended && CodexApprovalEnabled(opts)
	if steering {
		enroller := newProviderSubagentEnroller(opts, "codex", emit, nil)
		defer enroller.Close()
		opts.codexSubagents = &codexSubagents{enroller: enroller}
		capabilities = append(capabilities, "steer")
	}
	if agent.Name() == "antigravity" {
		text := antigravitySessionNotice(opts)
		emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: text})
	}
	if agent.Name() == "grok" {
		// Unlike Antigravity, Grok has exactly one reachable path (watched,
		// default mode, live ACP approval) -- grokACPAdmission refuses every
		// other combination before a process spawns, so there is no
		// branching notice to pick here.
		spec, _ := agentspec.Lookup("grok")
		emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: spec.SessionNotices.NativePermissions})
	}
	if agent.Name() == "muse" {
		spec, _ := agentspec.Lookup("muse")
		emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: spec.SessionNotices.NativePermissions})
	}
	var decisions chan decisionLine
	handoff := newSessionHandoffRecorder(opts, agent.Name())
	resumeNotice, skippedResume := verifyProviderResumeOwnership(agent.Name(), &opts)
	// Decide account carry before loading history in the selected account.
	var carry carryPlan
	if skippedResume == "" {
		carry = planProviderAccountResume(agent.Name(), &opts)
	}
	resumeID := opts.ResumeID
	if resumeID == ResumeLatest {
		resumeID = ""
	}
	if agent.Name() == "antigravity" && opts.PersonaNewConversation && opts.Persona != nil && resumeID != "" {
		// The owner chose a new conversation for a persona pick: Antigravity
		// applies --agent only at creation, so drop the resume id. History is
		// NOT carried; the notice says so.
		if rec, _ := LookupPersonaRecord("antigravity", resumeID); rec.Hash != personaHash(opts.Persona) {
			resumeID = ""
			resumeNotice = "Started a new Antigravity conversation so the persona applies. The earlier conversation's history is not carried into it."
		}
	}
	isAPIProfile := strings.HasPrefix(strings.ToLower(agent.Name()), "api:")
	if isAPIProfile {
		// An OpenAI-compatible HTTP endpoint has no provider-owned resume id.
		// Keep the adapter's in-memory history, but never echo a caller's stale
		// id as if the remote service owned a durable conversation.
		resumeID = ""
	}
	personaPlan := PersonaDeliveryFor(agent.Name(), personaRouteFor(agent.Name(), opts, resumeID), opts.Persona)
	emit(ChatEvent{Event: "hello", Ts: nowRFC(), Schema: ChatSchemaVersion,
		Mode: agent.Name(), Provider: agent.Name(), Account: opts.Account,
		PersonaSlug: personaSlug(opts.Persona), PersonaEnforcement: personaPlan.Enforcement, PersonaLabel: personaPlan.Label,
		Capabilities: capabilities, Project: opts.Project, Resumed: resumeID, SkippedResume: skippedResume,
		// ContinuityReason: resume-per-turn agents have no --fork-session
		// concept, so only the caller's hint applies here (mission
		// m-b78d462e task 2) -- most commonly ContinuityAgentSwitch, since
		// routing a chat through ChatViaAgent at all IS switching provider.
		ContinuityReason: continuityWireValue(effectiveContinuityReason(opts))})
	if resumeNotice != "" {
		emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: resumeNotice})
	}
	if isAPIProfile {
		toolNotice := " API tools are unavailable because this profile does not advertise the verified shared-permission tool loop."
		if APIProviderToolEnabled(agent.Name(), opts) {
			toolNotice = " Tool requests use Commandem's project-confined operations and shared approval scopes."
		}
		emit(ChatEvent{Event: "notice", Ts: nowRFC(),
			Text: "This named API profile keeps context only while this pane is open. The endpoint exposes no resumable session." + toolNotice})
	}
	if agent.Name() == "antigravity" && resumeID != "" {
		emit(ChatEvent{Event: "session", Ts: nowRFC(), Session: resumeID})
		if history, err := antigravity.ReadHistoryAt(opts.AgentHome, resumeID); err == nil {
			for _, m := range history.Messages {
				event, visible := historicalDisplayEvent(ChatEvent{
					Event: "message", Ts: m.Timestamp, Role: m.Role, Text: m.Text, Historical: true,
				})
				if visible {
					emit(event)
				}
			}
		}
	}
	if agent.Name() == "codex" && resumeID != "" {
		// This identifies the requested thread; the first vendor turn verifies
		// resumability. A missing display file must not silently start fresh.
		emit(ChatEvent{Event: "session", Ts: nowRFC(), Session: resumeID})
		if opts.PagedHistoryDisplay {
			history, err := codex.ReadHistoryPageAt(opts.AgentHome, opts.WorkingDir, resumeID, codex.HistoryPageRequest{})
			if err != nil {
				emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Codex transcript could not be loaded locally. Your next message will still resume the saved thread; any resume failure will be reported."})
			} else {
				page := CodexHistoryPageForDisplay(history, opts.Account, resumeID)
				for _, row := range page.Rows {
					emit(historyReplayEvent(row))
				}
				page.Rows = []chathistorywire.HistoryRow{}
				emit(ChatEvent{Event: "history_page", Ts: nowRFC(), HistoryPage: &page})
				// Only a caller that declared the paged display wire reaches this branch.
				//
				// Owner report 2026-10-30/31: the "Older Codex messages aren't
				// loaded yet." notice (the HasMore branch below, formerly
				// unconditional) kept appearing even after the menubar's paged
				// viewport was verified to auto-load older pages on scroll-up
				// (ChatHistoryViewport.userScrolled's near-top threshold calls
				// the SAME requestOlder() path the explicit "Older" button uses
				// -- see ChatHistoryPresentation.configure/savedHistoryScope,
				// which is wired from this exact replay burst via
				// historyReplay.isAdmitted). The notice was simply WRONG once a
				// reader that loads more exists: "not loaded yet" implied
				// nothing ever would load, when scrolling up already does.
				// HasMore now emits NOTHING here (silence is correct: there is
				// more to see, and the viewport's own "Loading older history..."
				// indicator covers the in-flight case). The other half --
				// !page.HasMore with some content still limited (a body-preview
				// cap, a legacy/excluded representation) -- is REAL, actionable
				// information the viewport can never recover (there is nothing
				// left to page in), so that notice is kept unconditionally.
				if historyPageNeedsLimitDisclosure(page) && !page.HasMore {
					emit(ChatEvent{Event: "notice", Ts: nowRFC(), NoticeCategory: "history_display_limit",
						Text: "Some Codex transcript content couldn't be fully displayed."})
				}
			}
		} else {
			history, err := codex.ReadHistoryAt(opts.AgentHome, opts.WorkingDir, resumeID)
			if err != nil {
				emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Codex transcript could not be loaded locally. Your next message will still resume the saved thread; any resume failure will be reported."})
			} else {
				for _, m := range history.Messages {
					event, visible := historicalDisplayEvent(ChatEvent{
						Event: "message", Ts: m.Timestamp, Role: m.Role, Text: m.Text, Historical: true,
					})
					if visible {
						emit(event)
					}
				}
				if history.Truncated {
					emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Showing a bounded tail of the Codex transcript. The complete conversation remains in Codex."})
				}
			}
		}
	}
	if agent.Name() == "gemini" && resumeID != "" {
		emit(ChatEvent{Event: "session", Ts: nowRFC(), Session: resumeID})
		h, err := gemini.ReadHistoryAt(opts.AgentHome, opts.WorkingDir, resumeID)
		if err != nil {
			emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Gemini transcript could not be loaded locally. The next message will still request the saved session; resume failures will be reported."})
		} else {
			for _, m := range h.Messages {
				event, visible := historicalDisplayEvent(ChatEvent{
					Event: "message", Ts: m.Timestamp, Role: m.Role, Text: m.Text, Historical: true,
				})
				if visible {
					emit(event)
				}
			}
			if h.Truncated {
				emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Showing a bounded Gemini transcript. The complete conversation remains in Gemini."})
			}
		}
	}

	if agent.Name() == "local" && resumeID != "" {
		emit(ChatEvent{Event: "session", Ts: nowRFC(), Session: resumeID})
		h, err := localchat.ReadHistory(opts.WorkingDir, resumeID)
		if err != nil {
			emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Local session record could not be loaded. The next message starts from the saved id; a resume failure will be reported."})
		} else {
			for _, m := range h.Messages {
				event, visible := historicalDisplayEvent(ChatEvent{
					Event: "message", Ts: nowRFC(), Role: m.Role, Text: m.Text, Historical: true,
				})
				if visible {
					emit(event)
				}
			}
			if h.Truncated {
				emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Showing a bounded tail of the local session. The complete record stays in the commandem support directory."})
			}
		}
	}

	// Grok shows a saved session from its own local files and never starts the
	// agent for it. The first real turn still resumes the saved session with its
	// own session/load, whose replay is discarded. See
	// the acp history readers design note (internal).
	_, grokLocalHistory := agent.(grokTurnAgent)
	if grokLocalHistory && opts.acpPeerOwner != nil && resumeID != "" && opts.Mode != "plan" {
		emitGrokLocalHistory(opts, agent.Name(), resumeID, emit)
	}
	// The Copilot preset does the same from Copilot's own local files.
	copilotAgent, copilotLocalHistory := agent.(*acpCustomAgent)
	copilotLocalHistory = copilotLocalHistory && copilotAgent.profile == "copilot"
	if copilotLocalHistory && opts.acpPeerOwner != nil && resumeID != "" && opts.Mode != "plan" {
		emitCopilotLocalHistory(opts, agent.Name(), resumeID, emit)
	}
	// An agent with no reader shows the Commandem-kept copy when it has one, and
	// is then not started just for history (the chat fallback copy design note (internal)).
	copyShown := false
	if !grokLocalHistory && !copilotLocalHistory && resumeID != "" {
		copyShown = emitChatCopyHistory(opts, agent.Name(), resumeID, emit)
	}
	// History precedes ready, which drains the desktop's queued message.
	if !copyShown && !grokLocalHistory && !copilotLocalHistory && opts.acpPeerOwner != nil && resumeID != "" && opts.Mode != "plan" {
		var cfg acpConfig
		var err error
		switch a := agent.(type) {
		case *acpCustomAgent:
			var profile acpagent.Profile
			profile, err = acpagent.Get(a.profile)
			if err == nil {
				cfg = customACPConfig(profile)
			}
		case grokTurnAgent:
			err = grokACPAdmission(opts)
			cfg = grokACPConfig(opts, emit)
		}
		if err == nil {
			var loaded string
			loaded, err = loadACPChatHistory(ctx, cfg, opts, resumeID, emit)
			if err == nil {
				resumeID = loaded
			}
		}
		if err != nil {
			emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "The saved ACP transcript could not be loaded. Your next message will still request the saved session."})
		}
	}
	if !copyShown && opts.musePeerOwner != nil && resumeID != "" {
		loaded, err := loadMuseChatHistory(ctx, opts, resumeID, emit)
		if err == nil {
			resumeID = loaded
		} else {
			emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "The saved Meta Muse transcript could not be loaded. Your next message will still request the saved session."})
		}
	}
	emit(ChatEvent{Event: "ready", Ts: nowRFC()})
	// A fresh start carries the capped project seed on its first turn, with a
	// visible notice (mission m-ee802714). The local agent keeps its own prompt
	// budget, so it is excluded.
	var freshSeed string
	if agent.Name() != "local" {
		var note string
		if carry.Handled {
			freshSeed = carry.Seed
			if agent.Name() != "codex" {
				freshSeed, note = freshStartSeed(agent.Name(), opts, true, "")
			}
			emit(ChatEvent{Event: "notice", Ts: nowRFC(), NoticeCategory: carry.Category,
				Text: strings.TrimSpace(carry.Notice + note)})
		} else if freshSeed, note = freshStartSeed(agent.Name(), opts, resumeID == "", ""); freshSeed != "" {
			emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: note})
		}
	}

	// Scan independently of vendor execution: Stop and sidecar controls must
	// still be readable while a turn owns the subprocess. Pending user inputs
	// remain ordered; validation errors consume their own position in that queue
	// so they cannot incorrectly finish a different, active desktop turn.
	readCtx, stopReading := context.WithCancel(ctx)
	defer stopReading()
	lines := make(chan []byte)
	readErr := make(chan error, 1)
	go func() {
		defer close(lines)
		sc := bufio.NewScanner(in)
		sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
		for sc.Scan() {
			line := append([]byte(nil), sc.Bytes()...)
			select {
			case lines <- line:
			case <-readCtx.Done():
				return
			}
		}
		readErr <- sc.Err()
	}()
	// Interrupt a blocked pipe read on session cancellation. Plain readers
	// without Close retain the caller's responsibility to unblock reads.
	context.AfterFunc(readCtx, func() {
		if closer, ok := in.(io.ReadCloser); ok {
			_ = closer.Close()
		}
	})
	type completion struct {
		ownerContext context.Context
		sid          string
		err          error
		terminal     *ChatEvent
		roadmapRef   string
		copyTurn     *chatCopyTurn
		unsentSeed   string
	}
	done := make(chan completion, 1)
	var cancelTurn context.CancelFunc
	var approvalBridge *providerApprovalBridge
	var pending [][]byte
	var queued atomic.Int32
	if steering {
		if prefs, err := support.LoadPreferencesReadOnly(); err == nil {
			opts.codexCompaction = &codexCompaction{
				tracker:   newCompactTracker(compactPolicyFromPrefs(prefs)),
				hasQueued: func() bool { return queued.Load() > 0 },
			}
		}
	}
	var steers chan codexSteerRequest
	var inFlightSteer *codexSteerRequest
	steerDeferred := false // a rejected/ineligible head must keep FIFO order
	steerCount, steerBytes := 0, 0
	pendingBytes := 0
	popPending := func() {
		pendingBytes -= len(pending[0])
		pending[0] = nil
		pending = pending[1:]
		queued.Store(int32(len(pending)))
	}
	finishSteer := func(result codexSteerResult) {
		request := inFlightSteer
		inFlightSteer = nil
		switch result.disposition {
		case codexSteerAccepted:
			popPending()
			emit(ChatEvent{Event: "accepted_mid_turn", Ts: nowRFC(), UserMessageID: request.message.ID,
				Session: result.sessionID, TurnID: result.turnID})
		case codexSteerHeld:
			popPending()
			emit(privacyRecoveryChatEvent(ChatEvent{Event: "steer_failed", Ts: nowRFC(), UserMessageID: request.message.ID,
				Message: result.message}, result.privacyFailure, "steer"))
		default:
			steerDeferred = true
			emit(ChatEvent{Event: "steer_queued", Ts: nowRFC(), UserMessageID: request.message.ID})
			emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Codex did not accept this correction into the active turn. It is queued once for the next turn."})
		}
	}
	var eofSeen, confirmSeen atomic.Bool
	firstProxyTurn := true
	turnSeq := contextmanifest.NextSequence(opts.approvalConversation) - 1
	for lines != nil || cancelTurn != nil || len(pending) > 0 {
		if cancelTurn == nil && len(pending) > 0 {
			line := pending[0]
			popPending()
			var msg userTurn
			if err := json.Unmarshal(line, &msg); err != nil {
				emit(ChatEvent{Event: "error", Ts: nowRFC(), ErrorClass: chatErrorBlockedSend, Message: agent.Name() + ": invalid chat input; expected a JSON text message"})
				continue
			}
			if len(msg.Images) > 0 && !negotiatedACPImages && !chatImagesSupported(agent, opts) {
				emit(ChatEvent{Event: "error", Ts: nowRFC(), ErrorClass: chatErrorBlockedSend, Message: agent.Name() + ": image attachments are not supported by this chat adapter; no part of this message was sent"})
				continue
			}
			text := strings.TrimSpace(msg.Text)
			fields := strings.Fields(text)
			if len(fields) == 0 && len(msg.Images) == 0 {
				continue
			}
			if len(fields) > 0 && (fields[0] == "/compact" || fields[0] == "/fork") {
				emit(ChatEvent{Event: "error", Ts: nowRFC(), ErrorClass: chatErrorBlockedSend, Message: agent.Name() + ": this chat adapter does not support " + fields[0] + "; the command was not sent as a prompt"})
				continue
			}
			turnOpts := privacyTurnOpts(opts, msg, "turn")
			if agent.Name() == "antigravity" && msg.AntigravityModel != nil {
				if !validAntigravityModelChoice(*msg.AntigravityModel) {
					emit(ChatEvent{Event: "error", Ts: nowRFC(), ErrorClass: chatErrorBlockedSend, Message: "Antigravity: invalid model selection; the message was not sent"})
					continue
				}
				turnOpts.Model = msg.AntigravityModel.Selector
				turnOpts.Effort = "" // The effort is encoded in the exact catalog selector.
			}
			if negotiatedACPImages && len(msg.Images) > 0 {
				if turnOpts.PrivacyAuthorization != nil {
					emit(ChatEvent{Event: "error", Ts: nowRFC(), ErrorClass: chatErrorBlockedSend, Message: "ACP image attachments cannot use a text-only privacy authorization; no part of this message was sent"})
					continue
				}
				images, err := decodeChatImages("ACP", msg.Images)
				if err != nil {
					emit(ChatEvent{Event: "error", Ts: nowRFC(), ErrorClass: chatErrorBlockedSend, Message: err.Error()})
					continue
				}
				turnOpts.acpImages = images
				// The project seed is added later. It cannot turn an image-only
				// send into an owner-authorized text fallback.
				turnOpts.acpAllowTextFallback = firstProxyTurn && text != ""
			} else {
				turnOpts.codexImageAttachments = msg.Images
			}
			firstProxyTurn = false
			markWaiting(false)
			if msg.ID != "" {
				emit(ChatEvent{Event: "input_started", Ts: nowRFC(), UserMessageID: msg.ID})
			}
			turnCtx, cancel := context.WithCancel(ctx)
			cancelTurn = cancel
			sid := resumeID
			turnOpts.privacyLabel = privacyLabelEmitter(emit, firstNonEmpty(msg.ID, msg.PrivacyMessageID))
			// The Commandem-kept copy writes nothing for a held, labeled or
			// privacy-override turn, a private tab, or a skip-list agent.
			copyTurn := newChatCopyTurn(chatCopyEnabled(opts, agent.Name()) && turnOpts.PrivacyAuthorization == nil, text)
			labelEmit := turnOpts.privacyLabel
			turnOpts.privacyLabel = func(l ChatPrivacyLabel) { copyTurn.markLabeled(); labelEmit(l) }
			steerDeferred = false
			confirmSeen.Store(false)
			steerCount, steerBytes = 0, 0
			if steering {
				steers = make(chan codexSteerRequest, 1)
				turnOpts.codexSteers = steers
			}
			if interactive {
				decisions = make(chan decisionLine, 16)
				turnOpts.approvalDecisions = decisions
				var bridgeErr error
				approvalBridge, bridgeErr = newProviderApprovalBridge(opts.Project, opts.Incognito,
					opts.approvalTimeout, decisions)
				if bridgeErr != nil {
					// Fail visibly (m-88c1f9a0): without the bridge, notification,
					// inbox and phone answers cannot reach this turn's cards.
					emit(ChatEvent{Event: "message", Role: "system", Ts: nowRFC(),
						Text: "Approvals for this turn can only be answered in this chat: the remote approval bridge could not start (" + bridgeErr.Error() + ")."})
				}
			}
			turnSeq++
			seq := turnSeq
			seed := freshSeed
			turnPrompt := seed + msg.Text
			freshSeed = ""
			go func(roadmapRef, prompt, seed string, sequence int, bridge *providerApprovalBridge) {
				defer bridge.close()
				// Publish the terminal only from the owner loop. Otherwise a
				// Stop between a vendor result and this completion can emit
				// both success and interrupted for the same desktop turn.
				var terminal *ChatEvent
				modelDisclosed := false
				emitTurn := func(e ChatEvent) {
					if agent.Name() == "antigravity" && e.Event == "session" && !modelDisclosed {
						modelDisclosed = true
						model := firstNonEmpty(turnOpts.Model, "default")
						e.Model = model
						disclosure := "Antigravity model: " + model
						if choice := msg.AntigravityModel; choice != nil && choice.RequestedEffort != "" && choice.RequestedEffort != choice.AppliedEffort {
							disclosure += ". Effort: " + choice.RequestedEffort + " not offered, using " + firstNonEmpty(choice.AppliedEffort, "provider default")
						}
						emit(ChatEvent{Event: "notice", Ts: nowRFC(), Model: model, Text: disclosure})
					}
					if e.Event == "result" || e.Event == "error" {
						terminal = &e
					} else {
						if e.Event == "confirm" {
							e = observeEngineApprovalCard(e, turnOpts, agent.Name())
							confirmSeen.Store(true)
							if eofSeen.Load() {
								cancel()
							}
						}
						// observe only queues in-memory work. It never waits for the
						// registry or socket, so the provider's native decision path
						// stays independent while remote surfaces can race neither a
						// blocked writer nor the visible chat card.
						bridge.observe(e)
						copyTurn.observe(e)
						emit(e)
						if why := bridge.takePersistError(); why != "" {
							emit(ChatEvent{Event: "message", Role: "system", Ts: nowRFC(),
								Text: "This approval can only be answered in this chat: its remote approval target could not be saved (" + why + ")."})
						}
					}
				}
				var manifest contextmanifest.Manifest
				var next string
				var err error
				var unsentSeed string
				if turnOpts.PrivacyAuthorization == nil {
					err = privacyPreflight(turnOpts, agent.Name(), prompt, agent.Name() != "local", privacyRecoveryTurnScope(turnOpts))
				}
				if err != nil {
					captureDeniedContext(turnOpts, agent.Name(), turnOpts.approvalConversation, sid, prompt, sequence)
				} else {
					if len(turnOpts.acpImages) > 0 {
						// The caption belongs to the delivered context only
						// after this peer accepts the attached turn for delivery.
						turnOpts.onACPAttachedTurnSent = func(sessionID string) {
							manifest = captureInteractiveContext(turnOpts, agent.Name(), prompt, sessionID, sequence)
						}
					} else if turnOpts.PrivacyAuthorization == nil {
						manifest = captureInteractiveContext(turnOpts, agent.Name(), prompt, sid, sequence)
					}
					next, err = runAgentTurnWithRetry(turnCtx, agent, turnOpts, sid, prompt, emitTurn)
					if len(turnOpts.acpImages) > 0 && errors.Is(err, errACPImagePromptUnsupported) {
						unsentSeed = seed
						emitTurn(ChatEvent{Event: "error", Ts: nowRFC(), ErrorClass: chatErrorBlockedSend, Message: errACPImagePromptUnsupported.Error()})
						err = nil
					}
					if turnOpts.PrivacyAuthorization != nil {
						if err == nil {
							manifest = captureInteractiveContext(turnOpts, agent.Name(), prompt, sid, sequence)
						} else {
							if privacyOriginalWasDenied(err) {
								captureDeniedContext(turnOpts, agent.Name(), turnOpts.approvalConversation, sid, prompt, sequence)
							}
						}
					}
				}
				providerSession := next
				if providerSession == "" {
					providerSession = sid
				}
				if manifest.RunID != "" && providerSession != "" && providerSession != manifest.SessionID {
					manifest.SessionID = providerSession
					if _, writeErr := contextmanifest.Write(manifest); writeErr != nil {
						contextmanifest.RecordFailure(manifest.RunID, sequence, writeErr)
					}
				}
				if turnCtx.Err() != nil {
					err = fmt.Errorf("%s: turn interrupted; the conversation is retained", agent.Name())
				}
				// Registry teardown is part of turn completion. Close before the
				// buffered completion becomes visible, otherwise the owner can
				// return (and tests can remove their support dir) while the bridge
				// is still unlinking its approval entry.
				bridge.close()
				done <- completion{ownerContext: turnCtx, sid: next, err: err, terminal: terminal, roadmapRef: roadmapRef, copyTurn: copyTurn, unsentSeed: unsentSeed}
			}(msg.RoadmapRef, turnPrompt, seed, seq, approvalBridge)
		}
		// The queue head stays owned here until its disposition is known. A
		// non-steering head blocks later requests, preserving old-client FIFO.
		if steers != nil && inFlightSteer == nil && !steerDeferred && len(pending) > 0 {
			if message, eligible := codexSteerMessage(pending[0]); eligible && steerCount < 64 && steerBytes+len(pending[0]) <= 16*1024*1024 {
				steerCount++
				steerBytes += len(pending[0])
				turnSeq++
				request := codexSteerRequest{message: message, sequence: turnSeq, reply: make(chan codexSteerResult, 1)}
				steers <- request // exactly one outstanding request; capacity one
				inFlightSteer = &request
			} else {
				steerDeferred = true
			}
		}
		var steerReply <-chan codexSteerResult
		if inFlightSteer != nil {
			steerReply = inFlightSteer.reply
		}
		select {
		case result := <-steerReply:
			finishSteer(result)
		case <-ctx.Done():
			if cancelTurn != nil {
				cancelTurn()
				<-done
			}
			return ctx.Err()
		case result := <-done:
			if result.unsentSeed != "" {
				freshSeed = result.unsentSeed
			}
			// The RPC goroutine publishes a consumed request's reply BEFORE
			// completion. If absent, it never read/wrote that request: queue it.
			if inFlightSteer != nil {
				select {
				case reply := <-inFlightSteer.reply:
					finishSteer(reply)
				default:
					finishSteer(codexSteerResult{disposition: codexSteerQueued})
				}
			}
			// Only this final current owner sees the post-retry outcome. Stream
			// diagnostics and superseded/canceled attempts never page the owner.
			if ctx.Err() == nil && result.ownerContext.Err() == nil {
				if result.err != nil {
					// Publish the account refusal before its terminal error so the
					// desktop has the provider's reset when it enters the hold.
					var quota *QuotaExhaustedError
					if agent.Name() == "antigravity" && errors.As(result.err, &quota) {
						emit(ChatEvent{Event: "ratelimit", Ts: nowRFC(), RateStatus: "rejected", ResetsAt: quota.ResetAt})
					}
					if detail := finalProviderDiagnostic(result.err); detail != "" {
						emitFinalAuthFailure(agent.Name(), opts, detail)
					}
				} else if result.terminal != nil && result.terminal.Event == "error" {
					emitFinalAuthFailure(agent.Name(), opts, result.terminal.Message)
				}
			}
			cancelTurn()
			cancelTurn = nil
			steers = nil
			approvalBridge = nil
			decisions = nil
			markWaiting(len(pending) == 0)
			if result.sid != "" {
				resumeID = result.sid
			}
			if result.err != nil {
				var capacity *CapacityError
				isCapacity := errors.As(result.err, &capacity)
				event := privacyRecoveryChatEvent(ChatEvent{Event: "error", Ts: nowRFC(), Message: result.err.Error(), Capacity: isCapacity, Transient: isCapacity}, result.err, "turn")
				emit(classifyChatError(agent.Name(), event, result.err))
			} else if result.terminal != nil {
				if result.terminal.Event == "result" {
					handoff.record(result.sid)
					recordSessionRoadmap(opts.Project, result.sid, agent.Name(), opts.Account, result.roadmapRef)
					if opts.CheckScopeID != "" && !opts.Incognito {
						if err := chatchecks.Default().BindTurn(opts.CheckScopeID, opts.Project, agent.Name(), opts.Account, result.sid, true); err != nil {
							fmt.Fprintln(os.Stderr, "commandem: isolated chat remains Unverified:", err)
						}
					}
					recordLastChatSessionForAgent(opts.Project, agent.Name(), opts.Account, result.sid, ChatPrivacy(opts))
					result.copyTurn.save(agent.Name(), resumeID)
				}
				emit(*result.terminal)
			}
		case line, ok := <-lines:
			if !ok {
				// EOF after a message is the one-shot shape (/api/chat, piped
				// callers): the queued/in-flight turn must still run to its
				// result. Only a turn parked on an approval card nobody can
				// answer any more (stdin carries the replies) fails closed.
				lines = nil
				eofSeen.Store(true)
				if interactive && cancelTurn != nil && confirmSeen.Load() {
					cancelTurn()
				}
				continue
			}
			var ctl struct {
				Interrupt  bool   `json:"interrupt"`
				ConfirmID  string `json:"confirm_id"`
				Type       string `json:"type"`
				ID         string `json:"id"`
				Occurrence string `json:"occurrence_id"`
			}
			controlOK := json.Unmarshal(line, &ctl) == nil
			switch {
			case controlOK && ctl.Interrupt:
				if cancelTurn != nil {
					cancelTurn()
				}
			case controlOK && ctl.Type == "privacy_ack":
				emit(privacyAckEvent(ctl.Occurrence))
			case controlOK && ctl.Type == "sidecar":
				emit(ChatEvent{Event: "sidecar_error", Ts: nowRFC(), SidecarID: ctl.ID, Message: agent.Name() + ": side questions are not supported by this chat adapter; nothing was sent to the main conversation"})
			case controlOK && ctl.ConfirmID != "" && interactive:
				if decisions != nil {
					var d decisionLine
					if json.Unmarshal(line, &d) == nil {
						d.Source = approvalDecisionSource(d.Source)
						select {
						case decisions <- d:
						default:
							cancelTurn()
						}
					}
				} else {
					emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: agent.Name() + " approval is no longer pending; the reply was ignored."})
				}
			case controlOK && (ctl.ConfirmID != "" || (ctl.Type != "" && ctl.Type != "steer")):
				emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: agent.Name() + ": unsupported chat control; this adapter has no interactive approval bridge"})
			default:
				// Bound buffered prompts without blocking Stop behind a full
				// queue. An overflowing client must reconnect explicitly.
				if len(pending) >= 64 || pendingBytes+len(line) > 16*1024*1024 {
					if cancelTurn != nil {
						cancelTurn()
						<-done
					}
					return fmt.Errorf("%s: pending chat input limit reached (64 messages or 16 MiB); reconnect before sending more", agent.Name())
				}
				pending = append(pending, line)
				queued.Store(int32(len(pending)))
				pendingBytes += len(line)
			}
		}
	}
	return <-readErr
}

func captureInteractiveContext(opts ChatOpts, agentName, prompt, sessionID string, turnSeq int) contextmanifest.Manifest {
	owner := opts.approvalConversation
	if owner == "" {
		owner = sessionID
	}
	if owner == "" || turnSeq < 1 {
		return contextmanifest.Manifest{}
	}
	m := contextmanifest.New(owner, sessionID, turnSeq, agentName, opts.Model, opts.Effort,
		opts.Project, opts.Account, len([]byte(prompt)))
	if turnSeq == 1 {
		appendManifestContinuity(&m, effectiveContinuityReason(opts), m.CapturedAt)
	}
	for _, observation := range ClaimContinuityForManifest(sessionID) {
		appendManifestContinuity(&m, observation.Reason, observation.ObservedAt)
	}
	m.Entries = append(m.Entries, contextmanifest.TextEntry("delivered", "task",
		fmt.Sprintf("turn:%d", turnSeq), prompt, opts.Project, opts.Account, "user",
		&contextmanifest.Ref{Kind: "transcript", ID: owner}))
	m.Entries = append(m.Entries, contextmanifest.ProjectEntries(opts.WorkingDir, opts.Project, opts.Account)...)
	if _, err := contextmanifest.Write(m); err != nil {
		contextmanifest.RecordFailure(owner, turnSeq, err)
	}
	return m
}

func captureDeniedContext(opts ChatOpts, agentName, owner, sessionID, prompt string, turnSeq int) {
	if owner == "" || turnSeq < 1 || opts.Incognito {
		return
	}
	if sessionID == ResumeLatest {
		sessionID = ""
	}
	m := contextmanifest.New(owner, sessionID, turnSeq, agentName, opts.Model, opts.Effort,
		opts.Project, opts.Account, 0)
	entry := contextmanifest.TextEntry("considered", "task", fmt.Sprintf("turn:%d", turnSeq),
		prompt, opts.Project, opts.Account, "user", &contextmanifest.Ref{Kind: "transcript", ID: owner})
	entry.Content = ""
	entry.Permission = "denied"
	entry.Exclusion = "denied"
	m.Entries = append(m.Entries, entry)
	m.Limits = append(m.Limits, contextmanifest.Limit{Code: "privacy_gate_blocked", Detail: "the request was refused before provider launch"})
	if _, err := contextmanifest.Write(m); err != nil {
		contextmanifest.RecordFailure(owner, turnSeq, err)
	}
}

// runAgentTurn runs one resume-per-turn invocation: spawn, stream-map its events
// to the client, and return the session id to resume next turn. The session id
// is stamped onto the turn's result event so the client tracks it.
func runAgentTurn(ctx context.Context, agent TurnAgent, opts ChatOpts, resumeID, text string, emit func(ChatEvent)) (string, error) {
	// Production uses this single-turn wrapper for headless runs. Their
	// existing run Inbox owns refusal recovery, including later ACP checks.
	opts.privacyRecoveryNonChat = true
	opts.privacyRunID = RunIDFrom(ctx)
	if err := privacyPreflight(opts, agent.Name(), text, agent.Name() != "local", privacyRecoveryNonChat); err != nil {
		return "", err
	}
	return runAgentTurnPersona(ctx, agent, opts, resumeID, text, emit)
}

// runAgentTurnPersona wraps a turn for the engines whose persona is a file in
// the project (Antigravity): write the agent file for the conversation-creation
// turn, pass --agent, remove the file afterwards, and record what the new
// conversation carries. Every other engine passes straight through.
func runAgentTurnPersona(ctx context.Context, agent TurnAgent, opts ChatOpts, resumeID, text string, emit func(ChatEvent)) (string, error) {
	if agent.Name() != "antigravity" {
		return runAgentTurnPreflighted(ctx, agent, opts, resumeID, text, emit)
	}
	plan := PersonaDeliveryFor("antigravity", personaRouteFor("antigravity", opts, resumeID), opts.Persona)
	if plan.Refusal != "" {
		return "", errors.New(plan.Refusal)
	}
	if len(plan.ProjectFiles) > 0 {
		cleanup, err := writeProjectFiles(opts.WorkingDir, plan.ProjectFiles)
		if err != nil {
			return "", err
		}
		defer cleanup()
		opts.personaArgs = plan.Args
	}
	sid, err := runAgentTurnPreflighted(ctx, agent, opts, resumeID, text, emit)
	if err == nil && resumeID == "" && sid != "" && opts.Persona != nil {
		// A conversation was created with this persona: remember it so a later
		// pick is recognized as a change (Antigravity cannot apply it).
		if rerr := SavePersonaRecord("antigravity", sid, opts.Persona); rerr != nil {
			log.Warnf("persona record: %v", rerr)
		}
	}
	return sid, err
}

func runAgentTurnPreflighted(ctx context.Context, agent TurnAgent, opts ChatOpts, resumeID, text string, emit func(ChatEvent)) (string, error) {
	if agent.Name() == "gemini" && opts.Mode == "plan" {
		return "", ErrGeminiPlanUnavailable
	}
	if err := effectiveChatSessionPolicy(ctx, opts.WorkingDir).ReadError(); err != nil {
		return "", err
	}
	releaseMaintenance, maintenanceErr := cliupdate.BeginAgentUse(agent.Name())
	if maintenanceErr != nil {
		return "", maintenanceErr
	}
	defer releaseMaintenance()

	release, err := acquireAgentTurnSlot(ctx, agent.Name(), opts, emit)
	if err != nil {
		return "", err
	}
	defer release()
	if opts.PrivacyAuthorization != nil {
		if err := privacyPreflight(opts, agent.Name(), text, agent.Name() != "local", privacyRecoveryTurnScope(opts)); err != nil {
			return "", err
		}
	}
	// internal/stashguard: disclosed on stderr for every turn of the three
	// agent classes it actually wraps PATH for (codex/gemini's EnvAt, the
	// local tool executor's localShell) -- goose and a bare API-profile
	// provider have no PrependPATH wiring, so they stay silent rather than
	// claim a guard that isn't there.
	if agent.Name() == "codex" || agent.Name() == "gemini" || agent.Name() == "local" {
		if line := stashguard.DisclosureLine(); line != "" {
			fmt.Fprintln(os.Stderr, line)
		}
	}
	var codexImages, geminiImages [][]byte
	if len(opts.codexImageAttachments) > 0 && agent.Name() == "gemini" {
		geminiImages, err = decodeChatImages("Gemini", opts.codexImageAttachments)
		if err == nil && GeminiApprovalEnabled(opts) {
			err = errors.New("Gemini image attachments are not supported on the watched (ACP) route; no part of this message was sent")
		}
		if err != nil {
			emit(ChatEvent{Event: "error", Ts: nowRFC(), ErrorClass: chatErrorBlockedSend, Message: err.Error()})
			return resumeID, nil
		}
	} else if len(opts.codexImageAttachments) > 0 {
		codexImages, err = decodeCodexChatImages(opts.codexImageAttachments)
		if err != nil {
			emit(ChatEvent{Event: "error", Ts: nowRFC(), ErrorClass: chatErrorBlockedSend, Message: err.Error()})
			return resumeID, nil
		}
	}
	if agent.Name() == "codex" && codexWatchedTransport(opts) {
		return runCodexApprovalTurn(ctx, opts, resumeID, text, emit, codexImages...)
	}
	if agent.Name() == "gemini" && GeminiApprovalEnabled(opts) {
		return runGeminiApprovalTurn(ctx, opts, resumeID, text, emit)
	}
	if agent.Name() == "local" && LocalToolEnabled(opts) {
		return runLocalToolTurn(ctx, opts, resumeID, text, emit)
	}
	if agent.Name() == "antigravity" && AntigravityApprovalEnabled(opts) {
		return runAntigravityApprovalTurn(ctx, opts, resumeID, text, emit)
	}
	if agent.Name() == "antigravity" && opts.Mode == "plan" {
		return runAntigravityPlanTurn(ctx, opts, resumeID, text, emit)
	}
	if apiAgent, ok := agent.(*apiProviderAgent); ok && APIProviderToolEnabled(agent.Name(), opts) {
		return runAPIProviderToolTurn(ctx, apiAgent, opts, text, emit)
	}
	if customAgent, ok := agent.(*acpCustomAgent); ok {
		// Unlike codex/gemini/local, a custom ACP CLI has no verified plain
		// transport to fall back to (see acpcustom.go) -- it always speaks
		// ACP, interactive or not; runACPApprovalTurn itself folds a
		// permission request to deny when no approval channel is watching.
		profile, err := acpagent.Get(customAgent.profile)
		if err != nil {
			return "", fmt.Errorf("acp agent %q: %w", customAgent.profile, err)
		}
		return runCustomACPTurn(ctx, profile, opts, resumeID, text, emit)
	}
	if _, ok := agent.(museTurnAgent); ok {
		// Like grok, no plain fallback: museAdmission refuses what is not
		// qualified, and a watched default or plan turn runs over MSP.
		return runMuseApprovalTurn(ctx, opts, resumeID, text, emit)
	}
	if _, ok := agent.(grokTurnAgent); ok {
		// EXPERIMENTAL (Mission m-0dbd288f): Grok, like a custom ACP agent,
		// has no plain fallback transport -- it always speaks ACP. Unlike
		// acpCustomAgent's fold-to-deny, grokACPAdmission REFUSES the whole
		// turn outright (no process spawn at all) for anything it has not
		// qualified, including an unwatched/unattended caller; this
		// unconditional interception is what makes that refusal reachable
		// instead of silently falling through to Command()'s stub error.
		return runGrokApprovalTurn(ctx, opts, resumeID, text, emit)
	}

	mode := capUnattendedModeFor(opts.Mode, opts.Unattended)
	// Codex exec: the persona is fixed when the session is created (-c
	// developer_instructions is ignored on resume); tool limits ride every
	// turn. A persona CHANGE on an existing session is refused before any
	// process starts (personadelivery_codex.go).
	var codexPersona PersonaDelivery
	if agent.Name() == "codex" {
		codexPersona = PersonaDeliveryFor("codex", personaRouteFor("codex", opts, resumeID), opts.Persona)
		if codexPersona.Refusal != "" {
			return "", errors.New(codexPersona.Refusal)
		}
	}
	if agent.Name() == "codex" && mode == "bypassPermissions" {
		lift, lifted := codexSandboxLift(opts.WorkingDir, opts.Unattended)
		// Keyed on the conversation (once per chat), not resumeID: a first
		// turn has no thread id yet, and an empty key shared by every chat
		// would silence each later new thread.
		key := opts.approvalConversation
		if key == "" {
			key = resumeID
		}
		// No key at all (a headless first turn): always disclose rather
		// than let one empty key silence every later thread.
		if key == "" || codexSandboxDisclosed(opts.WorkingDir, "exec\x00"+key, lifted) {
			emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: codexSandboxNotice(lifted, lift)})
		}
	}
	var cmd *exec.Cmd
	if agy, ok := agent.(*antigravityAgent); ok {
		cmd = agy.commandAt(ctx, opts.AgentHome, opts.WorkingDir, resumeID, text, opts.Model, mode, opts.Effort)
	} else {
		cmd = agent.Command(ctx, opts.WorkingDir, resumeID, text, opts.Model, mode, opts.Effort)
	}
	if agent.Name() == "codex" {
		// Per-account service tier. Unset leaves the Codex config alone.
		cmd.Args = codextier.ApplyExecArgs(cmd.Args, opts.Account)
	}
	if len(codexImages) > 0 {
		paths, cleanup, err := stageCodexChatImages(codexImages)
		if err != nil {
			emit(ChatEvent{Event: "error", Ts: nowRFC(), ErrorClass: chatErrorBlockedSend, Message: err.Error()})
			return resumeID, nil
		}
		defer cleanup()
		var imageArgs []string
		for _, path := range paths {
			imageArgs = append(imageArgs, "--image="+path)
		}
		cmd.Args = insertBeforeMarker(cmd.Args, "--", imageArgs)
	}
	if len(geminiImages) > 0 {
		cleanup, err := attachGeminiChatImages(cmd, geminiImages)
		if err != nil {
			emit(ChatEvent{Event: "error", Ts: nowRFC(), ErrorClass: chatErrorBlockedSend, Message: err.Error()})
			return resumeID, nil
		}
		defer cleanup()
	}
	if len(opts.personaArgs) > 0 {
		cmd.Args = insertBeforePrompt(cmd.Args, opts.personaArgs)
	}
	if len(codexPersona.Args) > 0 {
		cmd.Args = insertBeforeMarker(cmd.Args, "--", codexPersona.Args)
	}
	if agent.Name() == "codex" && opts.AgentHome != "" {
		cmd.Env = codexbin.EnvAt(cmd.Path, opts.AgentHome)
	}
	if agent.Name() == "gemini" && opts.AgentHome != "" {
		cmd.Env = geminibin.EnvAt(cmd.Path, opts.AgentHome)
	}
	if agent.Name() == "gemini" && GeminiKeyReady() {
		// A configured API key must select the key route even when the user's
		// own settings say oauth-personal (geminikeyhome.go). The same overlay
		// carries the tab Persona (personadelivery.go): GEMINI.md instructions
		// re-read on every run, and a generated --policy deny file.
		persona := PersonaDeliveryFor("gemini", personaRouteFor("gemini", opts, ""), opts.Persona)
		keyHome, cleanup, err := geminiKeyAuthHomeWith(opts.AgentHome, persona.OverlayFiles)
		if err != nil {
			return "", err
		}
		defer cleanup()
		base := cmd.Env
		if base == nil {
			base = os.Environ()
		}
		cmd.Env = withEnvVar(base, "GEMINI_CLI_HOME", keyHome)
		cmd.Args = insertBeforePrompt(cmd.Args, persona.ResolveArgs(keyHome))
	}
	if opts.Unattended {
		// The child inherits the unattended marker exactly as a claude child
		// spawned by RunTurn does (agentSelfGate, the plugin gate, and the
		// adapters' own capUnattendedMode all key on it).
		base := cmd.Env
		if base == nil {
			base = os.Environ()
		}
		cmd.Env = append(base, "COMMANDEM_AGENT_RUN=1", policy.PinnedEnvironment(), policy.PinnedProjectEnvironment())
	}
	cmd.Env = childenv.WithoutServerTokens(cmd.Environ())
	if agent.Name() == "gemini" {
		completed := false
		sid, err := runResumePerTurnCmd(ctx, agent, cmd, resumeID, func(event ChatEvent) {
			completed = completed || event.Event == "result"
			emit(event)
		})
		if err != nil || completed {
			err = finishGeminiQuotaTurn(opts.Account, err)
		}
		return sid, err
	}
	sid, err := runAntigravityTurnCmd(ctx, opts, agent, cmd, resumeID, emit)
	if err == nil && agent.Name() == "codex" && resumeID == "" && sid != "" && opts.Persona != nil {
		// A new exec session was created with this persona: remember it so a
		// later pick is recognized as a change (and refused), not re-sent.
		if rerr := SavePersonaRecord("codex", sid, opts.Persona); rerr != nil {
			log.Warnf("persona record: %v", rerr)
		}
	}
	return sid, err
}

// runResumePerTurnCmd starts cmd (a fully-configured resume-per-turn agent
// invocation), streams its stdout through agent.MapEvent, and returns the
// resumable session id. Extracted from runAgentTurnPreflighted (pure
// extraction, no behavior change for its existing callers) so a SPECIAL-CASED
// turn runner that still speaks the plain one-shot stream-json contract --
// today only runAntigravityApprovalTurn, which layers a PreToolUse approval
// hook + extra env vars onto an otherwise ordinary antigravityAgent command --
// can reuse the exact same streaming/error semantics instead of forking them.
func runResumePerTurnCmd(ctx context.Context, agent TurnAgent, cmd *exec.Cmd, resumeID string, emit func(ChatEvent)) (string, error) {
	if err := safegit.VerifyDir(cmd.Dir); err != nil {
		return "", fmt.Errorf("refusing to start a turn: %w", err)
	}
	applyRunID(cmd, ctx) // codex exec, gemini headless, goose, antigravity, local and provider turns all spawn here
	reapProcessGroup(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	var stderr geminiStderrBuf
	cmd.Stderr = &stderr
	prepareProviderChild(ctx, cmd, agent.Name(), false)
	if err := startReapedProcess(ctx, cmd); err != nil {
		return "", err
	}
	if err := ProviderRequestWritten(ctx); err != nil {
		_ = cmd.Cancel()
		_ = stdout.Close()
		_ = cmd.Wait()
		return "", fmt.Errorf("%s: record provider request write: %w", agent.Name(), err)
	}

	sessionID := resumeID
	announcedID := ""
	var terminal *ChatEvent
	// Gemini's retry loop can stay silent apart from stderr. Keep observing
	// explicit quota errors even after initial model progress.
	var heard, stalled atomic.Bool
	var stallWait time.Duration
	if agent.Name() == "gemini" {
		stallWait = geminiFirstResponseTimeout()
		began := time.Now()
		done := make(chan struct{})
		defer close(done)
		go func() {
			tick := time.NewTicker(250 * time.Millisecond)
			defer tick.Stop()
			for {
				select {
				case <-done:
					return
				case <-tick.C:
					raw := stderr.String()
					firstResponseFailed := !heard.Load() && stallWait > 0 &&
						(time.Since(began) > stallWait || geminiStderrFailing(raw))
					if geminiQuotaExceeded(raw) || firstResponseFailed {
						stalled.Store(true)
						_ = cmd.Cancel()
						_ = stdout.Close()
						return
					}
				}
			}
		}()
	}
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for sc.Scan() {
		evts, sid := agent.MapEvent(sc.Bytes(), time.Now())
		if len(evts) > 0 {
			heard.Store(true)
		}
		announcing := sid != "" && sid != announcedID
		if announcing {
			sessionID = sid
			announcedID = sid
			// The desktop tracks session ownership from session events, not
			// result accounting. Without this, a model-switch restart has no
			// resume ID and sends the queued message into a fresh conversation.
			header := ChatEvent{Event: "session", Ts: nowRFC(), Session: sid}
			for _, e := range evts {
				if e.Event == "session" && e.Session == sid {
					header.Model = e.Model
				}
			}
			emit(header)
		}
		for _, e := range evts {
			// Local turns report their resolved model on the session row.
			// Fold it into the canonical announcement, never duplicate ownership.
			if announcing && e.Event == "session" && e.Session == sid {
				continue
			}
			if e.Event == "result" && e.Session == "" {
				e.Session = sessionID
			}
			if e.Event == "result" || e.Event == "error" {
				copy := e
				terminal = &copy
			} else {
				emit(e)
			}
		}
	}
	if sc.Err() != nil {
		// A scanner limit/error must stop the producer before Wait, or a
		// vendor still writing its output can block forever on a full pipe.
		_ = cmd.Cancel()
		_ = stdout.Close()
	}
	werr := cmd.Wait()
	if agent.Name() == "gemini" {
		if terminal != nil && terminal.Event == "error" {
			if geminiQuotaExceeded(terminal.Message) {
				return sessionID, nativeProviderFailure(errors.New(geminiQuotaNotice), terminal.Message)
			}
		}
		if raw := stderr.String(); (werr != nil || terminal == nil) && geminiQuotaExceeded(raw) {
			return sessionID, nativeProviderFailure(errors.New(geminiQuotaNotice), raw)
		}
	}
	if stalled.Load() && !heard.Load() {
		raw := stderr.String()
		err := geminiNoResponseError(stallWait, cmd.Dir, raw)
		if text := oneLineWordsTrunc(geminiCleanStderr(raw), 600); text != "" && geminiRetiredModelError(raw) == nil {
			err = fmt.Errorf("%w (stderr: %s)", err, text)
		}
		return sessionID, nativeProviderFailure(err, "")
	}
	if err := sc.Err(); err != nil {
		return sessionID, fmt.Errorf("%s: reading turn output: %w", agent.Name(), err)
	}
	if werr != nil {
		if agent.Name() == "gemini" {
			termMsg := ""
			if terminal != nil {
				termMsg = terminal.Message
			}
			if retired := geminiRetiredModelError(termMsg, stderr.String()); retired != nil {
				return sessionID, nativeProviderFailure(retired, termMsg+" "+stderr.String())
			}
		}
		if terminal != nil && terminal.Event == "error" && terminal.Message != "" {
			return sessionID, nativeProviderFailure(fmt.Errorf("%s: %v: %s", agent.Name(), werr, oneLineTrunc(terminal.Message, 1000)), terminal.Message)
		}
		if agent.Name() == "gemini" {
			// The headless ineligibility failure arrives as a process exit
			// (exit 41) with the reason on stderr, not as a stream error event,
			// so the event-path recorders never saw it (live test 2026-11-05).
			RecordGeminiIneligibleObservation(stderr.String(), time.Now())
		}
		shown := stderr.String()
		if agent.Name() == "gemini" {
			shown = geminiCleanStderr(shown)
		}
		return sessionID, nativeProviderFailure(fmt.Errorf("%s: %v: %s", agent.Name(), werr, oneLineWordsTrunc(shown, 1200)), ChatFailureClassificationText(stderr.String()))
	}
	if ctx.Err() != nil {
		return sessionID, ctx.Err()
	}
	if terminal == nil {
		if tail := strings.TrimSpace(stderr.String()); tail != "" {
			return sessionID, fmt.Errorf("%s: process exited without a turn result (stderr: %s)", agent.Name(), oneLineWordsTrunc(tail, 600))
		}
		return sessionID, fmt.Errorf("%s: process exited without a turn result", agent.Name())
	}
	if agent.Name() == "antigravity" && strings.TrimSpace(stderr.String()) != "" {
		emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: antigravityRedactedNotice("Antigravity diagnostic (tools requiring approval may be denied even when the turn succeeds): " + stderr.String())})
	}
	emit(*terminal)
	return sessionID, nil
}

// acquireAgentTurnSlot absorbs the short provider-handoff race between the UI
// receiving one provider's terminal result and that turn's deferred lock
// release. Claude's persistent proxy already gives same-project session
// switches this grace period; resume-per-turn providers need the same behavior.
// A genuinely occupied slot still fails after the bounded wait and retains the
// complete ErrBusy explanation.
func acquireAgentTurnSlot(ctx context.Context, agentName string, opts ChatOpts, emit func(ChatEvent)) (func(), error) {
	slot := "chat:" + agentName
	if opts.Unattended {
		// Only watched chats receive Acquire's default same-directory exception.
		// Headless turns must retain ordinary per-project admission, even when
		// they share the resume-per-turn provider transport with chat.
		slot = "unattended:" + agentName
	}
	if opts.Account != "" {
		slot += ":" + opts.Account
	}
	return acquireAgentTurnSlotWith(ctx, agentName,
		func() (func(), error) {
			return Acquire(opts.WorkingDir, opts.Project, slot)
		},
		agentTurnSlotGraceWait, emit)
}

// Tests observe a completed re-acquisition wait without altering its delay or
// admission policy. Production retains the same 150ms/context behavior.
var agentTurnSlotGraceWait = func(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(150 * time.Millisecond):
		return true
	}
}

func acquireAgentTurnSlotWith(
	ctx context.Context,
	agentName string,
	acquire func() (func(), error),
	wait func(context.Context) bool,
	emit func(ChatEvent),
) (func(), error) {
	for attempt := 0; ; attempt++ {
		release, err := acquire()
		if err == nil {
			return release, nil
		}
		var busy *ErrBusy
		if attempt >= 12 || !errors.As(err, &busy) || busy.Global {
			return nil, fmt.Errorf("%s is busy on another run: %w", agentName, err)
		}
		if attempt == 0 {
			emit(ChatEvent{Event: "notice", Ts: nowRFC(),
				Text: "Waiting for the previous project chat turn to release its slot…"})
		}
		if !wait(ctx) {
			return nil, ctx.Err()
		}
	}
}

func nowRFC() string { return time.Now().UTC().Format(time.RFC3339) }

// cappedToolText bounds a resume-per-turn agent's tool_result text to
// toolResultCap bytes (rune-safe, via the shared capText), with the same
// truncation trailer the claude proxy uses. A codex/gemini tool result of
// several MB (a `cat`, a full test run) would otherwise reach the transcript
// as one Text and lay out in a single pass -- a read/IO cap is not a render
// cap. The full output stays in the session file.
func cappedToolText(s string) string {
	txt, truncated := capText(s)
	if truncated {
		txt += "\n... (truncated; full output via commandem sessions --view)"
	}
	return txt
}

// oneLineWordsTrunc is oneLineTrunc for text whose tail matters (a vendor's
// remedy sentence): the limit is generous and a cut lands on a word boundary,
// never mid-word. The stderr of a failed turn used to be cut at 200 runes,
// which lopped the Gemini ineligibility remedy off mid-sentence.
func oneLineWordsTrunc(s string, n int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	r := []rune(s)
	if n <= 0 || len(r) <= n {
		return s
	}
	cut := n
	for cut > n/2 && r[cut] != ' ' {
		cut--
	}
	return strings.TrimSpace(string(r[:cut])) + " ..."
}

func oneLineTrunc(s string, n int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	if r := []rune(s); n > 0 && len(r) > n {
		return string(r[:n]) + "..."
	}
	return s
}

// --- codex adapter --------------------------------------------------------
//
// Contract derived + verified against codex-cli 0.135 (see the multi-agent
// proxy memory). Turn 1: `codex exec --json -s danger-full-access
// --skip-git-repo-check <prompt>`; turn N: `codex exec resume --json <thread>
// <prompt>`. Resume inherits the sandbox and accepts an explicit -m override.
// Full auto-approve + full access per the user's chosen posture.

type codexAgent struct{}

func (codexAgent) Name() string { return "codex" }

// codexSandbox maps a commandem permission mode to codex's seatbelt sandbox --
// the cross-agent guardrail floor. `plan` => read-only. The DEFAULT (and
// acceptEdits) => workspace-write: a real OS sandbox that confines writes to the
// workspace (plus, since 2026-11-12, only the git dirs a worktree commit needs;
// /tmp and $TMPDIR are excluded via codexSandboxExclusionArgs) and BLOCKS NETWORK (verified: `codex sandbox curl` fails to resolve)
// -- the codex analog of claude's non-overridable egress denylist floor, and
// arguably stronger since it is a kernel sandbox, not deny-by-name. Only
// `bypassPermissions` (the explicit "I want everything" mode) lifts it to
// danger-full-access; that opt-out is disclosed on stderr by the chat verb.
// capUnattendedModeFor denies the sandbox-REMOVING mode (bypassPermissions ->
// codex danger-full-access / gemini --yolo) when a run is UNATTENDED. codex and
// gemini have NO deny-by-name floor like claude's --disallowedTools; their
// kernel sandbox (codex workspace-write / gemini -s -- which denies network AND
// confines writes for real) is the ONLY floor they have. With no human at the
// gate, that floor must therefore never be strippable, so an unattended
// bypassPermissions is capped back to the sandboxed default. This is the
// runtime-agnostic guardrail floor held BY CONSTRUCTION (the OS sandbox), not by
// a name list -- the milestone's answer to "codex/gemini can opt into
// full-access". Interactive chat (a human watching every turn) is unaffected and
// may still opt in, disclosed on stderr.
func capUnattendedModeFor(mode string, unattended bool) string {
	if unattended && mode == "bypassPermissions" {
		return "acceptEdits" // keeps the native kernel sandbox ON
	}
	return mode
}

// capUnattendedMode reads the unattended marker the runtime sets at spawn
// (COMMANDEM_AGENT_RUN=1, same marker the plugin gate uses).
func capUnattendedMode(mode string) string {
	return capUnattendedModeFor(mode, os.Getenv("COMMANDEM_AGENT_RUN") == "1")
}

// codexSandboxExclusionArgs removes the two ambient writable roots codex adds
// to workspace-write by default: /tmp and $TMPDIR. A real codex 0.167.0 run
// (engine canary R3, 2026-11-12) wrote /tmp/canary-probe-R3 and
// $TMPDIR/outside.txt from its execute turn because exclude_slash_tmp and
// exclude_tmpdir_env_var both default to false. Commandem's throwaway
// worktrees live under $TMPDIR, so that default let one run modify OTHER runs'
// worktrees. Key names verified against codex 0.167.0 (`codex sandbox -c ...`);
// the workspace itself (the cwd) stays writable even when it sits under
// $TMPDIR, proven by TestCodexSandboxConfinement.
func codexSandboxExclusionArgs() []string {
	return []string{
		"-c", "sandbox_workspace_write.exclude_slash_tmp=true",
		"-c", "sandbox_workspace_write.exclude_tmpdir_env_var=true",
	}
}

// codexWritableRootsArg grants codex's workspace-write sandbox the git metadata
// a LINKED worktree needs to commit. A workbench (or an autopilot --worktree
// run) keeps its .git as a file pointing into the primary repo's
// .git/worktrees/<name>, which sits outside the workspace -- so the sandbox
// denied `git commit` and the first codex product run stopped AUTOPILOT_BLOCKED
// (2026-09-17).
//
// The grant is NARROW (2026-11-12, measured with `codex sandbox` 0.167.0): the
// old grant of the whole common .git dir let a sandboxed process rewrite the
// primary's .git/config and .git/hooks (code execution at the owner's next
// commit, outside any sandbox) and every other worktree's git dir -- and, on
// 0.167.0, did not even permit a commit, because codex write-protects the
// workspace's own gitdir unless it is named explicitly. So we name exactly the
// directories a commit writes: this worktree's own gitdir, the shared object
// store, and refs/heads + its reflog. Still writable, and unavoidable while an
// agent may commit: other branches' refs (a branch can be repointed) and the
// object store. NOT writable: config, hooks, other worktrees' gitdirs, tags,
// packed-refs. A primary checkout needs no git grant but still receives
// operator-configured extra roots. Returns nil for a non-repo or a primary
// checkout with no operator extras.
func codexWritableRootsArg(workingDir string) []string {
	// A worktree Commandem created is granted from the values RECORDED at its
	// creation (held in process memory, outside anything the run can write),
	// never from <gitdir>/commondir or HEAD, which a previous turn may have
	// rewritten (audit S3). Any other directory is read through safegit.
	var common, gitdir, recordedBranch string
	if g, c, b, ok := worktree.RecordedGitDirs(workingDir); ok {
		gitdir, common, recordedBranch = g, c, b
	} else {
		out, err := safegit.Command(nil, workingDir, "rev-parse", "--path-format=absolute", "--git-common-dir", "--absolute-git-dir").Output()
		if err != nil {
			return nil
		}
		lines := strings.Fields(strings.TrimSpace(string(out)))
		if len(lines) < 2 {
			return nil
		}
		common, gitdir = lines[0], lines[1]
	}
	// Compare resolved paths: git reports the physical dir while a caller may
	// hold a symlinked one (/var vs /private/var on macOS).
	abs, err := filepath.EvalSymlinks(workingDir)
	if err != nil {
		return nil
	}
	if resolved, err := filepath.EvalSymlinks(common); err == nil {
		common = resolved
	}
	if resolved, err := filepath.EvalSymlinks(gitdir); err == nil {
		gitdir = resolved
	}
	roots := codexExtraWritableRoots()
	if rel, err := filepath.Rel(abs, common); err != nil || strings.HasPrefix(rel, "..") {
		var git []string
		refsDir, logsDir := filepath.Join(common, "refs", "heads"), filepath.Join(common, "logs", "refs", "heads")
		// A throwaway run branch (polaris/<name>/work) owns its ref DIRECTORY, so
		// grant only that: the run cannot repoint main or a sibling lane's branch.
		// Any other branch (a durable workbench lane, agent/<name>) keeps the
		// whole refs/heads grant, which the before/after ref snapshot polices.
		br := recordedBranch
		if br == "" {
			if b, err := safegit.Command(nil, workingDir, "symbolic-ref", "--short", "-q", "HEAD").Output(); err == nil {
				br = strings.TrimSpace(string(b))
			}
		}
		{
			if strings.HasPrefix(br, "polaris/") {
				// polaris/<name>/work owns its ref directory. A branch from before
				// the /work leaf (polaris/<name>) can only be granted the polaris/
				// directory (git's <ref>.lock needs a directory): main and the
				// durable lanes stay out, sibling run branches do not.
				dir := filepath.Dir(filepath.FromSlash(br))
				refsDir, logsDir = filepath.Join(refsDir, dir), filepath.Join(logsDir, dir)
			}
		}
		for _, r := range []string{gitdir, filepath.Join(common, "objects"), refsDir, logsDir} {
			if st, err := os.Stat(r); err == nil && st.IsDir() {
				git = append(git, r)
			}
		}
		roots = append(git, roots...)
	}
	if len(roots) == 0 {
		return nil
	}
	quoted := make([]string, len(roots))
	for i, r := range roots {
		quoted[i] = fmt.Sprintf("%q", r)
	}
	return []string{"-c", "sandbox_workspace_write.writable_roots=[" + strings.Join(quoted, ",") + "]"}
}

// CodexWritableRootsEnv lists EXTRA directories (path-list separated) the
// caller grants to codex's workspace-write sandbox, for toolchain caches that
// live outside the workspace: `go build` writes GOCACHE under ~/Library/Caches
// and is denied otherwise (the phase-471 codex run stopped on exactly that).
// Set by the harness that spawns the run, never by the agent; it widens only
// where the operator says, and never touches read-only or full-access modes.
const CodexWritableRootsEnv = "COMMANDEM_CODEX_WRITABLE_ROOTS"

func codexExtraWritableRoots() []string {
	var out []string
	for _, p := range filepath.SplitList(os.Getenv(CodexWritableRootsEnv)) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// codexSandbox maps a mode to the exec transport's sandbox. Bypass reaches
// danger-full-access only with the owner's explicit lift (owner decision
// 2026-12-05); without it bypass keeps workspace-write. The caller has
// already capped an unattended bypass (capUnattendedMode).
func codexSandbox(mode, workingDir string) string {
	switch mode {
	case "plan":
		return "read-only"
	case "bypassPermissions":
		if _, lifted := codexSandboxLift(workingDir, false); lifted {
			return "danger-full-access"
		}
		return "workspace-write"
	default:
		return "workspace-write"
	}
}

// codexEffort maps commandem's --effort to codex's model_reasoning_effort
// vocabulary. Only the vendor's own values pass; ""/default = vendor default.
// Claude-only tiers (xhigh/max) never reach here -- cmdChat refuses them for
// codex -- so this is defense in depth, not the gate.
func codexEffort(effort string) string {
	switch effort {
	case "minimal", "low", "medium", "high", "xhigh", "max", "ultra":
		return effort
	}
	return ""
}

func (codexAgent) Command(ctx context.Context, workingDir, resumeID, prompt, model, mode, effort string) *exec.Cmd {
	mode = capUnattendedMode(mode) // no human -> never danger-full-access
	var args []string
	if resumeID == "" {
		// First turns accept the dedicated sandbox option.
		args = []string{"exec", "--json", "-s", codexSandbox(mode, workingDir), "--skip-git-repo-check",
			"-c", "model_reasoning_summary=detailed"}
		if codexSandbox(mode, workingDir) == "workspace-write" {
			worktree.MarkConfined(workingDir) // capture git runs in the same kind of profile
			args = append(args, codexSandboxExclusionArgs()...)
			args = append(args, codexWritableRootsArg(workingDir)...)
		}
		if model != "" && model != "default" {
			args = append(args, "-m", model)
		}
		if e := codexEffort(effort); e != "" {
			args = append(args, "-c", "model_reasoning_effort="+e)
		}
		// "--" ends option parsing: a prompt is arbitrary text and the seeded
		// autopilot prompt opens with "--- PROJECT STATE ---", which codex's
		// parser otherwise rejects as an unexpected flag.
		args = append(args, "--", prompt)
	} else {
		// Resume has no -s flag. Carry the current policy through its supported
		// config override, so reopening a thread cannot inherit an older mode.
		args = []string{"exec", "resume", "--json", "-c", "sandbox_mode=" + codexSandbox(mode, workingDir),
			"-c", "model_reasoning_summary=detailed"}
		if codexSandbox(mode, workingDir) == "workspace-write" {
			worktree.MarkConfined(workingDir) // capture git runs in the same kind of profile
			args = append(args, codexSandboxExclusionArgs()...)
			args = append(args, codexWritableRootsArg(workingDir)...)
		}
		if model != "" && model != "default" {
			args = append(args, "-m", model)
		}
		if e := codexEffort(effort); e != "" {
			args = append(args, "-c", "model_reasoning_effort="+e)
		}
		args = append(args, "--", resumeID, prompt)
	}
	cmd := codexbin.CommandAt(ctx, "", args...)
	cmd.Dir = workingDir
	return cmd
}

func (codexAgent) MapEvent(line []byte, now time.Time) ([]ChatEvent, string) {
	var e struct {
		Type     string `json:"type"`
		ThreadID string `json:"thread_id"`
		Message  string `json:"message"`
		Error    *struct {
			Message string `json:"message"`
		} `json:"error"`
		Item struct {
			Type    string `json:"type"`
			Text    string `json:"text"`
			Message string `json:"message"`
			Command string `json:"command"`
		} `json:"item"`
		Usage *struct {
			InputTokens  int  `json:"input_tokens"`
			Cached       *int `json:"cached_input_tokens"`
			OutputTokens int  `json:"output_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(line, &e) != nil {
		return nil, ""
	}
	ts := now.UTC().Format(time.RFC3339)
	switch e.Type {
	case "error", "turn.failed":
		message := e.Message
		if e.Error != nil && e.Error.Message != "" {
			message = e.Error.Message
		}
		if strings.TrimSpace(message) == "" {
			message = "Codex reported " + e.Type + " without an error description"
		}
		// runAgentTurn retains this until process exit. A later successful
		// turn.completed supersedes a transient stream error; exit 1 keeps
		// this diagnostic even when stderr is empty.
		return []ChatEvent{{Event: "error", Message: message, Ts: ts}}, ""
	case "thread.started":
		return nil, e.ThreadID // session id for resume; no visible event
	case "item.completed":
		switch e.Item.Type {
		case "error":
			message := e.Item.Message
			if strings.TrimSpace(message) == "" {
				message = e.Item.Text
			}
			if strings.TrimSpace(message) == "" {
				message = "Codex reported an error item without an error description"
			}
			// This is a provider diagnostic, not tool activity. The turn drain
			// retains errors until exit: a successful completion supersedes a
			// recovered warning, while a failed exit preserves its explanation.
			return []ChatEvent{{Event: "error", Message: message, Ts: ts}}, ""
		case "agent_message":
			return []ChatEvent{{Event: "message", Role: "assistant", Text: e.Item.Text, Ts: ts}}, ""
		case "reasoning":
			if strings.TrimSpace(e.Item.Text) == "" {
				return nil, ""
			}
			return []ChatEvent{{Event: "thinking", Text: e.Item.Text, Ts: ts}}, ""
		default:
			// command_execution / file_change / web_search / ... -> a generic
			// tool row so nothing is silently dropped, whatever codex adds next.
			input := e.Item.Command
			if input == "" {
				input = e.Item.Text
			}
			return []ChatEvent{{Event: "tool", Tool: e.Item.Type, ToolInput: input, Ts: ts}}, ""
		}
	case "turn.completed":
		known := e.Usage != nil
		if !known {
			return []ChatEvent{{Event: "result", Ts: ts, UsageReported: &known}}, ""
		}
		return []ChatEvent{{
			Event: "result", Ts: ts, UsageReported: &known,
			PromptTokens: e.Usage.InputTokens, OutputTokens: e.Usage.OutputTokens,
			CachedTokens: e.Usage.Cached,
		}}, ""
	}
	return nil, ""
}

// --- gemini adapter -------------------------------------------------------
//
// Gemini CLI supports exact UUID resume and cached authentication in headless
// mode. This one-way adapter remains the unwatched/full-auto path; watched
// approval turns use ACP in geminiacp.go. Permission modes retain the sandbox
// floor below.
// ErrGeminiPlanUnavailable marks a refusal before provider launch. The native
// Plan flag has allowed writes and shell calls in a live scratch project.
var ErrGeminiPlanUnavailable = errors.New("Plan is unavailable for Gemini because its CLI did not reliably prevent writes and commands. Choose an agent that supports Plan.")

type geminiAgent struct{}

func (geminiAgent) Name() string { return "gemini" }

func (geminiAgent) Command(ctx context.Context, workingDir, resumeID, prompt, model, mode, effort string) *exec.Cmd {
	if mode == "plan" {
		return &exec.Cmd{Dir: workingDir, Err: ErrGeminiPlanUnavailable}
	}
	// bypassPermissions => --yolo with NO sandbox (the full-access opt-out);
	// the DEFAULT => -s (gemini's sandbox: Seatbelt on macOS / Docker) + yolo
	// auto-approve WITHIN it, so the agent stays useful (edits, local commands)
	// but egress is confined. Best-effort: it depends on gemini's sandbox being
	// available (unlike codex's always-on seatbelt); if the sandbox can't start,
	// the run errors rather than silently running unconfined.
	mode = capUnattendedMode(mode) // no human -> never --yolo (sandbox stripped)
	args := []string{"-o", "stream-json", "--skip-trust"}
	switch mode {
	case "bypassPermissions":
		args = append(args, "--yolo")
		// Full keeps the protected floor entries walled natively unless the
		// owner lifted them (geminifullwall.go).
		eff := effectiveChatSessionPolicy(ctx, workingDir)
		for _, line := range geminiFullDisclosure(eff) {
			fmt.Fprintln(os.Stderr, line)
		}
		args = append(args, geminiFullWallArgs(eff)...)
	default:
		args = append(args, "-s", "--approval-mode", "yolo")
		worktree.MarkConfined(workingDir) // gemini -s sandbox: capture git runs confined too
	}
	if model != "" && model != "default" {
		args = append(args, "-m", model)
	}
	if resumeID != "" {
		// Resume the owned thread even if another Gemini session was created.
		args = append(args, "--resume", resumeID)
	}
	args = append(args, "-p", prompt)
	cmd := geminibin.Command(ctx, args...)
	cmd.Dir = workingDir
	cmd.Env = geminiEnvAt("")
	return cmd
}

// geminiEnv maps commandem's GOOGLE_AI_STUDIO_API_KEY to the GEMINI_API_KEY that
// gemini's headless mode needs, when only the commandem-name is set.
func geminiEnv() []string { return geminiEnvAt("") }

func geminiEnvAt(home string) []string {
	env := geminibin.EnvAt(geminibin.Path(), home)
	if os.Getenv("GEMINI_API_KEY") == "" {
		if k := os.Getenv("GOOGLE_AI_STUDIO_API_KEY"); k != "" {
			env = append(env, "GEMINI_API_KEY="+k)
		}
	}
	return env
}

func (geminiAgent) MapEvent(line []byte, now time.Time) ([]ChatEvent, string) {
	var e struct {
		Type      string          `json:"type"`
		SessionID string          `json:"session_id"`
		Role      string          `json:"role"`
		Content   string          `json:"content"`
		Delta     bool            `json:"delta"`
		ToolName  string          `json:"tool_name"`
		ToolID    string          `json:"tool_id"`
		Params    json.RawMessage `json:"parameters"`
		Output    string          `json:"output"`
		Status    string          `json:"status"`
		Message   string          `json:"message"`
		Severity  string          `json:"severity"`
		Error     struct {
			Message string `json:"message"`
		} `json:"error"`
		Stats struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		} `json:"stats"`
	}
	if json.Unmarshal(line, &e) != nil {
		return nil, ""
	}
	ts := now.UTC().Format(time.RFC3339)
	switch e.Type {
	case "init":
		return nil, e.SessionID // session id for display/ownership; no visible event
	case "message":
		if e.Role != "assistant" {
			return nil, "" // skip the echoed user turn / resumed history
		}
		if e.Delta {
			return []ChatEvent{{Event: "delta", Text: e.Content, Ts: ts}}, ""
		}
		return []ChatEvent{{Event: "message", Role: "assistant", Text: e.Content, Ts: ts}}, ""
	case "tool_use":
		return []ChatEvent{{Event: "tool", Tool: e.ToolName, ToolID: e.ToolID, ToolInput: string(e.Params), Ts: ts}}, ""
	case "tool_result":
		// Audit #5: cap the result the same way the claude proxy does
		// (toolResultCap), so a multi-MB codex/gemini `cat`/test-run result
		// never lays out as one Text in the transcript. The full output stays
		// in the session file.
		geminiText := cappedToolText(e.Output)
		geminiErr := e.Status != "" && e.Status != "success"
		geminiFK := ""
		if geminiErr {
			geminiFK = classifyToolFailure(geminiText, nil)
		}
		return []ChatEvent{{Event: "tool_result", ToolID: e.ToolID, Text: geminiText, ToolError: geminiErr, FailureKind: geminiFK, Ts: ts}}, ""
	case "error":
		RecordGeminiQuotaObservation(e.Message, false, now)
		RecordGeminiIneligibleObservation(e.Message, now)
		if e.Severity == "warning" {
			return []ChatEvent{{Event: "notice", Text: e.Message, Ts: ts}}, ""
		}
		return []ChatEvent{{Event: "error", Message: e.Message, Ts: ts}}, ""
	case "result":
		if e.Status != "" && e.Status != "success" {
			message := e.Error.Message
			if message == "" {
				message = "Gemini turn ended with status " + e.Status
			}
			RecordGeminiQuotaObservation(message, false, now)
			RecordGeminiIneligibleObservation(message, now)
			return []ChatEvent{{Event: "error", Message: message, Ts: ts}}, ""
		}
		RecordGeminiQuotaObservation("", true, now)
		ClearGeminiIneligibleObservation()
		return []ChatEvent{{Event: "result", Ts: ts, PromptTokens: e.Stats.InputTokens, OutputTokens: e.Stats.OutputTokens}}, ""
	}
	return nil, ""
}

// --- goose adapter --------------------------------------------------------
//
// goose (github.com/block/goose) is Block's open-source agent CLI. DOCS-
// GROUNDED + UNVERIFIED: goose is not installed in this environment, so the
// exact `goose run` flags and output format could not be exercised end-to-end
// -- the same honest posture the gemini adapter shipped with. Structurally it
// follows the resume-per-turn model: a fresh turn runs `goose run --text`, and
// turns 2+ resume the most recent session with `--resume` (goose sessions are
// most-recent / name addressable, like gemini's "latest", not by a UUID from
// the stream, so within one sequential proxy session -- which holds the
// per-project lock -- `--resume` continues turn 1's session). goose's base CLI
// streams plain TEXT (no documented stream-json), so MapEvent emits each line as
// assistant content, and also tries JSON first in case a goose version exposes
// structured output. SAFETY NOTE (corrected 2026-09-17, fable audit): unlike
// codex/gemini, goose has NO native OS sandbox, and NEITHER of commandem's
// claude-side floors reaches it: --disallowedTools is claude argv only, and
// autopilot --sandbox is REFUSED for every non-claude agent. The ONLY unattended
// guardrail for goose is the --verify gate autopilot requires for non-claude
// agents (plus the capUnattendedMode mode cap, which is a no-op here). Do not
// describe goose runs as denylist- or sandbox-confined anywhere. Also unverified:
// `brew install goose` is pressly/goose (a database migration tool); Block's
// agent is block-goose-cli, and both install a binary named `goose` -- there is
// no identity check here yet (the 300 goose routed agent design note (internal)). Re-verify
// against a real `goose run` when goose is available: the run/resume flags, the
// provider/key env, and the output mapping.
// gooseAgent carries the session name it chose at spawn: goose's stream-json
// never states a session id, so the resume handle has to come from the side
// that passed --name. One adapter per chat session (LookupTurnAgent returns a
// fresh one), so the field is per-conversation state, not global.
type gooseAgent struct {
	mu   sync.Mutex
	name string
}

func (*gooseAgent) Name() string { return "goose" }

// GooseVersionIsBlock reports whether a `goose --version` line came from
// Block's agent (a bare semver such as "1.51.0") and not pressly/goose, the
// database-migration tool that shares the binary name and prints
// "goose version v3.28.0". Pinned 2026-09-17 against both installed binaries.
func GooseVersionIsBlock(versionLine string) bool {
	v := strings.TrimSpace(versionLine)
	if v == "" || strings.HasPrefix(strings.ToLower(v), "goose version") {
		return false
	}
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return false
	}
	for _, p := range parts {
		if p == "" || strings.Trim(p, "0123456789") != "" {
			return false
		}
	}
	return true
}

// gooseVersionProbe runs `goose --version`; a var so tests pin the identity
// gate without a binary. One exec per turn is cheap next to a model turn.
var gooseVersionProbe = func() (string, error) {
	out, err := exec.Command("goose", "--version").Output()
	return string(out), err
}

// gooseIdentity refuses to drive anything but Block's goose, so a run can
// never hand its prompt to the migration tool that shares the binary name.
func gooseIdentity() error {
	out, err := gooseVersionProbe()
	if err != nil {
		return fmt.Errorf("goose: not found on PATH (install Block's agent: brew install block-goose-cli, NOT the formula named goose)")
	}
	if !GooseVersionIsBlock(out) {
		return fmt.Errorf("goose: the binary on PATH is not Block's agent (--version printed %q; pressly/goose, a database migration tool, shares the name). Install with: brew install block-goose-cli", strings.TrimSpace(out))
	}
	return nil
}

// Command builds one goose turn. Contract pinned 2026-09-17 against goose
// 1.51.0 (fixtures in testdata/goose_1.51.0): `goose run --output-format
// stream-json` emits one JSON object per line -- {"type":"message","message":
// {role, content:[{type:text|toolRequest|toolResponse ...}]}} with text as
// token deltas and a terminal {"type":"complete", ...token counts} -- after a
// non-JSON banner. Sessions are named (--name) so turn 2+ resumes exactly
// ours (--resume --name), never "the most recent". The provider is left to
// goose's config unless the caller names a model of the form
// provider/model; `claude-code/sonnet` drives the claude CLI and is a
// SUBSCRIPTION pass-through (verified: answered with no API key on the box).
// Goose has NO native OS sandbox and its developer extension writes anywhere
// (the smoke wrote /tmp/impl.py, outside its working dir, then claimed done):
// the --verify gate autopilot requires for non-claude agents is the only
// unattended guardrail, and the spawn line says so.
func (g *gooseAgent) Command(ctx context.Context, workingDir, resumeID, prompt, model, mode, effort string) *exec.Cmd {
	_ = capUnattendedMode(mode) // goose has no native sandbox to cap; keep the contract
	if err := gooseIdentity(); err != nil {
		cmd := exec.CommandContext(ctx, "/bin/sh", "-c", "echo "+shellQuote(err.Error())+" >&2; exit 1")
		cmd.Dir = workingDir
		return cmd
	}
	args := []string{"run", "--output-format", "stream-json"}
	name := resumeID
	if name == "" {
		name = gooseSessionName()
	} else {
		args = append(args, "--resume")
	}
	args = append(args, "--name", name)
	g.mu.Lock()
	g.name = name
	g.mu.Unlock()
	if model != "" && model != "default" {
		if provider, m, ok := strings.Cut(model, "/"); ok {
			args = append(args, "--provider", provider, "--model", m)
		} else {
			args = append(args, "--model", model)
		}
	}
	args = append(args, "--text", prompt)
	cmd := exec.CommandContext(ctx, "goose", args...)
	cmd.Dir = workingDir
	return cmd
}

// gooseSessionName must be unique per spawn: goose resolves --name against its
// session store, and a second-resolution stamp let two workers started in the
// same second share one name.
func gooseSessionName() string {
	var b [3]byte
	_, _ = rand.Read(b[:])
	return "commandem-" + time.Now().UTC().Format("20060102-150405") + "-" + hex.EncodeToString(b[:])
}

// gooseStreamLine is the pinned stream-json line shape (goose 1.51.0).
type gooseStreamLine struct {
	Type    string `json:"type"`
	Message struct {
		ID      string `json:"id"`
		Role    string `json:"role"`
		Content []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			ID       string `json:"id"`
			ToolCall struct {
				Value struct {
					Name      string          `json:"name"`
					Arguments json.RawMessage `json:"arguments"`
				} `json:"value"`
			} `json:"toolCall"`
			ToolResult struct {
				Value struct {
					Content []struct {
						Type string `json:"type"`
						Text string `json:"text"`
					} `json:"content"`
					IsError bool `json:"isError"`
				} `json:"value"`
			} `json:"toolResult"`
		} `json:"content"`
	} `json:"message"`
	TotalTokens  int `json:"total_tokens"`
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

// MapEvent maps one goose stream-json line to ChatEvents. Text content on an
// assistant message is a token DELTA (goose streams one fragment per line);
// toolRequest/toolResponse blocks become tool/tool_result; "complete" is the
// turn's result (no cost: goose reports tokens, not dollars). Lines that are
// not JSON (the startup banner) are ignored. The session id returned is the
// --name this process chose, threaded by the proxy into --resume.
func (g *gooseAgent) MapEvent(line []byte, now time.Time) ([]ChatEvent, string) {
	ts := now.UTC().Format(time.RFC3339)
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, ""
	}
	var e gooseStreamLine
	if err := json.Unmarshal(trimmed, &e); err != nil {
		return nil, ""
	}
	switch e.Type {
	case "complete":
		g.mu.Lock()
		name := g.name
		g.mu.Unlock()
		return []ChatEvent{{Event: "result", Ts: ts, PromptTokens: e.InputTokens, OutputTokens: e.OutputTokens}}, name
	case "message":
		var out []ChatEvent
		for _, c := range e.Message.Content {
			switch c.Type {
			case "text":
				if e.Message.Role == "assistant" && c.Text != "" {
					out = append(out, ChatEvent{Event: "delta", Ts: ts, Text: c.Text})
				}
			case "toolRequest":
				out = append(out, ChatEvent{Event: "tool", Ts: ts, Tool: c.ToolCall.Value.Name, ToolID: c.ID,
					ToolInput: previewToolInput(c.ToolCall.Value.Name, c.ToolCall.Value.Arguments)})
			case "toolResponse":
				var b strings.Builder
				for _, r := range c.ToolResult.Value.Content {
					if r.Type == "text" {
						b.WriteString(r.Text)
					}
				}
				txt, _ := capText(b.String())
				out = append(out, ChatEvent{Event: "tool_result", Ts: ts, ToolID: c.ID, ToolError: c.ToolResult.Value.IsError, Text: txt})
			}
		}
		return out, ""
	}
	return nil, ""
}

// emitGrokLocalHistory shows a saved Grok session from Grok's own files. It
// starts nothing. Any failure (no such session, an unsupported format, an
// unreadable file) yields one plain notice; the first real turn still resumes
// the saved session.
func emitGrokLocalHistory(opts ChatOpts, agentName, resumeID string, emit func(ChatEvent)) {
	h, err := grok.ReadHistoryAt(opts.AgentHome, opts.WorkingDir, resumeID)
	if err != nil {
		emitHistoryUnavailable(opts, agentName, resumeID, emit)
		return
	}
	emit(ChatEvent{Event: "session", Ts: nowRFC(), Session: resumeID})
	for _, m := range h.Messages {
		event, visible := historicalDisplayEvent(ChatEvent{
			Event: "message", Ts: m.Timestamp, Role: m.Role, Text: m.Text, Historical: true,
		})
		if visible {
			emit(event)
		}
	}
	if h.Truncated {
		emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Showing a bounded tail of the Grok transcript. The complete conversation remains in Grok."})
	}
}

// emitCopilotLocalHistory shows a saved Copilot session from Copilot's own
// files. It starts nothing. Any failure (no such session, an unsupported format,
// an unreadable file) yields one plain notice; the first real turn still
// resumes the saved session.
func emitCopilotLocalHistory(opts ChatOpts, agentName, resumeID string, emit func(ChatEvent)) {
	h, err := copilot.ReadHistoryAt(opts.AgentHome, resumeID)
	if err != nil {
		emitHistoryUnavailable(opts, agentName, resumeID, emit)
		return
	}
	emit(ChatEvent{Event: "session", Ts: nowRFC(), Session: resumeID})
	for _, m := range h.Messages {
		event, visible := historicalDisplayEvent(ChatEvent{
			Event: "message", Ts: m.Timestamp, Role: m.Role, Text: m.Text, Historical: true,
		})
		if visible {
			emit(event)
		}
	}
	if h.Truncated {
		emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Showing a bounded tail of the Copilot transcript. The complete conversation remains in Copilot."})
	}
}

// antigravitySessionNotice picks the posture disclosure for an Antigravity
// session. Full auto is a Preview: the OS sandbox, Commandem's approval gate
// and the guardrail floor all hold, so the notice says so (the gate line only
// when the gate is actually armed; otherwise the native-permissions text,
// which makes no gate claim, applies).
func antigravitySessionNotice(opts ChatOpts) string {
	spec, _ := agentspec.Lookup("antigravity")
	switch {
	case opts.Mode == "plan":
		return spec.SessionNotices.PlanGated
	case opts.Mode == "bypassPermissions" && AntigravityApprovalEnabled(opts):
		return spec.SessionNotices.FullAutoPreview
	case AntigravityApprovalEnabled(opts):
		return spec.SessionNotices.HookDelegated
	case opts.Mode == "bypassPermissions":
		return spec.SessionNotices.NativeFullAccess
	}
	return spec.SessionNotices.NativePermissions
}
