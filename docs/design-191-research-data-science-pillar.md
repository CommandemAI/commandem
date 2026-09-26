---
mission_id: m-c5a6035c
---
# Phase 191 design: research and data-science pillar

Status: In progress

## Product boundary

Commandem coordinates research work across runs, seeds, models, and repositories.
It should make experimental evidence harder to lose or overstate. It must not
grow into a statistics package or replace domain-specific analysis tools.

## Current foundation

`commandem experiment` already ingests declared binary observations, validates
study/arm/metric identity, rejects duplicate samples and symlink escapes,
retains infrastructure failures and source hashes, and reports Wilson intervals.
Declarations can opt into paired analysis with exactly two arms and auditable
pair IDs; the report then computes paired counts, exact two-sided McNemar
results, incomplete-pair exclusions, and an explicit evidence verdict.

## Remaining rungs

### 1. Cross-run experiment collection

- Declare result producers or result files in project manifests.
- Harvest compatible observations across runs, seeds, models, and repositories.
- Preserve provenance, resolved model, exclusions, and infrastructure failures.
- Refuse to pool incompatible metrics or experimental units.
- Surface descriptive, underpowered, and inferential results distinctly.

This is the principal product claim: Commandem adds the plural, cross-project
axis that an agent operating in one repository cannot supply by itself.

Implemented fleet slice (2026-09-26): `commandem experiment --fleet` discovers
registered project manifests and pools a same-name binary suite only when its
metric, ordered arms, pairing, experimental-unit kind, hypothesis, threshold,
and stopping rule match. It namespaces local run/unit/pair IDs by project,
retains each source's project/path/hash and every infrastructure failure, and
refuses the entire group with an explicit conflict when contracts differ.
Pending declarations remain visible without pretending they contain evidence.
Linked Git worktrees are reported as aliases of one repository and never
inflate the sample by repeating its result files.
The implementation reuses the existing paired/unpaired inference path so fleet
reports retain its exclusions, intervals, and limitations.

- [x] Discover declared binary suites across registered repositories.
- [x] Preserve project provenance and exact source hashes.
- [x] Prevent local identity collisions from inflating or pairing samples.
- [x] Refuse incompatible metrics, units, pairing, hypotheses, thresholds, or stopping rules.
- [ ] Add an explicit producing-run reference beyond the current declared run ID.

### 2. Reproducibility enforcement

Use the existing fleet health and hook-distribution paths to detect or gate:

- an unrecorded random seed;
- an unpinned environment or missing lock file;
- a missing dataset datasheet;
- a result without a one-command regeneration path; and
- accidental PII or secret leakage in research artifacts.

Each check needs a documented opt-out for projects where it does not apply and
must explain the evidence that caused a failure.

### 3. Research recipes

Add lightweight research-pipeline, research-ML, paper-reproduction, and
meta-analysis recipes only after the first two rungs are useful. Recipes are
convenience and should not be presented as the differentiating capability.

## Verification

- A fixture fleet demonstrates compatible results being combined and
  incompatible results being refused.
- Paired and unpaired reports state their unit of analysis, exclusions,
  interval, and power limitation.
- Each reproducibility rule is observed red against a failing fixture and green
  after correction.
- A full result can be traced back to the source file hash and producing run.

## Open decisions

- Manifest schema for automatic harvesting.
- First continuous metric family beyond the binary endpoint.
- Minimum evidence threshold for fleet-wide research claims.
- Which reproducibility checks begin as health notices and which may become
  commit gates.

## Related fixed artifacts

The completed pilot and preregistered tool-loop study remain separate records:
`docs/research-pilot-status.md` and `docs/tool-loop-arm-design.md`. Their frozen
protocols and results should not be silently rewritten as this product design
evolves.
