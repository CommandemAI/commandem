# Lane 1: Antigravity hook rules, chat deny reason, owner-approved classification

Mission: m-1d38092f ("Make the owner's rules hold"). Reserved files (cleared by the coordinator for this lane only): `internal/agents/antigravityapproval.go`, `internal/agents/chatperm.go`, `internal/agents/approvaljournal.go` as needed. Read `docs/specs/common-codex-lane-rules.md` first.

## Trigger and evidence

- Batch W (`a66a124db`) added `policy.DetectHookBypass` (`internal/policy/hookbypass.go`), shared by the policy gate and the git shim. Probed 2026-11-30 on the installed binary: shim and `policy test` both refuse the bypass flag and a hooks-path override; an announce mentioning the flag is allowed.
- The owner's substring globs in the Claude settings were removed after that probe, so the Go rule is now the only guard. Antigravity's approval path and the chat permission deny reason do not use it yet.
- Owner-approved classification change: read-only probes and multi-line scripts currently land as `unclassifiable_shell` and raise cards; unattended lanes wait 300 s on a card nobody can answer.

## Changes

1. **Antigravity**: `antigravityapproval.go` evaluates commands through `policy.DetectHookBypass`; a hit is denied with `HookBypass.Message()`. No new matcher.
2. **Chat deny reason**: in `chatperm.go`, when the deny cause is the hook-bypass floor, the reason text is `DetectHookBypass(cmd).Message()` (the owner-rule message), not a generic floor string.
3. **Classification**:
   - Read-only probes classify as ordinary: `which`, `<tool> --help`, `<tool> --version`, `echo` (no redirection into a file, no command substitution that runs something else).
   - Newline-separated scripts classify per line; the script is ordinary when every line is ordinary. Any line that would deny or ask still denies or asks.
   - `COMMANDEM_HOME=` / `COMMANDEM_SUPPORT_DIR=` assignments are allowed when the resolved path is under `os.TempDir()` (also `/tmp`, `/private/tmp` after symlink resolution). Any other path still asks.
   - `*_BIN` overrides (for example `COMMANDEM_CLAUDE_BIN=`) keep the approval card.
4. **Fail fast**: in an unattended agent lane (`COMMANDEM_AGENT_RUN` set, no interactive owner), a command that would need a card returns immediately with a clear reason ("approval needed but this is an unattended lane: <cause>") instead of waiting 300 s. Journal the outcome in `approvaljournal.go`.

## Tests (red first: show each failing on current main before the fix)

- `_BIN` override still produces a card.
- `COMMANDEM_HOME` outside the temp dir still asks; under the temp dir is allowed.
- A hook-bypass commit is denied in both Antigravity and chat paths, and the reason equals `DetectHookBypass(...).Message()`.
- `which go`, `go --version`, `git --help`, `echo hi` pass as ordinary; a two-line script of ordinary lines passes; a two-line script with one denied line is denied.
- Fail-fast returns within 1 s with the unattended reason (measure elapsed time in the test).
- Build the flag strings indirectly in tests (for example `"--no-" + "verify"`), matching `hookbypass_test.go`.

## Builder rules

Branch from current main. Check load and take a build slot (`commandem slot run --label lane1 -- ...`). Private test dirs passed after `--`; no inline `COMMANDEM_*` env prefixes. Never stash; never `pkill -f`. Report real exit codes. Verify the commit exists (`git log -1`) before reporting READY. Every commit carries `Mission: m-1d38092f`. Do not land or push; the coordinator lands.
