---
mission_id: m-bf5eb082
---

# Explicit current native Note/Comment selector search

Status: qualified bounded local selector-catalog **candidate, not landed**.
Focused runtime and generator/static results are recorded below; final
documentation/reference verification and normal integration have separate
receipts. The initial test-only baseline had no catalog API or flag.
This is a bounded candidate under remaining task `t-999d4829`, not completion
of Mission 615's indexing/Matrix/context/parity work.

## Trigger and shipped boundaries

The owner requested continued missions. Source inventory at
`e6831881e5303754a911765c08b955a72551c765` confirms that adapter metadata search,
static file-mode inspection, native Note inventory, exact Note/Comment Source
capture, the desktop Note reader, and loaded scratchpad Find already exist.
They must be preserved. `search` greps tracked code; `chatsearch` searches
transcripts. The missing candidate is explicit project-local discovery of
current native Note and Comment selectors through a literal content query.
It is an optional addition, not a regression against an advertised contract.

## Proposed bounded contract

The separate mode is `sync collaboration --inspect-native-catalog FILE|-`.
Its schema-1 request contains exact `project_id`, `privacy_mode`, nonblank
literal case-sensitive UTF-8 `query` (at most 1024 bytes), and
`include_private` (default false). It searches current non-tombstoned Note
titles/current bodies and current non-tombstoned Comment bodies in that exact
project. Old revisions, provenance, attachments, display paths, foreign
projects and deleted content are not searchable text in this first slice.

Standard and Strict permit this explicit local catalog read; private result
rows are excluded unless `include_private=true`. Within the catalog handler,
request validation rejects Incognito before resolving the default native store
or reading `collaboration.json`. This is handler/API ordering, not a whole-CLI
no-effects guarantee. The normal main/execute startup is retained: abandoned
incognito-session recovery, dotenv/preferences loading and existing support
migration may run before dispatch. `DefaultNativeStore` itself resolves through
the existing migrating `support.Path` locator. `log.Init` configures an in-memory
level from the environment; it is not a disk writer. The catalog API does not
mutate, recover or quarantine native state and creates no index. This unit adds
no provider, watcher, native UI or new migration/recovery operation. Explicit
private inclusion is not approval for outbound sharing or context admission.

The optional `native_catalog` payload under the existing schema-1 collaboration
preview envelope contains `schema_version`, `native_schema_version`, exact
`project_id`, `include_private`, one-file `state_digest`, `matches` and disclosed
`limits`.
Each match contains `kind`, `id`, identity-only `target`, current `revision`,
optional current Note `title`, `visibility` and `match_fields`. Results contain
no bodies, snippets, attachment text, author/account metadata or history. The
operator can separately recapture a selected exact Source with the existing
inspector. Sort by exact UTF-8 kind then ID, without normalizing selectors.

Reuse the accepted strict current-schema native reader and full-state
validation. Refuse more than 256 matches, more than 1 MiB compact `native_catalog` payload, or
the inherited 8 MiB state budget wholly, rather than silently truncating.
These are format bounds, not performance or hostile-filesystem guarantees.
Missing, corrupt or unsupported state is unavailable, not an empty result.
The inherited regular-file observations are not ancestor confinement,
concurrent-mutation exclusion or an I/O deadline.

The nonregular/final-symlink refusal criteria below apply to the **native state
file**, through the accepted reader. Request FILE/stdin still uses the existing
bounded stream decoder, whose FILE path uses `os.Open`; it does not establish
request symlink rejection, FIFO nonblocking admission, a stream duration bound
or hostile request-path protection. This unit changes neither that decoder nor
the native reader, and makes no such broader request-I/O claim.

The historical subsections below retain their contemporaneous statements:
“pending”, “held” and “no result” describe those frozen stages. The **Measured
qualification and limits** section is the controlling current runtime verdict.

## Historical criteria frozen before the test-only baseline

1. **Healthy prerequisite:** real `NativeStore.Update` and Comment CRUD create
   current stored Note/Comment records. Existing real CLI Note inventory and
   exact Source capture for both kinds must succeed with current bodies and
   selectors. Their native support bytes/file inventory must stay unchanged.
   A failure here makes the new-mode sample invalid.
2. **Current-source semantic RED:** with only consumer tests mounted, actual
   Cobra and the separately built CLI are expected to reject the new unknown
   mode while the healthy prerequisite succeeds. Tests expect the proposed
   valid catalog, hence fail semantically after compiling. Unknown-mode refusal
   is a missing optional entrypoint, not a product regression. A compiler or
   selector failure never counts as the required RED.
3. **Matching result after separately authorized treatment:** the same valid
   project snapshot has one matching current Note body and one matching current
   Comment body, with unrelated titles and unmatched parent comments. Require
   exactly both metadata selectors and their exact revisions, literal-query matching,
   include-private posture and original-file state proof. No body or unrelated
   metadata may appear. The existing Source inspector must accept each row.
4. **Discriminating opposites before product readiness:** fixtures must also
   contain old-revision-only, metadata-only, foreign-project, private and
   tombstoned lookalikes, plus a regex-looking literal query and an unmatched
   query. Only eligible current exact-project records match by default;
   explicit private inclusion adds only eligible same-project private records.
   A deliberately omitted eligibility guard must make the real consumer test
   RED, then exact intended source is restored. These controls are planned,
   not present or run in the first entrypoint-only sample.
5. **Later safety qualification:** Incognito/request refusal before persistent
   locator access; malformed/schema/unknown-field/type/privacy/query errors
   fixed and content-free; valid empty distinct from missing/invalid state;
   limit/one-over controls; no recovery/quarantine/writes; no provider/binding
   dependencies; isolated whole-file and directory preservation. Existing
   inventory/source modes and all unrelated sync paths remain unchanged.

Only three paths belong to this first instrument: this document and the two
new Cobra/E2E test files. No future catalog production types are referenced by
the tests; requests/results use local test structs and existing native APIs.
No new flag, response-union member, dispatcher, startup route, production
reader or privacy change is mounted before root reviews the actual baseline.
All qualification uses synthetic private roots, offline jobs 2/nice 15 Go
tests; no owner-data scan, provider, native, full-suite or roadmap mutation.

If root authorizes treatment later, proposed files are a new same-package
native catalog API and new command dispatcher plus small sync-envelope/dispatch
and Cobra-flag hunks. Help/reference outputs must regenerate normally. Broad
`t-999d4829`, Mission 615 and all shared-context integrations remain open.

## Historical post-baseline schema amendment (before any treatment)

The first frozen draft included the caller's query in successful output. Root
review chose to omit it: this is a metadata-selector catalog, not a query echo.
The request still carries a literal query; success may disclose the explicit
`include_private` filter, but carries no query, body, snippet or query-derived
authorization/hash. Error diagnostics must remain fixed and content-free.
The original draft and its pin are retained in the private baseline packet.
Initial selector assertions are unchanged by this amendment; no production
mode, API or flag was present during that baseline.

## Mounted treatment (historical pre-qualification state)

After the entrypoint-absence baseline closed, the bounded API and separate CLI
dispatch/response member/flag were authorized. Request validation precedes the
default native-store locator; existing standalone modes retain their precedence
and unrelated explicitly changed flags refuse before input. Only this standalone
mode adds `native_catalog`; success omits the caller query and all content bodies.
The API uses the unchanged native Source reader and full current-state validator.
No persistent store/index, main entrypoint, provider or privacy-admission changes
are included. The generated CLI references must be refreshed by documented
generators after both authors freeze their source. This paragraph describes
source, not a passing runtime verdict.

The original baseline document is preserved privately with SHA-256
`bd1ace6978cccc412294c72f1ebb59feaf514a106801c398aa9eea6ebf59ba45`;
`45f32f5fb8eb47b2a13c697707eb6a4f0a90b2805c192cedadcd66e8c5df0816`
is the baseline three-file manifest hash, not that document's hash. The actual
first baseline compiled and produced two healthy prerequisite leaves PASS and
two proposed-entrypoint leaves FAIL (plus the two parent FAIL nodes). The real
binary printed unknown flag; the Cobra fixture records a nonzero Execute result
but drops ordinary Execute error text, so it does not independently prove that
specific diagnostic. This is missing optional-entrypoint evidence, not regression.

The next deliberate omission control is narrowly specified: temporarily replace
`nativeCatalogVisibilityAllowed` with `return true`. The real Cobra
`TestNativeCatalogCobraFileStdinPrivateAndSelectorRecapture` and real binary
`TestNativeCatalogBinaryPrivateLiteralSelectorsAndNoSideEffects` must reject the
result because their default request must yield zero private rows; explicit
local inclusion is the healthy two-row opposite. Restore exact intended source
before matching. No source mutation or omission result is claimed here yet.

## Historical wrong-target preregistration and amendment

Initial matching passed the mounted catalog's collaboration path. Before final
readiness, source review found adjacent `cmdSync` guards for existing standalone
native readers but no corresponding guard for the new catalog flag. This is a
new-entrypoint routing hypothesis, not evidence from a run. Before any guard
change, new Cobra and real-binary tests select `sync planning` and bare `sync`,
with a canary missing request path and an explicitly empty catalog flag. Require
fixed `--inspect-native-catalog is only used with sync collaboration`, exit 2,
empty stdout, unchanged private fixtures, and zero available fake-provider calls.
A generic old usage failure is not this specific target refusal. No nonlocal
sync provider is exercised. Only an actual semantic failure permits the proposed
adjacent four-line target guard; its production change is still held.

The wrong-target control actually compiled and failed all eight expected leaves
(and their two parent nodes). `sync planning` ignored the catalog flag and
returned success/output; its first call also changed the synthetic fixture tree
(the exact changed file was not captured by the boolean inventory assertion).
Available fake providers were not invoked. Bare `sync` already returned generic
usage refusal, so those leaves establish only the missing target-specific cause.
Root then authorized the adjacent four-line `cmdSync` guard, after the existing
early polling/recovery refusal priority, matching the native inventory/source
pattern. This amendment records the observed routing cause and narrow treatment;
its matching result is still pending.

## Measured qualification and limits

Runs used synthetic private homes/support roots and available fake provider
executables where the binary fixture supports them. The tests requested no owner
project scan, provider execution, OS application or model/context admission; the
available fake-provider sentinels were not invoked. This is not a whole-binary
I/O trace. The exact source under test was checked before/after phases; this is
not a continuous byte guard. Direct Go children were waited and their original process groups were
observed absent after natural completion; this is not all-descendant or
machine-quiet proof.

| Phase | Actual Go outcome | What it establishes |
| --- | --- | --- |
| Original optional-entrypoint baseline | 1; two healthy leaves PASS, two new-mode leaves FAIL, two parents FAIL; 54.564 s | Real stored Note/Comment inventory/capture works while the optional entrypoint is absent; no compiler error counts as RED. |
| Initial mounted CLI matching | 0; 104 terminal nodes PASS, zero skips; 54.712 s | Existing baseline consumers plus local private/default, strict request, selectors, proof, plain text and operand controls. |
| Wrong-target baseline | 1; eight intended leaves and two parents FAIL; 20.267 s | Planning ignored the new flag and entered the old path; bare sync lacked the specific target cause. |
| Adjacent target-guard matching | 0; exact prior 104 plus ten new terminal nodes PASS, zero skips; 27.708 s | Narrow routing treatment and original catalog behaviors both hold. |
| API private-guard omission | 1; intended selector test FAIL and independent admission test PASS; 6.421 s | Omitting private eligibility admits private matches; a healthy opposite remains. |
| Real CLI private-guard omission | 1; exactly the Cobra and binary default-private tests FAIL; 31.451 s | Both actual consumers detect the omitted guard, rather than merely comparing helper output. |
| Exact API restoration plus race | 0; 11 terminal nodes PASS, zero skips; 12.168 s | Intended API bytes restored; selected API checks pass under the race detector. |
| Restored CLI race and old-reader regression | 0; 387 terminal nodes PASS, zero skips; 73.510 s | Exact 43 top-level tests, 34 aggregate nodes and 353 leaves; all 114 catalog IDs retained, plus affected existing native inventory/Source checks. |

The original API matching also passed 11 terminal nodes in 7.992 s. The exact
private-eligibility return expression was restored from a durable authoritative
preimage before the final runs. Failed baseline/omission runs remain FAILED;
passing treatment never rewrites them. The E2E test driver runs under `-race`,
but its separately built normal product binary is **not** thereby race
instrumented. There was no full `go test ./...` or native UI acceptance in this
unit.

The catalog is metadata-only, not nonsensitive: current Note titles and explicit
private selectors can still reveal local information. It returns no caller-query
field, body, snippet, history, account/provenance, or stored target display path.
The 1 MiB bound covers the compact `native_catalog` payload; the schema/action
collaboration envelope adds a small amount beyond that payload. The state digest
is correlation with observed file bytes, not authenticity, authorization, a full
history proof or future selector currency. Exact Source recapture is still needed
before subsequent use.

The inherited decoder treats optional JSON `include_private:null` as false and
`privacy_mode:null` as its Standard compatibility default. This unit does not
claim every scalar null is rejected; required schema/project/query zero values
still fail validation. Native-state static regular-file/final-symlink checks and
format limits do not establish ancestor confinement, hostile path-race exclusion,
an I/O deadline or request-stream nonblocking behavior. Private inclusion never
authorizes outbound/context admission. Broad task `t-999d4829` and Mission 615
remain open: there is no persistent corpus index, UI search integration, Matrix
projection, shared-context registration or cross-platform parity claim.

## Generated artifacts and scoped static checks

The documented golden-update command completed with Go 0 and 29 terminal nodes
PASS in 3.226 s; it produced no golden byte changes. `make cli-docs` completed
with exit 0 in 9.855 s and added only the generated catalog flag row to the sync
reference. The verb-only gallery CLI JSON remained byte-identical. No golden or
reference content was hand-merged. Scoped `go vet` on `internal/collabsync`,
`cmd/commandem` and `test/e2e` completed with exit 0 in 12.390 s. A normal private
`cmd/commandem` build completed with exit 0 in 3.194 s; it was not installed.
Final doc/golden/help/gallery-contract guards are recorded separately before
normal commit/integration. These checks do not upgrade this unit to full-suite,
UI, owner-run or broad native-index acceptance.

## Startup operand and no-effects scope clarification

A final existing-contract check found the new valued sync flag missing from the
finite `adapterPreviewSyncOperands` table. Its actual declaration-comparison
control returned Go 1 in 13.354 s: one intended FAIL and four healthy PASS nodes.
Only the catalog operand row was added. Matching race/regression then returned
Go 0 in 47.349 s: exact prior 387 plus all five existing startup test IDs,
392 terminal nodes PASS and zero skips. This preserves the existing preview
startup classifier's handling of valued operands; it does not add an early
catalog route or make all CLI startup side-effect free.

The original historical criterion 5's “no recovery/quarantine/writes” is qualified
only for the catalog's native-state operation and observed synthetic fixture
inventories. Those fixtures did not establish absence of startup cleanup or
legacy support migration for other filesystem states. A global binary no-write
claim was **not qualified**. Incognito's catalog-request rejection precedes its
default native-store locator inside the handler, not the normal main startup.
The API's explicit-store reader performs no native-state mutation or recovery;
the CLI retains the existing startup and default-locator behavior described
above. This scope clarification adds no production early route, locator change
or broader filesystem guarantee.
