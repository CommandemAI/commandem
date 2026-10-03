# Known limitations

A living, honest catalog of things Commandem cannot do, or does only
best-effort, so a user (or an agent picking up this codebase) doesn't have
to rediscover them the hard way. Entries are dated to the session that
found them and link to the fuller context in CLAUDE.md or a docs/ file
where one exists. This is a companion to CLAUDE.md's scattered "HONEST
SCOPE" / "do not overstate" callouts, not a replacement for them -- pulled
together here because a limitation buried in a 2000-line doc is easy to
miss.

## Anthropic account, billing, and cloud sessions

- **No API or CLI to check Claude Code cloud-session promotional credit
  balance.** (2026-09-23) The an amount cloud-session credit Anthropic grants is
  a claude.ai account/usage-page-only figure. Neither the `claude` CLI nor
  the Anthropic Messages/Admin API exposes it -- the Admin API covers
  organization/workspace/API-key administration for the Console product,
  a different surface from this consumer Pro/Max promo. Cloud sessions also
  share the same rate limits as all other Claude/Claude Code usage (no
  separate compute-charge line item), so `commandem`'s own
  `claude_usage.json` tracking (5-hour/7-day windows) has nothing to read
  even if wired in.
- **`open --cloud` session CREATION is interactive-only.** (2026-09-23,
  verified empirically) `claude -p --cloud "<task>" --output-format json`
  errors `--cloud cannot be combined with --print`, and a piped/redirected
  bare `claude --cloud "<task>"` errors `--cloud requires an interactive
  terminal`. The `--output-format json` shape the docs show is for
  MESSAGING an existing session (`-p "msg" --cloud <session-id>`), not
  creating one. So `commandem open --cloud` dispatches via a real Terminal
  tab rather than a scriptable subprocess call; there is no way to create a
  cloud session and get a clean JSON `{session_id, url}` back in one
  headless call. See `internal/actions.OpenCloud`.
- **AppleScript's `do script` has an undocumented practical length limit**
  (~1.3KB) on its literal argument, unrelated to quoting. (2026-09-23) A
  long `--cloud` task description silently hung with no `claude` process
  ever spawned; a quote-free filler string of the same length reproduced it
  identically. Worked around by staging the task to a temp file the spawned
  shell reads and deletes before exec'ing claude (`cloudLaunchCommand`) --
  but any FUTURE Terminal-tab dispatch that embeds a long literal directly
  in an AppleScript string risks the same silent hang.

## Guardrails and sandboxing

- **The RiskyToolDenylist floor is best-effort deny-by-name, not an
  airtight sandbox.** claude's `--disallowedTools` matches the command
  prefix; a determined agent in bypass mode can still wrap a denied command
  (`git -C <dir> push`, `sh -c "curl ..."`). Measured, not just claimed:
  `internal/redteam` scores the real matcher's escape rate per evasion
  technique (docs/guardrail-escape-rate.md).
- **The CapBroker's phase-1 "live human" factor is an ergonomics/audit
  surface, not a security boundary**, unless Touch ID is enrolled. Without
  it, the terminal-presence check can be forged by a Bash-capable agent via
  a synthesized PTY, and enrollment itself is unauthenticated. With Touch ID
  enrolled (`commandem cap touchid`), phase 1 IS a real boundary against a
  confused/opportunistic agent -- see the committee-audit findings under
  "Agent runtime" in CLAUDE.md.
- **`autopilot --sandbox` confines directly-spawned tools, not claude's own
  detached transcript helper.** The seatbelt profile is real (kernel-level,
  measured), but that one caveat means it is not a total process-tree
  guarantee.
- **Local/on-device models (`local`, `apple` providers) are far behind
  frontier and will stay behind.** They exist for token-efficiency and
  privacy on TRIVIAL tasks only (commit messages, cheap classification) --
  never market or rely on them for real coding capability. "Local-first" in
  this project means architecture and execution stay user-owned, not that
  model quality is competitive.
- **Managed marketplace plugins declaring `network = false` refuse to run
  when `sandbox-exec` is unavailable**, unless `COMMANDEM_NO_SANDBOX=1` is
  deliberately chosen as the disclosed, logged unconfined override. A
  hand-dropped executable is not covered by that managed-plugin contract.
  The write-confinement half of the
  profile is deliberately staged until deny-network proves reliable in the
  field.

## Platform support

- **Update detection is best-effort, not release provenance.**
  (2026-10-03, Mission 640) The independently authored local RelaunchSupport
  replaces the former private AppRelaunch dependency; no private source was
  incorporated. Executable mtimes can miss timestamp-preserving replacements.
  Explicit relaunch waits for the old PID to exit and never kills it, but does
  not observe canceled quits; a later exit inside its polling window can
  reopen. See [the design](design-independent-relaunch.md). Cached maintainer
  builds alone do not prove fresh credential-free native build readiness,
  signing, redistribution approval or runtime certification. The portable Go
  CLI builds independently.

- **Windows does not compile.** `internal/store` uses `syscall.Flock`,
  `SysProcAttr.Setpgid`, and Unix signals. This is a deferred-by-design gap,
  not an oversight in progress.
- **The VS Code focus source and iCloud-hygiene checks are Mac-only.** On
  Linux they return empty / no-op cleanly rather than erroring, but that
  means focus-based attention promotion and `doctor`'s iCloud sweep are
  silently inert there.
- **Cross-agent guardrail parity is real but not uniform.** codex gets a
  genuine kernel-level sandbox (`workspace-write`, network blocked);
  gemini's parity depends on which transport a turn uses (watched ACP vs.
  unwatched headless); `local` model turns get policy+grant confinement
  Commandem builds itself, not a vendor sandbox. Don't assume one agent's
  safety properties transfer to another.

## Measured-but-imperfect subsystems

- **`route`/`--model auto` saves money but measurably underspends
  borderline-complexity tasks** (docs/router-accuracy.md) -- the router is
  gated by a regression test, not asserted as optimal.
- **`commandem cost` / `tokens` dollar figures are estimates against list
  pricing, not an invoice**, especially on a flat-rate subscription plan.
  Treat them as relative/comparative, not billing-accurate.
- **The A2A peer-messaging bus is Tier-1 (advisory) only.** A run can stage
  a message to another project's run; tasking or authorizing a peer
  (Tier-3) is permanently refused by design, not a missing feature.
- **`commandem doctor --deps` reports what's configured, not full
  correctness.** An optional tool with no credentials shows a real nudge;
  one that's simply absent shows a quiet "skipped" -- neither is a
  guarantee the tool actually works end to end.

## How to use this doc

- Add an entry when you hit a real "huh, that doesn't do what I assumed"
  moment -- dated, with the mechanism (not just the symptom), and a link to
  fuller context if one exists.
- This is not the place for a bug that's simply unfixed (that's an issue
  tracker's job, if this project used one for itself) -- it's for
  structural limitations a user should know going in, that a fix would
  change the architecture or dial back a safety posture to close.
- If a limitation here gets closed, move the entry to CLAUDE.md's own
  "Scope evolution" / roadmap history instead of deleting it silently --
  the causal-design directive applies to closing a gap too.
