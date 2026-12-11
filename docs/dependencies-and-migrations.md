# Dependencies, migration triggers, beacon retirement, releases

> Moved verbatim from the root CLAUDE.md (original line ranges: 4365,4541 4871,4941). Unedited.

## Dependencies

Stdlib-first; a dep is added only when stdlib genuinely doesn't fit
and a documented trigger fired. Current direct deps (NOT zero — that
old claim was wrong):

- `github.com/fsnotify/fsnotify` - local Markdown collaboration filesystem
  notifications. Version 1.10.1 includes the upstream kqueue Close fix (PR
  [#740](https://github.com/fsnotify/fsnotify/pull/740), shipped in 1.10.0):
  recycling watchers otherwise retains directory and child-file descriptors.
  A bounded exact-inode probe reproduced that leak on 1.9.0; the matching
  upgraded probe and focused/race checks qualify the prerequisite.
- `golang.org/x/sync` (errgroup) - the multi-source status fan-out.
  Anticipated trigger, fired as planned.
- `github.com/BurntSushi/toml` - parsing the in-repo `commandem.toml`
  project manifest (the SPEC.md project contract). Was not in the
  original trigger list; justified by the manifest feature.
- `go.yaml.in/yaml/v3` - portable agent definitions and Managed Agents
  import/export in YAML. Owner decision D1 in `design-agent-builder` (internal, not in this repo)
  requires TOML, YAML and JSON as encodings of one typed schema. A real YAML
  parser and its node API avoid a hand-written subset and preserve the
  source information needed by the separate format-preserving edit unit.
- `github.com/charmbracelet/bubbletea` + `lipgloss` - the `commandem ui`
  TUI. Trigger ("TUI becomes a real need") fired.
- `golang.org/x/term` - reading the CapBroker passphrase without echo
  (phase 136). The "don't hand-roll a terminal password read" case; also pulls
  x/crypto's argon2 (the seal KDF), already in the tree via webpush.
- `golang.org/x/crypto/acme/autocert` (and `golang.org/x/net`, which autocert
  imports only for `idna`) - `commandem node --acme-domain` (KI-040): automatic
  certificates for a public name. The ACME protocol (account keys, orders,
  TLS-ALPN-01 challenge certificates, renewal) is the "don't hand-roll crypto"
  case; stdlib has no client. x/crypto was already a direct dependency, so the
  new surface is the autocert package plus x/net. Added 2026-12-10 with
  x/net v0.65.0 and the matching x/crypto v0.61.0 (x/sync, x/sys, x/term and
  x/text moved with them); `govulncheck ./cmd/commandem ./internal/...` found
  none called. Issuance has been tested against a stub directory only.
- `github.com/SherClockHolmes/webpush-go` - the `commandem web` PWA's Web
  Push. The encrypted Web Push wire format (RFC 8291 aes128gcm + RFC 8292
  VAPID ES256 JWT) is exactly the "don't hand-roll crypto" case the dep
  doctrine allows; pulls in `golang-jwt/jwt` + `x/crypto`. Justified by the
  push feature; the only place the web surface leaves stdlib.
- `github.com/evanw/esbuild` (`pkg/api`) - the JS/TS/JSX bundler for
  `web/gen` (Mission 805, docs/design-web-client.md), which builds the
  mobile-first web client's `web/dist/app.js` + `app.css` at `go generate`
  time. Stdlib has no bundler, minifier, or JSX transform, and hand-rolling
  one is exactly the "don't reimplement what a library already solves" case;
  esbuild is itself written in Go, so importing `pkg/api` directly is the
  same bundler the npm `esbuild` package wraps, with zero Node and zero
  per-platform native-binary fetch. GUARANTEE, made a test rather than an
  assertion: `cmd/commandem` never imports it — `web/gen/main.go` is a
  separate `package main` the shipped binary's import graph never reaches,
  so `go install github.com/CommandemAI/commandem/cmd/commandem@latest` never
  links or downloads it (`TestGoInstallExcludesWebBuildTooling`, shown
  failing when the import was moved into `cmd/commandem` on purpose, then
  passing once reverted). The built `web/dist/` output is committed, so
  this dependency is a DEV-TIME tool only, never a runtime one.

- `connectrpc.com/connect` + `google.golang.org/protobuf` - the live
  change-notification stream, `commandem web --events` (Mission m-2eef1ff3,
  owner decision 2026-12-02). SERVER SIDE ONLY: Go modules, the one place a
  dependency is justified. Reason stdlib alone does not meet: one typed
  schema (`contract/proto/commandem/events/v1/events.proto`) that generates
  the Go server and the Swift and Kotlin clients, plus server streaming over
  plain HTTP/1.1 with framing, error codes and deadlines (the first design
  hand-rolled NDJSON). The web client takes NO package for it: it is a
  hand-written fetch reader of the Connect JSON stream (5-byte envelopes,
  `web/src/state/eventsWatch.ts`, about 100 lines), so `web/package.json`
  gained nothing and has no connect, buf or protobuf entry. Scope is a PILOT:
  one service (`EventsService.Watch`), notify-only, mounted beside the REST
  routes, dark unless `--events` is set; no existing route or JSON shape
  changed. Generated Go is committed under `internal/gen/proto`; regenerate
  with `go generate ./internal/gen`, which runs Buf v1.75.0 in
  `contract/proto` with `protoc-gen-go@v1.36.12` and
  `protoc-gen-connect-go@v1.21.1` pinned in `buf.gen.yaml` (nothing installed
  globally; buf and the plugins are `go run` tools, never in `go.mod`).
  HOW TO REMOVE if the pilot is dropped: delete `cmd/commandem/web_events*.go`,
  `internal/gen`, `contract/proto`, `web/src/state/events*.ts`, the `events`
  flag and `webConfig.Events`, the `event_topics` vocab key, then
  `go mod tidy`; the REST routes never depended on any of it.

- Not adopted: `connect-swift` (and SwiftProtobuf) for the iOS client of the
  change-notification stream (Mission m-2eef1ff3, 2026-12-02). Reason: the
  stream is one notify-only server-streaming call carrying three tiny events,
  and the iOS logic package (`ios/Package.swift`) compiles a whitelist of
  Foundation-only files so `swift test` runs in seconds with no simulator. A
  generated client would add two package dependencies, a generated target and
  codegen tooling for about 150 lines of work: a 5-byte envelope decoder plus
  protojson `JSONSerialization` over `MobileTransport.bytes(for:)`
  (`ios/Sources/MobileChangeStream.swift`), which also keeps the pinned
  certificate and plain-HTTP policy in one place. Revisit if the service grows
  past notify-only (unary calls, client streaming, or many messages), when
  hand-rolled framing stops paying for itself.

- Android client of the change-notification stream (`android/.../data/ChangeFeed.kt`): NO new dependency. It
  is a hand-written Connect JSON stream reader (a flag byte, a 4-byte
  big-endian length, a JSON payload) over the existing
  `withCommandemConnection` gate, decoding with the existing
  `kotlinx-serialization-json`. connect-kotlin was not chosen: it would add
  protobuf-javalite, OkHttp and a generated target for one notify-only call,
  and it would open its own sockets, which `TransportGateTest` forbids
  outside `Transport.kt` (the Tailscale and certificate-pin policy lives
  there). The cost is that the three event shapes are decoded by hand; the
  decoder test pins the protojson shapes, and a server schema change must
  update it. Removal: delete `ChangeFeed.kt`, its tests and the
  `changeSource` parameter of `BridgeScreenHost`.
  Android test-only dependency: Robolectric 4.15.1 plus Compose
  `ui-test-junit4` on the JVM test classpath, for `BridgeRenderTest`. The repo
  had no JVM render pattern (the screen tests under `androidTest` need an
  emulator, which lanes must not launch on the host); Robolectric renders the
  Compose tree without a window. It never ships in the app. Removal: delete
  `BridgeRenderTest`, the two `testImplementation` lines and the catalog entry,
  and set `isIncludeAndroidResources` back to false.

Browser for site and screenshot checks (not a module dependency): the
callers that drive headless Chrome (`internal/webshot`, `internal/webverify`,
the `scripts/check_*.cjs` site checks) prefer an already installed Playwright
`chrome-headless-shell` (found under `ms-playwright/chromium_headless_shell-*`),
then `COMMANDEM_CHROME`, then the system Chrome app. The shell is a plain
binary and makes no `com.google.Chrome.code_sign_clone` per launch; the app
does, and 3,123 clones piled up by 2026-11-30 when it was killed with SIGKILL.
Nothing is installed or vendored by Commandem, and no Go or npm package is
added.

Direct deps added since: `github.com/spf13/cobra` (verb dispatch,
shipped `abe1392`) and `github.com/spf13/pflag` (cobra's flag
library, listed as a direct dep because `leafCobra` uses it for
per-verb native flags). Still NOT taken: `anthropics/anthropic-sdk-go`
(the chat proxy shells the `claude` CLI + a documented PreToolUse
hook instead — Commercial ToS bars reverse-engineering its internal
protocol, so no SDK).

Swift (menubar) editor languages, 2026-11-16. The source editor's grammars come
from SwiftTreeSitter 0.25.0 (BSD-3) plus one MIT grammar package per language
(tree-sitter-json 0.24.8, tree-sitter-toml 0.7.0, tree-sitter-markdown 0.5.4),
each pinned to an exact release and listed with its license and commit in
`THIRD_PARTY_LICENSES.md`. Why stdlib cannot meet it: no Foundation or AppKit
API parses source into a syntax tree, and hand-writing a lexer per language is
not credible; the vendored editor (MIT) already consumes SwiftTreeSitter. The
glue is `menubar/LanguageSupport` (module `CommandemLanguages`, about 250 lines
of our own code, highlight queries embedded as constants so nothing reads a
resource bundle on a render path). It replaces `CodeEditLanguages`, which has no
license (GitHub API `license: null`) and shipped a prebuilt 393 MB grammar
binary, and the unused `CodeEditSymbols` stand-in. `make licence-guard` and
`make licence-guard-app` fail if either returns. Neon (BSD-3) was evaluated and
deferred: its latest tag (0.6.0) does not compile against SwiftTreeSitter
0.25.0, its main branch is untagged, and the vendored editor already has its own
incremental highlighter. Languages without a grammar open
as plain text, with jump-to-line, until their grammars are added.

Stage 2 grammars (2026-11-17): tree-sitter-html 0.23.2, tree-sitter-rust 0.24.2, tree-sitter-bash 0.25.1, tree-sitter-css 0.25.0, each pinned exact, MIT, recorded in `THIRD_PARTY_LICENSES.md` with its commit. Same reason as above (no stdlib parser for source code); each grammar is one C parser compiled in, its highlight query embedded unmodified and passed through `CaptureAliases`, which maps upstream capture names to the ones the editor colors. Highlighting runs on the editor's own background tree-sitter client, never the main thread; the 2 MB inline-edit cap is unchanged.

Stage 2 grammars (2026-11-17): tree-sitter-javascript 0.25.0, tree-sitter-typescript 0.23.2, tree-sitter-yaml 0.7.2, each pinned exact, MIT, recorded in `THIRD_PARTY_LICENSES.md` with its commit. Same reason as above (no stdlib parser for source code); each grammar is one C parser compiled in, its highlight query embedded unmodified and passed through `CaptureAliases`, which maps upstream capture names to the ones the editor colors. Highlighting runs on the editor's own background tree-sitter client, never the main thread; the 2 MB inline-edit cap is unchanged.

Stage 2 grammars (2026-11-17): tree-sitter-go 0.25.0, tree-sitter-swift 0.7.4-with-generated-files, tree-sitter-python 0.25.0, each pinned exact, MIT, recorded in `THIRD_PARTY_LICENSES.md` with its commit. Same reason as above (no stdlib parser for source code); each grammar is one C parser compiled in, its highlight query embedded unmodified and passed through `CaptureAliases`, which maps upstream capture names to the ones the editor colors. Highlighting runs on the editor's own background tree-sitter client, never the main thread; the 2 MB inline-edit cap is unchanged.

### Android dependency: androidx.biometric

`androidx.biometric:biometric` 1.1.0 (2026-11-24), Apache 2.0, pinned in `android/gradle/libs.versions.toml`. It backs the optional owner check before Full access and remembered approvals in the Android app. The platform has no equivalent across the app's API floor: `android.hardware.biometrics.BiometricPrompt` starts at API 28 and takes an authenticator set only from API 30, while the app supports API 26. Detail is in `android/README.md` under "Why `androidx.biometric`".

### Android dependency: play-services-code-scanner

`com.google.android.gms:play-services-code-scanner` 16.1.0 (2026-11-30), pinned in `android/gradle/libs.versions.toml`. It backs the "Scan QR" button on the Android setup screen, so a phone pairs by scanning the QR from `commandem pair`, as the iPhone does. Reason: neither the platform nor AndroidX decodes QR codes from a live camera. The AndroidX route is CameraX plus a decoder (ML Kit bundled or zxing), which means a CAMERA permission prompt, a camera preview screen of our own and a larger APK. Google's code scanner module runs the scan UI inside Google Play services, so the app declares no CAMERA permission and ships no camera code. Cost: it needs Google Play services on the phone; where it is missing the button shows a message and the typed code still works. The scanner sits behind the `PairingScanner` interface so tests fake it. A real camera scan is not exercised by the headless emulator tests.

### Swift (menubar app) dependency: Sparkle 2

- `https://github.com/sparkle-project/Sparkle`, product `Sparkle`, pinned
  **exact `2.10.1`** in `menubar/Package.swift` (2.10.1 is the latest stable
  2.x, released 2026-10-25; 2.10.0-beta.1 is a prerelease and is not used).
  Exact, not `from:`, because the updater downloads and installs code: moving
  the version is a reviewed change, never a side effect of `swift package
  resolve`.
- Why stdlib cannot meet it: the packaged app is distributed outside the Mac
  App Store (Developer ID, notarised) and needs an update channel that
  verifies what it installs. That means EdDSA signature verification of the
  archive against a key in the app's Info.plist, a sandbox-aware installer
  that replaces a running bundle and relaunches it, and a consent flow. Those
  are the "do not hand-roll update and crypto code" cases the doctrine allows
  (the same reasoning as SwiftTerm and webpush).
- Owner decision, 2026-11-16: add Sparkle. The first hosting plan (the
  owner's own site) was superseded on 2026-11-19 by the GitHub Releases feed
  below. Nothing here uploads or publishes.
- Feed (owner decision, 2026-11-19): `https://github.com/CommandemAI/commandem/releases/latest/download/appcast.xml`,
  the `scripts/beta-package.sh` default; `COMMANDEM_APPCAST_URL` overrides it.
- Off unless packaged: the updater is created only when Info.plist carries
  both `SUFeedURL` and `SUPublicEDKey`. `menubar/build.sh` never writes them;
  `scripts/package-app.sh` does, from `COMMANDEM_APPCAST_URL` and
  `COMMANDEM_SPARKLE_PUBLIC_KEY`. Developer builds embed the framework (the
  binary links it) but run no updater, no check and show no menu item.
- License: MIT. Sparkle's `LICENSE` file is in the package checkout at
  `menubar/.build/checkouts/Sparkle/LICENSE` (it also lists the bundled
  third-party notices, e.g. bsdiff, ed25519, SUSignatureVerifier helpers).
  A packaged release must carry that notice; the framework in
  `Contents/Frameworks/Sparkle.framework` does not include it by itself.

## Migration trigger status

Triggers this doc set, and where they actually stand (kept honest so
they're not silently overshot):

- **cobra @ ~6 subcommands** - **SHIPPED + COMPLETED (`abe1392` ->
  `92057f2`).** The thin wrapper landed first (cobra owns dispatch +
  auto-generated `-h` per verb + the alphabetized index, while each
  verb's stdlib-flag parsing inside `cmdXxx` ran unchanged via
  DisableFlagParsing). The per-verb native-flag migration then
  followed in two stages. Stage one (`leafWithFlags`) had cobra parse
  flags then reconstruct `--name=value` argv for cmdXxx's existing
  stdlib FlagSet -- two parses, but cmdXxx stayed unchanged AND the
  flag-before-positional quirk was fixed. Stage two (`leafCobra`,
  done across four waves `f83a9e6`/`382d7f1`/`ba2e2da`/`92057f2`)
  finished the job for all 67 flag-carrying verbs: each `cmdXxx` now
  takes `(*cobra.Command, []string)` and reads its flags off the
  command (the typed getter matching the registered pflag type), so
  the second FlagSet + the argv reconstruction are GONE -- one flag
  declaration per verb, no drift surface. `leafWithFlags` is deleted.
  The migration also surfaced + fixed three latent flag bugs
  (`web`/`daemon` `--allow-dispatch` never registered; autopilot/eval
  `--max-turns`/`--max-tokens` read as the wrong type). Flag-less
  verbs (run/next/add/remove/migrate) stay on plain `leaf` with their
  own stdlib parsing. Exit codes flow through the `*exitErr` sentinel;
  `commandem bogus` still exits 2.
- **`internal/store/`** - **SHIPPED (`c2df16a` + `bf280bc`).**
  `WriteAtomic` + `AppendLine` are the entire surface; thirteen call
  sites migrated (state.json, agents.json, lock.json,
  check_state.json, quota_samples, ratelimit.jsonl, history.jsonl,
  gh cache, registry tomls, health.json, monitor.json, control
  audit log, doctor registry fixups). Deliberately **not** a Store interface
  -- each call site owns its own schema, mutex, and read-modify
  flow; trying to abstract those produced worse coupling than the
  repetition. The atomic writer into user-tracked dirs (`.polaris-tmp`
  + cleanup-on-failure, distinct from store.WriteAtomic) now lives in
  `internal/brief` as `brief.AtomicWrite` (it moved out of cmd with the
  internal/health extraction; the `brief` verb, the queue write, and
  the health CLAUDE.md fix share it). The
  duplicated support-dir path (once called the main debt) is PAID:
  `internal/support` is the single resolver every store calls, so the
  STATE-PATH half of a cross-platform port has one home. The port is
  NOT one file, though (a claim earlier wording overstated): a
  portability check found commandem cross-compiles clean for Linux
  (POSIX). The CORE dispatch/notify/service paths are now PORTED behind
  build tags (the OSS-contributor Linux port): `internal/actions`
  (`open_darwin`/`_linux` seam: osascript/Terminal.app -> xdg-open +
  a best-effort `$TERMINAL`/`x-terminal-emulator` launch; Pathem
  degrades to a clean "macOS-only" message), `cmd/commandem/notify_*`
  (osascript display-notification -> `notify-send`, graceful no-op with
  a stderr note when absent), and `internal/launchd` (launchd plists +
  launchctl -> **systemd USER units** under `~/.config/systemd/user`
  via `systemctl --user`: a KeepAlive job maps to a Restart=always
  Service, a StartInterval job to a Type=oneshot Service + a `.timer`,
  and the runner stays a no-Restart oneshot so `commandem kill` is never
  undone; the public Install/Uninstall/Status/*PlistPath API is
  unchanged, so callers didn't move). `GOOS=linux go build ./...`
  succeeds and the OS-split logic is unit-tested (terminal-argv,
  systemd unit/timer content). STUBBED / graceful-degrade on Linux (not
  full impls, by design): the VS Code focus source
  (`internal/sources/vscode` reads a `~/Library/...` path that simply
  doesn't exist on Linux, so it returns empty -- best-effort by
  contract, no crash) and the iCloud-hygiene checks
  (syncstate/doctor/health -- iCloud is Mac-only; they no-op cleanly).
  Windows now builds (`GOOS=windows GOARCH=amd64|arm64 go build ./...`,
  commit `e8193643`, 2026-10-09): `internal/store`'s locking went through
  `internal/filelock` (real `LockFileEx` on Windows), and the other
  Unix-only syscalls were isolated behind build tags, with most
  process/service surfaces (agent spawn, checks, notifications,
  launchd/systemd install) returning an explicit unsupported-on-Windows
  error rather than a real implementation -- see
  `docs/windows-port-seams.md` and `docs/known-limitations.md`.
- **`internal/stream/`** - **SHIPPED (`fc1e672`).** Encoder +
  SchemaVersion + IsLoopback + Diff live in the package. The polling
  glue (ack/snooze state, attention diffing, the keepalive/dedup) stays
  in `cmd/commandem`, but the *fetch* half of it -- the fetchSnapshot
  fetch+merge+cache pipeline the doc recorded as staying in cmd -- was
  later extracted to `internal/snapshot` (see below); the companion
  decision re-fired once it had nine consumers. Byte-for-byte identical
  wire output; no consumer change. Follow-up `b3635f2` fixed an
  empty-host loopback false positive. SchemaVersion is now 2: the
  `approvals` event bumped it; the per-project `bucket` field added to
  the `snapshot` event (2026-06) is additive and did NOT bump it (old
  consumers ignore unknown keys).
- **`internal/health/` + `internal/snapshot/`** - **SHIPPED (2026-06).**
  The cmd/internal split had numerically inverted (cmd ~2x internal's
  LOC). `internal/health` took the 1,401-LOC `health.go` (checks +
  auto-fix + finding state); the verb file is now ~250 LOC of flags +
  fan-out + printing. `internal/snapshot` took the fetchSnapshot
  pipeline (nine cmd consumers). Both are behavior-preserving extractions
  (`--json` byte-identical). The brief directives source + AtomicWrite
  moved to `internal/brief` in the same pass (shared by brief/queue/
  health). `control.go`/`web.go`'s byte-identical bearer-auth +
  token-bucket were deduped into `cmd/commandem/httpauth.go`.
- **menubar -> Xcode @ ~500 Swift LOC** - OVERSHOT (~205 kLOC across
  ~577 files as of 2026-11-12; the figures here are the original split's). The monolith (CommandemWindow.swift, once 4,235 LOC) was
  extracted into four files (Window/ChatPane/Panes/Dialogs); the
  Dialogs file (~2,165 LOC, ~16 dialogs) was then split one-file-per-
  dialog (`a6fa9ec`) into 13 files + CommandemDialogsShared.swift, leaving
  CommandemDialogs.swift an 80-line logic hub. PolarisChatPane (~1,730) is
  now the largest and the next split candidate when it grows. Deferred
  to Xcode: SwiftPM still builds hermetically + git-friendly; migrate
  only if the `.app` wrapping in `build.sh` actually breaks.
- **cmd env seam (clock/exec/exit injection) @ golden-test demand** -
  **DEFERRED, on purpose.** The golden-output test harness
  (`golden_test.go` + `testdata/golden/`) and the structural
  surface-contract harness (`surface_test.go`) both ship and cover the
  verb surface WITHOUT a seam: `execVerb` (the cobra-tree test driver)
  already captures output, help text is cobra-deterministic, and the
  empty-state `--json` shapes are stable under a seeded HOME. A full
  Clock/Exec/Exit dependency-injection seam across ~80 handlers was
  scoped (a 6-agent pass) at ~2,000 LOC to make ~5 more inherently
  non-deterministic verbs (status/health/version-check) golden-able --
  it buys little and has no second consumer, so it stays deferred per
  the extract-on-proven-reuse rule. Trigger to revisit: a SECOND
  consumer needs injected time/exec (e.g. the TUI state machine or an
  agent planner), not just "more golden coverage". The
  *behavioral* coverage the seam would have bought is instead provided
  -- at higher fidelity -- by the e2e harness below, which needs no
  handler refactor.


## Beacon-source retirement (EXECUTED 2026-05)

**DONE.** `internal/sources/beacon` is deleted. Step 1 (registry-
first dispatch resolver) shipped in `e5dfba5`; steps 2-4 (drop the
source + the `fetchSnapshot`/`resolveProject` beacon arms + guards +
`beacon.Available()`; de-beacon the errors) followed - the commandem
registry is the sole project source. **`--json` schema change:** the
project list now rides under `sources.polaris` (the merged array),
replacing the old raw `sources.beacon` passthrough, which was the
*only* place projects appeared in `--json` - a consumer that parsed
`sources.beacon` must move to `sources.polaris`. **Kept (NOT beacon
as a source):** beacon the app, commandem's own history
(`internal/checks`), and the `commandem migrate` on-ramp
(`registry.MigrateFromBeacon` reads beacon's TOML files directly -
a stable filesystem path, not the retired `--json` adapter). The
historical plan below is retained as the record of how it went.

`internal/sources/beacon` (the `beacon status/projects --json`
adapter) was superseded by commandem's own registry
(`internal/registry` + `polarisSrc`). This was the deliberate
direction, not drift: commandem is the command center / system of
record; beacon is a sensor.

**Scope of the retirement (read this first):** it retires *beacon as
a project source*, NOT beacon the app. Beacon stays the alert /
long-running-job sensor, and commandem still ingests beacon's *history*
as one status input (see "Scope boundary"). Only the registry/project
adapter goes away.

Coupling at the time (traced, so the plan was honest):

- **Status** (`fetchSnapshot` in `cmd/commandem/status.go`): was a
  `switch { case polarisSrc.Available(): ... case beacon.Available():
  ... default: error }`. The registry was already preferred; beacon
  was the fallback. Low coupling.
- **Dispatch** (`resolveProjectViaBeacon`, used by
  open/ack/snooze/log/...): was beacon-ONLY, and hard-errored if
  `beacon` was off PATH. This was the real blocker (dispatch had no
  registry-based resolver yet).

Ordered plan (all steps executed):

1. Gave dispatch a registry-first resolver (mirror the status
   switch): registry/`polarisSrc` lookup, beacon only as fallback.
   This was the load-bearing step; it removed the dispatch hard
   dependency. (Unified resolution into one `resolveProject` shared
   by status + dispatch.)
2. With dispatch off beacon, beacon source was status-fallback-only.
3. Removed `internal/sources/beacon`, the `case beacon.Available()`
   arm, and the `beacon.Available()` guards; updated the `default`
   "no project source" error to drop the beacon mention.
4. Dropped the now-stale `reference_beacon_cli_seam` risk: with the
   adapter gone, a beacon `--json` schema change can no longer
   break commandem.

Execution trigger: step 1 was done first (a pure improvement).
Steps 3-4 fired when the registry became the de facto system of
record (the status beacon-fallback arm was observed dead in normal
use). All steps completed 2026-05.

## Releases

Tags follow semver: `v0.1.0`, `v0.2.0`, etc. **There is no hand-maintained version constant** — that was the bug `cmd/commandem/version.go` replaces. The tag *is* the version: `make install` stamps it via `git describe`, and `go install ...@vX.Y.Z` reports it from the module build info. So a release is just the tag — nothing in source to bump:

```bash
git tag -a v0.X.0 -m "summary of release"
git push origin --tags
```

After tagging, `commandem version` on a clean checkout reports the new tag, and `commandem version --check` on older installs reports it as available.

## Passive Claude model catalog cache

The macOS app keeps its last usable Claude model catalog in the resolved
Commandem support directory as `claude-models-<account-key>.json`. The key is the
account name encoded with Base64 and `/` replaced by `_`; it separates accounts,
not secrets. The JSON has `schema_version = 1`, provider and account identity,
fetch time, model IDs and observed labels. It contains no authentication tokens
or permission grants and supplies no authority to run a tool or select an account.
The five built-in Claude choices remain available without the file.

There is no migration or new dependency. Loading and saving run away from menu
rendering. A nonblocking per-file lock covers validation and replacement. A save
uses an exclusive private `0600` temporary file, complete writes, file sync,
rename and directory sync. A future schema is refused and left unchanged on
both reads and writes. Invalid current-schema bytes are copied exclusively to
`<filename>.corrupt-<UUID>` before the invalid original is removed; if preservation
fails, the operation refuses rather than replacing those bytes. Non-regular,
symlinked or oversized cache files are refused. These are local recovery rules,
not a new power-loss guarantee.

A failed, empty or malformed refresh retains the last usable in-memory choices.
The menu quietly identifies cached choices or a refresh failure. The choice and
label accessors and menu construction read memory only; app launch and menu-open
events schedule the shared refresh path asynchronously.
