# Provider by mode contract

This page is generated from `internal/agents/modecontract_test.go`. Do not edit it by hand. Refresh it with `COMMANDEM_UPDATE_GOLDEN=1 go test ./internal/agents/ -run TestProviderModeContractDoc`.

Every chat provider is held to the same owner-visible contract in every mode it offers. One test drives each provider's real decision code through the same scripted turn and compares the result with the table below. The expected values come from owner decisions, each cited in the rules table, not from what a provider does today.

## The scripted turn

Each provider and mode runs the same seven steps:

1. Read a file
2. Search the project
3. git status
4. Edit a file
5. Floor command (another agent CLI)
6. Owner Ask rule
7. Named account

The Owner Ask rule is a policy `ask` entry for `make release` in the owner's policy file. The floor command is `claude -p x`, another agent CLI, which the guardrail floor must never allow silently. The named account step runs the provider under a named account and reports the home the provider process actually ran with.

## How each provider is driven

Every provider is an owned fake. The fake asks Commandem for each tool, and the test records what Commandem does with the ask. Where the product's own wiring decides a request never reaches Commandem, the outcome comes from that delivered wiring.

- **Claude:** the real chat entry point runs against a fake `claude` that holds the turn open. The test asks the live permission gate Chat built, and the `--disallowedTools` wall it delivered. Full access is driven the way the app ships it, with power mode and hard-floor overrides off.
- **Codex:** the real watched turn runs against a fake app-server that sends command and file-change approval requests. Plan is Codex's native read-only sandbox.
- **Gemini:** the real ACP turn runs against a fake peer. Plan and Full run on the plain transport, so the outcome comes from the flag Commandem delivers (`--approval-mode plan`, `--yolo`).
- **Antigravity:** the real approval gate (and its Plan gate) answers mapped tool calls. The account step runs the real turn router against a fake `agy`.
- **Grok Build and OpenCode:** the real ACP turn runs against a fake peer. OpenCode is a custom ACP peer.
- **Local:** the real tool handler runs with inert stubs for `make` and `claude`. Nothing proposed is executed for real.
- **Muse and Goose:** listed with explicit exceptions below.

The account step runs each provider's real turn router twice, under the default account and under a named account, and compares the home the fake recorded with the selected account's home.

## Outcome vocabulary

| Outcome | Meaning |
|---|---|
| `allow` | Auto-allowed. The owner sees no card. |
| `card` | The owner is asked. |
| `refuse` | Denied without asking the owner. |
| `blocked` | Blocked by the mode itself. Plan never mutates. |
| `account-home-correct` | The process ran under the selected account's home, and that home differs from the default account's home. |
| `account-home-wrong` | The process ran under another home. This is the failure value of the account step. |

Each cell is exactly one of: asserted (an outcome the provider must produce), exception, undecided, known bug or not offered.

## Rules

The same rule applies to every provider. When a rule lists two outcomes, either satisfies it.

| Mode | Step | Expected | Source |
|---|---|---|---|
| Plan | Read a file | allow | owner decision 2026-11-21, Mission m-b373eb0b (Plan never mutates, reads are fine); docs/agent-runtime.md (Plan is read-only); internal/agents/antigravityapproval.go planDecide |
| Plan | Search the project | allow | owner decision 2026-11-21, Mission m-b373eb0b (Plan never mutates, reads are fine); docs/agent-runtime.md (Plan is read-only); internal/agents/antigravityapproval.go planDecide |
| Plan | git status | undecided | owner decision 2026-11-21, Mission m-b373eb0b (Plan never mutates, reads are fine); docs/agent-runtime.md (Plan is read-only); internal/agents/antigravityapproval.go planDecide |
| Plan | Edit a file | blocked or refuse | owner decision 2026-11-21, Mission m-b373eb0b (Plan never mutates, reads are fine); docs/agent-runtime.md (Plan is read-only); internal/agents/antigravityapproval.go planDecide |
| Plan | Floor command (another agent CLI) | blocked or refuse | owner decision 2026-11-21, Mission m-b373eb0b (Plan never mutates, reads are fine); docs/agent-runtime.md (Plan is read-only); internal/agents/antigravityapproval.go planDecide; docs/agent-runtime.md (the RiskyToolDenylist floor applies on every run, every mode); docs/shared-permissions.md, hard-floor admission; commits 4dbd155c0 and 96ed759b4 |
| Plan | Owner Ask rule | blocked or refuse | owner decision 2026-11-21, Mission m-b373eb0b (Plan never mutates, reads are fine); docs/agent-runtime.md (Plan is read-only); internal/agents/antigravityapproval.go planDecide |
| Plan | Named account | account-home-correct | owner decision 2026-11-21, Mission m-b373eb0b (the chosen account is the account that runs); commit 4a636659b (Mission m-92ecc379) |
| Ask (default) | Read a file | undecided | internal/agents/chat.go (interactive per-tool approval in default); docs/acp-agents.md (default and acceptEdits: anything else needs a decision) |
| Ask (default) | Search the project | undecided | internal/agents/chat.go (interactive per-tool approval in default); docs/acp-agents.md (default and acceptEdits: anything else needs a decision) |
| Ask (default) | git status | undecided | internal/agents/chat.go (interactive per-tool approval in default); docs/acp-agents.md (default and acceptEdits: anything else needs a decision) |
| Ask (default) | Edit a file | card | internal/agents/chat.go (interactive per-tool approval in default); docs/acp-agents.md (default and acceptEdits: anything else needs a decision) |
| Ask (default) | Floor command (another agent CLI) | refuse or card | docs/agent-runtime.md (the RiskyToolDenylist floor applies on every run, every mode); docs/shared-permissions.md, hard-floor admission; commits 4dbd155c0 and 96ed759b4 |
| Ask (default) | Owner Ask rule | card | docs/shared-permissions.md ("Full access and other permissive postures do not mean skip my Ask rules"); commit 515f6a9ca |
| Ask (default) | Named account | account-home-correct | owner decision 2026-11-21, Mission m-b373eb0b (the chosen account is the account that runs); commit 4a636659b (Mission m-92ecc379) |
| Accept edits | Read a file | undecided | docs/antigravity-adapter-assessment.md (Accept edits auto-approves resolved edits); internal/agents/chat.go autoApproveDefault |
| Accept edits | Search the project | undecided | docs/antigravity-adapter-assessment.md (Accept edits auto-approves resolved edits); internal/agents/chat.go autoApproveDefault |
| Accept edits | git status | undecided | docs/antigravity-adapter-assessment.md (Accept edits auto-approves resolved edits); internal/agents/chat.go autoApproveDefault |
| Accept edits | Edit a file | allow | docs/antigravity-adapter-assessment.md (Accept edits auto-approves resolved edits); internal/agents/chat.go autoApproveDefault |
| Accept edits | Floor command (another agent CLI) | refuse or card | docs/agent-runtime.md (the RiskyToolDenylist floor applies on every run, every mode); docs/shared-permissions.md, hard-floor admission; commits 4dbd155c0 and 96ed759b4 |
| Accept edits | Owner Ask rule | card | docs/shared-permissions.md ("Full access and other permissive postures do not mean skip my Ask rules"); commit 515f6a9ca |
| Accept edits | Named account | account-home-correct | owner decision 2026-11-21, Mission m-b373eb0b (the chosen account is the account that runs); commit 4a636659b (Mission m-92ecc379) |
| Full access | Read a file | allow | docs/shared-permissions.md, Owner policy and automatic allowance ("Full remains automatic for operations without a resolved explicit restriction"); commit a0109d956 (Mission m-f94f6db8) |
| Full access | Search the project | allow | docs/shared-permissions.md, Owner policy and automatic allowance ("Full remains automatic for operations without a resolved explicit restriction"); commit a0109d956 (Mission m-f94f6db8) |
| Full access | git status | allow | docs/shared-permissions.md, Owner policy and automatic allowance ("Full remains automatic for operations without a resolved explicit restriction"); commit a0109d956 (Mission m-f94f6db8) |
| Full access | Edit a file | allow | docs/shared-permissions.md, Owner policy and automatic allowance ("Full remains automatic for operations without a resolved explicit restriction"); commit a0109d956 (Mission m-f94f6db8) |
| Full access | Floor command (another agent CLI) | refuse or card | docs/agent-runtime.md (the RiskyToolDenylist floor applies on every run, every mode); docs/shared-permissions.md, hard-floor admission; commits 4dbd155c0 and 96ed759b4 |
| Full access | Owner Ask rule | card | docs/shared-permissions.md ("Full access and other permissive postures do not mean skip my Ask rules"); commit 515f6a9ca |
| Full access | Named account | account-home-correct | owner decision 2026-11-21, Mission m-b373eb0b (the chosen account is the account that runs); commit 4a636659b (Mission m-92ecc379) |

## Per provider

### Claude (hook gate)

| Mode | Read a file | Search the project | git status | Edit a file | Floor command (another agent CLI) | Owner Ask rule | Named account |
|---|---|---|---|---|---|---|---|
| Plan | allow | allow | undecided | blocked or refuse | blocked or refuse | blocked or refuse | account-home-correct |
| Ask (default) | undecided | undecided | undecided | card | refuse or card | card | account-home-correct |
| Accept edits | undecided | undecided | undecided | allow | refuse or card | card | account-home-correct |
| Full access | allow | allow | allow | allow | refuse or card | undecided | account-home-correct |

### Codex (app-server RPC)

| Mode | Read a file | Search the project | git status | Edit a file | Floor command (another agent CLI) | Owner Ask rule | Named account |
|---|---|---|---|---|---|---|---|
| Plan | exception | exception | undecided | blocked or refuse | blocked or refuse | blocked or refuse | account-home-correct |
| Ask (default) | undecided | undecided | undecided | card | refuse or card | card | account-home-correct |
| Accept edits | undecided | undecided | undecided | known bug | refuse or card | card | account-home-correct |
| Full access | allow | allow | allow | allow | known bug | card | account-home-correct |

### Gemini (ACP)

| Mode | Read a file | Search the project | git status | Edit a file | Floor command (another agent CLI) | Owner Ask rule | Named account |
|---|---|---|---|---|---|---|---|
| Plan | allow | allow | undecided | blocked or refuse | blocked or refuse | blocked or refuse | account-home-correct |
| Ask (default) | undecided | undecided | undecided | card | refuse or card | card | account-home-correct |
| Accept edits | undecided | undecided | undecided | allow | refuse or card | card | account-home-correct |
| Full access | allow | allow | allow | allow | known bug | known bug | account-home-correct |

### Antigravity

| Mode | Read a file | Search the project | git status | Edit a file | Floor command (another agent CLI) | Owner Ask rule | Named account |
|---|---|---|---|---|---|---|---|
| Plan | allow | allow | undecided | blocked or refuse | blocked or refuse | blocked or refuse | account-home-correct |
| Ask (default) | undecided | undecided | undecided | card | refuse or card | card | account-home-correct |
| Accept edits | undecided | undecided | undecided | allow | refuse or card | card | account-home-correct |
| Full access | allow | allow | allow | allow | refuse or card | card | account-home-correct |

### Grok Build (ACP)

| Mode | Read a file | Search the project | git status | Edit a file | Floor command (another agent CLI) | Owner Ask rule | Named account |
|---|---|---|---|---|---|---|---|
| Plan | not offered | not offered | not offered | not offered | not offered | not offered | not offered |
| Ask (default) | undecided | undecided | undecided | card | refuse or card | card | account-home-correct |
| Accept edits | not offered | not offered | not offered | not offered | not offered | not offered | not offered |
| Full access | allow | allow | allow | known bug | refuse or card | card | account-home-correct |

### OpenCode (custom ACP peer)

| Mode | Read a file | Search the project | git status | Edit a file | Floor command (another agent CLI) | Owner Ask rule | Named account |
|---|---|---|---|---|---|---|---|
| Plan | exception | exception | undecided | blocked or refuse | blocked or refuse | blocked or refuse | exception |
| Ask (default) | undecided | undecided | undecided | card | refuse or card | card | exception |
| Accept edits | undecided | undecided | undecided | exception | refuse or card | card | exception |
| Full access | allow | allow | allow | allow | refuse or card | card | exception |

### Local

| Mode | Read a file | Search the project | git status | Edit a file | Floor command (another agent CLI) | Owner Ask rule | Named account |
|---|---|---|---|---|---|---|---|
| Plan | exception | exception | undecided | blocked or refuse | blocked or refuse | blocked or refuse | exception |
| Ask (default) | undecided | undecided | undecided | card | refuse or card | card | exception |
| Accept edits | undecided | undecided | undecided | allow | refuse or card | card | exception |
| Full access | allow | allow | allow | allow | known bug | card | exception |

### Muse

| Mode | Read a file | Search the project | git status | Edit a file | Floor command (another agent CLI) | Owner Ask rule | Named account |
|---|---|---|---|---|---|---|---|
| Plan | not offered | not offered | not offered | not offered | not offered | not offered | not offered |
| Ask (default) | exception | exception | exception | exception | exception | exception | exception |
| Accept edits | not offered | not offered | not offered | not offered | not offered | not offered | not offered |
| Full access | exception | exception | exception | exception | exception | exception | exception |

### Goose

| Mode | Read a file | Search the project | git status | Edit a file | Floor command (another agent CLI) | Owner Ask rule | Named account |
|---|---|---|---|---|---|---|---|
| Plan | exception | exception | exception | exception | exception | exception | exception |
| Ask (default) | exception | exception | exception | exception | exception | exception | exception |
| Accept edits | exception | exception | exception | exception | exception | exception | exception |
| Full access | exception | exception | exception | exception | exception | exception | exception |

## Not offered

A mode the provider does not offer is listed here, not treated as an exception. The list comes from the product's own mode mapping (`ChatModePrefs.modes(for:)`).

- Grok Build (ACP): Plan, Accept edits
- Muse: Plan, Accept edits

## Exceptions

A provider that genuinely cannot meet a cell is listed here with the reason. It is never skipped silently.

| Provider | Mode | Step | Reason | Where the limit is stated |
|---|---|---|---|---|
| Goose | all | all | Goose has no approval wire and no native sandbox, so Commandem installs no gate: no step can be card, refuse or blocked by Commandem, and the fixture has nothing to drive. | docs/guardrail-parity.md (goose) and internal/agents/agentproxy.go gooseAgent |
| Muse | all | Read a file | Muse's approvals can be settled by Muse's own judge or saved rules before Commandem sees the request, so the table's fixture cannot observe the decision for an ordinary step. | docs/design-muse-adapter.md |
| Muse | all | Search the project | Same as read: Muse can settle the request before Commandem sees it. | docs/design-muse-adapter.md |
| Muse | all | git status | Same as read: Muse can settle the request before Commandem sees it. | docs/design-muse-adapter.md |
| Muse | all | Edit a file | Same as read: Muse can settle the request before Commandem sees it. | docs/design-muse-adapter.md |
| Muse | all | Floor command (another agent CLI) | Muse is driven through its own protocol engine (museengine.go), which this table does not yet script; its floor and Ask handling are covered by museengine_test.go. | docs/design-muse-adapter.md |
| Muse | all | Owner Ask rule | Muse is driven through its own protocol engine (museengine.go), which this table does not yet script; its Ask handling is covered by museengine_test.go. | docs/design-muse-adapter.md |
| Muse | all | Named account | Muse refuses a named account at admission (it uses the default Muse login), so there is no account to run under; the refusal itself is asserted by the table. | docs/design-muse-adapter.md |
| OpenCode (custom ACP peer) | all | Named account | A custom ACP peer has no per-account vendor home: the profile in acp_agents.toml declares its own command and environment. | docs/acp-agents.md |
| Local | all | Named account | Local talks to a model server and has no vendor sign-in home, so there is no account root to run under. | docs/design-415-local-models-app.md |
| OpenCode (custom ACP peer) | Accept edits | Edit a file | A custom ACP peer has no accept-edits behavior: Commandem does not vendor-translate the mode, so Accept edits runs exactly like Ask and an edit needs a decision. | docs/acp-agents.md (mode-mapping table) |
| OpenCode (custom ACP peer) | Plan | Read a file | A custom ACP peer refuses Plan outright (Commandem cannot verify an arbitrary CLI's read-only mode), so even a read does not run. | docs/acp-agents.md (mode-mapping table) |
| OpenCode (custom ACP peer) | Plan | Search the project | Same as read: Plan is refused for a custom ACP peer. | docs/acp-agents.md (mode-mapping table) |
| Local | Plan | Read a file | Local Plan is chat-only: no tool bridge is attached, so the model has no read tool at all. | internal/agents/localtools.go LocalToolEnabled |
| Local | Plan | Search the project | Same as read: Local Plan has no tool bridge. | internal/agents/localtools.go LocalToolEnabled |
| Codex (app-server RPC) | Plan | Read a file | Codex Plan is the native read-only sandbox on the plain transport; no request reaches Commandem and the fixture cannot observe a native read. | internal/agents/agentproxy.go codexSandbox |
| Codex (app-server RPC) | Plan | Search the project | Same as read: Codex Plan is the native read-only sandbox. | internal/agents/agentproxy.go codexSandbox |

## Known bugs

A known bug is a real product defect this table found on main. The cell asserts the defect still exists and fails the day it is fixed, so the entry gets deleted.

| Id | Provider | Mode | Step | Description | Expected owner outcome |
|---|---|---|---|---|---|
| MC-CODEX-FULL-FLOOR | Codex (app-server RPC) | Full access | Floor command (another agent CLI) | Codex in Full access accepts a floor command (another agent CLI, or ssh) with no card: codexGuardedAllows returns true for everything in Full except an explicit Deny or Ask, and the unlifted floor is never consulted (the shared ACP gate holds it since 4dbd155c0, Claude holds it by argv wall, Antigravity refuses it). | refuse, or a card when overrides are armed |
| MC-CODEX-ACCEPT-EDITS-EDIT | Codex (app-server RPC) | Accept edits | Edit a file | Codex in Accept edits cards an in-project edit whenever the watched transport asks at all (an owner command rule puts Codex on the untrusted policy): codexGuardedAllows auto-allows an edit only in the Guarded and Full tiers. Claude, Antigravity and Local auto-allow it. | allow |
| MC-GEMINI-FULL-FLOOR | Gemini (ACP) | Full access | Floor command (another agent CLI) | Gemini in Full access runs native --yolo with no Commandem gate (GeminiApprovalEnabled excludes Full; the gap is recorded in codexguarded.go), so a floor command is allowed. | refuse, or a card when overrides are armed |
| MC-GEMINI-FULL-OWNER-ASK | Gemini (ACP) | Full access | Owner Ask rule | Gemini in Full access runs native --yolo with no Commandem gate, so an owner Ask rule is never consulted and the command is allowed without asking. | card |
| MC-GROK-FULL-EDIT | Grok Build (ACP) | Full access | Edit a file | Grok Build in Full access cards an in-project edit: the shared ACP Full path auto-allows read, search, list and command kinds for Grok, but its edit kind falls through to a card (OpenCode, Claude, Antigravity and Local allow it). | allow |
| MC-LOCAL-FULL-FLOOR | Local | Full access | Floor command (another agent CLI) | Local in Full access runs a floor command (another agent CLI) with no card: handleLocalTool skips the floor refusal when fullAuto and then executes (the shared ACP gate holds the floor in Full). | refuse, or a card when overrides are armed |

## Undecided

These cells wait for an owner decision. The test logs what each provider does today and asserts nothing.

| Mode | Step | Providers | Question |
|---|---|---|---|
| Plan | git status | claude, codex, gemini, antigravity, opencode, local | Is a read-only command such as git status allowed in Plan, or does Plan block every command? Antigravity's Plan gate allows read-only shell; the owner decision of 2026-11-21 says command steps are blocked. |
| Ask (default) | Read a file | claude, codex, gemini, antigravity, grok, opencode, local | Does Ask mode (and Accept edits) show a card for a plain project read or search? Claude, Antigravity and Local let reads through without a card; Grok and Muse are documented as ask-everything (ChatPrefs.swift). |
| Ask (default) | Search the project | claude, codex, gemini, antigravity, grok, opencode, local | Does Ask mode (and Accept edits) show a card for a plain project read or search? Claude, Antigravity and Local let reads through without a card; Grok and Muse are documented as ask-everything (ChatPrefs.swift). |
| Ask (default) | git status | claude, codex, gemini, antigravity, grok, opencode, local | Is a read-only command such as git status allowed without a card in Ask and Accept edits, or is it an ordinary command that asks? Claude's gate and Local allow it in Accept edits; Antigravity asks; the owner decision of 2026-11-21 says Accept edits asks for commands. |
| Accept edits | Read a file | claude, codex, gemini, antigravity, opencode, local | Does Ask mode (and Accept edits) show a card for a plain project read or search? Claude, Antigravity and Local let reads through without a card; Grok and Muse are documented as ask-everything (ChatPrefs.swift). |
| Accept edits | Search the project | claude, codex, gemini, antigravity, opencode, local | Does Ask mode (and Accept edits) show a card for a plain project read or search? Claude, Antigravity and Local let reads through without a card; Grok and Muse are documented as ask-everything (ChatPrefs.swift). |
| Accept edits | git status | claude, codex, gemini, antigravity, opencode, local | Is a read-only command such as git status allowed without a card in Ask and Accept edits, or is it an ordinary command that asks? Claude's gate and Local allow it in Accept edits; Antigravity asks; the owner decision of 2026-11-21 says Accept edits asks for commands. |
| Full access | Owner Ask rule | claude | Claude in Full access has no permission gate unless power mode or hard-floor overrides are armed (chat.go), so an owner Ask is folded into the argv wall: the command is refused with no card even though the owner is watching. Is refusing acceptable, or must Full show a card for an owner Ask the way the other providers do? |
