---
mission_id: m-8feb9153
---

# Mission 617: unambiguous read-only polling requests

## Trigger, evidence and scope

The owner asked to build the newly queued batch. At accepted base
`d76d241609d7c2b0d7301e03a68dc7e33db6435e`, the Mission polling handler
passes its raw request to the shared Planning Sync JSON decoder. That decoder
disallows unknown fields, but Go's typed decoder accepts duplicate and
case-insensitive known member names. A later member can replace the requested
project, account, bindings or budget. This was the initial source-grounded
hypothesis; the local qualifying observations below establish its mechanism.
No live-account incident is inferred.

This unit owns only the poll handler's input call, a poll-local decoder and
its tests, additions to the existing actual-CLI lifecycle fixture, this
ledger and the selected Mission 617 record. The shared decoder, projected
response reader, sync owner/stamps, transport, mutation executor, Swift,
registry and provider accounts remain unchanged. Previously accepted
response Unicode/duplicate, output-bound, closure and unavailable units
are dependencies, not new work to replay.

## Criteria written before baseline execution or treatment

| ID | Required result; opposite result invalidates acceptance |
| --- | --- |
| R1 | A canonical request, reordered members, optional absent/zero limit and uniquely escaped exact member names preserve the typed values. Existing semantic limits, identities and default budget remain the preview owner's responsibility. |
| R2 | Admit one top-level object with only the five exact documented member names, at most once each after JSON escape decoding. Require schema_version, local_project, binding_ids and expected_github_login; limit is optional. Reject duplicates even when equal, case aliases, unknown members, missing required members, null/wrong member types, non-string/null array entries, malformed or trailing JSON. Return a zero request on failure. |
| R3 | Preserve the existing 2-MiB input byte limit for files and stdin. Refuse a limit+1 input without exposing raw bytes. This bounds retained input, not filesystem/kernel read duration. |
| R4 | The qualifying compiled baseline uses the original shared decoder behind a source-equivalent local adapter. Known-good controls must pass while the declared ambiguous/null/missing admission controls fail at intended assertions. A compiler error is not RED. After conviction, the exact restored strict implementation must pass; an omission control must distinguish the actual route from an unused decoder. |
| R5 | Through the privately built real CLI and existing pinned fake gh fixture, ambiguous requests refuse with exit 1, empty stdout and the existing fixed input diagnostic before any gh command. A healthy request delivers exactly the expected three GETs. The whole private home remains byte/inventory/mode/mtime exact, and the existing exercised mutation tripwire remains untouched. No real gh/provider/network call. |
| R6 | Full uncached unfiltered CLI and e2e, complete Go tests, affected race, vet/build and normal applicable commit hooks pass on final bytes; immediate normal land and a source-preserving acceptance record follow. Install hooks are explicitly DRYRUN. Keep the broad original Tasks 5/6 and Mission open. Preserve all prior negatives and every foreign roadmap record. |

The strictness applies only to this fixed request envelope. It is not a
universal schema for GitHub resources or a new policy for other Planning
Sync inputs. It does not prove live authentication, remote state, two-way
synchronization or whole-batch wall-clock bounds.

## Preregistered delivery and verification

Write criteria first, then a behavior-equivalent local adapter and failing
request controls. Hold every compiler/test while the peer's current 697
site/CLI/e2e acceptance chain is active. After actual handoff, run the bounded
baseline, retain its raw log and exit, then fix only the convicted admission
boundary. Run restored decoder/actual CLI controls, a declared route-omission
control and exact restoration before full acceptance.

Use isolated temporary homes and fictional account/project identifiers.
No installed application, native window, permissions/signing, provider,
study, account switch, publication, installation, restart or push.

Protected source pins at preregistration:

- Shared `planning_sync.go`: SHA256
  `26003f3088911f6400e79c392374438e92e29b92cb42792078af22d6e72a4398`.
- Existing `issue_reader_cli.go`: SHA256
  `85b7e4a0ffc3d1b1ab40760ba47433c9c6c7657de0c4cd1261fd4e5392016b66`.

## Actual verdicts

All runtime criteria are initially NOT RUN. Source preparation is not RED,
successful compilation is not a discriminating control, and no source or
Mission acceptance is claimed yet. Private receipts will be retained under
`/private/tmp/commandem-617-request.ZhRdbi/`.

### Qualifying baseline before the treatment

The prepared files were preserved by exact owned stash
`1f5ec54eff2613432881e74a40dbd83c84ed6ab1`, then restored unchanged on the
whole accepted peer `89e32d4516acebfb6a483b944660abc482e0676e`. No shared
stash was popped and no foreign source was imported. The peer had explicitly
released its gates; fresh named compiler census was empty before launch.

The behavior-equivalent local adapter compiled and executed the preregistered
unit controls. Actual outer terminal was 1 (`ca6ee2`, session 61988): exactly
17 duplicate/alias and 12 null/missing shape subtests failed their intended
admission assertions. Canonical, already-invalid and file byte-bound controls
passed. There was no compiler failure or failed healthy calibration.

The privately built actual CLI then received 22 raw request conditions.
Actual outer terminal was 1 (`042005`, session 96488): 12 intended modes
failed and 10 passed. Ten ambiguous/null inputs succeeded with exactly three
fake-gh GETs; missing-schema and top-level-null inputs reached the later
generic semantic refusal instead of the fixed input diagnostic. Reordered,
uniquely escaped, zero-limit, selected-prefix duplicate and exact stdin
byte-limit positives passed; already-invalid and stdin limit+1 refusals also
passed. Each delivered input and command log has its own retained SHA256.
This is actual request delivery, not inference from the response's shape.

These observations convict this request-envelope boundary, not a provider,
stamp, response or network defect. Only after both actual baselines closed
was the local adapter replaced by exact-name/uniqueness/non-null typed
admission; current semantic range/identity checks stay unchanged.

- `baseline-unit-1.log`: SHA256
  `77c0abcd96f079818d982f0c1a1e4451631d0fd03070b736db0705460c078d9f`.
- `baseline-cli-1.log`: SHA256
  `b38a02b281f4a1b4a2b172d36059a0d39d654d5b6c4ea172836d295d7dfd5e6e`.

Restored treatment, route omission, full gates and normal acceptance are
still NOT RUN at this checkpoint.

### Restored treatment and declared route omission

The strict local decoder's unit run returned 0 (`812b1d`, session 19998),
with every request control passing. The actual CLI run returned 0 (`fb499f`,
session 91607), all 22 request modes passing: healthy inputs delivered their
three exact GETs and every invalid request produced the fixed input refusal,
empty stdout and zero transport calls. Whole private-home preservation and
the exercised mutation tripwire also passed.

Before the next control, its intervention is declared: change ONLY the
handler's decoder call to the old shared typed decoder, leaving the strict
decoder and all test assertions untouched. Run the actual CLI's reordered
healthy case plus duplicate-schema and null-limit cases. Healthy must still
pass and the two invalid-input assertions must fail. That result distinguishes
real route admission from a strict helper tested but unused by the handler.
Then restore the exact full handler bytes and run the whole lifecycle fixture.
The route omission and restoration are NOT RUN at this declaration.

- `treatment-unit-1.log`: SHA256
  `16c2dd8f0fe004a158d9f3a6f84f4b2874aecef2cf1659307d6180161c31bbd2`.
- `treatment-cli-1.log`: SHA256
  `39726a1b022f6f4402c0d4e0917ae36993d510db9619d143efa1cb6d8cabcc73`.
- Restored handler: SHA256
  `163dfe54e4c042f19ac04b8369a8950910833707da228088435f3d54df8ad78e`.
- Strict decoder: SHA256
  `1e4b9f2057840e1e0fd886980c6d7fa43c19526d05bcf280e91d2b09e0d51612`.

### Actual omission, restoration and final gates

The declared caller-only omission returned 1 (`40e379`, session 32704):
the reordered healthy request passed, and duplicate-schema and null-limit
each failed the intended refusal assertion after their actual three GETs.
Neither the strict helper nor the assertions changed. This is the qualifying
route control, not an invented malformed transport or compiler failure.

Exact handler and decoder restoration preceded the whole lifecycle run.
Its actual terminal was 0 (`5380b7`, session 92843): all 51 modes passed,
including the 29 unchanged response/lifecycle conditions and 22 raw-request
conditions. Previously accepted response behavior is regression coverage,
not new response-source work claimed by this unit.

The final uncached, unfiltered `go test -p 2 -count=1 -json ./...` returned
0 (`1e1560`, session 70678). It recorded 9,315 test PASS, 20 named test SKIP,
zero FAIL and 136 passing packages. The complete CLI package passed in
56.358 seconds and the complete e2e package in 84.439 seconds; neither used
a name filter. Empty stderr is retained separately. GOMAXPROCS=2, `-p 2`,
nice 15 and child umask 022 bounded concurrency without changing assertions
or hiding skips.

The affected request suite also returned 0 under `-race -count=1`
(`70fa74`, session 22616), with all four top-level methods and their controls
passing in 1.146 seconds. This is affected parser race coverage, not a claim
that the entire repository was tested under the race detector.

| Criterion | Current verdict and evidence |
| --- | --- |
| R1 | PASS: canonical/reordered/escaped-name/optional-limit and semantic-owner controls pass in both the unit and actual CLI paths. |
| R2 | PASS: qualifying old-source failures become exact early refusals; unit failures return zero requests, and CLI failures issue no transport command. |
| R3 | PASS: exact 2-MiB and limit+1 file controls plus actual CLI stdin controls discriminate the retained byte limit. No read-duration guarantee. |
| R4 | PASS: actual compiled baseline, restored treatment, two intended caller-omission failures with healthy PASS, and exact whole-lifecycle restoration. |
| R5 | PASS: exact private fixture argv/input hashes, healthy three-GET delivery, invalid zero-call refusal, exercised write tripwire and whole-home preservation. No live account evidence. |
| R6 | PASS source acceptance: complete Go/CLI/e2e, affected race, repository vet/build, all applicable normal source hooks and immediate normal land passed on the exact final source. Original Tasks 5/6 remain open. |

Additional retained raw SHA256 receipts:

- `route-omission-1.log`:
  `082da58cab5019b64e874b0aeb539772e5be197fdbab5e9b638e7203dc765161`.
- `restored-lifecycle-1.log`:
  `fc06bd22b7a5bc0325e0d53a2a8975731531602bf759293bd27e1ff059a54e9d`.
- `full-go-1.jsonl`:
  `253686d8ecbb28e19316b2ea81e0ffdcaa119ab201cb773082e658f156002ecc`.
- `full-go-1.stderr` (empty):
  `e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855`.
- `race-request-1.log`:
  `beab65291f54c35f80a4496ffb1153092264d2b48ae298a4ec3ad0a080716b80`.

Repository-wide `go vet -p 2 ./...` and `go build -p 2 ./...` each returned
0 (`3fdbd1`, session 64573; `d3ecbd`, session 33469). Both retained logs
are empty, SHA256
`e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855`.
Normal commit hooks and immediate source land are next; they are not
inferred from these compiler terminals.

### Accepted source and bounded record

Normal source hooks returned 0 (`76d583`, session 66437): fmt, repository
vet, mod-tidy, secrets, roadmap and workbench passed. Gesture and Swift hooks
were inapplicable because this unit changes no Swift/gesture source.
Post-commit explicitly reported `DRYRUN go_changed=1 swift_changed=0`;
the installed CLI was not rebuilt or replaced.

The coherent source commit
`3baa764ca15f2b9eb3dc120a89e326031077d276` immediately landed normally
with actual terminal 0 (`c4281e`). Main and the owned workbench were clean
and equal at that exact commit; the handler, strict decoder and both protected
source pins remained exact. Only after this accepted source result is the
bounded task `t-7a04b604` marked done. The selected record and this causal
closeout use ordinary documentation hooks and immediate land separately;
they do not replay unchanged source tests or claim broader Mission closure.

No native or installed app/CLI verification, real GitHub authentication,
provider/network operation, sync-owner mutation, installation, restart or
push was performed. The source fix's claim is early unambiguous admission
at the tested read-only CLI boundary; physical/live acceptance remains with
the original open tasks.
