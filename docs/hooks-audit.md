# Hooks audit (2026-08-09)

Owner ask: "do an analysis of our hooks. are there any that can be improved
or created?" This is the analysis; decisions come after. Every judgment below
is either measured on this repo/fleet today or cites the context-measurement
data (docs/measure-analysis-2026-08.md). The governing lesson from that data:
instruction-shaped directives measure INERT, deterministic enforcement is the
lever that works -- so where a convention matters, the question is whether a
HOOK should enforce it, and the answer is decided by measured frequency and
cost, not principle alone.

Effort scale: S = under an hour, M = half a day, L = a day or more.

## Verdict table

| # | Hook / gap | Verdict | Why (one line) | Effort |
|---|---|---|---|---|
| 1 | pre-commit: gofmt / go vet / go mod tidy | KEEP | Fast, deterministic, catches real drift; no measured friction. | -- |
| 2 | pre-commit: go test ./... | IMPROVE (option) | 19.9s warm is the whole parallel-session stash-race window; `stages: [pre-push]` shrinks it ~7x, tests still gate every push. | S |
| 3 | pre-commit: swift test (menubar) | KEEP | Already `files: ^menubar/.*\.swift$` scoped -- measured Skipped on a Go-only commit; the "wasteful?" concern is already solved. | -- |
| 4 | post-commit rebuild + install | KEEP + IMPROVE | Sound design (mid-rebase skip, debounced swift builds); one gap: a failed `make install` only warns on stderr -- notify like the swift path does. | S |
| 5 | pre-push roadmap binding (new) | KEEP | Shipped 67db3fe: e2e-proven (7 scenarios), 44ms on a 30-commit range, self-compliant first push. | -- |
| 6 | PreToolUse chat permission hook | KEEP | 105 LOC, fail-closed by construction, contract-pinned to claude 2.1.50 with a documented symptom map; re-verify on upgrade (existing doctrine). | -- |
| 7 | commandem post-commit memory capture | IMPROVE (distribute) | Installed in 1 of 43 fleet repos -- "the moat populates by default" is true in exactly one repo. See G3. | -- |
| 8 | check_command / links_check_command | KEEP | The right model: the repo exposes the hook, commandem owns the cron -- G2/G3 should copy it. | -- |
| G1 | commit-msg Conventional Commits validator | REJECT | Measured 1 violation in 200 commits (`build:`); a validator buys 0.5% and costs a failure mode on every commit -- fix the doc drift instead. | (1-line doc fix) |
| G2 | Fleet roadmap-binding via `health --apply` | CREATE | The queued next step (phase 115's note names it); health already has the check+fix pattern (`pre_commit_hooks`); distributes the enforcement the 41-repo brief directive measurably could not. | S-M |
| G3 | Fleet memory-capture hook via `health --apply` | CREATE | 1/43 coverage measured; distribute a minimal capture-only hook (NOT this repo's rebuild half); rides G2's mechanism. | S |
| G4 | pre-push soak gate for menubar/ changes | REJECT | `make soak` is 90s (SOAKSECS default) PLUS a debug swift build, per push -- keep soak as the documented pre-ship bar, not a gate. | -- |
| G5 | secret-scan pre-commit | CREATE | Enforcement where the secrets directive could not be measured to help; FP cost measured at 7 hits, all test fixtures in 2 files -- a 2-entry allowlist. | S (+M fleet rung) |
| G6 | post-checkout / post-merge rebuild | REJECT | Zero merge commits in 1,301 (trunk-based holds perfectly); the mid-rebase skip already prints the fix; AppUpdateWatch names staleness app-side. | -- |

## 1. Inventory

Three hook families exist in this ecosystem:

**Git hooks, this repo.** The framework-managed pre-commit
(.pre-commit-config.yaml: go-fmt, go-vet-all, go-test-all, go-mod-tidy,
swift-test-menubar), plus two hand-installed hooks under `make hooks`:
scripts/git-hooks/post-commit (memory capture + rebuild/install the artifact
a commit changed) and scripts/git-hooks/pre-push (the roadmap-commit binding,
shipped today, 67db3fe).

**Commandem's own hook surfaces.** The PreToolUse chat permission hook
(cmd/commandem/chathook.go -- claude spawns it per gated tool call; it
forwards to the proxy socket and fails closed on ANY error); the
`commandem post-commit` memory-capture verb (invoked by the git hook above,
also installable standalone via `post-commit --install`); and the
manifest-declared per-project hooks (check_command, links_check_command,
deploy_command) where the repo exposes the command and commandem owns the
scheduling.

**Distribution machinery.** internal/health already carries the pattern the
fleet gaps need: a `pre_commit_hooks` check with an auto-fix that runs
`pre-commit install` (health.go:205, health.go:1173). Nothing distributes
the post-commit or pre-push hooks yet.

## 2. Existing hooks, judged

### post-commit (rebuild + install) -- KEEP, one small IMPROVE

Failure modes examined:

- **Mid-rebase/merge:** skips with a printed instruction ("run make install
  after"). Correct -- replaying N commits must not fire N builds. Nothing
  rebuilds when the rebase lands, but the next ordinary commit does, and the
  skip names the manual fix. Acceptable.
- **Broken build on a normal commit:** prints a WARNING to stderr and the
  commit succeeds. Correct that the commit is not held hostage -- but the
  residual risk is the nine-hours class: the stale binary keeps running and
  AppUpdateWatch stays SILENT (it flags a *newer* installed binary, not a
  *failed* install; the binary mtime never moved). The stderr warning is the
  only signal and scrolls away. **Improve (S): on a failed `make install`,
  post the osascript notification the swift-build path already posts on
  failure.** Parity, ~3 lines.
- **Parallel sessions:** the swift path is properly debounced (mkdir lock +
  pending flag -- a burst of commits coalesces to sequential builds). The Go
  `make install` path is synchronous and un-serialized: two parallel sessions
  committing Go changes race two `go install`s. Go's build cache locks
  internally and the install replaces the binary whole, so the worst case is
  wasted work, not corruption. Acceptable as-is; recorded so nobody
  rediscovers it.
- **Memory capture is best-effort by design:** `command -v commandem` skips
  silently when ~/go/bin is off the hook's PATH (e.g. a commit spawned from
  a GUI context with launchd's minimal PATH). Fine for a best-effort capture;
  worth knowing when asking "why didn't that commit record a memory".

### pre-push roadmap binding -- KEEP

Shipped today (67db3fe): refuses a feat/fix/perf push that neither updates
the managed [[phase]] block nor carries a valid `Phase: <n>` trailer.
Dependency-free, e2e-proven across 7 scenarios (refusal text, block-edit
pass, valid/invalid trailer, exempt types, manifest-less repo, escape-hatch
disclosure), measured 44ms on a 30-commit range against the <100ms budget.
Its natural next step is G2.

### .pre-commit-config.yaml -- two findings

**swift test on Go-only commits is NOT wasteful** -- the concern is already
solved in config: `files: ^menubar/.*\.swift$` plus a swift-on-PATH guard.
Observed today: a Go-only commit reports "(no files to check) Skipped".
No change.

**go test ./... is the stash-race window.** Measured 19.9s warm (build-cached;
cold is minutes). The known-benign parallel-session failure documented in
CLAUDE.md -- pre-commit stashes unstaged changes, runs hooks, diffs the tree,
and blames a parallel session's mid-run writes on the hook -- has a window
exactly as long as the hook run, and go-test-all is ~85% of it. The framework
has no config-level no-stash (already recorded in CLAUDE.md). What config CAN
do: move go-test-all to `stages: [pre-push]`. The window shrinks ~20s -> ~3s
(fmt/vet/tidy), and tests still gate every push -- which the new pre-push
binding makes the natural gate point anyway. **The honest tradeoff:** a
commit is no longer locally proven green at commit time; a broken commit is
caught at push, batched. On a trunk-based repo with frequent pushes and the
post-commit rebuild surfacing compile breakage immediately, that is a small
loss for a 7x smaller race window -- but it changes what "committed" means,
so it is the owner's call, not this audit's. Effort: S (a `stages:` line +
`default_install_hook_types`).

### PreToolUse chat permission hook -- KEEP

Fail-closed by construction (any error -> deny, always exit 0), stdout
carries only the decision JSON, contract pinned to claude 2.1.50 with the
re-verify-on-upgrade doctrine and a symptom map already in CLAUDE.md. This is
what a hook holding a security boundary should look like. No change.

### check_command / links_check_command conventions -- KEEP

Manifest-declared, commandem-scheduled. This split (repo exposes the hook,
commandem owns the cron) is the model G2/G3 should copy for distribution.

## 3. Measurements

| Measurement | Result |
|---|---|
| Conventional Commits violations, last 200 commits | **1** (`build:` -- a type outside the declared set) |
| Commit-type distribution, last 200 | fix 78, feat 60, docs 40, perf 14, refactor 4, chore 2, test 1, build 1 |
| `perf` in CLAUDE.md's declared types table | **absent** (used 14x in the last 200 -- doc drift, not commit drift) |
| swift-test on a Go-only commit | Skipped ("no files to check") -- files-scoped |
| `go test ./...` warm (per-Go-commit pre-commit cost) | 19.9s |
| Memory-capture post-commit hook, fleet coverage | **1 of 43** registered git repos (commandem itself) |
| Secret-pattern sweep over tracked files (gitleaks-style regexes) | 7 hits: internal/secrets/secrets_test.go x6, ios/Tests/CommandemAPITests.swift x1 -- **all test fixtures** |
| `make soak` cost | 90s runtime (SOAKSECS default) + a debug swift build first |
| pre-push binding hook runtime, 30-commit range | 44ms |
| Merge commits in repo history | **0 of 1,301** commits |

## 4. Gaps, evaluated

### G1: commit-msg Conventional Commits validator -- REJECT

The measurement kills it: 199 of the last 200 commits conform, and the one
miss (`build:`) is a reasonable type the repo's table simply never declared.
A validator would fire on ~0.5% of commits while adding a new failure mode to
100% of them -- and both the human and the agents already hold the convention
by habit. The real finding is doc drift: `perf` is used 14x in the last 200
commits but missing from CLAUDE.md's types table. Fix the table (one line),
don't add a hook. This is the same enforcement-over-instruction test applied
honestly in the other direction: enforcement earns its cost only where the
convention measurably fails, and this one doesn't.

### G2: distribute the roadmap-binding pre-push fleet-wide via `health --apply` -- CREATE (S-M)

The queued design (phase 115's note: "generalizable fleet-wide via commandem
health --apply") and the natural next step. The mechanism already exists:
health's `pre_commit_hooks` check + auto-fix is the exact pattern -- add a
check that passes iff `.git/hooks/pre-push` carries the commandem marker, with
an `--apply` fix that installs the script under the same no-clobber courtesy
`make hooks` shows (an unrelated pre-push is never overwritten). The hook is
already safe to drop anywhere by construction (a manifest-less repo passes
silently). This is the measured story completing itself: the "keep the
roadmap current" directive is brief-distributed to 41 repos as INSTRUCTION,
and the measurement data says that class of directive is inert -- G2
distributes the ENFORCEMENT instead.

### G3: distribute the memory-capture post-commit fleet-wide via `health --apply` -- CREATE (S)

The data: 1 of 43 registered git repos has it -- the power-user-audit fix
("memory populates by default", wired into `make hooks`) reached exactly this
repo. Every other repo's commits record nothing, which is why the
cross-project memory moat under-populates. Design note that matters:
distribute a MINIMAL capture-only hook (the `commandem post-commit` call and
nothing else) -- this repo's rebuild/install half is commandem-specific and
must not ship to other repos. Rides G2's check+apply mechanism; the two land
naturally together.

### G4: pre-push soak gate for menubar/ changes -- REJECT

Measured cost: 90 seconds of soak PLUS a debug swift build, on every push
touching menubar/ -- against a repo where pushing small and often is the
doctrine. A dirty-path-scoped opt-in would still pay the build on trivial
Swift edits. The soak already has the right home: it is the documented
UI-perf SHIP bar (run it before shipping interaction-heavy changes), not a
per-push tax. If discipline slips, the cheaper enforcement is a pre-push
REMINDER (one stderr line when menubar/ files are outgoing and no soak log is
newer than the newest outgoing menubar change) -- but that is speculative;
nothing measured today says the reminder is needed. Reject the gate.

### G5: secret-scan pre-commit -- CREATE (S; fleet rung M)

The honest version of the measurement citation first: the secrets directive's
INERT reading in docs/measure-analysis-2026-08.md is a "no information" cell
(zero discordant pairs at both ends -- the experiment could not discriminate),
so the claim is NOT "the directive measurably fails". The argument for the
hook is the harness's general result -- only non-derivable knowledge helps,
instruction-shaped context does not move behavior -- plus the risk asymmetry:
a leaked credential is a rotate-everything event, and the directive is prose
an agent can simply not read. A scanner is deterministic enforcement in
exactly the class the data endorses. And the measured false-positive cost on
this repo is trivial: 7 hits, all test fixtures, in 2 files -- a 2-entry path
allowlist. Implementation note honoring the dep doctrine: not gitleaks (a new
binary dep); the repo already owns the pattern set -- internal/secrets is the
shared masking primitive -- so a staged-files check mode (`commandem redact
--check` or a small script the pre-commit config calls) reuses it. The fleet
rung (distribute via health, like G2/G3) is the follow-on, not the first step.

### G6: post-checkout / post-merge rebuild -- REJECT

The scenario it would guard (a checkout or merge moves HEAD without a commit,
leaving ~/go/bin/commandem stale) has a measured frequency of approximately
never: 0 merge commits in 1,301 -- trunk-based is fully held -- and checkouts
away from master are rare spikes by doctrine. The two existing layers cover
the residue: the post-commit hook's mid-rebase skip prints the manual fix,
and AppUpdateWatch makes a genuinely stale app name itself in the menubar.
A third hook would be maintenance surface for a scenario the history says
does not occur.

## 5. Recommended sequence (if the owner adopts)

1. The 1-line fixes: add `perf` to CLAUDE.md's types table; add the
   failed-install notification to post-commit (S).
2. G5 local secret-scan hook (S) -- highest risk-per-effort ratio.
3. G2 + G3 together: the health check+apply distribution family for pre-push
   binding and memory capture (S-M) -- the fleet finally gets the enforcement
   and the moat data.
4. Decide the go-test stage question (#2) explicitly -- it trades commit-time
   proof for a 7x smaller stash-race window; either answer is defensible,
   but it should be a recorded decision, not drift.
