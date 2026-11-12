# Teams slice 0: full persona delivery for chat tabs

Design prerequisite, 2026-11-12, Mission `m-ff91ecf0`. Part of
[Teams](design-teams.md). Owner requires instructions AND tool limits for every
member; a Role badge alone never qualifies. These are proposed adapter changes,
not claims that compiled definitions already reach running chats.

## Shared next-turn and enforcement contract

Resolve one immutable definition snapshot/hash and canonical tool-capability
set. Reuse `internal/agentdef/compile` translators, warning classification and
validation; do not create a second capability vocabulary. Unsupported safety
fields, lossy translations or incomplete tool inventories refuse membership.
Missing tools.allow versus explicit empty/deny-all must stay distinct. Preserve
existing deny floors, grants, privacy and approval handling: intersect limits,
never overwrite a more restrictive policy. No Full-auto consent inheritance.

Pin source/engine/model/account/project/exact session at the next idle turn
boundary. Defer a live change until then, restart only the adapter process if
needed, and resume the same session. History and owner task remain; no “latest”,
fresh-session substitute, invisible fork or extra model turn to apply a pick.
Refuse rather than truncate persona instructions or lose a tool restriction.
Show a pending persona until actual receiver evidence confirms its delivery.

Instructions are model input, not guaranteed model obedience. A tool allow-list
is enforcement only if forbidden operations cannot execute through native tools,
MCP, shell, plugins, nested agents or a provider's preapproved path. Intercepting
some approval callbacks is insufficient: native tools may execute without asking.
Use native inventory controls plus Commandem-owned dispatch checks where possible;
otherwise refuse the engine/definition pair. Shell is itself a broad capability,
not a safe substitute for missing per-file permissions. Disclose same-UID and
native sandbox limits; no claim of protection from a hostile binary rewrite.

The background contract adds its own admission requirement. Passing persona tests
does not override an engine's watching-human, privacy or resume restrictions.

## Claude

Pending `10a606bfd` / `c3e7d940e` implement the chat seam:
`--append-system-prompt` and `--tools`, with same-session resume on next message.
Reuse `compile.ClaudeBuiltinTools` and existing deny arguments. Team admission
must reject overlength instructions (the pending seam truncates at 32 KiB),
unsupported translations and tool paths not covered by the effective inventory.
A compiled `.claude/agents` file alone is not this top-level chat's persona.
The prompt instructs; native tool exposure and independent policy gates enforce.
Test actual argv/received prompt on initial and resumed children, retained history,
and a fake forbidden tool request denied before side effect. Remove one flag:
the receiver control must go red. No new real Claude turn is authorized here.

## Codex

Reuse the compiler's developer-instruction text and capability translation;
`.codex/agents/<slug>.toml` describes a subagent, not the top-level resumed chat.
Proposed watched app-server path: pass pinned developer instructions through the
version-bound thread start/resume configuration and verify effective configuration
before `turn/start`; unwatched exec needs an equivalent documented per-turn config
on exact resume. Generate/read the installed schemas/help before choosing fields
or flags; do not invent an RPC key or assume resume applies a new instruction.
If that schema cannot apply the persona without losing history, refuse that path.

The current compiler exposes only shell on/off (`features.shell_tool`), NOT an
arbitrary tool whitelist; sandbox/approval/MCP are inherited, not per-agent file
overrides. Full support needs a verified native inventory restriction or complete
Commandem mediation of every requested capability. Approval-request interception
alone cannot establish it. Until then say “Codex cannot enforce this persona's
tool limits” and refuse membership. Fake start/resume peers must witness the exact
instruction hash and effective inventory; a forbidden native and MCP call must
have zero effects. Dropped instructions, wrong session and missing restriction
must independently turn those controls red, including the unwatched route.

## Gemini headless and ACP (qualify separately)

Reuse the Gemini compiler's system-body and capability translation, but its
`.gemini/agents/<slug>.md` subagent file is not proof of top-level selection.
Headless proposal: use a version-verified top-level context/config overlay with
pinned instructions and a native restrictive tool inventory, then exact resume.
Keep original project/account session storage; never replace HOME or credentials
with an overlay that silently starts a new history. If the binary exposes no
safe top-level persona mechanism, refuse, rather than guessing a CLI flag.

ACP currently loads history with `session/load`, then sends `session/prompt`.
Proposed delivery: add a clearly typed owner-persona context block to that next
prompt (or a schema-verified configuration facility), without rewriting prior
history. This is instruction, not a system privilege. Use a verified provider
tool inventory and the shared permission dispatcher intersection. Require proof
that no unmediated tools or autoapproved path escapes; MCP lists alone do not
filter built-in tools. No broad config changes to the owner's Gemini settings.

For each route, a fake provider must read the context/config, see the same resumed
session and sentinel history, and attempt allowed/forbidden tools. Omit the context
or inventory restriction and require RED. Test direct native and ACP autoapproval
bypasses separately. Current Gemini watched/unattended admission still applies;
background mode cannot pretend a human is watching the ACP approval client.

## Antigravity

Reuse `compile/antigravity.go`'s body/tools translation and disclosed command
policy. It writes `.agents/agents/<slug>/agent.md`; top-level selection/loading
must be verified independently. Proposed next-turn path selects a pinned private
agent snapshot through a binary-verified main-agent facility, with exact
`--conversation` resume; if that combination is unsupported, refuse it.
Do not silently overwrite project agent files or assume a subagent file is loaded.
Native tools and existing hooks/approval mediation must enforce the intersection;
a prompt cannot enforce shell policy or unreported native tool execution.
Fake CLI must witness selected content, conversation and effective tools; attempt
forbidden write/shell through both approval and no-approval paths. Missing agent
selection or missing deny mapping must go RED. A reported ready event alone is
not proof of persona loading. Preserve all existing shell-floor/plan restrictions.

## Grok

`internal/agents/grokacp.go` currently refuses resume/subsequent turns and
unattended use, requiring a watching approval client. No Grok compiler exists in
the inspected compile package. Therefore Grok is **ineligible now**: “Grok cannot
yet retain history and enforce this persona in background.” Do not remove those
refusals as incidental Team wiring. A later separately qualified ACP adapter may
send pinned instruction context on the next `session/prompt` after exact load and
restrict native tools plus every permission route. Until real supported session
load/inventory contracts exist, that is a proposal, not an available mechanism.
Fake peers must prove unchanged session/history, context and denied tool effects;
current healthy refusals and a removed-admission-guard RED control gate slice 0.

## Local

The local compiler intentionally emits no file. Reuse dispatch-time
`localchat` system-prompt construction: append pinned persona to the project
context, preserving both (do not use the evaluation-only SystemPrompt override
to erase project directives), and keep ResumeID/history. Filter outgoing tool
schemas AND recheck the canonical allow-list in `handleLocalTool` before execution,
so a model guessing a hidden name cannot bypass it. Apply this to every local
route, including non-tool/plain chat; requested tools cannot be ignored there.
A fake OpenAI-compatible endpoint sees combined system/history plus exact tools;
a forged forbidden tool call has no effect. Removing either schema filter or
execution check must be detected independently. Existing local background-tool
admission is not lifted by this proposal.

## Muse

Reuse canonical definition validation/translators where compatible; no Muse
compiler exists in this source. MSP already resumes by exact `sessionId` and
checks workspace identity. Proposed next-turn delivery is an explicit persona
context block in the typed turn input, or a schema-verified configuration field;
never guess a new MSP field. Keep history via existing session/resume.
A full native tool inventory restriction and Commandem's approval intersection
are both required. Muse's own saved rules/judge may settle operations before
Commandem sees a callback, so approval handling alone is not full enforcement.
Until every path is demonstrably restricted, refuse Muse with that reason.
Use the pinned MSP fake to witness input/session and attempt approved, denied and
provider-preapproved tools; strip context or bypass the inventory and require RED.
No live Muse account turn is part of the prerequisite design.

## Slice 0 acceptance and evidence limits

Per engine AND transport, receipt records definition hash, exact session/history
witness, actual received instruction hash, translated effective tool set, allowed
healthy action and denied action with zero side effects. All negative controls
must discriminate, not just compile. Retained native configuration tests complement
fake receivers: a fake cannot prove a real provider honors its flags. Eligibility
requires version-bound native support evidence; live behavioral uncertainty stays
explicit and separately sampled only with owner approval. Unsupported engines
stay refused; a design for all engines is not a promise all launch in v1.
