---
mission_ids:
  - m-2fc6d03d
---

# Recursive managed Markdown watches

Status: bounded implementation accepted on main; selected-child closure reconciled
2026-10-21. Broader Local Markdown/Obsidian certification remains open.

This advances Mission 610's existing Task 2 under the accepted
[Notes and Comments adapter design](design-608-notes-comments-adapter-platform.md).
It does not replace that design or close the broader Task.

## Trigger, evidence and mechanism

The owner requested continued coordinated Mission work. Three independent
source inspections found that the Local Markdown adapter recursively scans
`notes` and `comments`, while its production filesystem watcher registers only
the root and those two immediate directories. Its event filter also ignores
directory creation below them unless the name ends in `.md`.

The initial source hypothesis was that moving a managed document into a nested
folder should preserve its identity during explicit pull, but subsequent edits
can lack an event on a watched directory. A shutdown pull can hide this defect.
The authentic baseline test established the missed background import before
production code changed, as recorded below.

## Criteria written before implementation

- A managed artifact relocated before startup is imported by initial pull.
  A separate ordinary top-level edit succeeds. After its events settle, an
  independent nested edit produces a real leaf filesystem notification and
  must enter the durable inbox with its exact body and identity before any
  manual pull or watcher shutdown. The original source must fail this last
  criterion; an unexpected baseline pass invalidates the proposed mechanism.
- Corrected background import handles pre-existing nested folders, newly
  created folders, intact subtree moves, and same-path directory replacement.
  After relocation/re-arm, another independent edit must arrive exactly once.
  A directory-creation/save burst must not leave permanent missing coverage.
- Byte-identical replay does not add logical events. Unrelated directories
  remain outside managed discovery. Symlink entries are never traversed or
  explicitly registered; the existing typed-pull refusal remains degraded
  evidence, and ordinary repair signals restore coverage without restart.
- Count empty directories as well as populated ones. Permit at most 256
  logical directories per watcher generation, including root, `notes`, and
  `comments`. A replacement generation may briefly overlap its predecessor;
  their combined explicit directory registrations remain at most 512.
  Over-budget startup refuses before initial import. Runtime overflow is a
  fixed, content-free failure, not healthy partial coverage. Stale registrations
  are retired and ancestor signals allow repair/recovery.
- On replacement or lost directory coverage, completely arm a fresh generation
  before adoption, retire the predecessor, and perform ordinary typed pull.
  Failed candidate preparation must close only that candidate and retain the
  predecessor's repair coverage. Unchanged directory trees retain the existing
  generation. Verify current-file delivery, retired and failed-generation
  cleanup, and absence of held-old-file-triggered product reconciliation.
- Focused normal and race tests, an independent full-file review, and a fresh
  serialized full Go test/vet/build slot must pass before normal gated commit
  and immediate workbench land. Installer hooks remain in dry-run mode.

## Intended change and scope

Only the watcher implementation, its uniquely named nested-watch regression
file, and this design are in the source partition. Synchronize current real
managed-directory watches before typed pull. Register ancestors before scanning
children, retain queued topology events, and distinguish directory identities
with `os.SameFile` so replacement cannot leave a stale path registration.
Replace the entire backend generation when an existing directory disappears,
changes identity or loses its backend registration. Its hidden child-file
descriptors are otherwise not exposed through the public directory watch list.
Create/remove/rename signals within the managed namespace trigger the existing
settled reconciliation. Preserve cursor, semantic deduplication, privacy,
runtime, capability evidence, store, schema and daemon API contracts.

## Confidence and limits

Runtime acceptance will name the tested OS/backend and retained negative
results. The ceilings bound explicit directory registrations, not all kernel
descriptors: a backend may also observe child files internally. No universal
memory, scan-duration, Close deadline, kernel namespace confinement, concurrent
hostile path identity, live Obsidian/Sync, native UI or provider-delivery claim
is made. Original Task 2 and the whole Mission remain open.

## Acceptance evidence

The first baseline attempt failed during fixture setup: the test confused the
worker's returned claimed operation with its already-completed durable outbox
record. This is an invalid instrument result, not evidence of a watcher defect.
The corrected helper reloads and verifies the exact completed record, its
digests, released lease, single attempt and remote result.

On the actual Darwin host with fsnotify 1.9.0's kqueue backend, the corrected
original-source run was RED (8.415 seconds; raw log SHA-256 prefix `25120b5f`).
Initial nested import, the separate top-level positive control, settled earlier
signals and an independent leaf filesystem Write all passed. The exact nested
body remained absent from the durable inbox before Close or any manual pull.
The first corrected-source run of the same frozen test was GREEN (3.252 seconds;
raw `dc34d8e4`), including exact identity and once-only inbox assertions.

Expanded normal tests passed, including three repetitions (531 passing test
events; raw `09630dd7`). Later strengthened controls passed 177 cases
(22.099 seconds; raw `642ac24f`). The race-enabled run then exposed one genuine
missed replacement-file import (176 passes, one failure; raw `555e53fb`). A
separate frozen replacement-only race repetition reproduced four misses in ten
runs (raw `2211e0bf`). These failures were filesystem notification coverage
failures; no data-race report occurred. The test's original "stale directory"
wording was a hypothesis, not an observed descriptor identity.

A private public-fsnotify probe wrote its criteria before execution. It observed
the old directory Rename and absent directory watch before re-adding the new
directory. The new directory and file had distinct identities. A fresh witness
saw the current-file Write while the original watcher missed it and remained
responsive to a separate flat-file positive control. Writing the held old file
then produced an original-watcher event naming the current path. Closing and
replacing that watcher restored current-file Write detection. All positive
controls passed (4.398 seconds; raw `75289ffd`). This convicts a hidden stale
child-file descriptor on the tested kqueue backend, despite apparent current
directory registration.

The coordinating lane accepted the revised generation handoff and finite
256-per-generation/512-transient bound before the next production correction.
New repeated normal/race verification, cleanup controls, independent review and
serialized full Go gates remain pending. Original Task 2 remains open.


## 2026-10-15 preserved-draft qualification: criteria before current runs

The exact three-file draft is retained in `f6114415` and backup ref
`codex-nested-watch-draft-preserved-f6114415`; normal preservation hooks passed.
The coordinator removed only the independently verified crash-stale worktree
index.lock, then the lane rebased onto whole accepted `a04f9d1b`. Runtime watcher
bytes on current main equal the draft's original flat-watch source. Earlier
hash-prefix results above are historical documentary evidence; their raw private
packets have not been independently located in this recovery. They are not new
current-source results.

The current baseline uses Go's source overlay: exact accepted-main watcher
bytes, and a test-only subset with no future-generation helper dependencies.
The live watcher path is wholly unchanged main, not a hybrid with treatment
scaffolding. Selected regression/helper declarations are extracted byte-exact
from the preserved draft; any new direct-kind replacement companion is frozen
before execution and used unchanged against treatment. Setup/compile errors
are INVALID, not mechanism RED. No full suite is authorized in this lane.

| ID | Required verdict and stopping rule |
| --- | --- |
| N1 | Current flat-watch source reaches initial import and settled independent top-level positive, then a witnessed real deep-file Write fails to enter the exact durable inbox before manual pull/Close. Unexpected PASS refutes this coverage mechanism. |
| N2 | Distinguish nested replacement coverage from kqueue stale-backend evidence: replace the already-watched comments kind itself, with distinct directory identity, settled reconciliation and independent other-kind top-level positive; record current-file Write/durable result before Close. A nested-leaf-only RED does not prove hidden descriptors. |
| N3 | Matching frozen blackbox controls pass with the candidate, including exact binding/source/revision/body and no duplicate logical events; no delayed shutdown import may rescue them. |
| N4 | Full nested-watch targeted group passes three unchanged normal repetitions and three race repetitions; replacement-only real-filesystem cases pass ten normal and ten race repetitions. Retain any failure and stop for mechanism diagnosis, never retry until green. Race mode means the Go detector; absence of detector output alone does not establish event delivery. |
| N5 | Real empty-directory boundaries admit 256 including roots and refuse 257 before startup import. Runtime overflow uses fixed content-free failure, preserves pre-Close durable state, and recovers on witnessed ancestor repair. Shutdown/manual pull are explicitly outside that pre-Close refusal guarantee. |
| N6 | Stable tree retains generation; replacement/lost registration closes predecessor; rejected candidate closes only candidate while predecessor repair coverage works. Add bounded Events/Errors channel-closure observations to closed-API-state witnesses for retired/rejected/final backends. Channel closure is not an independent whole-OS descriptor census. |
| N7 | Stable-tree symlinks refuse traversal; unrelated and held-old-file writes produce no product work during the explicit bounded observation. No TOCTOU confinement, universal Close duration, kernel descriptor/memory bound or live editor certification. |
| N8 | Preserve typed pull/cursor/content-free evidence and current inbox/outbox identity semantics. Coordinate later with integrate6's replay FailureKind/verify_failed when those accepted bytes arrive; no edits to their owner paths. Focused tests/gates only, no provider/native action or full-suite claim. |

Source-bound reasoning refuted two review hypotheses before any guessed fix:
fresh startup and candidate sets begin with an empty prior-directory map. Each
lexical path in a WalkDir is visited once and enters `seen` simultaneously with
registration, so fresh sync cannot trigger the prior-identity or unseen-entry
replacement branches. Thus startup cannot swap its initial handle and candidate
preparation cannot recursively replace. Churn may refuse preparation. Each
generation admits at most 256 explicit registrations; only predecessor and one
candidate can overlap (structural 512 bound). This does not count backend child
file descriptors. Boundary tests and channel witnesses will provide empirical
coverage; no production fix is made for the refuted hypotheses.

Current sample/tools/source hashes and raw results will be retained in
`/private/var/tmp/cm-nested-watch-reconcile-20261015`; historical negatives remain
separate. Candidate treatment is retained old work, not freshly graded GREEN.

Current bounded task: `m-2fc6d03d / t-c1a73034`; Task2 `t-a1fcbeeb` remains open.

N2 baseline schedule frozen before execution: one existing nested-coverage/replacement sample and ten direct-kind replacement repetitions on exact accepted-main watcher bytes. Preserve every outcome, including PASS; only a delivered miss after all setup/positive guards can convict current replacement coverage. Treatment repeats this frozen direct-kind function unchanged. No real provider or large-scale research run.

## Current baseline outcome and resource discriminator (before execution)

Exact-main overlay controls are now terminal: original nested coverage test
fails only after initial import, settled top-level positive and independent
leaf Write (N1). The old nested-leaf replacement companion instead times out
waiting for topology reconciliation, so it is not a fresh hidden-descriptor
observation. The new directly watched comments-kind replacement test fails
10/10 predetermined repetitions only after distinct directory/file identity,
settled replacement, independent notes positive, current-file OS Write and
held-original byte/identity guards. This is direct replacement coverage RED
(N2), not a count of hidden descriptors. Source and overlay pins were unchanged.
Raw event hashes are `16c22a34fd1af1e23ff91857f5f04eeba1a70dfb990c1fbf9f3d321baed46ab7`
and `07cb3f6954163ee24dbca52def50cd2667ec09c869221226c7ff1f2b4b1787b8`.

A separate dependency-source review found a possible physical cleanup defect
in pinned fsnotify v1.9.0 on kqueue: Close marks the shared state closed before
its Remove loop, while Remove returns immediately for closed state. Channel
closure is insufficient to prove each watch file descriptor was released.
This is not yet runtime-convicted here; repeated candidate acceptance is held
pending a small isolated-process discriminator. No module/cache/dependency or
production workaround is authorized or applied by this observation.

The discriminator will use exactly three fresh Close-only fixtures and three
fresh explicit-Remove-before-Close controls. Each has one directory and one
ordinary file; count only its exact device/inode descriptors via owned-process
fstat before Add, while armed, and after both channels close. Criteria: before
zero, armed positive, final zero; fixed bounded channel drain, no path/body
output. A Close-only nonzero final count paired with clean Remove controls
convicts cleanup independently of event ordering. Compile/setup failure is
INVALID. The isolated child owns all fixtures/descriptors, is waited/reaped,
and retains measured failures even if fixture-only cleanup follows. This is a
finite diagnostic, not permission to alter shared module cache or silently
adopt a new library version. Resource bounds and repeated matching/race gates
remain pending until the measured result is graded.

### Actual dependency cleanup RED and authorized prerequisite

The frozen standalone probe SHA `4f14bd526275d111d2e3db85c9b1aa3eed23921c99f70bf54d4ac0712f1a6c02`
compiled naturally exit 0. Its isolated child ended naturally exit 1 in 0.010s.
Each of three Close-only fixtures had zero exact fixture FDs before Add,
one directory plus one child FD while armed, and the same two FDs after Close
and both channel closures. Each of three independent Remove-before-Close
controls released both FDs. Exact-identity cleanup after measurement reached
zero in all six cases; the failure verdicts were retained. Stderr was empty,
no path/body/FD number was emitted, and both launched leaders were joined.
Raw stdout SHA: `621601e7efd4b644fb17f0b2e872b81dc0942f6257cae0e513304e92155578f9`.

This convicts an inherited pinned-dependency cleanup failure; generation
replacement would amplify it. It does not newly certify the candidate or
whole-OS closure. Public Remove-before-Close cannot generally enumerate
hidden child names after parent retirement, so that positive is a control,
not a complete proposed remedy.

The coordinator authorized a separate first dependency commit: use cached
fsnotify v1.10.1, repeat the exact probe, document the dependency, then run
internal/watch and collabsync focused normal/race checks. No fork/vendor or
module-cache mutation. If the probe remains RED, stop for the separately
specified wrapper/known-limit treatment. Full-suite grading stays with the
integration batch; generation matching/repetition resumes only after the
prerequisite passes. Original broad Task 2 stays open.


## Same-dependency generation comparison, criteria before the new sample

The fsnotify prerequisite is qualified and accepted for integrate7: exact probe
Close-only 3/3 leaks on 1.9.0 became 0/3 on 1.10.1, with explicit Remove controls
clean. Ordinary-root/file inode counts and all 1479 consumer test nodes passed
normally and with race detection. This is separate dependency evidence; the
original generation work remains unqualified. The existing workbench has now
adopted whole main a33b5057; its owned candidate/test bytes are unchanged.

Before any new generation matching, freeze the same accepted flat watcher and
blackbox test subset against fsnotify 1.10.1. Run one N1 deep-edit sample and
one directly watched comments-kind replacement N2 sample, separately. Initial
import, independent top-level positive, settled prior signals, exact OS Write,
identity/body/provenance assertions and pre-Close durable checks stay identical
to the earlier frozen tests. Preserve the old nested-replacement companion as
a separate topology control; its topology timeout is not hidden-FD evidence.
Unexpected PASS refutes the respective mechanism after dependency upgrade;
setup/error/identity/positive-control failures are INVALID, not defect RED.

Then run the exact same frozen blackbox subset on the retained generation
candidate with the same dependency. Require all three cases to pass, without
manual pull/Close rescuing a missed import. Only after that comparison passes
run N4's predetermined normal/race repetitions and N5-N8 resource/scope/repair
controls. Stop and retain any unexpected failure before further acceptance.
Use separate baseline-1101 and matching-1101 packet directories, explicit022,
private short HOME/TMP, jobs2/nice15 and source/tool/overlay pre/post hashes.
Neither old dependency evidence nor channel closure is a renamed-generation
FD census; do not certify that stronger claim without an exact inode witness.
No full suite, native editor/provider, install or root land is authorized.


### Actual same-dependency comparison and predetermined repetitions

On fsnotify 1.10.1 the exact flat-source baseline still failed N1 only after
initial import, settled top-level positive and witnessed independent deep-file
Write. The nested-replacement companion reached only its topology timeout,
not a hidden-descriptor observation. The direct watched-kind N2 sample failed
after distinct directory/file identity, settled notes positive, witnessed
current-file Write and held-original guards. Baseline phases ended naturally
exit 1; raw hashes cac1a328bc0f773f5ee7bf7d83630146d2348e2a11b00db13d34cd6665cdf569
and 7fdfc6616197f351d644e76ab8d16b02135862a42ffe2c3356743e87709b9654.

N3 PASS: the identical three frozen blackbox cases passed with the generation
candidate on the same 1.10.1 module/sum/tool pins (14.972 s, three test nodes,
exit 0; raw 0626ee120b7ee200211be68fcc0fe78456c26a118067e396014936ada36a39f7).
Durable exact body/source/binding/revision/provenance and once-only checks
preceded manual pull and Close; shutdown cannot rescue these verdicts.

N4 PASS: all predetermined repetitions ended naturally exit 0, with no skips
or race reports. The full new generation group has 14 methods and four
subcases (18 nodes): each appeared exactly three times normally and with
race detection, 54 passing terminals per phase. Both replacement methods
appeared ten times normally and ten with race detection, 20 passing terminals
per phase. These are four passed package phases, not a full Go suite.

| Phase | Seconds | Raw stdout SHA-256 |
| --- | ---: | --- |
| Normal, count3 | 60.160 | f6594c4199cce60deab9bb93ebafde7cefa77c838ca34d91e8f7cef565ff37fe |
| Race, count3 | 69.320 | 2f5908304bedef09e8866147f16b156e7827b4ed653ae78bdd58522b28ca9db8 |
| Replacement normal, count10 | 64.023 | 99d380b6c4ec344a2da5cac1653bded764dfb66f22119dcee06588eb12daa29c |
| Replacement race, count10 | 72.044 | 3a10405302d97e056004653cdd8077d4a5a516fe13865b9b1d888d88abe64ced |

N5-N7 controls are included in those repetitions: 256 explicit registrations
admit, 257 refuse before initial import with unchanged durable bytes; runtime
overflow remains degraded with zero imports/pulls and recovers after an
independently witnessed ancestor rename at 256. Stable/lost/replaced
generations, factory-error and candidate-preflight failures, preserved
predecessor repair, retired/rejected/final backend closed API and both-channel
closure all pass. Symlink refusal/recovery, unrelated and held-old-file
750 ms no-work observations, exact durable identity/cursor and byte-identical
replay checks pass. The 512 overlap bound is structural (two times 256),
not a measured total kernel FD or memory limit.

Source review found no concrete blocker in candidate
270c4843fe5d4ae3b4afefcea91f92429cff3fafba46cc9091d791d024644c31.
Point-in-time Lstat/SameFile is not atomic path confinement. Root-directory
replacement itself is outside demonstrated coverage, repair requires a signal
on retained watches, and failure controls do not cover every possible partial
Add failure. Modern backend Close handles recorded hidden child watches, but
channel closure is asynchronous and is not a renamed-inode FD census.
No universal Close deadline, whole-process descriptor/goroutine closure, live
Obsidian/editor certification or arbitrary hostile-churn claim follows.

N8 final compatibility gate now covers the complete focused Local Markdown
family once normally and once under race detection, plus the design-ID gate,
CLI compilation and normal commit hooks. This is not another full-suite
claim; coordinator integration remains responsible for the full Go batch.
Original Task2 and broader adapter certification remain open.


The final complete focused Local Markdown family passed normally (68 test
nodes, 35.698 s) and under race detection (68 nodes, 50.157 s), zero skips or
failures. Raw hashes 770195b3f3263a247b7ce6ef702f97add008a934fd7aad05463c45ae03fe16b7
and c14f6a301d79ff59bb9f71cb46fc44608a3c921beecc97115eebdabfcbd4627f.
Both package phases ended exit 0, sources stayed frozen, and stderr was empty.
This completes focused N8 compatibility evidence while full Go integration
remains with the coordinator. CLI compilation, design-ID gate and normal
commit outcomes are bound in the private final receipt after they run.

Final design-ID gate passed one named test (26.178 s; raw
17407716aab97dcde1959a7ea815ebcf775db766914f55c3b33c7cb078a35378).
CLI compilation passed in 4.447 s; the produced binary was not executed or
installed. Normal commit-hook outcomes are retained in the final private
receipt, with full-suite/integration grading deferred to the coordinator.


## Accepted-land reconciliation (2026-10-21)

The coordinator approved a documentary reconciliation after ancestry-first
review found that the selected qualification child still said pending. The
author commit `5f7393177793b1c442a1b246df54d99e6e938442` is not a trunk
ancestor; its explicitly recorded, byte-identical accepted cherry-pick
`0e39347c98889ab45e06990ac5e11656906c6424` is. The fsnotify prerequisite
likewise reached main as `4d285b421810d1a4c50dcdb4fa6e58f8ad1d0111`,
equivalent to author `d379e4af69cde737de99eca92dbbac7895ea292c`. The
current dependency remains fsnotify 1.10.1.

At audit base `4a6749c9242411a2710aae765a72e4e4189fbd9b`, the watcher,
nested regression file and this design's pre-addendum bytes exactly matched
the retained generation READY pins. Independent review rehashed all eight
raw JSONL logs against the qualification receipt: the three matching controls,
54 normal and 54 race group terminals, 20 normal and 20 race replacement
terminals, and 68 normal plus 68 race Local Markdown family terminals passed.
The earlier flat-source RED, invalid/topology-only observations and dependency
cleanup discriminator remain recorded above and in the original packet.

This is accepted-ancestry and retained-focused-evidence reconciliation, not
a new test run or fresh current-main full-suite certification. No watcher,
test, dependency, runtime, or capability changes are made. Only
`m-2fc6d03d / t-c1a73034` closes; the parent remains `now`, and the six
other open adapter tasks, including broad `t-a1fcbeeb`, stay open.

The claim ceiling is unchanged: 512 is a structural overlap bound on explicit
registrations, not measured total descriptors or memory; 750 ms silence is
a finite observation. Backend closed-state/channel witnesses do not prove
whole-process, renamed-inode FD or descendant closure. Root replacement,
arbitrary partial-Add failure, hostile churn/TOCTOU, universal Close deadlines,
live editor/Obsidian certification and Obsidian Sync remain unqualified.
The durable configured vault's explicit push-only setup still enables no
automatic Pull/watch; any such opt-in needs a separate approved contract.
