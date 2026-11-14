# 17. Run capture boundary (structural), 2026-11-12

Status: original DESIGN and probes; the 2026-11-13 capture amendment below is implemented with bounded sample evidence and an open qualification gate. The remaining design slices are not claimed built. Original probes: `/tmp/arch17-probes/bin/p01..p10*.sh` (plain git 2.51.0,
`sandbox-exec`, `codex sandbox` 0.167.0, git-lfs; scratch under `/tmp/arch17-probes/w*`, re-runnable).
Audited branch: `agent/claude-4`. STALE-STATE NOTE: the task named tip 1bab33e86; the branch moved to 496ae6921
during this work (S-a..S-g landed 23:10-23:18). Line numbers below are from 1bab33e86 unless marked.

Grades: PROVEN (probe named), SUGGESTIVE (n=1 timing, or read not run), UNKNOWN (not probed).

## Current capture amendment (2026-11-13; qualification gate open)

Trigger and evidence: a Git-started helper under the original fork/exec allowances could survive the add
step and process-group cleanup, then alter scratch index state before the trusted copy. The barrier-held,
hidden-reopen and index-only ABA controls also demonstrate a stronger independently granted same-S writer.
Copying after add establishes consistency with a protected copy, not atomic add-exit provenance. A producer
result outside that writer's authority has not been implemented.

The owner accepts a temporary availability reduction. Every confined command uses the same production
`captureReadScope.wrapCommand` -> `sandbox.WrapCaptureScopedNoChildren` path: initial `update-index --refresh`,
`add`, both `listSnapshot` listings, base/current gitlink reads, populated-submodule `diff-files`, index
adjustments, `write-tree`, confined `commit-tree` and `pack-objects`. The profile denies process-fork and
allows process-exec only for the exact canonical selected native Git executable. That allowance is needed
for sandbox-exec's initial handoff and also permits same-PID re-exec into the same Git binary. It is not a
first-exec-only rule and admits no alternate helper executable. Git selection is qualified as canonical,
regular, executable, safely owned/mode-checked native Mach-O outside the run/index/scratch/support roots;
no extra helper or unconfined retry is used to accommodate a shim.

`listSnapshot` changes Git directory/index/object environment values, not the wrapper or executable. Its
Git processes still deny child creation, read the protected index/shared indexes in sibling O, and write
only scratch objects. The trusted Go copies of the index and shared indexes are sequential post-add reads,
not one atomic snapshot. The existing import/quarantine/object validation and ref compare-and-swap remain.
Separate same-UID or independently granted same-S writers are not revoked by this policy, and the read
credential deny list is not a read allowlist. The old general capture profile remains for the separate
`confine.ReadGit` consumer and explicit permissive test controls; the no-child claim here is run-capture
specific.

Required filters remain required. If a clean/process filter, git-lfs or nested Git inspection requires a
child, capture refuses by named command/phase and filter/helper when evidenced, leaves the branch unchanged,
and keeps the worktree and user edits. Explicit permission-denied process diagnostics are handled before
refresh/add can hide them; a bare file EPERM is not labelled a child denial. A required-filter failure
without primitive evidence is named as that filter's failure, not claimed as a proven fork denial. Even a
zero-exit step with an explicit denied-child diagnostic refuses rather than silently accepting an
unqualified fallback. No filter is disabled, no unfiltered bytes substituted and no old-profile or
unconfined retry is allowed. Inspect or commit the worktree changes with your own Git, or bring reviewed
changes in by hand. Existing callers propagate capture failure; no Done/merged result is authorized by a
refusal.

Measured local sample: the original native-policy control failed exactly its five forbidden-case
subtests, with initial execution and same-PID self-exec healthy. The changed policy passed all seven:
actual fork/vfork and posix_spawn/posix_spawnp into the exact allowed executable returned errno=1, alternate
exec returned errno=1, and initial/self-exec remained healthy. The actual required-filter baseline emitted
its start marker; the changed policy emitted no marker and a named `denychild` refusal at `git add`.
An ordinary edit captured successfully. The original 80-row differential run retained every row: 71 met
original expectations, nine old success expectations failed with named helper refusals and no tree-mismatch
failure. These were the touched `tr` filter at add, untouched `nd`/`st` filters at write-tree, two LFS cases
at add, and four populated/new-gitlink cases (three at add, moved HEAD at diff-files). This measures the
availability change, not a full passing gate. The original fidelity survivor regression also passed.

A separate nested-fsmonitor capture trigger was refuted: its marker stayed absent even under the original
permissive process profile because top-level `GIT_CONFIG_COUNT` carries `core.fsmonitor=false` into the
nested Git. Preserve that negative result and the override; do not weaken the override to manufacture a
trigger. The corrected existing-guard regression and a separately labelled direct-profile hook control
now pass. The latter witnesses the hook under the old profile and denial under the new profile; it does
not establish a real-Capture fsmonitor exploit.

Current denial-policy qualification retains all 80 fixtures and the original successful-capture tree
comparisons. At most nine exact helper-dependent shapes may instead return the specifically named child
refusal, with no published result, unchanged ref and byte/mode/symlink-preserved worktree. All 80 pass
under those explicit temporary expectations; the original unchanged-table failure above remains failed.
The latest run used eight refusals because the untouched nondeterministic filter used its original
successful path. Survivor repeats pass 40/40. Capture 42 methods plus 100 subcases, sandbox 12 plus 8,
worktree 37 and nine real-caller controls pass. Executable-admission controls reject six unsafe forms
after a bypass mutation was observed failing all six; the trusted-native opposite passes. The full Go
build and vet pass; normal hooks, landing and the ordinary push gate remain pending at this checkpoint.

The historical probe results and proposed design below remain as evidence. In particular, historical LFS
and submodule success claims describe the earlier process-permissive capture profile and are superseded
by the temporary helper-required refusal policy above. No complete gate, deployment, or protected producer
is claimed by this amendment.

## 1. Why enumeration lost, in one mechanism

Trigger: four audit rounds, each a new way for an agent-written tree to make the OWNER's git run agent code.
Mechanism: every round patched one input git reads (hooks, fsmonitor, commondir, config.worktree, nested `.git`,
`.GIT`, faked gitdir). Git reads configuration from the tree by design; the set is open-ended.
Probe evidence that hardening the invocation cannot close it:
- P02 arm B, P08 arm 1 (PROVEN): with GIT_DIR pointed at a gitdir Commandem authored itself (no agent config at
  all), `git add -A`, `status` and `diff` on the run tree STILL execute a nested repo's clean filter and fsmonitor
  as the owner (`<submodule>/.GIT`, base gitlink, audit R3-1 shape). A trusted gitdir is not a boundary.
- P10 (PROVEN): plain `git status` / `git diff` in a durable lane whose commondir was repointed execute the
  agent's fsmonitor and external diff. This is what the app's polls and Diff pane run today.
So: any git process whose work tree is agent-written is untrusted code. Confine the process, not the inputs.

## 2. The boundary

Two sides, one data channel.

UNTRUSTED SIDE (confined, every engine, every run tree):
- Run tree shape. `R = <runs>/<run-id>/{tree, agentgit}`. `tree/.git` is a FILE naming `R/agentgit`, a standalone
  repository (`git init --separate-git-dir`) whose `objects/info/alternates` lists the primary's object dir.
  Not a linked worktree. The agent's kernel grant is exactly `R`. No path in the owner's repository is granted:
  no objects, no refs, no gitdir. The agent commits freely into its private store.
  PROVEN P02 (seatbelt, grant = R: commit ok; owner refs, hooks, objects all EPERM) and P09 (codex's own
  sandbox with tmp excluded and `writable_roots=[R/agentgit]`: commit ok; owner objects, refs, config denied).
  This answers proposal (3): the run needs NO ref grant and NO object grant. C3 (deleting shared objects) and
  H1/S1 (moving owner refs from inside the sandbox) stop being reachable for sandboxed engines.
- Capture step. Each confined Git phase uses the no-child DENY-DEFAULT seatbelt profile described in the
  current amendment: reads only the canonical run tree, parent-created `S` and protected output `O`,
  the anchored primary object store, and exact reviewed native/runtime files. Exact ancestor and logical
  loader-path metadata plus literal bootstrap/cache-directory reads do not grant descendant contents.
  Mutable repository/config/alternates bytes never add read roots. Callers canonicalize the trusted temp
  parent before creating and recording a new run; admission never promotes a replaced run-root symlink.
  Writes remain confined to `S`, with no network (loopback included), no mach services and no child
  creation. System-wide attributes are suppressed only after selected trusted Git reports an observed
  absent or empty frame; nonempty, unsafe or unsupported input refuses by name. Diagnosed optional
  attributes/exclude permission warnings refuse even if Git exits zero. This is not a completeness claim
  for every dynamic resource or protection against an independently authorized owner writer.
  It never uses the agent's gitdir for the
  capture: `GIT_DIR=S/git` (authored by the trusted side, alternates to the primary), `GIT_WORK_TREE=R/tree`,
  `GIT_INDEX_FILE=S/index`, `TMPDIR=S/tmp`, `GIT_OPTIONAL_LOCKS=0`. Sequence:
    copy of the run worktree's own index (and any sharedindex.<hex>) -> S/index; update-index -q --unmerged
    --refresh; add -A --ignore-errors; (drop gitlinks the base lacks, restore
    base gitlinks); write-tree; commit-tree (throwaway, parent base); pack-objects --revs (<c> ^<base>) > <S>.out/out.pack (a sibling the profile can read but not write; the trusted side opens it and hands it to the child as stdout)
  Output is DATA: `out.pack`, a claimed tree id, optionally `hist.pack` + claimed agent head, new LFS objects,
  and a list of skipped nested repositories. Required descendant filter/helper execution now refuses capture.
  Historical PROVEN P02 arm C, P08 arm 2 used the earlier process-permissive profile: every planted mechanism
  attempted its write and got EPERM; nothing outside S. Those write-denial results do not establish
  add-exit provenance or close independently granted same-S writes.
- `S` and the quarantine `Q` are owned by Commandem and are OUTSIDE `R` and outside `/tmp` and `$TMPDIR`
  (P09 first run, PROVEN: codex workspace-write makes `/tmp` and `$TMPDIR` writable unless excluded; Commandem
  already passes the two excludes at agentproxy.go:1344, but S must not depend on that).

TRUSTED SIDE (never touches the run tree):
- cwd = the primary's common dir, `GIT_DIR` = the same path, taken from the persisted run record and checked
  against its recorded device+inode. Never `-C` a tree, never discovery. Absolute, resolved git binary (today
  `git` on PATH resolves to the stashguard wrapper script in the support dir; the trusted side must not exec a
  script an agent can rewrite). Hooks off (`core.hooksPath=/dev/null`), `commit-tree --no-gpg-sign`.
- Import: `index-pack --strict --max-input-size=<cap> --stdin < out.pack` with `GIT_OBJECT_DIRECTORY=Q` and the
  primary as alternate (objects land in quarantine only); validate; create the capture commit ITSELF
  (`commit-tree <tree> -p <parent>`; the confined step's commit is discarded); rename Q's pack into
  `objects/pack`; `update-ref --no-deref refs/heads/<run branch> <new> <expected>` (compare-and-swap).
- Validation of the claimed tree (P04, PROVEN, each row a red/green control):
    refused by index-pack --strict: `.git`, `.GIT`, `.g<U+200C>it`, `git~1`, `..`, name with `/`, `.gitmodules`
      symlink, bad file mode, `.gitmodules` with option-like url; truncated pack; oversize pack.
    accepted by index-pack, so Commandem's validator MUST refuse: a gitlink the base lacks or changed;
      `.gitmodules` differing from base (unless the project allows it); case-fold duplicate paths in one tree;
      a claimed id that is not a tree.
- Agent history (P07, PROVEN): history is kept only when the claimed head (a) descends from the recorded base,
  (b) every commit in base..head has exactly one parent, and (c) NONE of those commits already exists in the
  owner's store. Otherwise the capture is one commit on the base and the run record says why. Finding: checks
  (a)+(b) alone ACCEPT a head detached at the owner's unmerged `secret` branch (case 5); (c) is required.
  Agent-authored commit identity is data and is shown as-is (case 4: "Owner Name" accepted). Label it.

Reads by the product:
- Of a captured run: by object id in the primary (`diff <base> <tip>`, `--no-ext-diff --no-textconv`). Data.
- Of any tree Commandem does not own the plumbing of (mid-run trees, durable workbenches, gate scratch trees
  after agent code ran there): `confine.ReadGit`, git under the same deny-default profile with NO writable path
  but a temp dir. PROVEN P10: status/diff/log work, the index is not touched, the tampered lane executes nothing
  outside. Cost: 17-18 ms per spawn (SUGGESTIVE, n=2).

## 3. What the probes proved and refuted

PROVEN
1. Trusted GIT_DIR alone still executes nested-repo config (P02B, P08). Confinement is the boundary.
2. Confined capture contains every planted mechanism (P02C, P08): own gitdir config/hook/fsmonitor, nested
   `.git`, nested `.GIT` under a base gitlink, `* filter=evil` attribute, repo with no commit.
3. Symlinks are stored as 120000 with the target as bytes (`leak_link -> /etc/passwd`, `outside_dir -> /etc`),
   never followed; exec bit kept; deleted file absent; ignored file absent; a staged-then-edited file is captured
   as on disk, UPDATED (batch-20 re-checks 2 and 3): the capture starts from a COPY of the run worktree's own index, as the
   owner's `git add -A` would, so staged, unstaged and committed index state, skip-worktree and assume-unchanged bits,
   sparse state and split indexes are all handled as the owner's git handles them. The index is agent-written DATA: the
   trusted side copies it (regular file, no symlink, capped, mtime kept) and only the confined git parses it,
   including the snapshot listing used by verifySnapshot. There is no fallback: an index that is missing, unreadable
   or that git cannot read refuses the capture with a plain reason and keeps the worktree. (P02C, P03 measured the
   earlier directory-only capture.)
4. Trusted import executes nothing from the data (P03, P07): index-pack, ls-tree, commit-tree, update-ref with
   hooks off. Control: the owner's own `reference-transaction` hook DOES fire on `git fetch <bundle>` and on
   `update-ref` when hooks are left on, so the trusted side must pass hooks off. Prefer index-pack over fetch.
5. Owner-side later use of the imported branch (P03): `diff`, `log -p`, `show`, `grep`, `worktree add`, `status`,
   `merge` executed nothing when the branch's `.gitattributes` names a filter the owner's config does not define.
   Residual, by design: filters/hooks the OWNER configured run on untrusted content, and building or testing the
   branch runs it. Same trust as any PR branch.
6. LFS works under confinement with a scratch gitdir (P05): pointers in the tree, objects in `S/git/lfs/objects`,
   each verifiable as sha256(content)==name before the trusted side copies it. Audit C4 is a consequence of
   capturing through the owner's gitdir, and disappears. With git-lfs absent the capture fails loudly (rc 128).
   Run-tree creation: clonefile (`cp -c -R`) of the primary's `lfs/objects` gives a no-network smudge.
7. Submodules (P05): an EMPTY starting index records an unpopulated base submodule as deleted (`D vendor/lib`).
   The index must start from a real index (now the run worktree's own copy; it was `read-tree <base>` before batch-20
   re-check 2, which lost staged state and sparse paths). Design trap found by probe.
8. Cost trap (P06): plain `add -A` against a read-only alternate rewrote 7,972 loose objects (56 MB, 5.7 s) and a
   tree-only `pack-objects` shipped 34 MB. Unconfined control wrote 22. With `update-index --refresh` first and a
   commit-based pack: 22 objects, 78 KB pack. Mechanism (freshening an object in a read-only pack fails, so git
   writes a loose copy) is inferred from the differential, not read from git source: SUGGESTIVE on mechanism,
   PROVEN on effect and remedy.
9. Persisted compare-and-swap replaces in-memory tips (P03: second create-only CAS fails).

REFUTED / NEGATIVE
- H: a write-confined process under today's `(allow default)` profile can escape through a launchd job.
  REFUTED (P01 follow-up): `launchctl submit` returns 1 under both profiles; the unconfined control wrote the
  marker. (Three transient launchd jobs were submitted and removed for this probe; none remain.)
- H: `(allow default)` is as tight as deny-default for IPC. REFUTED: the pasteboard service is reachable under
  today's profile (rc 0) and not under deny-default (rc 1). AppleEvents were NOT probed (would raise a TCC
  prompt): UNKNOWN. Use deny-default for capture and reads.
- Audit R3-1 says its own probe showed the nested `.GIT` filter executing in `Commit`. Re-run of
  `/tmp/batch19-audit/r3/gomod` `TestP3...WithBaseGitlink` logs `filter executed as owner: false` (scan bypassed,
  yes; execution, not in that run). P08 here shows the execution does happen (`add -A`), so the conclusion
  stands, but the audit probe did not demonstrate it. Also: every `TestP3*` is a logging test that PASSES on
  vulnerable code. They are not red controls until they assert.

UNKNOWN (not probed, do not claim)
- Linux (landlock, bubblewrap) and Windows. Case-sensitive volumes. AppleEvents under either profile.
- LFS pointer left unsmudged (object not present locally) then captured: expected pass-through, not run.
- Trees over ~10k files / multi-GB; cold cache. All timings are n=1 on a warm cache, one 7,438-file repo.
- `claude --sandbox` and gemini/antigravity sandboxes with grant = R (only seatbelt and codex were run).

## 4. Answers by topic

- Where `add` runs: confined, scratch gitdir, under the same no-child policy as every later confined phase.
  Owner-trusted filter configuration is still carried with required=true, but an external clean/process
  filter or LFS driver that needs a child now causes a named refusal. Nested Git inspection can also
  require a refused child. Recovery is owner Git on the retained worktree or bringing reviewed changes in
  by hand; there is no unconfined or unfiltered-data fallback.
- Dirty index, agent commits, detached HEAD, reset: NOT irrelevant since batch-20 re-check 2: the tree is the run's index
  plus `git add -A`. Staged and committed state is carried; a file marked assume-unchanged or skip-worktree, or an
  equal-size edit with a restored modification time, is not captured (the owner's own git skips these too). Only the
  assume-unchanged and skip-worktree FLAGS the owner's index did not have are reported as review caveats; an equal-size
  edit with a restored modification time is not detectable and is not reported.
  Relevant only to history, which is verified data (section 2).
- Nested repositories the agent created: not captured, listed in `Result.Skipped`, shown in Debrief
  ("not captured: nested repository at sub/"). Today they fail the run as tampering.
- Case-insensitive collisions: cannot arise from a directory walk on APFS; can arise in agent-made history, so
  the validator checks every NEW tree object in the pack, not only the final one.
- Run-tree root swapped for a symlink to another directory: record the tree's device+inode at creation, lstat
  before capture, refuse on mismatch. Not probed; cheap; otherwise the capture would copy that directory into
  the branch (data only, size-capped).
- Capture is not atomic. The no-child rule prevents Git from starting a detached descendant, but an agent
  helper with an independent grant can still write during capture, including before the protected copy.
  The producer result outside that authority is not implemented. Consequence: the branch may differ from the
  tree. Therefore every gate and verifier arm must run on a checkout of the CAPTURED commit, never the live tree.
  `autopilot --verify` runs in the live tree today (gatecmd.go:23): order must become capture, then gate.
- The gate itself still runs agent code as the owner (audit S5). Out of scope here, unchanged, must stay stated.
- Between-turn calls: codex grant derivation needs no git at all (grant = recorded R; delete
  agentproxy.go:1374-1420's rev-parse/symbolic-ref). Drift checks disappear with the pins. `status --porcelain`
  at agentq.go:339, runner.go:1167, autopilot.go:1245 becomes `Run.Snapshot` (confined; 50 ms warm, ~350 ms
  first). `restoreTestsFrom` (autopilot.go:1290-1299, a trusted `git checkout` INTO the agent tree) becomes
  trusted `cat-file` in the primary plus writes through `os.Root` (go 1.26 is in go.mod).
- Resume after restart: everything needed is in the run record: run id, base, branch, expected tip (S-c's
  `worktree_tip`), primary common dir + device + inode, R path + tree device + inode, confinement kind, last
  capture {tree, tip, pack id}. No registry, no pins. Import is idempotent: re-running index-pack is harmless and
  the CAS either applies once or reports the tip already recorded.
- Durable workbenches (`agent/<name>`): unchanged shape (linked worktrees). Honest statement: an interactive lane
  is the owner's own shell; owner-typed git there runs whatever the lane's config says. What changes: every
  PRODUCT read goes through `confine.ReadGit`; `workbench land` validates the lane's new objects through the same
  quarantine validator and merges by plumbing in the primary instead of rebasing inside the lane. A sandboxed
  unattended chat in a durable lane still holds the shared objects + refs/heads grant (C3 stays open there).
- Linux: probe at startup for landlock (kernel 5.13+, raw syscalls, stdlib only; TCP deny needs ABI 4, kernel
  6.7, else an empty network namespace) then bubblewrap. With neither: the run executes, the tree is kept, the
  capture is REFUSED with a plain reason, and `commandem run capture <id> --unconfined` is the owner's explicit,
  disclosed act (refused under COMMANDEM_AGENT_RUN). No sandbox claim is printed. Windows: same refusal.

## 5. Every site that reads an agent-written tree today (1bab33e86), and what it becomes

Capture/commit: worktree.Commit callers runner.go:1280, autopilot.go:1188/1214, orchestrate.go:751,
  verbs.go (ask, approve), agentq.go -> `Run.Capture`.
Integrity: runner.go:1226, autopilot.go:957, orchestrate.go:588/1600, agentq.go:362, verbs.go:1961 -> deleted
  (Capture's error is the only failure; RefChanges stays as an advisory read in the PRIMARY).
Mid-run git in the tree: agentq.go:339, runner.go:1167, autopilot.go:441/1245/1290/1296/1299,
  evaluator_runtime.go:172, readonlyrun.go:117, chatchecks/scope.go:66, gatecontract/preflight.go:233,
  agents/antigravityhooks.go:58, agents/localtools.go:509 (the local engine's own tool: confine like an agent),
  agentproxy.go:1377/1409 -> Snapshot / ReadGit / nothing.
Tool-owned scratch checkouts: operationintegrate/gates.go:129, integrate.go:226/474/488, stack_verifyguard.go:144,
  chatchecks/check.go:336/341, deploy_rollback.go:128 -> checkout of a captured commit; after a gate ran there,
  reads via ReadGit; `merge --ff-only` with hooks stays an owner-side call in the owner's checkout.
Tip reads: op_lanetip.go:18 (in-memory map) -> the run record's tip.
Workbench: internal/workbench/git.go:27/164 -> ReadGit for reads; trusted land.
Raw git as owner on registered projects and workbenches, outside any hardening (PROVEN by grep): 8 allowlisted
  files in safegit/guard_test.go (sources/git, hooks.go, missionstep/land, debrief/gitcli, swarmmerge x3) and
  unscoped packages: health.go (8 sites), review.go, review_structured.go, diff.go, handoff.go, activity.go,
  privacygate/workspace.go, collabsync. Swift, ~25 `/usr/bin/git` sites through CommandemExec.captureRaw:
  CommandemDiff, ChangeReviewCard, BranchReviewDialog, ConflictResolveSheet, SidebarFileBrowser, ComposerField,
  ProjectOverviewTab, QuickOpenSheet, ActivityDetailView, CommandemSearch, GitRollupDialog, TagReleaseSheet.
  Reads -> one `CommandemExec.gitRead` that wraps the read-only profile. Owner-clicked writes (stage, merge, tag,
  push) stay unconfined and are covered by the workbench sentence.

## 6. Invariants (each a test; red control named)

I1  After Capture+Import of the hostile fixture (own-gitdir config/hook/fsmonitor, nested `.git`, `.GIT` under a
    base gitlink, faked gitdir, `* filter=x`), no file exists outside S. Red today: TestP3FakeGitdir
    (executed=true), TestP3SubdirOfRecordedTree, P08 arm 1.
I2  No trusted git process has cwd, GIT_DIR or GIT_WORK_TREE under R or S (asserted in the one constructor;
    module-wide AST guard: `exec` of git only in `ownergit`, `confine`, `runcapture`). Red today: the guard's
    allowlist and the unscoped packages in section 5.
I3  The agent's grant is a subset of R: under `codex sandbox` and the claude seatbelt, owner objects, refs,
    config are EPERM and a commit succeeds. Red today: C3 (objects writable); TestCodexSandboxConfinement:145
    asserts the opposite.
I4  Owner object count never decreases and `fsck` is clean across a hostile run. Red today: C3 probe.
I5  The pipeline writes exactly one ref, `--no-deref`, by CAS from the persisted expected tip; a symref or a
    moved branch refuses. Red: batch-18 S1 probe on pre-fix code; TestP3OwnBranchMovedAndResume at 1bab33e86.
I6  P04's table: each hostile pack refused by the named check; the control imports.
I7  A symlink out of the tree is a 120000 entry whose blob is the target string.
I8  History kept only if linear, from base, all commits new. Red: P07 case 5 without check (c).
I9  A fresh process completes capture and import from the run record alone; kill between any two steps and
    re-run. Red today: C6.
I10 Original LFS compatibility target: confined capture succeeds, pointers in tree, objects verified.
    Temporarily superseded by the no-child amendment: required external LFS conversion refuses by name,
    retains the worktree and never stores unfiltered bytes or retries unconfined. Historical red: C4.
I11 Base submodule untouched by a run that did not touch it, or capture refuses by name when nested Git
    inspection requires a child under the temporary policy. Historical red: P05 unseeded arm.
I12 Scratch loose objects <= changed paths + their trees. Red: P06 naive arm (7,972).
I13 Platform without confinement: Capture returns ErrCannotConfine and starts no git on the tree. Red: C5.
I14 A tampered durable lane: product reads execute nothing outside. Red today: P10 plain arm.
I15 A failed capture never yields a Done run without a branch (S-e, already landed).

## 7. API (replaces worktree.Commit/Diff/Stat and safegit.Command for run trees)

    package runtree
    type Anchor struct{ CommonDir string; Dev, Ino uint64 }
    type Record struct {            // persisted in the run record, additive fields only
        RunID, Base, Branch, ExpectedTip string
        Primary Anchor
        Dir string; TreeDev, TreeIno uint64
        Confinement string          // "seatbelt" | "landlock" | "bwrap" | "none"
        LastTree, LastPack string
    }
    func Create(ctx context.Context, repoDir, label, uniq string) (*Run, error)
    func CreateAt(ctx context.Context, repoDir, label, uniq, commit string) (*Run, error)
    func Open(rec Record) (*Run, error)                 // resume; verifies both anchors
    func (r *Run) Record() Record
    func (r *Run) TreeDir() string
    func (r *Run) GrantRoots() []string                 // exactly []string{r.Dir}
    func (r *Run) Snapshot(ctx context.Context) (Snapshot, error)   // confined; no import
    func (r *Run) Capture(ctx context.Context, o CaptureOptions) (Result, error)
    func (r *Run) Remove() error; func (r *Run) Discard() error
    type CaptureOptions struct{ Message string; KeepHistory bool; MaxPackBytes int64; AllowGitmodules bool }
    type Result struct {
        Changed bool; Tip, Tree, Parent string
        History HistoryVerdict     // Kept bool; Commits int; Reason string
        Skipped []Skipped          // nested repositories, unreadable paths
        Files, Insertions, Deletions int
    }
    var ErrCannotConfine, ErrRefMoved, ErrInvalidCapture error

    package gitdata   // trusted, object ids only, in the primary
    func Diff(ctx context.Context, a runtree.Anchor, base, tip string) (string, error)
    func Stat(ctx context.Context, a runtree.Anchor, base, tip string) (string, error)
    func ChangedPaths(ctx context.Context, a runtree.Anchor, base, tip string) ([]string, error)

    package confine   // untrusted trees
    func Kind() string
    func ReadGit(ctx context.Context, dir string, args ...string) *exec.Cmd   // no writable path, no network

## 8. Slices (each lands and passes alone)

1. Fixtures and red controls: the hostile tree and hostile packs as committed test fixtures; the audit's
   logging probes rewritten to assert. All red where section 6 says red.
2. `sandbox.CaptureProfile` (deny-default) + `confine.ReadGit`. No caller change. Tests: P01, P10.
3. `runcapture` (confined capture + trusted import) used by `worktree.Commit` on the EXISTING linked worktree
   (the capture needs only a directory). Closes I1, I5, I6, I7, I10, I11, I12 for every engine. Agent commits in
   the shared store are re-validated through the quarantine before being kept as history.
4. Run record persistence + `Open`; callers read the tip from the record. Deletes the in-memory tip map (I9).
5. Run-tree shape: standalone repo, grant = R. Touches reserved files (agentproxy.go, autopilot.go, runner.go,
   orchestrate.go): one lane, coordinator-scheduled. Flips TestCodexSandboxConfinement (I3, I4).
6. Mid-run callers to Snapshot / ReadGit / os.Root; gate order becomes capture then gate.
7. Product reads in Go and Swift to the read primitive; guard test becomes module-wide (I2, I14).
8. Deletion (section 9). 9. Linux landlock/bwrap or refusal (I13). 10. Trusted `workbench land`.

## 9. Deleted, kept

Deleted at slice 8: `safegit.Register/Lookup/Pinned/VerifyDir/CheckLinked/Confine`, `worktree.pins`, `Verify`,
`verifyConfigWorktree`, `scanNested`, `MarkConfined`/`IsConfined`/`ConfineRoots` and all its call sites (S-a),
`RecordedGitDirs`, `RecordedTip`, the own-branch half of `CheckRefs`, the guard allowlist.
Kept as free defense in depth: the config overrides (hooks off, fsmonitor off, file protocol off) on every
confined command; the advisory ref record (the only signal when the ENGINE is unsandboxed).

## 10. Cost per run (P06, 7,438 files, n=1, warm cache: SUGGESTIVE)

Create 825 ms vs 751 ms for `worktree add`. Capture: read-tree 31 + refresh 284 + add 53 + write-tree 36 +
pack 34 ms. Import: index-pack 34 + validate 26+21 + commit-tree 21 ms. About 0.6 s end to end against 0.12 s
today; dominated by re-hashing every file once, which is linear in tree bytes. Snapshot with a kept scratch
index: about 50 ms. Disk: about 1 MB scratch + 1 MB private gitdir. Not measured: large or LFS-heavy trees.

## 11. Sentence for docs/known-limitations.md

"A run's files are captured by a confined step that can write only its own scratch directory and has no network,
and are imported into your repository as checked data by a step that never opens the run's directory; a sandboxed
run has no write access to your repository at all. This holds on macOS. It does not cover: an engine run without
a sandbox (it can write anything you can), the verify gate (it runs the run's code as you), durable workbenches
(an interactive lane is your own shell; only Commandem's own reads there are confined), or what you later build
or check out from the branch (untrusted content, like any pull request). On Linux and Windows the capture is
refused unless a kernel sandbox is available."

## 12. Round-three patches (all already on the branch as of 496ae6921)

Keep permanently: S-b (ask fails on integrity failure), S-e (failed capture fails the run), S-c (`worktree_tip`
persisted; becomes ExpectedTip), admission fixes (H2/H3), persona fixes (H4, M1, S6). Independent of this design.
Keep until replaced: S-f (Linux statement), advisory ref record.
Superseded, do not extend: S-a (marking seams; note it widens audit C4, so LFS repositories now fail capture on
four more engines until slice 3), S-d (scan; still a check-then-use race by construction, and it now walks the
whole tree on every hardened git call: cost unmeasured), own-branch integrity (replaced by the CAS).
Not re-verified by me: the authors' "seen RED" statements. `go test ./internal/worktree ./internal/safegit` passes
at 496ae6921 (16 s).
