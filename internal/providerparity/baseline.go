package providerparity

func support(level Level, detail, evidence string) Support {
	return Support{Level: level, Detail: detail, Evidence: evidence}
}

func same(level Level, detail, evidence string) (Support, Support) {
	s := support(level, detail, evidence)
	return s, s
}

func claim(surface Surface, provider string, d, n Support) Claim {
	return Claim{Surface: surface, Provider: provider, Default: d, Named: n}
}

// Baseline is the audited 2026-10-03 shipped state. It is intentionally
// conservative: future Missions promote claims only with adapter evidence.
func Baseline() Contract {
	var claims []Claim
	for _, provider := range Providers {
		accountEvidence := "cmd/commandem/sessions_accounts_test.go"
		localEvidence := "cmd/commandem/sessions_local_test.go"
		evidence := accountEvidence
		if provider == "local" {
			evidence = localEvidence
		}
		d, n := same(Supported, "Provider-qualified archives can be listed.", evidence)
		if provider == "local" {
			n = support(Unavailable, "Local chat storage has no named-Profile archive namespace.", "")
		}
		claims = append(claims, claim(HistoryList, provider, d, n))
		d, n = same(Supported, "A selected provider session can be read without relabeling it.", evidence)
		if provider == "local" {
			n = support(Unavailable, "Local chat storage has no named-Profile archive namespace.", "")
		}
		claims = append(claims, claim(HistoryView, provider, d, n))
		d, n = same(Supported, "Chat accepts this provider's native session identity for resume.", "cmd/commandem/web_chat_test.go")
		if provider == "local" {
			n = support(Unavailable, "Local chat storage has no named-Profile archive namespace.", "")
		}
		claims = append(claims, claim(HistoryResume, provider, d, n))
	}

	for _, provider := range Providers {
		detail := "Provider/Profile-owned message trace is observed; tool and result detail are unavailable."
		if provider == "codex" {
			detail = "Bounded owned-archive messages, function/custom calls and output bodies are observed; missing or ambiguous evidence is explicit and execution status remains unknown."
		} else if provider == "claude" {
			detail = "Profile-owned messages and tools are observed; result detail is degraded and missing results are explicit."
		}
		evidence := "cmd/commandem/trace_provider_test.go"
		if provider == "codex" {
			evidence = "cmd/commandem/trace_codex_tools_test.go"
		}
		d, n := same(Degraded, detail, evidence)
		if provider == "local" {
			n = support(Unavailable, "Local chat storage has no named-Profile archive namespace.", "")
		}
		claims = append(claims, claim(Trace, provider, d, n))
	}
	for _, provider := range Providers {
		d, n := same(Supported, "Stats, tokens, and cost preserve provider/Profile ownership and reported, estimated, unknown, and unavailable evidence.", "cmd/commandem/provider_accounting_test.go")
		if provider == "local" {
			n = support(Unavailable, "Local chat storage has no named-Profile archive namespace.", "")
		}
		claims = append(claims, claim(Stats, provider, d, n))
	}
	for _, provider := range Providers {
		d, n := same(Supported,
			"Memory import and prompt suggestions consume provider-qualified conversation turns with privacy filtering.",
			"cmd/commandem/conversation_inventory_test.go")
		if provider == "local" {
			n = support(Unavailable, "Local chat storage has no named-Profile archive namespace.", "")
		}
		claims = append(claims, claim(Memory, provider, d, n))
	}
	for _, provider := range Providers {
		d, n := same(Degraded, "Replay joins exact provider/Profile archives with separate message/tool/result fidelity and explicit missing-archive gaps.", "cmd/commandem/replay_provider_trace_test.go")
		if provider == "local" {
			n = support(Unavailable, "Local chat storage has no named-Profile archive namespace.", "")
		}
		claims = append(claims, claim(Replay, provider, d, n))
	}
	for _, surface := range []Surface{Images, Compact, ForkRewind, QuickAnswer} {
		for _, provider := range Providers {
			if surface == Images && provider == "codex" {
				d, n := same(Supported, "Fresh and resumed CLI turns and watched app-server turns attach images. Image follow-ups stay queued as their own turns.", "internal/agents/codex_chat_images_test.go")
				claims = append(claims, claim(surface, provider, d, n))
			} else if surface == Images && provider == "gemini" {
				d, n := same(Supported, "Plain headless turns pass pasted images as private @path references with --include-directories. The watched ACP route does not advertise images and refuses them before launch.", "internal/agents/gemini_chat_images_test.go")
				claims = append(claims, claim(surface, provider, d, n))
			} else if provider == "claude" {
				d, n := same(Supported, "The Claude adapter advertises and tests this action.", "menubar/Tests/CommandemMenuBarTests")
				claims = append(claims, claim(surface, provider, d, n))
			} else {
				d, n := same(Unavailable, "No verified adapter exists for this provider action.", "")
				claims = append(claims, claim(surface, provider, d, n))
			}
		}
	}
	for _, provider := range Providers {
		var d, n Support
		switch provider {
		case "claude":
			d, n = same(Supported, "The adapter disables provider session persistence, isolates Commandem artifacts, and verifies purge on exit or crash recovery.", "internal/agents/chat_test.go")
		case "codex":
			d, n = same(Unavailable, "Codex --ephemeral is single-turn in the resume-per-turn adapter; no verified resumable ephemeral conversation exists.", "internal/incognito/incognito_test.go")
		case "gemini":
			d, n = same(Unavailable, "The installed Gemini adapter exposes no verified no-history multi-turn mode.", "internal/incognito/incognito_test.go")
		default:
			d = support(Unavailable, "The local adapter persists Commandem-owned JSONL to carry multi-turn context.", "internal/incognito/incognito_test.go")
			n = support(Unavailable, "Local chat has neither an ephemeral adapter nor a named-Profile namespace.", "internal/incognito/incognito_test.go")
		}
		claims = append(claims, claim(Incognito, provider, d, n))
	}
	for _, provider := range Providers {
		level := Degraded
		detail := "Queued resume-in-place and owned-session continuation verify provider/Profile/project identity; turn-state and work classification remain unknown."
		evidence := "cmd/commandem/runner_receipt_test.go; cmd/commandem/nudge_agent_ownership_test.go"
		if provider == "claude" {
			level, detail, evidence = Supported, "Queued and interactive continuity paths are implemented.", "internal/agents/continuity.go"
		}
		d, n := same(level, detail, evidence)
		if provider == "local" {
			n = support(Unavailable, "Local chat storage has no named-Profile archive namespace.", "")
		}
		claims = append(claims, claim(Continuity, provider, d, n))
	}
	for _, provider := range Providers {
		var d, n Support
		switch provider {
		case "claude":
			d = support(Supported, "Default-account subscription windows and receipt usage are reported.", "cmd/commandem/usage_test.go")
			n = support(Degraded, "Named-Profile receipts are attributed, but subscription quota percentages are unavailable.", "cmd/commandem/agentq_test.go")
		case "codex":
			d, n = same(Degraded, "Receipt usage is attributed; the provider does not report plan quota percentages.", "cmd/commandem/agentq_test.go")
		case "gemini":
			d, n = same(Degraded, "Activity and quota exhaustion are observable, not a complete plan-usage meter.", "cmd/commandem/usage_test.go")
		default:
			d = support(Degraded, "Token counts the model server reports are saved on each local turn and read by the all-agents usage archive, attributed to the project, with no dollar figure; a server that reports no usage, and turns saved before this, stay unknown. There is no quota or common meter.", "internal/tokens/archive_test.go (TestArchiveReadsLocalChatTokens); internal/localchat/saved_usage_test.go")
			n = support(Unavailable, "Local chat storage has no named-Profile archive namespace.", "")
		}
		claims = append(claims, claim(Usage, provider, d, n))
	}
	for _, provider := range Providers {
		var d, n Support
		switch provider {
		case "claude":
			d, n = same(Supported, "`model --agent claude --sign-in` opens the native `claude auth login` flow in Terminal.", "internal/actions/actions_test.go")
		case "codex":
			d, n = same(Supported, "`model --agent codex --sign-in` opens the native `codex login` flow in Terminal.", "internal/actions/actions_test.go")
		case "gemini":
			d, n = same(Supported, "`model --agent gemini --sign-in` opens the gemini CLI, which runs its own first-use OAuth/API-key flow.", "internal/actions/antigravity_test.go")
		default:
			d = support(Unavailable, "The local chat provider is a chosen OpenAI-compatible server URL; it has no account or login of its own.", "")
			n = support(Unavailable, "Local chat storage has no named-Profile archive namespace.", "")
		}
		claims = append(claims, claim(SignIn, provider, d, n))
	}
	for _, provider := range Providers {
		var d, n Support
		switch provider {
		case "claude":
			d, n = same(Supported, "`model --agent claude --check-account` parses `claude auth status --json` into a logged-in/billing-kind projection with no raw credentials.", "cmd/commandem/account_status_test.go")
		case "codex":
			d, n = same(Supported, "`model --agent codex --check-account` parses `codex login status`'s one fixed-format line into logged-in/billing-kind.", "cmd/commandem/profile_status777_test.go")
		case "gemini":
			d, n = same(Degraded, "Reads only local profile settings (selectedAuthType / security.auth.selectedType); the CLI exposes no noninteractive status command, so sign-in itself stays unverified.", "cmd/commandem/profile_status777_test.go")
		default:
			d = support(Unavailable, "The local chat provider has no account to check.", "")
			n = support(Unavailable, "Local chat storage has no named-Profile archive namespace.", "")
		}
		claims = append(claims, claim(AccountCheck, provider, d, n))
	}
	// TranscriptCondensing (Mission m-7dd24ca7, 2026-10-30): the fold
	// predicate (TranscriptDoc.toolRunHeads) is agent-neutral by
	// construction -- it keys only on the normalized ChatMessage role/
	// text/steering/toolImages fields every adapter already produces,
	// never on which provider is live. Profile identity is irrelevant to
	// this surface (it is pure presentation over whatever messages a
	// session already has), so Default and Named claims are identical for
	// every provider -- unlike every surface above, there is no
	// named-Profile archive-namespace gap here to disclose.
	for _, provider := range Providers {
		var detail, evidence string
		switch provider {
		case "claude":
			detail = "Extended-thinking blocks (role \"thinking\") and short inter-tool narration both continue a tool-call run without breaking its fold; unaffected by the 2026-10-30 fix, already measured."
			evidence = "internal/agents/chat.go (thinking_delta/tool_use mapping); menubar/Tests/CommandemMenuBarTests/TranscriptToolRunTests.swift; menubar/Tests/CommandemMenuBarTests/ChatTranscriptCondensingParityTests.swift"
		case "codex":
			detail = "Reasoning items (role \"thinking\") and short inter-tool-call narration (role \"assistant\", observed sandwiched between two tool calls in a real session) no longer break the fold; before the 2026-10-30 fix every narrated step read as its own 1-call run, below the fold threshold. PAGED older history (role \"history_activity\", tool_call/tool_output/thinking kinds -- internal/sources/codex/history_page.go's own representation, distinct from the live event shape above) folds the same way as of the 2026-10-30 paged-history fix: it had NO coverage at all until then (every paged tool_call/tool_output rendered its own permanent row, regardless of fold threshold)."
			evidence = "internal/agents/agentproxy.go (codexAgent.MapEvent, item.completed reasoning/agent_message mapping); internal/sources/codex/history_page.go (tool_call/tool_output/thinking paged rows); menubar/Sources/CommandemMenuBar/ChatTranscriptDoc.swift (isToolRunMember/isRunPassThrough history_activity cases); menubar/Tests/CommandemMenuBarTests/ChatTranscriptCondensingParityTests.swift; menubar/Tests/CommandemMenuBarTests/TranscriptToolRunTests.swift"
		case "gemini":
			detail = "ACP's agent_thought_chunk (role \"thinking\") and short inter-tool narration fold identically through the same provider-neutral predicate; the unwatched headless adapter emits no reasoning events at all, so nothing there can break a fold either."
			evidence = "internal/agents/acpengine.go (agent_thought_chunk/tool_call mapping); internal/agents/agentproxy.go (geminiAgent.MapEvent, headless); menubar/Tests/CommandemMenuBarTests/ChatTranscriptCondensingParityTests.swift"
		default:
			detail = "Tool proposals confirmed through the shared grant flow render through the same normalized ChatMessage pipeline as every other provider and fold identically; no provider-specific interleaving exists in this adapter."
			evidence = "internal/agents/providertools.go (thinking/tool emit); menubar/Tests/CommandemMenuBarTests/ChatTranscriptCondensingParityTests.swift"
		}
		d, n := same(Supported, detail, evidence)
		claims = append(claims, claim(TranscriptCondensing, provider, d, n))
	}
	return Contract{SchemaVersion: SchemaVersion, Claims: sortedClaims(claims)}
}
