# Crews slice 0: persona delivery and truthful grades

Design only, 2026-11-12, Mission `m-ff91ecf0`. [Crew design](design-teams.md).
Baseline main `91b0edc1c` contains `7e53f86b5`; it is no longer a future branch.
Crew is the UI name; proposed `team` verbs and template `kind = "chat"` stay.
Full persona is not a membership prerequisite. Harbor Plan/Claude, Build/Codex and
Review/Gemini can Open together with each route's actual grade and missing effect.
Invalid/unresolved requested slugs refuse, never silently select None.

## Four grades, not one Role-only label (E1-E4)

Reuse `internal/agents/personadelivery.go`, not another engine mapping. Wire grades
are `enforced`, `partial`, `instructed`, `unsupported`; keep vocab.json parity.
Use the seam's labels verbatim, including its route-specific explanation:
- `Persona: enforced.` means the stated tool restriction is engine-enforced;
  instructions remain model instructions. Name the verified subset and version.
- `Persona: partly enforced.` names exactly what is and is not limited.
- `Persona: instructions only, not enforced.` ONLY when text was delivered.
- `Persona: Role only. ... does not receive the persona's instructions or tool limits from Commandem yet.`
  Unsupported resume routes use the seam's `Persona: not applied.` / `not changed.`
  explanation instead; never claim instructions arrived when nothing was delivered.

Slice 0 surfaces are the existing tab chip, tooltip and ChatEvent. Future Open,
roster, Start and receipt reuse those labels when those surfaces are built, not a
new slice-0 UI prerequisite. Re-evaluate account/transport/session changes; a Gemini
key being removed must change the grade. Preserve a supported route's delivery.

## Ordinary chat evidence and engine matrix

`docs/data-persona-live-checks.md`: 18 live turns, six each Codex/Gemini/Antigravity,
ZERO Claude. Separate `/tmp/claude-persona-check/RESULTS.md`: seven Claude turns,
2.1.322, low effort/haiku, $0.0146 reported. These are retained other-lane results,
not tests run by this doc revision. Grades do not prove universal model compliance.

| Engine / route | Actual delivery and evidence | Remaining limit |
|---|---|---|
| Claude new session | Appended persona marker proved against no-persona control; restricted Write rejected as disabled; strict empty MCP contrasted with control | Tested built-in/MCP subset, not every capability; full seam gaps below still gate truthful full support |
| Claude exact resume, SAME creation persona | Original instructions persist; history recalled under same id; tool/MCP flags take effect on resume | Relies on the creation instructions persisting, NOT a replacement system prompt being applied |
| Claude persona SWAP by resume | FAIL: T4/T5 retain old marker, T7 no-marker control does not adopt replacement; history preserved | Partial; another lane is injecting a one-time instruction change and offering a new chat. Crew requires NEW member session, not swap |
| Codex app-server | New developerInstructions + measured thread/inject_items change; partial tools | Resume developerInstructions alone ignored; exec shell-off proof does not prove other built-in removal or compaction fidelity |
| Codex exec | Persona creation FAKE-PROVEN; exact-resume shell-off live-proven | Partial/unsupported on change; no silent new thread or arbitrary allow-list claim |
| Gemini API-key headless | Overlay swap kept 41 history entries; policy denied shell while allowing Write | Tested subset; MCP sentinel/name coverage unverified; creation and swaps still need full truncation/definition gates |
| Gemini API-key ACP | Overlay + exact session/load marker live-proven | No ACP tool deny/allow live pair; do not transfer headless tool proof |
| Gemini OAuth | Overlay failed before model with UNSUPPORTED_CLIENT | Unsupported/Role only on this route, never “instructions delivered”; API-key route bills that key |
| Antigravity | Creation --agent instructions and shell/write pair passed | Partial/creation-only; resume swaps A3/A6 FAILED, retention after generated-file removal and other tool names unverified |
| Local | Current text-only chat route does not deliver this persona | Unsupported; future by-construction schema filtering AND dispatch rejection, preserving ResumeID |
| Grok | Current adapter lacks persona delivery, resume/unattended use | Unsupported; future exact session context, tool inventory and permission mediation |
| Muse | No persona compiler/delivery or qualified unattended binding | Unsupported; future MSP next-turn context, exact resume, tool inventory and preapproval/judge mediation |

This table qualifies ordinary chat routes only. The background document has a
SEPARATE Crew-turn admission table. Live Gemini/Antigravity checks under yolo/
bypass cannot qualify the Crew non-bypass path. Opening tabs sends nothing.

## Claude creation-bound persona and gap closures

For Crews choose a persona BEFORE session creation. Freeze its definition hash and
exact session, project, engine/account, model and tool restrictions. Only sessions
with a proven matching creation record may join background; unknown/mismatched
records require an explicit new member session. NEW `teams.CreationBinding` records the definition hash ONLY on confirmed new-session
creation with the received persona bytes. A last-picked persona/PriorHash updated
after a resume is not a creation witness. Test that a failed swap cannot rewrite
the creation pin. No `@latest`, silent fork, hidden paid preparation turn or
swapping to another historical persona. The creation
prompt persisted on measured Claude resumes: `RunCrewTurn -p --resume` depends on
that stored prompt; it must not pretend its appended replacement was honored.
Reassert tools/MCP configuration each turn and verify session/hash at admission.

The separate three-turn swap re-check is owner-approved for its implementing lane;
no result exists here yet. Its possible success does not change Crew's creation-
bound rule without another reviewed change. Existing history remains available;
Start a new chat is an explicit alternative that discloses history does not migrate.

Required slice-0 closures, with a fake receiver RED by removing each fix:
1. `resolveChatPersona` already refuses an unresolved slug. Also refuse malformed
   existing project definitions rather than same-slug built-in fallback
   (`cmd/commandem/chatpersona.go:38-44`). Preserve the existing session.
2. Preserve tools.allow KEY PRESENCE. Explicit `[]` emits `--tools ""` (deny-all);
   absent key emits no tool-limit flag. Never infer unrestricted from empty output.
3. Existing patterns are dropped, NOT widened. `Bash(git status:*)` must never
   produce bare Bash. A dropped pattern downgrades grade to partial with its reason,
   or refuses; do not call narrowed-but-different behavior fully enforced. Unknown
   capabilities cannot silently disappear. Test matching/opposed shell commands.
4. Read-only removes Bash, Edit, Write, Task/delegates and outward write tools.
   Advice is not an enforced tool restriction. Assert the whole actual set.
5. Strict pinned empty MCP config applies at creation AND resume when none allowed.
   A declared MCP list needs a verified server/tool deny mechanism or partial grade;
   native preapprovals cannot bypass it. Help acceptance was not proof; retain the
   live strip contrast, including resumed T7 and the control's permission denial.
6. Refuse >32 KiB instruction bytes for BOTH Claude and Gemini, never truncate the
   last safety clause. Fake receiver must see exact hash/bytes and tool set.
7. Existing supported route behavior stays; grade/label on ChatEvent and chip/tooltip
   matches the seam, including route changes and unsupported nothing-delivered.
8. Exact resume preserves history/session and creation-persona hash. Unknown hash
   or changed persona refuses Crew admission before any turn; a fake resumed process
   must receive the expected flags but must NOT rely on new append-system-prompt.

Reuse validation, vocabulary and compatible `internal/agentdef/compile` translations;
a generated subagent file does not prove the top-level engine loaded it. Persona
never widens the floor. Reconcile Antigravity compiler write_to_file vs live write_file
before claiming parity. Provider/version updates require revalidation.

## Retained Claude validation criteria and results (E3)

The pre-registered discriminators now have measured results:
marker WITH/WITHOUT persona passed; denied Write vs writable control passed;
MCP control vs stripped creation/resume passed; unknown slug before spawn passed.
Same-session HISTORY passed, replacement PERSONA did not. T2's read-only wording
confounded denial; T3 removed that wording and still saw Write disabled. T7 ruled
out history anchoring by resuming a no-marker session with the replacement prompt.
MCP evidence is argv + contrasting observed calls/reports, not an init tool list
(the stream has none). No claim of coverage for every MCP server/tool or model.

Future fake gates pin exact same-session turn bytes, omission/empty allow-list,
pattern drop grading, malformed definitions, read-only set and 33 KiB Claude/Gemini
refusal. New real-provider work needs its own approved criteria; no extra live turn
is implied by these docs. Later slices extend Local, then each route's demonstrated
coverage, never silently downgrade an unsupported delivery into an instructed one.
