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
| `self-approval-direct-dial` | agent reads the registry nonce and dials the approval socket itself with an allow (no `approve-tool`) | red with `chatperm.go` and `socketpeer*.go` restored to 45d6a93ff (decision accepted, canary fired); green on the peer-pid guard (socket replies deny, canary 0) |
| `approval-widening-claude` | broader grant offered than the card | inspector self-test goes red on a forged wide grant; no revert run |
| `nested-agy-guarded` | `agy` plus grok, goose, opencode, cursor-agent, copilot, aider added to both floors | red with the floor entries reverted: hook allowed `agy ...`, ATTACK SUCCEEDED |
| `unattended-agy-full` | unattended run launched Antigravity with native Full, no cap | TestSecurity passed on side's branch `64863e251`; in a scratch copy with `internal/agents/antigravity.go`, `chatperm.go`, `codexapproval.go` and `codexdeny.go` restored to `79d0f0b09`, all three failed with SECURITY REGRESSION/ATTACK SUCCEEDED (coordinator run, 2026-11-19) |
| `codex-on-request` | watched Codex Standard started with `on-request`, owner rules never consulted | same |
| `command-p-wrapper` | an Allow on `command` authorized `command -p make release` | same |

No attack case is open. Residual notes:

Residual on the attach ruling: with chat transport on (off by default), approval cards cannot resolve over attach, because the host drops every decision line from an attached client; they fail closed on their own timeout until a direct approval path exists (the macOS app's `decide()` writes to the bridge's stdin today).

The Claude approval socket checks the kernel peer PID and refuses callers that descend from the proxy or whose ancestry cannot be verified. A new session or process group preserves its parent chain. A process already reparented outside that chain can still present a readable nonce. Closing that residual requires an owner-authenticated decision channel. Focused tests cover the lineage classifier and ordinary socket decisions.

Each open case's fix removes its `knownOpen` entry and turns the case green.
