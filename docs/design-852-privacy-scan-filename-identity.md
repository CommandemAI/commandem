---
mission_id: m-9a41596e
---
# Mission 852: preserve exact selected scan filename identity

## Trigger and source hypothesis

Follow-up source inspection on the read-budget-qualified scanner found two
identity normalizations: `gitTrackedFiles` calls `strings.TrimSpace` on each
NUL-delimited Git filename, and `safeRelative` trims again before cleaning a
selected relative path. Spaces are legal filename bytes. A tracked spaced name
could therefore be omitted, or replaced by the contents of an untracked
collapsed-name twin. This is a hypothesis until real temporary Git fixtures
fail the current scanner; no owner directory or personal data is inspected.

The scanner selects **working-tree content** from Git's tracked filename set.
The index blob is an independent fixture witness, not the content source or an
authorization to scan a different filename. NUL framing already separates names;
whitespace inside that framing must not become a generic delimiter.

## Criteria fixed before source execution

1. Use ten synthetic temporary fixtures, real `git init -b main` and index
   staging, with global/system/template configuration and inherited Git repo
   pins isolated. No Git commit or hook is needed. Assert exact raw
   `git ls-files -z` filename bytes and exact `git show :NAME` body before invoking
   the real scanner. A missing Git binary or incorrect fixture is INVALID.
2. Default Git selection must preserve leading-space, trailing-space,
   surrounding-space and whitespace-only filenames. A selected marker-bearing
   file must reach the existing operator-pattern detector, report one finding
   under its exact relative filename, and have exact public bytes/file counts.
3. Same-root **untracked collapsed-name twins** distinguish both errors:
   marker in the tracked spaced file plus harmless twin must remain detected;
   harmless tracked spaced file plus marker in its twin must not create a false
   positive. Neither case may authorize substitution by a normal-looking name.
4. Explicit `ScanOptions.Paths` selections are a separate user-input boundary.
   Two surrounding-space selector cases exercise both missed-positive and
   false-positive twin behavior. They must refer to the exact supplied filename,
   not silently switch to a collapsed twin. Ordinary explicit selection remains
   healthy. Explicit whitespace-only selection is not empirically claimed by
   these ten cases; the whitespace-only fixture uses the default Git route.
5. Three ordinary-name healthy opposites preserve existing behavior: tracked
   positive, tracked harmless with an untracked spaced positive twin, and
   explicit ordinary positive. Do not widen selection to all directory content.
6. Source changes require actual semantic RED with healthy opposites. The
   narrow candidate treatment would preserve raw NUL-framed filenames and stop
   trimming selected names while retaining path cleaning/traversal refusal,
   root-relative confinement, no-symlink policy, physical read budgets and all
   detector predicates. There is no filename canonicalization, symlink, mount,
   provider, acknowledgement or preview expansion in this unit.
7. Every target/twin body is a fixed harmless fixture or a fixed synthetic
   operator-pattern marker. No address, identifier, credential, personal
   filename or owner data is involved. Tests report authored case IDs and counts;
   raw file content is never printed. Matching uses the exact same test bytes.
8. Root reviews frozen test/design witnesses and grants focused Go execution,
   owns roadmap/integration and retains prior commits. No Go/scanner run,
   production treatment, commit, rebase, install, push, provider/native call or
   spend occurs during criteria/source preparation.

## Grading and current status

Expected current-source failures are seven named identity cases, with three
healthy opposites. This is a preregistered expectation, not a claimed outcome.
Public bytes/file/finding/path assertions must discriminate even when a wrongly
selected twin happens to produce a plausible-looking result. Preserve setup
refusals and every unexpected result instead of treating compilation or output
shape as RED. Record actual source pins and outcomes before proposing a fix.

The empirical scope will be the real Git/default and explicit selector cases
on the tested host. It does not prove every filesystem encoding, Unicode
normalization, other operating system, concurrent replacement or path-alias
behavior. Those require separate controls, rather than broadening this fix.

## Actual current-source conviction

The frozen test SHA256 is
`3f750483eb6dad90ebe4f64227184e8be402d575199557d9f603ec1349b6668c`.
Its final pre-execution refinement records the authored raw NUL filename using
reversible quoted bytes and the actual indexed-body SHA256, retaining witnesses
without printing file content. No assertion or fixture changed between baseline
and matching. Original scanner SHA256:
`d43122c4b91026cf56d24834253beb885be1ede9ceb8a32dfc33f2be08ba8896`.

The real current-source baseline exits 1 in 5.227s with exactly **7 semantic
failing leaves, 3 healthy passes, zero setup failures/skips**. Every real Git
NUL/index witness passed before the scanner invocation.

| Original route | Actual result | Required opposite |
|---|---|---|
| Git leading-space filename | No file/bytes/finding | Exact selected 26-byte marker file and one finding |
| Git trailing-space filename | No file/bytes/finding | Exact selected 26-byte marker file and one finding |
| Git whitespace-only filename | No file/bytes/finding | Exact selected 26-byte marker file and one finding |
| Git surrounding-space positive, healthy collapsed twin | Reads 22-byte untracked harmless twin; no finding | Reads tracked 26-byte positive file and one finding |
| Explicit surrounding-space positive, healthy collapsed twin | Reads 22-byte unselected harmless twin; no finding | Reads selected 26-byte positive file and one finding |
| Git surrounding-space harmless, positive collapsed twin | Reads 26-byte untracked positive twin; false finding/path | Reads tracked 22-byte harmless file, zero findings |
| Explicit surrounding-space harmless, positive collapsed twin | Reads 26-byte unselected positive twin; false finding/path | Reads selected 22-byte harmless file, zero findings |

These five misses and two false positives concern authored operator-pattern
fixture content; they are not claims about an observed leak of real personal
information. The name-collision cases show why plausible-looking counters or
findings alone would not validate identity. The same baseline passed all three
ordinary-name healthy opposites.

## Minimal identity treatment and matching

Remove exactly two `strings.TrimSpace` calls: one at the NUL-framed Git segment,
one at selected-path admission. Retain `filepath.Clean`, relative traversal
refusal, root-confined no-symlink opening, physical read budgets and every
predicate. Whitespace belongs to the selected filename; it is not a shell
separator or a transport wrapper for these typed arguments.

Treatment scanner SHA256:
`7912e18ef7fd6897161a4d9ce6cd3bfa4851a55a6895480e1117fc1727f3e0b5`.
The exact same **10 cases / 11 nodes including parent pass** in 3.245s. All raw
NUL/index witnesses remain valid. Selected file counts, byte counts, findings
and exact finding paths meet the frozen assertions; ordinary-name behavior and
untracked-twin exclusion remain intact.

| Affected gate | Actual result |
|---|---|
| Complete privacy package, normal | 75 PASS, 0 FAIL/SKIP; 4.059s |
| Complete privacy package, race | 75 PASS, 0 FAIL/SKIP; 4.558s |
| Focused CLI AccountPrivacy/MeasurePrivacy | 3 PASS, 0 FAIL/SKIP; 33.425s |
| Compiled CLI E2E Privacy plus numbered-design identity | 3 PASS, 0 FAIL/SKIP; 26.820s |

The normal and race corpus reports are exactly equal to the previous 37-row
reports, including every scored false positive and unscored challenge. All eight
read-budget **public** observations are also exactly equal to prior matching
observations. The passive physical-read observer was not rerun in this unit;
there is no new empirical physical-count claim. All eleven containment cases
pass their unchanged assertions.

## Execution receipts, closure and confidence

Cached Go 1.27.2, nice 15, two Go workers, explicit child umask 022, offline
modules, private HOME/support/TMP and the disclosed shared Go build cache were
used. The original and five matching/affected commands each ran under an owned,
bounded process group. All direct children were naturally waited/reaped; no
signal or timeout occurred. Final census found no member of those six named
owned groups; that is not a whole-machine quiet certificate.

Evidence is `/private/var/tmp/cm-privacy-filename-m21v7w8f`: original/treatment
plans and pins, baseline JSONL/result, reversible raw-NUL/index witnesses,
matching/affected logs and result, exact prior-observation comparison and final
owned-group closure. The fixture uses real temporary Git only; no Git commit,
repository hook, owner-data scan, provider/native call or spending occurs in the
baseline/matching controls.

The empirical claim remains the ten Darwin filename-selection cases above,
including default Git whitespace-only selection and the separately exercised
explicit surrounding-space selectors. It is not every encoding, platform,
Unicode normalization, root rename, symlink retarget or mount case. No generic
filename normalization policy or filesystem security expansion is inferred.
Normal source commit hooks and integration remain separate pending steps; no
full suite, install, push or restart is claimed.
