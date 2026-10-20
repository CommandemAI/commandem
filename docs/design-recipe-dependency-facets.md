---
mission_id: m-ef24fde3
task_id: t-115171f0
---

# Preserve recipe dependency declarations as data

## Trigger and bounded scope

The owner-approved recipe-facets Mission asks recipes to declare optional
`mcp_servers` and `globs`. The coordinator approved this first child on
2026-10-20: parsing and portable round trips only. Existing recipe TOML/YAML
facets and PRF bundles have neither field. This is a missing additive feature,
not a reproduced provider, attachment or ranking failure.

This child owns recipe parsing, the portable record and canonical Markdown
writer, new focused tests and its selected roadmap task. MCP configuration,
server discovery, preset validation, glob evaluation, `suggest` ranking,
`recipe run` warnings, gallery generation, build scripts and provider execution
remain outside the child. The broader Mission stays open.

## Criteria written before execution

1. Actual existing `ParseMarkdown` accepts ordered string-array declarations in
   TOML and YAML, preserving all existing metadata and exact normalized body.
2. A declaration with only either new facet still produces canonical TOML;
   quotes, backslashes and pattern text survive a Markdown round trip.
3. Current and legacy PRF bundles preserve both facets through `ParseBundle`,
   `ToRecipe`, `ToMarkdown`, `ParseFile` and `NewBundle`. Additive fields do not
   change the schema version or trust the wire's category/builtin provenance.
4. Existing version hashing and installation include facet-only changes:
   identical reinstall is a no-op, changed content under the same version is
   refused, and the stored snapshot retains the original declaration.
5. Body-only, known-field-only and empty-array recipes keep their established
   body/wire contract. Unknown future fields remain ignored.
6. Wrong new field shapes follow existing malformed-header behavior: strip the
   whole header, expose no partial facets and preserve the body/description.
   Wrong JSON facet types refuse the portable bundle.
7. Baseline tests use only existing APIs and JSON projections, so the intended
   RED is semantic data loss/immutability/shape behavior, never missing-symbol
   compilation. Setup, parse-delivery or compiler failures are INVALID.

All criteria precede the focused baseline. Its source, exact selection,
environment and results will be retained privately under
`/private/var/tmp/cm-recipe-facets-20261020`. No production treatment or verdict
is claimed at this point.

## Qualification boundary

The isolated tests use synthetic strings and private recipe storage only.
String arrays remain declarations; parsing them does not authorize any tool,
interpret a pattern, validate a real preset or certify a runtime dependency.
The existing recipe parser normalizes trailing body newlines, so byte equality
means that existing canonical normalization, not a new arbitrary raw-byte
preservation guarantee. No provider, network, native build, full suite,
installation or live project recipe action is authorized by this record.


## Actual baseline and minimal treatment proposal

On unchanged product source `b6a2db01`, the frozen seven-top-level-method
selection compiled and returned naturally with exit 1 in 35.879 seconds. All
24 observed identities terminated: four healthy PASS and twenty intended FAIL
(parent identities included), no skips or INVALID output. Existing metadata
and exact normalized body checks preceded the new-facet assertions. The
missing fields lost TOML/YAML and bundle declarations, emitted no facets-only
header, ignored malformed new-field shapes, and let a facet-only same-version
change remain an idempotent reinstall. Raw SHA256:
`3b07cd9b79ef7ae5bcef17bc36493be4889e82e3dea8012b6a7aab19e39bb55d`.
The test leader was naturally joined and its process group was absent. This
does not establish continuous or escaped-descendant tracking.

After that actual RED was graded, the minimal proposal adds two optional
string-array fields to the recipe/frontmatter and portable record. The
existing typed TOML/YAML decoders retain their malformed-header policy. The
canonical writer quotes array values using the existing quoting convention.
`version.go` is unchanged: its existing hash and snapshot paths consume that
canonical Markdown, so no independent version-storage mechanism is introduced.
The same test/assertion bytes are retained for matching; no matching verdict
is claimed until the next authorized run closes.

New child `t-115171f0` tracks only these parsing and round-trip guarantees. The
parent Mission is now to reflect the coordinator-approved assignment, with the
forced status note expressly recording no owner design approval. Runtime
warning/ranking/attachment behavior remains deferred.


## Matching verdict

The unchanged 24 test identities returned naturally with exit 0 in 1.967
seconds: all 24 PASS, zero failure, skip or INVALID output. The four original
healthy identities stayed passing; all twenty prior failing identities changed
to PASS with identical test bytes. Raw SHA256:
`927a0f5276680b8403de7f7572fc8c97a2951246f9a8f52db3d9ad2e27e3d25f`.
The exact source set was unchanged during execution, stderr was empty and the
owned child was joined with its process group absent. This establishes the
bounded criteria above, not general runtime attachment or glob matching.

Matching success alone is not integration or delivery clearance. Subsequent
package checks are recorded below; the normal commit hook remains a separate
receipt, followed by coordinator integration.


## Affected checks and final bounded verdict

The complete recipe package passed normally in 2.102 seconds and under the race
detector in 23.087 seconds. Both runs contain the same 57 distinct test
identities: the 24 unchanged matching identities plus 33 existing identities,
all PASS with zero failure or skip. Counts include parent/subtest identities,
not independent experiments. Scoped `go vet ./internal/recipe` passed in
6.412 seconds; a private `cmd/commandem` build passed in 68.939 seconds. No
compiled binary was installed or copied to the primary checkout.

Every phase ended naturally, its child was waited, its process group was absent
and its pinned source set stayed exact. Stderr was empty. These observations
do not establish arbitrary escaped-descendant tracking or a whole-machine
quiet state. The new test file is byte-identical to baseline; `version.go` and
module files are unchanged. The original failed baseline remains retained.

| Criterion | Bounded verdict |
| --- | --- |
| C1 parsing | PASS: both typed TOML/YAML arrays and all existing metadata/body checks pass. |
| C2 canonical emission | PASS: either facet alone is emitted and quoted values survive round trips. |
| C3 interchange | PASS: current and legacy bundle formats retain declarations, schema 1 and local provenance/category rules. |
| C4 immutable versions | PASS: the existing hash changes for a facet-only edit; same-version modification refuses and an identical reinstall stays a no-op. |
| C5 compatibility | PASS: body-only, known-only, empty and future-field controls plus the 33 prior package identities pass. |
| C6 malformed shapes | PASS: recognized malformed header types expose no partial metadata; wrong JSON facet shapes refuse. |
| C7 discrimination | PASS: the existing-API baseline compiled and reached semantic assertions, then the same 24 identities passed after the two-file production change. |

Raw/result/source receipts are under `affected-r1/` in the private packet. The
normal source commit and its hook verdict are recorded separately in READY;
coordinator full acceptance/integration and any delivery remain separate.
Only new task `t-115171f0` is complete at this source qualification boundary;
parent `m-ef24fde3` remains `now`. No preset existence, glob interpretation,
missing-dependency warning, suggestion ranking, auto-attachment, provider,
network, native build, full suite or runtime dependency guarantee is claimed.
