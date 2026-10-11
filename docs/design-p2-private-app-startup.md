# Private creation and plan startup

Trigger: the P2 main-window sample stopped before recording because an owned
startup descendant was not classified. A private support directory alone does
not isolate the normal App's preferences, collectors, notification setup or
restored chat panes. The normal model even reads notification preferences before
App.init. The Guided starter input failure is a separate source partition.

Mechanism: normal App construction is already too late for a private guard.
Use an explicit entry decision before constructing that App. The supported
private branch owns one non-restorable AppKit window, reuses real ProjectRow and
GuidedNewView, and calls only the admitted Go creation/plan dispatcher. It has
plain form state and in-memory notification preferences, not a CFPreferences
suite, scene restoration or a fake CLI. Ordinary startup remains the default.

Criteria written before execution:

1. Ordinary environment selects normal App construction; any partial, blank or
   invalid private contract refuses before either startup callback executes.
2. A canonical UID-owned 0700 root, exact marker, private child directories,
   empty provider roots, stopped-runner sentinel and exact owned CLI admit.
   Wrong marker, relative root, symlink root/child/CLI, missing stop, nonempty
   provider root and mismatched environment each refuse with zero callbacks.
   Duplicate marker keys, hard links, incomplete enumeration and a changed CLI
   hash also refuse. The expected SHA256 must come from the reviewed compiled
   private-dispatch source receipt; blindly hashing an old installed CLI does
   not establish that provenance. Native qualification must retain both pins.
3. The private model uses a protocol-backed memory store. Seen/feed mutations
   remain in that store; no UserDefaults suite/domain is instantiated by it.
4. The private process disables semantic preference reads and performance
   marker reads before the owner-home lookup. Ordinary behavior stays intact.
   Project updates explicitly skip shared manifest-agent preference mirroring;
   an injected callback must run normally and remain at zero in private mode.
5. Real status/queue envelopes must declare private scope and stopped runner;
   malformed, ordinary, active or execution-mode responses fail closed before
   replacing displayed state. Failed enqueue must not show a success result.
   Exit zero with unchanged queued state must also refuse: confirm newly added
   run IDs, exact task and every intended project from the real status readback.
   From-scratch projects have no static group. An explicit All private projects
   target must queue one real plan for every registered private project, refuse
   an empty registry, and reject partial readback rather than claim a batch.
   After a confirmed success, a newly refused missing-target or blank-task
   request must clear the earlier success notice, leave queued state unchanged,
   and deliver no CLI call. The first focused run retains this control against
   the current clear-after-validation ordering before any repair is applied.
   The real Go `AgentRun` has non-pointer `time.Time` fields: its zero dates
   serialize as `0001-01-01T00:00:00Z`, despite `omitempty`. The wire control
   must admit that exact unstarted value for both run dates while refusing
   nonzero dates, alternate spellings and malformed values. Existing fixtures
   omitted the keys and did not expose this Go-to-Swift readback mismatch.
   The final private CLI (source `bbf2fd63`, qualified binary SHA256
   `3a4b0f3ea56db08bdfad60add8b6fb204ab35b6973b7ccf8270e22ef3e871797`)
   actually created one fictional workspace, queued one plan and read status.
   Both zero dates were observed; the retained derived-run JSON artifact has SHA256
   `2b307d326502a8e5364a90121e0dcf933f89caa504af699beb610ee18aa37989`
   and its values are embedded in the Swift decoder control. Producer provenance and raw
   status are retained in the private acceptance receipts; this is wire proof,
   not native app or provider execution proof.
6. Hosted pixels show the limited creation-and-plan view and genuine product
   row renderers. This is source/UI acceptance, not native recording proof.
7. Full normal Swift hooks and immediate normal land must pass with
   COMMANDEM_HOOK_DRYRUN=1. No install, restart, TCC/signing changes, live-app
   actions or provider calls are part of this unit.

The contract prevents accidental owner-state access in this supported path. It
is not a sandbox against a malicious process running as the same user. The full
normal Home, chat, execution, Fleet/Gate/Receipt and native sample remain open.
The current private delegate closes its singleton lock on exit. Native process
shutdown and pending one-shot CLI descendants still need bounded qualification;
this source unit does not certify recorder cleanup or authorize a new take.

First focused receipt: the genuine Go zero-date control refused as expected,
but most fixture admission controls stopped earlier at the recursive path
check. A standalone own-temp Foundation/POSIX diagnostic showed enumerated
physical `/private` entries resolve to `/var` or `/tmp` in Foundation while
POSIX `realpath` preserves the physical spelling. Admission now compares
POSIX canonical paths at the root and every entry. A physical `/private/tmp`
positive and its `/tmp` alias negative are declared before their next run;
existing symlink and hard-link negatives must still refuse. The fixture also
pins its original CLI digest once: recomputing it after deleting/replacing the
CLI caused a test `try!` crash and did not exercise admission. The first
framework `InvalidTransition` is retained as UNKNOWN, not a JSON mechanism.
No timestamp or notice repair has been applied yet.

The second focused run still stopped at root admission: Foundation's
`standardizedFileURL` also rewrites these physical paths, so retaining that
comparison kept the same failure class. The third run removes that Foundation
comparison and relies on exact POSIX `realpath` equality, which also rejects
relative components, duplicate separators, public aliases and actual symlinks.
The second run's refusal negatives are not qualified discrimination evidence
because their positive fixture never passed. Both timestamp and notice remain
unrepaired until the intended controls execute.

The third run admits its explicit physical `/private/tmp` positive, but
legacy fixture roots from Foundation's temporary-directory resolver are public
aliases and now correctly refuse. Fixtures now allocate directly under the
physical `/private/tmp` parent; the actual staging producer also uses physical
paths. Before changing Guided's adjacent path validator, a new hosted footer
control requires that physical staged parent to enable Next while its `/tmp`
alias disables Next. The three current intended negatives are canonical Go
zero dates, stale success notice, and Guided's physical staging parent.

The physical-fixture run executed 24 tests, exit 1, with exactly the five
assertions across the three intended failing controls: canonical zero-date
wire refused, missing/blank inputs retained the previous success notice, and
Guided Next rejected the physical parent while accepting its public alias.
All remaining 21 tests passed, including actual admission positive and
symlink/hard-link/alias/incomplete-enumeration refusals. No framework transition
error or try! crash occurred in this run. The repair now accepts only nil,
empty or the exact canonical Go zero timestamp, clears the success notice
before new input validation, and uses exact POSIX canonical equality in the
private Guided context too. Ordinary Guided behavior is unchanged. The next
run must pass all three controls and retain all refusal cases.

Focused-after passed all 24 tests. Visual QA then rejected the initial private
view image: SwiftUI ImageRenderer omitted text/native controls and displayed
an unsupported-control symbol on white. That is a failed image instrument,
not evidence that the private native window renders blank. The private-view
check now uses a dark AppKit NSHostingView in its own non-key/non-main window
constrained offscreen and captures only its own view bitmap. Its next bounded
run must produce readable project/queued rows and the actual queue controls.
The genuine Guided dark footer/completion images were readable.

The replacement own-host image check passed (one bounded case) and visual QA
showed readable project and queued-plan product rows, queue scope/task/submit
controls and private scope copy in dark appearance. Guided Step 2 and completion
also render clearly, with Done only at completion. These are own-host images,
not a native diagnostic or recording acceptance. Focused source criteria are
PASS; the normal unfiltered Swift commit gate and immediate land are next.

First normal unfiltered commit hook completed 2,954 tests in 392.954 seconds,
with 36 existing skips and exactly two source-guard failures. The actual normal
snapshot subprocess completed; both own XCTest/snapshot processes exited.
AgentCopyGuard flagged the real `CLAUDE_CONFIG_DIR` environment key, which is
now narrowly documented as the provider-specific private config binding in the
guard's existing file/literal allowlist. ProductLanguageRollout flagged the
new Command Center literal; it now renders `ProductWorkspace.commandCenter.title`
like the other product surfaces. The commit refused and no land ran. This is
an honest failed gate, not accepted app or native qualification. A bounded guard
run must verify these two repairs before the next normal unfiltered hook.

The bounded AgentCopyGuard/ProductLanguageRollout repair check passed all seven
cases (5.814 seconds); saved delta review CLEAR. The scanner itself and generic
provider-copy rules are unchanged. The second normal commit hook now retests
all Swift cases, including normal app snapshots. No native qualification is
claimed until this actual gate and immediate land succeed.
