---
mission_ids:
  - m-bf5eb082
---

# Mission 615 Git and WebDAV authoring evidence refresh

Trigger: the coordinator assigned a bounded Task 7 documentation continuation.
At main 086a846f the October 5 authoring guide lists Local Markdown, forge and
fake descriptors and three adapter conformance fixtures, while shipped source
also implements generic_git/v2 and webdav-managed-files/v1 plus reviewed
product-delivery seams. The static catalog still lists only Local Markdown
and the fake. Missing source evidence must not imply catalog availability or
live certification.

Scope: docs/collaboration-adapter-authoring.md, this record and selected Mission
615 roadmap only, in fresh codex-615-authoring-evidence at 086a846f. No source,
tests, catalog, badges, credentials or installation changes. Neither the foreign
Mission 610 completion record nor queued 617/615/610 workbench commits are
imported. Existing shared/runtime/Swift lanes remain separate.

## Criteria written before guide edits and validation

| ID | Pass requirement | Broken-design result |
| --- | --- | --- |
| D1 source accuracy | Git and managed WebDAV provider/resource operation rows and evidence revisions agree with their actual capability functions; feature limitations distinguish declared support from acceptance. | Stale revision, invented operation, universal precondition/private-access claim. |
| D2 delivery seam | Explain constructor vs exact reviewed prepare/apply/retry/saved-pull owners, selected identity, durable shared queue and provider-owned extensions. Git preview may read a selected remote; WebDAV preview needs no credentials/HTTP. | Preview described as wholly no-I/O for Git, new queue or ambient credentials recommended, unsafe plain Preview push presented as product delivery. |
| D3 evidence limits | Link source, accepted designs and direct tests; distinguish actual local Git/TLS operations from queued hostile conformance pulls and retain live/provider/account/revocation/ancestry gaps. | Deterministic fixtures promoted to live certification, catalog choice, universal stale-review or Note ancestry. |
| D4 executable documentation | Extend the existing exact hermetic positive/refusal selectors with real existing Git/WebDAV conformance and preservation tests; every selected test runs uncached without provider calls. Existing document/source-matrix checks pass. | Empty/missing/duplicate selector, extra mutating shell command or provider credential requirement. |
| D5 gate discrimination | Temporarily replace one documented real Git test name with a nonexistent name; the existing document gate must go red for that exact missing selection, then exact restored guide must pass. | Control accepted, does not compile or fails for an unrelated reason. |
| D6 scope and acceptance | Only three owned documentation/roadmap files change. Full unfiltered uncached CLI then e2e serially, affected existing checks/build and normal applicable hooks pass; actual normal land outcome is recorded. | Runtime/test/catalog/badge edits, skipped mandatory gate, provider call/install/restart/push or borrowed foreign record. |

Confidence is source documentation and local deterministic evidence only.
Original Task 7 and Mission 615 stay now/open. Source support vocabulary and
catalog reference/test_only status are not Supported/Beta promotion rules.

## Evidence and mechanism

The shipped Git source/delivery acceptance is 612102c6; managed WebDAV adapter
acceptance is 88210420 and its reviewed delivery caller is 753e3238. This guide
refresh inspected those sources as present at main 086a846f; it does not import
queued Pull-concurrency or native-review work. Generic Git explicitly declares
its Note/Comment operations and generic-git/v2 revision. Managed WebDAV inherits
Local Markdown's operation map and changes its provider, remote kinds, evidence
revision and feature limits. The four added matrix rows match those functions.

The existing source-matrix regression covers the original Local Markdown,
forge and fake descriptors. New Git/WebDAV rows were inspected against the
pinned source; this documentation-only unit adds no regression-test changes.
Their existing reusable suites validate behavior/discovery independently.
Descriptor, delivery and catalog roles remain distinct: neither source
constructor registers a static catalog choice. Git's actual reviewed delivery
captures its selected artifact precondition, whereas WebDAV protects only an
acknowledged ETag/in-flight race and does not approve an observed ETag as part
of a review. Both shared Pull callers record inbox events without native import.

Two existing exact shell blocks now select five adapter fixtures plus the
example and eleven refusal/document tests. They were executed verbatim with
GOFLAGS=-v solely to retain delivered test names. Provider API keys are unset
by the documented commands; Git uses a throwaway local bare remote, WebDAV a
temporary TLS fixture, forge injected responses and the fake no transport.
The WebDAV unsafe stripped-header treatment reaches its actual fixture and
must overwrite the canary, while the real adapter preserves the remote winner.
This is evidence of discrimination, not external delivery or live certification.

The deliberately nonexistent documented Git selector made the existing
TestAdapterGuideDocumentContract fail specifically at the missing name.
Production/test source stayed unchanged; exact restored guide SHA256 is
54fc745e3e0e175830d1698ebd1a16fd7b1b17f5a6d159a95df8373b294c3084.
Log: /tmp/commandem-615-authoring-missing-selector-red.log.
Restored documented blocks pass with recorded names in
/tmp/commandem-615-authoring-documented-1.log (4.008s) and
/tmp/commandem-615-authoring-documented-2.log (2.303s).

## Criterion verdicts

| Criterion | Verdict | Evidence |
| --- | --- | --- |
| D1 | PASS for inspected source | Four added rows match GitAdapterCapabilities and inherited WebDAVManagedFilesCapabilities operations/revisions; explicit precondition/private-access/history limits reflect their actual feature maps. |
| D2 | PASS for inspected source | Provider-owned selection/payload/approval and shared queue ownership link to actual delivery code; Git temporary remote observation and pure WebDAV preparation are distinguished. Actual saved Pull implementations retain inbox-only scope. |
| D3 | PASS within deterministic limits | Source/design/direct-test links resolve; local Git/TLS and queued hostile Pull roles are explicit. Static catalog remains Local Markdown/fake; live/private/ancestry/upgrade gaps and no badge promotion remain visible. |
| D4 | PASS | Exact documented positive/refusal commands run all six/eleven selected names uncached; original document/link/matrix/selector checks pass. Test-name logs prove delivery. |
| D5 | PASS | Existing compiled document gate refuses the deliberately missing new Git selector, exact restoration passes; unsafe/conditional WebDAV race controls also deliver distinguishable outcomes. |
| D6 | Test/vet/build PASS; normal hooks enforce acceptance | Only the owned guide, this record and selected615 roadmap differ. Full unfiltered uncached CLI33.766s then e2e55.681s run serially; complete collaboration package49.426s, go vet ./... and go build ./... pass. Normal applicable hooks/actual land are recorded on the scoped board; install DRYRUN only. |

Complete logs:
/tmp/commandem-615-authoring-cli-full.log,
/tmp/commandem-615-authoring-e2e-full.log,
/tmp/commandem-615-authoring-collabsync-full.log,
/tmp/commandem-615-authoring-vet.log and
/tmp/commandem-615-authoring-build.log.

Source/catalog byte pins remain identical to 086a846f:

- git_adapter.go SHA256: 527ba7d0654e943422c6cd206e671751a518255a68df9ca66aa3b40e9dfdb0a1.
- webdav_managed_files.go SHA256: db17b9839ce370cd32616be4923c37e7a812af027d5fd6b3c8c68b2e45b22dc9.
- surface.go SHA256: ec85cf5ea3795cf7ed15be3c22b051ddb57ef5cc2acde6ca78476203becc572c.

Only bounded Task 39 t-3e2b2489 is completed in this unit. Original Task 7 and
Mission 615 remain now/open; documentation does not finish catalog/live/mobile
certification. Main integration is claimed only after an actual normal land.
The foreign primary Mission 610 five-line record remains untouched, and no
provider call/write, native test/capture, install, restart or publication occurs.

## Latest assignment clarification: criterion before wording change

The coordinator's explicit current two-unit packet additionally names cursor and
concurrent-multiwriter certification limits. The guide already names bounded
snapshot cursors, no server synchronization tokens and local-fixture/live gaps,
but its concurrent-local-writer limit was only available through the accepted
WebDAV design link. Make that limit explicit in the same documentation unit.
Preserve the original 288ba2eb commit with an owned backup ref before amending.

D7 passes when the guide explicitly retains the accepted WebDAV Claim limits:
acknowledged/in-flight ETag evidence does not certify arbitrary delayed reviews
or concurrent local writers; current-state cursors and queue-driven hostile
pages do not certify live provider synchronization tokens. The source acceptance
record must still name those limits. A guide claiming general concurrent-writer
or live-cursor certification would fail this source comparison. No descriptor,
runtime, test or badge changes are justified. Re-run existing document/refusal
checks and the required full gates on final wording before normal amendment.

## D7 verdict and final revalidation

D7 PASS within the named source acceptance limits. The guide now explicitly
states that acknowledged/in-flight ETag fixture evidence does not certify
arbitrary delayed local reviews or concurrent local writers, with a direct
Claim limits link. Its evidence table also retains live synchronization-token,
server/Nextcloud, ACL/private-access, ancestry and catalog gaps.

The source-linked wording check first verified the accepted design's exact
concurrent-local-writer limit and the descriptor's bounded-snapshot/non-server-
token reason. The final guide retained both. Two in-memory contrary statements
claiming universal concurrent-writer or live-cursor certification were rejected.
These checks cover those pinned scope statements; no general certification
parser or new repository test was introduced. Log:
/tmp/commandem-615-authoring-d7-claim-controls.log.
Final guide SHA256:
07ab0f4d468cb20d519451a545109304914813c25484da22ad04916f6fda485d.

Existing document/link/matrix/selector, real conditional-versus-unsafe race and
separate-store replay controls pass on the clarified guide. Complete unfiltered
uncached revalidation ran serially: CLI33.243s, e2e55.674s, collaboration49.482s;
vet and build pass. Logs use /tmp/commandem-615-authoring-d7- with focused,
cli-full, e2e-full, collabsync-full, vet and build suffixes. Runtime/test/catalog
source remains identical to 086a846f. Only the same three owned documentation/
roadmap paths change. The pre-clarification 288ba2eb commit is preserved at
codex-615-authoring-before-multiwriter; only its own unlanded successor is
amended. Normal applicable hooks and actual immediate land outcome are scoped
board evidence. No runtime/provider actions or foreign-record changes occur.
