# Swarm agent teams: source readiness review

Reviewed 2026-11-09 at source `661f8cedb442792775c3c36a0ffa9da717b803b5`.
This is a source review, not a test result or execution approval.

## Trigger and scope

The owner requested another useful task while the interaction soak cannot run
on the busy machine and the orchestrator is unavailable. The queued request is
“let swarm templates assign Agent Builder definitions per worker (teams of custom agents)”.
The existing design, `docs/design-swarm-agent-teams.md` section 12a, already
records approval of its eight design recommendations and preview units U1–U4.
Execution units U5 onward and a paid provider canary remain unapproved. This
review adds no execution authority and does not repeat that completed design.

## Finding: template defaults can outrank a worker definition in preview

**Medium, confirmed by source trace; not reproduced by a fresh runtime test.**

Section 4.1 of the approved design orders routing values as worker-explicit,
definition, template routing defaults, then role defaults.
`cmd/commandem/swarm_template.go:435` starts each row with template routing and
merges worker-explicit fields into it. The call at line 452 passes both this
merged route and a separate worker-explicit route to definition resolution.
`cmd/commandem/swarm_template_definition.go:68` constructs `ProjectContext` from
the merged route's agent/model/effort rather than the separate explicit route.
`internal/agentdef/project.go:95` and line 109 consequently treat a template
model or effort as a worker override. The projection can label it “overridden
by worker” even though that worker never supplied the field. Role and account
already use the separate explicit route at definition resolver line 72.

Example: `[routing]` sets Claude and `model = "sonnet"`; a worker names
`definition = "project:reviewer"`, supplies no model, and its definition sets
Claude and `model.id = "opus"`. The documented effective model is `opus`;
the current projection selects `sonnet`. The same data flow affects effort.
A different template-default engine can also enter the explicit-engine
conflict check; its exact expected behavior should be specified in the same
regression table rather than silently changing conflict policy.

**Effect:** the displayed proposed configuration and its plan digest may
represent different precedence from the approved design. This is not evidence
that a provider received the wrong model: definition execution is refused.

**Smallest proposed repair, after the appropriate development authorization:**
keep worker-explicit fields distinct through projection; choose definition
values before template fallback defaults; keep engine conflict rules explicit.
Do not merely swap the context argument without also checking how empty
projected model/effort inherit template defaults. No repair is included here.

## Existing boundaries observed in source

| Boundary | Source evidence | Claim limit |
| --- | --- | --- |
| Definition execution is unavailable | `cmd/commandem/swarm_template.go:573` refuses before policy pin, health checks, confirmation and dispatch | Source path observed; not a new live refusal test |
| Preview says execution is unavailable | `cmd/commandem/swarm_template_definition.go:118` sets false and an explicit boundary | Projection is conditional wording, not provider delivery |
| Unknown engine is disclosed | Definition resolver lines 56–66 does not guess an engine | Role-default dispatch parity is still future work |
| Exact definition bytes are pinned | `internal/agentdef/resolve.go:169` onward computes a SHA-256 pin | A digest is not execute-time drift enforcement |
| Empty rendered references refuse | `internal/swarmtemplate/render.go:94` onward | Existing source and fixtures read; not rerun |
| Ambiguous feature combinations refuse | `internal/swarmtemplate/template.go:255` refuses loadout plus definition, then decompose | No new loadout execution or arbitrary resolver fallback |
| Safety fields cannot silently authorize execution | Project projection classifies unsupported restrictions; outer execution refusal applies to every definition | No proof of real engine tool-floor enforcement |

References are explicit `project:<slug>` or `library:<slug>[@N]` today. This is
separate from approved project > theater > global > built-in `@loadout`
shortcut resolution described in `docs/design-account-aware-scheduling.md`
section 4.1.d. Do not reinterpret explicit definition references as implicit
shortcuts or add a second precedence implementation. Any future bridge should
resolve a shortcut once, retain its provenance, then pin definition bytes.

## Preregistered follow-up controls (not run)

The first two cases must fail under the current implementation and pass after
a precedence correction; the remaining cases prevent an unconditional
“definition wins” repair from appearing correct.

1. Template model differs from definition model; no worker model: definition wins.
2. Template effort differs from definition effort; no worker effort: definition wins.
3. Worker model/effort differ from both: worker wins with truthful attribution.
4. Definition omits model/effort: template defaults survive.
5. Explicit worker engine conflicts with definition engine: refuse.
6. Template-default engine differs from definition engine: assert the documented
   fallback/conflict decision explicitly before changing product behavior.
7. No-definition preview retains its existing golden bytes and revision.
8. Every definition-bearing `--execute --yes --json` attempt still refuses with
   no provider marker, run/swarm record, health-check execution or worktree.

Use the real template compiler/preview fixture for these cases. Pure Project
unit tests alone cannot distinguish merged defaults from worker provenance.
Existing fixtures to extend are `TestSwarmRunPreviewShowsDefinition`,
`TestSwarmRunRoutingDefaultDefinition`, `TestSwarmRunPreviewConflictsAndMissing`,
and `TestSwarmRunExecuteRefusesDefinition` in
`cmd/commandem/swarm_template_definition_test.go`.

## Next handoff

Review this preview discrepancy before reopening execution development.
U5 still needs preview-to-execute revision binding, followed by evidence for
adapter narrowing, task-preamble delivery, persistence/contracts and per-engine
floors. No real provider turn, paid canary, policy change, test, build, app
launch, install, land or push was performed for this review. The interaction
soak remains pending independently; no pass is inferred from this work.
