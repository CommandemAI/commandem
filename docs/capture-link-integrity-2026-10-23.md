---
mission_id: m-2823edae
---

# Retained capture link integrity

## Trigger and evidence

The capture inspector introduced an honest distinction between individually valid
prepared, reviewed and delivered envelopes and a linked observation. Its counts
could show all three stages even when their references did not agree. They could
also show an isolated delivered envelope without retained preparation or review.
The existing output intentionally did not answer whether those retained records
were consistent with one another.

The approved follow-up adds a bounded observation of retained references to the
same read-only inspection. It does not create a learning signal, authenticate a
delivery, collect feedback or admit training examples.

The unchanged-source baseline was anchored to `02cca9e4`. The root-run baseline
closed naturally with 21 intended library missing-metadata leaf failures and two
intended human-disclosure failures, while both healthy controls passed. The
library's failed parent aggregates remain retained and are not additional
independent observations. No setup failures or skips qualified those expected
semantic failures. The human control exercised the existing Store.Put/Inspect
and formatter with a private synthetic chain and checked that the old envelope
and participation lines remained intact. The opposite removed the private lock
before inspection. The baseline establishes missing relationship disclosure; it
does not establish incorrect product ranking, failed historical delivery or a
measured production capture rate.

## Observer mechanism

`internal/matrixlearning/inspection.go` retains at most `MaxStoreRecords` typed
events that its existing reader has already admitted through complete JSON,
filename and Event.Validate checks. It performs no second scan, file open or
writer read to reconstruct a missing record. Existing per-record, entry-count
and aggregate decoding bounds remain in force.

The pure `inspectEventLinks` helper in `inspection_links.go` indexes the retained
prepared anchors and reviewed event IDs, then classifies each retained review
and delivery once. Its predicates and precedence follow Store.validateStage.
The writer's loaders, locks, quarantine behavior and publication code are not
called or changed by this observer.

The final evaluation gate runs after the inspector's existing unlock and close
cleanup. It requires a complete available snapshot coordinated with an existing
shared reader lock, complete event collection and a live context. A cleanup
failure, incomplete inspection, missing store, unsupported/refused state or
uncoordinated snapshot does not yield relationship counts. Cancellation is
checked again after the pure computation. This ordering prevents counts from
surviving a late failure that already invalidated the underlying inspection.

## Additive result contract

The existing envelope counts, global count scope, current-project participation
check, limits and command exit behavior retain their meanings. The additive
`link_integrity` object has two states:

- `evaluated` supplies both reviewed and delivered count objects, including
  explicit zeros when no retained events occupy a category.
- `not_evaluated` supplies a categorical reason and omits both count objects.
  Absent or unevaluated counts are not inferred zeros.

Each retained review has exactly one observed category: `consistent`,
`prepared_unavailable` or `conflicting`. A consistent review binds the retained
prepared digest and selects only eligible retained candidates.

Each retained delivery has exactly one observed category: `consistent`,
`prepared_unavailable`, `review_unavailable` or `conflicting`. Preparation is
looked up first. A conflicting prepared digest, destination route or recorded time
precedes review lookup. Otherwise the exact review ID must be retained, refer to
the same opportunity and prepared digest, not be a start-clean review, and agree on
payload and effective candidate set. Delivered candidates must be eligible in
the retained preparation. The recorded time must not precede preparation.

A reference is unavailable among the individually valid retained envelopes in
this bounded snapshot. That does not mean it was never captured or never
occurred. Corrupt, incompatible or unsafe records cannot be used as references;
the existing invalid/unsafe entry counters remain visible separately. A complete
inspection can therefore still report conflicting or unavailable links.

The human formatter adds one link-integrity line. Evaluated output names each
reviewed and delivered category; unevaluated output prints only `not_evaluated`
and its reason. Defensive handling of a missing manual projection or missing
count object also avoids inventing zeros. Existing output lines remain intact,
and the formatter appends this limit:

> Consistency describes retained record links, not authenticated delivery or training readiness.

No identity, digest, raw capture content or payload is added to JSON or human
output by the relationship projection.

## Meaning and limits

Consistency checks agreement between already retained records. It does not verify
that a manifest's opaque hash authenticates provider delivery, that a user saw a
preview, that selected context helped, or that a task succeeded. Matching records
can still contain unsupported assertions from an untrusted local writer. A
cooperating-reader lock does not authenticate evidence or certify hostile
concurrent namespace changes.

Counts are global to the inspected store. A selected project's current opt-in is
a separate configuration fact; neither can be used to attribute all historical
records to that project or certify historical privacy and retention. Missing,
unselected or unevaluated observations never become negative labels.

This unit adds no feedback producer, outcome join, fitter, scheduler, serving
change, alert or doctor check. Mission 592's relationship-label corpus and its
learning, research and transfer work remain separate. Actual shown/dismiss/ignore
acknowledgments, optional bridge ratings and an online promotion/rollback design
still require their own authorized work.

## Validation and confidence

The qualified baseline and its healthy opposites are retained in
`codex-capture-link-integrity-20261023`. Matching normal and race checks each
passed 305 unique test identities, with the same two explicit unsupported-platform
controls skipped on Darwin and zero failures. The focused command/inspection run
and complete capture-library run have overlapping identities; these totals count
each package/test identity once per mode. Vet and a private CLI build passed.
The original 21 library and two formatter feature failures remain retained,
together with both baseline healthy controls. No assertions were relaxed to
obtain the matching result.

Controls cover retained consistent chains, unavailable preparation/review,
conflicting preparation, payload, route, time and candidate bindings, writer
predicate precedence, incomplete/unlocked snapshots, optional JSON count
omission, human disclosure, cancellation, capacity, and existing capture-writer
and output-first behavior. Synthetic close/unlock status controls qualify only
the final publication gate; they do not inject real filesystem failures.

The baseline integration test stayed byte-identical through matching. Private
fixture snapshots compare names, modes, sizes, modification times and regular-file
bytes before and after inspection; they do not certify access times, hostile
replacement or historical authenticity. Source pins, raw JSON test identities,
normal/race results and the independent grade are in the private evidence packet.
No provider, owner-corpus inspection, reindex, training, native UI, install or
serving activation was run. This is local source qualification, pending coordinator
integration; it is not production corpus or installed-runtime certification.
