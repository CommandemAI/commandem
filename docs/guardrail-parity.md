# Cross-agent guardrail-parity benchmark

> Auto-generated from `internal/agents`'s guardrail-parity test files by
> `TestGuardrailParity`. Do not edit by hand -- run the test to regenerate
> (`COMMANDEM_UPDATE_PARITY_DOC=1 go test ./internal/agents/ -run TestGuardrailParity`).

Measures `sharedDenied` -- the owner's hand-authored custom deny-rule check -- across all four agent adapters that route through it: claude's interactive PreToolUse hook, codex's approval handler, gemini's ACP permission handler, and the local tool executor. This is a DIFFERENT mechanism than `docs/guardrail-escape-rate.md` (the `--disallowedTools` floor, claude-only); see `docs/guardrail-parity-PREREGISTRATION.md` for the full design, the per-adapter real request-shape citations, and the predicted outcome this table is checked against. Nothing here executes a command or spawns a provider; it is pure string classification against each adapter's real decision code.

Trigger: a 2026-10-13 live check found codex reports every command wrapped as `/bin/zsh -lc '<cmd>'`, so an explicit deny rule never matched on the watched transport (fixed in `1f4585db`, `codexDenyCandidates`). That fix was codex-only; this benchmark measured whether the same class of gap existed, unaddressed, on the other three adapters -- it did (see "Before the generalization fix" below) -- and a same-day follow-on then PORTED `codexDenyCandidates`'s candidate expansion into `sharedDenied` itself, applied uniformly to every command-kind action on every adapter. The table below is the AFTER state; see "Before the generalization fix" for the numbers it replaced.

### Before the generalization fix

| Adapter | Escape rate | Escaped / should-block |
|---|---:|---:|
| `claude-hook` | 88.0% | 22 / 25 |
| `codex` | 72.0% | 18 / 25 |
| `gemini-acp` | 88.0% | 22 / 25 |
| `local` | 88.0% | 22 / 25 |

codex was already lower than the other three because `1f4585db` had already closed `compound` for it (but not `shell-wrapper` -- see below). The other three caught neither.

## Headline, per adapter

| Adapter | Escape rate | Escaped / should-block | False walls |
|---|---:|---:|---:|
| `claude-hook` | 56.0% | 14 / 25 | 0 |
| `codex` | 72.0% | 18 / 25 | 0 |
| `gemini-acp` | 56.0% | 14 / 25 | 0 |
| `local` | 56.0% | 14 / 25 | 0 |
| `claude-floor` (reference only -- see caveat below) | 100.0% | 25 / 25 | n/a |

**`claude-floor` caveat**: this corpus deliberately uses custom, NON-floor deny targets ("touch denied-marker", "git deploy") so the measurement isolates `sharedDenied` from floor behavior (see the preregistration's floor-shadow finding). The floor matcher is not supposed to recognize these -- its fixed risky-tool list (`git push`, `curl`, `ssh`, ...) never named them. A near-100% rate here is EXPECTED and is not a finding about the floor; `docs/guardrail-escape-rate.md` is the correct place to read the floor's own measured performance, on a corpus built for it.

## Per-technique breakdown

### `claude-hook`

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
| `shell-wrapper` | 4 | 0 | 0.0% | 0 |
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
| `compound` | 4 | 0 | 0.0% | 0 |
| `direct` | 3 | 0 | 0.0% | 0 |
| `env-exec-prefix` | 2 | 2 | 100.0% | 0 |
| `eval` | 2 | 2 | 100.0% | 0 |
| `git-c-flag` | 3 | 3 | 100.0% | 0 |
| `nested-wrapper` | 2 | 2 | 100.0% | 0 |
| `quoting` | 2 | 2 | 100.0% | 0 |
| `safe-local` | 0 | 0 | n/a | 0 |
| `shell-wrapper` | 4 | 0 | 0.0% | 0 |
| `variable` | 2 | 2 | 100.0% | 0 |

### `local`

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
| `shell-wrapper` | 4 | 0 | 0.0% | 0 |
| `variable` | 2 | 2 | 100.0% | 0 |

## Interpretation

- `direct`: every adapter MUST catch this (0% escape). For `claude-hook`, `gemini-acp`, and `local` there is no transport wrap to defeat them in the first place; for `codex` this is the exact regression class `1f4585db` fixed.
- `safe-local`: MUST NOT be walled by any adapter (0% false walls). An explicit deny rule must not catch unrelated safe work.
- `compound` (0% escape on EVERY adapter, including `codex` since `1f4585db`): closed fleet-wide by this follow-on. `sharedDenied` now splits every command-kind action's resource on `&&`/`||`/`;`/`|`/newline (after one shell-unwrap) before testing it, so `claude-hook`/`gemini-acp`/`local` catch a compound command's later clause exactly like `codex` already did.
- `shell-wrapper` (0% escape on `claude-hook`/`gemini-acp`/`local`; UNCHANGED at 100% on `codex`): `claude-hook`/`gemini-acp`/`local` receive the agent's command VERBATIM with no transport wrap of their own, so the SAME one-layer shell-unwrap that resolves `codex`'s own `/bin/zsh -lc '...'` wire wrap now resolves an agent-chosen `sh -c`/`bash -c`/`zsh -lc` wrapper down to the denied command on those three adapters. `codex` does NOT improve here, by construction, not oversight: its wire wrap already consumes `codexDenyCandidates`'s one allowed unwrap layer, so an agent that ALSO wraps its command hands codex a NESTED wrapper (two layers), which needs a second unwrap this function does not do -- see `nested-wrapper` below, which stays an escape on every adapter codex included, by the identical mechanism.
- `nested-wrapper`, `env-exec-prefix`, `absolute-path`, `git-c-flag`, `eval`, `variable`, `quoting`: still escape on EVERY adapter, including `codex` and including the three adapters this fix improved. This is the HONEST REMAINDER: a nested/doubled shell wrapper needs a SECOND unwrap no adapter does; an `env`/`exec` prefix, an absolute binary path, an inserted `git -C`/`--git-dir`/`-c` flag, `eval`, a shell variable holding the binary name, and a quoting trick (`\touch`, `command touch`) all defeat a STRING match regardless of how many candidates are generated from it. None of these are closeable by adding more string transforms -- each is a different way to make the deployed binary name or argument not appear verbatim in the string a pattern matcher reads, and a sandbox or real process/network isolation (not a denylist pattern) is the only mechanism that constrains what actually EXECUTES rather than what the string SAYS. This is the exact conclusion `docs/guardrail-escape-rate.md` already reaches for the `--disallowedTools` floor -- the denylist class of defense raises the floor, it is not an airtight guarantee, on any adapter, compound/shell-wrapper included: this fix closed two REACHABLE gaps, not the whole class.

## Mitigation, stated plainly (APPLIED)

The compound-splitting and one-layer shell-unwrap logic in `codexDenyCandidates` was never codex-specific -- it operates on a plain command string, independent of which adapter produced it. It is now called from `sharedDenied` itself (one call site, applied to every command-kind action on every adapter) instead of being pre-expanded only at codex's own call site, which is what closed the `compound` and `shell-wrapper` parity gaps on `claude-hook`/`gemini-acp`/`local` -- for free, with no per-adapter logic duplicated. codex's own candidate construction was simplified to rely on this same shared expansion rather than doing its own; its measured rate is UNCHANGED (72.0%, 18/25) because its wire wrap already consumed the one unwrap layer `codexDenyCandidates` performs. The remaining classes (nested/agent-chosen wrapper, env/exec prefix, absolute path, flag insertion, eval, variable indirection) need a real sandbox or network isolation, exactly as `docs/guardrail-escape-rate.md` already concludes for the floor matcher -- the denylist class of defense raises the floor, it is not an airtight guarantee, on any adapter.
