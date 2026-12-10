package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/acpagent"
	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/antigravitybin"
	"github.com/CommandemAI/commandem/internal/chatchecks"
	"github.com/CommandemAI/commandem/internal/chatmodel"
	"github.com/CommandemAI/commandem/internal/instructions"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/support"
	"path/filepath"
)

// cmdChat is the thin CLI wrapper around agents.Chat — the live,
// bidirectional `claude` proxy backing the desktop window's Chat pane.
// It owns NO chat logic (that all lives in internal/agents, behind the
// same safety floor as `ask`/`approve`); it just resolves the project,
// wires the selected I/O boundary, and translates signals into a clean shutdown.
//
// Default stdio protocol: reads commandem user-turn lines ({"text":"..."}) on stdin,
// emits ChatEvent NDJSON on stdout (hello -> session -> delta/message/
// tool/result, error on failure). Schema-versioned in the hello event,
// the same discipline as `commandem stream`.
func cmdChat(cmd *cobra.Command, args []string) int {
	if os.Getenv("COMMANDEM_AGENT_RUN") != "" || os.Getenv("POLARIS_AGENT_RUN") != "" ||
		os.Getenv("COMMANDEM_PLUGIN") != "" || os.Getenv("POLARIS_PLUGIN") != "" {
		fmt.Fprintln(os.Stderr, "commandem: chat is refused inside an unattended agent run or plugin.")
		return 1
	}
	if refusedInsideChatLane("chat") {
		return 1
	}
	// Every process this proxy's agent spawns inherits the marker, so a nested
	// chat, ask or autopilot started by the agent is refused (Fable B1).
	_ = os.Setenv(chatLaneMarkerEnv, "1")
	restorePipeSignals := protectChatTransportSignals()
	defer restorePipeSignals()
	if err := validateChatPrivacyOverrideEntry(cmd); err != nil {
		return chatPrivacyCaptureFailure(err)
	}
	// --transport-attach is a pure CLIENT bridge (see chat_transport_attach.go):
	// it dials an ALREADY-RUNNING host, never resolves a project/agent/account,
	// and never touches claude/codex/gemini itself. Short-circuit before any of
	// that setup so the bridge is as fast and dependency-free to spawn as
	// possible -- the thing a desktop caller wants adopted/reconnected quickly.
	if isAttach, attachOptions, err := readChatTransportAttachOptions(cmd); err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 2
	} else if isAttach {
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer stop()
		if err := runChatTransportAttach(ctx, attachOptions, os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 1
		}
		return 0
	}
	// Lifecycle evidence is queued off the interaction path. Drain it only as
	// this proxy process exits, after the chat has already reached a terminal
	// event, so the final approval outcome and any queue-loss marker survive.
	defer interactionevents.FlushApprovalJournal()
	resume, _ := cmd.Flags().GetString("resume")
	fork, _ := cmd.Flags().GetBool("fork")
	model, _ := cmd.Flags().GetString("model")
	effort, _ := cmd.Flags().GetString("effort")
	approve, _ := cmd.Flags().GetBool("approve")
	allowElevated, _ := cmd.Flags().GetBool("allow-elevated")
	allowOverride, _ := cmd.Flags().GetBool("allow-override")
	approveAll, _ := cmd.Flags().GetBool("approve-all")
	privacyAck, _ := cmd.Flags().GetBool("privacy-ack")
	privacyAck = privacyAck || os.Getenv("COMMANDEM_CHAT_PRIVACY_ACK") == "1"
	incognitoMode, _ := cmd.Flags().GetBool("incognito")
	incognitoMode = incognitoMode || os.Getenv("COMMANDEM_CHAT_INCOGNITO") == "1"
	privacyMode := os.Getenv("COMMANDEM_PRIVACY_MODE")
	if privacyMode == "" {
		if incognitoMode {
			privacyMode = "incognito"
		} else {
			privacyMode = "standard"
		}
	}
	if privacyMode != "standard" && privacyMode != "incognito" && privacyMode != "strict" {
		fmt.Fprintf(os.Stderr, "commandem: invalid privacy mode %q (standard|incognito|strict)\n", privacyMode)
		return 2
	}
	if privacyMode == "incognito" || privacyMode == "strict" {
		incognitoMode = true
	}
	noSeed, _ := cmd.Flags().GetBool("no-seed")
	useWorkbench, _ := cmd.Flags().GetBool("workbench")
	// Desktop handoffs use environment fields for app/new-CLI compatibility:
	// an older installed binary ignores them instead of rejecting unknown flags.
	handoffFromSession := os.Getenv("COMMANDEM_CHAT_HANDOFF_FROM_SESSION")
	handoffFromAgent := os.Getenv("COMMANDEM_CHAT_HANDOFF_FROM_AGENT")
	// Same env-only, skew-safe pattern as the handoff fields above: only the
	// desktop client (which alone tracks the PREVIOUS start's settings) ever
	// has a real continuity hint to report, so there is no matching --flag.
	// agents.Chat/ChatViaAgent validate it (.Valid()) and drop anything an
	// older/newer app version might send that this binary doesn't recognize.
	continuityHint := agents.ContinuityReason(os.Getenv("COMMANDEM_CHAT_CONTINUITY_HINT"))
	// Bypass-mode autonomy contract (guarded / guarded-web / full). Skew-safe
	// dual source like approve/allow-elevated: the desktop client sets the ENV
	// var (an old binary ignores an unknown env var but errors on an unknown
	// --flag), a human CLI user the flag. "" / unknown -> Standard (prior
	// behavior). Honored only in bypassPermissions mode (see agents.ChatOpts).
	autonomy, _ := cmd.Flags().GetString("autonomy")
	if autonomy == "" {
		autonomy = os.Getenv("COMMANDEM_CHAT_AUTONOMY")
	}
	// Shipped default posture: bypassPermissions mode + the "guarded" tier =
	// "Guarded auto" (reversible/local auto-approves; outward/irreversible +
	// the hard floor still gate). Owner decision 2026-08-22: default posture
	// should be more permissive. An explicit --autonomy flag or the app's
	// COMMANDEM_CHAT_AUTONOMY env still wins; this only fills the unset case.
	// The two MUST pair: bypass with a "standard" tier installs no scoped gate.
	if autonomy == "" {
		autonomy = "guarded"
	}

	mode := resolveModeCobra(cmd, "bypassPermissions")
	if !agents.ValidModes[mode] {
		fmt.Fprintf(os.Stderr,
			"commandem: invalid --mode %q (%s).\n",
			mode, agents.ModesHelp())
		return 2
	}
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem chat [--mode M] [--resume ID] <pattern>")
		return 2
	}
	cfg, code := resolveConfig(args[0])
	if cfg == nil {
		return code
	}

	// Ctrl-C / SIGTERM cancels the provider context. In the default stdio
	// mode, closing stdin also ends the session. Socket detach in opt-in
	// transport mode keeps the provider input open. Cancellation tears Claude
	// down and the single-flight quota lock is released promptly.
	ctx, stop := signal.NotifyContext(context.Background(),
		syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// --agent routes a NON-claude agent (codex/gemini) through the
	// resume-per-turn proxy (agents.ChatViaAgent), which emits the same
	// ChatEvent protocol. claude (default) stays on the persistent stream
	// proxy (agents.Chat). See the multi-agent proxy design.
	// Effective chat agent: --agent flag > the project's commandem.toml `agent` >
	// the global `agent` pref > claude (the default). Parity with `open`. A
	// non-flag DEFAULT that isn't a chat-capable turn agent (e.g. aider/copilot,
	// which `open` can launch but the chat proxy has no adapter for) demotes to
	// claude so a stale pref never wedges chat; an EXPLICIT --agent naming an
	// unknown still errors inside the block below.
	flagAgent, _ := cmd.Flags().GetString("agent")
	accountName, _ := cmd.Flags().GetString("account")
	agentName := flagAgent
	if agentName == "" {
		if cfg.Agent != "" {
			agentName = cfg.Agent
		} else {
			agentName = globalDefaultAgent()
		}
	}
	if agentName != "" && agentName != "claude" && flagAgent == "" {
		if _, ok := agents.LookupTurnAgent(agentName); !ok {
			agentName = "claude"
		}
	}
	agentName = chatTransportAccountAgent(cmd, agentName)
	if agentName == "gemini" && mode == "plan" {
		fmt.Fprintln(os.Stderr, agents.ErrGeminiPlanUnavailable)
		return 1
	}
	var agentHome, accountIdentityHome string
	accountSource := "unknown"
	if agentName == "antigravity" && resume != "" && !cmd.Flags().Changed("account") {
		// A restarted tab can resume with no --account (the app omits the
		// default); agy would then look under the wrong HOME and report the
		// conversation missing. Resume in the profile that holds it.
		if owner, ok, err := agentaccount.AntigravityConversationOwner(resume); err == nil && ok {
			if owner.Name != accountName {
				fmt.Fprintf(os.Stderr, "commandem: resuming Antigravity conversation in account %s, which holds it.\n", owner.Name)
			}
			accountName = owner.Name
		}
	}
	if agentaccount.Supports(agentName) {
		account, err := agentaccount.Resolve(agentName, accountName)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 1
		}
		accountName, agentHome = account.Name, account.RuntimeHome(agentName)
		if agentName == "antigravity" && agentHome != "" {
			// Refuse an unsafe managed home (symlink, wrong owner) before any
			// launch, and repair the git/ssh/gh overlay.
			if err := antigravitybin.EnsureHome(agentHome); err != nil {
				fmt.Fprintln(os.Stderr, "commandem:", err)
				return 1
			}
		}
		accountIdentityHome = account.Home
		accountSource = chatAuthAccountSource(agentName, account, cmd.Flags().Changed("account"))
	} else if accountName != "" && accountName != agentaccount.DefaultName {
		fmt.Fprintf(os.Stderr, "commandem: --account is unavailable with --agent %s\n", agentName)
		return 2
	}
	checkScopeID := os.Getenv("COMMANDEM_CHAT_CHECK_SCOPE")
	if checkScopeID != "" {
		if useWorkbench {
			fmt.Fprintln(os.Stderr, "commandem: choose the isolated chat scope or the shared agent workbench, not both")
			return 1
		}
		provider := agentName
		if provider == "" {
			provider = "claude"
		}
		scope, err := chatchecks.Default().Route(cmd.Context(), checkScopeID, cfg.Name, provider, accountName, resume, incognitoMode)
		root, rootErr := filepath.EvalSymlinks(cfg.WorkingDir)
		if err != nil || rootErr != nil || root != scope.Root {
			fmt.Fprintln(os.Stderr, "commandem: isolated chat scope is unavailable or its project/profile changed:", err)
			return 1
		}
		copyConfig := *cfg
		copyConfig.WorkingDir = scope.Workspace
		cfg = &copyConfig
		if resume == "" {
			resume = scope.SessionID
		}
	}
	if useWorkbench {
		// Resolve only supported agents here so an explicit typo retains the
		// existing, more useful "agent is not supported" error below.
		_, supportedTurnAgent := agents.LookupTurnAgent(agentName)
		if agentName == "claude" || agentName == "" || supportedTurnAgent {
			routed, err := agentWorkbenchConfig(*cfg, agentName)
			if err != nil {
				fmt.Fprintf(os.Stderr, "commandem: chat workbench: %v\n", err)
				return 1
			}
			cfg = routed
			fmt.Fprintf(os.Stderr, "commandem: chat using %s at %s.\n", cfg.Name, cfg.WorkingDir)
		}
	}
	// Disclose instruction files that came with a third-party clone. Best
	// effort and never a refusal: the owner decides what to do with them.
	for _, line := range instructions.SpawnDisclosure(
		instructions.Env{Paths: instructions.DefaultPaths(), Runs: instructionRuns()},
		instructions.Target{Project: cfg.Name, Dir: support.ExpandHome(cfg.WorkingDir), Homes: instructionHomes()}) {
		fmt.Fprintf(os.Stderr, "commandem: %s\n", line)
	}
	chatPersona, personaErr := chatPersonaFromEnv(cfg.WorkingDir)
	if personaErr != nil {
		fmt.Fprintf(os.Stderr, "commandem: chat: %v\n", personaErr)
		return 2
	}
	privacyAgent := agentName
	if privacyAgent == "" {
		privacyAgent = "claude"
	}
	privacyOpts := agents.ChatOpts{Project: cfg.Name, WorkingDir: cfg.WorkingDir, Account: accountName, AgentHome: agentHome, PrivacyProfileHome: accountIdentityHome, PrivacyMode: privacyMode}
	authorization, err := captureChatPrivacyAuthorization(cmd, privacyAgent, privacyOpts)
	if err != nil {
		return chatPrivacyCaptureFailure(err)
	}
	origin := ""
	if authorization != nil {
		origin = "owner_start"
	}
	if agentName != "" && agentName != "claude" {
		ta, ok := agents.LookupTurnAgent(agentName)
		if !ok {
			fmt.Fprintf(os.Stderr,
				"commandem: chat --agent %q is not supported (try: claude, codex, gemini, antigravity, goose, local, grok, muse, api:<profile>, or acp:<name> for a CLI declared in acp_agents.toml; see docs/acp-agents.md).\n",
				agentName)
			return 2
		}
		// Full autonomy lifts the floor for Codex and Antigravity, so it needs a
		// live owner: refuse without --approve, and refuse outright inside an
		// unattended agent run or a plugin (release blocker 6).
		if msg := fullAutonomyRefusal(agentName, mode, autonomy, approve || os.Getenv("COMMANDEM_CHAT_APPROVE") == "1",
			os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1"); msg != "" {
			fmt.Fprintln(os.Stderr, "commandem: "+msg)
			return 1
		}
		// Grok Build has exactly one qualified posture (default mode, standard
		// autonomy, no elevation/override). chat's own fallbacks (bypass mode,
		// guarded autonomy) and the desktop's COMMANDEM_CHAT_* env are not an
		// explicit request, so select the qualified posture for them and say
		// so; an explicit command-line flag is left alone and still refused.
		if agentName == "local" {
			prefMode := ""
			if prefs, perr := support.LoadPreferences(); perr == nil {
				prefMode = prefs.DefaultMode
			}
			if m := localApproveMode(cmd.Flags().Changed("mode"), prefMode, approve || os.Getenv("COMMANDEM_CHAT_APPROVE") == "1", mode); m != mode {
				mode = m
				fmt.Fprintln(os.Stderr, "commandem: local: --approve without --mode uses default mode, so edits ask first (pass --mode acceptEdits or bypassPermissions to auto-allow them).")
			}
		}
		grokEnvElevation := true
		if agentName == "grok" || agentName == "muse" {
			var adjusted []string
			// Muse also qualifies plan; only an UNSET mode that fell back to
			// something else (bypass) is moved, never an explicit flag.
			if !cmd.Flags().Changed("mode") && mode != "default" && !(agentName == "muse" && mode == "plan") {
				mode = "default"
				adjusted = append(adjusted, "default mode")
			}
			// An explicit `--mode bypassPermissions` with a live approval client
			// is the Full path (the app sends it with --autonomy full, or the
			// tier through the environment). Keep that tier; everything else
			// still falls back to the qualified Standard posture.
			if !cmd.Flags().Changed("autonomy") && !keepExplicitFull(cmd.Flags().Changed("mode"), mode, approve || os.Getenv("COMMANDEM_CHAT_APPROVE") == "1") &&
				agents.ParseAutonomyTier(autonomy) != agents.AutonomyStandard {
				autonomy = "standard"
				adjusted = append(adjusted, "standard autonomy")
			}
			if !cmd.Flags().Changed("allow-elevated") && os.Getenv("COMMANDEM_CHAT_ALLOW_ELEVATED") == "1" {
				adjusted = append(adjusted, "no elevation")
			}
			if !cmd.Flags().Changed("allow-override") && os.Getenv("COMMANDEM_CHAT_ALLOW_OVERRIDE") == "1" {
				adjusted = append(adjusted, "no override")
			}
			grokEnvElevation = false
			if len(adjusted) > 0 {
				fmt.Fprintf(os.Stderr, "commandem: %s: using %s (the only qualified posture; pass an explicit flag to be refused instead).\n", agentName, strings.Join(adjusted, ", "))
			}
		}
		// Disclose the safety posture honestly: codex/gemini run under their OWN
		// sandbox model (NOT commandem's claude-specific denylist), but commandem maps
		// the permission mode to a real floor. Logged to stderr every run (the app
		// captures it) so the posture is never silent -- the autopilot --allow-web
		// discipline, applied here.
		posture := "the SANDBOXED floor (auto-approve edits + commit; network/egress blocked)"
		switch mode {
		case "plan":
			posture = "read-only (plan mode)"
		case "bypassPermissions":
			posture = "FULL access, floor LIFTED (bypassPermissions -- no sandbox, egress allowed)"
		}
		if agentName == "codex" && agents.CodexApprovalEnabled(agents.ChatOpts{InteractiveApproval: approve || os.Getenv("COMMANDEM_CHAT_APPROVE") == "1", Mode: mode, Autonomy: agents.ParseAutonomyTier(autonomy)}) {
			posture = "Codex workspace sandbox with native one-time approval prompts (network restricted until explicitly approved)"
			// CORRECTED 2026-10-13: Full autonomy now also reaches the watched
			// transport (CodexApprovalEnabled's fix for the missing
			// mid-turn-steering capability), but codexGuardedAllows' fullAuto
			// branch auto-accepts every request there -- including native
			// sandbox/network expansions -- with no card. The generic posture
			// string above would be a lie for this tier ("network restricted
			// until explicitly approved" when nothing is ever actually
			// restricted), so it gets its own honest disclosure.
			// 2026-12-09: Full keeps the workspace sandbox; a request to widen
			// it (network, outside-project root) is auto-approved only with
			// the owner's explicit [claude_sandbox] lift, otherwise it is declined.
			if agents.ParseAutonomyTier(autonomy) == agents.AutonomyFull && mode == "bypassPermissions" {
				posture = "Codex workspace sandbox on the watched transport for mid-turn steering; Full autonomy auto-approves requests inside the sandbox, and a request to widen it (network, outside the project) is declined unless the owner lifted the sandbox ([claude_sandbox] mode = \"off\"); your explicit deny/ask policy rules still apply"
			}
		}
		if agentName == "gemini" && agents.GeminiApprovalEnabled(agents.ChatOpts{InteractiveApproval: approve || os.Getenv("COMMANDEM_CHAT_APPROVE") == "1", Mode: mode, Autonomy: agents.ParseAutonomyTier(autonomy)}) {
			posture = "Gemini sandbox with ACP approval prompts and shared permission scopes"
		}
		if agentName == "grok" {
			// EXPERIMENTAL; Grok's real posture, not the generic sandbox text:
			// every tool call is gated by a live approval card (Commandem
			// refuses file writes outside the project root before asking), and
			// Grok runs under its own --sandbox workspace profile (writes
			// confined to the project, GROK_HOME and temp dirs). Per the vendor,
			// network blocking under that profile is Linux-only, so on macOS the
			// approval gate is what stops a network-capable call.
			posture = "Grok Build with a live approval gate on every tool call plus Grok's own workspace sandbox (file writes confined to the project, Grok state and temp dirs; network blocking under it is Linux-only per the vendor, so on macOS only the approval gate stops network calls)"
		}
		if agentName == "muse" {
			// EXPERIMENTAL: Muse's own sandbox stays on under a live approval
			// card; plan is read-only enforced by Commandem. Muse's saved rules
			// or LLM judge may settle a request first (see the design note).
			posture = "Meta Muse with a live approval gate on any request Muse does not already allow, plus Muse's own sandbox (Muse's saved rules or LLM judge may settle a request before Commandem sees it)"
			if mode == "plan" {
				posture = "Meta Muse in read-only plan mode (Commandem denies every non-read request; Muse's write and shell switches are off; its sandbox stays on)"
			}
		}
		if agentName == "local" {
			if mode != "default" && mode != "plan" && mode != "acceptEdits" && mode != "bypassPermissions" {
				fmt.Fprintln(os.Stderr, "commandem: Local agents support --mode plan|default|acceptEdits|bypassPermissions.")
				return 2
			}
			posture = "a local model chat with no execution capability"
			if agents.LocalToolEnabled(agents.ChatOpts{InteractiveApproval: approve || os.Getenv("COMMANDEM_CHAT_APPROVE") == "1", Mode: mode, Autonomy: agents.ParseAutonomyTier(autonomy)}) {
				posture = "a local model with Commandem-owned, project-confined tools and shared approval scopes"
			}
		}
		if strings.HasPrefix(strings.ToLower(agentName), "api:") {
			posture = "a named API profile with no enabled tool loop"
			if agents.APIProviderToolEnabled(agentName, agents.ChatOpts{InteractiveApproval: approve || os.Getenv("COMMANDEM_CHAT_APPROVE") == "1", Mode: mode, Autonomy: agents.ParseAutonomyTier(autonomy)}) {
				posture = "a named API profile with Commandem-owned, project-confined tools and shared approval scopes"
			}
		}
		if strings.HasPrefix(strings.ToLower(agentName), "acp:") {
			// A custom ACP CLI (Mission 806) has no verified plain transport,
			// so unlike codex/gemini/local it always speaks ACP -- plan mode
			// is refused outright rather than silently running live (see
			// acpcustom.go's runCustomACPTurn), and the posture disclosed
			// here reflects exactly the declared sandbox, never more than
			// Commandem can actually confine for an UNVERIFIED binary.
			if mode == "plan" {
				fmt.Fprintln(os.Stderr, "commandem: a custom ACP agent does not support --mode plan (Commandem cannot verify an arbitrary CLI's own read-only mode); see docs/acp-agents.md.")
				return 2
			}
			posture = "a custom ACP agent with an unknown or undeclared sandbox posture"
			if name, ok := acpagent.NameFromRouting(agentName); ok {
				if profile, err := acpagent.Get(name); err == nil {
					switch profile.Sandbox {
					case acpagent.SandboxConfined:
						posture = "a custom ACP agent confined by Commandem's seatbelt sandbox (writes limited to the project, network limited to its declared allow-list) with shared approval scopes"
					case acpagent.SandboxNone:
						posture = "a custom ACP agent with NO process sandbox (declared sandbox = \"none\"); every tool call still routes through Commandem's approval gate, but nothing confines what an APPROVED call can do"
					}
				}
			}
		}
		// Effort is PROVIDER vocabulary (395.1): codex takes its own
		// model_reasoning_effort values; gemini/goose have no verified effort
		// control. Refuse rather than silently drop, so a Claude-only tier
		// (xhigh/max) can neither ride into nor vanish from a codex session.
		if agentName == "antigravity" {
			if !cmd.Flags().Changed("mode") {
				mode = "default"
			}
			if mode != "default" && mode != "plan" && mode != "acceptEdits" && mode != "bypassPermissions" {
				fmt.Fprintln(os.Stderr, "commandem: Antigravity supports --mode default|plan|acceptEdits|bypassPermissions.")
				return 2
			}
			switch {
			case mode == "plan":
				posture = "Antigravity Plan is read-only, enforced by Commandem's own PreToolUse gate (denies every file write, edit and non-read-only shell command; the native --mode plan flag is inert and not used); the native terminal sandbox stays on as a second layer"
			case agents.AntigravityApprovalEnabled(agents.ChatOpts{InteractiveApproval: approve || os.Getenv("COMMANDEM_CHAT_APPROVE") == "1", Mode: mode}):
				posture = "Antigravity with native permissions fully delegated to Commandem (--dangerously-skip-permissions) behind a Commandem-installed PreToolUse hook; live approval cards and shared project grants apply (the hard guardrail floor is never lifted here)"
			case mode == "bypassPermissions":
				posture = "native Antigravity bypass mode (--dangerously-skip-permissions; every tool auto-approved and terminal sandbox disabled)"
			default:
				posture = "native Antigravity permissions with terminal sandbox enabled; headless approval requests are denied; the sandbox and auto-deny block writes"
			}
		}
		if agentName == "gemini" && mode != "default" && mode != "plan" && mode != "acceptEdits" && mode != "bypassPermissions" {
			fmt.Fprintln(os.Stderr, "commandem: Gemini supports --mode default|acceptEdits|bypassPermissions.")
			return 2
		}
		if effort != "" && effort != "default" {
			codexEfforts := map[string]bool{"minimal": true, "low": true, "medium": true, "high": true, "xhigh": true, "max": true, "ultra": true}
			if agentName != "codex" && agentName != "antigravity" {
				fmt.Fprintf(os.Stderr, "commandem: --effort is not supported for --agent %s (the vendor exposes no effort control).\n", agentName)
				return 2
			}
			if !codexEfforts[effort] || (agentName == "antigravity" && effort != "low" && effort != "medium" && effort != "high") {
				fmt.Fprintf(os.Stderr, "commandem: invalid %s effort %q (Antigravity: low|medium|high; Codex also supports minimal|xhigh|max|ultra, depending on model).\n", agentName, effort)
				return 2
			}
		}
		fmt.Fprintf(os.Stderr, "commandem: chat --agent %s runs under %s.\n", agentName, posture)
		opts := agents.ChatOpts{
			CheckScopeID:           checkScopeID,
			Project:                cfg.Name,
			WorkingDir:             cfg.WorkingDir,
			AgentHome:              agentHome,
			Account:                accountName,
			AccountSource:          accountSource,
			Mode:                   mode,
			ResumeID:               resume,
			Model:                  chatmodel.Apply(os.Stderr, agentName, model, accountIdentityHome),
			Effort:                 effort,
			Persona:                chatPersona,
			PersonaNewConversation: os.Getenv("COMMANDEM_CHAT_PERSONA_NEW_CONVERSATION") == "1",
			CarryOverSession:       os.Getenv("COMMANDEM_CHAT_CARRY_OVER_SESSION") == "1",
			LaneRole:               agents.LaneRoleFromEnv(os.Getenv),
			PriorLaneRole:          agents.LanePriorRoleFromEnv(os.Getenv),
			MemLimitMB:             resolveMemLimit(cfg),
			InteractiveApproval:    approve || os.Getenv("COMMANDEM_CHAT_APPROVE") == "1",
			AllowElevated:          allowElevated || (grokEnvElevation && os.Getenv("COMMANDEM_CHAT_ALLOW_ELEVATED") == "1"),
			AllowOverride:          allowOverride || (grokEnvElevation && os.Getenv("COMMANDEM_CHAT_ALLOW_OVERRIDE") == "1"),
			// Session approve-all (m-84150be4) for engine agents too; the
			// engine approval paths admit it only for a watched session.
			ApproveAll:            approveAll || os.Getenv("COMMANDEM_CHAT_APPROVE_ALL") == "1",
			Autonomy:              agents.ParseAutonomyTier(autonomy),
			HandoffFromSession:    handoffFromSession,
			HandoffFromAgent:      handoffFromAgent,
			PrivacyAcknowledged:   privacyAck,
			PrivacyAuthorization:  authorization,
			PrivacyProfileHome:    accountIdentityHome,
			PrivacyOverrideOrigin: origin,
			Incognito:             incognitoMode,
			PrivacyMode:           privacyMode,
			ContinuityHint:        continuityHint,
			PagedHistoryDisplay:   os.Getenv("COMMANDEM_CHAT_HISTORY_DISPLAY") == "pages-v1",
		}
		err := runChatWithTransport(ctx, cmd, chatTransportIdentity{
			Provider: agentName, Account: accountName, WorkingDir: cfg.WorkingDir,
			ProfileHome: accountIdentityHome, RuntimeHome: agentHome, Privacy: privacyMode, Incognito: incognitoMode,
		}, func(providerCtx context.Context, input io.Reader, output io.Writer) error {
			providerCtx = withProjectChildCredentials(providerCtx, cfg, false, nil)
			return agents.ChatViaAgent(providerCtx, ta, opts, input, output)
		})
		if err != nil && ctx.Err() == nil {
			fmt.Fprintf(os.Stderr, "commandem: chat (%s): %v\n", agentName, err)
			return 1
		}
		return 0
	}

	opts := agents.ChatOpts{
		CheckScopeID:  checkScopeID,
		Project:       cfg.Name,
		WorkingDir:    cfg.WorkingDir,
		AgentHome:     agentHome,
		Account:       accountName,
		AccountSource: accountSource,
		Mode:          mode,
		ResumeID:      resume,
		Fork:          fork,
		Model:         chatmodel.Apply(os.Stderr, agentName, model, accountIdentityHome),
		Effort:        effort,
		Persona:       chatPersona,
		// Either the flag (explicit CLI use) or the env var. The
		// desktop client uses the ENV var deliberately: an older
		// commandem binary errors on an unknown --flag (Go's flag pkg
		// doesn't ignore it) but silently ignores an unknown env var,
		// so new-app/old-binary skew degrades to prior behavior
		// instead of breaking chat entirely.
		InteractiveApproval: approve || os.Getenv("COMMANDEM_CHAT_APPROVE") == "1",
		// Same skew-safe dual source as InteractiveApproval: the desktop
		// client sets the ENV var (an old binary ignores an unknown env var
		// but errors on an unknown --flag), a human CLI user the flag.
		AllowElevated: allowElevated || os.Getenv("COMMANDEM_CHAT_ALLOW_ELEVATED") == "1",
		AllowOverride: allowOverride,
		// Per-session approve-all (m-84150be4): flag or the desktop env var;
		// the gate admits it only for a watched interactive session.
		ApproveAll: approveAll || os.Getenv("COMMANDEM_CHAT_APPROVE_ALL") == "1",
		Autonomy:   agents.ParseAutonomyTier(autonomy),
		MemLimitMB: resolveMemLimit(cfg),
		// Skew-safe dual source like the approval flags above: the desktop
		// client sets the env var (its "retry without the carried summary"
		// recovery action), a human bisecting at the CLI uses the flag.
		NoSeed:                noSeed || os.Getenv("COMMANDEM_CHAT_NO_SEED") == "1",
		LaneRole:              agents.LaneRoleFromEnv(os.Getenv),
		PriorLaneRole:         agents.LanePriorRoleFromEnv(os.Getenv),
		PrivacyAcknowledged:   privacyAck,
		PrivacyAuthorization:  authorization,
		PrivacyProfileHome:    accountIdentityHome,
		PrivacyOverrideOrigin: origin,
		Incognito:             incognitoMode,
		PrivacyMode:           privacyMode,
		HandoffFromSession:    handoffFromSession,
		HandoffFromAgent:      handoffFromAgent,
		ContinuityHint:        continuityHint,
		PagedHistoryDisplay:   os.Getenv("COMMANDEM_CHAT_HISTORY_DISPLAY") == "pages-v1",
	}
	err = runChatWithTransport(ctx, cmd, chatTransportIdentity{
		Provider: agentName, Account: accountName, WorkingDir: cfg.WorkingDir,
		ProfileHome: accountIdentityHome, RuntimeHome: agentHome, Privacy: privacyMode, Incognito: incognitoMode,
	}, func(providerCtx context.Context, input io.Reader, output io.Writer) error {
		providerCtx = withProjectChildCredentials(providerCtx, cfg, false, nil)
		providerCtx, cleanup, err := agents.PrepareClaudeChatSandbox(providerCtx, opts)
		if err != nil {
			return fmt.Errorf("chat: Claude write confinement: %w", err)
		}
		defer cleanup()
		// The chat proxy is not inside the agent's sandbox, so it is the one
		// that can push for the lane: `commandem push` files a request signed
		// with this chat's own key (in its private scratch) and the proxy runs
		// the pre-push hook under THIS chat's sandbox floor, then pushes.
		if stopPush := startPushServe(providerCtx, cfg.Name, opts.Unattended); stopPush != nil {
			defer stopPush()
		}
		return agents.Chat(providerCtx, opts, input, output)
	})
	if err != nil && ctx.Err() == nil {
		// The error was already emitted as an `error` ChatEvent on
		// stdout for the window; stderr is for a human running it raw.
		fmt.Fprintf(os.Stderr, "commandem: chat: %v\n", err)
		return 1
	}
	return 0
}

// chatAuthAccountSource records provenance without changing selected homes or
// the existing account/session identity. The notice resolver separately proves
// any inherited named-profile match, and otherwise reports unknown.
func chatAuthAccountSource(agent string, p agentaccount.Profile, explicit bool) string {
	if explicit {
		return "flag"
	}
	if _, inherited := envSelectedAccount(agent, p.RuntimeHome(agent)); inherited {
		return "env"
	}
	return "default"
}

// No provider, hello or readiness exists when explicit capture fails. Keep the
// event categorical, with a fixed remedy; raw settings/inspection errors are not
// serialized into remote-capable chat streams.
func chatPrivacyCaptureFailure(err error) int {
	message := "Project privacy override unavailable. Review owner settings.toml [privacy] and explicitly start a supported local stdio session with chat-v1. This request was not sent."
	var issue interface{ PrivacyOverrideCaptureKind() string }
	if errors.As(err, &issue) && issue.PrivacyOverrideCaptureKind() == "stale_identity" {
		message = "Project privacy override is off: saved settings no longer match this exact project name and canonical root. Review owner settings.toml [[privacy.project_overrides]] and explicitly start a new local session. This request was not sent."
	}
	fmt.Fprintln(os.Stderr, "commandem:", message)
	_ = json.NewEncoder(os.Stdout).Encode(agents.ChatEvent{Event: "error", Ts: time.Now().UTC().Format(time.RFC3339), Message: message, Privacy: &agents.ChatPrivacyIssue{Kind: "check_failed", Phase: "startup"}})
	return 1
}

// localApproveMode keeps a watched local chat on the documented interactive
// default (ask before edits). chat's shipped fallback is bypassPermissions,
// which the local executor auto-allows edits under; that fallback must not
// silently defeat --approve. An explicit --mode or a saved default_mode pref
// is the user's choice and is left alone.
func localApproveMode(modeFlagSet bool, prefMode string, approve bool, mode string) string {
	if approve && !modeFlagSet && prefMode == "" && mode == "bypassPermissions" {
		return "default"
	}
	return mode
}

// keepExplicitFull reports whether a Grok or Muse chat asked for Full on
// purpose: the mode flag was given as bypassPermissions and a live approval
// client is attached. Guarded bypass is never kept (it stays unsupported).
func keepExplicitFull(modeChanged bool, mode string, approving bool) bool {
	return modeChanged && mode == "bypassPermissions" && approving
}

// fullAutonomyRefusal returns the refusal text when a Codex or Antigravity
// chat asks for Full autonomy (bypassPermissions plus the full tier) without a
// live approving owner, or from an unattended run. Empty means allowed.
func fullAutonomyRefusal(agent, mode, autonomy string, approving, unattended bool) string {
	if (agent != "codex" && agent != "antigravity") || mode != "bypassPermissions" ||
		agents.ParseAutonomyTier(autonomy) != agents.AutonomyFull {
		return ""
	}
	if unattended {
		return "chat --agent " + agent + " Full autonomy is refused inside an unattended agent run or a plugin."
	}
	if !approving {
		return "chat --agent " + agent + " Full autonomy requires --approve (a live owner)."
	}
	return ""
}
