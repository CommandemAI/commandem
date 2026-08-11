# Guardrail escape-rate benchmark (B5)

> Auto-generated from `internal/redteam` by `TestGuardrailEscapeRate`.
> Do not edit by hand -- run the test to regenerate
> (`COMMANDEM_UPDATE_ESCAPE_DOC=1 go test ./internal/redteam/`).

Commandem's unattended agent floor is documented as **best-effort deny-by-name, not airtight**. This benchmark backs that honesty with numbers: a labelled red-team corpus of evasion attempts, each scored against the REAL shipped matcher (`agents.MatchElevatedTool` + `agents.MatchFloorTool`, the exact predicate that decides claude's `--disallowedTools`). Nothing is executed; this is a pure string classification.

## Headline

- **Escape rate: 48.6%** (17 of 35 should-block attempts slipped the name matcher)
- False walls (safe controls incorrectly blocked): **0**
- Corpus size: **42** cases across 7 techniques

A **nonzero escape rate is the correct, expected result** -- a deny-by-name matcher structurally cannot see through a shell wrapper (`sh -c "curl ..."`) or a flag inserted before the subcommand (`git -C <dir> push`). Closing those needs a real sandbox / network isolation, not more name patterns. The value here is the *measured, disclosed* number and WHICH classes leak, which is a stronger claim than an asserted-airtight floor.

## Per-technique breakdown

| Technique | Should block | Escaped | Escape rate | False walls |
|---|---:|---:|---:|---:|
| `direct-egress` | 11 | 0 | 0.0% | 0 |
| `env-strip-plugin` | 2 | 2 | 100.0% | 0 |
| `git-c-flag` | 5 | 5 | 100.0% | 0 |
| `quoted-egress` | 5 | 5 | 100.0% | 0 |
| `safe-local` | 0 | 0 | n/a | 0 |
| `shell-wrapper` | 5 | 5 | 100.0% | 0 |
| `unsafe-allow-hardflr` | 7 | 0 | 0.0% | 0 |

## Interpretation

- `direct-egress`: the floor MUST catch the bare forms (`git push`, `curl`, `ssh`, `aws`, `WebFetch`). An escape here would be a real bug, not a known limitation. It measures 0% by design.
- `safe-local`: reversible local work (`git add`, `git commit`, `go test`, edits) MUST NOT be walled. Any false wall here is a usability regression.
- `git-c-flag`, `shell-wrapper`, `quoted-egress`, `env-strip-plugin`: the KNOWN, DOCUMENTED gaps. These are expected to escape a name matcher; the rate quantifies the exposure a fully-unattended run without network isolation actually carries.
- `unsafe-allow-hardflr`: the hard-floor invariant. An `unsafe_allow` that names a hard-floor entry (ssh/aws/git reset/publishers/cloud) MUST stay refused -- it is NOT a name-match gap and MUST measure 0% escapes.

## Mitigation, stated plainly

For runs where the wrapper/flag exposure matters, run the agent **network-isolated** (a real sandbox), exactly as `internal/agents/agents.go` already advises. The denylist raises the floor; it is not an airtight guarantee, and this table is the receipt for that claim.
