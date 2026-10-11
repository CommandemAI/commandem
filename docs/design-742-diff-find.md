---
mission_id: m-0084a5c7
---

# Mission 742: Diff pane Find (criteria first)

## Trigger and inventory

The owner requested usable Cmd+F across all project panes. The Diff tab enters
a change-review card by default; the raw body is only mounted after an explicit
review action. Neither branch registers a pane Find endpoint. Existing lenses
slice the displayed, redacted diff, but unified per-hunk actions use the full
raw list at the same integer index. Applying a filtered display index directly
to that raw list can stage a different file. The current Git header parser also
splits on ` b/`, while quoted Unicode headers use a different representation.
Porcelain and untracked reads split newline-delimited quoted names.

These observations motivate the controls below; they are not a claim of an
observed provider, installed-app, or performance result. All execution remains
queued to the parent lane. The worker prepares files only, with no compiler,
provider, installation, restart, push, or landing.

## Preregistered pass/fail criteria

| ID | Criterion and failure evidence |
|---|---|
| D1 | Actual mounted project Diff accepts scoped Cmd+F from its review card, enters raw display, shows and focuses a local path filter. Repeat preserves query and restores focus; Escape/close clears and restores the loaded set. Before source is changed the same public event must refuse or lack the field. |
| D2 | A case-insensitive path query filters diff sections, tracked staging entries and untracked paths, intersecting the active intent lens. Content-only text, hidden raw secret text and an excluded lens path cannot become query hits. Empty query restores original content; no-match has an explicit filtered state and cannot render Clean. An interface-only unfiltered seam must fail these opposite cases. |
| D3 | Filtered per-hunk links address paired original raw patches with exact file path, complete file-header bytes, and hunk-header identity. Uncertain count/order/header alignment has no action links. A selected second file stages its own raw patch, not raw index zero. Pending discard retains an immutable patch value across a query/refresh, rather than a new target at the same display index. Reintroducing prefix-index treatment must fail the controls. |
| D4 | Quoted Unicode, spaces, tabs and rename paths are decoded for read projection and original file identities. The patch header remains byte-exact. NUL porcelain rename order consumes its second source-name record; literal arrows/newlines are not parsed as metadata. Actual `/usr/bin/git diff --no-index` output must drive a compiled old-path negative before treatment. Prepared status `-z` fixture includes rename destination first, source second. |
| D5 | File Stage/Unstage still uses the original path identity. Stage all/Unstage all remains global, with an explicit caption when a filter/lens is active. No Git write command or write precondition is changed. Commit controls remain based on the complete staged set. |
| D6 | Loaded filtering does not add a query to refresh/task/watch identity or call a provider. Rendered diff/untracked content remains a bounded document, no new scrolled composed rows. Existing display caps, redaction, error and explicit refresh semantics remain. No responsiveness certification is inferred from functional tests. |

## Proposed ownership

`CommandemDiff.swift`, new `DiffPaneFind.swift`, focused tests, the minimal
`DiffLens.sections` read-path delegation, and this ledger only. Parent owns the
shared host wiring, common Mission742 design, roadmap, serial tests, commit and
landing. DiffDoc and shared Find helpers remain unchanged.

## Validation state

Criteria written before treatment. Baseline and treatment packets will be kept
separately. No compiled verdict has occurred in this worker.

## Read transport correction before implementation

`CommandemExec.nativeText` trims leading whitespace. Porcelain v1 begins an
unstaged-only record with a space, so switching that read to NUL framing alone
would still lose its first status-column separator. The shared executor remains
untouched. The bounded proposal uses porcelain v2 `-z`, whose record type is an
ASCII non-space prefix. Untracked reads likewise use v2 status rather than a
path-only `ls-files` stream, so a filename's leading spaces cannot be trimmed.

D4 is extended before that treatment: an actual model read over an isolated
prepared index must preserve a first unstaged-only record, leading/trailing
spaces, newline and Unicode names, and a rename's destination/source order.
The v2 decoder must refuse malformed/unsupported observations distinctly from
a valid empty result; callers surface a fixed read error instead of Clean.
Fixture index preparation is restricted to temporary test roots with explicitly
synthetic identity; this is not a new Git write executor or provider path.

## Document dependency and affordance ledger (before validation)

The prepared hunk treatment depends on Notes unit `7cf5acd1`, which accepted
`PaneTextDocument` and `PaneDocumentFind`. It uses that read-only document and
DiffDoc's existing colored header/action-link builder in one scroll region,
including a bounded untracked appendix. The old experimental AppKit container
flag no longer selects a distinct hunk renderer in this proposal; Split and
plain Both-mode renderers retain their original selection. No experimental
performance result, matched soak, or whole-pane responsiveness certificate is
claimed. This is an explicit functional render-path change.

Stage/Unstage links still address full selected original patches. Discard retains
its destructive confirmation. Read-only selection/copy span the shown document.
The existing hunk/line caps remain and a separate UTF-16 document cap bounds
worst-case UTF-8 layout bytes; all omitted content is disclosed. The raw patch
is never excerpted or displayed. Filters still search all admitted loaded paths
before the display budget. File-list Stage/Unstage closures retain original
DiffFile paths; their existing non-scrolled expansion remains. Git rename source
and destination are admitted as read evidence, but the unchanged file action
executor is not being certified as an atomic whole-rename unstage operation.

Before treatment, add the budget API-only seam and run a budget omission control
that returns the unbounded full attributed document. It must fail the byte/line
controls. Canonically equivalent but byte-distinct path/header evidence must not
borrow a raw patch identity; cache keys likewise use exact UTF-16 observations.
The generic transport repairs invalid UTF-8, so v2 observations containing a
replacement scalar are conservatively refused rather than retargeted. This can
also refuse a literal replacement-character filename; no byte-arbitrary path
certification is claimed.

## Ambiguous unquoted-header control (before implementation)

Git also leaves ordinary spaces unquoted. The actual no-index fixture is
extended with a path containing literal ` b/`: the old last-separator parser
loses the destination prefix. D4 requires +++/---/rename-to evidence to recover
that full path, leaving every original header byte untouched. A header with
multiple separators and no unique same-path interpretation or authoritative
metadata remains unknown. Such sections still count in the lens denominator,
are excluded from active matching, and carry a fixed unknown-path disclosure.
No actions are available for an empty/unknown hunk path.

## Both-mode label preservation (before implementation)

The model prefixes combined output with explicit STAGED/UNSTAGED markers. D2
requires a path-filtered Both result to retain the correct marker with each
selected section; otherwise dropping an earlier section can silently drop the
only mode evidence. A constructed two-mode control selects only the second
mode and must retain UNSTAGED while excluding the first mode. Single-mode Git
headers and every raw patch remain unchanged.

## Non-hunk section preservation (criteria before correction)

Independent review found a concrete hole in the proposal: its unified branch
uses HunkStagingView whenever the loaded diff is nonempty, but that document
initially included only `@@` hunks. A matched binary, rename-only or mode-only
section could therefore yield a blank document, even though its path matched.
The previous active-lens raw renderer retained that metadata.

D2/D6 now require these three matching no-`@@` controls to yield visible bounded
metadata from the displayed redacted source. A mismatched path or a lens which
excludes that section must omit it; clearing must restore it. Non-hunk metadata
gets no hunk action links and never falls back to rawOutput. Mixed hunk plus
metadata sets disclose any omitted metadata when the shared display budget is
spent. One TextKit document, existing action identities and the byte/line caps
remain. The initial proposal lacking this path is retained in the private packet
as an additional omission control; no compiled verdict is claimed by the worker.

## Mode-bound presentation and dispatch (criteria before correction)

Independent source review found a second proposal defect: the presentation key
omitted mode while its Stage callback consulted the current picker mode. Changing
Worktree to Staged could retain Worktree body/Stage labels but dispatch reverse
apply. Adding mode to the key alone is insufficient because the async refresh
can still leave old bytes loaded during the transition. No Git mutation has
been reproduced or is claimed by this source-only worker.

D3 now requires an immutable read/presentation identity which includes requested
mode, the mode that produced the loaded observation, exact displayed/raw bytes,
and local query/lens/untracked identity. A mode-only change with identical bytes
must invalidate the presentation; a loading transition or desired/loaded mode
mismatch must refuse hunk links and callbacks with a fixed disclosure. A fresh
admitted Staged observation uses Unstage/reverse semantics from its captured
mode, while an admitted Worktree observation uses Stage/forward semantics.
Stale source/filter identity also refuses dispatch. This is read provenance and
view dispatch admission only; Git write commands and preconditions stay exact.
The parent will execute the baseline/mode-omission controls before treatment.

# D4a source-review supplement, criteria first

The prepared v2 decoder checks the submodule field's length/first character only. Git's primary status specification requires N... or S with fixed C/M/U-position flags. That motivates a new opposite control, not a reproduced verdict. Before implementation and before a compiled control: valid N... plus all eight allowed S flag combinations must remain admitted; NCMU/SXYZ/S.C./S.MC must refuse. Run this against the unmodified initial candidate first, after root Links full gate closes; only an actual compiled RED can convict a correction. All existing model transport/write methods and controls remain, original packet immutable. No actual submodule repo, Git write action, remote/provider or complete v2 semantic certification claimed. Source https://git-scm.com/docs/git-status (porcelain-v2 submodule field), inspected2026-10-11.

## Root actual baseline, 2026-10-11

The exact accepted before-model/Lens plus the explicit API-only helper and
22 criteria-bound tests compiled. Saved `diff-before.log` reports 22 completed
tests, 107 assertion failures and zero unexpected failures (two NFC-only
fixture assertions were subsequently classified invalid) at
10:01:56 EDT. Its original tool session was closed before recovery; the report
does not infer an unavailable outer exit code. The failures discriminate the
missing mounted endpoint, loaded path projection, exact path decoding, patch
pairing, mode provenance, metadata and document budgets. D4a's before-helper
failures do not alone convict the unmodified candidate decoder; the separate
initial-candidate control remains required.

The Diff launch preceded peer744's matching launch by 13 seconds. Both lanes
retained this resource overlap; no failure cause is inferred. The peer stopped
its own invalid pre-test attempt without signalling root's process. Root's
completed baseline is preserved and its next compiler/native/build/hook/land
operations are explicitly paused for the peer's whole744 acceptance and land.
No source, provider, installed-app or real-project action occurred.

## U1–U4 source-review supplement, criteria first

# Diff unknown-path display supplement — criteria first

Status: PRIVATE PREPARATION ONLY. This file precedes test/proposal authoring. No test, compiler, gate, Git/provider/runtime action or tracked source change is performed by this packet author.

## Trigger, evidence and mechanism

The original treatment keeps unresolved Git sections in the source/denominator and excludes them from active path matching. Static review found that its unified document also excludes empty-path hunks and metadata when the query and lens are both empty: `select` and `nonHunkMetadata` call `includes`, which rejects an empty path. The outer view shows an exclusion disclosure only for an active filter. A nonempty unknown-only source can consequently yield an empty unified document. This is a source-convicted candidate, not an executed product verdict.

## Preregistered criteria

- U1: An unfiltered unknown-path binary/non-hunk section remains visible from the supplied redacted display source. The document states a fixed unknown-path disclosure and has no hunk action links. Empty query/lens restore that same visible source. An active path query or intent lens still excludes the unknown section, and its denominator stays unknown rather than claiming Clean.
- U2: An unfiltered unknown-path parsed hunk remains visible as redacted body content with the same fixed disclosure, while exact raw-patch admission remains unavailable. Neither Stage nor Discard links, nor `patch(at:)`, become available. A raw private canary never appears. Query/lens exclusion remains unchanged; clearing restores the redacted body.
- U3: Existing exact path/header/raw pairing and mode admission, D4a submodule-position controls and all ten Git execution methods remain unchanged. This supplement adds no filename inference or write capability.
- U4: Execute the two prepared controls against the unmodified original initial candidate first. Only their actual intended display/identity assertion failures qualify the correction. Compilation, fixture setup and transport failures are separate. The proposal alone is no RED/GREEN evidence; parent owns serialized controls, final suites and acceptance.

## Precise inherited limit

DiffFile still uses a Swift String `s:/u:` path ID in the expanded per-file ForEach. Canonically equivalent but byte-distinct same-stage filename strings can collide at that UI identity layer. D5 in this unit proves original path values and unchanged execution methods, not collision-free row identity or observed Git write behavior. No per-file identity implementation is included here.

The unknown-hunk fixture intentionally supplies incomplete/uncertain displayed headers; it is not an observed real Git partial-output, binary repository or destructive dialog sample. Unknown display preservation is not a trust upgrade or a source/byte-arbitrary-path certificate.


## Original candidate control and fixture refinement

The original three-source candidate plus the minimal host key compiled and
completed 24 tests, outer exit 1: 18 failures, one unexpected. D4a failed all
four invalid submodule-field refusals while its nine valid observations passed.
U1 failed five intended display/disclosure assertions. U2 delivered its parsed
unknown hunk but failed intended preservation/disclosure checks; its final
XCTUnwrap on that expected missing value also threw. That incidental throw is
fixture-invalid and cannot qualify complete acceptance. Replace the body
comparison with optional-body equality so missing content remains an ordinary
assertion failure, with no throw or weakened assertion.

The actual Git Unicode test independently failed two NFC-octal spelling
assumptions while decoded path and original-header equality passed. A separate
Python-written local no-index read produced NFC quoting, so a filesystem or
Swift-writing representation difference remains a hypothesis. Before altering
that test expectation, retain the synthetic actual header in its assertion
failure message and execute only the affected fixture controls. No product
path, Git execution or provider correction follows from a presumed cause.

Refined before-candidate control completed two tests, eight assertion failures,
zero unexpected, outer exit 1: six qualifying U2 failures and two NFC-only
fixture-invalid assertions. U2 contributes six preserved ordinary failures;
the original helper therefore convicts the display correction without a throw.
The captured synthetic Swift-written Git header is `cafe\314\201` (NFD), while
the separate Python writer produced `caf\303\251` (NFC). Correct only the
fixture's asserted delivery alternatives to these two Unicode byte spellings,
and assert the patch retains whichever Git actually emitted. Decoded logical
path and complete original header checks remain. No production normalization
is introduced. The earlier baseline's two NFC-only assertions are separately
fixture-invalid; its actual old-decoder/path negatives remain distinct.

After these actual controls, adopt only the three unknown-display helper deltas
and the fixed C/M/U-position submodule guard. Preserve raw alignment, all mode
checks, original write methods and whole744 host/shortcut behavior. Restored
controls and a separate actual-Git decoder omission remain required before
final acceptance; no complete porcelain-schema or physical UI claim follows.

## Restored and discriminating source controls

Restored final candidate: all 24 tests PASS, zero unexpected, external exit 0.
The actual mounted host focus/refocus/Escape sample passes in both pane positions.
The actual temp-index status read and no-index Unicode/separator reads pass.
Six independent controls were regenerated as one-delta variants from final
helper `184b9d4d`, preserving both newly convicted corrections:

| Omission | Compiled controls | Intended failures | Unexpected | Verdict |
| --- | ---: | ---: | ---: | --- |
| Prefix raw selection | 2 | 5 | 0 | RED, exit 1 |
| Final document cap | 1 | 2 | 0 | RED, exit 1 |
| Non-hunk metadata | 2 | 11 | 0 | RED, exit 1 |
| Mode identity | 2 | 5 | 0 | RED, exit 1 |
| Mode admission | 3 | 11 | 0 | RED, exit 1 |
| Old model/Lens filename decoding over actual Git output | 1 | 4 | 0 | RED, exit 1 |

The last control retains the complete current model API and replaces only its
read parser with the original parser, plus original Lens. It uses the corrected
actual NFC/NFD observation and proves decoder discrimination independently of
the baseline's invalid NFC-only assumptions. All final source bytes were restored
exactly, and all ten original execution-method hashes match the before-model.
The independent final static review is CLEAR within this bounded delta; it is
not a substitute for affected suites or the mandatory full normal hook.

## Per-criterion verdicts before mandatory normal hook

| Criterion | Verdict and evidence |
| --- | --- |
| D1 | PASS within fixture: actual mounted primary/secondary review enters raw Find, preserves query on repeat, clears/blurs on Escape. Original no-endpoint assertions fail; restored native control passes. |
| D2 | PASS: path-only loaded redacted matching intersects lenses; content-only/private raw values stay excluded. Filtered no-match is distinct from Clean; Both retains selected mode markers. |
| D3 | PASS within value/source boundary: exact original patch pairing, immutable pending patch and captured mode admission; independent prefix/mode omissions RED5/5/11. No actual Git mutation or destructive-dialog result. |
| D4 / D4a | PASS for tested read evidence: actual isolated v1/v2-status and quoted NFC/NFD/separator reads; old decoder omission RED4. Four invalid submodule spellings RED then refused; all nine declared valid forms retained. This is not complete v2 semantic validation. |
| D5 | PASS for unchanged execution and original values: all ten execution methods byte-identical; file actions retain original paths and full Stage/Unstage-all remains explicitly global. Inherited canonical String/ForEach ID collision is unverified. |
| D6 | PASS for bounded rendering/local read policy: document cap/non-hunk omissions RED2/11, loaded projections and original read/watch identities remain. UTF16 display bound is not a memory/UTF8/performance certificate. |
| U1 / U2 | PASS: unfiltered unknown metadata/body visible from redacted source with fixed disclosure; query/lens still excludes it and raw action identity stays unavailable. Initial candidate/refined controls discriminate each correction. |
| U3 / U4 | PASS within scope: root24 and all67 affected tests GREEN, zero failures, outer exit0; final helper/model/Lens restored exactly, independent static delta review CLEAR. Complete normal hook and land still required. |

Remaining limits: same-mode overlapping Git freshness, arbitrary-byte filenames,
actual writes/atomic rename unstage, physical installed keyboard/VoiceOver,
performance and collision-free per-file SwiftUI row identity are unverified.
The native focus sample uses a non-Git temporary project; unknown/binary/rename
content samples are helper/source controls, not native content pixels.
Source is frozen for the normal complete unfiltered Swift hook and immediate
normal DRYRUN land. No installation, restart, push or provider spend.


Actual first complete normal hook: exit1, 2926 tests/32 skips/two
assertion failures, zero unexpected. Both failures are the existing smart-reply
stale-result test reporting nil terminal fields after a fixed300ms sleep.
Diff controls pass in this complete run. Preserve the failed gate; it is not
full acceptance. Source-level capture/sequence review exposes a fixture
synchronization hypothesis, not a convicted production defect. Separate
Mission600 exact-delivery/barrier controls must resolve it before this unit
retries its normal full hook. Task t-da587774 is pending; runtime/test bytes
remain exact to the preceding frozen packet. No control or gate replay is
claimed from this read-only diagnosis.


Whole accepted Mission600 dependency e3941af52c10e5a40ef429ed27622dec6dc9cf2a
now replaces the unsafe300ms fixture assumption, after a genuine delayed-before
RED2, restored producer9PASS and complete normal unfiltered Swift acceptance.
The first failed Diff full hook remains retained; it is not reclassified as a
pass. Normal whole-dependency adoption preserved the owned742 raw record and
all accepted outside-mission semantics. Diff model/helper/lens/test and Find
routing bytes remain exact; Window additionally preserves the accepted pin
indicator/help change alongside the minimal Diff findPaneKey seam. Combined
Window delta needs its own exact-hash review and final full normal acceptance.
No already completed focused or omission control is replayed from adoption.


Final Diff acceptance: source `860fa79042a86ac70670b504485e0c43f17d518c` completed the actual second normal
unfiltered Swift commit hook with outer exit0 and applicable secret, roadmap
and workbench gates PASS. Successful hook output suppresses the suite summary,
so the exact full-run test count is NOT_EMITTED; the earlier failed complete
run remains retained. Go and package-pin hooks skipped because this unit has
no matching changed files. Combined Window08a77 is independently byte-reviewed
against accepted e394: only the Diff key is added, while pin indicator/help
and all other host behavior remain. All nine frozen source/test/doc/roadmap
pins matched before closeout; all six runtime/test pins stay byte-exact.
Task t-da587774 is done; broad742 remains now for the final shared handbook.
The owned source backup is retained. This documentation-only closeout uses
normal hooks with appropriate no-source skips, then immediate normal DRYRUN
land. No focused controls, providers, installation, restart or push were run.
