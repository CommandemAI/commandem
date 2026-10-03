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
