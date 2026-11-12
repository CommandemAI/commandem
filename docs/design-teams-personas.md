# Teams slice 0: truthful persona grades and the Claude seam

Design revision, 2026-11-12, Mission `m-ff91ecf0`. See [Teams](design-teams.md).
Decision 4 was replaced: full persona is not a membership prerequisite. Harbor's
Claude Plan, Codex Build and Gemini Review can Open together, before any spend.
An unsupported persona route remains Role-only, visibly labelled exactly
**instructions only, not enforced** in Open, roster, tab-chip tooltip and receipt.
Also show that persona text was not delivered where that is the actual result;
the label is not evidence of instructions reaching a provider.

Use the per-route grades from the built `personadelivery` seam: enforced,
partial, instructed, unsupported. A partial row names each missing restriction;
a Role-only row has the required label everywhere, including Start. Start shows
the recipient's weaker tool limits and that peers can delegate to those powers.
An unavailable background/resume transport can block Start for that independent
reason; missing full persona cannot block Open or cause a hidden fallback.
Invalid/unresolved persona definitions are errors, not implicit picks of None.

## Evidence baseline and engine matrix

Audit source is `ffd99ce82`; newer delivery source is `7e53f86b5` on
`agent/claude-4`, queued in batch 15. Its `docs/data-persona-live-checks.md` records
18 owner-approved turns (six each for Codex, Gemini, Antigravity), with controls
and negative results. These are the other lane's retained evidence, not new turns
run for this design. Live instruction compliance is not universal tool enforcement.

| Engine / route | Delivered mechanism and honest grade | What is still needed |
|---|---|---|
| Claude chat | Appended prompt plus `--tools`; full built-in restriction only after the gaps below close | Unknown/empty limits, read-only shell, declared MCP and truncation remain gates; strict empty MCP config accepted by help, not live-qualified |
| Codex app-server | New `developerInstructions`; changes by `thread/inject_items`. **Partial** limits | Resume field alone was ignored live; shell-off proved on exec, other built-in removal and repeated inject/compaction unverified |
| Codex exec | Persona creation supported; shell-off on exact resume proved live. **Partial** or Role-only on unsupported change | No silent new session to swap persona; no arbitrary per-tool list. Keep history and disclose/refuse the change, not the member |
| Gemini headless, API key | Overlay GEMINI.md swap preserved history; policy denied shell while allowing write. **Enforced in that tested subset** | MCP sentinel/name restriction and full capability coverage remain unverified; OAuth overlay failed before model work |
| Gemini ACP, API key | Persona through overlay and exact `session/load` proved live; policy wiring built/fake-tested | G6 tested persona text, not an ACP tool-denial pair. Disclose narrower live coverage and history replay; do not transfer every headless result |
| Antigravity | `--agent` and compiled agent file at conversation creation; shell/write limit proved there | **Creation-only/partial**. A3/A6 resume swaps failed. Keep history; never silently start a fresh conversation. File removal after creation and other tool names remain unverified |
| Local | Role-only/text path now; full by-construction tool dispatch is a later slice | Append persona to project context, filter schemas AND reject guessed forbidden tool calls at dispatch; preserve exact ResumeID |
| Grok | Role-only; no full persona delivery. Current adapter refuses resume/unattended use | Background transport/session history and permission behavior require qualification, independently of the Role-only label |
| Muse | Role-only; no persona compiler/delivery, unattended binding unavailable | MSP next-turn context, exact resume, native preapproval/judge bypass and tool inventory need verification |

Do not claim all engines “enforced”, all non-Claude engines “Role-only”, or only
Claude eligible. Grade the actual engine, account and transport at preview and
again at turn admission. Ordinary watched-chat proof does not qualify the NEW
per-turn Team path. Opening a Team is not background execution approval.

## Reuse and next-turn history

Reuse definition validation, capability vocabulary and compatible compiler
translations in `internal/agentdef/compile`; a generated subagent file is NOT
proof a top-level chat loaded it. Use `personadelivery*.go` rather than a second
mapping table. Surface its partial/unsupported disclosures instead of dropping
warnings. In particular, Antigravity's older compiler maps write differently
from the live `write_file` observation; reconcile that map before claiming parity.

Freeze definition hash, exact project/account/session and effective tools. Defer
live changes to the next idle boundary. Never `@latest`, fork, lose history or
spend a hidden turn to apply a pick. Codex watched uses the measured inject route;
exec resume changes that cannot preserve history remain explicit unsupported
changes. Antigravity does not swap persona on resume: keep its creation persona
or leave a pending change with a plain reason. No force-new-conversation fallback.
Provider self-updates or definition drift require revalidation, not inherited grades.

Gemini uses the API-key overlay route verified in the data document; do not copy
credentials or write global config. OAuth is not assumed to work because API key
worked. ACP history chunks around load must not be mistaken for the new answer.
A non-delivering path carries the Role-only label and its actual missing effect.

## Claude full persona: required gap closures (audit 5)

These are slice 0 gates, not a demand to rewrite newer fixes. At `7e53f86b5`,
`cmd/commandem/chatpersona.go:28-71` already errors on an unresolved slug; the
chat persona argv already includes strict empty MCP configuration when applicable.
Preserve and test those fixes. `personaArgs` still truncates over 32 KiB and
LimitDeclared needs explicit definition-key presence, not translated-list length.

1. An unresolved/invalid requested slug refuses the turn with its source/cause.
   No warning-and-continue, no None downgrade. Existing session/history stays put.
   A malformed existing project definition must not fall back to a same-slug
   built-in (`resolveChatPersona:38-44` currently ignores the project load error).
2. Empty `tools.allow = []` must mean deny-all, not an absent limit. Retain key
   presence through parsing, ChatPersona and argv. Reject an ambiguous older
   representation rather than treating zero translated tools as unrestricted.
3. Do not collapse `Bash(cmd:*)` into bare Bash or silently drop unknown
   capabilities. Reuse translations, but refuse an unsupported pattern unless a
   real hook/dispatcher faithfully enforces it. A narrower drop is not faithful
   full support. Test the exact allowed command and an opposed command.
4. A read-only persona removes write-capable shell, edits, writes, delegates and
   any outward tool path capable of those effects. Keeping Bash while saying
   read-only is not enforced read-only. Shell-command advice is not a restriction.
5. `--tools` controls built-ins, not MCP. When none are allowed, strict pinned
   empty MCP configuration must actually suppress discovery. A declared MCP
   allow-list needs a pinned server/tool inventory plus a verified deny gate for
   all excluded server tools; otherwise report partial/unsupported rather than
   full. Provider preapproved tools cannot bypass the gate. Help acceptance alone
   is not live proof. Never inherit ambient MCP availability silently.
6. Refuse oversized instructions rather than truncating their safety clauses.
   Prove the exact instruction hash and effective tool set on both creation and
   same-session resume. Pin policy independently; persona never widens the floor.

For background Claude, pass the same resolved persona through the NEW typed
RunTurn input before the final prompt; do not select a raw subagent file or
pretend `COMMANDEM_CHAT_PERSONA` already affects RunTurn. Keep the unattended wall,
per-turn dollar flag, timeout and account. A change must not enable standing grants.

## Validation and staged development

Slice 0 = Claude gap fixes plus grade/label plumbing on every visible surface.
Fake receivers capture exact persona bytes, argv/config and same-session/history
witnesses; attempt one allowed and one forbidden built-in, shell pattern and MCP
call. Unresolved slug, explicit empty list, unknown capability, overlength prompt,
read-only shell and native preapproval opposites must all discriminate RED first.
Dropping persona or its restriction must make its detector fail, not just compile.

Also gate Role-only labels in Open, roster, tooltip, Start and receipt, including
provider/account route changes. Preserve a supported persona's existing delivery;
the weaker-label decision does not justify removing it. A fake proves transport
and mediation, not model compliance or a real binary honoring flags.
Later slices: Local's by-construction path; close specific Codex/Gemini/Antigravity
coverage gaps and resume limitations; then Grok/Muse persona support. Every claim
stays per engine/model/effort/route/version. Further real-provider tests need
separate owner approval; none is launched by this design revision.
