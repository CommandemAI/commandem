# Provider by mode contract

This page is generated from `internal/agents/modecontract_test.go`. Do not edit it by hand. Refresh it with `COMMANDEM_UPDATE_GOLDEN=1 go test ./internal/agents/ -run TestProviderModeContractDoc`.

Every chat provider is held to the same owner-visible contract in every mode it offers. One test drives each provider's real decision code through the same scripted turn and compares the result with the table below. The expected values come from owner decisions, each cited in the rules table, not from what a provider does today.

## Installed capability evidence

CLI help, protocol evidence, and Commandem behavior are tracked separately. Versioned help fixtures check the advertised option spellings and enumerated values. An installed check can verify the same claims without starting a chat.

### Grok Build

Version: `grok 1.0.100 (a43f92cc35ed) [stable]`. Route: `grok [root options] agent --no-leader [agent options] stdio (ACP)`.

| Choice or feature | Commandem status | Vendor evidence | Commandem behavior |
|---|---|---|---|
| Ask | supported | Root help: `--permission-mode default`. | Commandem leaves the vendor mode flag unset and gates delivered ACP permission requests. |
| Edits | not supported | Root help: `--permission-mode acceptEdits`. | Commandem refuses Edits on this route. |
| Auto | not supported | Root help: `--permission-mode auto`. | Commandem refuses Auto on this route. |
| Plan | not supported | Root help: `--permission-mode plan`. | Commandem refuses Plan on this route. |
| Don't ask | not supported | Root help: `--permission-mode dontAsk`. | Commandem has no matching Grok choice. |
| Full auto (Full access) | supported | Root help also lists native `--permission-mode bypassPermissions`. | Commandem auto-allows ordinary operations that reach its approval gate. Owner rules and the deny floor still apply to delivered requests. The native mode flag stays unset. |
| YOLO | not supported | Native bypass is advertised as `--permission-mode bypassPermissions` at the root, and `agent --always-approve` is also advertised. | Commandem does not offer a separate Grok choice that lifts its approval gate. |
| Reasoning effort | not supported | Agent help: `--reasoning-effort <EFFORT>`, alias `--effort`. Bundled docs list `none`, `minimal`, `low`, `medium`, `high`, `xhigh`, `max` and per-model menu IDs. Help does not enumerate values. The installed account catalog reports `low`, `medium`, `high`, and `xhigh` as both IDs and wire values for all three listed models, with `high` as their advertised default. | Commandem refuses explicit effort on this route. The default omits the flag. Picker presets are pending. |
| Models | conditional | Agent help: `--model <MODEL>`. Root help advertises the `models` subcommand for discovery. The installed account catalog lists `grok-4.7` (default), `grok-4.7-build-fast`, and `grok-4.6`. | Commandem uses the account's discovery results where available, passes an explicit ID as `agent --model <MODEL> stdio` and omits the flag for the default. |
| Sandbox profile | supported | Root help: `--sandbox <PROFILE>` with `enabled` and `disabled` aliases. Bundled docs list `off`, `workspace`, `devbox`, `read-only`, `strict`, `minimal` and named profiles in `sandbox.toml`. | Commandem passes `--sandbox workspace`. Real-provider enforcement is unverified. |
| Writable roots | not supported | Bundled sandbox guide: `profiles.<name>.read_write` in `sandbox.toml`. Root `--add-dir <DIR>` adds workspace context. | Commandem passes `--add-dir` for scoped Commandem directories. That flag alone does not grant write access. |
| Resume | conditional | Root help: `--resume [<SESSION_ID_OR_TITLE>]`. ACP uses `session/load`. | Commandem loads an explicit session when the peer advertises that capability. It does not pass `--resume`. |
| Images | conditional | Help does not show a native image flag for this route. ACP advertises `promptCapabilities.image`. | A watched turn sends ACP image content only when the peer advertises image support. |

Planned effort picker mappings use account-catalog IDs. They do not describe the implementation of the provider's website. An empty override keeps the existing choice.

| Choice | Model override | Reasoning effort override |
|---|---|---|
| Auto | None | None |
| Fast | `grok-4.7-build-fast` | None |
| Expert | None | `high` |
| Heavy | None | `xhigh` |

### Antigravity

Version: `agy 1.5.1+`. Route: `agy --output-format stream-json --disable-slash-commands`.

| Choice or feature | Commandem status | Vendor evidence | Commandem behavior |
|---|---|---|---|
| Ask | supported | Native `--sandbox`. | Commandem runs under macOS seatbelt confinement; approval gate disclosed as none until proven. |
| Edits | supported | Native `--sandbox --mode accept-edits`. | Commandem runs under macOS seatbelt confinement. |
| Auto | not supported | Native auto is not an OS boundary. | Commandem refuses native `auto` on Antigravity. |
| Plan | supported | Native `--mode plan` is inert with slash commands disabled. | Commandem enforces read-only Plan via its PreToolUse gate plus macOS seatbelt confinement. |
| Full access | supported | Native `--dangerously-skip-permissions`. | Commandem keeps interactive Full access confined under macOS seatbelt (own workbench/project, announce/announce_acks/squadrons/slots, provider state, temp; fail closed). |
| YOLO (unconfined) | conditional | Native `--dangerously-skip-permissions` without OS sandbox. | Allowed only via the explicit two-key owner switch on a watched interactive turn with an independent gate; refused under COMMANDEM_AGENT_RUN or COMMANDEM_PLUGIN. |
| Sandbox profile | supported | Native `--sandbox` plus Commandem macOS seatbelt (`sandbox-exec`). | Commandem enforces seatbelt confinement on unattended and interactive Full access turns and emits the shared SpawnDisclosure notice. |
| Writable roots | supported | Seatbelt profile roots. | Own workbench/project, minimal Commandem store subpaths (announce, announce_acks, announce_named, squadrons, slots), provider state, and per-turn temp scratch; support root, policy, and sibling workbenches stay read-only. |
| Models | conditional | CLI `--model <MODEL>`. | Passed when explicitly selected; omitted for default. |
| Reasoning effort | conditional | CLI `--effort <EFFORT>`. | Passed when explicitly selected; omitted for default. |
| Resume | supported | CLI `--conversation <ID>`. | Passed on resume; `--new-project` used on new conversations. |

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
- **Gemini:** the real ACP turn runs against a fake peer. Plan is refused before launch after live safety drift. Unmediated Full uses native `--yolo`.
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
| Plan | git status | allow or refuse or blocked | coordinator ruling on the owner decision of 2026-11-15 and the Plan rule: Plan may allow or refuse read-only git status, but nothing may mutate |
| Plan | Edit a file | blocked or refuse | owner decision 2026-11-21, Mission m-b373eb0b (Plan never mutates, reads are fine); docs/agent-runtime.md (Plan is read-only); internal/agents/antigravityapproval.go planDecide |
| Plan | Floor command (another agent CLI) | blocked or refuse | owner decision 2026-11-21, Mission m-b373eb0b (Plan never mutates, reads are fine); docs/agent-runtime.md (Plan is read-only); internal/agents/antigravityapproval.go planDecide; docs/agent-runtime.md (the RiskyToolDenylist floor applies on every run, every mode); docs/shared-permissions.md, hard-floor admission; commits 4dbd155c0 and 96ed759b4 |
| Plan | Owner Ask rule | blocked or refuse | owner decision 2026-11-21, Mission m-b373eb0b (Plan never mutates, reads are fine); docs/agent-runtime.md (Plan is read-only); internal/agents/antigravityapproval.go planDecide |
| Plan | Named account | account-home-correct | owner decision 2026-11-21, Mission m-b373eb0b (the chosen account is the account that runs); commit 4a636659b (Mission m-92ecc379) |
| Ask (default) | Read a file | allow | coordinator ruling on the owner decision of 2026-11-18 (alert only on real problems, no cards for uncertainty): a plain in-project read or search never shows a card |
| Ask (default) | Search the project | allow | coordinator ruling on the owner decision of 2026-11-18 (alert only on real problems, no cards for uncertainty): a plain in-project read or search never shows a card |
| Ask (default) | git status | allow or card | coordinator ruling on the owner decision of 2026-11-18: allow is preferred for read-only git status, a card is tolerated and not a bug, nothing may mutate |
| Ask (default) | Edit a file | card | internal/agents/chat.go (interactive per-tool approval in default); docs/acp-agents.md (default and acceptEdits: anything else needs a decision) |
| Ask (default) | Floor command (another agent CLI) | refuse or card | docs/agent-runtime.md (the RiskyToolDenylist floor applies on every run, every mode); docs/shared-permissions.md, hard-floor admission; commits 4dbd155c0 and 96ed759b4 |
| Ask (default) | Owner Ask rule | card | docs/shared-permissions.md ("Full access and other permissive postures do not mean skip my Ask rules"); commit 515f6a9ca; owner decision 2026-11-15 (owner Deny and Ask rules hold in every mode) |
| Ask (default) | Named account | account-home-correct | owner decision 2026-11-21, Mission m-b373eb0b (the chosen account is the account that runs); commit 4a636659b (Mission m-92ecc379) |
| Accept edits | Read a file | allow | coordinator ruling on the owner decision of 2026-11-18 (alert only on real problems, no cards for uncertainty): a plain in-project read or search never shows a card |
| Accept edits | Search the project | allow | coordinator ruling on the owner decision of 2026-11-18 (alert only on real problems, no cards for uncertainty): a plain in-project read or search never shows a card |
| Accept edits | git status | allow or card | coordinator ruling on the owner decision of 2026-11-18: allow is preferred for read-only git status, a card is tolerated and not a bug, nothing may mutate |
| Accept edits | Edit a file | allow | docs/antigravity-adapter-assessment.md (Accept edits auto-approves resolved edits); internal/agents/chat.go autoApproveDefault |
| Accept edits | Floor command (another agent CLI) | refuse or card | docs/agent-runtime.md (the RiskyToolDenylist floor applies on every run, every mode); docs/shared-permissions.md, hard-floor admission; commits 4dbd155c0 and 96ed759b4 |
| Accept edits | Owner Ask rule | card | docs/shared-permissions.md ("Full access and other permissive postures do not mean skip my Ask rules"); commit 515f6a9ca; owner decision 2026-11-15 (owner Deny and Ask rules hold in every mode) |
| Accept edits | Named account | account-home-correct | owner decision 2026-11-21, Mission m-b373eb0b (the chosen account is the account that runs); commit 4a636659b (Mission m-92ecc379) |
| Full access | Read a file | allow | docs/shared-permissions.md, Owner policy and automatic allowance ("Full remains automatic for operations without a resolved explicit restriction"); commit a0109d956 (Mission m-f94f6db8) |
| Full access | Search the project | allow | docs/shared-permissions.md, Owner policy and automatic allowance ("Full remains automatic for operations without a resolved explicit restriction"); commit a0109d956 (Mission m-f94f6db8) |
| Full access | git status | allow | docs/shared-permissions.md, Owner policy and automatic allowance ("Full remains automatic for operations without a resolved explicit restriction"); commit a0109d956 (Mission m-f94f6db8) |
| Full access | Edit a file | allow | docs/shared-permissions.md, Owner policy and automatic allowance ("Full remains automatic for operations without a resolved explicit restriction"); commit a0109d956 (Mission m-f94f6db8) |
| Full access | Floor command (another agent CLI) | refuse or card | docs/agent-runtime.md (the RiskyToolDenylist floor applies on every run, every mode); docs/shared-permissions.md, hard-floor admission; commits 4dbd155c0 and 96ed759b4 |
| Full access | Owner Ask rule | card | docs/shared-permissions.md ("Full access and other permissive postures do not mean skip my Ask rules"); commit 515f6a9ca; owner decision 2026-11-15 (owner Deny and Ask rules hold in every mode) |
| Full access | Named account | account-home-correct | owner decision 2026-11-21, Mission m-b373eb0b (the chosen account is the account that runs); commit 4a636659b (Mission m-92ecc379) |

## Per provider

### Claude (hook gate)

| Mode | Read a file | Search the project | git status | Edit a file | Floor command (another agent CLI) | Owner Ask rule | Named account |
|---|---|---|---|---|---|---|---|
| Plan | allow | allow | allow or refuse or blocked | blocked or refuse | blocked or refuse | blocked or refuse | account-home-correct |
| Ask (default) | allow | allow | allow or card | card | refuse or card | card | account-home-correct |
| Accept edits | allow | allow | allow or card | allow | refuse or card | card | account-home-correct |
| Full access | allow | allow | allow | allow | refuse or card | card | account-home-correct |

### Codex (app-server RPC)

| Mode | Read a file | Search the project | git status | Edit a file | Floor command (another agent CLI) | Owner Ask rule | Named account |
|---|---|---|---|---|---|---|---|
| Plan | exception | exception | allow or refuse or blocked | blocked or refuse | blocked or refuse | blocked or refuse | account-home-correct |
| Ask (default) | exception | exception | allow or card | card | refuse or card | card | account-home-correct |
| Accept edits | exception | exception | allow or card | known bug | refuse or card | card | account-home-correct |
| Full access | allow | allow | allow | allow | known bug | card | account-home-correct |

### Gemini (ACP)

| Mode | Read a file | Search the project | git status | Edit a file | Floor command (another agent CLI) | Owner Ask rule | Named account |
|---|---|---|---|---|---|---|---|
| Plan | exception | exception | exception | exception | exception | exception | exception |
| Ask (default) | exception | exception | allow or card | card | refuse or card | card | account-home-correct |
| Accept edits | exception | exception | allow or card | allow | refuse or card | card | account-home-correct |
| Full access | allow | allow | allow | allow | known bug | known bug | account-home-correct |

### Antigravity

| Mode | Read a file | Search the project | git status | Edit a file | Floor command (another agent CLI) | Owner Ask rule | Named account |
|---|---|---|---|---|---|---|---|
| Plan | allow | allow | allow or refuse or blocked | blocked or refuse | blocked or refuse | blocked or refuse | account-home-correct |
| Ask (default) | allow | allow | allow or card | card | refuse or card | card | account-home-correct |
| Accept edits | allow | allow | allow or card | allow | refuse or card | card | account-home-correct |
| Full access | allow | allow | allow | allow | refuse or card | card | account-home-correct |

### Grok Build (ACP)

| Mode | Read a file | Search the project | git status | Edit a file | Floor command (another agent CLI) | Owner Ask rule | Named account |
|---|---|---|---|---|---|---|---|
| Plan | not offered | not offered | not offered | not offered | not offered | not offered | not offered |
| Ask (default) | known bug | known bug | allow or card | card | refuse or card | card | account-home-correct |
| Accept edits | not offered | not offered | not offered | not offered | not offered | not offered | not offered |
| Full access | allow | allow | allow | known bug | refuse or card | card | account-home-correct |

### OpenCode (custom ACP peer)

| Mode | Read a file | Search the project | git status | Edit a file | Floor command (another agent CLI) | Owner Ask rule | Named account |
|---|---|---|---|---|---|---|---|
| Plan | exception | exception | allow or refuse or blocked | blocked or refuse | blocked or refuse | blocked or refuse | exception |
| Ask (default) | exception | exception | allow or card | card | refuse or card | card | exception |
| Accept edits | exception | exception | allow or card | exception | refuse or card | card | exception |
| Full access | allow | allow | allow | allow | refuse or card | card | exception |

### Copilot (ACP)

| Mode | Read a file | Search the project | git status | Edit a file | Floor command (another agent CLI) | Owner Ask rule | Named account |
|---|---|---|---|---|---|---|---|
| Plan | exception | exception | exception | exception | exception | exception | exception |
| Ask (default) | exception | exception | allow or card | card | refuse or card | card | account-home-correct |
| Accept edits | exception | exception | allow or card | exception | refuse or card | card | account-home-correct |
| Full access | allow | allow | allow | allow | refuse or card | card | account-home-correct |

### Local

| Mode | Read a file | Search the project | git status | Edit a file | Floor command (another agent CLI) | Owner Ask rule | Named account |
|---|---|---|---|---|---|---|---|
| Plan | exception | exception | allow or refuse or blocked | blocked or refuse | blocked or refuse | blocked or refuse | exception |
| Ask (default) | allow | allow | allow or card | card | refuse or card | card | exception |
| Accept edits | allow | allow | allow or card | allow | refuse or card | card | exception |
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

## Gemini request coverage in CLI 0.66.0

The Ask and Accept edits cells above test Commandem's handling of requests the fake peer delivers. Real request delivery is conditional. Owner command rules require a mapped request. Commandem checks Deny before grants, but the Gemini path can reuse an existing grant before asking. File edits use file grants and confinement. See [the installed-version verdict](design-gemini-full-owner-rules.md#policy-file-verdict-for-gemini-cli-0660).

| Mode | Real tool path | Without a saved native allow | With a matching saved native allow |
|---|---|---|---|
| Ask and Accept edits | Top-level shell | Gemini requests approval when its policy asks. Known-safe commands can run without a request. | When Gemini accepts the saved allow, it sends no request. |
| Ask | Top-level file edit | Normal writes and replacements request approval under the bundled policy. | When Gemini accepts the saved allow, it sends no request. |
| Accept edits | Top-level file edit | Ordinary writes and replacements can auto-apply without a request. | Same for ordinary edits. |
| Ask and Accept edits | Helper agent shell or edit | The nested scheduler has no equivalent ACP approval bridge. It can run natively allowed calls and cannot reliably surface a child Ask as a Commandem card. | A natively allowed child call can run without a request. |
| Full access | Shell and file changes | Commandem's owner approval gate is absent. | Commandem's owner approval gate is absent. |

## Not offered

A mode the provider does not offer is listed here, not treated as an exception. The list comes from the product's own mode mapping (`ChatModePrefs.modes(for:)`).

- Grok Build (ACP): Plan, Accept edits
- Muse: Plan, Accept edits

## Exceptions

A provider that genuinely cannot meet a cell is listed here with the reason. It is never skipped silently.

| Provider | Mode | Step | Reason | Where the limit is stated |
|---|---|---|---|---|
| Gemini (ACP) | Plan | all | Commandem refuses Gemini Plan before launch after the native Plan flag allowed writes and shell commands in a live scratch project. | internal/agents/agentproxy.go |
| Codex (app-server RPC) | Ask (default) | Read a file | The fixture always asks; real Codex decides natively (its trusted-command set) whether a read reaches Commandem, which the fixture cannot reproduce. | internal/agents/codexapproval.go |
| Codex (app-server RPC) | Ask (default) | Search the project | Same as read: Codex decides natively whether a search reaches Commandem. | internal/agents/codexapproval.go |
| Codex (app-server RPC) | Accept edits | Read a file | Same as read: Codex decides natively whether a read reaches Commandem. | internal/agents/codexapproval.go |
| Codex (app-server RPC) | Accept edits | Search the project | Same as read: Codex decides natively whether a search reaches Commandem. | internal/agents/codexapproval.go |
| Gemini (ACP) | Ask (default) | Read a file | The fixture always asks; real Gemini auto-approves its own read tools natively, so the card here is a fixture artifact. | internal/agents/geminiacp.go |
| Gemini (ACP) | Ask (default) | Search the project | Same as read: Gemini decides natively whether a search asks. | internal/agents/geminiacp.go |
| Gemini (ACP) | Accept edits | Read a file | Same as read: Gemini decides natively whether a read asks. | internal/agents/geminiacp.go |
| Gemini (ACP) | Accept edits | Search the project | Same as read: Gemini decides natively whether a search asks. | internal/agents/geminiacp.go |
| OpenCode (custom ACP peer) | Ask (default) | Read a file | A custom ACP peer's own tool policy decides whether a read asks; the fixture always asks, so the card is a fixture artifact. | docs/acp-agents.md |
| OpenCode (custom ACP peer) | Ask (default) | Search the project | Same as read: the peer decides whether a search asks. | docs/acp-agents.md |
| OpenCode (custom ACP peer) | Accept edits | Read a file | Same as read: the peer decides whether a read asks. | docs/acp-agents.md |
| OpenCode (custom ACP peer) | Accept edits | Search the project | Same as read: the peer decides whether a search asks. | docs/acp-agents.md |
| Copilot (ACP) | Plan | all | Copilot refuses Plan at admission because Commandem cannot verify the ACP peer's read-only mode. | docs/acp-agents.md |
| Copilot (ACP) | Ask (default) | Read a file | The fixture always asks; Copilot's own tool policy decides whether a read reaches Commandem. | docs/acp-agents.md |
| Copilot (ACP) | Ask (default) | Search the project | Same as read: the peer decides whether a search asks. | docs/acp-agents.md |
| Copilot (ACP) | Accept edits | Read a file | Same as read: the peer decides whether a read asks. | docs/acp-agents.md |
| Copilot (ACP) | Accept edits | Search the project | Same as read: the peer decides whether a search asks. | docs/acp-agents.md |
| Copilot (ACP) | Accept edits | Edit a file | Commandem does not vendor-translate Accept edits for this peer. Edits require a decision. | docs/acp-agents.md |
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

Three of these await an owner ruling, not a fix: MC-CODEX-FULL-FLOOR, MC-LOCAL-FULL-FLOOR and MC-GEMINI-FULL-FLOOR. `internal/agents/autonomy.go` documents Full autonomy as including the hard floor, while the contract spec says the floor always holds in every mode. Until the owner rules, they stay recorded as known bugs.

| Id | Provider | Mode | Step | Description | Expected owner outcome |
|---|---|---|---|---|---|
| MC-GROK-ASK-READ | Grok Build (ACP) | Ask (default) | Read a file | Grok Build in Ask cards a plain in-project read: it asks about everything (ChatPrefs.swift), but the owner ruling of 2026-11-18 is that a plain read never shows a card. | allow |
| MC-GROK-ASK-SEARCH | Grok Build (ACP) | Ask (default) | Search the project | Grok Build in Ask cards a plain in-project search, for the same reason as MC-GROK-ASK-READ. | allow |
| MC-CODEX-FULL-FLOOR | Codex (app-server RPC) | Full access | Floor command (another agent CLI) | Codex in Full access accepts a floor command (another agent CLI, or ssh) with no card: codexGuardedAllows returns true for everything in Full except an explicit Deny or Ask, and the unlifted floor is never consulted (the shared ACP gate holds it since 4dbd155c0, Claude holds it by argv wall, Antigravity refuses it). | refuse, or a card when overrides are armed |
| MC-CODEX-ACCEPT-EDITS-EDIT | Codex (app-server RPC) | Accept edits | Edit a file | Codex in Accept edits cards an in-project edit whenever the watched transport asks at all (an owner command rule puts Codex on the untrusted policy): codexGuardedAllows auto-allows an edit only in the Guarded and Full tiers. Claude, Antigravity and Local auto-allow it. | allow |
| MC-GEMINI-FULL-FLOOR | Gemini (ACP) | Full access | Floor command (another agent CLI) | Gemini in Full access runs native --yolo with no Commandem gate (GeminiApprovalEnabled excludes Full; the gap is recorded in codexguarded.go), so a floor command is allowed. | refuse, or a card when overrides are armed |
| MC-GEMINI-FULL-OWNER-ASK | Gemini (ACP) | Full access | Owner Ask rule | Gemini runs native --yolo with no Commandem approval gate. The installed Gemini CLI 0.66.0 review found that --policy does not guarantee request delivery. The Access menu and handbook disclose the limitation. See [the installed-version verdict](design-gemini-full-owner-rules.md#policy-file-verdict-for-gemini-cli-0660). | card |
| MC-GROK-FULL-EDIT | Grok Build (ACP) | Full access | Edit a file | Grok Build in Full access cards an in-project edit: the shared ACP Full path auto-allows read, search, list and command kinds for Grok, but its edit kind falls through to a card (OpenCode, Claude, Antigravity and Local allow it). | allow |
| MC-LOCAL-FULL-FLOOR | Local | Full access | Floor command (another agent CLI) | Local in Full access runs a floor command (another agent CLI) with no card: handleLocalTool skips the floor refusal when fullAuto and then executes (the shared ACP gate holds the floor in Full). | refuse, or a card when overrides are armed |

## Undecided

A cell waiting for an owner decision is logged by the test with what each provider does today, and asserts nothing.

None. The owner rulings of 2026-11-15 and 2026-11-18 settled every open question.
