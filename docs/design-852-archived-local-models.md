---
mission_id: m-9a41596e
---
# Archived local-model discovery and actions recovery

Mission: m-9a41596e, task t-6bb76046.

## Trigger and file verdicts

The owner asked to retain unfinished archived features. The four commits and
all dirty/untracked files in `claude-localmodels` were compared with main
1b1f175f (routing parent cdab36c7 also carries the already-reviewed tierswap).
Original archive bytes and reconstructed file hashes remain unchanged in the
support directory's archive and `codex-archive-recovery-20261020/INVENTORY.json`.

KEEP/ADAPT `internal/llm/{local,syscap}.go`: discovery, grading and memory
estimation already exist; one-prompt Try and exported name-derived display
metadata do not. Preserve current inference/routing, add the missing pieces.
KEEP/ADAPT `cmd/commandem/{model,cobracmd}.go`: preserve current profile/account
status and readiness policy, add Try presence dispatch, richer catalog fields
and actual grade JSON. New `model_try.go` isolates the nonmutating action.
Port test intent into new recovery files instead of replacing current catalog,
account or LLM tests. Do not replay archived `commandem.toml` records.

KEEP/ADAPT the dirty Swift `AgentModelPreferences`, `ChatProviderModels`,
`CommandPaletteDialog`, `DeferredMenu`, `RolesSettings` and `Snapshot` changes,
and the new `LocalModelBadge` / `LocalModelTryGrade` helpers. Preserve main's
explicit held-refresh and menu-open discovery updates. Add shared server
badges, optional metadata decoding, explicit per-model Try/Grade and synthetic
role/settings samples. Adapt decoder/action test intent; DROP source-string
assertions that merely mirror implementation and tests enforcing RAM refusal.

DROP the draft's hard RAM-based disabling and its statements that every Local
server runs on this Mac or is free. A configured URL may be remote or metered.
Parameter/quantization/weight fields are name-derived estimates; the API does
not report the server's available RAM. Preserve their advisory nature and
selection availability. Correct the draft's `Result<T, String>` to a typed
Error; that source issue was found in review, not a claimed runtime failure.

## Delivered baseline, mechanism and change

Before production changes, five real-CLI controls fail: Try is an unknown flag
(two cases), general model JSON lacks metadata, the agent catalog lacks it,
and `--grade --json` emits a human preface instead of JSON. Read-only discovery
is the healthy opposite. These are actual source-qualified failures against
current code, not evidence from an old archive log.

The recovered CLI dispatches on `Flags().Changed("try")` before account actions
or preference writes. It refuses explicit empty/contradictory options, multiple
targets, absent selection and oversized input. Stdin (`--try -`) is bounded to
64 KiB. One direct completion uses the explicit/configured server, with no
provider fallback, no automatic redirect and no default-model write. Requests
have a two-minute context, a 512-token output request and a 1 MiB captured
response admission. Those are client/request bounds, not a server billing or
actual token guarantee. Latency includes reading the response body. Rejected
response bodies are not copied into errors. HTTP errors, invalid JSON, empty
choices, exact/over-limit and cancellation controls use synthetic peers only.

The UI sends the prompt on stdin, keeps even a flag-shaped model literal after
`--`, and has finite capture deadlines. Existing grade persistence is retained;
JSON is emitted only after the grade is saved, without a text preface. Try/Grade
are explicit actions; no test invokes a real model or changes owner settings.
Error handling uses the CLI error channel and clears the previous result before
starting another action. New metadata is optional for older-core compatibility.
Tool advertising still requires both the existing tool grade and safe complete
conformance evidence (main a22a63d91); no name-derived field supplies permission.

## Validation and limits

Evidence root: `orchestration/evidence/codex-archive-recovery-20261020/`.
`localmodels-baseline-r1` retains five intended failures and the healthy opposite;
`localmodels-matching-r1` passes the same six controls. New response/estimate and
existing account/readiness coverage passes 48 focused race nodes. The extended
real-CLI race controls pass all 17 nodes and cover empty/conflicting flags, unchanged default,
oversized stdin and every original recovered behavior. All calls target fake
HTTP peers; no paid/provider validation is claimed.

Native source contains fake-CLI stdin/error controls, older/new catalog decode,
a mounted selectable remote-model opposite, and two synthetic PNG samples.
Native compile/execution and screenshot review remain pending host acceptance:
the preceding waitany run failed before tests in Metal discovery under an
isolated environment, and the coordinator owns native integration. No claim is
made that these new UI controls ran or that their images have been viewed.
Scoped vet and a CLI build pass. The generated CLI reference changes exactly
the new Try row and the corrected Grade billing description. Normal commit,
full integration and installation are separate pending gates. The coordinator
approved source-only mail-patch delivery for host normal commit and native
acceptance, matching the waitany recovery route.
