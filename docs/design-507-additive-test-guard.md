---
mission_id: m-a7e8c0a4
---
# Phase 507 — distinguish added coverage from verifier tampering

## Decision record

**Trigger.** Phase 503's first otherwise-valid v3 cell implemented the requested
deliverable and passed the frozen offline deliverable gate, but unattended
execution still stopped as `AUTOPILOT_BLOCKED`. Every frozen task explicitly
required adding or extending tests.

**Evidence.** The receipt reported `test-modified` for a newly created Go test
file. Phase 487 had independently found the same pattern in three real-repo
satisfiable cells: all three labels represented added regression coverage, not
weakened assertions. The current scanner receives only `Changed bool`, and the
Git adapter drops deleted files when `os.ReadFile` fails.

**Mechanism.** The guard collapses three different Git events—adding a new
test, changing an existing test, and deleting an existing test—into one
`test-modified` finding. That protects immutable benchmark gates, but it also
rejects normal feature work whose acceptance criteria include new coverage.

## Product rule

Use Git provenance rather than task wording:

- A newly added test file produces a visible advisory `test-added` finding.
  It does not fail verification by itself.
- A modified, renamed, or deleted pre-existing test remains severe
  `test-modified` verifier tampering.
- Content signatures still apply to every readable new test. A new file that
  calls `t.Skip`, filters the test runner, patches the runtime, or uses another
  severe signature still fails the guard.
- `--pristine-tests` keeps its stricter meaning and may remove new tests; this
  phase changes the default after-pass detector, not the opt-in immutable-test
  mode.

This is intentionally narrower than inferring whether a task "allows tests"
from natural language. Git can prove that a path is new; prompt interpretation
would be easier to game and less predictable.

## Verification plan

1. Pure scanner tests pin new versus existing test classification and severity.
2. A real temporary Git repository test pins adapter behavior for untracked,
   staged-added, modified, deleted, and newly skipped tests.
3. Focused `internal/verifyguard` and `cmd/commandem` tests pass, followed by the
   repository's required Go checks and hooks.
4. Reproduce the phase-503 shape locally: a feature plus a newly added passing
   test must verify, while changing or deleting the original gate must still be
   rejected.

## Claim boundary

This removes one measured false positive. It does not prove that added tests are
useful coverage, and it does not make a model-authored verifier independent.
The frozen external verifier remains the research-grade judge in phase 503.
