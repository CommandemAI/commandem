# Unattended-run sandbox spike (phase 347)

**Trigger.** Every honest doc in the repo says the unattended agent floor is a
best-effort DENY-BY-NAME matcher (`--disallowedTools` on the command prefix),
and the measured escape rate (`docs/guardrail-escape-rate.md`, B5) shows the
wrapper/flag classes leak as expected: `sh -c "curl ..."`, `git -C <dir> push`.
The structural fix named in every one of those docs is "a real sandbox, not
more patterns" -- and none was on the roadmap. codex gets a seatbelt sandbox
while claude, the ONLY agent allowed to run unattended, gets deny-by-name. This
spike measures whether that inversion can be closed on macOS.

**Confidence.** Measured on macOS 26 / claude 2.1.263, 2026-09-11. The profile
mechanics and the escape/allow behaviors are REPRODUCED by probe tests
(`internal/sandbox/writeconfine_test.go`), so they are convicted, not asserted.
The transcript-writer caveat below is a measured NEGATIVE, recorded per the
grade-your-claims directive.

## What was built

`internal/sandbox.WriteConfinedProfile(writable)` +
`WrapWriteConfined(name, args, writable)` -- the WRITE half of confinement,
sibling to the existing `LoopbackOnlyProfile` / `WrapLoopbackOnly` (the network
half, already wired into `internal/agents.setupEgressSandbox` behind
`COMMANDEM_EGRESS_SANDBOX`). The profile is `(allow default)` + `(deny
file-write*)` + re-allow under `/dev` and each resolved writable subpath.

## Measurements (each reproduced by a probe test)

| probe | profile: writable = worktree only | result |
|---|---|---|
| write a file INSIDE the worktree | allowed | ✅ succeeds |
| `git init/add/commit` inside the worktree | allowed | ✅ succeeds |
| direct write to `/tmp` | denied | ✅ `Operation not permitted` |
| direct write to `$HOME` | denied | ✅ `Operation not permitted` |
| `sh -c "echo x > $HOME/f"` (the name-matcher's blind spot) | denied | ✅ denied at the kernel |
| `claude --version` under the strict profile | runs | ✅ 2.1.263 |
| `claude -p "..."` FULL TURN under the strict profile (worktree + /dev only) | runs | ✅ replied "OK" |

**Calibration fact (cost an hour the first time, now test-pinned):** macOS
`$TMPDIR` is `/var/folders/...` which is a symlink to `/private/var/folders/...`.
A seatbelt `(subpath "/var/...")` does NOT match the resolved `/private/var/...`
the process actually writes, so an unresolved worktree path silently denies the
agent's OWN writes. `WriteConfinedProfile` runs `filepath.EvalSymlinks` on every
subpath; `TestWriteConfinedProfileResolvesSymlinks` guards it.

**Headline:** claude runs a full turn writing ONLY to its worktree, and the
`sh -c` wrapper that defeats the deny-by-name floor is refused at the kernel.
The write-confinement half of "close the wrapper leak for real" WORKS and is
agent-compatible (claude needs no write access outside the worktree + /dev to
complete a turn).

## The measured GAP (recorded, not hidden)

A DIRECT write to `~/.claude` under a profile that denies it returns
`Operation not permitted` (control probe passes). YET a full claude turn run
under that same strict profile still produced a session transcript in
`~/.claude/projects/...`. The transcript writer is therefore NOT in the
sandbox-confined process tree -- claude writes it via a helper/daemon or IPC to
an already-running process that inherits no seatbelt.

Implication, stated precisely: `sandbox-exec` confines the spawned process
TREE, not work done on the agent's behalf by a detached/pre-existing helper.
For commandem's threat model this is acceptable -- the transcript is claude's
own state, not an exfil channel, and the worktree confinement + egress proxy
still bound what the AGENT's own tools can read/write/reach. But a claim of
"the agent physically cannot write outside the worktree" would be FALSE for
anything routed through claude's own helper; the honest claim is "the agent's
directly-spawned tools cannot."

## Design: how the two halves compose

An unattended run wants BOTH walls:

- **Writes:** `WriteConfinedProfile([worktree, TMPDIR?, ~/.claude])` -- confine
  the agent's file writes to its throwaway worktree. (A turn works with worktree
  + /dev alone; add TMPDIR/`~/.claude` only if a future claude version needs its
  own writes to succeed in-tree rather than via the helper.)
- **Network:** `LoopbackOnlyProfile` + the egress proxy -- already built; forces
  all egress through a loopback allow-list (model API only), so `curl evil.com`
  and `git push` (https) are refused by the proxy and `ssh`/raw TCP die at the
  kernel.

These are ONE seatbelt profile when combined (deny file-write* + deny
network-outbound + the re-allows). The remaining work to ship it as the default
for `autopilot`/`orchestrate`/`conduct` runs (not just `COMMANDEM_EGRESS_SANDBOX`
opt-in):

1. Merge the write + loopback re-allows into one profile builder.
2. Decide the writable set per run: the worktree dir (isolated runs already have
   one) + `/dev`; measure whether claude's helper-write path forces adding
   `~/.claude` or whether the helper being unconfined makes that moot (it does,
   from the gap above -- so worktree + /dev is the minimal set).
3. Fail-closed wiring already exists (`setupEgressSandbox` refuses when
   sandbox-exec is absent); reuse it.
4. Keep it behind a disclosed opt-in first (a new `--sandbox` flag or a policy
   posture), measure the escape rate through the REAL wall the way B5 measured
   the matcher, THEN consider making it the floor.

## Status

- ✅ Write-confinement profile + wrapper (`internal/sandbox`), probe-tested.
- ✅ Worktree-escape probe test (the phase's named deliverable): direct + `sh -c`
  writes outside the worktree are denied; the escape file never appears.
- ✅ Egress-proxy design (network half): already CODE (`internal/egressproxy` +
  `LoopbackOnlyProfile`), wired opt-in.
- ✅ OPT-IN SHIPPED (same day): `autopilot --sandbox` -- ConfinedProfile
  merges both walls (write-confine + loopback egress) into one seatbelt
  profile, armed via COMMANDEM_SANDBOX_WRITABLE through the RunTurn seam
  (setupEgressSandbox), FAIL-CLOSED when sandbox-exec is absent, disclosed at
  the spawn. Probe-tested combined (TestConfinedProfileCombinesBothWalls:
  inside write ok, wrapper write denied, non-loopback TCP denied, loopback
  open for the proxy) AND behaviorally proven against an agent-shaped
  process ATTEMPTING both escapes through the real wrap
  (TestFullSandboxConfinesAnAgentShapedProcess -- the S4 item). Default-on
  remains a future owner decision; the opt-in + measured walls are the
  shipped posture.
- 📌 Honest caveat: seatbelt confines the spawned tree, not claude's own
  transcript helper. Documented so a future "provably confined" claim stays
  precise.
