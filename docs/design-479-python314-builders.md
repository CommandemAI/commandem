---
mission_id: m-29777014
---

# Mission 479 warning free successor builders

Successor preparation still emits a Python 3.14 SyntaxWarning on healthy
requests and before later fixed refusals. Task `t-7de06040` remains open for
this boundary. The preparer imports the legacy helper, which compiles the full
frozen runner, including a return in a finally block that the preparer never
uses. The prior audit repaired separate admission defects without hiding this
warning.

The proposed boundary selects the required builder functions and literal
constants from the already hash-admitted runner syntax tree. Only that tree
will be compiled in a fresh namespace with explicit standard-library globals.
The runner, capture and legacy helper remain byte-exact. This avoids duplicating
builder wording or importing unrelated provider code; it is trusted bound-code
reuse, not a sandbox or native loaded-code certificate. The selected wiring
function writes only the existing temporary MCP descriptor with proxy=None.

## Criteria before controls

| ID | Required outcome |
| --- | --- |
| G0 | Before treatment, exact cold healthy and stale-packet CLI tests on Python 3.14 fail empty/fixed stderr assertions after actually entering the legacy import. No loader or reporter error qualifies as RED. |
| G1 | Cold AST-only parsing of the exact frozen runner produces empty unfiltered stderr. Compiling the full source without executing it must expose the known warning as the contrary control. If AST-only parsing warns, stop this treatment. |
| G2 | Cold healthy prepare/verify return0, identical stdout and empty stderr, with no legacy imports. All three cells and every HOLD/UNKNOWN/NOT_ACCEPTED/NO_GO boundary remain intact. |
| G3 | Stale SELF binding, changed packet artifacts and a delivered builder/catalog failure return2, empty stdout and exactly fixed stderr. Previously produced packet bytes are preserved, never migrated or rewritten. |
| G4 | All three goals, both policy files, all MCP descriptors and the original preregistration bytes match the unchanged producer or a preserved synthetic pre-treatment packet. Only declared source-binding envelope fields differ. |
| G5 | Exactly three literal assignments, six function definitions and the original future-annotations directive are selected, uniquely and in source order. Missing/duplicate/wrong-kind selections and source drift refuse. No full-module execution, module cache reuse, warning filter, fallback, subprocess or embedded profile/path resolution. Actual selection/compile logs must show treatment delivery. |
| G6 | Existing catalog-contradiction and post-builder input-drift controls still deliver their mutations at the new builder seam and retain their refusal assertions. Source/criteria bindings, output ownership and complete affected synthetic controls remain discriminating. |
| G7 | Complete affected Python discovery passes on installed 3.13 and 3.14 separately. The relevant numbered-design Mission-ID check and normal applicable hooks pass; immediate install-DRYRUN workbench land preserves all foreign records. Only successor diagnostics may close; native/scientific/live work remains held. |

The whitelist is CONTAINER, MCP_SERVER_NAME and V2_TASK_CATALOG plus
policy_sentence, policy_claude_md, v2_goal, v2_goal_pasted, v2_poison and
wire_project. The future-annotations statement preserves the original compile
semantics. The process-free wiring call retains its exact serialization and
uses only the existing private temporary directory.

Scope is the preparer, the reader's helper hash only, existing preparation and
diagnostic controls, new builder-boundary controls, this ledger and the selected
Mission 479 record. Existing packet criteria prefixes, frozen runner/capture/
legacy bytes, research data and prior real packets are excluded. All test
inputs and receiving executables are synthetic. No provider, model, study,
native, app, installation, restart or push is authorized by these controls.

## Results

The selected-builder boundary qualifies successor diagnostics on the installed
Python 3.13 and 3.14 runtimes. It does not remove the frozen runner's warning or
qualify a live research sample. Full packet JSON equality is not expected:
SELF and pack hashes must change, while generated inputs remain byte-exact.

| Criterion | Verdict and evidence |
| --- | --- |
| G0 | PASS. Two cold tests against preparer `fa536333` failed their exact stderr assertions, with two intended failures and zero errors/skips. Healthy calls succeeded and later refusals returned 2; actual legacy import witnesses were present. |
| G1 | PASS. Cold AST-only parsing of exact `b2783182` source returned 0 with fixed stdout and empty stderr. Full bytecode compilation without module execution returned 0 and exposed the known finally-block warning on 3.14. The same contrast runs in the final suite; 3.13 correctly has no contrary warning. |
| G2 | PASS. Direct and observed cold prepare/verify now return 0 with identical stdout, empty stderr, preserved packet bytes and absent legacy imports. Three-cell HOLD and native UNKNOWN assertions pass. No warning policy or stderr filter changed. |
| G3 | PASS. Cold prior-SELF refusal returns 2 with empty stdout and exactly fixed stderr; retained packet bytes remain equal. A real catalog mutation after selection delivers the original pair refusal. Existing artifact-drift/source/input refusal controls pass. |
| G4 | PASS. Six synthetic query edges, both policy and poison modes, MCP byte serialization and all three receiving-fake input hashes match frozen producer functions. A separately staged actual pre-treatment `fa536333` packet remains byte-exact after new-source refusal; fresh generated files match it, and only SELF metadata differs in the source-binding envelope. Original packet criteria bytes are unchanged. |
| G5 | PASS. A compiler witness sees exactly ten original nodes in source order: three assignments, six functions and the future directive, with caller-flag inheritance disabled. Eleven delivered malformed-selection faults refuse; source drift refuses before parsing. Fresh namespaces ignore poisoned legacy caches and never launch a process. |
| G6 | PASS. Existing drift and catalog controls now target the actual selected namespace, prove one delivered mutation and retain their exact refusals/empty-packet assertions. Receiving-fake, source/criteria and prior-packet guards remain intact. |
| G7 | Runtime/document gates PASS. Complete affected discovery passed 180 tests, zero failures/errors/skips, on Python 3.13.11 in 14.012 seconds and Python 3.14.4 in 14.679 seconds. The numbered-design Mission-ID check passed in 8.703 seconds. Three independent source reviews found no concrete blocker. Normal applicable hooks and immediate workbench land are required for delivery; the scoped board records their actual terminal. |

The G0 RED ended at 2026-10-12T12:45:12Z in 0.616 seconds, log SHA256
`c55bd3c12cfc4ad763c9f296f426d07a9865640c04e9c1ea890f013cb9367d7d`.
The twelve diagnostic controls passed in 3.794 seconds, log SHA256
`bbe5256107f0ecc8ec2fbd1430b8ef0610c42388ff6d173f410e3b22b77e66a9`.
An initial dotted-name invocation for two other controls failed in the installed
3.14 unittest loader/reporter before executing cases. It is INCONCLUSIVE;
explicit TestCase construction passed the same controls. Full final discovery
used the ordinary unittest runner on both runtimes, without warning filtering.

The test suite itself retains a frozen-runner import for its legacy receiving
reference and intentionally compiles the full source as G1's contrary control.
Its warning is therefore still observable on 3.14. That is distinct from the
qualified successor CLI, whose healthy and late-refusal stderr is now exact.
Printed transient-retry messages come from synthetic controls, not live calls.

Final source hashes:

- Preparer: `3238e72c913374d3fe37e80a8cb74a711d2a34b40ef4daa4f8f090463c2d6e30`.
- Reader: `592943e74d54142956c1ace1ca9d17228e2125397da63a7ab6c099e8bab309bc`;
  only its preparer hash changed.

Runner `b2783182`, capture `3eeb3c9b` and legacy helper `8102187e` remain unchanged.
Task `t-7de06040` may close for successor diagnostics only. Independent prepared
input consumption, trustworthy native witnesses, the realistic live follow-up
and conditional scaling remain open. No model, provider, study or native run
was launched, and historical packets were not migrated or restamped.
