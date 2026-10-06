---
mission_id: m-2fc6d03d
---

# Mission 610: content-free Git workspace prerequisite

## Causal contract

Trigger: accelerate the ordinary-repository adapter without inventing a second
collaboration runtime or performing implicit publication. Evidence: the Local
Markdown and Obsidian file adapters exist; generic Git branch/path selection,
auth, provenance and pull-before-push behavior remain planned in Mission 610.
Mechanism: a Git checkout is not necessarily the requested repository/branch,
nor a safe managed directory. Git's nominally read-only status can refresh its
index and execute configured clean/process filters. Inspection must not pretend
to prove remote auth or sync semantics, and diagnostics must not expose paths,
remote URLs, private file names or raw credential-bearing stderr.

Change: `InspectGitWorkspace` is a standalone, read-only internal prerequisite.
It does not implement the Adapter interface, advertise supported Git sync,
register a catalog provider or add CLI/UI entry points. Existing shared state,
outbox, privacy contracts and local-file behavior remain unchanged.

## Acceptance criteria written before fixtures

- An exact existing, canonical absolute non-bare checkout/worktree root with a
  committed HEAD, exact existing checked-out local branch and clean managed
  namespace produces `inspected / local_prerequisite_only`.
- Unborn, missing branch, revision-expression, detached, wrong checked-out
  branch, repository subdirectory, symlink alias, traversal, nested repository,
  Gitlink, symlink entry, active merge/rebase/cherry-pick/sequencer/lock and dirty
  managed state are refused with fixed reason codes.
- Assume-unchanged/skip-worktree index flags are refused in scope: ordinary
  `git status` can otherwise hide actual managed edits. Real fixtures establish
  that false-clean baseline before checking the inspector's refusal.
- Namespace is a portable relative directory; no path normalization guesses,
  root-wide selection, globbing or Git metadata selection. A missing namespace
  is allowed but never created. Existing namespace parents must be real
  directories; walking existing entries is bounded at 10,000, depth 64, and
  batches of 128 entries rather than an unbounded sorted directory listing.
- Dirty/untracked/ignored entries **inside** scope are refused. Unrelated dirty
  files are allowed and untouched. Ignore rules selecting even a not-yet-created
  namespace or already-tracked managed child are refused. This policy protects
  a future adapter from silently
  missing ignored notes; it does not promise a future commit can ignore all
  unrelated repository state.
- Linked worktrees are supported at their own exact root. Detached worktrees
  are diagnosed/refused; no implicit checkout or branch switching occurs.
  Regular `.git` files alone do not establish linked identity: submodule and
  `--separate-git-dir` checkouts resolve the same common/per-checkout directory
  and must not be mislabeled as linked worktrees.
- Actual inspection does not change file bytes, modes or mtimes, including the
  Git index. It never fetches, pulls, pushes, checks out, stages or commits.
- Ambient Git repository overrides cannot redirect reads. Optional index
  writes, fsmonitor, hooks, credentials and network protocols are disabled;
  configured clean/process filters are refused before status.
  Effective local included config and worktree config are included in that
  inventory, not merely the primary `.git/config` file. A real fsmonitor hook
  first fires under unprotected Git status before verifying suppression.
- Returned reports/errors contain only fixed states, booleans and disclosures,
  not supplied root/ref/namespace or remote URL/body/error content. Missing Git,
  malformed state, cancellation and output limits fail closed.

## Limits

Authentication remains `unknown` and synchronization `unsupported` even after
the local prerequisite passes. This is not a shipped Git adapter, private-remote
auth certification, conflict/provenance implementation, authorization or
publication review. No remotes are read or contacted, no identities/commit
contents are imported, and no user files are written. Future Git operations must
use the shared reviewed collaboration contract and independently prove their
own behavior.

Evidence is a point-in-time read, not a lock or kernel security boundary against
hostile same-user path/config replacement. Canonical roots are required:
symlink aliases (including macOS `/tmp` or `/var` aliases) must be explicitly
resolved by the caller. Ignored files block, rather than being imported or
forced into Git. No case-folding filesystem or every Git-version certificate is
claimed. Git subprocesses share a ten-second context deadline and stdout is
bounded to one MiB; live overflow and cancellation controls are separate from
the buffer unit test. Filesystem traversal checks context cooperatively, but
an individual blocking OS filesystem call cannot be guaranteed to stop within
ten seconds. Large/slow repositories may be refused rather than fully scanned.

## Review and negative results

The first focused fixture set passed, but independent review identified three
false-green risks before landing: gitfile-only linked-worktree attribution,
status hiding assume-unchanged/skip-worktree edits, and status omitting tracked
files newly covered by ignore rules. Each has a real Git reproducer and a
fail-closed inspection now; separate-dir and submodule checkouts are not labeled
linked, hidden index flags are refused, and ignored tracked children are checked
without index assumptions. Included/per-worktree executable filter configuration
is refused as well. A real fsmonitor hook fires under ordinary Git status and
does not fire under this inspector.

The live subprocess overflow control failed even though the buffer unit test
passed. An initial shell-width hypothesis was refuted by directly measuring
1,048,577 output bytes. The mechanism was Go method promotion: embedding
`bytes.Buffer` exposed its `io.ReaderFrom`, and the subprocess copy used that
method instead of the overridden bounded `Write`. The buffer is now a private
field with explicit `Len`/`Bytes` methods, so no `ReadFrom` bypass is exposed.
Both the actual oversized-command control and live subprocess cancellation
control passed after this correction. Failed focused/race gates from the draft
are retained here rather than described as green.

## Verified slice

On 2026-10-03, after the review corrections:

- `GOMAXPROCS=2 GOFLAGS=-p=2 go test ./internal/collabsync -run
  TestGitWorkspaceInspection -count=1`: all 20 named inspector tests and their
  subcases passed (7.978 seconds).
- `GOMAXPROCS=2 GOFLAGS=-p=2 go test -race ./internal/collabsync -count=1`:
  the entire collaboration package passed (25.083 seconds).
- `GOMAXPROCS=2 GOFLAGS=-p=2 go vet ./internal/collabsync` and
  `git diff --check`: passed.

Actual Git fixtures cover green/blocked outcomes, byte/mode/mtime preservation
of checkout and common metadata, hidden edits, ignores, exact roots and refs,
linked/separate/submodule metadata, active operations, included/worktree
filters, fsmonitor side effects, ambient overrides, missing executable,
credential-shaped stderr suppression, live stdout overflow and cancellation.
No full repository gate, native UI gate, private auth, live sync, shared
installation, Docker or research run is claimed by this slice. Integration
and the central roadmap update remain the coordinating agent's gate.

## Bounded operator CLI, criteria before implementation

Trigger: the accepted inspector currently has no production caller. Operators
cannot use its local branch/path prerequisite. Add only
`sync collaboration --inspect-git-workspace FILE|-`; do not implement a Git
sync adapter or infer publication/authentication from a clean local checkout.

The standalone request is one strict JSON object with required
`schema_version: 1`, `repository`, `branch` and `namespace` strings. Null or
missing string members refuse decoding; empty strings may produce the core's
fixed invalid-selection report. Reuse the existing strict setup reader:
2 MiB inclusive, depth 64, exact tags, valid UTF-8/Unicode escapes, no duplicate
members, unknown fields or trailing values. Do not change that reader.

Dispatch first, before legacy collaboration operations or persistent state
loads. Only explicitly changed inspection, `json` and `dry-run` flags are
allowed, including rejection of incompatible empty/false flags. Wrong target,
extra positional arguments and blank inspection paths refuse before input,
Git or store access. Return the unchanged content-free inspector result in
the existing schema-1 preview envelope, with `collaboration_sync: null` and
`git_workspace`. Plain output contains fixed states and disclosures only.
Map decoder/infrastructure errors to fixed diagnostics without imported
root/ref/path/field values or raw Git stderr.

Pre-run acceptance:

- Before adding production wiring, a valid request must fail on the absent
  flag while existing read-only collaboration/Obsidian controls pass.
- File and stdin invocations match the actual core report for a clean committed
  selected branch and a missing namespace; plain output retains limits.
- Dirty managed files, wrong branch, detached HEAD, executable filters and
  symlink selections return the actual core's blocked reason, never supported
  synchronization. Matching healthy fixtures are required too.
- Required/schema/UTF-8/Unicode/duplicate/trailing/byte/depth refusals, both
  output modes and all changed-flag combinations are exercised.
- Fixture tree bytes, modes, mtimes and Git index stay unchanged. Corrupt
  collaboration operations/native/watch stores remain uninspected. Provider,
  network and mutating-Git tripwires must discriminate an accidental call.
- An actual compiled omission of first dispatch, with an otherwise valid
  legacy apply fixture, must make the no-write/incompatible-flag regression
  fail. Restore exact source and require the same test to pass.
- Independently review exact source/tests, then run focused/race, full Go/e2e,
  vet and platform builds before normal source commit/land.

Core metadata reads may internally hash managed bodies; no bodies or paths are
returned. Existing CLI bootstrap state recovery is outside this dispatch
boundary. Authentication stays unknown and synchronization unsupported even
when local prerequisites pass. This is a bounded contribution to Mission 610
Task 3, not completion of generic Git synchronization or any native/live gate.

## Operator CLI review and calibration

The original private CLI, whose sync/Cobra/inspector source predates this
flag, rejected a valid clean-checkout request with exit 2 and an unknown-flag
diagnostic. Existing catalog and Obsidian controls succeeded, with the
synthetic fixture's bytes, modes, mtimes, symlinks and index unchanged.
This identifies absent operator dispatch, not a defect in the accepted core.

Independent review caught a test-only false-green risk before its first run:
the real-CLI Git wrapper allowed all `symbolic-ref` forms, including setters.
The wrapper now checks the inspector's exact read forms for `symbolic-ref`,
`config` and `status`, preserving every outer protective argument. Actual
PATH-resolved provider, network and mutating-Git controls return exit 97,
record the call and leave the observed tree unchanged. This calibrates those
selected commands, not every possible Git spelling or network route.

A private compiled overlay omitted only the three-line first-dispatch call.
The unchanged regression failed with actual legacy Apply exit 0 and
`fixture_changed=true`: the valid reviewed operation really wrote its
synthetic Markdown. Exact production source with the same test passed,
refusing incompatible flags before writes; its matching legacy-only control
then genuinely wrote. No production file was changed for this experiment.

Focused operator checks passed: eight Cobra groups (5.925 seconds), five
real-executable groups (10.752 seconds), and the same focused tests under
the race detector in CLI (7.838 seconds), real executable (8.498 seconds)
and inspector (8.574 seconds). The explicit restored-routing control passed
in 0.145 seconds. After the exact-message correction below, the uncached full
Go/e2e suite, whole-tree vet/build and Darwin arm64/Linux amd64 CLI builds
passed. The updated saved-preview Changed-flag controls also passed under the
race detector. Platform compilation is not Linux runtime certification;
source integration is recorded separately. Source-level reviews are not
provider, native or installed-runtime certification.

The first full Go gate failed one inherited exact-message assertion: a saved
Comment preview combined with explicitly empty Git inspection now reaches the
earlier Git guard. The operation was correctly refused with exit 2 before input
or writes, but the old test expected the saved-preview guard's diagnostic.
Only that known flag's fixed expected cause was updated. Exit status, private
input suppression and complete-tree equality assertions remain unchanged;
independent review verified all production hashes were preserved. The failed
run is retained, not described as a first-pass full-suite success.

The independent handbook freshness gate still fails 19 reviewed-contract
pins. Its Cobra pin was already stale in clean pre-slice source, independently
verified against the pinned reviewed commit. No pins were restamped. These
operator checks do not certify the whole handbook or authorize a website
deployment. Installed CLI identity remains unchanged.

## Accepted operator source and bounded handbook additions

The eight-file operator unit landed on main at `80134145`, with all mandatory
commit gates passing and the post-commit installer explicitly dry-run only.
The final uncached Go run passed 133 test packages, including real-executable
e2e checks in 61.021 seconds. The corrected inherited Changed-flag controls
passed separately under the race detector in 1.452 seconds. Source integration
does not mean the installed CLI was refreshed.

The guide and collaboration reference now add the strict request, file/stdin
commands, exact outcome interpretation, field limits and reciprocal anchors.
Independent source review, source-layout link/fragment checks, reference
coverage/quality checks, shared code-copy wiring checks and request/effect
assertions passed. The private source-built CLI's help exposes the flag.
Existing handbook review metadata and pins were deliberately preserved:
these bounded additions do not establish handbook-wide freshness, a built
website, deployment, live Git synchronization or authentication.
