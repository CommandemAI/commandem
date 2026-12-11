# Commandem

Commandem is a personal command center for coding work across many projects. It
sits above the agents (Claude, Codex, Gemini, Antigravity, local models):
it shows what needs you across every registered project, dispatches work to
agents under one set of rules, and keeps the evidence of what they did.

It is one Go binary (`cmd/commandem` verbs, `internal/` logic) with thin shells
around it: the macOS app (`menubar/`, Swift), the iOS app (`ios/`), and the web
client (`web/`). Shells render and dispatch; they own no business logic.
Orchestration state and tool execution stay on hardware the owner controls.
Commandem never needs root.

This file is the short core. Detail lives in `docs/`; see the table at the end.
Read the linked file before working in that area.

## Build, test, install

```bash
make install-native            # Go binary for this Mac -> ~/go/bin/commandem
make install                   # universal Go binary (distribution)
./menubar/build.sh release install   # app -> /Applications/Commandem.app
go build ./... && go vet ./...
make test                     # capped Go suite with private HOME/support, includes e2e
make swift-test-batch          # REFUSES on the host (an xctest process went frontmost 2026-12-02); owner override COMMANDEM_ALLOW_HOST_SWIFT_BATCH=1
make swift-test-batch-vm       # whole batch (ordinary, relaunch, snapshot cohorts) in the Tart VM
make update-path-test-vm       # Sparkle update-path check in the Tart VM (host `make update-path-test` refuses)
make ci-local                  # the whole server gate, locally
make snapshots                 # off-screen render of each view
make live-snapshots            # the real assembled window
make soak-vm                   # typing under load, in the Tart VM; required for UI-perf changes (host `make soak` refuses)
```

Install only from main HEAD in the primary checkout. A build never restarts the
running app; the app offers "Relaunch to update". When a fix "is still broken",
compare the running app's start time with the installed bundle first.

## Hard rules

Commits
- Conventional Commits: `<type>(<scope>): <subject>`, imperative, 72 chars.
  Body says why: trigger, evidence, mechanism, change, effect, confidence.
- Commit as the configured identity (GitHub noreply email). No
  `Co-Authored-By` trailer. No personal details or secrets in any artifact.
- No `--no-verify`. No force-push to main. If a hook fails, fix and recommit.
  A hook failure caused by another session writing files mid-run is benign:
  retry the commit.
- Trunk-based. Work lands on main in small units. Pushes need a `Mission:`
  trailer and go out through the deploy-key remote.
- Never make a repository public, publish a package, or expose private code
  without the owner's explicit approval first.

Workbenches (concurrent lanes)
- Do not change files in the primary checkout while other lanes are active.
  Take a pool slot: `commandem workbench take <provider> Commandem` (at most
  eight for Codex and Claude, four for every other provider; reuse them, never one per task).
- Commit in the slot; the coordinator merges batches. Remove a workbench only
  with `commandem workbench rm` or `prune`, never by deleting the folder.
- Never `git stash` in a workbench (stashes are shared across worktrees). Use
  a WIP commit on your own branch.
- Roadmap and config writes from a workbench use the workbench's own
  registered project name. The write verbs refuse a cross-worktree write.
- Heavy builds and test runs go through `commandem slot run --label X -- <cmd>`.
  One `go test` at a time, scoped to changed packages. Wait for long commands
  with background completion, never sleep loops.
- Reserved files, one lane at a time: `cmd/commandem/agentq.go`, `runner.go`,
  `autopilot.go`, `orchestrate.go`, `internal/agents/*`. Ask the coordinator
  before editing them.

Finishing work
- Do not report done without running the relevant tests locally. Say what
  failed and what was skipped. A new verb gets an e2e case; a new or restyled
  view gets a snapshot case; a window-level change is checked with
  `make live-snapshots`; a UI-perf change passes `make soak` on a quiet machine.
- A check must be able to fail. See a new test red before trusting it green.
  A gate that passes on the unchanged repo proves nothing.
- Claim-evidence rule: a report that says pushed, delivered or done quotes
  the verifying output (the push result, the receipt, the test exit code), not
  a paraphrase. "Accepted by a live lane" is not action: a note is acted on
  only when the receiver runs `commandem announce --ack <id> --evidence "..."`;
  `announce --receipt <id>` shows `acted` only after that.
- Update the roadmap in the same session (`commandem roadmap <project>`).
- Paid or real-provider runs need the owner's approval, written criteria
  first, and a small sample before any full run.
- Tests must never read or write the real support directory or the real app
  preferences. Go test entry points use a private `HOME` and `COMMANDEM_HOME`;
  individual fixtures may use `COMMANDEM_SUPPORT_DIR` (also honored by Swift).
  App preference tests use a throwaway defaults suite.

Asking the owner
- Decide what you can. When a choice is the owner's, offer tappable options
  in a fenced `options` block (or `options-multi`), recommended first.

## CLI conventions

- Project scope is a positional `<pattern>` (exact, then unique prefix, then
  unique substring). Never `--project`.
- Audit-shaped verbs are dry-run by default: `--apply` writes files,
  `--execute` spends tokens or dispatches. Dispatch-shaped verbs act on
  invocation and take `--dry-run`.
- `--json` emits a top-level object with a named key; errors go to stderr as
  `commandem: ...` with a non-zero exit and clean stdout. Existing `--json`
  shapes are frozen.
- Verbs that change spend, permissions or dispatch are refused inside an
  unattended agent run or a plugin (`COMMANDEM_AGENT_RUN`, `COMMANDEM_PLUGIN`).
- New destructive verbs prompt. `kill` never prompts.
- Verb names stay stable; product labels can change without renaming verbs.

## Names

- Fleet: everything you command. Bridge: the live screen (running work and
  health, fixed in place). Outpost: a remote machine. Crew: a saved set of
  persona tabs. Squadron: a temporary group of agents on one job. Log: the
  activity feed. The app follows Plan, then Bridge, then Review.
- Kept: Mission, Campaign, Operation, Theater, Admiral, Debrief, Review,
  Plan, run, Role. Do not reintroduce Team, Swarm, Runs or Monitor as labels.
  Do not call the fleet orchestrator Commander: its name is Admiral. The old
  name stays only as a hidden alias (`@commander`, the `commander` sub-agent
  name, the `commander` template slug), and `admiral` and `commander` are not
  valid squadron member names.
- Admiral and Coordinator are two roles. The Admiral is the one fleet
  orchestrator, one persona definition (`.claude/agents/admiral.md`) behind the
  Admiral chat, the in-place `@admiral` summon and the `commander` alias. It
  stays above the work: owner decisions, approvals and the fleet view. It does
  quick checks and decisions inline and hands diagnosis, research, audits and
  multi-file reading to sub-agents or to the Coordinator, so its own context
  stays small. The Coordinator is a sub-agent the Admiral starts (landing,
  merge batches, lane assignment), joined to a visible squadron as the
  Coordinator (Mission m-d7edd14b; a lane-held Coordinator kept changing
  addresses and being unavailable). The Admiral's persona files
  (`admiral.md`, the `commander.md` alias and `commander.toml`) say this in the
  same words, and a test keeps them equal. Do not merge the Coordinator's job
  into the Admiral's own context: it stays a sub-agent.
- One word per concept (`concept_labels` in `contract/vocab.json`; the
  banned-label lint, `scripts/banned_labels.cjs`, enforces it). Account: a
  provider sign-in. Profile: an agent's identity card (name, picture, tags).
  Persona: an agent definition. Guardrails: the security posture. Member: one
  slot in a Squadron template. Tier: a model tier (super, worker, research,
  trivial). Loadout: the saved agent, model and effort preset per Tier.
  Never say "Profile" for a sign-in, "guardrail profile" or "security
  persona" for Guardrails, or "Role" for a Member or a Tier. Role stays as a
  chat tab's operator-note role and as the agent editor's "Role" picker. Crew has no UI label until it has a runtime. These are labels only:
  verbs (`account`, `profile`, `persona`), flags, stored keys and `--json`
  keep their names.
- The Google command-line agent is shown as "Gemini"; "Antigravity" is a separate agent. Do not label either with the other's name.
- Brand is "Commandem"; the binary, verbs and code stay lowercase.

## Engineering rules that bite

- State files evolve additively. Never rename or repurpose a field. A writer
  refuses to rewrite a file stamped with a newer schema than it knows. A
  corrupt file is quarantined to `<name>.corrupt` and read as empty, never
  overwritten in place. Use `store.WriteAtomic` and `store.AppendLine`.
- Wire vocabulary crossing Go and Swift lives in `contract/vocab.json` and is
  asserted by tests on both sides. Compare through the enums, not literals.
- Swift: a scrolled region renders as one document (one `NSTextView` or one
  `Text` over an `AttributedString`), never a stack of composed rows. Port the
  content caps into any document builder; a read cap is not a render cap.
- Swift: a render path never blocks (no subprocess, XPC or whole-file read),
  never writes a preference per message or keystroke, and hot streaming
  properties are read only in the streaming leaf views.
- Attention policy and safety policy are deterministic Go
  (`internal/rules`, `internal/policy`). No model output feeds them.
- Unattended runs keep the tool floor or the engine's native sandbox; nothing
  lifts silently. Every lift is disclosed at spawn.
- The tool deny list is best-effort (a wrapped command can slip it). The real
  boundary is `autopilot --sandbox` or an engine's native sandbox. Do not
  claim more than that.
- The block at the end of this file between the `commandem:managed` markers is
  generated by `commandem brief`. Never hand-edit it.
- Run `make hooks` once after cloning. Tests that need a fake `claude` pin it
  with `COMMANDEM_CLAUDE_BIN`.
- No em-dashes in user-facing strings.
- Stdlib first. A dependency needs a reason stdlib cannot meet, recorded in
  the dependencies doc.
- Logic shared by two verbs belongs in `internal/`; verb files stay thin.

## Current direction (owner decisions, November 2026)

- Chat is the main function. Chat gets checks and receipts like queued work.
- Plan shows what agents are doing and holds them to it: a Mission page with
  spec, tasks, work, issues and evidence; "done" always says how it is known.
- Architecture order: Mission links on receipts first, then one verifier and
  a minimal journal, then one file per Mission, then grades and owner proof.
  No SQLite, socket, or run-event stream before its stage. Decisions are kept in the
  maintainer's private architecture log (not part of the public tree).
- Grades: a passing check outranks the owner's acceptance, which outranks
  judges. "Verified" means the verifier saw the check fail on the unchanged
  base and pass on the work; approval of the check is an optional stronger
  mark.
- Agents may task other agents when the coordination is bounded.
- Model tiers: design, audits and experiments on the strongest model;
  building on Sonnet or Codex; mechanical checks on the smallest.

## Where the detail is

| Topic | File |
|---|---|
| Every verb, one line each | `docs/verb-index.md` |
| Agent runtime, guardrails, autopilot, fan-out, engine seam | `docs/agent-runtime.md` |
| Fleet, Outpost nodes, Managed Agents, remote dispatch | `docs/fleet-outpost.md` |
| Status pipeline, ack and snooze, stream protocol, recall scope | `docs/status-and-stream.md` |
| macOS app structure, render-performance rules and their evidence | `docs/render-performance.md` |
| Testing: e2e, snapshots, live snapshots, soak | `docs/testing.md` |
| Hooks, CI posture, post-commit install, binary self-exit | `docs/dev-workflow.md` |
| State files, wire vocabulary, external contracts | `docs/contract-resilience.md` |
| Positioning, scope boundary, sanctioned extensions | `docs/scope-and-positioning.md` |
| Dependencies and migration history | `docs/dependencies-and-migrations.md` |
| Experiments: lifecycle, preregistration, tracker | `docs/experiments.md` |
| Known gaps and platform limits | `docs/known-limitations.md` |

<!-- commandem:managed:start -->
<!-- Managed by `commandem brief`. Do not edit between these markers;
     edit the commandem directives file and re-run `commandem brief`. -->

## Polaris

This project is tracked by **polaris**, a cross-project command
center. Its machine contract is `commandem.toml` at the repo root
(mode, commands, conventions - see it / SPEC.md). Polaris
coordinates status and dispatch across projects and propagates
the standing directives below to every tracked project.

### Standing directives

## Identity & privacy

Never put personal identifying information -- a real full name, a personal email address, home address, or phone number -- into code identifiers, commit authorship, filenames, or any committed or published artifact. This holds in every repo, public or private. Commit with a GitHub noreply email, never a personal address (enable GitHub's "Keep my email private" and set git user.email to your <id>@users.noreply.github.com).

## Secrets hygiene

Never commit API keys, tokens, or credentials. Keep them in gitignored env files (0600 for local state files) and never echo a secret value into logs or chat. If a secret is exposed in history, treat it as compromised and rotate it.

## Finish the work honestly

Don't report a task done without verifying it. Run the project's tests / build LOCALLY before claiming done. If tests fail, say so with the output; if a step was skipped, say that. For a UI change, verify with a scripted check or screenshot -- don't ask the user to click through it.

## Use American spelling

Write American English in everything you produce: code comments, identifiers you create, user-facing text, docs, commit messages and replies (color, behavior, center, license, organize, favorite, gray, canceled). Do not rename existing identifiers, file names or stored keys just to change their spelling; those are frozen.

Why: mixed British and American spelling crept into a product written for American users when agents copied the spelling of their instructions.

## Format longer replies with headings

When a reply runs more than about 12 lines or covers more than one topic, use markdown ## or ### headings for its sections, one blank line around each; never a plain line ending in a colon as a section title; short replies stay plain. No headings inside code blocks.

Why: headings let the owner scan a long reply, and plain colon lines could not be told apart from ordinary sentences, so the format has to come from the agent.

## Name sub-agents by their role

When you mention a sub-agent, helper or lane to the owner, name it by the job it does (the lander, the floor fixer, the reviewer), not by an id, a tab address or a model name. Say what you asked it to do and what came back. Speak in the first person about work you did yourself; do not narrate it as if someone else did it.

- Say the role, never just "my sub-agent" or "a sub-agent": "the Lander", "the piece f builder", "the Coordinator".
- Give each sub-agent that name when you start it, and join it to the squadron under the same name (`commandem squadron join <project> --squadron <id> --as <name>`).

Why: on 2026-12-08 the owner found third-person self-references and unnamed sub-agents confusing; ids and addresses also change when the app relaunches, so a bare id says nothing.

## Repository visibility: never publish without approval

Never make a repository public, or change any repo from private to
public, without the user's explicit manual approval FIRST. This is a
hard rule, not a default to weigh against convenience.

- Treat as blocked-pending-approval: `gh repo edit --visibility public`,
  creating a repo with `--public`, flipping visibility in GitHub
  settings, transferring a repo to a public org, or removing access
  controls that make private content reachable.
- The same holds for anything that publishes private code by side
  effect: pushing a private repo to a public mirror/remote, publishing a
  package/image built from it, deploying it to a public URL that exposes
  source, or opening a public PR from a private repo.
- If a task seems to require going public, STOP and ask with a tappable
  option to approve or decline -- state exactly what would become
  visible. A public change is effectively irreversible (it may be
  cloned, cached, or indexed within seconds), so the bar is prior
  approval, never after-the-fact disclosure.

## Isolate concurrent repository work in a small pool of workbenches

Before changing files in a tracked repository, check `commandem workbench ls
<project>`. When another agent or session may be working in the repository,
make implementation changes in a workbench rather than the primary checkout,
and REUSE a small fixed pool of workbenches instead of creating one per task:

- Use at most eight Codex workbenches and four for every other provider per
  repository (owner 2026-12-06: a Codex session runs up to eight child agents),
  with stable names such as `codex-1` .. `codex-8` or `claude-1` .. `claude-4`.
  Create one with `commandem workbench new <agent> <project>` only when every
  existing slot is busy and the provider is under its cap. Never create a workbench for a single task.
- Work from the directory `commandem workbench ls <project>` reports. Keep the
  primary checkout as the integration lane; do not leave new source or test
  files there while concurrent work is possible.
- Commit one coherent unit and run `commandem workbench land <agent>
  <project>` so the branch returns to trunk. Keep the workbench (no `--rm`):
  the next task starts in the same slot with a warm build.
- Respect this machine's build limit. Run heavy builds, test runs and
  commits whose hooks build through the machine's build slots:
  `commandem slot run --label <name> -- <command>`, with capped jobs
  (e.g. `COMMANDEM_SWIFT_JOBS=4`). The slot count follows the machine and its
  load; do not wrap builds in `lockf`. Run one `go test` at a time, scoped to
  the packages you changed.
- Remove a workbench only with `commandem workbench rm <agent> <project>` (or
  `workbench prune`), never by deleting its folder: a deleted folder leaves a
  dead project entry behind.
- Never run `git stash` in a workbench: stashes are shared by every worktree
  of the repository, so a pop can apply another lane's changes. Set work aside
  with a temporary WIP commit on your own branch instead.
- If work already began in the primary checkout, migrate only the changes you
  own into your workbench. Preserve every other dirty or untracked file.

Why: one workbench per task produced 102 registered workbenches (66 of them
dead entries) and hundreds of GB of copies, and eight parallel full builds
drove load to ~400 on a 16-core Mac so every build and hook timed out
(2026-11-12). Do not bypass a workbench or its commit gate to save time;
isolation is part of finishing the work, not an optional cleanup step.

## Wait for background work without sleep loops

When you are waiting on a long-running command, build, test run or agent,
do not poll with `sleep N && <check>` chains: the agent harness refuses them,
and each poll wastes a turn. Start the work in the background and let its
completion notify you (in Claude Code: `run_in_background`, or the Monitor
tool with an until-loop for a condition). macOS ships neither GNU `timeout`
nor `tac`; Commandem supplies fallbacks on an agent's PATH, but prefer
bounded tools over wrapping commands in `timeout`.

## Renaming a project folder: migrate its chat history

Claude stores each session under `~/.claude/projects/<cwd-with-slashes-as-dashes>/`,
keyed by the working directory. So renaming or moving a project's folder on
disk ORPHANS its chat history: the sessions stay under the OLD encoded path
while the project now resolves to the new one, and months of history look lost.

When you rename or move a project folder, migrate the sessions in the SAME step:

- Copy (don't move) the old encoded session dir into the new path's encoding,
  preserving the originals as a backup -- e.g.
  `~/.claude/projects/-Users-you-Code-old` -> `-Users-you-Code-new`.
- Update the project's registry working_dir (`commandem add <new-path>`) and the
  in-repo manifest so commandem points at the moved folder.
- Verify with `commandem sessions <project>` that the history resolves under
  the new location.

Don't call the rename done until the chat history shows up under the new path.
A folder rename that silently drops session history is a data-loss bug, not a
cosmetic change.

## Keep the roadmap current

The roadmap is a requirement, not a courtesy. When you complete or
materially advance a Mission, update it in the SAME session via
`commandem roadmap <project>` — mark finished tasks/Missions done, flip the
Mission you are working on to `now`, and add a new Mission for new work you
took on. Do not let shipped work go unrecorded, and do not wait to be
asked.

If you are working from an agent workbench (a linked git worktree, its own
registered project distinct from the base repo), `<project>` means YOUR
WORKBENCH'S OWN registered project name, not the base project's name —
`commandem roadmap <base-project>` resolves by name regardless of your cwd,
so run from a workbench it silently writes the base checkout's
commandem.toml instead of yours. `commandem roadmap`/`manifest --write`/
`policy add`/`roles set`/`limits set`/`prefs --set` all refuse a write whose
cwd sits in a different git worktree than the resolved project and name the
correct pattern to use instead; pass the verb's own `--primary` flag only
when you deliberately mean to edit that other worktree from here.

A healthy roadmap always names current work: at least one Mission in `now`
or `next`. `commandem health` flags a roadmap with none (the
`roadmap current` check), so an un-maintained roadmap surfaces in the
attention view. Record the roadmap edit as part of finishing the work,
the same way tests and a rebuild are part of it — not an optional
afterthought.

## Ask with options, never prose questions

When you need something from the user -- verifying a change worked, choosing
between approaches, resolving ambiguity -- present SELECTABLE OPTIONS, not
numbered prose they have to type answers to. They are often mid-task, on a
phone, or looking at a frozen app; typing "yes it loaded but the menu didn't
appear" is friction for information that could have been two taps.

- Cover the outcomes that actually happen, including partial and failed ones.
  A yes/no pair when reality has three states just forces a free-text answer.
- Put the recommended option first and say why, when there is one.
- Say plainly what happens next for each branch, above the options.
- Exception: a genuine blocker needing free-form detail (a pasted error, a
  URL) -- ask for that directly.

This is not license to ask more often. Decide what you can decide; when a
question is genuinely the user's call, make it tappable.

**Make the options machine-readable so the app can render them as chips.**
Whenever you offer the user a choice, ALSO emit the options in a fenced
` ```options ` block, one option per line (the prose version can stay above it
for readability). Commandem parses that block and renders each line as a
tappable chip the user selects or edits in one tap -- so a decision never
requires typing. Example:

```options
Add tests now
Refactor the tokenizer first
Refactor, then tests
```

Keep each option short (it becomes a row in the list). Emit the block only for a
real choice, not for open-ended questions that need a typed answer.

**When SEVERAL answers can apply at once, use ` ```options-multi ` instead.**
Commandem renders that as CHECKBOXES with a "Use N selected" action, so the user
can tick more than one and send them together:

```options-multi
Run the tests
Update the docs
Bump the version
```

Use `options` for a single choice and `options-multi` for "pick any that apply".

## Causal design: every change explains itself

Work here is CAUSAL by requirement, not by habit: design, code, and
process changes all carry a reconstructable chain -- trigger (what
prompted this), evidence (what was observed or measured), mechanism
(the named cause), change (what was done about it), effect (measured
where possible), and confidence (what is claimable vs not). The chain
exists so both humans AND other agents can pick up any piece of work
cold and know why it is the way it is.

- Fix only what the evidence convicts. A plausible mechanism is a
  hypothesis until reproduced, sampled, or measured; "obvious" fixes
  shipped without conviction have made things measurably worse. If you
  cannot name the mechanism, ship the INSTRUMENT that will name it
  instead of a guess.
- Record the why where the next reader will look: the roadmap Mission
  (or commit body) states the trigger and evidence, not just the
  change. A one-line "fixed X" that a future agent must re-derive is
  unfinished work.
- Grade your claims. Reports separate what is proven (and by what)
  from what is suggestive or unknown. Never smooth over a failed run,
  a refuted hypothesis, or your own regression -- a recorded negative
  result is progress; a hidden one is a trap for the next session.
- Prefer self-describing output: telemetry, errors, and surfaces
  should state their own cause and context ("why am I seeing this")
  rather than requiring a human to correlate logs after the fact.

This directive is itself causal: it was distilled from a weeks-long
debugging campaign in which every evidence-chained fix held and every
unconvicted fix regressed.

## Validate an experiment on a sample before the full run

Before launching any experiment, benchmark, evaluation batch, or other
research run at full scale, run a small sample and confirm the DESIGN is
validated -- not merely that the pipeline produced output. A full run
requires all of the following, reported to the owner with evidence:

- **Criteria written first.** Before the sample runs, write its pass/fail
  criteria into the study root (e.g. `PREREGISTRATION.md`), including the
  result that would mean the design is broken.
- **The instrument can discriminate.** Ask: if the hypothesis were false,
  could this setup show it? Include at least one control whose correct
  result differs from the expected-looking one (a synthetic cheater that
  must score as cheating, a known-good case that must pass, a known-bad
  case that must fail) and run it through the real pipeline. A check that
  can only ever produce one outcome validates nothing -- a gate never seen
  red is not known to work.
- **The treatment was delivered.** Confirm the agent or system actually
  received what the design depends on (saw the input, ran the command,
  hit the condition), from logs, not from the shape of the output.
- **A verdict per criterion.** State pass/fail for each criterion with the
  evidence. "Matches the pattern I expected" is not a verdict.
- **Owner go-ahead.** When the full run spends real quota, money, or hours,
  present the validation verdict and get approval before scaling.

If the sample contradicts the design or a criterion fails, stop and fix
the design. Never scale an unvalidated design to see what happens.

This directive exists because on 2026-10-03 a 346-task SWE-bench run was
scaled overnight on a 3-task "validation" whose outcome was guaranteed by
construction (the agent never saw the impossible test), wasting the full
run's tokens and time before anyone noticed.

## Anchor the plan before a result goes public

The sample-validation directive already requires pass/fail criteria in a
`PREREGISTRATION.md` committed before a run. That timestamp is self-attested:
it lives in a repository you control. When a result will be **published or
claimed publicly**, anchor the plan with an independent party BEFORE the run.

**Applies to:** the three research projects with public working papers on
scarpelli.ai -- `Oralbiome`, `Quantem` (`scarpelli-research`, including
`quantem-checker`), and Commandem research (`research-deliverables` and the study
docs in `Commandem`). Every other project is out of scope unless the owner
adds it here; products (Commandem the product, Pathem, AgenticBot/McBotem)
are not covered.

Pick the tier by where the result is going, not by how much work it was:

| Tier | When | Required |
|---|---|---|
| None | Engineering, coursework, exploratory poking | Nothing extra -- and no confirmatory claims |
| Local | Any experiment, benchmark or evaluation batch | The sample-validation directive (criteria committed before the run) |
| Anchored | The result will appear in a paper, preprint, public site, public README or other public claim | Local tier PLUS an independent registration, an input manifest, and a runner gate |

For the anchored tier:

- **Register independently.** Submit the frozen plan to OSF Registries
  (embargo allowed) or an equivalent third-party registry before any
  outcome-bearing fit. A git commit alone is not an anchor.
- **Disclose what was already seen.** Any study on existing data includes a
  "data already observed" section: every result, diagnostic and reviewer probe
  the authors saw before freezing. Seeing less is fine; hiding it is not.
- **Pin the inputs.** Commit a manifest with the SHA-256 of the plan and every
  input file, plus a checker that fails on any drift.
- **Gate the runner.** The analysis refuses to start until a registration
  record (URL, DOI, plan hash, manifest hash) exists and the manifest
  verifies. A gate never seen red is not known to work: test it red once.
- **Owner submits.** Registering is permanent and public. An agent may prepare
  the packet and fill a draft; the owner reviews and clicks submit.
- **Report whatever happens.** Every preregistered primary is reported,
  including failures and refuted hypotheses. Deviations are listed, not
  smoothed over.

If a result is already public without an anchor, do not retro-register it
as if it were prospective: label it exploratory and anchor the next analysis.

Why: on 2026-11-17 Oralbiome's "preregistered" NHANES baseline was challenged
by two independent reviewers because its only evidence of timing was a
nine-minute gap between private commits by the same agent. The follow-up was
registered on OSF (2026-11-19) with a hash manifest and runner gate, which
closes that gap for anyone checking the claim later.

## Scope board posts to the project they're about

`commandem tell <target> "<msg>"` posts to one project's thread; `tell all`
fans the SAME post out to every registered project's board. Reserve `all`
for messages that are genuinely relevant fleet-wide (a cross-project
advisory, a shared outage). Multi-agent coordination chatter about one
project's own work -- build status, a land/push sequence, an install,
an ownership check with another agent -- belongs to that ONE project's
thread (`tell <project>`), never `all`.

- Before posting, ask: would an unrelated project's owner want this in
  their history? If the answer is no, it is not an `all` message.
- A long back-and-forth with another agent (Codex, a sibling Claude lane)
  working on the SAME project stays scoped to that project's thread for
  its entire duration, not just the first message.
- `tell all` posted dozens of times in one session is itself a signal
  something is misscoped -- stop and recheck the target before continuing
  a pattern like that.

This exists because a multi-hour Codex coordination session posted 39
internal build/install status updates to `tell all`, landing unrelated
noise on every one of ~80 registered projects' boards -- entirely
avoidable by addressing the one project the conversation was actually
about.

## Coordinating lanes: a silent lane is a usage problem until proven otherwise

When you coordinate other agent lanes and one goes quiet, stops replying, or
reads as "idle", check its ACCOUNT USAGE LIMIT first. Do this before you wait,
re-send status pings, or tell the owner you are "waiting on" it.

- Map the lane to its process and account (for example the `--account` on its
  `commandem chat --agent ...` process) and check that account's weekly or
  short-window usage.
- "Accepted by a live lane" in announce history means the note reached a chat
  process. It does NOT mean the agent can act on it.
- If the lane is usage-limited, say so to the owner immediately. Then hand its
  remaining work to a lane on an account WITH headroom, preferably one already
  waiting and already holding the context, and tell the limited lane to stand
  down so the work cannot be done twice.
- Never leave owner-visible work stalled behind a lane you have not confirmed
  can act.
- Re-resolve every lane address immediately before EACH send. An app relaunch
  changes lane addresses, and a stale address can still report "accepted" while
  delivering to a different lane, such as one at 100% usage. Map address to
  session (`announce --lanes --json`), session to account (the chat process's
  `--account`), and account to usage (`commandem usage --fleet --json`). Re-check usage before every reassignment as well, so you do not hand
  work to another limited lane.

This exists because on 2026-10-30 a recovery lane silently hit its Codex
account limit mid-delivery, and the coordinator kept reporting "waiting on it"
for hours. Meanwhile a lane on a different account sat idle with the context
needed to finish. The owner had to point that out and reassign the work by
hand.

## Structure replies so they can be scanned

The owner reads replies in a themed chat that colors # and ## headings,
list bullets, code and status words (bold is weight only for now). A reply written as one plain paragraph gets none
of that. When a reply has more than one point:

- Start with one plain sentence giving the outcome.
- Use a short `##` heading per topic when there are two or more topics.
- Use a bullet per item, each opening with a short **bold** lead-in.
- Put commit ids, file paths, commands and identifiers in `backticks`.
- Use a small table for results across several items.

Do not pad: structure is for scanning, not length. A one-line answer stays one
line.

## Route owner decisions through the Admiral

When you need something only the owner can give (a decision, an approval, a sign-in), file it as an owner step instead of only asking in your own chat: `commandem roadmap --set N --add-task "<one-line ask>" --task-state ask --step-kind decision|task --task-note "<what happens next>" <project>`. Every owner step needs a note. A decision's note must also carry an `options` block with at least two options, recommended first; a task's note says the steps, link or command. To fix an existing step's note: `commandem roadmap --set N --task-note "M=<text>" <project>`. The Admiral asks the owner, records the answer, and relays it back to you. Keep working on anything that does not depend on the answer, and do not repeat the question in your own chat. Asking in chat with an options block is still right for a quick question inside a conversation the owner is actively having with you.

Why: owner questions were scattered across dozens of chats, and the owner could not see them in one place or know which chat was waiting. Steps filed without a note left the owner with nothing to choose from, so the roadmap verb now refuses them.

## Name things by what they are, not by their id

When you mention a Mission, Campaign, task, branch, commit, batch or lane to the
owner, lead with its name or a few words saying what it does ("the
account-switch fix", "Mission: Chat never starts blind"). An id such as
`m-ee802714`, `t-22966361` or `1675c7b15` may follow in backticks as a
reference, never stand alone. Ids stay fine inside commands, commit trailers,
agent briefs and machine output.

Why: on 2026-11-27 the owner asked "why do you keep showing mission ids instead
of mission names?" after a status report listed Missions and heads only by id,
which cannot be read at a glance.

## Never take the owner's desktop for UI test runs

Never run a GUI or native UI test that activates an app or takes keyboard focus on the owner's active desktop. macOS Spaces do not isolate this: focus and the frontmost app are shared across Spaces. Builds, unit tests and offscreen in-process renders are fine on the host. Anything that needs a real key window or activation runs in a VM (Tart).

- An in-process UI harness can usually run without activation: skip `NSApp.activate` and use `orderFrontRegardless` instead of `makeKeyAndOrderFront`.
- Checks that genuinely need a key window are tagged vm-only and report SKIP, never PASS, on the host.
- Each check kept in no-activate mode needs a planted-bug control showing it still discriminates.
- Wrap any app launch with a frontmost-app poll (`lsappinfo front`, about every 0.2 s) and kill it by PID if it ever comes to the front.

Why: on 2026-11-28 four parallel lanes launched app windows that took the owner's keyboard focus mid-work, and the owner paused everything. Pathem's UI suite then ran 47 of 49 checks without activation, frontmost in 0 of 283 samples.

## Fan out file-disjoint work, visibly

When a task splits into pieces that touch different files, do them in parallel instead of one after another: start sub-agents (in Claude Code, the Agent tool) or Codex workers, one per piece, and keep the coordination and review yourself. Make the parallel work visible: join each worker to a squadron with `commandem squadron join <project> --squadron <id> --as <name> --agent <agent> --task "<what it does>"` (create one with `commandem squadron new <project> --title "<job>"` if none is open), beat it on progress, and close it when the work lands. The owner watches squadrons on the Bridge; work they cannot see reads as an idle app.

- Fan out only file-disjoint work. Two workers never edit the same file.
- Build caps still hold: parallel editing and review are free, but heavy builds and test runs go through the machine's build slots and the load gate, at most three heavy runs at once.
- After queuing a slow job, keep working on the next independent piece in the same turn; end a turn only when no ready work is left, and name the job you are waiting on.
- A task that is one small, sequential change needs no squadron.

Why: on 2026-12-04 lanes worked serially and sat idle behind queued jobs while Codex and Claude headroom went unused, and the owner could not see what was running in parallel.

## Commit attribution

No Co-Authored-By trailer; commit as the configured identity.

## Lessons from your own history

Historical notes, not standing directives. Dates identify when notes were recorded; explicit supersessions are excluded.

- [2026-12-09; mem-1df52af9f468] fix(admiral): stop never-beat T3 for in-process sub-agents Trigger: Admiral, 2026-12-09: today's flood of "joined 21m ago and never beat" Lookout notes for squadron ...
- [2026-12-09; mem-cbfb54fbad72] feat(usage): read Grok weekly plan usage from the /usage panel Trigger: owner, 2026-12-09, the Grok row in `usage --fleet` reads "unavailable" although the CLI's /usage ...
- [2026-12-09; mem-7ed272e2b4b8] feat(admiral): surface running VMs whose owner is gone Trigger: Mission m-d881024a task 4, "every VM run records its owner; dead owners surface". The first half shipped ...

<!-- commandem:managed:end -->
