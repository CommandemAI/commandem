---
mission_id: m-7aaf3a41
---
# Deliver template provenance into the real launch record

Bounded task t-8b8c65c7 addresses one remaining S8 delivery seam. The model
already has TemplateRef and Swarm.Template, the report already projects it,
and the template renderer already pins saved version provenance. The private
swarmSpec/beginSwarm path did not carry it to Store.Create. This source-level
gap is not evidence of an incorrectly attributed owner run.

The exact scope is an optional private reference on swarmSpec, a value copy
into the existing record before Store.Create, new focused tests and this doc.
No schema, template store, renderer, caller admission rule, detach path,
provider or public execution behavior changes. Legacy nil-template and
constructor behavior remain unchanged. Public run/execute and version/revision
admission remain separate work. Startup no-write investigation also remains
a separate source-only audit, not repaired by this provenance unit.

Criteria were frozen before authoring in the private study directory
`/private/var/tmp/cm-swarm-template-launch-author-20261018/`. The initial
compilable optional-field variant deliberately leaves beginSwarm ignoring it.
The new test creates a real private launch record, reloads it and requires the
exact supplied name/version/revision. Missing field compilation is invalid,
not the intended semantic negative. Nil spec, legacy nil-template origins,
parent-supplied ID, roster routing/caps/verify/plan revision and durable value
snapshot are healthy opposites, with no real fleet/provider dispatch.

The value-copy implementation does not certify
that an arbitrary supplied reference is authentic: caller source/schema/
version validation remains the caller's responsibility. Mutation after launch
checks the durable stored snapshot, not otherwise inaccessible in-memory
pointer identity. No owner store, provider/network/spend, native UI/VM, install,
push, restart or repository-wide suite is exercised.

## Observed chain and bounded qualification

Criteria SHA-256:
`b932d04c45d8a36bd71781cec15bd3ebf07e76b9bb4ddff1fbf1017b6f6e4948`.
The initial optional-field variant compiled and created the actual private
record but did not persist its supplied template: one semantic failed node,
with five healthy opposite nodes passing. The failure was at the reloaded
record's exact name/version/revision assertion, not fixture setup or symbol
compilation. The same tests passed all six nodes after the four-line copy.
Source input remained unchanged during launch; later input mutation did not
change persisted bytes. That is durable snapshot evidence, not a separate
in-memory aliasing certificate.

The existing focused launch/Detach inventory plus new tests passed 17 nodes
normally and the same 17 under race. Entire affected swarm and swarmtemplate
packages passed 42 and 53 nodes respectively, each normal and race, with no
skip or failure. Scoped vet/build and the numbered-design Mission-ID gate
passed. All owned commands were waited and their groups absent; no outer
expiry or emergency signal was needed. Two launcher-only setup errors (a
transferred plan-key name and a mistyped Python entry path) occurred before
Go or phase execution, are retained separately as INVALID, and are not the
semantic negative or an accepted test result. No phase log was overwritten.

Explicit gofmt returned no unformatted file. Removing only the optional
private field and the copy restores the original existing launch source
byte-for-byte. Every other pinned launcher/model/store/detach/Cobra source and
old test remains unchanged. Current status is the narrow persistence seam
qualified; template caller admission, public execution, detached transport
version/revision pinning and whole-process startup no-write behavior remain
open separate units. No full CLI/E2E chain or repository-wide test was run.
