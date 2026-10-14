# Commandem for Android

Native Kotlin + Jetpack Compose client. See
`docs/design-client-architecture.md` at the repo root for where this fits
among the Mac/iOS/web/Windows clients, and the roadmap Mission "Android:
Native Kotlin + Jetpack Compose client at iOS parity" for scope.

**P0 status (this skeleton):** one screen, the attention-bucketed project
list (Needs attention / Active / Idle), rendered from a checked-in JSON
fixture shaped exactly like a real `GET /api/status` response. No network
client yet -- that is a later phase, once this client reads from the
versioned API contract Mission instead of a local fixture.

## Toolchain

- JDK 21 (`brew install openjdk@21`)
- Android SDK command-line tools, with `platform-tools`,
  `platforms;android-35`, `build-tools;35.0.0`, `emulator`, and
  `system-images;android-35;google_apis;arm64-v8a` installed
- No Android Studio required; this is a plain Gradle project

The project does not read `JAVA_HOME`/`ANDROID_SDK_ROOT` from your shell
profile. Set them per-invocation (or via `local.properties`, gitignored,
holding `sdk.dir=/path/to/sdk`):

```bash
export JAVA_HOME="$(brew --prefix openjdk@21)/libexec/openjdk.jdk/Contents/Home"
export ANDROID_SDK_ROOT=/opt/homebrew/share/android-commandlinetools
export ANDROID_HOME="$ANDROID_SDK_ROOT"
export PATH="$ANDROID_SDK_ROOT/platform-tools:$ANDROID_SDK_ROOT/emulator:$PATH"
```

## Build

```bash
cd android
./gradlew assembleDebug
```

The Gradle wrapper downloads Gradle 8.9 into `~/.gradle` on first run (one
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

The instrumented test writes a screenshot of the rendered status screen to
the emulator's app-specific external storage
(`/sdcard/Android/data/app.commandem.android/files/screenshots/
status_screen.png`); pull it to inspect:

```bash
adb pull /sdcard/Android/data/app.commandem.android/files/screenshots/status_screen.png .
```

## Install on a USB-connected phone

```bash
cd android
./gradlew installDebug
```

This installs straight to whichever device `adb devices` reports (plug in
your phone, enable USB debugging in Developer Options, accept the "Allow
USB debugging" prompt on the phone). Uninstall with:

```bash
adb uninstall app.commandem.android
```

`./gradlew installDebug` fails loudly if zero or more than one device is
connected (`adb devices` for a sanity check; `-d`/`-e` or `ANDROID_SERIAL`
to disambiguate multiple).

## Project layout

```
android/
├── settings.gradle.kts, build.gradle.kts, gradle.properties
├── gradle/libs.versions.toml      - version catalog (one place to bump a dep)
├── gradle/wrapper/                - committed Gradle wrapper
└── app/
    ├── build.gradle.kts           - applicationId app.commandem.android,
    │                                 minSdk 26, targetSdk/compileSdk 35
    └── src/
        ├── main/
        │   ├── AndroidManifest.xml
        │   ├── kotlin/app/commandem/android/
        │   │   ├── MainActivity.kt
        │   │   ├── model/StatusModels.kt      - domain types the UI renders
        │   │   ├── data/
        │   │   │   ├── WireTypes.kt           - @Serializable wire DTOs,
        │   │   │   │                            field-for-field mirror of
        │   │   │   │                            cmd/commandem/web.go
        │   │   │   ├── GoTime.kt              - Go zero-time ("0001-01-01")
        │   │   │   │                            -> null
        │   │   │   ├── StatusDecoder.kt       - tolerant JSON -> domain
        │   │   │   └── StatusRepository.kt    - the seam a future network
        │   │   │                                client replaces
        │   │   └── ui/
        │   │       ├── StatusScreen.kt        - the one P0 screen
        │   │       ├── StatusPalette.kt       - mirrors ios/Sources/
        │   │       │                            StatusPalette.swift
        │   │       └── theme/Theme.kt         - Material3 light/dark
        │   └── assets/fixtures/status_sample.json  - checked-in fixture,
        │                                              shaped exactly like a
        │                                              real /api/status body
        ├── test/kotlin/.../StatusDecoderTest.kt      - JVM unit tests
        └── androidTest/kotlin/.../StatusScreenTest.kt - emulator UI test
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

Once that Mission lands generated Kotlin types, only `data/WireTypes.kt`,
`StatusDecoder.kt`, and `StatusRepository.kt` need to change -- the UI
layer (`ui/StatusScreen.kt`) reads the stable domain model in
`model/StatusModels.kt` and does not know the wire shape exists.
