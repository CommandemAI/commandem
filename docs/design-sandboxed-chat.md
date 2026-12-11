# Design: sandboxed interactive chat in every mode

Status: design only, no code changed. Mission: Sandboxed chat.

## Trigger and decision

Owner decision 2026-12-05 (one sandbox policy for all agents):

1. Every mode, including Full auto, runs the agent inside an OS sandbox whose
   writable roots are the project, the Commandem support folder,
   `~/Code/worktrees` and temp. Full auto removes approval prompts only;
   Commandem's gate, floor and owner rules still decide each tool call.
2. YOLO uses the agent's native no-approval mode. It drops the sandbox only
   when a separate explicit "YOLO: no sandbox" setting is on (default off).
3. One uniform spawn disclosure for every agent: mode, sandbox (profile and
   roots, or NONE) and gate.

What a sandbox can claim: the macOS Seatbelt profile (or an engine's native
sandbox) is the boundary. The tool deny list is best effort: a wrapped
command can slip it. Nothing in this design claims more than the profile
enforces.

## What exists today (read 2026-12-11, main `10a4d320d`)

Claude chat already runs confined on macOS by default, in every mode:

- `agents.PrepareClaudeChatSandbox` (`internal/agents/claude_chat_sandbox.go`)
  builds a `claudeChatSandbox` profile: writable roots, read denials
  (including other chats' scratch), write-protected paths (`.git` entries,
  protected files), and network posture `off` (model hosts only through a
  per-chat authenticated proxy), `allowlist` or `open`.
- `spawnClaudeAttempt` (`internal/agents/chat.go` ~1765) wraps the `claude`
  argv with `sandbox.WrapWithApprovedSockets`. A confined launch without a
  watched PreToolUse approval hook is refused.
- If Seatbelt is unavailable on macOS the launch is refused ("Claude chat
  requires macOS Seatbelt"), never silently unconfined.
- The owner lift is `policy.toml` `[claude_sandbox] mode = "off"` (global or
  per project), read by `policy.SnapshotClaudeSandbox`, audited before spawn
  (`appendAuditStrict`; an unauditable lift is refused) and disclosed with
  `claudeChatLiftNotice`.
- Spawn disclosure: `claudeSandboxDisclosure` (profile
  `seatbelt-write-confined`, roots, gate label) plus the network and scope
  notices.

## Gaps against the decision

| Gap | Today | Required |
|---|---|---|
| G1 Lift is mode-blind | `mode = "off"` unconfines Claude in any mode, including default and Full auto | Unconfined only in YOLO and only with the explicit "YOLO: no sandbox" setting |
| G2 Non-macOS is silent | `PrepareClaudeChatSandbox` returns early on non-darwin with no profile and no notice | Refuse, or run on the tool floor with a disclosed `sandbox: NONE (no native sandbox on this OS)` |
| G3 Tester default | "Sandboxed" is offered to testers but no code path was found that maps it to a mechanism (not located in this pass) | The tester default resolves to the Seatbelt profile on and gate live, and the app shows the same disclosure |
| G4 Shared disclosure not used by every agent | `sandbox.SpawnDisclosure` and its `Notice()` (`internal/sandbox/spawndisclosure.go`) already exist and are used by Claude chat (`claudeSandboxDisclosure`) and Antigravity (`antigravity.go:36`, `antigravity_worker.go:94`). The other engines (Codex, Gemini, Grok, Local, Goose, Muse, ACP custom) do not emit it | Every engine emits a `SpawnDisclosure` through `Notice()` |
| G5 Other agents | Not re-verified in this pass, except Gemini Full: it runs `--yolo` with no Commandem approval gate, inside Commandem's Seatbelt via the launcher, plus a per-launch `--policy` file of deny and ask rules as a secondary wall (`geminifullwall.go:3-10`). Each other engine's posture per mode must be read before implementation | Per agent: native sandbox or Commandem Seatbelt wrap in every mode; flag agents whose CLI cannot be confined |

## Design

### Posture resolution: reuse `sandbox.SpawnOptions.Select`

`sandbox.SpawnOptions.Select()` (`internal/sandbox/spawndisclosure.go`)
already selects the posture: it refuses a launch when confinement is
unavailable, and it allows an unconfined launch only when `YOLO` and
`AllowUnconfinedYOLO` are both set on a watched interactive run with an
independent approval gate (never plan mode or an agent run). It returns the
`SpawnDisclosure`. Antigravity's worker already calls it
(`antigravity_worker.go:102-114`); Claude chat builds its disclosure directly
without calling `Select`.

The design reuses `Select` as the single source of truth and adds no second
posture function:

- Claude chat fills `SpawnOptions` and calls `Select` at spawn.
  `ConfinementAvailable` comes from the Seatbelt probe;
  `AllowUnconfinedYOLO` comes from the explicit YOLO no-sandbox setting.
- `[claude_sandbox] mode = "off"` becomes that setting's legacy spelling:
  it maps to `AllowUnconfinedYOLO`, so it has effect only when `YOLO` is
  also set. In any other mode `Select` keeps the sandbox, and the spawn
  notice says the lift was ignored. This is the behavior change the owner
  decided on 2026-12-11.
- A host with no native sandbox (G2) is a refusal under today's `Select`.
  If a floor-only fallback is wanted on non-macOS hosts, it is an explicit
  new `SpawnOptions` field disclosed as `Sandbox NONE`, never a silent path.
- The tester default ("Sandboxed") was not located in code in this pass. It
  should map to `Select` with confinement on and network `off`.

### Where the change lands

- `internal/policy`: the explicit YOLO no-sandbox key (additive field) and
  its mapping from the legacy `mode = "off"`, with tests. Not reserved.
- `internal/sandbox`: extend `SpawnDisclosure.Notice()` (and `Select` only if
  a floor-only option is added). No new formatter. Not reserved.
- RESERVED, coordinator approval needed: `internal/agents/claude_chat_sandbox.go`
  (fill `SpawnOptions` and call `Select` instead of `setting.Lifted()`; the
  non-darwin branch), `internal/agents/chat.go` (`spawnClaudeAttempt` uses the
  `Select` result; disclosure emit), and the per-agent launchers for G5
  (`internal/agents/agentproxy.go`, `geminifullwall.go`, `antigravity.go`).
- Swift: the chat header renders the disclosure line from the hello event
  (no new logic; the shell only renders).

### Disclosure

At spawn, one line in the chat and in the spawn receipt, same fields for
every agent:

`Mode <mode> · Sandbox <profile> (writes: <roots>; network: <posture>) · Gate <live|off>`

or `Sandbox NONE (<reason>)`. A lift, a fallback to the floor and an ignored
lift each add one sentence saying why. The chat header shows a compact badge
(Sandboxed / Floor only / Unsandboxed) whose hover text is the full line.

### Failure modes

| Case | Behavior | Disclosed as |
|---|---|---|
| Seatbelt missing on macOS | refuse to start | error naming sandbox-exec |
| Non-macOS host (Claude) | floor-only, gate live | `Sandbox NONE (no native sandbox on <os>)` |
| Sandbox blocks a needed tool (ssh, a write outside roots) | the tool fails; the chat shows the denial (egress denials already reported via `netDenied`) | denial line with the path or host; remedy names the setting (`network = "allowlist"`, `commandem push`) |
| Engine without a native sandbox and no Seatbelt wrap | floor-only | `Sandbox NONE (engine has no sandbox)` |
| Lift set outside YOLO | ignored, stays confined | `sandbox lift ignored: only YOLO can run without a sandbox` |
| YOLO with `yolo_no_sandbox` on | unconfined, audited first; unauditable lift refused | `Sandbox NONE (owner: YOLO no sandbox)` |

Fallback to the floor never happens silently and never upgrades a refusal
into a run on macOS: if Seatbelt is expected and absent, the chat does not
start.

## Red-first test plan

Each check must fail on the unchanged repo first.

| Check | Fails today because | Home |
|---|---|---|
| T1 Lift ignored outside YOLO: Claude chat with `mode="off"` in default or Full auto still spawns confined | the lift is mode-blind (`Lifted()`), and Claude chat does not call `Select` | `internal/agents` (reserved) plus `internal/policy` (`claude_sandbox_test.go`) for the mapping |
| T2 YOLO plus `yolo_no_sandbox` is the only `unconfined-yolo` | key does not exist | `internal/policy` |
| T3 Non-darwin Claude chat is `floor-only` and the hello disclosure says `Sandbox NONE` | prepare returns ctx with no notice | `internal/agents` (reserved; table test with GOOS seam) |
| T4 Effect: a write outside the roots fails under Full auto, succeeds only in YOLO with the setting | lift unconfines Full auto | `internal/agents` sandbox integration test (darwin, fake claude via `COMMANDEM_CLAUDE_BIN`) |
| T5 Every engine emits `SpawnDisclosure`: Codex, Gemini, Grok, Local, Goose, Muse and ACP custom spawns carry it in the hello | today only Claude chat and Antigravity emit it | `internal/agents/modecontract_test.go` (reserved package) |
| T6 Tester default maps to `confined`, network `off` | no mapping found | `internal/policy` and a Swift prefs test (throwaway defaults suite) |
| T7 Header badge renders Sandboxed / Floor only / Unsandboxed from the hello | no badge | Swift snapshot case |

Each security check also gets a planted-bug control (for example, make the
posture honor the lift in Full auto and confirm T1 and T4 go red).

## Owner decision (2026-12-11)

The sandbox lift works only in YOLO mode, and only with the explicit
"YOLO: no sandbox" setting. In every other mode `[claude_sandbox] mode =
"off"` is ignored, the chat stays confined, and the spawn notice says the
lift was ignored. No transition release keeps the old any-mode lift.
