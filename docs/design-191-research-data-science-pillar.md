---
mission_id: m-c5a6035c
---
# Phase 191 design: research and data-science pillar

Status: Complete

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
- [x] Retain project-qualified run/unit/pair/model/source cells beside hashed sources.

### 2. Reproducibility enforcement

Use the existing fleet health and hook-distribution paths to detect or gate:

- an unrecorded random seed;
- an unpinned environment or missing lock file;
- a missing dataset datasheet;
- a result without a one-command regeneration path; and
- accidental PII or secret leakage in research artifacts.

Each check needs a documented opt-out for projects where it does not apply and
must explain the evidence that caused a failure.

Implemented health slice (2026-09-26): each declared experiment now receives a
read-only six-part reproducibility report in `commandem health`, the Experiments
index JSON, and fleet JSON. It distinguishes a recorded seed (including zero),
hashed declared environment files, a hashed datasheet, a one-command
regeneration path, a frozen current protocol hash, and a bounded local scan of
results/additional artifacts for credentials and personal data. Failures name
their cause; findings disclose path/line/category/kind without the matched
value. Every rule accepts only a non-empty, surfaced opt-out reason.

- [x] Detect an unrecorded seed without treating seed zero as absent.
- [x] Require and hash declared environment pins.
- [x] Require and hash a dataset datasheet or a reasoned no-dataset opt-out.
- [x] Require a one-command regeneration path without executing it during health.
- [x] Detect protocol drift and unfrozen protocol sources.
- [x] Scan research artifacts for credential/PII findings with bounded, content-free evidence.
- [x] Surface reasoned opt-outs as visible skips.

### 3. Research recipes

Resolved outside this Mission before the inference rungs landed: the existing
recipe system already ships the built-in `research-repro` blueprint plus the
community `research-pipeline`, `research-ml`, and `research-paper` blueprints.
The roadmap explicitly scoped recipe expansion out of this pillar under the
route-never-rebuild rule. A future meta-analysis blueprint needs demonstrated
demand and its own Mission; duplicating the shipped recipe family here would
not improve cross-project inference.

## Verification

- A fixture fleet demonstrates compatible results being combined and
  incompatible results being refused.
- Paired and unpaired reports state their unit of analysis, exclusions,
  interval, and power limitation.
- Each reproducibility rule is observed red against a failing fixture and green
  after correction.
- A full result can be traced back to the source file hash and producing run.

## Decisions

- Automatic harvesting uses the additive experiment declaration and registered
  project manifests; Git common-directory identity prevents worktree inflation.
- Binary paired/unpaired inference is the shipped statistical boundary. A
  continuous endpoint is separate work after a concrete study requires it.
- Evidence thresholds remain study-declared because one global minimum would
  misrepresent different designs; Commandem labels underpowered paired results.
- Reproducibility checks begin as health findings and machine-readable gates.
  They do not install commit hooks or execute regeneration commands.

## Related fixed artifacts

The completed pilot and preregistered tool-loop study remain separate records:
`docs/research-pilot-status.md` and `docs/tool-loop-arm-design.md`. Their frozen
protocols and results should not be silently rewritten as this product design
evolves.

## Closure

Mission 191 is complete at its stated product boundary: binary cross-project
collection and inference, exact provenance, worktree-safe repository identity,
and reproducibility health are shipped and locally verified. Continuous
endpoints, commit-hook enforcement, or a new meta-analysis recipe require a
concrete study and separate Mission; leaving them outside this boundary avoids
claiming statistical methods before a product need defines their contract.
