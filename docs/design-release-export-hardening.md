# Release export: validate the artifact that will ship

Status: implementing locally; not publication authorization.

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
