# Post-talk work status

Work stays private on `agent/codex-chatfix`. No landing, push, installation,
publication, owner App relaunch or paid provider turn is authorized.

## Audit review

Reviewed the merged audit's 85-commit inventory and 202-file change list,
then traced manifest transactions, receipt archiving/read gaps, policy pin
inheritance, queue cap preservation, operation base/stack gates, bounded HTTP
reads, usage pagination and cached snapshot availability. This is a focused
independent source review, not a claim to have exercised all 85 fixes end to end.

**Confirmed regression, fixed:** the partial-manifest patch now decodes into
current fields to preserve omissions. Go's JSON decoder merges existing maps,
so explicit empty or replacement role/task-role/window/threshold maps kept
removed bindings. Two actual command-handler cases failed on all four map
classes before treatment. Clearing only supplied maps before decoding restores
replacement semantics while preserving omitted fields. Both cases and adjacent
manifest/control tests pass. No policy capability was widened.

**Checked:** six exercised core packages passed selected receipt/archive,
atomic-writer, policy-pin, cap/quota, pagination and operation-gate controls.
The selected `internal/secrets` invocation reported no tests to run; it is not
counted as an exercised package.
`go vet ./cmd/commandem` passed, satisfying the unit's required gate.
Receipt history's original 500-entry eviction is already fixed by archive
rotation; it was not reintroduced here. Existing historical evictions cannot
be recovered.

**Still unverified/deferred:** full Go/native/browser suites, actual iCloud
concurrency, live providers, public endpoint/revocation policy decisions and
owner confirmation choices in the original audit report. No global security
clearance or release qualification is claimed. Evidence logs are private under
`/tmp/codex-post-talk.f9FvBu/unit1-*`.

## Missions done tile

**Mechanism:** the Missions preview card reads the successful dashboard
snapshot, but the completion tile waited for a separate detailed Roadmap
loader. Its loading state could therefore hide counts after Overview had
already loaded, until visiting Plan populated that other source.

**Change:** Go now emits complete status counts before applying the six-row
Mission preview limit. Overview uses that observation directly. Source state
travels with it: stale/unavailable/malformed/negative counts show Unknown;
missing counts from an older producer retain the existing measured Roadmap
fallback. No new polling, provider call or preference write was added.

**Evidence:** core RED reproduces absent counts. Display RED had two failed
methods/four assertions with two healthy controls. The projectdashboard
package and 55 focused Swift methods pass after treatment. A separately
checked native fixture render visibly shows `Missions done: 3 of 5` while
Plan remains unread. First two captures were rejected because the custom
bitmap/frame setup hid card text; the standard host-sized bitmap and fixed
root frame produced the inspected v3 image. The initial captures are retained.

The receipt-eviction issue was already repaired by the audit's archive writer;
its 1001-record retention/gap controls passed in Unit 1. No duplicate repair.
The required Unit 2 text gate passes. Installed/live-owner app behavior and
full suites remain unverified. Evidence: `/tmp/codex-post-talk.f9FvBu/unit2-*`
and `renders/unit2-first-open-overview-v3.png` under that same private root.

## Chat checks built

An explicit Mission-check action on a fresh chat creates a dedicated Git
workspace at a clean recorded base, with a frozen reviewed/preflighted Mission
gate. Successful proxy results bind the actual provider/Profile/session. The
owner can then request a local check or a read-only Debrief without sending a
provider prompt. Ordinary shared/old chats remain Unverified. Recorded chat
candidates appear separately from queued-job totals; there are no invented
AgentRun receipts, tokens or cost.

Real temporary-repository checker controls demonstrated bad-to-good candidate
rejection/pass without changing the chat index. Moving inputs, edited gate or
control fixtures, cross-account reuse, failed turns, changed registration,
incognito and self-authorization refuse certification. No-op/already-green work
stays Unverified. Later failed or missing attempts cannot restore an old pass;
unknown additive scope fields survive binding. These negative results were
observed before the corresponding fixes and retained.

All 86 selected native methods passed, including exact action routing, private
and busy guards, unknown-result labels, scoped summary counts and a panel
fixture render that was inspected. The initial parent-expression compiler
failure is retained; separating presentation fixed it before the successful
run. Final focused Go controls, help goldens and vet passed. Exact CLI
reference validation is recorded separately. The Unit 3 text gate is checked.

Live providers, owner-window interactions, app restoration and full suites
remain unverified. Same-user local evidence is not cryptographically
authenticated or an OS security boundary. A recorded candidate pass does not
certify subsequent edits. The implementation is private; no land/install/push.
Evidence: `/tmp/codex-post-talk.f9FvBu/unit3-*` and
`renders/unit3-mission-checks.png` in that private root.

## Fleet terminal built

The fleet terminal is available through the palette and Option-Command-T,
starting new shells in the home directory. Project Shell tabs retain their
own terminals and quick-command mode. Go owns durable references and exact
scope checks; the native shell renders and attaches using the existing themed
SwiftTerm view. macOS screen owns the background shell/history, so app close
terminates only its attach client. Explicit Close ends that holder. Missing
holders are not replaced automatically; uncertain liveness retains evidence.
No new helper, root privilege, installer or transcript logging was added.

The real owned-screen sample preserved a variable and 80 history lines across
two independent PTY clients, including SIGTERM of the first client. Explicit
close and missing-reattach opposites passed. Three focused Go cases pass,
including reconstruction with no app memory, scope and namespace refusals,
unknown-liveness preservation and the fleet CLI route. The fleet XCTest first
failed, then all 52 selected native methods passed. Its empty-state fixture
render was inspected; no owner shell or provider was touched.

Invalid attempts are retained: a PTY without a controlling child session, the
incorrect socket-only probe, the exit-zero-only screen listing probe, an
initial test return-type compile error, and a filter that selected zero tests.
They are not counted as semantic evidence. Darwin's actual FIFO shape and
screen listing exit were measured before correction. No fake holders remain.
The required text gate passes. Full suites, installed app relaunch and physical
shortcut use remain unverified. Holders/history do not survive reboot; the UI
reports their absence. Evidence: `/tmp/codex-post-talk.f9FvBu/unit4-*` and
`terminal-sample/` plus `renders/unit4-fleet-terminal.png` in that private root.

## Credentials pane built

The palette opens a routed Credentials pane. It stores named Keychain,
Bitwarden item-UUID and 1Password references, with explicit project/root
grants. Add, Grant, Revoke, Remove and Check access use the same Go core.
Values are captured in bounded memory only; the pane, CLI JSON and access
receipts contain references/status, never the resolved credential. Trusted
core consumers use an explicitly scoped callback; no paid run is invented.
Legacy provider profiles and native logins are unchanged and are not
implicitly granted or automatically migrated to these new routes.

Six core and four CLI/legacy-profile tests pass. Ungranted or moved scope,
revocation (including during a read), malformed references, reader errors,
empty/oversized results and callback errors do not leak values or produce a
resolved consumer success. A real fake-reader pipeline first convicted an
extra carriage-return trim; preserving everything except its protocol newline
fixed that RED. Backend argv uses no shell or automatic login/unlock. All
vault tests use fixed stand-ins and temporary state, never live credentials.

The pane route first failed before treatment. All 41 selected native methods
pass. Both the reference-only document and full unavailable pane were rendered
and inspected. The first full-pane capture exposed false empty text after a
fetch failure; the correction reports unavailable and disables dependent
actions. Its original image and the invalid compiler/fixture/oracle attempts
are retained. Help goldens, vet and the exact CLI reference check are focused
gates; the Unit 5 text gate passes.

Live vault access/unlock, Keychain dialogs, installed-app operation, unrelated
consumer integrations and full suites remain unverified. The store is not an
OS security boundary against the same user, nor proof a trusted consumer
cannot log a value. No tool, account or custom vault was installed. Evidence:
`/tmp/codex-post-talk.f9FvBu/unit5-*` and `renders/unit5-*` in that private root.

## Plan and Home review prototypes

Built real DEBUG-only SwiftUI proposals and eight fixture PNGs under
`docs/redesign-renders/`: both panes at narrow/wide sizes in light/dark. All
frames were inspected. Plan uses a compact attributed document with Now/Next,
a collapsed Done section and selected details; Home leads with ranked needs-you
items, keeps quota Unknown without an account observation, separates checked
outcomes from Unverified completions and collapses Start work. Project-filter
summary counts follow the selected fixture scope.

The exact render artifact gate first failed before any images existed, then
passed. Two focused native tests pass: generating the actual images and
preserving the existing production Plan/Home route. This is prototype and
fixture evidence only. No layout was activated, no owner registry was read,
and no live launch, provider call or preference write occurred. Plan launch
controls are disabled; Home controls only update a local preview label.
Real-data captures, complete action/accessibility wiring, scale/scroll/idle
measurements and release qualification remain open before activation.
Evidence: `/tmp/codex-post-talk.f9FvBu/unit6-*`; the source/affordance ledger is
`docs/design-post-talk-review-prototypes.md`.


## Receipt research: measured checkpoint, acceptance still open

Continued the unpaid study with actual private CLI/fake-provider controls,
strict reader faults, a source-overlay acquittal mutant, exact append-boundary
storage/crash controls, native Go-payload adapters, real local gate outcomes
and unsigned-log attacks. The mutant made the real oracle RED on four false
completion projections. No production receipt fix or trust mechanism was
silently added. See `docs/receipt-research-status.md` for each criterion and
`docs/receipt-research-matrix.csv` for all 330 coordinates: 207 remain UNRUN;
observed/limited cells are not counted as safety.

Qualified durability retains 1,201 records, restores all segments into a fresh
process, preserves 800 concurrent goroutine records and separately 600 unique
records from two independent processes. The pinned older artifact silently
loses the oldest record at 501, while current preserves it. Actual private
sync transfers agents state but omits receipts; rename retains the record but
explicitly loses ownership attribution. Three native adapter methods pass on
15 real CLI-payload cases per consumer, with bad-payload/scope opposites. They
do not establish mounted UI or OS notification behavior.

Negative findings are preserved: receipt ENOSPC/permission errors warn but exit
successfully and leave a done queue phase; a stale not_run check can retain a
verify-command pass; future timestamps lack a skew warning; explicit zero cost
loses presence. Editing/forging/replaying/replacing unsigned record facts
produces false passed/Verified readings in both qualified verdict readers.
The S3 event-backed design is written; chained, protected-signer and outside-
anchor product arms are unsupported, not simulated as trusted. No paid phase,
Secure Enclave operation, real owner App, provider or registry was used.

Invalid instruments remain outside the denominator: the initial child restore
read the wrong TestMain scope; its count oracle was first shown RED and then
repaired without changing the shared isolation guard. Initial typed-control
compile failure, receipt-only Replay scope failure and racing kill fallback
are retained. Fresh Replay fixtures are explicitly synthetic local state;
actual kill delivery is now checked as -9. Full suites, full lifecycle/sync,
all 330 cells and complete four-reader tamper qualification remain unverified.

The report-file gate was first RED then GREEN. Vet and focused tests are
recorded in the durable private study receipt; outer green tests mean that
the measurement design qualified, not that product readiness passed. The
existing queue task t-715930aa remains OPEN, and Mission m-d57c8847 remains
NOW. This is a private research checkpoint, not a completed security claim.


### Unit 7 continuation: lifecycle and notification decisions

Additional finite controls ran after the private checkpoint. Sixteen actual
CLI lock reads qualified held-vs-unrelated opposition; six readers wait and
two independent sources do not. Seven physical-scope library observations
identify symlink content/cwd with distinct owned sentinels, not an OS boundary.
Healthy and future-version agents-store reads leave bytes unchanged across
three readers plus five surfaces; only queue names refused reconciliation.

Actual rename and the selected workbench candidate/removal path preserve
receipt bytes. Dirty and unlanded workbenches refuse removal. An exact old
source archive plus one guarded harness strips the newly defined
session_recovery field during same-schema rewrite; current preserves it, and
both refuse future-schema mutation unchanged. Fresh-process run recovery
preserves a live worker, fails an exited executing worker and requeues an
exited quota waiter with reset/session intact. Three workers stop naturally
by stdin EOF. Initial recovery root admission was invalid before delivery;
the exact owned-study successor passes, with the original raw retained.

Six serial native tests pass through actual notification refresh/merge/feed/
badge decisions: 21 refreshes and 63 checked private replay calls. They expose
that valid empty JSON plus exit1 clears cached source/seen state, while
malformed JSON retains it. Four actual failure payloads reach feed/count;
run-kind requests belong to the separate progress watcher, so one explicitly
derived review-kind request supplies the opposing producer control. No OS
notification, mounted badge or owner App ran. All results are research scope;
the full study and task remain open. See the updated criterion report.


The follow-up ProgressWatch sample also passes four methods, with 12 actual
private ticks/queue replays and three intercepted completion intents; observed
terminal source bytes are paired with explicit predecessor derivatives.
Generated-hook pilot3 passes before two fault overlays run six declared fake
reporting-policy cases. Reported-error controls refuse success; stderr-only
and silent policies produce 16 false-success observations across four fields.
Native provider hook semantics stay unverified. All original socket/admission
and preparation-fixture invalid attempts remain separate from valid results.
Current 330-cell index: 177 UNRUN, 14 failed, no full-study pass. Full suites,
landing, push, install and actual owner App relaunch were not performed.

## Permanent chat @name discoverability

Owner prioritized finding the durable chat handle from its tab before release.
The passive Go names directory already binds aliases to an exact project/full
preference key; the hover model and context menu did not expose that data.

The private candidate adds a name line to the hover and Copy @name to native
and accessibility context menus. It uses existing bindings, including offline
tabs, preserves all aliases, and distinguishes unassigned from unavailable.
The Go name lifecycle and Rename/Reset behavior are unchanged. Reads are lazy,
shared and cached briefly; explicit Copy refreshes, while constructing menus
performs no read. Project, namespace and CLI-source byte identity are checked
at menu construction, activation and completion. Mount/capability changes and
detachment reject delayed results. Copy does not select, close, send or grant.

Verification: the untreated seven-method sample failed exactly three missing-
capability methods with four healthy controls. Matching runtime checks passed
55 methods; the remaining render method first stopped at its scratch-directory
guard. The diagnostic named Foundation path aliasing and its independent
temporary root; canonicalizing both sides preserves ownership/mode/descendant
checks. The same render method then passed with six inspected light/dark cards
and two flat controls. All original failed runs remain retained. Normal commit
hooks are recorded separately.
Full qualification,
installed/live owner behavior, Rename/Reset and integration remain unverified.
No delivery, owner clipboard read, provider turn or name mutation is included.

Audit release preparation recovered the original 85-commit report and mapped
its findings to tests, with 23 open/negative dispositions. Public-artifact
hygiene and authority choices remain release work. Research is paused by owner
priority, with its existing incomplete matrix preserved.

## Credentials fresh-process lifecycle witness

The explicit Check feature now has one real Cobra/main lifecycle witness:
Add, persisted List, denied Check, Grant, resolved Check, Revoke, denied Check,
Remove and confirmed-empty List each run in a fresh owned process. The exact
Unicode workspace root survives; the fake `op` reader receives the required
noninteractive argv/environment and closed stdin exactly once. Denied arms
never invoke it. Three private reference-only access records match the returned
IDs, scope and statuses, and fixed synthetic value/diagnostic canaries do not
appear in CLI stdout/stderr or the inspected route/access files.

The single focused method passed with nine natural child exits, one reader
call and three records. This is a healthy/opposed lifecycle acceptance check,
not a product fix or automatic provider-credential migration. Every backend is
owned and fake; live vaults, Keychain, native pane clicks, all possible logs,
transformed value leakage and installed-App lifecycle remain unverified. The
source test is `credential_routes_lifecycle_process_test.go`; private evidence
is `credential-lifecycle-prep-r1/ACTUAL_R1_GRADE.json` under the post-talk root.
