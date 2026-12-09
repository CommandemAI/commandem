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
  eight for Codex, four for every other provider; reuse them, never one per task).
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
  stays small. The Coordinator is a separate role. One lane holds it at a
  time (the Commandem build lane or a squadron lead), every client shows one
  current Coordinator, and it moves by handoff. The Admiral's persona files
  (`admiral.md`, the `commander.md` alias and `commander.toml`) say this in the
  same words, and a test keeps them equal. As self-serve `next`, the merge
  queue and the idle-lane trigger land, the Coordinator role shrinks. Do not
  merge the Coordinator into the Admiral.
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
| Known gaps and platform limits | `docs/known-limitations.md` |
