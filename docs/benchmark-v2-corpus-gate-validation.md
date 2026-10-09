---
mission_id: m-f3c6fdad
---

# Mission 160: offline corpus admission gate

## Preregistered validation (2026-10-09, before controls or dry-run)

Trigger: Lane B was assigned Task 5's validation-only continuation. The
[decision protocol](benchmark-v2-design.md#task-5-decision-protocol-2026-10-03-design-only)
requires admission, independent calibration, held-out design and allocation
review before comparative generation. A completed pilot is not that evidence.
The v2 report's `informative: true` at 1/5 cannot admit a corpus study; the
incomplete v1 must not be pooled with amended v2.

Instrument: an offline, standard-library-only metadata validator. It reads
explicit local files; it has no provider, retrieval, training, model-launch or
installation path. Published output contains hashes, counts and criterion
verdicts, not source text. Passing synthetic metadata is **structural eligibility
only**: the machine cannot attest reviewers, legal permissions, scientific
adequacy or owner approval. `launch_authorized` is always false.

### Criteria and discriminating controls

| Criterion | Required observation before acceptance of this instrument |
|---|---|
| Source admission | Synthetic pinned source/transform dossiers with four separate permission decisions and digest-bound review references pass. Unknown injection permission, stale review, mutable revision, changed artifact or duplicate identity fails. |
| Independent calibration | Exactly 40 unique valid fresh WITHOUT outcomes per nominated task, fixed allocation and bound model/task/checker/protocol; computed Wilson 95% interval wholly in [0.25,0.75]. Healthy 20/40 passes; n=5, floor/ceiling, reused observations or model drift fails. |
| Held-out integrity | Development, screening, baseline and confirmatory groups are disjoint; task/fixture/template identity and frozen hashes are recorded. Renaming a leaked group does not admit it. |
| Analysis and power | Exact McNemar/Holm, family alpha .05, power at least .8, declared positive meaningful effect and all declared comparisons represented; a hash-bound power/control report covers every declared discordance assumption. Insufficient power, missing comparison or failed negative control fails. This checks a recorded calculation, not its mathematical correctness. |
| Delivery/accounting | Hash-bound protocol requires paired settings/seeds, counterbalanced arms, request-boundary treatment evidence, whole-pair invalidation, fixed stopping/retry/missingness rules and adverse-result reporting. Missing decision/reference fails. No output-shape inference of treatment. |
| Evidence bindings | Every declared file is ordinary, bounded, explicitly relative, hash/size matched and stable across its read; all required references resolve. Unknown fields/types, duplicate JSON keys and non-finite numbers fail. |
| Actual saved evidence | Hash-bind each committed calibration report and parse all eleven task rows. V1 and v2 separately return NO-GO. V2's 1/5-to-3/5 and adverse 5/5-to-4/5 remain unmodified. Report-derived counts are not a new raw-journal audit. |
| Authority boundary | Every control and actual dry-run has zero provider calls and `launch_authorized:false`. No corpus acquisition, full study or owner approval is inferred. |

Controls run through the same CLI and save delivered input hash, exit code,
stdout/stderr hashes and every criterion verdict. A positive fixture must return
`STRUCTURALLY_ELIGIBLE_ONLY`/exit 0; well-formed admission-negative fixtures must
return `NO-GO`/exit 1, not an unexplained printed label. Malformed inputs or stale
artifact bindings return `INVALID`/exit 2 without echoing their contents. This
distinction is frozen before controls; a guard refusal is not a behavior score. Criteria are
written before any controls; unexpected results stop the validation.

The actual dry-run uses the two committed reports, not manufactured raw trials.
The named private calibration namespaces were not found in the bounded local
lookup. No broader account/transcript scan or reconstruction of missing journals
is authorized. Preserve historical report hashes and distinguish unavailable
underlying journals from report metadata. No new benchmark runs are permitted.

## Implementation boundary

`scripts/studies/comparative_corpus_gate.py` is a standalone offline gate, not
an integrated `measure --corpus` entry point. Its candidate schema records
content-free dossiers, per-task baseline trial identities, explicit split groups,
artifact bindings and reviewed analysis controls. References certify only the
bytes supplied locally; a self-asserted review or power report cannot become a
legal/scientific certificate. Real dossiers, independent baseline data, actual
held-out protocol, verified allocation and the runtime pre-spend enforcement
boundary remain required. Original Task 5 and Stage 2 remain open/blocked.

No source fetch, calibration rescore, pooled v1/v2 rates, model/server call,
corpus loader, live treatment, app action or installed binary change is part of
this unit. Any future full study needs a criterion-by-criterion validated sample
and explicit owner approval of the exact allocation and resource limits.

## Observed results

Six Python tests and **22 real-CLI controls passed**. The single positive fixture
is synthetic 20/40 baseline metadata with synthetic review/power attestations;
it returns structural eligibility only. Nineteen well-formed negative cases
return NO-GO, and two malformed/stale-binding cases return INVALID. Counts,
delivered input hashes, exact stdout/stderr and external exit codes are retained.
Checks include n=5, floor/ceiling, incomplete/duplicate/reused baseline,
late nomination, model/checker drift, boolean allocation, unresolved injection,
stale dossier, mutable revision, duplicate source ID, renamed fixture leakage,
omitted comparison, weak power, a failed red control and missing delivery policy.
Stable-file tests also refuse final/intermediate symlinks, traversal, duplicate
JSON members, non-finite values, non-regular FIFO input and output overwrite.
The nonblocking regular-file open was hardened after source review; initial
passing outputs remain retained, and final tests/controls/dry-run independently
pass with the same control/verdict hashes. No prior negative was erased.

Both actual committed reports are **NO-GO**, exit 1 as preregistered:

| Actual criterion | V1 report | V2 report |
|---|---|---|
| Report byte/hash binding + all 11 task rows | PASS | PASS |
| Independent 40-outcome baseline | FAIL: 6 observed tasks at n=5; 5 without observations | FAIL: 11 screening tasks at n=5 |
| Source/permission dossier | UNKNOWN, not supplied | UNKNOWN, not supplied |
| Held-out integrity | UNKNOWN, not supplied | UNKNOWN, not supplied |
| Powered analysis, controls and delivery policy | UNKNOWN, not supplied | UNKNOWN, not supplied |
| Current underlying raw-journal audit | UNKNOWN, unavailable to this bounded lookup | UNKNOWN, unavailable to this bounded lookup |

Report-derived accounting preserves v1's 60 outcomes/30 pairs/1 refused/49
unattempted and v2's 110 outcomes/55 pairs. V2 hard secrets remains 1/5 versus
3/5; the adverse three-turn row remains 5/5 versus 4/5. No pooling or rescoring.
Wilson uses the same z constant/formula as `internal/ctxeval/stats.go`; synthetic
20/40 gives approximately [.352,.648], while the reported 1/5 gives [.036,.624].
This does not retroactively change the pilot's screening classification.

Preregistration snapshot SHA-256:
`eaa10cc287ff125d49b4db9bbf769ac618dd68fcc87ae2cc9e2a13888c98e150`.
Final controls SHA-256:
`988384824b1fbca4063006d3b7b0215213546f86e48b4f6a6b64f48ead017b60`.
Actual report verdict SHA-256:
`a63eeacbfd23ced0fa578adb297ea04cfcf95f33f0fd247ac0b9bc0e3b09f353`.
The pinned v1 report SHA-256 is
`300332cea427008d360cd86dac5847c180ed080f07a0a1f6c9102ad71abddd67`;
v2 is `bb5d779b8554badca7ec282ee8e0d952740c65c4ba56a8d6890e6a76bc69e9ca`.
Both source reports are unchanged after the actual run. Private metadata outputs
are 0600 under a 0700 validation root; no message bodies or personal paths are
published. Actual provider calls: **zero**.

Reproduce without model calls:

```sh
python3 -I -S scripts/studies/test_comparative_corpus_gate.py -v
# OUTPUT_ROOT must be a fresh ordinary 0700 directory; files are exclusive 0600.
python3 -I -S scripts/studies/comparative_corpus_gate.py \
  --saved-calibration-reports --evidence-root . --output-root "$OUTPUT_ROOT"
# Expected exit 1: NO-GO, not a broken pipeline.
```

Complete uncached `go test -count=1 -p 2 ./cmd/commandem ./test/e2e` passed;
no name filter or provider run. Normal secrets/roadmap/workbench hooks are
required before landing; Go/Swift source hooks are inapplicable to this
Python/docs-only unit. The bounded instrument task can close; original Task 5,
runtime pre-spend enforcement and real corpus admission remain open. The next
study may not begin merely because these offline controls pass.
