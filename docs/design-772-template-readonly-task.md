---
mission_id: m-7aaf3a41
---

# Source-aware, read-only task delivery for Swarm previews

Bounded task `t-7be26da8` supports the still-open S8 CLI. Its preregistered
criteria are private `cm-template-readonly-task-proposal-20261018/CRITERIA.md`,
SHA-256 `fd86dbab6bd68549f1ce11001d852b5745d44218f6bf7a4981ffa4cce7174eda`.
Criteria and exact source scope were approved before this unit's authoring.

The public CLI discriminator observed two-pass expansion: `Render` substitutes
custom values into inline/roster task text, then the old Plan task helpers scan
that rendered text again. A parameter containing `{{project}}` changed into the
destination name; an inserted Git-context placeholder invoked only the owned
fake Git. The recipe custom-parameter path was healthy and remained opaque.
These bounded results identify a delivery mechanism, not an owner-data incident.

The additive `TaskForReadOnly` and `WorkerTaskReadOnly` methods admit only plans
with original Render provenance and unchanged public fields. Render stores raw
source task text privately, separately from its unchanged display fields, plus
a deep snapshot of all public Plan values. Manual, JSON-roundtripped or modified
plans refuse without an unsafe legacy fallback. An unchanged value copy remains
admitted; restoring an edited public field exactly also restores equality. No
concurrent mutation or historical edit tracking guarantee is claimed.

The new methods render original task source once, keeping custom replacements
opaque. Active raw source Git variables `diff`, `staged`, `status`, and `files`
refuse before the recipe engine can launch Git. An inserted custom value or
Task.Input stays literal. The caller-supplied recipe getter can itself perform
IO; its safety remains the caller's responsibility. The methods promise no own
Git-context subprocess, rather than universal purity of arbitrary callbacks.

Old mutable Plan helpers, their established semantics, public Plan JSON,
parser, store and recipe engine remain unchanged. This qualifies a new preview
delivery path rather than silently redefining historical APIs. Complete public
CLI delivery is a separate S8a gate; execution remains deferred.

## Evidence

The initial new methods deliberately delegated to the old task helpers after
provenance admission. That actual run had 27 failing test nodes: 12 literal
inline/worker leaves, 12 active Git-context leaves, their two parents, and a
copied-source expectation. Its 33 healthy/opposite nodes passed. Before the
callback amendment below, the matching implementation passed 60 focused nodes
and 113 complete-package nodes normally and under race, with no skips.

A review found a second mechanism: a synchronous recipe getter could mutate
public Params or Task.Input after admission and before delivery. The root
approved an additive criterion before writing its new assertions. Both actual
mutation arms and their parent failed, while the healthy getter and original
getter-error opposites passed. Each getter ran exactly once and the authored
Plan mutation was observed before the false task admission. Rechecking the
provenance after a successful getter returns makes the identical five-node
control pass; errors preserve their original cause and do not invoke a second
getter. This handles synchronous callback mutation, not concurrent mutation.

The final changed-source focused suite passed 65 nodes (1.458 seconds). The
complete affected package passed 118 normally and the same 118 under race
(1.079 and 5.762 seconds), with zero skips or failures. Scoped vet/build exited
zero. Removing the private field, capture call, import and new helper/method
section recovers the entire old render.go byte-exactly; all ten other existing
swarmtemplate files remain exact. Normal commit hooks are a separate final gate
in the READY receipt. All bounded controllers were waited and owned process
groups absent at their recorded checks.

An evidence-filename error overwrote the first main-discriminator raw log and
result with the callback run. The first delivered measurement summary and its
exact source hashes survive, but that original raw log does not. The callback
receipt was separated, and a distinctly named replication of the saved exact
initial source/test variants reproduced 27 failures and 33 healthy passes.
That replication is not represented as the original run. Its variants match
the original measured source hashes exactly. Later runners refuse existing
phase filenames and create logs/results exclusively. Both this correction and
all earlier passing and negative phase summaries are disclosed privately.

All data, templates, destinations and fake binaries are privately authored;
no provider, owner store, native app, installation or full suite is involved.
