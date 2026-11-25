# Commandem for Android

Native Kotlin + Jetpack Compose client. See
`docs/design-client-architecture.md` at the repo root for where this fits
among the Mac/iOS/web/Windows clients, and the roadmap Mission "Android:
Native Kotlin + Jetpack Compose client at iOS parity" for scope.

**P0 status (shipped):** one screen, the attention-bucketed project list
(Needs attention / Active / Idle), rendered from a checked-in JSON fixture
shaped exactly like a real `GET /api/status` response. No network client.

**P1 status (shipped): iOS parity for the read surfaces, plus
ack/snooze dispatch.** A real `HttpCommandemApi` (`data/CommandemApi.kt`,
plain `HttpURLConnection` + suspend functions -- no HTTP client dependency)
replaces the fixture for everyday use:

- **Setup** (`ui/SetupScreen.kt`): first-run server URL + bearer token
  entry, validated against a live `GET /api/status` before saving. The
  connection is stored by `data/SecureCredentialStore.kt`, AES-256-GCM
  encrypted under a key that never leaves the Android Keystore (not the
  `androidx.security` Jetpack library, which has sat in alpha for years --
  see that file's doc comment).
- **Status home** (`ui/StatusScreen.kt` + `ui/ScreenHosts.kt`'s
  `HomeScreenHost`): the same three-bucket list, now live, with a refresh
  action and taps into a project's detail.
- **Inbox** (`ui/InboxScreen.kt`): read-only `GET /api/inbox`, the unified
  "needs you" view, already ranked by the server.
- **Queue** (`ui/QueueScreen.kt`): `GET /api/queue`, "paged" via the
  server's own `?limit=N` contract (there is no cursor pagination
  server-side; in-flight runs are never capped, only the finished tail
  is) -- a "Load more" button requests a larger limit.
- **Project detail** (`ui/ProjectDetailScreen.kt`): summary, suggestion,
  git state, checks, plus **Acknowledge**/**Snooze 24h** buttons that POST
  `/api/dispatch`. Mutation controls start disabled until an authenticated
  `/api/health` probe confirms both `device_scope=dispatch` and
  `allow_dispatch=true`. Read, unknown, missing, or disabled authority
  keeps actions disabled with an explanation. Each mutation rechecks
  authority; a subsequent HTTP 403 retains the server's actual message.

**P2 status (this revision): chat read+converse, approvals, roadmap,
kill/enqueue dispatch, and one-time-code pairing -- iOS parity for the
remaining high-value surfaces.** Response payloads and the registered
dispatch/chat/approval requests use generated Kotlin
classes from the canonical `internal/contract` registry; domain models
remain separate for presentation. `make generate-contract-kotlin` reads
checked-in `contract/schema/*.v1.json` into the ignored
`contract/gen/kotlin/` source set. Each canonical payload has its own
`app.commandem.android.contract.<payload_id>` package to avoid quicktype
nested-class collisions. `make android-test` generates these files first.

Pairing keeps its small unauthenticated `{code,name}` request builder; its
response is generated.

The shared payload IDs are `chat_sessions`, `chat_session_messages`,
`dispatch`, `approvals`, `roadmap`, `pair_devices`, `health`, and the P1
read surfaces. This reconciliation adds only six missing payloads:
`chat_options`, `chat_turn_request`, `dispatch_request`,
`approval_decision_request`, `approval_decision_response`, and
`pair_response`. Approval success is `{ok,id,decision}`, matching the
actual handler, rather than the generic dispatch `{ok,error}` shape.

Kotlin generation makes properties optional for older-server reads;
canonical schemas keep their original requiredness. Adapters provide
safe presentation defaults. Missing capability fields always deny
mutation. The existing status `review_total` and transcript paging fields
remain in the generated contract; this client does not invent them or
recompute the server's counts.

- **Chat** (`ui/ChatSessionsScreen.kt`, `ui/ChatScreen.kt`,
  `data/ChatDecoders.kt`, `data/ChatTurnReducer.kt`): `GET /api/sessions`
  lists a project's chat history (folding in workbench-lane sessions, like
  the Mac/iOS surfaces do); `GET /api/session` reads a transcript;
  `POST /api/chat` streams one turn's NDJSON `ChatEvent` lines, folded by
  the pure `ChatTurnState.fold` reducer into a live-updating assistant
  reply. A fresh UUID `idempotency_key` is minted per send (the server's
  `idemGuard` rejects a retried duplicate with 409 rather than spending a
  second turn). SCOPE CUT, deliberate: this is the plain read+converse
  turn only -- interactive tool-approval (`approve`), mid-turn steering,
  tool-call/thinking-block rendering, and the paged "load older messages"
  affordance (the wire already returns `has_more`/`next_before`; no gesture
  wired to it yet) are later passes, the same QueueScreen-paging precedent
  P1 set.
- **Options chips** (`data/OptionsBlock.kt`, `ui/ChatScreen.kt`'s
  `OptionsChips`): the root CLAUDE.md "Ask with options, never prose
  questions" directive's client half. A fenced ` ```options `/
  ` ```options-multi ` block in an assistant message renders as tappable
  chips (single-choice sends on tap; multi-select is checkboxes + a
  "Use N selected" button) instead of raw markdown -- a choice never
  requires typing. Pure parser, no Compose dependency, fully JVM-tested.
- **Access modes** (`data/AccessModes.kt`, `data/ChatAccessController.kt`,
  `ui/AccessControls.kt`): the composer's Access menu sets the permission
  mode sent as `mode` on every `POST /api/chat` (before 2026-11-24 the
  phone sent none, so every phone chat ran in Ask). The modes, labels,
  per-agent gating and warnings are the Mac's (`ChatModePrefs`,
  `ProviderPermissionDisclosure`): Plan, Ask, Accept edits, Auto, Full;
  Plan is listed but disabled for Gemini and Copilot with the reason;
  Gemini shows its Ask and Deny rules warning. The mode is saved per chat
  (project + session id) in a private preferences file that is excluded
  from backup; a chat the server has not named yet keeps its mode in
  memory until it gets an id. The agent is fixed to Claude for now: the
  phone has no agent picker yet, so the gating for other agents is
  covered by JVM tests rather than reachable in the app.
- **Owner check** (`data/OwnerUnlock.kt`, `data/AndroidOwnerCheck.kt`,
  `ui/SettingsScreen.kt`): Settings > Security has "Require biometrics or
  screen lock for Full access and remembered approvals", off by default.
  When on, switching a chat to Full and sending a remembered approval
  scope each need the unlock window open: one BiometricPrompt check
  (Class 3 biometric or the screen lock from API 30; any enrolled
  biometric or the screen lock on API 26 to 29) lasts until the app has
  been in the background for more than 10 minutes, the screen turns off,
  the owner taps Lock now, or the process restarts. A failed or canceled
  check changes nothing. Turning the setting off needs one fresh check;
  turning it on needs none. The check guards the switch, not each
  message: a chat already saved as Full stays Full. Settings opens from
  the Approvals top bar and from the Access menu.
- **Approvals** (`ui/ApprovalsScreen.kt`): `GET /api/approvals` (the
  redacted, paired-device-safe projection -- socket/nonce/owner PID stay
  server-only) plus Allow/Deny buttons POSTing
  `/api/approvals/decision`. Allow/Deny follow the same fail-closed
  calling-device permission checks as dispatch and chat.
- **Roadmap** (`ui/RoadmapScreen.kt`): read-only `GET /api/roadmap` --
  the cross-project rollup + Mission board + campaign list. Roadmap
  MUTATION (editing a Mission) stays a Mac-side `commandem roadmap`
  action for this phase.
- **Kill / enqueue dispatch**: `ui/QueueScreen.kt` grows a Kill button on
  any non-terminal run (`isKillablePhase`, dispatch `kill --run <id>`);
  `ui/ProjectDetailScreen.kt` grows a "Queue a task" form (dispatch
  `enqueue <project> "<task>"`, STAGING only -- nothing executes until the
  owner's `commandem runner` picks it up). Both reuse the exact same
  generic `CommandemApi.dispatch(action, project, flags)` P1's ack/snooze
  already exercise; no new wire plumbing was needed on the Go side beyond
  relocating `webDispatchRequest`/`webDispatchResponse` into
  `internal/contract`.
- **Pairing by one-time code** (`ui/SetupScreen.kt`, `data/Pairing.kt`,
  `data/PairingPayload.kt`): `commandem pair`'s "Manual entry: URL + Code"
  fallback -- the SAME code a scanned QR encodes, typed instead of scanned
  -- exchanged for a per-device revocable token via the unauthenticated
  `POST /api/pair`. This is now the PRIMARY Setup flow; the P1 manual
  bearer-token entry stays as "Advanced: manual token" underneath (for a
  static `--token-file` token, which has no one-time code of its own).
  `PairingPayload.parse` (pure, hand-parsed rather than `java.net.URI`
  because the Go side embeds an un-percent-encoded nested URL) is ready
  for a future QR-camera entry point to feed, but no camera UI is wired
  yet -- see "Deferred" below for why.

Deferred to a later pass (not required by this Mission phase, recorded so
a future contributor doesn't assume they're missing):

- **QR camera scanning.** `PairingPayload` (the parse half) is built and
  JVM-tested; the CAMERA-permission + preview UI is not. Reasoning: this
  repo's only verification floor without a physical device is JVM tests
  plus a HEADLESS emulator (`-no-window`), which has no real camera feed
  to scan a QR code from -- wiring a scanning library (e.g.
  `zxing-android-embedded`, no Play Services needed) would add a
  dependency and a permission flow this pass could not actually exercise
  end to end. The one-time-code TEXT entry above covers the same "pair
  without pasting a 64-char bearer token" goal without that gap.
- Multi-server profiles, sign-out/clear-connection UI, swipe-to-ack/
  snooze on list rows, inbox plan approve/deny, and colors from
  the shared design tokens in `contract/gen/DesignTokens.kt`. The tokens
  exist; applying them in `ui/theme/Theme.kt` remains deferred.
- Chat: interactive tool-approval/steering, tool-call and thinking-block
  rendering and "load older messages" paging.

## Toolchain

- JDK 17 or 21 (JDK 17 is verified; the Makefile defaults `ANDROID_JAVA_HOME` to `openjdk@21`, override it with `ANDROID_JAVA_HOME=$(brew --prefix openjdk@17)/libexec/openjdk.jdk/Contents/Home` or use `openjdk@17` directly as below)
- Android SDK command-line tools, with `platform-tools`,
  `platforms;android-36`, `build-tools;36.0.0`, `emulator`, and
  `system-images;android-35;google_apis;arm64-v8a` installed
- No Android Studio required; this is a plain Gradle project

The project does not read `JAVA_HOME`/`ANDROID_SDK_ROOT` from your shell
profile. Set them per-invocation (or via `local.properties`, gitignored,
holding `sdk.dir=/path/to/sdk`):

```bash
export JAVA_HOME="$(brew --prefix openjdk@17)/libexec/openjdk.jdk/Contents/Home"
export ANDROID_SDK_ROOT=/opt/homebrew/share/android-commandlinetools
export ANDROID_HOME="$ANDROID_SDK_ROOT"
export PATH="$ANDROID_SDK_ROOT/platform-tools:$ANDROID_SDK_ROOT/emulator:$PATH"
```

## Build

```bash
make generate-contract-kotlin
cd android
./gradlew assembleDebug
```

The Gradle wrapper downloads Gradle 8.11.1 into `~/.gradle` on first run (one
time per machine); every subsequent build is local. The debug APK lands at
`android/app/build/outputs/apk/debug/app-debug.apk`.

## Test

```bash
# From the repo root, sets JAVA_HOME/ANDROID_SDK_ROOT for the build only:
make android-test

# Equivalent, run directly from android/:
./gradlew testDebugUnitTest                 # JVM unit tests (decoder, etc.)
./gradlew connectedDebugAndroidTest         # instrumented Compose UI test
                                             #   (needs a running device/emulator)
```

`make android-test` always runs the unit tests; it runs the instrumented
suite only if `adb devices` shows a connected device or emulator, and
prints a note and skips it otherwise (it does not start an emulator for
you -- see below).

### Running the instrumented test on an emulator

```bash
# One-time: create an AVD from the arm64 system image (fast on Apple
# silicon -- it uses the Hypervisor framework, not an x86 image under
# emulation).
avdmanager create avd -n commandem-test \
  -k "system-images;android-35;google_apis;arm64-v8a" -d pixel_6

# Start it headless:
emulator -avd commandem-test -no-window -no-audio -no-boot-anim &

# Wait for boot, then run the instrumented test:
adb wait-for-device
adb shell 'while [ "$(getprop sys.boot_completed)" != "1" ]; do sleep 1; done'
make android-test

# Shut it down when done:
adb -s emulator-5554 emu kill
```

Before starting a Gradle build or the emulator, check whether another heavy
build is already running on the machine (`pgrep -fl 'swift-build|swift-test|
xcodebuild|GradleDaemon'`) -- this machine is shared. Run Gradle with
`--no-daemon` (the `android-test` target already does) or stop the daemon
(`./gradlew --stop`) when finished, and shut the emulator down when done.

The nine instrumented cases cover status, approval callbacks, read/unknown
mutation controls, pairing, chat history, and roadmap. They capture nine
PNGs from actual Compose rendering. AGP normally uninstalls test APKs at
the end, deleting app-specific external files too. To retain screenshots
for inspection on the owned `commandem-test` emulator, run the UI checks
with this temporary flag (verified with pinned AGP 8.7.3):

```bash
cd android
ANDROID_SERIAL=emulator-5554 nice -n 10 ./gradlew connectedDebugAndroidTest \
  --no-daemon --max-workers=2 -Pkotlin.compiler.execution.strategy=in-process \
  -Pandroid.injected.androidTest.leaveApksInstalledAfterRun=true
adb -s emulator-5554 pull /sdcard/Android/data/ai.commandem.android/files/screenshots ./captures
# After inspection, remove the test APKs from this emulator:
adb -s emulator-5554 uninstall ai.commandem.android.test
adb -s emulator-5554 uninstall ai.commandem.android
```

Verify `adb -s emulator-5554 emu avd name` reports `commandem-test` before
these commands. Keep the SDK/JDK environment from the Toolchain section.
The temporary retention flag is for artifact inspection; ordinary
`make android-test` keeps its default APK cleanup.

## Install on a USB-connected phone

```bash
cd android
./gradlew installDebug
```

This installs straight to whichever device `adb devices` reports (plug in
your phone, enable USB debugging in Developer Options, accept the "Allow
USB debugging" prompt on the phone). Uninstall with:

```bash
adb uninstall ai.commandem.android
```

`./gradlew installDebug` fails loudly if zero or more than one device is
connected (`adb devices` for a sanity check; `-d`/`-e` or `ANDROID_SERIAL`
to disambiguate multiple).

## Transport and release

### Which addresses the app will connect to

- `https://` to any host. When the pairing link carries
  `pin=sha256/<base64>` (the SHA-256 of the Mac certificate's public key),
  the app saves it with the token and refuses a server whose key differs.
  The Mac's certificate is self-signed, so the pin is what identifies it.
  Without a pin, the system certificate authorities decide.
- `http://` only to a Tailscale address (`100.64.0.0/10`,
  `fd7a:115c:a1e0::/48`) or to the device itself. A name such as a MagicDNS
  name is resolved first; every answer must be in range, and the app then
  dials the checked address. Any other plain http address is refused before
  a socket opens, with a message that says why.

Android's network security config cannot express an address range, so
`res/xml/network_security_config.xml` permits cleartext and
`data/Transport.kt` is the gate. `TransportGateTest` fails if another main
source opens a connection itself. Before this gate the app targeted SDK 35
with no cleartext allowance, and the on-device test showed every `http://`
pairing failing with "Cleartext HTTP traffic to 127.0.0.1 not permitted".

Tests: `HostPolicyTest`, `SpkiPinTest`, `PinnedHttpsPairingTest` (a real
https server with a throwaway self-signed certificate) and
`TransportGateTest` run on the JVM. `LoopbackPairingDeviceTest` runs on a
device or emulator, under the platform's real network policy.

Limits: the manual-token path under "Advanced" has no pin field, so it works
over Tailscale http or https with a publicly trusted certificate only. A pin
is checked against the certificate's key, not its expiry date.

### Offline demo

On the setup screen, choose **Try demo** to browse the sample fleet, Inbox,
queue, approvals, roadmap, and chat. The demo is read-only, works offline, and
does not save or load real server credentials. Choose **Exit demo** to return
to setup. The privacy policy is linked from setup and paired Settings.

### Signed release bundle

```bash
make android-release                             # build, sign, verify
make android-release ANDROID_RELEASE_ARGS=--check   # configuration check only
```

The upload key is held by the owner and is never in this repository. The
build reads it from four environment variables
(`COMMANDEM_ANDROID_KEYSTORE`, `COMMANDEM_ANDROID_KEYSTORE_PASSWORD`,
`COMMANDEM_ANDROID_KEY_ALIAS`, `COMMANDEM_ANDROID_KEY_PASSWORD`) or from the
gitignored `android/keystore.properties` (`storeFile`, `storePassword`,
`keyAlias`, `keyPassword`). With neither, `make android-release` stops with
a message and builds nothing. After the build it rejects a bundle that is
unsigned or signed with the Android debug key. It never uploads.

Store listing drafts for the owner are in `store/`: `privacy-policy.md` (to
host at a public URL) and `data-safety.md` (answers for the Data safety
form).

No em-dashes in user-facing text: `CopyLintTest` scans `strings.xml` and the
string literals in the main Kotlin sources.

## Project layout

```
android/
├── settings.gradle.kts, build.gradle.kts, gradle.properties
├── gradle/libs.versions.toml      - version catalog (one place to bump a dep)
├── gradle/wrapper/                - committed Gradle wrapper
└── app/
    ├── build.gradle.kts           - applicationId ai.commandem.android,
    │                                 minSdk 26, targetSdk/compileSdk 36
    └── src/
        ├── main/
        │   ├── AndroidManifest.xml             - INTERNET permission (P1)
        │   ├── kotlin/app/commandem/android/
        │   │   ├── MainActivity.kt             - loads the saved Connection,
        │   │   │                                  hosts CommandemNavHost
        │   │   ├── model/StatusModels.kt       - domain types every screen
        │   │   │                                  renders (Project, InboxItem,
        │   │   │                                  Run, ProjectDetail, ...)
        │   │   ├── data/
        │   │   │   ├── WireTypes.kt            - aliases to generated canonical
        │   │   │   │                             status/inbox/queue/project/dispatch types
        │   │   │   ├── GoTime.kt               - Go zero-time ("0001-01-01")
        │   │   │   │                             -> null
        │   │   │   ├── StatusDecoder.kt        - tolerant /api/status decode
        │   │   │   ├── ApiDecoders.kt          - tolerant /api/inbox,
        │   │   │   │                             /api/queue, /api/project decode
        │   │   │   ├── ChatDecoders.kt         - P2: GET /api/sessions,
        │   │   │   │                             /api/session, /api/chat/options,
        │   │   │   │                             off the GENERATED contract types
        │   │   │   ├── ChatTurnReducer.kt      - pure ChatEvent-stream folder
        │   │   │   │                             (text accumulation, session id,
        │   │   │   │                             done/error) backing ChatScreenHost
        │   │   │   ├── ApprovalDecoder.kt      - P2: GET /api/approvals
        │   │   │   ├── RoadmapDecoder.kt       - P2: GET /api/roadmap
        │   │   │   ├── PairDecoder.kt          - P2: POST /api/pair response +
        │   │   │   │                             GET /api/pair/devices
        │   │   │   ├── Pairing.kt              - P2: pairDevice(), the
        │   │   │   │                             UNAUTHENTICATED one-time-code
        │   │   │   │                             exchange (no Connection yet)
        │   │   │   ├── PairingPayload.kt       - P2: parses a
        │   │   │   │                             commandem://pair?u=..&c=.. QR
        │   │   │   │                             payload (pure; no camera UI yet)
        │   │   │   ├── OptionsBlock.kt         - P2: parses a fenced
        │   │   │   │                             ```options/```options-multi
        │   │   │   │                             block out of a chat message
        │   │   │   ├── CommandemApi.kt         - the HTTP client (interface +
        │   │   │   │                             HttpCommandemApi over
        │   │   │   │                             HttpURLConnection); also the
        │   │   │   │                             URL-building/paging/dispatch-
        │   │   │   │                             body pure helpers, plus P2's
        │   │   │   │                             sessions/sessionMessages/
        │   │   │   │                             chatOptions/sendChatTurn
        │   │   │   │                             (streaming NDJSON)/approvals/
        │   │   │   │                             approvalDecision/roadmap/
        │   │   │   │                             pairDevices
        │   │   │   ├── SecureCredentialStore.kt - Keystore-encrypted
        │   │   │   │                              server URL + token storage
        │   │   │   └── StatusRepository.kt     - P0's fixture seam; unused by
        │   │   │                                  MainActivity now, kept for a
        │   │   │                                  future demo mode
        │   │   └── ui/
        │   │       ├── CommandemNavHost.kt     - Setup/Home/Inbox/Queue/
        │   │       │                             Approvals/Roadmap/ProjectDetail/
        │   │       │                             ChatSessions/Chat nav graph
        │   │       ├── ScreenHosts.kt          - per-screen network-aware
        │   │       │                             wrappers (LoadState + fetch
        │   │       │                             + dispatch), kept apart from
        │   │       │                             the plain screen composables
        │   │       │                             below so those stay I/O-free
        │   │       ├── SetupScreen.kt          - P2: one-time-code pairing
        │   │       │                             (primary) + manual token
        │   │       │                             (advanced fallback)
        │   │       ├── StatusScreen.kt         - the P0 screen, now with
        │   │       │                             navigation hooks (+ P2's
        │   │       │                             Approvals/Roadmap entry points)
        │   │       ├── InboxScreen.kt          - also defines the shared
        │   │       │                             LoadState<T> + Loading/Error/
        │   │       │                             Empty box composables
        │   │       ├── QueueScreen.kt          - paged via ?limit=N, + P2's
        │   │       │                             Kill button (isKillablePhase)
        │   │       ├── ProjectDetailScreen.kt  - + Acknowledge/Snooze 24h,
        │   │       │                             P2's Chat entry point + Queue
        │   │       │                             a task (enqueue) form
        │   │       ├── ApprovalsScreen.kt      - P2: Allow/Deny
        │   │       ├── RoadmapScreen.kt        - P2: read-only
        │   │       ├── ChatSessionsScreen.kt   - P2: one project's chat list
        │   │       ├── ChatScreen.kt           - P2: transcript + composer +
        │   │       │                             tappable options chips
        │   │       ├── Labels.kt               - raw wire string -> display
        │   │       │                             string (agent Phase, inbox Kind,
        │   │       │                             P2's roadmap Mission status)
        │   │       ├── StatusPalette.kt        - mirrors ios/Sources/
        │   │       │                             StatusPalette.swift
        │   │       └── theme/Theme.kt          - Material3 light/dark
        │   └── assets/fixtures/status_sample.json  - checked-in fixture,
        │                                              shaped exactly like a
        │                                              real /api/status body
        ├── test/kotlin/.../data/                    - JVM unit tests: each
        │   │                                           decoder's conformance
        │   │                                           cases (P2's new decoders
        │   │                                           read the checked-in
        │   │                                           ../../contract/fixtures/
        │   │                                           <payload>/normal.json
        │   │                                           files directly -- the
        │   │                                           SAME fixtures the Go
        │   │                                           schema drift test uses),
        │   │                                           CommandemApiTest (pure
        │   │                                           helpers + real HTTP
        │   │                                           round-trips against
        │   │                                           FakeHttpServer, a
        │   │                                           hand-rolled ServerSocket
        │   │                                           server -- see its doc
        │   │                                           comment for why
        │   │                                           com.sun.net.httpserver
        │   │                                           doesn't resolve here),
        │   │                                           OptionsBlockTest,
        │   │                                           PairingPayloadTest,
        │   │                                           ChatTurnReducerTest
        ├── test/kotlin/.../ui/                       - LabelsTest,
        │                                                QueueScreenPagingTest,
        │                                                IsKillablePhaseTest
        └── androidTest/kotlin/.../                   - StatusScreenTest,
                                                         ApprovalsScreenTest
                                                         (emulator UI tests)
```

## Why `kotlinx.serialization` and not `org.json`

Android ships `org.json` for free, but its classes are stubbed out in the
JVM unit-test classpath by default (a well-known AGP gotcha --
`testOptions.unitTests` or Robolectric is needed to use the real
implementation). `kotlinx.serialization-json` is pure JVM, needs none of
that, is officially maintained by JetBrains, and expresses "tolerate
unknown fields / default missing optionals" (`ignoreUnknownKeys`,
per-field Kotlin defaults) without a hand-rolled parser. Recorded here the
way a Go dependency addition is recorded in the root CLAUDE.md: a
deliberate choice, not a default.

## Why `androidx.biometric`

The owner check needs BiometricPrompt with the screen lock as fallback.
The platform class only exists from API 28 and only accepts an
authenticator set from API 30; this app's floor is API 26.
`androidx.biometric` 1.1.0 (stable, Google-maintained, Apache 2.0) is the
supported way to cover 26 to 29, and it is why `MainActivity` is a
`FragmentActivity`. It merges the normal-level `USE_BIOMETRIC` and `USE_FINGERPRINT` permissions
into the manifest; no data leaves the device and the app never sees
biometric data, only success, failure or cancel.

## Reconciliation validation

This unit qualified actual HTTP failures before its fixes: unauthorized
mutations reached the fake endpoint, malformed pairing successes returned
empty credentials, and incomplete or mismatched approval receipts reported
completion. Matching tests now pass: 156 JVM cases (including the original
95), nine instrumented Compose cases, and nine inspected emulator images.
All fixtures and callbacks are synthetic; no provider calls or production
credential writes were used.

The canonical schema/C# drift checks, relevant Go handlers, web TypeScript
check and 62 web tests pass. The regenerated portable C# contract library
also builds. This is local qualification for coordinator integration;
physical-device acceptance, the full integration suite, QR camera scanning,
push and widgets remain open. Screen capability state comes from its last
host probe; every mutation independently probes current authority again.

## The contract this client decodes

`GET /api/status` (see `cmd/commandem/web.go`'s `webStatusResponse` /
`webProjectJSON`, and `ios/Sources/Models.swift`'s `StatusResponse` /
`Project`, which decode the identical payload):

```json
{
  "attention": [ { "name": "...", "working_dir": "...", "bucket": "attention",
                    "summary": "...", "tags": "...", "suggest": "...",
                    "git_branch": "...", "git_dirty": true,
                    "git_ahead": 1, "git_behind": 0 } ],
  "active": [ ... ],
  "idle": [ ... ],
  "ts": "2026-10-14T05:30:00Z",
  "refresh_ms": 3000
}
```

`git_branch`/`git_dirty`/`git_ahead`/`git_behind` are Go `omitempty`: a
project with no git repo (`p.Git == nil` server-side -- e.g. a folder-scoped
Documents/Simple workspace) omits all four keys rather than sending
`null`/`false`/`0`. `StatusDecoder` and the checked-in fixture's
`isla-research` entry both exercise that case. This client's decoder is
deliberately tolerant of fields it does not yet recognize (a newer server)
and fields it expects that an older server omits -- see
`StatusDecoderTest` for the conformance cases, which
`docs/design-client-architecture.md` names as the first entries in what
becomes a shared, generated conformance suite once the versioned API
contract Mission ships.

`data/WireTypes.kt` now aliases the generated types for all P1 read and
dispatch payloads. `StatusDecoder.kt` and `ApiDecoders.kt` convert those
nullable wire properties into the stable domain models, so the UI does
not depend on generator naming or older-server omissions. P2 decoders use
the same pattern. The canonical schemas remain the wire source of truth;
client tolerance does not claim that a partial request meets every schema
requirement.
