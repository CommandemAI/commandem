# Release export: validate the artifact that will ship

Status: implemented and fixture-verified locally; not publication authorization.

## Cause and boundary

Trigger: owner requested a high-quality open-source release. Evidence:
`release-public.sh` runs `git grep` over mutable files but exports `git archive
HEAD`; those are different inputs. Its fixed `/tmp/rel*` files also collide
across invocations, and diagnostics print matched content. A grep error can
take the same branch as an absence of findings. Source inspection convicts
these mechanisms; the regression fixtures will prove the replacement contract.

Change: freeze one clean source commit, export it once, scan the exact archive
including export substitutions, and stage only those validated bytes. Fail
closed on absent/empty/malformed identity rules, Git/archive failures, unsafe
entries, credential-shaped paths, archival tags and findings. Do not print
matched patterns or content. Fresh staging stays private and local, refuses
existing targets, and never configures a remote, pushes, tags or publishes.

Identity patterns remain a private owner-managed input outside the checkout.
Existing secret-pattern fixture exemptions remain disclosed; this heuristic
gate is not a complete secret detector, licensing audit or publication permit.
No production account credential or real identity is used in tests.

## Verification criteria before implementation

- A clean fictional source must pass and stage one fresh-history commit whose
  source files equal the scanned export. Untracked files must not enter it.
- Known identity, secret and credential-file fixtures must fail; findings
  reveal gate/count only, never matched text. Empty/malformed rules must fail.
- A dirty source must fail even if its working files appear clean. Export
  substitutions must be scanned, not just the original Git blobs.
- Git failure, unsupported symlink/submodule entries and an archival tag must
  fail closed. Existing/broken-symlink destinations must remain unchanged.
- Concurrent invocations must not share scratch files. No remote/tag, installed
  binary, model turn, external write or repository visibility change is allowed.

Run these through the real shell/Python entry point in isolated Git fixtures.
Then run the local Go/e2e suite and required hooks. The owner must separately
rotate compromised credentials, approve the intended public artifact/audience,
and approve publication. A passing dry-run is only the specified heuristic gate.

## Verification and limitations

Ten real-entry-point fixture tests pass: clean/dirty exports, identity and
secret reds, credential-file rejection, missing/empty/malformed rules, actual
missing Git, export substitution, symlink/submodule refusal, destination
preservation and concurrent invocations. The safe stage preserves raw CRLF and
tracked ignored binary files in both disk contents and committed blobs; it has
one commit, no remote/tag, a 0700 root and no untracked source files.
Go e2e invokes these checks too (explicit skip only when Python is absent).

Initial fixture failures are retained here: the missing-Git PATH also omitted
`dirname`; its local shim was corrected. A CRLF source fixture was genuinely
dirty under its text attributes; a local info-attribute override now establishes
the intended clean raw source. An uninitialized submodule was first diagnosed
as dirty; known unsupported submodules now fail with their specific reason
before status. No source cleanliness or policy refusal was relaxed.

The engine scans archive bytes, including export substitutions, once and
constructs the fresh index with no-filter raw blob hashes. It never uses
`git add` normalization/ignore rules as its serialization boundary. Unknown
arguments and Git exceptions have fixed content-free refusals; unique private
scratch replaces shared `/tmp/rel*` files. Failed private staging may leave its
partial destination for inspection and never silently overwrites or deletes it.

The legacy secret-fixture exemptions remain a known limitation: all `_test.go`
files and the previously sanctioned secret/ctxeval/SecretRedact paths are
excluded from that heuristic only. Identity and credential-file checks still
cover them. Tightening those exemptions needs a separate reviewed fixture
inventory, not a claim that a pattern pass proves there are no secrets.
Symlinks/submodules are explicitly unsupported, not silently omitted. This is
not a hostile-same-user filesystem boundary or a license/notarization audit.

## Actual source check

Clean source `8725794144f81809d8ac43f051f931ac7d645009` passed the actual
owner-managed identity rules with 2,765 exported files, zero findings and
635 disclosed legacy secret-fixture exclusions. Archive SHA-256:
`062409eb9ddcec6c4e65d045e4580ceea07f9fa5d03711cccabc63961f9559d8`.
A local 0700 fresh stage produced one commit
`d7e19957364e2f232b94075fea2edfaaf4f3a69e`, no remote/tag, and a separately
built CLI reported that fresh source identity on darwin/arm64. This is a local
source/build smoke test, not an installed RC or a public release. Full Go/e2e,
the focused real-export e2e, all ten Python controls, shell syntax, diff checks
and mandatory commit hooks passed; no Swift implementation changed.
