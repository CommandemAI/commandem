---
mission_id: m-bf5eb082
---

# Standalone reviewed Markdown destination setup

## Trigger, evidence and mechanism

Mission 615's desktop review now correctly discloses what the existing
Markdown Apply does. `ApplyLocalMarkdownWrite` saves a two-way binding,
enqueues a content-bearing operation and delivers a Markdown file. It is not
a save-only destination endpoint. Calling it from Add destination would
therefore send content and enable pull behavior by side effect.

The missing boundary is reviewed, create-only configuration. Neither
`SaveCapabilityBinding` nor the exact-import helper supplies that boundary:
the former can replace a binding, and both use an update path that can
quarantine corrupt state, migrate older schemas and rewrite exact replays.

## Bounded foundation

Add a separate package API for one existing real Markdown directory. It
derives the `local_markdown` provider, normalizes the directory to its
canonical absolute identity, and fixes direction to push-only and authority
to local-primary. Account, Profile, project and binding identities remain
explicit. Whitespace-padded identifiers and control characters are refused
rather than silently changing reviewed identity.

Prepare returns a deterministic configuration plan with the exact request,
typed binding, capability evidence, credential reference and disclosures.
It does not read note bodies, create directories, acquire a store lock or
write state. An explicit acknowledgement is required; Incognito refuses
persistent setup. There is no synthetic comment, OutboundReview, content
approval or promise of collaborator ACLs. Actual future writes still need
the existing per-operation privacy review and outbox approval.

Apply recomputes and compares the complete plan, then verifies the exact
approved digest before touching the operations store. It may create only a
binding and its empty checkpoint, with `PushEnabled=true` and
`PullEnabled=false`. It does not select a default destination, start a
watcher, pull, enqueue, send, save a local comment or create destination
files. A push binding is configuration, not evidence that a folder is healthy
or that any content has been delivered.

## Atomic store boundary

The new create-only helper validates its input before locking, then reads and
checks state again under the normal cross-process operations-store lock.
Only missing state or the current schema is accepted. Legacy schemas must
be upgraded through their existing explicit lifecycle first; this setup
action does not hide migration inside a configuration save. Future or
corrupt state is refused without quarantine or replacement.

An occupied capability/binding identity with different account, Profile,
project, container, contract, credential or operational policy is refused.
An exact replay returns without changing timestamps, bytes or checkpoint
state. Concurrent creation is serialized; existing operations, reviews,
receipts, conflicts and unrelated bindings are preserved. Apply may create
the ordinary support-state parent and lock file; a refusal after lock
acquisition is not described as zero filesystem entries. Preview and
pre-lock plan/approval refusals remain write-free.

The operations file and its lock must be outside the destination subtree,
including canonical parent aliases. Otherwise taking the store lock would
modify the selected destination even with no adapter calls. Resolve the
state path before locking and use the resolved path. Directory inspection
proves path/type feasibility, not write permissions, ACL privacy or immutable
inode identity. Current operations schema is 6; use the current version
constant, not the earlier review shorthand of 4. The existing catalog mode
identifier is `directory`, not a new `markdown_directory` identifier.

Actual filesystem controls then convicted further aliases: this machine's
case and NFC/NFD spellings named the same directory, but lexical checks let
setup create state inside it. Compare physical ancestor identities with
`os.SameFile` as well. A FIFO was also accepted as a regular state path by the
draft helper; refuse every present nonregular state entry before any read.
Existing lock symlinks and temporary-state symlinks reproduced destination
creation and synthetic-note truncation. Refuse nonregular lock entries and
every preexisting temporary-state entry, including regular hard links, before
using the shared atomic writer. This is not protection against an uncooperative
same-user process replacing filesystem objects after inspection.

The first blanket pre-lock temporary-file refusal regressed actual concurrent
creation: four of eight identical calls saw a legitimate writer's transient
regular `.tmp` before waiting for its lock. Nonregular auxiliary entries are
refused during preflight; the all-entry stale-temporary refusal runs after
exclusive lock acquisition, when the preceding cooperating writer has
finished. The concurrent control is retained rather than weakened.

## Acceptance written before implementation

- Prepare is deterministic and creates no store, lock or destination files.
- The plan has no source, body or content-operation payload and declares
  push-only/local-primary plus filesystem and external-replication limits.
- Missing acknowledgement, Incognito, unsupported versions, malformed or
  padded identities, missing/file/symlink directories and changed reviewed
  configuration fail closed.
- Every plan field and the approval digest are bound. Tampering, including
  direction, mapping, account, Profile and disclosures, refuses before store
  mutation. A deliberately broken exactness check must turn its test RED.
- Successful setup creates one typed/runtime-consistent binding and one
  empty checkpoint, with no outbox, inbox, review, receipt or watcher work.
- Exact replay preserves bytes and timestamps. Differing occupied IDs,
  corrupt, future and older schemas preserve the existing store. Concurrent
  attempts cannot retarget or duplicate the binding.
- Focused normal/race controls, independent review, the serialized full Go
  gate, vet/build and normal commit/land guards pass before source acceptance.

## Limits and follow-up

This is a Go package foundation, not an installed CLI or app feature. Add/Edit
desktop setup, flags/help/reference wiring, defaults, target-specific binding
selection, editing/deleting existing bindings, Obsidian-vault persisted mode,
web/mobile parity and live/device certification remain open. Existing
Markdown write behavior is unchanged. No provider request, model run,
research/scoring activity, install, restart or publication belongs to this
slice.

## Discriminating validation record

All path and store mutation controls use isolated synthetic temporary
fixtures, not user notes or live application state. The setup controls
witnessed five initial RED cases: physical case/NFC directory aliases, a FIFO
state path, a dangling lock symlink and a temporary-file symlink targeting a
synthetic note. They are now GREEN, with the intermediate four-of-eight
concurrent-call regression and its locked-check correction retained above.

The generic transaction independently reproduced unsafe auxiliary symlink,
regular/hardlinked temporary-file writes and lossy raw/incoming UTF-8 before
adding refusal checks. Removing its occupied-tuple guard made 13 valid
collision controls RED; the exact source was restored. An early selector
matched no tests and was not accepted as proof; corrected selectors produced
the actual RED outcomes. Unknown fields, trailing documents, fabricated
timestamps/digests, incompatible schemas and all known operational history
have dedicated refusal or preservation controls.

The two focused normal/race groups are GREEN: 18 setup tests with 85 leaf
controls (0.215s normal, 1.232s race), and 17 generic transaction tests
(0.695s normal, 1.822s race). No failures, races or skips occurred. A separate
root mutation disabled the complete-plan comparison: 31 whole-plan
substitutions were RED. Restoration reproduced setup source SHA256
`a05f49cbcb9b978f226686e3f73a436353c85eab70b706d800458e60f7a9a2a1`.
Independent complete-source/test/design review found no remaining convicted
blocker within the stated scope. The restored combined focused run, full Go,
vet/build and normal commit/land gates still precede source acceptance.

The restored combined focused run passed 35 top-level tests and 177 pass
events, with zero failures or skips. The first full Go run then failed one
existing guide contract: the earlier file-mode documentation commit added a
legitimate catalog example, but its validator still expected only two Go-test
blocks. Actual e2e passed (41.172s). The validator now classifies the one exact
read-only catalog block separately from the two strictly anchored hermetic
blocks, with positive and rejection controls for writes, shell chaining,
unknown/broad selectors and changed bounds. No documentation was removed and
no selector guard was relaxed. The full corrected gate remains required.

The corrected guide group passed (0.064s), and independent review confirmed
exact command allowlists and unchanged product behavior. The complete
uncached Go rerun then passed, including collabsync (23.229s), command tests
(22.327s) and e2e (39.486s). All four frozen implementation/test hashes stayed
unchanged. Normal commit/land guards still govern acceptance; installation is
explicitly suppressed.

## Source acceptance

Landed as `80bced9b` after the corrected uncached full Go/e2e suite, vet,
build and normal fmt/vet/tidy/secrets/workbench commit guards passed.
Mission 615 Task 18 (`t-fbb5bd84`) is complete at package source acceptance.
The preceding failed gate, artifact/UTF-8 REDs, concurrency regression and
both deliberate guard mutations remain part of this evidence.

The post-commit hook was explicitly dry-run and did not execute `make install`.
Installed CLI SHA256 remained
`ae2098f18804d9a6915c6d3c686d786960223dc791cc2c0388e98c439efe7b2e`.
No provider, app/session restart, research, scorer or publication action
occurred. Existing Markdown content-write behavior is unchanged. CLI and
desktop Add/Edit destination integration are still future work; no installed
or live-device support claim follows from these package tests.

## Next bounded slice: CLI configuration review

The package boundary is accepted, but operators cannot invoke it through the
CLI. The existing Markdown preview/apply flags export content and must not
be repurposed as destination configuration.

Add `sync collaboration --preview-local-markdown-setup FILE` and
`--apply-local-markdown-setup FILE --approve-digest DIGEST`. Both inputs
accept `-` for stdin. Preview reads the setup request; apply reads the exact
setup plan, not the enclosing response. Existing response schema and actions
stay unchanged, with optional `local_markdown_setup_plan` and
`local_markdown_setup` fields. Successful JSON is the review artifact and
must not be redacted or otherwise transformed into a different plan.

Only this setup input reader adds strict raw UTF-8 and duplicate-member
refusal before typed decoding. Unknown fields, trailing documents and
non-object roots refuse too. It uses the existing 2 MiB CLI input budget and
a 64-container structural depth budget; these are explicit format limits,
not measured performance or security-boundary claims. Diagnostics never
include imported keys, values or malformed JSON. Existing Planning and
content-export input behavior remains unchanged.

Review and actual Cobra/real-binary controls convicted three draft gaps.
Some changed sync flags, including empty legacy modes, were ignored instead
of rejected before input. Go's case-insensitive struct decoding let differently
cased names overwrite one identity. Raw UTF-8 validation also permitted
escaped unpaired UTF-16 surrogates that Go silently replaced with U+FFFD.
The real-binary controls witnessed synthetic binding creation through the
case-alias input; a later plan mismatch was not accepted as decoder proof.

The setup branch now has an explicit changed-flag allowlist. A full structural
pass validates duplicate members and budgets, followed by a typed spelling
pass requiring exact declared JSON struct tags. Dynamic mapping keys remain
case-sensitive; they are not globally folded. Unicode escape validation
refuses malformed surrogate pairs before token decoding. Literal U+FFFD,
correct surrogate pairs and escaped backslash text remain positive controls.
These fixes are confined to setup, not a silent change to legacy readers.

Preview calls only `PrepareLocalMarkdownBindingSetup`. Apply calls only
`ApplyLocalMarkdownBindingSetup` with the default operations store and exact
digest. Neither branch uses content-write, adapter, watcher, default-selection
or project/provider lookup paths. Logical project/account/Profile identities
are metadata, not authentication or project-existence proof. Text output
names the destination, push-only/local-primary policy, disclosures, denials
and configuration-only effect. Exact apply reports created versus already
configured, never content delivery or filesystem-health certification.

Acceptance before implementation:

- File and stdin preview produce the same deterministic review with no
  support-state or destination writes, including blocked previews.
- Empty explicit flags, target misuse, mixed operations, a missing digest
  and dry-run apply return argument error 2 before input or store work.
- Input/refusal errors return 1 with empty JSON stdout and fixed diagnostics.
  Invalid UTF-8, duplicate keys (including escaped equivalent keys), unknown
  or differently cased struct members, malformed surrogate escapes, trailing
  documents and excessive size/depth have real controls. Case-sensitive
  mapping keys and valid Unicode have positive preservation controls.
- Exact apply creates only the approved push-only binding/checkpoint. Replay
  preserves durable bytes and timestamps; tampering, occupied identities,
  incompatible/corrupt state and destination/state overlap fail closed.
- Both Cobra-level and real-binary isolated tests witness no content,
  provider subprocess, outbox/review/receipt/watch/default side effects.
- Focused normal/race, independent review, serialized full Go/e2e, vet/build,
  CLI help/reference checks and normal commit/land gates precede acceptance.

Desktop Add/Edit controls, binding replacement/deletion, defaults, stored
Obsidian mode, web/mobile parity and live/device certification remain open.
CLI source acceptance will not claim an installed update. Installation,
restart, provider calls and research activity stay outside this slice.

The website handbook freshness check is a separate disclosed failure: its
current manifest reports 14 changed source-contract pins. A comparison with
the pre-implementation commit proves this slice adds the CLI declaration
pin failure; the other 13 source contracts were already changed. The initial
assumption that the CLI pin was inherited was refuted and corrected. The
generated CLI reference is updated for this slice, but this is not a website
handbook review or deployment. The new CLI contract must be included in the
next coordinated handbook review; neither it nor unowned stale contracts
are automatically restamped into claimed fresh evidence.

Corrected focused evidence is GREEN: 19 Cobra tests, 122 pass events,
zero failures/skips (0.488s normal, 3.547s race), and 12 real-binary groups
with 79 leaf controls and 89 pass events (19.348s normal, 15.799s harness
race). Real subprocesses use synthetic HOME/support and available provider
tripwires. The e2e race run instruments its harness, not the CLI subprocess.
All initial decoder/flag failures are retained; fixed tests were not weakened.
Independent complete corrected-source review found no remaining blocker.
The full uncached Go/e2e gate, vet/build and normal hooks remain required
before acceptance. Desktop Add/Edit and website release freshness remain
separate pending work, not claims made by these CLI controls.

## Desktop Add destination: configuration, then explicit review

The CLI setup boundary is now accepted. The desktop catalog still offers only
inspection, so operators cannot create a destination there without switching
to a terminal. Add one visible **Add destination** entry beside Refresh and a
two-stage sheet for Local Markdown directory mode. This does not add editing,
replacement, defaults, provider authentication or another delivery path.

The form names the binding, project, logical account, Profile and existing
directory explicitly. Directory selection uses an event-triggered native
folder chooser, never a filesystem read from a render path. No note body is
part of this form. The project-effective privacy mode is captured from the
existing preferences at preview and checked again at confirmation; the form
does not offer a switch that bypasses Incognito. An explicit acknowledgement
explains that filesystem access and outside replication are unverified.

Preview and confirmation use the exact existing CLI setup flags with stdin.
The returned review must match the captured request byte-for-byte for its
identities, with the CLI's canonical directory shown rather than inferred.
The sheet names actual push-only/local-primary direction, directory mode,
local-filesystem retention, capability evidence and all returned disclosures.
An unavailable or older CLI produces a fixed recoverable explanation, not a
fallback to the content-export flags. Confirmation sends the captured plan
and digest only. A successful result must name the same binding and digest;
created and exact replay are distinct results, neither called delivery.

Editing any draft field, changing effective privacy or canceling invalidates
the review. Responses from an older generation cannot replace a newer draft
or report its success. Closing during Apply cannot undo a subprocess that has
already started; the next catalog read remains the source of saved-state
truth. A confirmed setup refreshes the existing inventory once through its
coalesced recovery read, without starting a watcher or choosing a default.

Acceptance before implementation:

- Held preview and apply controls demonstrate single-flight behavior, changed
  draft and canceled-result refusal, and success only for a correlated result.
- Wrong account, Profile, project, binding, policy, privacy, schema, digest or
  configuration result refuses. Valid non-ASCII identities are preserved;
  canonical-equivalent but byte-different identities are not substituted.
- Incognito cannot start persistent setup. Apply rechecks current privacy and
  the current draft before invoking the runner.
- The form, review, refusal and created/replay states render legibly at the
  actual sheet size. Accessibility labels identify folder selection, review
  and configuration save. A source/UI wiring check prevents content-export
  flags or implicit defaults from entering the new path.
- Focused controls, independent review and the normal full Swift/snapshot
  commit gate precede source acceptance. No installation, live directory
  write, provider call, mobile certification or broad Mission completion is
  inferred from hermetic tests and offscreen captures.

### Desktop review evidence and explicit limits

The isolated model controls pass 15 tests using an injected command runner.
Two positive fixtures were independently produced by the real read-only Go
preview, including HTML escaping and non-ASCII Profile characters. They
convicted the draft's `local-primary` spelling; the actual wire value is
`local_primary`. Disabling the complete digest check made the authentic
tampered-disclosure control RED; exact restoration returned GREEN.

A review hypothesis about Go struct-order hashing was refuted, not fixed:
`rawDigest` unmarshals to generic maps before marshaling, so the digest uses
sorted object keys. Both actual Go digest vectors verify the matching Swift
canonicalization. An initial cancellation draft also released its busy flag
before an old command returned. The held Apply control now requires continued
single-flight occupancy while generation retirement prevents late publication.
Cancellation still cannot promise rollback of a started save.

Independent review found no convicted persistence-safety blocker, but caught
an inherited panel footer claiming bindings could not be created. That text
now distinguishes inspection from the separate configuration-only action.
Four source-wiring guards supplement the model controls; six setup states are
mandatory in the actual app snapshot gate. These are not synthetic click,
folder-picker, privacy-notification or reopened-sheet runtime certification.

The first integrated focused command accidentally selected PATH Swift 6.1.2
against the selected Xcode SDK and failed before tests with incompatible
CoreFoundation headers. The existing project `swiftpm.sh` wrapper is the
correct invocation; no global toolchain setting was changed. Integrated
focused and normal full native/snapshot results still govern acceptance.

The corrected integrated invocation passed 45 setup/catalog/inventory tests
with no failures or skips. The source-wiring guard was then calibrated by
reintroducing only the uncaptured preview draft: its four-test group produced
two RED assertions. Restoring the exact source returned four GREEN tests.
This witnesses the source check, not a live SwiftUI event-timing experiment.
Full native/snapshot acceptance remains required before landing.

The complete uncached Go gate passed, including command tests (27.687s),
collaboration package tests (28.115s) and real-CLI e2e (66.305s). Explicit
`go vet -p 2 ./...` and `go build -p 2 ./...` also passed. Implementation
SHA256 `4f0b394673eaa447d6cd4dddb69e9db481139b1debb83bcc883801719a97dd99`,
Cobra tests `c0bca05bb7fbc6024033d1ab236e213ee808da748f09f61bd6745b85d0f6fc81`
and real-binary tests
`90a0077ed0f8e4eeedeff7c6bf36d8383c7cdb64703fc00b1ea3a37f1477b825`
remained unchanged through the gate. Normal commit guards and immediate
source land still govern acceptance. Post-commit installation is explicitly
suppressed; the website handbook freshness failure remains disclosed above.

### CLI source acceptance

The nine-file CLI slice landed as `d43539b0` after all required Go gates and
normal fmt/vet/tidy/secrets/workbench commit guards passed. Task 19
(`t-d03d5ccd`) is complete at source acceptance only. Post-commit dry-run
printed `make install` as a would-run action but executed no installer;
the installed CLI hash remained unchanged. The generated CLI reference and
usage examples describe the new flags. The website handbook still requires
its coordinated source-contract review, including this new CLI pin, under
the Mission's open documentation work. Desktop destination Add/Edit,
defaults and the other original setup/live/device tasks remain open.
