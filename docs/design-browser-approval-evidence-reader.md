# Bounded approval evidence reader

Mission `m-607916b1`. This unit adds a library, not an `approvals --explain`
command, browser grant, browser adapter or automatic approval policy.

## Trigger and evidence

The owner reports projects repeatedly requesting browser access. The owning
permission layer remains unknown. The shipped timeout-retirement correction
does not establish which browser, adapter or operation originated a request.
Previously qualified synthetic handler controls demonstrate that the proposed
explanation command and isolated startup path are absent. They are not
evidence of an unauthorized history disclosure or successful browser reuse.

The existing interaction-events reader serves metrics. Its event key excludes
outcome and source, so its deduplication can erase conflicting records needed
for an explanation. Its pathname open and tail reader are also unsuitable for
a diagnostic that must refuse a writerless FIFO and stop at a captured extent.
The new library leaves the shared journal, writer and metrics projection intact.

## Reader boundary

`approvalexplain.ReadSource` accepts an existing trusted directory and one of
three fixed journal categories. It does not initialize or migrate support
state, search directories, open the approvals registry, acquire locks, or write
anything. Darwin/Linux open the root descriptor and fixed flat leaf with
nonblocking/no-follow flags, then admit only a regular descriptor. The final
root and leaf cannot be symlinks. Absolute root ancestors are the caller's
trust boundary; this is not a claim of whole-filesystem ancestry containment.
Other platforms return explicit unavailable coverage until qualified.

The reader captures the admitted descriptor size and requests at most the
newest configured bytes inside that extent. Growth cannot turn the read into
a moving EOF loop. Row headers are selected backwards before JSON decoding;
the byte and row ceilings use the existing 8 MiB and 20,000-row maxima.
Truncated/torn rows, omitted bytes/rows, invalid or expired evidence, descriptor
size/mtime changes and unavailable inputs remain explicit incomplete coverage. Duplicate
top-level JSON keys, including case/Unicode simple-fold aliases targeting one
typed field, are invalid evidence. An actual eight-case both-order synthetic
control failed before canonical folding: the typed decoder silently selected
one conflicting privacy/outcome/source field. The single case-alias and
unrelated-future-field opposite passed. Each key is folded once, avoiding
quadratic pairwise matching. This is neither an atomic snapshot
nor authentication of the journal writer.

Explicit retained Incognito/Strict events are excluded in both reader and
projector, with incomplete evidence and a categorical excluded-row count. A
synthetic draft control failed before this filter: the file reader and direct
projector both produced an observed allow from such rows. Standard and legacy
absent-privacy rows remain healthy opposites. This convicts the draft reducer,
not an assertion that a production Incognito journal was persisted or exposed.

Candidates remain package-private. Serializing a read result exposes only
categorical coverage and counts. The projector matches an exact case-sensitive
approval ID, deduplicates only identical validated typed events, and retains
same-key outcome/source contradictions and nonempty context conflicts. Missing
context reduces certainty without inventing a contradiction. Raw IDs, paths,
context, reasons, tool names and arbitrary provider tokens never appear in the
exported explanation.

The output describes recorded local evidence. It does not establish a current
pending request, active grant, external browser consent, or browser ownership.
A network action class does not identify a browser. No permission is created.

## Qualification and remaining work

Qualification uses only synthetic files: a regular healthy opposite, a real
writerless FIFO in a bounded joined child, descriptor-relative symlink and
directory refusal, deterministic append after metadata capture, exact-ID and
conflict permutations, and serialization canaries. The legacy-reader controls
are explicitly tagged contract probes: a failure means that generic reader
cannot safely supply this diagnostic, not that metrics promised these stronger
semantics. They are not ordinary passing release tests.

Runtime results and any failed or invalid attempts are recorded separately in
the session evidence. Compilation errors are not RED behavior evidence.
The qualified focused package has 17 top-level tests and 46 identities including
subcases, all passing both normally and under the race detector; affected
package vet and build also pass. The tagged legacy sample has one healthy pass
and two intended failures: same-key candidate loss and a delivered FIFO block
whose exact child was killed and joined. The new draft privacy and field-alias
controls were observed failing before their respective fixes. Seven isolated Go
source overlays then removed extent bounding, candidate preservation, source
conflict detection, no-follow, nonblocking, privacy exclusion, or field folding;
each failed its intended semantic witness. These controls use private synthetic
files, never owner journals. No full repository suite or live browser test ran.

This library does not make the parked CLI explanation tests pass. A later
separately coordinated adapter must use read-only support path resolution and
isolate valid and malformed explanation invocations before normal startup,
preserving the peer's Swarm startup changes. Exact browser/tool/schema/resource
identity and an existing trusted grant adapter remain prerequisites for any
reusable browser permission. Those tasks stay open.
