---
mission_id: m-bf5eb082
---

# Operator guide for unused destination configuration removal

## Trigger, evidence and mechanism

Accepted Go source `881843f0` supplies standalone, digest-reviewed removal of
unused saved collaboration configuration. The current collaboration guide
documents create-only setup and the reference documents captured inspection;
neither tells an operator how to remove an unused setup safely. The missing
operator boundary is not permission to delete destination content or history.

The actual request carries schema 1, exact `binding_id` and the stored
`contract_digest`. Preview returns `binding_removal_plan`; apply accepts that
extracted plan and its `digest`, not the response wrapper, contract proof or
`state_digest`. A fresh locked reread must match the complete review, including
the exact operations-file bytes. Apply returns `binding_removal` with
`binding_id`, `review_digest` and `removed`. Accepted source is not evidence
that the installed CLI or desktop/mobile builds contain this workflow.

## Ownership and criteria, written before content edits

The durable `codex-615-handbook-refresh` workbench was clean at `9b0cb73e`.
The actual registered workbench listing and exact-five-file status audit across
all worktrees completed before edits; no dirty overlap was found. Retained
worktrees are left intact. Canonical `CLAUDE.md` remains unchanged.

The approved partition is exactly:

- `gallery/guide-collaboration.html`: one new removal section and its TOC link.
- `gallery/reference-collaboration.html`: one new removal section and TOC link.
- `gallery/docs-review.json`: only those two manually reviewed HTML SHA cells.
- New `scripts/test_615_destination_removal_guide.py`.
- This design.

Acceptance criteria:

- Read actual accepted request/plan/result declarations, CLI flag boundary,
  typed envelope and authenticated fixture-backed Go tests before writing
  examples. Preserve schema/action/proof names and exact captured identities.
- Build requests from exactly one captured catalog binding and its validated
  stored proof. Unknown/duplicate/missing proof must stop extraction, not pick
  the first similar entry or manufacture a digest. Keep review files private.
- Independent root review identified a privacy hypothesis in the first catalog
  sample: `umask 077` affects creation, not an existing 0644 file, and fixed
  names can overwrite a previous review. Before correction, reproduce this
  using the actual sample in an isolated temporary fixture with a harmless
  shell function replacing Commandem (never the real CLI). A passing context
  must preserve existing files, create a unique 0700 review directory and new
  0600 catalog, and never capture if `mktemp` or `cd` fails. Keep all later
  snippets in that private context; retention is explicit, not automatic cleanup.
- Separate catalog/request/preview capture and allowed-plan extraction from a
  later explicit human decision to apply. Show stdin redirection alternatives,
  exact plan-digest extraction and exact matching result checks. Do not run
  any real CLI operation or automatically apply a destructive sample here.
- Describe removal of configuration and a pristine empty checkpoint only.
  Native content, destination files, provider objects, credentials, history,
  unrelated saved records are not removed; saved comment-default preferences
  are not rewritten (a default pointing at the removed binding needs review).
  Preview reads the retained operations file locally for validation/proof;
  bodies never enter its output and no destination/provider is opened.
- Preserve all nine used-state refusals, including terminal history; a touched
  blank checkpoint is not proof of nonuse. Every operations-file change
  invalidates approval. Corrupt/unsupported/ambiguous state and replay refuse.
  An unconfirmed or mismatched result is not a successful removal; do not reuse
  the old approval or clear retained records to force success.
- Add readable section-local `881843f0` source qualification. Do not alter the
  baseline `11249a60`, source/date/release metadata, coverage/export contracts,
  existing sections or global freshness pins. Desktop instructions are absent
  until separately accepted source; installed/provider certification is absent.
- Run the actual source/prose guard before content edits, expecting existing
  pages to fail. Real obsolete/wrong-envelope/proof/receipt controls must be
  rejected. Run the actual jq snippets on temporary, explicitly synthetic
  wire-shaped fixtures, never real saved state or a provider. Match structure
  to accepted declarations and existing real CLI tests; synthetic jq success
  does not substitute for Go execution certification.
- Run focused documentation tests, actual reference/site functions, direct
  static gallery build and rendered scope/anchor checks. Preserve exact prior
  page bytes after removing the two new sections/TOC links. The inherited
  fifteen whole-handbook freshness failures remain explicit; no broad source
  pin restamp is permitted.

## Claim boundary

This is an operator documentation unit, not a new removal implementation,
used-binding recovery workflow or desktop/mobile acceptance. No Go/native full
gate, real operations-store mutation, account/provider action, installation,
deployment, publish/push or Mission record edit is authorized in this lane.
Source controls inspect checked-in declarations and tests. Commit/land require
the parent's independent frozen review and fresh normal-hook grant.

Root desktop captures and mobile-source review take priority when ready.

## Observations and criterion verdicts

The initial two-test sample ran before page edits. The actual accepted-source
contract and existing real CLI controls passed; the actual operator-page check
failed (two missing sections, two missing TOC links and missing operator samples).
That was 2 tests / 1 failure in 0.085 seconds. The first corrected 14-test module
passed in 12.868 seconds. Two additional stdin-wrapper and receipt-role controls
plus a behavioral sample guard strengthen the final 16-test module. Its final
focused rerun passed 16/0 in 4.315 seconds.

The controls read actual Go request/plan/result JSON tags, current validated
surface proof and CLI dispatch/response declarations. The authentic checked-in
real-binary test uses stdin for both preview and apply, checks exact result
identity/digest and preserves destination files/refused state/replay artifacts.
A separate byte comparison found all five proof sources in this test identical
to accepted `881843f0`. No Go or CLI execution is added to the documentation lane.

Actual documented jq filters run against explicitly synthetic private temporary
JSON. The three SHA-shaped fixture values are deliberately different proof
roles, not copyable operator approvals or valid Go plan certification. The
request filter extracts exactly the three supported fields and refuses missing,
duplicate or fabricated proof. The plan filter rejects a response with the wrong
action, a denied plan and a bare plan masquerading as the preview wrapper.
The approval filter must return only the reviewed plan digest. The result filter
accepts a matching result and rejects wrong schema, ID, review digest and false
removal. Shell syntax checks use `bash -n`, never execution of Commandem.

Authentic obsolete page copies from `9b0cb73e` still pass the unchanged production
reference verifier but fail the new operator guard. Actual copied source tag
mutations fail the declaration guard. Mutating the documented plan envelope,
approval proof role, stdin wrapper or receipt proof role fails the real operator
guard/jq pipeline. In particular, a stored contract proof remains syntactically
SHA-shaped; the behavioral guard, not the format regex, convicts its use as an
approval. No production verifier was weakened.

The combined suite passed **121 tests** in 53.807 seconds:

```sh
PYTHONPATH=scripts python3.11 -m unittest \
  test_615_destination_removal_guide test_615_agents_reference_provenance \
  test_615_reference_coverage_repair test_reference_quality \
  test_reference_inventory test_verify_site test_verify_docs_freshness
```

The direct static build and actual site/anchor verification passed for 39 pages:

```sh
env -u COMMANDEM_RECIPE_REGISTRY -u POLARIS_RECIPE_REGISTRY \
  python3.11 scripts/build-gallery.py
python3.11 scripts/verify-site.py
git diff --check
```

This uses the retained ignored built-in recipe export (29 built-ins, zero
community entries), not a fresh Go export claim. Shared copy/control tests are
included in the suite; code samples retain the shared site script. No Chrome
workload was started during the parent's native performance gate, so new browser
pixel/viewport certification is not claimed.

The actual source/prose/jq, reference and gallery quality functions returned no
errors. Removing exactly each new section and its TOC line reconstructs both
prior pages byte-for-byte. Source and built removal-scope text match exactly.
Recursive manifest comparison finds only the two owned HTML SHA cells changed;
all global metadata, baseline pins and other content hashes remain unchanged.

The actual freshness command still exits 1 with exactly the fifteen inherited
changed-source failures and no new HTML failures. The full list is retained in
the [preceding Agents provenance unit](design-615-agents-reference-provenance.md).
This unit does not turn those baseline failures into successful freshness.

The first review also exposed an additional privacy criterion: an existing
0644 `removal-catalog.json` was overwritten by the actual original catalog
snippet despite `umask 077`. The isolated witness replaced Commandem with a
harmless shell function; no installed CLI or saved store was accessed. The
new current-page criterion failed, while the old-snippet negative control
passed (2 tests / 1 failure in 0.241 seconds). The earlier 16-test pass did not
cover this mechanism and is not a private-context acceptance claim.

The corrected actual snippet creates a fresh `mktemp -d` directory and chains
entry/capture with `&&`. A private-context guard executes that exact sample
with only synthetic output, checks prior file bytes/mode remain unchanged,
requires a 0700 directory and 0600 new catalog, and refuses capture when
directory creation or entry fails. A mutation of the actual entry guard to
`;` must be RED under failed entry. The product prose keeps subsequent
snippets in that context and makes review-file retention explicit without a
cleanup or shell-exit instruction.

The corrected 20-test module passed in 15.244 seconds, including the unchanged
wire/proof controls, old 0644 sample refusal and genuine failed-entry mutant.
The final combined command above passed **125 tests** in 69.773 seconds. The
fresh static build and actual site verification again passed all 39 pages.
Actual reference/quality/removal functions, prior-page reconstruction, built
scope equality and accepted-source byte comparisons again passed. The final
manifest still changes exactly two owned HTML SHA cells; the actual freshness
command remains RED for exactly the same fifteen inherited source failures.

Criteria verdict: supported wire/proof roles, private unique request capture,
separate human approval, configuration/content separation, all used-state and
uncertainty boundaries, source/installed qualification, discriminating controls,
local static verification and exact bounded scope PASS. Whole-handbook freshness,
desktop/mobile removal acceptance, installed CLI and browser pixels remain
outside this claim. Commit/land and Mission recording remain separately granted.
