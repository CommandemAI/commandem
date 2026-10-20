---
mission_id: m-2823edae
task_id: t-b66be680
status: implementing
---

# Frozen Matrix training participation

The approved Mission 592 amendment makes participation an explicit owner choice
for gold sampling, weak mining and feedback. The current offline weak driver
already accepts a frozen `RunSpec.Participation` map, but has no resolver for
copied settings/manifest policy. The existing extraction documentation explicitly
identifies that gap. This bounded child implements only a reproducible offline
configuration snapshot; parent task `t-89d9607d` remains open for live preferences,
manifest/UI wiring and the product reporting surface.

## Criteria before treatment

The current-source test uses the existing `frozenInput`, `inputFixture` and `run`
interfaces. It adds valid JSON through a raw object, requiring no new production
symbol to compile. A legacy snapshot must still export its two existing weak
rows without execution authority. A copied `[matrix] exclude = ["Origin"]`
snapshot must resolve to `Origin=false` and exclude those rows through the real
existing admission/export path. Before treatment the strict decoder is expected
to reject the new optional field. That is a missing-feature negative, not an
ignored-exclusion leak or a compilation failure. Actual results are recorded
only after the frozen baseline runs.

## Bounded contract

`participation_config` is optional in the explicit frozen input. It carries
copied settings TOML and a finite snapshot of project names, tags, group names
and copied per-project manifest TOML. The driver discovers no live settings,
manifests, registry, group state, session archives or provider accounts.

Authority is [the approved amendment, section 5](design-592-amendment-weak-train-gold-grade.md#5-project-participation-preference).
It explicitly says a per-project `participate` value overrides the global
default, privacy classification has no automatic effect, and Cardem cannot be
re-included by any preference. It names global include/exclude lists and their
project/tag/group selectors, but does not specify a collision rule or the
effect of a nonempty include list. The coordinator confirmed those two
resolution details on 2026-10-20, explicitly flagged **OWNER_REVIEW_PENDING**:
nonempty include is an allowlist and global exclusion wins a global collision.
These are new implementation decisions, not inferred historical behavior.

The confirmed bounded resolver contract is:

- With no global include selectors, projects are included by default. Privacy
  classification does not automatically exclude any project.
- A nonempty include list selects exact project names, `tag:` matches and
  `group:` matches. Global excludes win over global includes.
- An explicit per-project `[matrix] participate` overrides global selectors.
- Case-insensitive Cardem exclusion is the final hard floor.

Selectors use copied metadata only. Ambiguous project identities, unsupported
selector forms, selectors that match no project in the snapshot and malformed
Matrix config refuse with fixed diagnostics. Unrelated TOML settings remain
outside this parser's authority. No diagnostic echoes TOML, selector values,
paths or parse-error content. Resolved projects and fixed reason codes are
explicit metadata, not a new content or transcript export.

The resolved map feeds only the existing training `RunSpec.Participation`.
Its exact optional config is bound into the frozen input and a separate config
digest. A conflicting already-frozen participation map refuses instead of being
silently replaced. Sorted decisions make the copied selection explainable.
Identical frozen inputs produce identical exports. No-config inputs retain
their existing shape and selection behavior.

## Qualification and boundaries

After the current-source baseline, matching controls must cover project/tag/group
selection, exclude/include and manifest precedence, Cardem, unchanged default
inclusion, malformed/unknown input, source-canary omission, deterministic output,
changed config binding and unchanged legacy behavior. Actual exported weak rows
must change with a genuine exclusion and return with an explicit allowed override.
The existing held-out, cutoff, identity, feature-hash and qualification guards
remain unchanged. Focused package and race gates are required; no training,
evaluation, promotion, provider call, socket, native run or live corpus scan is
part of this unit. A resolved snapshot is neither configuration authenticity nor
a claim about the owner's current live settings.

Private preregistration and receipts:
`cm-matrix-participation-20261020/CRITERIA.md` and its phase records.

## Observed qualification

The original current-source baseline completed naturally in 58.802 seconds:
the legacy case passed and the valid new-field case plus its parent failed.
The expanded baseline completed naturally in 2.881 seconds with ten test
identities: one legacy pass and nine failures (seven new-field leaves and two
parents). Every failure was the existing fixed strict-decoder refusal, not
evidence that old code admitted an excluded project. Both old-code phases are
retained separately from the new policy's semantic controls.

Independent review then found a defect in this unit's first candidate. Its
Cardem check compared the entire name, while existing core admission checks
the final component after normalizing separators and trailing separators.
A finite real-driver control had three healthy passes and two alias failures
plus their parent (4.173 seconds): the new config map/report incorrectly said
included, while existing core admission correctly excluded the same aliases
and admitted zero of a seeded sampled-gold row. Healthy non-final-component
and similar-name opposites admitted that row. This was a new reporting/map
defect, not a training-admission escape. The new resolver now copies exactly
the existing core normalization; core admission is unchanged.

Exact matching retained the original ten identities plus those six controls:
16 PASS, zero FAIL/SKIP, natural exit 0 in 3.448 seconds. Five separately
preregistered single-omission counterfactuals then produced actual semantic
failures for Cardem, project overrides, global exclusion, allowlisting and the
default inclusion rule. Six targeted leaves and five parent statuses failed
across those five phases; none was a decoder, compilation or fixture failure.
The accepted resolver was restored byte-exact after every counterfactual.
The Cardem and some exclusion counterfactuals demonstrate a wrong config map
even where existing downstream admission still prevents a training row.

The complete two affected packages (the resolver and existing offline weak
driver) then passed the same 62 identities across 14 top-level tests normally
(4.862 seconds) and under race (92.066 seconds), zero failures/skips. All
16 original matching identities remained in both runs. Scoped vet passed
(7.804 seconds); a private offline-driver build passed (3.350 seconds).
Each phase naturally returned, its child was waited, its recorded process
group was absent, no signals were sent, and source pins stayed unchanged.
These are scoped results, not a full repository suite or universal descendant
closure. Normal commit and coordinator integration remain separate receipts.

The derivative runner's informational `SOURCE.json` expected-prose field
initially retained the first baseline's description in later phases. The
phase-specific preregistrations, exact argv, source pins and actual test IDs
were controlling; this label defect is preserved and corrected in a separate
private receipt, without rewriting raw records. Later affected-phase labels
were corrected before execution.

No live settings/UI/manifest write path, general Matrix graph or recall filter,
training, evaluation, promotion, provider call, socket, native run or installation
was added or exercised. Copied config hashes bind local input bytes; they do
not authenticate the source or describe current live settings. Global collision
and allowlist details remain the coordinator's 2026-10-20 implementation decision
flagged **OWNER_REVIEW_PENDING**. This completes the bounded child's scoped
qualification; normal commit and accepted integration are separate receipts.
Parent task `t-89d9607d` and the broader Mission remain open.
