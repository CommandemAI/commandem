# Commandem for Windows: standalone-first plan

Planned 2026-12-01, read-only, from main. Nothing was built or run for this plan.
Supersedes the order in `orchestration/briefs/plan-commandem-windows.md` (the 2026-11-25 brief:
Part A remote client first, Part B local core gated on adoption). The seam-by-seam analysis,
agent CLI table, sandbox table and risk table in that brief still hold, and this plan cites them
rather than repeating them.

## Owner decisions, 2026-12-01 (supersede the recommendation below)

- **Architecture: native core first.** Option (b) replaces the WSL-first recommendation in section 1.
  `commandem.exe` runs natively and the Unix-only pieces are ported first.
- **No sandbox yet on Windows.** Until a Windows sandbox exists, agents run under the tool deny list
  only. That is disclosed at spawn and in every receipt. The deny list is best-effort, not a boundary.
- **Stage order.** First the native port of the Unix-only pieces (process groups and signals, PTY and
  terminals, file locks, paths, service supervision, notifications). Then a Windows sandbox design pass,
  which has started. The WSL stages in section 2 (S0 to S2, S5 to S7) are re-planned against the native
  core. S3 (desktop API) and S4 (parity shell) are unchanged and can start now.
- **Sandbox modes (later the same day):** the default stays no-admin: a Job Object plus a
  low-integrity write wall, disclosed honestly. An optional hardened mode may ask for admin once at
  install: AppContainer profiles with a loopback exemption, or a dedicated sandbox user plus an
  outbound firewall rule. The probes choose between them. Staged plan A to H is on the Mission:
  probes first (A) in the ARM64 VM with a fake agent and a no-confinement control where every escape
  must succeed, then the Job Object launcher (B), per-dimension posture on receipts plus a Windows
  deny-list corpus (C), the write wall (D), AppContainer capture (E), AppContainer agent runs only if
  probe 6 passes (F), hardened egress (G), and a non-root WSL backend (H).
- **Store:** the draft stays hidden until the standalone app works.
- **Beta canary:** approved in principle at the beta gate: criteria written first, a small sample, and
  the exact budget shown to the owner before any spend.

## Trigger and direction

- **Trigger:** owner, Admiral chat, 2026-12-01: "Re-plan Windows as standalone-first and estimate it."
  The owner expected the Windows app to work on its own like the Mac app does: its own local core
  running agents, rules, workbenches and records. Pairing to a Mac is optional, and the app is not a
  remote client that needs a Mac.
- **Related:** Mission "One layout across macOS and Windows" (`m-70701266`, now). The owner answered
  "Start the Windows layout alignment before the beta". Windows follows the macOS information
  architecture: Plan, then Bridge, then Review; Fleet; Chats; Settings.
- **Store state:** the Partner Center app draft exists and is hidden, nothing submitted
  (ID `8046b3b5-...`, publisher `CN=AD1BE067-76D7-4373-95F2-73E51D64671D`, display name Scarcrux LLC).
  The Package Identity Name is still pending.

## Claim labels

As in the 2026-11-25 brief: **Proven (repo)** is read in the tree or recorded in roadmap evidence.
**Assumed (vendor)** comes from vendor documentation and has not been verified here. **Hypothesis**
means nobody has run it. **Estimate** is a judgment, and its basis is stated.

## How the Mac app reaches its core (the shape to copy)

- **Proven (repo):** the macOS app owns no business logic. It renders `commandem stream` and runs
  `commandem <verb>` as subprocesses against the native core on the same machine (CLAUDE.md, `docs/status-and-stream.md`).
- **Proven (repo):** remote clients (the WinUI client, iOS, web) use `commandem web` over HTTPS with
  pinned pairing and the generated contract (`windows/Commandem.Client/CommandemApi.cs`, `cmd/commandem/web*.go`).
- **Consequence:** a standalone Windows app has two possible transports. One is CLI exec plus stream,
  which is the Mac shape and requires `commandem.exe` on the Windows side. The other is loopback HTTP
  to `commandem web`, which is the WinUI shape that already works. The loopback HTTP route reuses
  the pinned client, the decision contract and W3 loopback-only pairing without changes. Its gap is
  that the web API was built for the phone core, while the desktop pair needs the Plan/Mission,
  Bridge, workbench and Review surfaces. See Stage S3.

## 1. Architecture options for the Windows local core

### (a) WSL-first: Linux core in a WSL2 distro, WinUI app over loopback

- **For:** Linux already implements almost every seam that Windows only stubs: process groups,
  `/bin/sh` checks, screen terminals, flock, systemd user units and AF_UNIX peer identity. W1 made the
  whole module build and vet on Linux amd64 and arm64 (Proven, roadmap comment 2026-11-25). W2
  (lifecycle with hash-checked staging, 702 managed tests green with a fake `wsl.exe`) and W3
  (loopback-only pairing, LAN gets 403) are done (Proven, roadmap). Claude Code (bubblewrap) and Codex
  (Landlock and seccomp) have real Linux sandboxes (Assumed, vendor).
- **Against:** the user enables WSL once, which needs admin. That is the user's own OS setup, not
  Commandem elevating. Projects on `/mnt/c` are slow, and a locked-down distro has no `/mnt/c` at all,
  so Windows-native toolchains (MSBuild, .NET Framework) can't be reached from checks. WSL shuts its
  VM down when idle, so the shell has to keep it alive. Store reviewers may not have WSL (risk).
  Agent CLIs and their sign-ins live inside the distro, separate from any Windows-side install.

### (b) Native Windows core: `commandem.exe`, Unix pieces replaced

- **For:** one install with no OS feature to enable. Projects and toolchains are native. It matches
  the Mac's CLI-exec shape exactly. Store review is simplest.
- **Against:** it needs the roughly 16 N-slices (brief B.1/B.7): Job Objects, shellexec over Git Bash,
  `execpath` with PATHEXT, ACL/owner/reparse helpers, NTFS replace semantics, Credential Manager and
  DPAPI, Task Scheduler, AF_UNIX peer identity, a ConPTY term-host, `.cmd` shim injection handling,
  path normalization, MSIX unvirtualized LocalAppData, and a native e2e harness. **Sandbox honesty:**
  native Windows gives Commandem no kernel boundary it can claim today. AppContainer/LPAC breaks
  loopback to the model proxy without an admin exemption, and no agent CLI is known to run inside it.
  Windows Sandbox needs Pro and admin and is one VM at a time. Claude Code has no Windows sandbox.
  Codex's Windows sandbox is experimental (Assumed, vendor). So native unattended work means
  "deny list only, disclosed" or a refusal. The deny list is best-effort, and PowerShell, `cmd /c` and
  `wsl.exe` wrappers will leak.

### (c) Hybrid: native shell and native attended core, WSL as the sandbox for unattended work

- Native `commandem.exe` handles chat, rules, records, workbenches and attended runs. Unattended or
  sandbox-required runs go to a locked-down `commandem-sandbox` WSL distro (automount and interop
  off), which is the only real boundary available on Windows.
- **For:** this is the best end state. It installs like (b), keeps (a)'s honest boundary for autopilot,
  and fits "route, never rebuild".
- **Against:** it pays for both (a) and (b). It is not the fastest path to a standalone beta.

### Recommendation: (a) WSL-first for the standalone beta, converging on (c)

1. **Fastest honest standalone.** W1, W2 and W3 are done, and the rest is qualification and shell work,
   not a port. Estimate: about 4 to 6 weeks to a beta, against 9 to 14 weeks for native (below).
2. **The sandbox boundary is real, not claimed.** CLAUDE.md says the real boundary is the sandbox.
   Under WSL, autopilot and unattended runs get the engines' Linux sandboxes, plus a distro with no
   Windows interop. Native gives only the deny list. With (a), the beta never has to say "unattended,
   no sandbox" on Windows.
3. **Nothing is thrown away.** The WinUI shell, pinned client, decision contract, toasts and tray (A5),
   version mapping (A6) and install/upgrade matrix (A8) carry over unchanged. Native N-slices later
   slot in behind the same loopback API, as option (c).
4. **What it costs the owner's expectation:** "works like the Mac app" holds for function: local agents,
   rules, workbenches and records, with no Mac needed. It does not hold for install, which needs WSL
   enabled once, and Windows-native toolchain projects are second-class until (c). The beta discloses both.

## 2. Staged plan to a standalone beta

Verification runs on the local Windows 11 ARM64 VM (native ARM64, x64 under Prism). The native x64
sign-off runs on the owner-approved m7i.xlarge Windows Server instance with SSM access and idle
auto-stop (roadmap 2026-11-25), only in the last stage. **Unknown:** whether WSL2 runs nested in the
ARM64 VM on this Mac. S0 answers that first. If it doesn't, the x64 instance moves forward to S1 and
becomes the WSL test host. That instance must allow nested virtualization (a metal or nested-capable type).

| Stage | Delivers | Must fail first | Reuses |
|---|---|---|---|
| **S0 Re-baseline and WSL probe** | Rebuild the WinUI tree and the W2/W3 code on current main. Answer the nested-WSL question on the ARM64 VM. Record counts in `windows/VALIDATION.md`. | Preregistered: the list of what is expected to fail, written before the run | A0 to A8, W2, W3 |
| **S1 Real WSL lifecycle** | W2 against real WSL: detect, import a dedicated `commandem` distro (a pinned rootfs or a stock Ubuntu image), stage the hash-checked Linux core, start `commandem web` on loopback, keep it alive across WSL idle shutdown, stop it by birth identity | A fake-free lifecycle test on the VM (red: never run on real WSL) | W2 LocalCoreTests, WslFake |
| **S2 Linux core qualification (W0)** | Preregistered verb list in WSL2: add, status, health, doctor, chat with the fake, autopilot with the fake, queue, runner, kill, checks, workbench take/land, roadmap, receipts, terminals (screen), systemd user units. Fix what fails. | The preregistered expected-fail list | W1 portability CI |
| **S3 Desktop API coverage** | Close the gap between the web API (built for the phone core) and the desktop IA: Mission pages, Bridge tiles, workbenches, Review and receipts, settings and policy. Generated contract for each, and one schema per route in `contract/`. | A contract test per new route (red before the route exists) | A4 decision contract, C# generator |
| **S4 Desktop parity shell** (`m-70701266`) | WinUI app restructured to the macOS IA (Plan, then Bridge, then Review; Fleet; Chats; Settings) on shared `contract/vocab.json` labels. "Local" becomes the default connection, and "Paired Mac" is optional. Scrolled regions render as one document (RichTextBlock), per the render doctrine. | A label-parity test against vocab.json (red today, because Windows has no IA of its own). UIA snapshot per screen. | P2WorkspaceView, Credential Locker, pinning |
| **S5 Agents in the distro** | Install and sign-in flows for Claude Code and Codex inside the distro, with agent-accounts mapping. Gemini interactive only. Antigravity refused. Fake-engine verified first. | A fake that requires its sign-in file: red without the flow | `internal/agentcapabilities` matrix |
| **S6 Sandbox distro and posture (W5)** | `commandem-sandbox` distro with automount and interop off. `agents.PostureFor` gains a platform input. Receipts say what enforced the run. Unattended runs refused outside the sandbox distro. `wsl`/`wsl.exe` added to the hard floor for Windows-side tools. | A fake agent reading `/mnt/c` and running `cmd.exe` must fail in the sandbox distro (red in the default distro). A golden policy corpus with byte-identical decisions on darwin and linux. | Brief B.3, B.5 |
| **S7 Notifications and terminals (W4, W6)** | Notify surface `windows_shell` under WSL, toasts via A5; "Open in Windows Terminal" for screen sessions | Notify-surface test with `WSL_DISTRO_NAME` (red); exact quoted attach line (red) | A5 tray and toasts |
| **S8 Package, beta gate** | MSIX with the Store identity, the Linux core payload in the package (hash-pinned), A6 version mapping, A8 matrix re-run, A9 native x64 on the EC2 instance, `make`-style Windows CI job (A10). Then a **paid real-engine canary in WSL**, owner-approved, criteria written first, small sample. Disclosures in releases.json and known-limitations. | A10 planted break; site-verify on the beta entry; clean-snapshot install without a cert import | A6, A7, A8, A10 |

**Parallelism:** S0 gates S1 and S2 (they share the VM). S3 and the logic half of S4 start on day 1,
in Go and C# that are file-disjoint from S1 and S2. S5 and S6 follow S1. S7 follows S1. S8 is last.
Reserved files: S6 touches `internal/agents/engine_posture.go`, so it needs the coordinator's lane.

## 3. Estimate

**Basis (Estimate):** on 2026-11-25, lanes cleared A0 to A8 plus W1 to W3, about ten stages, in one
day of calendar time. The limits were the serialized VM and landing, not authoring. Today's
throughput is up to 3 build lanes, with Codex headroom, the VM serialized and landing by batch
through the coordinator.

| Stage | Agent-days | Calendar (3 lanes, VM serialized) | Confidence |
|---|---|---|---|
| S0 | 0.5 to 1 | 1 to 2 days | High |
| S1 | 2 to 4 | 3 to 5 days | Medium (real WSL never exercised) |
| S2 | 3 to 6 | 3 to 6 days (parallel with S1 after S0) | Medium |
| S3 | 5 to 10 | 1 to 2 weeks (parallel from day 1) | **Low**: API gap size unmeasured |
| S4 | 8 to 15 | 2 to 3 weeks (parallel, UIA on VM) | **Low**: largest UI surface |
| S5 | 2 to 4 | 3 to 5 days | Medium (vendor CLIs in WSL assumed) |
| S6 | 3 to 5 | 1 week (reserved lane) | Medium |
| S7 | 1 to 2 | 2 to 3 days | High |
| S8 | 3 to 5 | 1 week, plus Store certification of 1 to 3 business days (Assumed, vendor) | Medium |
| **Total** | **28 to 52 agent-days** | **4 to 6 weeks to a hidden-listing beta** (~60% confidence), **8 weeks** at the 90% bound | |

**Native route for comparison:** the same S3/S4/S8 work plus about 16 N-slices
(25 to 40 agent-days more). Calendar is **9 to 14 weeks**, and the product still has no kernel
sandbox for unattended work.

**Biggest unknowns, largest first:**
1. **Desktop API gap (S3) and parity shell (S4):** never sized. Measure first: diff the verbs the
   macOS app runs against the routes `commandem web` serves. This is S3's first hour.
2. **Nested WSL2 on the ARM64 VM:** if it is unavailable, the WSL test host is EC2, at a cost
   (instance hours, needs owner approval) and with network-latency-bound iteration.
3. **Real agent CLIs in WSL on ARM64:** the Claude Code ARM64 Linux build and sign-in flow have not
   been verified here.
4. **Store review of a WSL-dependent app:** reviewers may not have WSL. Test notes, a demo video and
   a functional "WSL not enabled" onboarding screen reduce the risk.
5. **Landing bandwidth:** the coordinator merges batches, and VM windows contend with other lanes.

## 4. What changes for the Store

The listing is the same draft either way. What changes is when it becomes visible and what it is called.

- **Hold hidden until standalone works (recommended).** Submit the hidden listing only at S8. The
  listing's first public version is the standalone app. This avoids a "requires a Mac" first impression,
  avoids the review risk of an app reviewers can't exercise without a paired Mac, and puts one name on
  one product. Cost: nothing ships on Windows for 4 to 6 weeks.
- **Ship a labeled companion first.** Submit the existing remote client now as "Commandem
  (requires a Mac)" under the same identity, and upgrade it in place to standalone at S8. Same-identity
  upgrades keep the Locker token (Proven, A8 on ARM64). Cost: certification risk ("app must be
  functional" without a Mac), a public first impression that contradicts the direction, and a second
  release cycle to run during the build.
- Either way, the Package Identity Name is still needed from Partner Center, and Trusted Signing
  stays undecided (a Store-only release may skip it).

## 5. Owner decisions

1. **Core architecture:** WSL-first, converging on hybrid (recommended) / native-first / hybrid from day one.
2. **Store timing:** hold hidden until standalone (recommended) / ship labeled companion now.
3. **WSL test host if nesting fails on the ARM64 VM:** EC2 nested-capable instance early (approval, cost) / buy an x64 mini PC.
4. **Real-engine canary in S8:** approve a small paid sample with written criteria when S8 arrives (recommended), or fake-only beta.

## Proven versus assumed

- **Proven (repo/roadmap):** W1, W2 and W3 done; A0 to A8 on ARM64; the Store draft and publisher identity; the Mac app's CLI-exec plus stream shape.
- **Estimate:** every number in section 3.
- **Assumed (vendor):** agent CLI and sandbox behavior on Windows and in WSL; Store certification time.
- **Unknown:** nested WSL on the VM; the size of the desktop API gap.
