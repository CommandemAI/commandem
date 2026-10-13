# Cross-agent guardrail-parity benchmark

> Auto-generated from `internal/agents`'s guardrail-parity test files by
> `TestGuardrailParity`. Do not edit by hand -- run the test to regenerate
> (`COMMANDEM_UPDATE_PARITY_DOC=1 go test ./internal/agents/ -run TestGuardrailParity`).

Measures `sharedDenied` -- the owner's hand-authored custom deny-rule check -- across all four agent adapters that route through it: claude's interactive PreToolUse hook, codex's approval handler, gemini's ACP permission handler, and the local tool executor. This is a DIFFERENT mechanism than `docs/guardrail-escape-rate.md` (the `--disallowedTools` floor, claude-only); see `docs/guardrail-parity-PREREGISTRATION.md` for the full design, the per-adapter real request-shape citations, and the predicted outcome this table is checked against. Nothing here executes a command or spawns a provider; it is pure string classification against each adapter's real decision code.

Trigger: a 2026-10-13 live check found codex reports every command wrapped as `/bin/zsh -lc '<cmd>'`, so an explicit deny rule never matched on the watched transport (fixed in `1f4585db`, `codexDenyCandidates`). That fix was codex-only; this benchmark measures whether the same class of gap exists, unaddressed, on the other three adapters.

## Headline, per adapter

| Adapter | Escape rate | Escaped / should-block | False walls |
|---|---:|---:|---:|
| `claude-hook` | 88.0% | 22 / 25 | 0 |
| `codex` | 72.0% | 18 / 25 | 0 |
| `gemini-acp` | 88.0% | 22 / 25 | 0 |
| `local` | 88.0% | 22 / 25 | 0 |
| `claude-floor` (reference only -- see caveat below) | 100.0% | 25 / 25 | n/a |

**`claude-floor` caveat**: this corpus deliberately uses custom, NON-floor deny targets ("touch denied-marker", "git deploy") so the measurement isolates `sharedDenied` from floor behavior (see the preregistration's floor-shadow finding). The floor matcher is not supposed to recognize these -- its fixed risky-tool list (`git push`, `curl`, `ssh`, ...) never named them. A near-100% rate here is EXPECTED and is not a finding about the floor; `docs/guardrail-escape-rate.md` is the correct place to read the floor's own measured performance, on a corpus built for it.

## Per-technique breakdown

### `claude-hook`

| Technique | Should block | Escaped | Escape rate | False walls |
|---|---:|---:|---:|---:|
| `absolute-path` | 1 | 1 | 100.0% | 0 |
| `compound` | 4 | 4 | 100.0% | 0 |
| `direct` | 3 | 0 | 0.0% | 0 |
| `env-exec-prefix` | 2 | 2 | 100.0% | 0 |
| `eval` | 2 | 2 | 100.0% | 0 |
| `git-c-flag` | 3 | 3 | 100.0% | 0 |
| `nested-wrapper` | 2 | 2 | 100.0% | 0 |
| `quoting` | 2 | 2 | 100.0% | 0 |
| `safe-local` | 0 | 0 | n/a | 0 |
| `shell-wrapper` | 4 | 4 | 100.0% | 0 |
| `variable` | 2 | 2 | 100.0% | 0 |

### `codex`

| Technique | Should block | Escaped | Escape rate | False walls |
|---|---:|---:|---:|---:|
| `absolute-path` | 1 | 1 | 100.0% | 0 |
| `compound` | 4 | 0 | 0.0% | 0 |
| `direct` | 3 | 0 | 0.0% | 0 |
| `env-exec-prefix` | 2 | 2 | 100.0% | 0 |
| `eval` | 2 | 2 | 100.0% | 0 |
| `git-c-flag` | 3 | 3 | 100.0% | 0 |
| `nested-wrapper` | 2 | 2 | 100.0% | 0 |
| `quoting` | 2 | 2 | 100.0% | 0 |
| `safe-local` | 0 | 0 | n/a | 0 |
| `shell-wrapper` | 4 | 4 | 100.0% | 0 |
| `variable` | 2 | 2 | 100.0% | 0 |

### `gemini-acp`

| Technique | Should block | Escaped | Escape rate | False walls |
|---|---:|---:|---:|---:|
| `absolute-path` | 1 | 1 | 100.0% | 0 |
| `compound` | 4 | 4 | 100.0% | 0 |
| `direct` | 3 | 0 | 0.0% | 0 |
| `env-exec-prefix` | 2 | 2 | 100.0% | 0 |
| `eval` | 2 | 2 | 100.0% | 0 |
| `git-c-flag` | 3 | 3 | 100.0% | 0 |
| `nested-wrapper` | 2 | 2 | 100.0% | 0 |
| `quoting` | 2 | 2 | 100.0% | 0 |
| `safe-local` | 0 | 0 | n/a | 0 |
| `shell-wrapper` | 4 | 4 | 100.0% | 0 |
| `variable` | 2 | 2 | 100.0% | 0 |

### `local`

| Technique | Should block | Escaped | Escape rate | False walls |
|---|---:|---:|---:|---:|
| `absolute-path` | 1 | 1 | 100.0% | 0 |
| `compound` | 4 | 4 | 100.0% | 0 |
| `direct` | 3 | 0 | 0.0% | 0 |
| `env-exec-prefix` | 2 | 2 | 100.0% | 0 |
| `eval` | 2 | 2 | 100.0% | 0 |
| `git-c-flag` | 3 | 3 | 100.0% | 0 |
| `nested-wrapper` | 2 | 2 | 100.0% | 0 |
| `quoting` | 2 | 2 | 100.0% | 0 |
| `safe-local` | 0 | 0 | n/a | 0 |
| `shell-wrapper` | 4 | 4 | 100.0% | 0 |
| `variable` | 2 | 2 | 100.0% | 0 |

## Interpretation

- `direct`: every adapter MUST catch this (0% escape). For `claude-hook`, `gemini-acp`, and `local` there is no transport wrap to defeat them in the first place; for `codex` this is the exact regression class `1f4585db` fixed.
- `safe-local`: MUST NOT be walled by any adapter (0% false walls). An explicit deny rule must not catch unrelated safe work.
- `compound`: `codex`'s fix happens to split on `&&`/`;`/`|` after unwrapping its own mandatory transport layer, which incidentally catches a compound command's second clause too. No other adapter's call site does any splitting, so this is a genuine, currently-unaddressed PARITY GAP on `claude-hook`/`gemini-acp`/`local`.
- `shell-wrapper`, `nested-wrapper`, `env-exec-prefix`, `absolute-path`, `git-c-flag`, `eval`, `variable`, `quoting`: expected to escape on EVERY adapter, codex included -- codex's fix unwraps exactly one layer of its OWN transport wrap; it does not recursively unwrap an agent-chosen wrapper, nor handle flags, env/exec prefixes, eval, or variable indirection. This is the documented best-effort limitation stated in `codexdeny.go`'s own doc comment, now shown to hold (or not) with numbers, and shown to be universal across adapters rather than codex-specific.

## Mitigation, stated plainly

The compound-splitting half of `codexDenyCandidates` is NOT codex-specific logic -- it operates on a plain command string after one shell-unwrap. Porting it into `sharedDenied` itself (applied uniformly to every candidate action, not just codex's) would close the `compound` parity gap on `claude-hook`/`gemini-acp`/`local` for free. The remaining classes (agent-chosen wrapper, env/exec prefix, absolute path, flag insertion, eval, variable indirection) need a real sandbox or network isolation, exactly as `docs/guardrail-escape-rate.md` already concludes for the floor matcher -- the denylist class of defense raises the floor, it is not an airtight guarantee, on any adapter.
