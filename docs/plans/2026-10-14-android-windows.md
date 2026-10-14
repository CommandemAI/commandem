# Android + Windows plan (2026-10-14)

Scope: ANDROID and WINDOWS only, per the planning brief. Decisions already made
and NOT re-litigated: no native Android app (Mission 799, decided 2026-10-14);
the web client (Mission 805, "now", owned by a separate agent writing
`docs/design-web-client.md`) is Android's actual client. This doc does not
propose web-core Missions (shell, chat streaming, roadmap, pairing UI, install
plumbing in general) -- it proposes what makes Commandem's Android and Windows
reach *first-class* given those decisions, and reports back honestly on TWA/Play
and on a staged Windows path. Existing Windows Missions in flight (586, 587,
588, 590) are referenced, not duplicated; where my research sharpens or
sequences an existing Mission's own stated sub-tasks, I say so explicitly
instead of proposing a rival Mission for the same work.

All external claims below are dated web research from 2026-10-14 (this
session); representative source URLs are cited per claim. All internal claims
cite exact file paths, and several were confirmed by reading current source,
not by trusting docs/ alone (see Mission 2 and Mission 4, each of which found
something docs/windows-port-seams.md and the push-notification code did not
previously record).

---

## Ranked by value

1. **Decide against Google Play / TWA listing and document the N-origin mismatch** (Android, now, XS)
2. **Fix Windows' state-dir path and the four-package vet/test-compile gap** (Windows, now, XS)
3. **Ship Android-native PWA affordances: Share Target, shortcuts, install criteria** (Android, next, S)
4. **Make Android push delivery Doze-aware and fix the stale "Polaris" push title** (Android, next, S)
5. **Verify and polish the web client as Windows' first-class installable PWA** (Windows, next, S)
6. **Diagnose Android/Tailscale pairing failures with on-device connectivity checks** (Android, next, S)
7. **Give Windows real agent execution: ConPTY + Job Objects spawn/stream/kill** (Windows, later, M)
8. **Bake off Tauri vs WinUI 3 for a native Windows shell and prototype the winner** (Windows, later, M)
9. **Build Windows notification, credential, and Task Scheduler service bridges** (Windows, later, M)

Rationale for the ranking: the two XS items are nearly-free decisions/fixes
that either prevent wasted future effort (#1) or unblock Windows CI-grade
verification and fix a real wrong-path bug (#2). The three Android "next"
items (#3, #4, #6) are the concrete, evidenced answer to "make Android
first-class anyway" and are all cheap relative to a native app. #5 is the
single highest-leverage Windows item because it requires **zero** Windows
Go-core work -- it rides Mission 805 for free and gives Windows users a real
client months before native work could. #7-#9 are the deferred native-Windows
path, correctly sequenced after the owner's own stated "after v1.0" plan
(Mission 586's trigger text) and ordered by what blocks what.

---

## Android

### Decide against Google Play / TWA listing and document the N-origin mismatch
- status: now
- estimate: XS
- surface: android
- why: The brief asked to "think this through honestly." A Trusted Web
  Activity binds ONE canonical origin's `/.well-known/assetlinks.json`
  (package name + SHA-256 signing cert fingerprint) into the APK at build
  time -- confirmed by reading Android's own docs: "Android queries the
  corresponding websites for the Digital Asset Links file at
  `https://hostname/.well-known/assetlinks.json`" (developer.android.com/
  training/app-links/verify-applinks, fetched 2026-10-14). Commandem's web
  server is explicitly NOT one fixed origin: CLAUDE.md documents it as
  "bound to Tailscale MagicDNS else `<host>.local:7375`" (Mission 380's own
  text), and every self-hoster's Mac has a *different* tailnet hostname
  (`<name>.<tailnet>.ts.net`) or `.local` address. A single published TWA
  APK can assert ownership of exactly one origin; Commandem has as many
  origins as there are installs. That structural mismatch, not a
  verification-mechanism detail, is the real blocker -- it would require a
  distinct signed APK per user (defeating "list on Play"), or relaxing to a
  Custom Tab wrapper with a URL bar, which is just a worse version of the
  installable PWA Commandem already ships. Two supporting, secondary facts
  (also real, also researched 2026-10-14): Digital Asset Link verification
  IS actually device-based today (Chrome/Android itself fetches and caches
  the file at first use, not a Google crawler -- developer.android.com/
  training/app-links/verify-applinks), and Tailscale CAN issue a real
  publicly-chain-trusted Let's Encrypt HTTPS cert for a `*.ts.net` MagicDNS
  name via `tailscale cert` (tailscale.com/docs/how-to/set-up-https-
  certificates, fetched 2026-10-14) -- so the HTTPS/cert requirement is NOT
  what kills TWA; the N-origin mismatch is. A personal Google Play
  developer account (what this project would use, distinct from the Apple
  Commandem LLC path in Mission 520) created after 2023-11-13 additionally
  requires a closed test with >=12 testers opted in continuously for 14
  days before ANY production listing (multiple 2026 sources agree, e.g.
  testerscommunity.com/blog/google-play-12-testers-policy,
  dev.to/charleshartmann/google-plays-12-tester-rule), on top of the $25
  one-time registration fee -- a heavy process for a tool with exactly one
  real "customer" per install.
- scope: Write the finding into `docs/known-limitations.md` under a new
  "Mobile / Android" section: no TWA/Play listing is planned; name the
  N-origin mismatch as the reason (not verification mechanics, which do
  work); note the Tailscale HTTPS fact as the thing that WOULD have worked
  if the origin were fixed, so a future re-read doesn't re-litigate on
  wrong grounds. Append one sentence to Mission 799's roadmap note cross-
  referencing this finding. No code changes.
- acceptance: `docs/known-limitations.md` contains a dated entry naming TWA
  specifically (not just "no native Android") and the N-origin reasoning;
  grep for "Trusted Web Activity" in docs/ returns this entry. Absent this
  work, a future agent re-reads Mission 799 ("no native Android client"),
  sees TWA costs only $25 + Bubblewrap tooling, and plausibly re-proposes
  it without knowing the structural blocker -- which is exactly what almost
  happened researching this plan until the origin-binding mechanics were
  traced.
- depends: none (closes a gap Mission 799 left open)

### Ship Android-native PWA affordances: Share Target, shortcuts, install criteria
- status: next
- estimate: S
- surface: android
- why: Mission 805's own P3 phase lists "install" but is scoped to the
  shell/chat/queue/diff core, not Android-specific manifest affordances.
  Three concrete, cheap, Android-only wins are currently unimplemented
  (verified: the PWA manifest/shipped web assets referenced in CLAUDE.md
  --
  "manifest + service worker + runtime-generated icons" -- carry no
  `share_target` or `shortcuts` member today, per the current CLAUDE.md web
  description and the lack of any such file in the repo's static web
  assets). (1) **Share Target**: `share_target` in the manifest lets
  Android's native share sheet send a URL/text INTO Commandem from any
  other app (developer.mozilla.org/.../Manifest/Reference/share_target,
  "available on Android with WebAPK... works only after the user has
  installed your PWA," fetched 2026-10-14) -- the natural Android analog
  of the existing `chat.pendingDraft` mechanism (per
  `~/.claude/.../memory/reference_chat_pending_draft.md`: "set pendingDraft
  ... to hand an action to a project's chat for review"), letting a shared
  link/snippet land as a staged task or composer draft instead of requiring
  a user to retype it. (2) **App shortcuts**: the `shortcuts` manifest
  array gives a long-press-the-icon menu to jump straight to Status,
  Approvals, or Queue -- "desktop and Android only" (web.dev/learn/pwa/
  os-integration, fetched 2026-10-14) -- cheap, high-visibility parity with
  a native app's launcher shortcuts. (3) **Install-criteria verification**:
  Chrome's installability bar requires name/short_name/icons (incl. 512x512)/
  start_url/display:standalone-or-fullscreen + a registered service worker
  with a fetch handler (developer.chrome.com/blog/update-install-criteria,
  MDN Trigger_install_prompt, fetched 2026-10-14) -- this has never been
  measured against the actual shipped manifest once Mission 805 lands.
- scope: Add `share_target` (action -> an endpoint that stages the shared
  text/URL the way `chat.pendingDraft` stages a drafted message, or a new
  minimal equivalent on the web client) and `shortcuts` (Status, Approvals,
  Queue -- reusing routes Mission 805 already builds) to the PWA manifest.
  Add a headless-Chrome-Android-device-emulation Lighthouse PWA
  installability check to the web client's test suite.
- acceptance: A Lighthouse PWA audit run with an Android/mobile Chrome
  device profile reports the installability criteria met; absent this work
  there is no such check and a future manifest regression (a missing icon
  size, a dropped service-worker fetch handler) would silently reappear the
  way Mission 360 found "all six sites still said Polaris" by testing, not
  reading code. A Playwright/e2e test POSTs to the manifest's
  `share_target.action` URL with a shared title/text/url and asserts it
  lands in the staged-task/draft flow; without the feature this 404s. A
  manifest-shape test asserts the `shortcuts` array is present and each
  target route returns 200.
- depends: Mission 805 (P1 shell must exist); Mission 799 (decided)

### Make Android push delivery Doze-aware and fix the stale "Polaris" push title
- status: next
- estimate: S
- surface: android
- why: Two findings, one external and one from reading current source.
  **External**: Chrome's web push on Android is NOT a direct channel -- "for
  Chrome, Firebase Cloud Messaging (FCM) is the Push service, and any
  messages being pushed to a Chrome user will be routed through it... If
  you use VAPID, you won't need to sign up for a Google Developer Project
  and you'll be given an FCM endpoint" (developer.chrome.com/blog/
  web-push-interop-wins, web.dev/push-notifications-faq, fetched
  2026-10-14). Commandem's self-hosted VAPID push (CLAUDE.md: "WEB PUSH
  ... SHIPPED") therefore transits Google's FCM infrastructure for every
  Android delivery -- the EXACT third-party-relay trust boundary
  `docs/paseo-analysis-2026-10-13.md` section 2 item 1 and section 5 flag
  for Paseo's Expo relay ("push payload content transits a third-party
  relay... outside the app's own E2EE boundary"), just with FCM instead of
  Expo. Separately, Android's Doze mode defers normal-priority FCM delivery
  until the next maintenance window, and OEM battery managers (Samsung,
  Xiaomi, Huawei) are "the most common cause of missed pushes," while
  high-priority FCM messages can bypass Doze but get silently downgraded by
  Android if overused (pushwoosh.com/blog/android-push-notifications,
  engagelab.com/blog/android-push-notification-visibility, fetched
  2026-10-14) -- so Commandem's existing `pushCooldown`/dedup logic
  (`cmd/commandem/webpush.go:40-44`) has no signal today distinguishing
  "FCM accepted the request" from "the phone actually displayed it."
  **Internal, found by reading `cmd/commandem/webpush.go` for this plan**:
  line 200 (`broadcast`) and line 329 (the test-notification handler) both
  hardcode `Title: "Polaris"` -- every push notification Commandem sends to
  every subscribed phone (Android AND iOS) today displays the dead product
  name. This is the exact bug class Mission 360 found and fixed at "six
  sites" ("the PWA shell, manifest, iOS home-screen title and push
  fallback all still said 'Polaris'... Fixed all six sites") -- this is a
  seventh, previously-unrecorded site that slipped through, confirming the
  "check what the owner SEES" memory note's thesis that mechanics-only
  review misses user-visible regressions.
- scope: (1) Fix the hardcoded `"Polaris"` title at both call sites in
  `cmd/commandem/webpush.go` to `"Commandem"`. (2) Add `urgency: "high"`
  (FCM's web-push equivalent, `Urgency` header per RFC 8030, supported by
  `webpush-go`'s Options) ONLY for the highest-urgency attention reasons
  (approvals, per `rules.Urgency`'s existing 100-tier) so Doze-bypass
  priority is spent on what actually needs it, not every push. (3) Add a
  one-line note to `docs/known-limitations.md` naming the FCM relay
  boundary explicitly (payload stays `title`/`body`/`project` only, per
  the existing `pushPayload` struct -- confirm no event/diff content is
  ever marshaled, which is already true but was never asserted by a test).
- acceptance: A unit test constructs a `pushPayload` via `broadcast`/the
  test-notification path and asserts `Title == "Commandem"`; it fails today
  against the live code. A second test asserts the JSON-marshaled payload
  for every push path never exceeds a small byte budget and contains no
  field beyond title/body/project (catches a future regression toward
  stuffing event content into the payload, mirroring the Paseo lesson).
  Urgency header presence is asserted only for the approvals-class push.
- depends: existing shipped web push (CLAUDE.md); Mission 805 (for the web
  client's own in-app notification affordances, loosely)

### Diagnose Android/Tailscale pairing failures with on-device connectivity checks
- status: next
- estimate: S
- surface: android
- why: Commandem's documented remote-access story leans on Tailscale
  (CLAUDE.md: `commandem web` "Binds 0.0.0.0:7375 (LAN/Tailscale)... Prefer
  a Tailscale/TLS front," Mission 380: "bound to Tailscale MagicDNS else
  `<host>.local:7375`"). Android's Tailscale client has real, currently-open
  reliability bugs that would present to a Commandem user as "pairing/
  connection just doesn't work" with no attributable cause: Android 16
  (targetSdk 35) background-start restrictions can silently block
  Tailscale's VPN reconnect after another VPN takes the slot
  (github.com/tailscale/tailscale/issues/18847, open as of 2026-10-14), and
  aggressive OEM battery management can drop the background VPN connection
  unless the user manually exempts the app (same issue thread; also
  github.com/tailscale/tailscale/issues/14031). Only one VPN app can hold
  Android's TUN interface at a time, so a user running a corporate VPN or
  another privacy tool will silently lose Commandem reachability with zero
  Commandem-side signal today -- the pairing flow (Mission 380/803) has no
  way to tell "wrong token" apart from "phone can't reach the LAN/tailnet
  address at all."
- scope: Add a lightweight pre-pairing/pre-connect reachability probe to
  the web client's pairing screen (or a `commandem web` health endpoint the
  client already needs for Mission 803's scoped tokens): attempt the
  configured host, classify the failure (DNS resolution failed vs TCP
  refused vs TLS handshake failed vs timeout), and surface Android-specific
  guidance for the DNS-resolution-failed case ("check Tailscale is
  connected; another VPN app may be holding the connection slot"). This is
  UX/diagnostics only -- no changes to Tailscale itself, which Commandem
  does not control.
- acceptance: A test harness simulates each failure class (connection
  refused, DNS NXDOMAIN, TLS failure, timeout) against the pairing flow and
  asserts a DISTINCT, correctly-classified message for each; today all four
  collapse into one generic "can't connect" state the owner's existing
  mobile-pairing missions (380, 435, 803) never distinguished.
- depends: Mission 803 (scoped pairing tokens); Mission 805 (P1 shell/P3
  pairing)

---

## Windows

### Fix Windows' state-dir path and the four-package vet/test-compile gap
- status: now
- estimate: XS
- surface: windows
- why: Two concrete, previously-unrecorded-or-flagged-but-unfixed gaps,
  both cheap. (1) **Found by reading source for this plan**:
  `internal/support/support.go`'s `resolveDir` (lines 87-111) branches on
  `runtime.GOOS == "darwin"` for the macOS path and otherwise falls through
  to the Linux/XDG branch (`$XDG_DATA_HOME/commandem` else
  `~/.local/share/commandem`) -- there is NO Windows case. Since
  `os.UserHomeDir()` resolves to `%USERPROFILE%` on Windows, this silently
  creates a dotfile-style `C:\Users\<name>\.local\share\commandem\` tree,
  which is not where Windows state belongs and not where a Windows user or
  installer would look. Per Microsoft's own guidance (and corroborated by
  2026 developer references, e.g. hass.de/content/developers-best-practice-
  windows-user-profiles): persistent local app state that must NOT roam
  across machines or be exposed to slow network-profile sync belongs in
  `%LOCALAPPDATA%`, not `%APPDATA%` (Roaming) and not a borrowed Unix
  convention -- notable because Commandem's state includes `flock`-style
  lock files (`internal/store`), and file locking over a roaming/network
  profile share is actively unsafe. (2) **Already named but deferred**:
  `docs/known-limitations.md`'s Windows entry states plainly that four test
  packages (`internal/collabsync`, `internal/capbroker`, `internal/agents`,
  `cmd/commandem`'s `notes_test.go`) "still embed genuinely Unix-only test
  helpers... without a build constraint, so `go vet ./...` / `go test -c`
  under `GOOS=windows` fails in those four packages even though
  `go build ./...` is clean" -- meaning Windows cannot be vet-gated or
  test-compiled in CI today even though it builds, a real and currently-
  open gap the doc itself calls "deferred, not an oversight (Mission 586)."
- scope: Add a `runtime.GOOS == "windows"` branch to `resolveDir` resolving
  `%LOCALAPPDATA%\commandem` (via `os.Getenv("LOCALAPPDATA")`, falling back
  to the existing behavior if unset, matching the existing override-first/
  home-fallback pattern already used for `COMMANDEM_HOME`). Add Windows
  build-tag variants (or `//go:build !windows` + a Windows-specific stub)
  for the Unix-only test helpers in the four named packages so
  `GOOS=windows go vet ./...` and `go test -c ./...` succeed.
- acceptance: `GOOS=windows go vet ./...` and `GOOS=windows go test -c
  ./...` both exit 0 across the whole module -- they fail today in exactly
  the four named packages. A unit test (built under a Windows-only file,
  cross-compiled and asserted via the existing cross-compile test pattern
  already used for `internal/filelock`/`internal/process`) asserts
  `resolveDir()` contains `LOCALAPPDATA` rather than `.local/share` on
  `GOOS=windows`.
- depends: Mission 586 task 1 (the base Windows build lane, already
  shipped `e8193643`); none beyond that

### Verify and polish the web client as Windows' first-class installable PWA
- status: next
- estimate: S
- surface: windows
- why: The brief explicitly asks to weigh "the web client installed as a
  PWA on Windows as the first client" among the GUI options. This is the
  single cheapest path to "something real on Windows": it requires **zero**
  Windows-specific Go-core work, because the Windows machine runs only a
  browser pointed at a commandem server hosted elsewhere (a Mac, or later a
  Linux Outpost node) -- it is not running the commandem binary at all.
  Chromium-based browsers (Edge is Chromium on Windows; Chrome is
  available too) implement the same `beforeinstallprompt` install flow
  Android and desktop Chrome use ("supported in Chromium based browsers,
  including Chrome, Edge, and Opera... only Chromium-based web browsers
  support the beforeinstallprompt event on the desktop," MDN
  Trigger_install_prompt, fetched 2026-10-14) -- but it has never been
  exercised against an actual Windows/Edge profile, and Edge has its own
  "Apps" integration surface (pinned-to-taskbar, Start menu entry) that
  differs cosmetically from macOS Chrome install, worth a real check rather
  than an assumption of parity.
- scope: Once Mission 805 ships a usable shell, run the existing (or a new)
  headless-browser capture harness with an Edge/Windows user-agent profile
  and verify: the install prompt fires, the installed window chrome looks
  correct (no stray browser UI), app shortcuts/icons resolve, and the
  `/.well-known` + manifest assets serve correctly behind whatever TLS
  front the user has configured (Tailscale HTTPS per the Android TWA
  Mission's research, or a reverse proxy). Document the result (works /
  gaps found) in `docs/design-web-client.md` once that doc exists, or a
  short Windows-specific addendum if it has already shipped by the time
  this runs.
- acceptance: A headless-Chrome-with-Windows-UA capture (mirroring the
  Mission 805 capture methodology already used for the current page
  audit) shows a correctly-chromed installed-app window and a passing
  Lighthouse installability check; absent this work, "Windows gets the web
  client too" is an unverified assumption, not a measured claim, which
  CLAUDE.md's Positioning doctrine ("claims must be measured") explicitly
  disallows shipping as marketing.
- depends: Mission 805 (must ship first); none of the Windows Go-core work
  below

### Give Windows real agent execution: ConPTY + Job Objects spawn/stream/kill
- status: later
- estimate: M
- surface: windows
- why: `docs/windows-port-seams.md`'s own table is explicit that on
  Windows today, `internal/agents` subprocess confinement ("Explicit
  unsupported error in `exec.Cmd.Err`, so `Start` refuses the child"),
  `internal/checks` check execution, and `cmd/commandem` run/detach all
  return hard "not supported on Windows yet" errors. This means `commandem
  chat`, `autopilot`, `run`, and `check` -- the actual reason the tool
  exists -- do not function on Windows AT ALL today, even though
  `go build ./...` succeeds; the build lane is necessary but not
  sufficient. This is correctly Mission 586's own task 3 scope
  ("Implement Windows terminal, credential, tray, notification, and
  process bridges"), but that task bundles five unrelated bridges
  (terminal, credential, tray, notification, process) into one unit; this
  Mission recommends and scopes the highest-leverage FIRST increment:
  process execution alone, since nothing else matters if the core verb
  surface can't spawn a process. Library research for this increment: Go's
  `os/exec` cannot attach a ConPTY handle directly ("Windows requires
  updating the process running in the PTY with a special attribute to
  enable ConPty support, which is not possible with os/exec due to
  limitations in passing the Pty handle down to syscall.StartProcess,"
  golang/go#62708, open as of 2026-10-14); `github.com/charmbracelet/x/
  conpty` is a maintained ConPTY implementation from charmbracelet, an
  org Commandem already trusts and depends on for `bubbletea`/`lipgloss`
  (per CLAUDE.md's Dependencies section) -- reusing it for ConPTY is
  consistent with the existing dependency-trust precedent rather than a
  new unknown. For descendant-process containment (replacing Unix
  `Setsid`+negative-PID-SIGTERM), `golang.org/x/sys/windows` already a
  transitive dep via `internal/filelock`/`internal/process`) exposes
  `CreateJobObject`/`SetInformationJobObject`/`AssignProcessToJobObject`;
  the standard pattern is create-suspended -> assign to job (with
  `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`) -> resume, so untrusted work
  cannot escape before containment exists, and `TerminateJobObject`/
  `CloseHandle` cleanly kills the whole tree on timeout, cancel, or
  `commandem kill` (confirmed pattern across multiple 2026 Go
  implementations, e.g. open-telemetry-collector-contrib#51076).
- scope: Implement `internal/process`'s Windows side for real spawn
  (ConPTY-backed, for `chat`/`autopilot`/interactive verbs) and Job-Object-
  backed group containment/kill (for `checks`, `run`, and `commandem
  kill --run`), replacing the current unsupported-error stubs named in
  `docs/windows-port-seams.md`'s table rows for "subprocess confinement,"
  "check execution," and "kill." Explicitly OUT of scope for this
  increment (deferred to the second increment below): terminal/tray
  chrome, Credential Manager, and toast notifications.
- acceptance: `commandem checks` and a minimal `commandem chat` turn
  complete successfully on native Windows (x64 and ARM64 per Mission 586's
  own stated dual-target requirement) where they error today; a
  `commandem kill --run <id>` test spawns a process tree via the new path
  and asserts the whole tree (not just the direct child) is gone after
  kill, which the current Unix-signal-only code cannot express on Windows
  at all.
- depends: Mission 586 (task 1, shipped; this is the recommended first
  slice of task 3); sequenced after the owner's own stated "start after
  the macOS v1.0 release" plan (Mission 586's trigger text, Mission 66)

### Bake off Tauri vs WinUI 3 for a native Windows shell and prototype the winner
- status: later
- estimate: M
- surface: windows
- why: Mission 586 task 2 already calls for exactly this comparison
  ("Compare a native WinUI 3 candidate with a credible alternative before
  selecting the stack") without naming the alternative; this Mission
  supplies and justifies one. **WinUI 3** (via the Windows App SDK) targets
  Windows 10 1809 (build 17763) and later (learn.microsoft.com/windows/
  apps/winui/winui3, fetched 2026-10-14) -- native, deepest OS integration,
  but Windows-only (no reuse toward the already-deferred Linux desktop
  question) and a new UI language/toolchain the team has zero prior
  investment in (unlike SwiftUI, which the macOS app already proved out).
  **Electron** is explicitly out per the owner's own stated view (per this
  planning brief: "the owner considers Electron poor") and per measured
  2026 comparisons: Electron installers run 80-150MB bundling a full
  Chromium (vs Tauri's 3-10MB using the OS-native WebView2,
  tech-insider.org/tauri-vs-electron-2026, buildmvpfast.com/blog/
  tauri-v2-vs-electron-desktop-apps-2026, fetched 2026-10-14) -- and Paseo,
  Commandem's own comparison subject, already IS Electron on desktop
  (`docs/paseo-analysis-2026-10-13.md` section 1.1), so shipping Electron
  here would be copying the thing Commandem's positioning explicitly
  contrasts against, not differentiating. **Tauri** fits the existing
  dependency doctrine well: it wraps the OS's native WebView2 (preinstalled
  on Windows 11; Tauri's own installer can fetch or bundle it for Windows
  10, +127-150MB only if the offline-installer mode is chosen -- v2.tauri.
  app/distribute/windows-installer, fetched 2026-10-14) and, critically,
  supports embedding the existing Go `commandem` binary as a **sidecar**
  process Rust spawns and talks to over stdio/HTTP (v2.tauri.app/develop/
  sidecar, "a sidecar can be written in any language... a Go CLI," fetched
  2026-10-14) -- meaning the Windows shell would drive the SAME
  `commandem stream`/`commandem <verb>` contracts the macOS menubar already
  uses, with no Go-core protocol change, and a path toward reusing the
  shell for a future Linux desktop (Mission 587/588's territory) that
  WinUI 3 structurally forecloses.
- scope: Write a short decision memo (feeds Mission 586 task 2 directly)
  recommending Tauri-with-Go-sidecar as the primary candidate and WinUI 3
  as the documented alternative with reasons to revisit (if deep OS
  integration -- Explorer context menus, native notifications-as-first-
  class -- turns out to matter more than reuse). Then build the SAME
  vertical slice Mission 586 task 2 already specifies (project status, one
  provider chat with stable session identity, one approval round trip,
  pane close/reopen) against the chosen stack, inside a Windows 11 ARM VM
  per the owner's stated development plan (Mission 586 comment,
  2026-10-05/08).
- acceptance: The vertical slice runs end to end in the Windows ARM VM
  (status renders, one chat turn streams, one approval round-trips, the
  pane survives close/reopen) -- the existing Mission 586 task 2 bar,
  unmet today since no shell prototype exists yet. The decision memo is
  reviewable independently of the prototype (so the choice can be
  revisited before more code is sunk into it).
- depends: Mission 586 task 2 (this IS that task, sharpened); Mission
  "Give Windows real agent execution" above (a shell needs something to
  drive); Mission "Verify and polish the web client as Windows' first-
  class installable PWA" should ship and be evaluated FIRST, since if the
  web-client-as-PWA already satisfies most Windows usage, this heavier
  native investment may deserve lower priority than its "later" status
  already implies

### Build Windows notification, credential, and Task Scheduler service bridges
- status: later
- estimate: M
- surface: windows
- why: The remaining half of Mission 586 task 3 after process execution
  (above): `docs/windows-port-seams.md` lists `internal/launchd` (every
  Windows service seam returns "not supported on Windows yet"), desktop
  notifications, and no Windows credential-storage equivalent to macOS
  Keychain, as still-unimplemented. These matter for FULL native parity
  (an installed Windows client that runs `commandem runner --install` as a
  persistent background job, shows a toast on attention-enter, and stores
  a pairing/dispatch token securely) but not for a basic usable shell or
  the web-client-first path, which is why this is sequenced last.
  Research for each: **Task Scheduler vs a Windows Service** -- "if
  periodic work occurs at intervals of a few minutes or more, Task
  Scheduler is sufficient. Once requirements include constant listening...
  or automatic recovery from a crash, you need a Windows service"
  (theraneman.blogspot.com, cross-checked against Microsoft's own Task
  Scheduler docs, fetched 2026-10-14) -- `commandem runner`'s polling loop
  fits Task Scheduler (a `.xml` task definition is a direct structural
  analog of `internal/launchd`'s existing plist/systemd-unit generation,
  not a new paradigm), while anything needing a persistently-listening
  socket (the `control`/`web` servers) would need a real Windows Service.
  **Notifications**: direct WinRT COM calls avoid the fragile,
  slow PowerShell-subprocess pattern most Go toast libraries use --
  `github.com/mtunjic/winrt-toast` "calls Windows.UI.Notifications
  directly over COM without PowerShell subprocess, CGO, or third-party
  dependencies beyond golang.org/x/sys" (pkg.go.dev/github.com/mtunjic/
  winrt-toast, v1.2.0 published 2026-08-06, fetched 2026-10-14).
  **Credential storage**: Windows Credential Manager (`wincred`-style Win32
  API wrapper) is the direct analog of macOS Keychain for the pairing/
  dispatch token Commandem already stores there on macOS; DPAPI-encrypted
  files are the fallback Git Credential Manager itself uses when Credential
  Manager isn't appropriate (github.com/git-ecosystem/git-credential-
  manager/blob/main/docs/credstores.md, fetched 2026-10-14).
- scope: Implement `internal/launchd`'s Windows branch using Task Scheduler
  XML task definitions for poll-style jobs (`runner`, `notify`, `links
  --install`, `vulns --install`) and name the still-open gap (a true
  always-listening Windows Service for `control`/`web`) explicitly if not
  closed in this pass. Implement Windows notifications via a COM-based
  toast library (not a PowerShell shim). Implement Windows credential
  storage for the pairing/dispatch token via Credential Manager.
- acceptance: `commandem runner --install` on native Windows creates a
  real, inspectable Scheduled Task (verifiable via `schtasks /query`) that
  fires on the configured interval -- it errors today. A notification test
  asserts a real toast appears (or, in CI, that the COM call sequence
  completes without error) rather than silently no-op'ing. A credential-
  storage round-trip test writes and reads a token via Credential Manager
  and asserts it is NOT present in plaintext anywhere under the Windows
  support dir (parity with the existing Unix 0600-file-permission
  discipline CLAUDE.md documents for `.env`/tokens).
- depends: Mission 586 task 3 (this is its second increment, after "Give
  Windows real agent execution" above); Mission 590 (platform-support
  matrix, to update once these land)

---

## Where Commandem should NOT compete (Android + Windows)

- **Do not build a native Android app.** Already decided (Mission 799,
  2026-10-14). Reaffirmed by the Paseo comparison: Paseo's Expo/React
  Native app ships iOS + Android + web + Electron-desktop-content from one
  ~285k-LOC TypeScript codebase (`docs/paseo-analysis-2026-10-13.md`
  section 1.1, 4) built by a multi-contributor, funded project (PR numbers
  to #6445). Matching that feature-for-feature at single-maintainer scale
  is explicitly the kind of race CLAUDE.md's Positioning section says to
  avoid ("route, never rebuild"; the power-user test: "can plain `claude`
  [or here, a browser] do this?").
- **Do not pursue a Trusted Web Activity / Google Play listing.** See the
  dedicated Mission above: the blocker is structural (one APK, one
  canonical origin, vs. Commandem's per-user self-hosted origin), not a
  missing feature to build toward. Revisit ONLY if Commandem ever ships a
  single canonical hosted relay/origin for all users -- which would be a
  much bigger, separate scope decision (akin to the recipe-registry's
  "crossing the no-backend-ever line," CLAUDE.md's Scope evolution
  section) and is not implied or recommended by anything in this plan.
- **Do not build Electron for Windows.** The owner's stated view, and
  measured against Commandem's own positioning: Paseo already occupies
  "Electron-based agent desktop app" and is the explicit comparison
  subject; shipping the same architecture would blur the differentiation
  this project has been deliberately building (native SwiftUI on macOS,
  not a wrapped browser). Tauri (OS-native WebView, Go-core-as-sidecar) is
  the measured, lower-footprint alternative that still reuses the existing
  stream/verb contracts.
- **Do not chase Windows sandboxing/AppContainer parity as part of this
  pass.** The brief's Windows scope is agent spawn, PTY, services,
  notifications, and paths -- not the `autopilot --sandbox` kernel-level
  confinement story, which is Linux's open item (Mission 588) and would
  need its own dedicated research pass (AppContainer vs a Windows
  Sandbox/Hyper-V-isolation approach) rather than being folded in here.
- **Do not treat WSL2 as sufficient for the Windows audience this plan
  targets.** Mission 587 (already roadmapped, "later") correctly covers
  Windows power users who already live inside WSL2/Linux -- but the owner's
  own stated plan (Mission 586: developing on Windows 11 ARM in a VM,
  targeting "Windows on ARM devices") is explicitly about a native/GUI
  Windows experience, which WSL2 does not provide (no Windows-native shell,
  no Start-menu-installed app). The two Missions are complementary, not
  substitutes for each other.
