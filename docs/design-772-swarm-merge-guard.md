---
mission_id: m-7aaf3a41
---

# Committed-blob verifier guard prerequisite

Trigger: the S10 planner cannot authorize merge from caller-provided guard
booleans. A later scratch engine needs an actual observation of exact committed
source, using the existing `verifyguard.Scan` and `Severe` policy unchanged.

Criteria frozen before authoring: a private real-Git baseline collector that
mislabels modified old tests as newly added must wrongly admit a weakened test,
while ordinary implementation edits and newly added coverage remain eligible.
The same test must reject that admission after provenance is derived from the
raw Git status. Missing API or compile failure is not the semantic negative.
Additional controls require committed blobs instead of dirty worktree decoys,
raw NUL filename identity, bounded incomplete-input refusal, and canonical severe
versus advisory opposites. The actual host evidence is recorded below.

`InspectCommitted` is a read-only prerequisite, not a merge command. Its valid,
complete evidence names both exact commit IDs and all canonical findings. Zero
or incomplete evidence is ineligible. Regular changed Go blobs alone feed the
unchanged Go-focused scanner; unparseable source still needs the real build/gate.
An unchanged old flaw is not rescanned as a changed verifier. This is neither
source authenticity nor a certificate that a selected Mission is correct.

Budgets: metadata 1 MiB aggregate; each Go blob 1 MiB; inspected Go blobs 16 MiB
aggregate; 4096 raw diff records; each Git post-start wait 30 seconds; inspection
context 120 seconds; pipe drain 1 second; stderr retained at most 8 KiB. Overflow,
partial framing, nonregular Go modes, mismatched sizes, unsupported platforms,
missing/wrong-type objects and process errors block as invalid, not clean.
Byte accounting counts actual pipe bytes delivered, including a copier overflow
chunk, separately from retained capture; it does not bound Git memory or storage
reads. Synchronous process Start and pure AST scanning are not preemptible by Go
context; expired context is checked before admission, but the 120-second
context plus bounded drain/cleanup is not a hard wall-clock guarantee.

Darwin/Linux use a newly owned process group and exact group-only cancellation,
then direct-child Wait and capture joining. An initially remaining/unknown
group stays invalid even if a bounded post-kill observation finds it absent.
Host fixture controls separately observe exact group closure; grandchildren
are not reaped through a portable public API. Escaped sessions/descendants are outside that
claim. Other platforms refuse before Start. Cross-compilation is not runtime
qualification. No provider, source execution, fetch, checkout, index/ref writes,
engine, CLI, install, push or native UI is part of this unit.

## Evidence and confidence (2026-10-18)

The real private-Git wrong-provenance baseline admitted a weakened old test as
`test-added`: one bad leaf and its parent failed; healthy implementation and
ordinary new-test leaves passed. Correcting `Added` to raw status `A` made the
same four nodes pass. This convicts the adapter provenance mistake; a missing
API or compiler refusal was not counted as a semantic negative.

The complete planner+guard package then passed 144 nodes normally and under
race detection, with zero skips. The unchanged canonical verifyguard package
passed 31 nodes in each mode. Controls cover modified/deleted/renamed old tests,
new skip and init-exit exploits, ordinary main exit and NaN advisories, exact raw
filenames, real pinned objects despite inverse dirty worktree decoys, exact
index/ref/config/worktree preimages, nonregular sources, replacement objects,
hostile environment/config helpers, missing partial-clone objects, malformed and
short metadata/blob responses, exact/over byte and record limits, full findings
before display, and actual owned timeout/cancellation/inherited-pipe closure.

Two fixture errors were retained rather than relabeled as product defects. A
first config-marker fixture invoked its own fsmonitor during its setup `git add`
(141 passing nodes and one setup-invalid failure); moving that setup before
hostile config and proving marker absence qualified the intended observation.
A delayed-before-receipt helper made the original timeout fixture fail on its
missing PID file. That setup-invalid negative exposed an assumption about helper
scheduling, not a collector regression. The corrected timeout control proves
actual Start/direct-child Wait and exact owned group absence from private
transport diagnostics, while helper-body delivery is explicitly unknown when
not observed. Parent cancellation and inherited-pipe controls require a real
readiness byte through a private nonblocking FIFO, with a checked read deadline,
fd closure and run-goroutine join. These ten focused process nodes pass normally
and under race detection; production deadlines were not widened.

Linux amd64 and Windows amd64/arm64 package builds and test-binary compilation
pass. Those binaries were not executed. Darwin arm64 is the only runtime host
qualified here; Windows is intentionally unsupported before Git Start. Focused
vet/build, numbered-design Mission-ID and normal commit hooks are checked.
No full Go suite, actual source execution, network/provider, merge, install,
push, restart or native UI was performed by this author lane.

The private evidence root is `cm-s10-blob-guard-author-20261018`. It retains the
frozen proposal/criteria, source pins, original semantic baseline, setup-invalid
histories, exact matching JSON test events, process controls, compile-only
receipts and final protected-file checks. This unit remains a prerequisite;
S10's engine, scratch gate, ancestry/live-ref checks and primary integration are
still separate unfinished work. It does not authenticate callers, commits or
Mission correctness, sandbox a verifier, guarantee escaped-descendant cleanup,
or detect every exploit/language. Malformed Go source still requires the real
build and outcome gate.
