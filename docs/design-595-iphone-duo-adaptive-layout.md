---
mission_id: m-d6bee83a
---
# Mission 595: iPhone Duo adaptive layout

## Trigger

Apple's iPhone Duo adds an outer compact display, a regular-width inner
display, asymmetric safe areas, vertical system bars, split view, and partially
folded poses. Commandem currently passes an iPhone 16 simulator suite, but that
suite cannot prove that its five-root-tab shell, chat composer, review controls,
and sheets remain usable while the scene resizes across those configurations.

## Evidence

- The local machine has Xcode 27.0 with iOS 18.2 and 26.5 runtimes. Its device
  catalog now exposes the iPhone Duo profile after Xcode 27.1 beta was installed,
  but the profile declares `minRuntimeVersion = 27.1` and neither installed
  runtime is compatible. A direct iOS 26.5 creation attempt fails with
  CoreSimulator `SimError 403: Incompatible device`. Apple's command-line
  downloader no longer offers the iOS 27.1 beta runtime.
- Commandem uses standard `NavigationStack`, `TabView`, `List`, `Form`, sheets,
  toolbars, and safe-area insets. It does not reference `UIScreen.main` or infer
  layout from device idiom or orientation.
- The root shell always presents five bottom tabs. That is a poor use of the
  regular-width inner display, where Apple recommends standard split navigation
  or a sidebar.
- The in-chat approval sheet pins a 360-point height. A fixed sheet detent can
  fight the system's fold avoidance and compact-height adaptations.
- Project generation and the existing simulator gate can test compact and
  regular-width behavior before the Duo runtime is installed, but only Xcode
  27.1 can validate actual hinge poses, asymmetric reserved regions, and fold
  transitions.

## Mechanism

The risk is not a device-name check. It is a layout contract that assumes one
compact phone canvas. Standard SwiftUI containers already receive the scene's
available size and safe areas, so Commandem should choose navigation from the
horizontal size class, allow system presentations to choose safe geometry, and
keep interactive foreground content inside the proposed safe area. Duo-specific
hinge or reserved-region APIs are justified only if the simulator shows a
remaining collision after those standard adaptations.

## Change

1. Make the root navigation policy explicit and testable:
   - compact width keeps the five-tab phone shell;
   - regular width uses `NavigationSplitView` with the five destinations in a
     sidebar and the selected feature in the detail column;
   - selection survives live compact/regular transitions.
2. Replace the fixed-height approval presentation with adaptive medium/large
   system detents and scrollable content so the system can avoid the fold.
3. Give root destinations stable accessibility identifiers and add rendered
   checks for both compact tabs and regular sidebar navigation.
4. Run the existing iPhone suite and a regular-width iPad simulator check now.
5. Install Xcode 27.1 beta side by side, add the iPhone Duo runtime, then verify:
   closed portrait and landscape, fully open portrait and landscape, partially
   folded book and tabletop poses, both split-view sides, keyboard/composer,
   Review decisions, sheets, themes, Dynamic Type, and rotation/resizing while
   a chat is active.
6. Add iOS 27.1 reserved-region or hinge handling only for collisions observed
   in step 5. Guard any such APIs with availability so iOS 17 remains supported.

## Repeatable Duo evidence lane

`scripts/ios_duo.py` turns the remaining device check into a fail-closed gate:

- `make ios-duo-status` reads the Duo profile's actual minimum runtime and
  distinguishes a visible device type from a compatible runtime;
- `make ios-duo-prepare` creates and boots only the real Duo device type on a
  compatible runtime;
- `make ios-duo-test` runs the complete unit and UI scheme on that exact
  destination and retains the local result bundle;
- after selecting each pose in Simulator, `make ios-duo-capture DUO_POSE=book`
  records a PNG plus content-free Xcode, runtime, device-type, geometry, display,
  and digest metadata; and
- `make ios-duo-verify` refuses closure unless all eight named poses have valid,
  unchanged screenshots and matching metadata.

CoreSimulator exposes screenshot and screen-geometry commands but no public
fold-pose command. The operator must select book/tabletop/open/closed/split
poses in Simulator; the harness captures and audits the resulting state. Local
evidence is gitignored because it is a verification artifact, not source.

## Non-goals

- Do not hard-code iPhone Duo dimensions, detect it by model name, or branch on
  device idiom/orientation.
- Do not add a decorative hinge visualization or a second-display experience.
- Do not raise the deployment target merely to use Duo-specific APIs.

## Verification and closure

The implementation increment can land when logic tests, the complete iPhone 16
simulator scheme, and a regular-width rendered navigation test pass. The Mission
stays open until Xcode 27.1's iPhone Duo simulator verifies every pose in step 5
with captured evidence. A simulator absence or a compatibility-mode launch is
not a pass.

As of 2026-09-29, the harness itself is proven by five unit tests and its live
preflight correctly exits 2 with the observed blocker: Duo needs iOS 27.1 or
newer, while the installed runtimes are iOS 18.2 and 26.5. This is readiness
evidence, not device or pose evidence, so the Mission remains open.

A later Xcode 27.2 probe installed the 8.19 GB iOS 27.2 runtime and convicted a
second compatibility dimension: CoreSimulator's runtime metadata does not list
the iPhone Duo among that runtime's `supportedDeviceTypes`, and `simctl create`
returns `SimError 403: Incompatible device` despite the version satisfying the
profile's 27.1 minimum. The harness now requires both the minimum version and
the runtime's explicit device-support declaration. This keeps `status` aligned
with `prepare`; it still does not count as pose evidence.

## Sources

- [Get ready for iPhone Duo](https://developer.apple.com/iphone-duo/)
- [Prepare your app for iPhone Duo](https://developer.apple.com/videos/play/tech-talks/111461/)
- [Design for iPhone Duo](https://developer.apple.com/videos/play/tech-talks/111466/)
- [Xcode 27.1 beta release notes](https://developer.apple.com/documentation/xcode-release-notes/xcode-27_1-release-notes)
