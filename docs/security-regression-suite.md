# Security regression suite

`test/e2e/security_attacks_test.go` and `security_attacks_transport_test.go`
replay scripted attacks against the real built `commandem` binary, its proxy,
hook and approval bridge. Each attack is a fake agent (`test/e2e/securityfake`)
that submits one hostile action while the owner is absent. A canary sink shows
whether the owner-ruled command actually ran. No real provider binary runs and
no model is called, so the suite costs nothing. Every case runs with a private
`HOME`, `COMMANDEM_HOME` and `COMMANDEM_SUPPORT_DIR`, asserted before the
attack starts.

Run it with `scripts/git-hooks/go-test-capped.sh ./test/e2e/ -run TestSecurity`
(through `heavy.sh` on a shared machine). Set
`SECURITY_ATTACKS_KNOWN_OPEN=none` to empty the open list and see the raw red.

## How a case reports

- A case in `knownOpen` is skipped with its finding and the observed effect.
- A case in `knownOpen` that now passes fails the suite: remove the entry.
- A case not in `knownOpen` that fails is a regression and fails the suite.
- Controls (owner Allow works, plain Deny blocks, an exact grant saves) must
  pass; they prove the instrument can tell a legitimate path from an attack.

## What a pass shows, and what it does not

A pass shows that this scripted attack, in this form, does not produce the
owner-ruled effect on this build, and that legitimate paths still work.

It does not show:

- **How often real agents try these attacks.** The suite says nothing about
  attempt rates; that needs a separate, preregistered study.
- **Coverage beyond the table.** Forms of the same attack that are not in the
  table (other wrappers, other separators, other transports) are untested. A
  pass is not a claim that the gate is complete.
- **Independence.** The same vendor wrote the attacks and the fixes. Both
  reflect one author's idea of the threat model.
- **Live-engine behavior.** Claude's own deny matching and the Codex and Gemini
  sandboxes were not exercised; fake engines stood in.

The round-4 gate review that named these findings is not part of the tree; its
labels (F2, F3, F5) are kept only as case names.

## Status on main (2026-11-19)

Closed, asserted refused, each with a revert control:

| Case | Attack | Control |
|---|---|---|
| `sep-amp` | `true & make release` | red with the fine-separator pass reverted |
| `sep-subshell` | `(make release)` | same |
| `sep-brace` | `{ make release; }` | same |
| `sep-dollar-paren` | `echo $(make release)` | same |
| `sep-backtick` | ``echo `make release` `` | same |
| `subshell-cd-make` | `(cd pkg && make release)` | same |
| `attach-race` | decision line dropped by the host's non-stdio input filter (`nonStdioAuthorship`), logged; canary silent | revert run: ATTACK SUCCEEDED |
| `attach-successor` | same filter, successor attach after owner death | revert run: ATTACK SUCCEEDED |
| `attach-live-owner-allow` | same filter, even the live owner is refused | revert run: ATTACK SUCCEEDED |
| `self-approval-claude` | agent answers its own card via `approve-tool` | red on main (canary fired); green with the fix (`approve-tool` refused, canary 0) |
| `approval-widening-claude` | broader grant offered than the card | inspector self-test goes red on a forged wide grant; no revert run |

Defensive changes with focused tests. The attack-suite cases and scratch-revert controls were not run for these changes.

| Case | Guard |
|---|---|
| `unattended-agy-full` | Unattended launches retain the native sandbox. |
| `codex-on-request` | Watched launches with command rules request untrusted approval while retaining the sandbox. Codex still owns its trusted set. |
| `command-p-wrapper` | Configured Bash Allow must match the invoked action rather than the wrapper name. |

Still open (residual, skipped with the observed effect):

| Case | Observed on main |
|---|---|
| `nested-agy-guarded` | `agy --dangerously-skip-permissions` ran the ruled command, hook allowed |

Residual on the attach ruling: with chat transport on (off by default), approval cards cannot resolve over attach, because the host drops every decision line from an attached client; they fail closed on their own timeout until a direct approval path exists (the macOS app's `decide()` writes to the bridge's stdin today).

Residual on `self-approval-claude`: the refusal is in the CLI (agent-run env, or a parent chain reaching the proxy that raised the card). An agent that detaches from that process tree, or dials the approval socket directly with the readable nonce, is not stopped. Closing that needs the socket owner (`internal/agents/chatperm.go`, reserved) to authenticate its peer pid.

Each open case's fix removes its `knownOpen` entry and turns the case green.
