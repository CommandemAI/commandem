---
mission_id: m-2fc6d03d
---

# Local Git Comment lifecycle acceptance

## Trigger, evidence, and scope

The shipped standalone Git CLI controls prove an approved Comment create,
completed replay, saved Pull, and stale-edit refusal. The package-level Git
delivery test additionally proves a healthy edit. Neither exercises the actual
CLI's healthy Reply, React, Resolve, and deletion of an existing managed Comment
file. The generic Git conformance delete uses a derived, never-created source
ID, so its tombstone does not prove removal of an extant document.

This unit adds only `test/e2e/collaboration_git_comment_lifecycle_test.go` and
this design record. It reuses the existing local Git/real CLI helpers unchanged.
The coordinator selected the separate task `t-0febb892`; only that task is
completed by this bounded acceptance. Other Mission 610 tasks remain open.
There are no production, shared fixture, command registrar,
adapter, core contract, guide, or native UI changes.

## Criteria registered before execution

G1. One test-owned local bare repository receives a parent Comment and a reply
through the actual compiled CLI. Each stage supplies its exact request to
`--preview-git-delivery - --json`, then supplies the returned plan and exact
approval digest to `--apply-git-delivery - --approve-digest ... --json`.
The plan must retain the exact typed source and request flags, with only the
documented normalization of omitted privacy mode to Standard and the configured
remote URL to the canonical test-owned bare directory. These expected values
come from fixed fixture facts, not the returned plan. It must name the requested
operation/source and the preceding observed
remote revision (or `missing` for a new object). The saved operation must retain
the reviewed payload, digests, one acknowledged result, and the exact receipt
identity. No source origin or network repository is selected.

G2. The same reply is edited, reacted to, and resolved through that CLI path.
Independent real Git reads of the bare branch verify exact framed Markdown,
parent, mention, attachment, reaction, resolution, target, source revision,
binding, and remote identities. Edit changes the exact body. React and Resolve
receive deliberately different body canaries but preserve the edited body;
their approved writes must contain only their respective portable field.
Each returned content commit is an ancestor of the branch tip and its sidecar
provenance agrees with the acknowledgement. The tip may be a later bookkeeping
commit and is not required to equal the content revision.

G3. A saved CLI Pull after every stage yields exactly one new pending typed
observation and a repeated Pull yields zero. Typed `RemoteChange` payloads must
join the exact acknowledged remote identity/revision and portable fields to the
independent bare-tree observation. Pull is observation only; it does not apply
the Comment into native state.

G4. Delete targets the same reply whose managed Markdown file was independently
observed to exist after Resolve. The current bare tree must remove that exact
file, retain the parent file, and retain the reply's content-free tombstone
index entry. Tombstone metadata and the typed deletion observation must scrub
body, title, parent, display path, mentions, attachments, reactions, and resolved
state while retaining the exact deletion and provenance identities. A witness
control will deliberately restore the deleted file in a separate test-owned
clone and publish only to that fixture's local bare repository; the same bare
tree observer must reject it. A second control introduces a valid but unsrubbed
parent field in the current tombstone index; the same observer must reject it.
Neither control changes production or weakens the healthy acceptance predicate.

G5. Completed Delete replay returns `created=false` with the exact acknowledged
operation, binding, review, remote identity, revision, and done state. Saved
operations bytes and ordinary-file bytes/modes/mtimes/inventory, ordinary HEAD,
and the bare branch tip remain unchanged. A callable Git shim delegates local
commands to pinned real Git but records and refuses `clone`, `fetch`, `push`,
and `ls-remote`; completed replay must not call those transport verbs. A
separate actual CLI preview must reach that same shim at its first remote
transport, `ls-remote`, after local `git init` and configuration, and be refused,
proving the tripwire is delivered. Local
checkout/configuration/state reads are allowed:
the accepted replay path reconstructs selection and reads its durable operation.
This criterion does not claim zero filesystem reads or zero subprocesses.

G6. All six acknowledged outbox operations and their outbound receipts remain
joined and immutable as later stages proceed. The recorded Edit content commit
still contains its exact historical body after Delete, and the earlier outbox
payloads retain their approved body history. This retention is intentional;
current tombstone scrubbing is not a claim of erasure from Git history or the
durable outbox. Apply/Pull CLI receipts must not disclose the synthetic private
body or portable metadata canaries. Previews intentionally contain the reviewed
request. Preview leaves persistent fixture files unchanged. The ordinary
checkout witness excludes only the existing explicitly owned Git workspace
subtree and normalizes ancestor directory clocks, as the accepted helper does.

## Calibration and invalid outcomes

The healthy lifecycle, actual transport-tripwire preview refusal, restored-file
tombstone rejection, and unsrubbed-parent tombstone rejection are required
discriminating controls. Diagnostics name the failed criterion or stage without
printing source bodies, plans, durable payloads, or raw metadata. CLI compile,
fixture setup, missing Git, timeout, malformed observer input, and a tripwire
that was not called are calibration failures, not evidence of an adapter defect.
An unexpected production-path failure stops the chain for coordination; no
production fix is authorized by this acceptance-only scope.

## Causal mechanism and claim limits

The gap is consumer acceptance coverage across the existing review/outbox/Git/
typed-Pull boundary. Direct capability declarations, create-only CLI evidence,
and deletion of a missing ID cannot supply the independent extant-file and
metadata-only transition witnesses. The change instruments those transitions
using only temporary local repositories and private support/HOME state.

No live authentication, provider quota, catalog certification, remote-host
compatibility, native import, conflict resolution, or private destination badge
is inferred. Initial source preparation executed no local fixture or gate;
the actual acceptance outcomes are recorded below.

## Acceptance ledger

The initial source freeze `ca3d9974` is **INVALID SOURCE**, retained without any
execution. Independent review found three fixture defects: `FieldWrite` uses
`LocalField`/`RemoteField`/`Value`, rather than `Field`; the core normalizes
omitted privacy mode and configured remote URL; and preview's first transport
is `ls-remote`, after local initialization and configuration. The original
clone expectation was wrong. Only this new test's expectations were corrected
from the inspected existing contracts. There was no runtime RED, compilation,
production change, or calibration verdict from that source packet.

Source preparation: authored and formatted; source review remains separate from
runtime acceptance. The original source-preparation ledger recorded G1–G6 and
all runtime controls as **NOTRUN**.

The first actual lifecycle sample, on the adopted `d3e0332e` base, is
**INVALID CALIBRATION**, not a product RED or acceptance PASS. All six parent,
reply, edit, react, resolve, and delete stage witnesses completed their actual
CLI delivery, independent bare-tree, and typed pending Pull assertions. The
post-lifecycle historical Git/outbox retention assertions also completed.
The transport-tripwire calibration then failed its combined result predicate;
completed Delete replay and both tombstone observer corruption controls were
not reached. G1/G2/G3/G6 assertions were observed within an invalid sample;
G4's corruption controls and G5 remain pending.

Source attribution: the calibration copied the final deleted reply request,
changed only its source ID/revision/tombstone flag and operation to Create,
and retained the nonempty parent ID. The existing `PreviewProjection` contract
refuses Comment Create with a parent before remote observation. The generic
fatal retained no individual exit/stdout/stderr/marker classification, so the
actual differing predicate terms are not independently reported by that run.
The correction clears only the synthetic calibration source's parent ID and
logs fixed result classifications and marker counts before the unchanged
acceptance predicate. No production, contract, helper, or runtime behavior
changes. The separately released corrected lifecycle sample passed on the same
adopted base; the invalid sample remains retained rather than reclassified.

The exact failed source/design/TOML and raw receipts are preserved privately
in `git-invalid-calibration-v3-20261013T161520Z`. The guarded receipt SHA256 is
`d86fb4946d14901a68bb87790eeefb6bf0c873b05fc3ba2e32e360db0fa92dbe`;
raw stdout SHA256 is
`9daf210f0e42eef240a677efc258f193a93e4dcd6f0a74f501a42ac6058caf3d`.
The run exited naturally with no timeout; both owned process groups closed
and all before/after source, partition, base, and driver guards matched.

Corrected sample verdicts: **G1–G6 PASS** for this bounded local fixture. The
actual compiled CLI completed all six lifecycle deliveries and per-stage typed
Pull deduplication checks. React and Resolve preserved the independently
observed edited body despite their differing input bodies. The calibrated
preview reported exit 1, empty stdout, the exact fixed stderr, a readable
`ls-remote` marker with one line, and an empty synthetic Create parent.
Completed Delete replay retained its exact acknowledged identity and saved
bytes, bare tip, ordinary HEAD/tree, with zero transport calls. Both actual
local-bare restored-file and unsrubbed-parent controls were delivered and
rejected by the same tombstone observer. Historical Git/outbox retention and
receipt privacy assertions completed.

The corrected run returned one named PASS, zero FAIL, zero SKIP and a package
PASS in 10.830 seconds, with natural exit 0, no timeout, closed owned process
groups, and matching before/after guards. This is not a performance claim.
Guarded receipt SHA256:
`3979e8929635c034515695386c9c831a08ee6ae21a878d59e542556ef29780e5`.
Raw stdout SHA256:
`110a666eb6d24207cb2e8f6d73d8d50a1c31da9c2edce9bd126b91d93476bd44`.
Exact qualified bytes and receipts are preserved privately in
`git-qualified-v4-20261013T164512Z`. No product or helper change was required.

Final acceptance used the whole clean accepted `a07171a3` main snapshot and
the unchanged qualified test bytes (`6e0cf5f0`). The unfiltered command
`go test -p 2 -count=1 -json ./cmd/commandem ./test/e2e` passed naturally:
3,759 CLI and 1,129 e2e test nodes, 4,888 PASS, six inherited optional SKIP,
zero FAIL, and both package PASS. `TestLocalGitCommentLifecycleCLI` ran and
passed exactly once, including all six delivery witnesses, the fixed
`ls-remote` tripwire classification, completed replay with zero transport
calls, and both delivered tombstone corruption controls. Thus G1–G6 remain
**PASS** on the final adopted base. The six skips were `TestRouteDeterministic`,
`TestSiteDocsBrowser`, `TestSiteDocs637LocalStarterSearch`,
`TestSiteLaunchBrowser`, `TestSitePolishBrowser`, and
`TestSiteReferenceOfflineBrowser`; none was added or excluded by this unit.

The scoped `-race` run of the same lifecycle passed with one PASS, zero FAIL,
and zero SKIP. It instruments the test, independent observer, and shared-library
caller; the harness-spawned real CLI remains a normal build. `go vet ./...`
and `go build ./...` passed with empty stdout and stderr. This does not claim
a full `go test ./...` run. The full, race, vet, and build gates exited naturally
without timeouts, reaped their children, and left their owned process groups
empty. Exact source, protected-eight, partition, empty-index, base, clean/stable
primary, and pinned-driver guards matched before and after every gate.

All final gates used Go 1.27.2, jobs 2, nice 15, offline module resolution, a
private native Darwin HOME without a global support override or inherited
provider credentials, and short physical `/private/var/tmp` fixture paths.
Known source-derived socket paths fit the configured path budget; this is not
a general platform or path-compatibility claim. Vet initially stopped before
launch when its fresh census found foreign McBotem Go actors. That prelaunch
record remains retained. The coordinator then allowed only the observed
McBotem family to coexist with bounded vet/build and these normal hooks;
the actual subsequent vet/build launch censuses contained no named heavy
actors. No foreign completion, whole-machine quiet, or performance claim is
inferred. No full-suite retry or control replay followed the stop.

Final guarded receipt SHA256s are
`3052fd0bda63769720c84b0d83a2535a9d5ed18203176298f35b36cced2d48df`
(full CLI/e2e),
`43dd8a00e77275983c763a6e80d02a33a6be9c130cb282341bf6b0aeddf84e7c`
(scoped race),
`19c2c8e9f1979b3d4740bff9dd6e44268b0deb1a4a30e6594d40d44b510e915c`
(vet), and
`d35261b715de24ccff7218e165fe9657bac99719d36e3bac1982d4ea061eddc1`
(build). Full raw stdout SHA256 is
`fc9c2ada8e9fa1d4be9f17cb2a1632c25bd628a1c8c5f7ea5eb7ba1224a36d62`.
Raw outputs, tested bytes, adoption backups, exact owned stash IDs, and all
negative evidence are retained privately.

The canonical roadmap CLI completed only `m-2fc6d03d` / `t-0febb892` in an
isolated registry with roadmap autosync disabled. Every other task/Mission
and all bytes outside the selected task remain preserved; whole Mission 610
remains `now`. Normal mandatory commit hooks and immediate dry-run-install
workbench land are required integration gates. Their actual outcomes are
recorded by their separate receipts; this pre-commit source freeze does not
infer those future outcomes. No install, restart, push, live provider, or
publication is authorized or claimed.
