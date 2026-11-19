# macOS menubar shell, render-performance doctrine and diagnostics

Provider identity comes from `contract/tokens.json` and its generated clients.
Gemini uses a continuous left-to-right blue–red–yellow–green gradient, including
SwiftUI provider text, glyphs, chart bars, legend marks, avatar rings and drawn
provider rails. Each narrow rail spans the full gradient within its own bounds.
Color level Off remains monochrome; the other providers retain their existing
policies. The green stop is [Google Green 500, `#34A853`](https://partnermarketinghub.withgoogle.com/brands/android-enterprise/visual-identity/color-palette/);
the four-stop order is the owner's chosen Gemini treatment, not a claim that
Google specifies that gradient.

Fit provider text to 4.6:1 and opaque identity fills, glyphs and rails to 3:1 on
the actual host ground, including selected-dark states. Text above a translucent
provider capsule uses its actual composite ground. Low-alpha card, capsule and
pill washes are decorative backgrounds, not 3:1 identity marks. Never invent an
opaque ground or a contrast guarantee for an unknown material. The Gemini usage
hover panel paints its already-resolved host ground inside its existing bounds
so its gradient text has a known ground.

Single-ink surfaces use the Google-blue seed `#4285F4` through the existing ink
fitter: attributed transcript text and sender-dot glyphs, one-pixel timeline
hairlines, and native system-menu representations that accept only one ink.
Keep the transcript in one attributed document; do not add per-run views to draw
gradient text.

Gradient fitting prepares a bounded immutable sRGB ramp for each exact ground
and contrast role, choosing one common light/dark direction against the least
favourable actual background. Provider gradient glyphs and provider-only Gemini
avatars become cached 64-pixel bitmaps before display. The glyph raster is
decoded through its ICC profile; only opaque pixels below the 3:1 floor are
corrected, preserving passing pixels and the alpha mask. Repeated drawing does
no fitting or gradient allocation. An exceptional avatar raster allocation
failure caches the existing monochrome glyph rather than a gradient drawing
handler. Usage bars remain in the existing single Canvas, with prepared gradient
shading and no layer per bar or per frame.

> Moved verbatim from the root CLAUDE.md (original line ranges: 673,801 2346,2666). Unedited.

Diagnostic env var: **POLARIS_CHAT_TIMING=1** turns on per-phase
timing in both the Go chat proxy and the Swift PolarisChat client.
Use when chat-resume feels slow:

```bash
POLARIS_CHAT_TIMING=1 /Applications/Commandem.app/Contents/MacOS/Commandem
```

Prints `commandem-chat-timing: <ms> <phase>` lines to stderr at each
boundary (acquire-lock / spawn-claude / replay-N / hello / ready /
first-byte / flush). Cheap when off (one env lookup at start).

The menubar's SwiftUI render-storm watchdog (`RenderWatch`) is **ON BY
DEFAULT** (since 2026-07-21; opt out with **COMMANDEM_TRACE_RENDERS=0**).
A release build inlines view bodies, so a sample of a 100%-CPU freeze shows
only AttributeGraph internals and never *which* view is churning -- the
blindness that made the recurring freeze take hours to root-cause. It
shipped opt-in, and that was the mistake: THREE storms shipped in one day,
each found only after the user reported lag and someone sampled the process
by hand. Always-on means a storm names itself the moment it starts.

How it works: ~23 instrumented views `tick()` on every body eval (a locked
dict bump, ~20-50ns -- negligible against the render it measures); a
BACKGROUND sampler (off the main thread on purpose -- a storm pegs main, so
a main-thread timer or an in-app banner would itself be frozen) wakes each
second and classifies each view into three render tiers (plus a HANG tier
that watches the main thread itself, below):

- **STORM** -- at/over the threshold (`120`/s, POLARIS_RENDER_STORM_THRESHOLD)
  for **stormConsecutive seconds IN A ROW** (`2`, COMMANDEM_RENDER_STORM_SECONDS).
  Logs, persists, and fires a macOS notification naming the view + rate.
- **burst** -- over threshold for a single window. Logged only, never
  alerted or persisted. This tier EXISTS because the very first always-on
  probe cried wolf: painting a 60-row feed evaluates ~120 bodies in the
  first second, which is layout, not pathology. A real storm sustains; an
  initial paint does not. Without the sustain requirement an always-on
  watch is one you learn to ignore.
- **warn** -- at/over `30`/s (COMMANDEM_RENDER_WARN_THRESHOLD, 0 disables).
  Logged only: wasted work that isn't a freeze, caught before a user feels it.

Storms also append to a size-capped durable log,
`<support>/render_storms.log`, so a storm at 2am is still readable in the
morning -- stderr only helps if someone happens to be watching Console. The
notification lands even while the UI is wedged (it spawns `osascript`);
the in-app `flash` echoes it once main frees. COMMANDEM_RENDER_NO_NOTIFY=1
keeps the logging but suppresses alerts (use it when probing).

- **HANG** -- the fourth tier, and the one the three above structurally
  CANNOT see. They count BODY evaluations; a freeze inside a single layout
  pass evaluates no bodies at all. On 2026-07-22 the app sat at 99.6% CPU
  with main pinned in `StackLayout.placeChildren`/`sizeThatFits`: every
  render tier stayed silent, the perf log FLATLINED mid-pass (that flat log
  was the only clue), and the freeze was found by sampling the process by
  hand. So this tier asks the complementary question -- "is main answering
  at all?" -- via a heartbeat posted to the main queue from the same
  background sampler, catching ANY wedge (runaway layout, a synchronous
  subprocess, a deadlock), including causes not yet seen. Reports once per
  episode plus a recovery line with the true duration;
  COMMANDEM_HANG_THRESHOLD_SECONDS (default `5`, 0 disables). Exactly ONE
  heartbeat is ever outstanding, so a long freeze can't pile up blocks that
  all fire when main frees. On detection it ALSO spawns `/usr/bin/sample
  <ourpid>` to `<support>/hang_samples/` (`captureSelfSample`): `sample` runs
  out of process reading our threads, so it works precisely BECAUSE main is
  wedged, and it names the SwiftUI layout machinery even in a release build
  where our own frames inline away -- so a freeze records its own stack the
  instant it starts, instead of needing a by-hand `sample` while it happens
  to still be up. Capped at 5 files; COMMANDEM_HANG_NO_SAMPLE=1 opts out.
  ROOT-CAUSED + FIXED (2026-07-25) -- the pipeline worked exactly as
  designed: five auto-samples landed, four labeled `pane=detail:Files`, and
  the newest sample put `GeometryReaderLayout.placeSubviews` at the TOP of
  the recursion (GeometryReader -> StackLayout.placeChildren -> ~26 nested
  `_FlexFrameLayout`/`_FrameLayout` sizeThatFits -> ScrollView ->
  LazyLayout). The GeometryReader is `DraggableSplit`'s (the detail pane's
  chat/companion split -- NOT one of the 5 fixed-height bars the 2026-07-23
  static pass audited, which is why that pass missed it), and beneath it the
  Files tab nests a SECOND split (`HSplitView`) with flexible min/ideal
  frames. The expensive leaf: the read-only file PREVIEW rendered up to
  256KB (the READ cap) as ONE monospaced `Text` / full `MarkdownText` --
  ~5k lines SwiftUI cannot virtualize within, re-measured on EVERY width
  proposal of the two-split chain, whose fan-out multiplies that O(file)
  layout into a 5-20s main wedge. THE LESSON, generalized: a read/IO cap is
  NOT a render cap -- the hang budget is what a single Text LAYS OUT, and
  every fold threshold in the app (chat's 6KB contentFoldThreshold) exists
  for layout, not memory. Fix: `FilesPaneView.previewDisplayCap` (48KB,
  line-boundary slice, banner + open-in-editor escape; highlight runs on
  the slice too) -- the editor path (TextKit-hosted, cheap sizeThatFits)
  still opens the full file. Probe-tested (PreviewSliceTests). The
  playbook for any future HANG stands: read the newest `hang_samples/`
  file AND its pane label, then fix that specific view. CRITICAL detail, learned the hard way: the stall
  is measured from when the outstanding beat was **ENQUEUED**, never from
  "when main last answered" -- beats post once per 1s tick, so the latter
  reaches ~1s even when main answers in a millisecond, which reported a
  "1.1s hang" every second against a HEALTHY app (51 in 45s). A responsive
  main has no outstanding beat and therefore a stall of zero.

- **STALL** -- the sub-HANG tier (added 2026-07-26, from the switch-probe
  session): wedges of 1-4.9s -- every lag the user actually FEELS short of a
  freeze -- were structurally invisible (HANG starts at 5s) and unsampleable
  after the fact. The heartbeat's service side now logs any completed wedge
  >= COMMANDEM_STALL_THRESHOLD_SECONDS (default 1, 0 disables) with its TRUE
  enqueue->service duration ("STALL main busy 2.3s pane=..."), and the
  sampler side mid-captures a stall it catches still in flight (same
  hang_samples/ dir, "stall-" prefix, 180s cooldown, ONE capture per episode
  shared with HANG so a 6s wedge doesn't sample twice). Logged + persisted
  only, never notified -- warn-tier philosophy.

**Stale-build detection (`AppUpdateWatch`)** is the sibling diagnostic, from
the same incident: the app binary was rebuilt at 13:11 while the running
process had started at 03:47, so for nine hours the window on screen ran
pre-fix code and the only symptom was "commandem is not responding". NO
install path -- the post-commit hook OR a manual `build.sh release install`
-- kills the running app to force a relaunch (with parallel agent sessions
committing here, and with the maintainer running manual installs to verify
UI, that shot the user's app down mid-session; a build must NEVER auto-restart
the app). NO-KILL is now the DEFAULT for every install: when the app is
running, build.sh atomic-swaps the bundle (APFS keeps the process's unlinked
files open) and leaves the process alive. The only force-replace is an
explicit, opt-in `COMMANDEM_INSTALL_KILL=1` (never set by the hook). It
notifies via the persistent banner, but a transient notification is missable,
which is exactly how the nine hours went unnoticed. So the app polls the installed
executable's mtime against its own launch time (one stat every 30s, stopping
at the first hit) and, when it falls behind, flashes once and adds a
PERSISTENT "Relaunch to update" item to the menubar menu. The user still
chooses when -- never killed mid-thought -- but can no longer be silently
stale. It reads the bundle PATH, not the open handle, so it sees through
build.sh's atomic swap. **When debugging "I fixed it but it's still
broken", check this first:** compare the running process's start time
against the bundle mtime before re-diagnosing the bug.


## How the macOS menubar shell works

`menubar/` is a Swift package (SwiftPM, no Xcode project) that builds a thin SwiftUI app consuming the Go CLI's `commandem stream` NDJSON output. The shell deliberately owns no business logic: state, sources, and dispatch all live in the Go core. The shell only renders + reacts to user clicks (which shell back to `commandem` for action verbs).

Layout:

```
menubar/
├── Package.swift                               - SwiftPM manifest (macOS 14+)
├── build.sh                                     - swift build + .app wrap
├── Resources/Info.plist                         - LSUIElement=true (no Dock icon)
├── Sources/CommandemMenuBar/                      - ~577 files (2026-11-12, `find ... -name '*.swift' | wc -l`)
│   ├── CommandemApp.swift                          - @main App + MenuBarExtra
│   ├── CommandemWindow.swift                       - main window + sidebar + detail nav (1,250 LOC)
│   ├── CommandemChatPane.swift                     - chat prefs, session state, ChatPaneView
│   ├── CommandemPanes.swift                        - Activity/Log/Stats/Config/History/Actions
│   ├── CommandemDialogs.swift                      - Add/Palette/Agents/Usage/Overview/Brief/Runner
│   ├── CommandemModel.swift                        - ObservableObject backing the stream
│   ├── CommandemStream.swift                       - NDJSON stream consumer (reconnect + watchdog)
│   ├── CommandemChat.swift                         - bidirectional Claude chat proxy
│   ├── CommandemFiles.swift / CommandemSearch.swift  - file tree + code search
│   ├── CommandemDiff.swift                         - git diff + staging
│   ├── CommandemShell.swift / CommandemLog.swift     - shell + log pane models
│   ├── CommandemConfig.swift / CommandemHistory.swift - config + history models
│   ├── CommandemSessions.swift / CommandemStats.swift - session list + stats models
│   ├── CommandemAgentRuns.swift / CommandemUsage.swift - agent runs + usage models
│   ├── CommandemExec.swift / CommandemDispatch.swift  - subprocess + fire-and-forget dispatch
│   ├── SyntaxHighlight.swift / MarkdownText.swift - syntax coloring + markdown rendering
│   ├── CommandemSourceEditor.swift / UsageWebView.swift - tree-sitter code editor + web view
│   ├── CommandemHealth.swift / CommandemMonitor.swift - health + monitor pane models
│   ├── CommandemStreamTestShim.swift                - test-support stream shim
│   ├── FSEventsWatcher.swift / LoginItem.swift    - fs watcher + launch-at-login
│   ├── Snapshot.swift                             - off-screen per-view snapshot harness (25 views; `make snapshots`)
│   └── LiveSnapshot.swift                         - live assembled-window capture harness (`make live-snapshots`)
└── Tests/CommandemMenuBarTests/                    - ~873 test files (2026-11-12, same count)
```

Build: `./menubar/build.sh release` → produces `menubar/.build/Commandem.app` (run with `open menubar/.build/Commandem.app`). For daily use, `./menubar/build.sh release install` also copies it to `/Applications/Commandem.app` — the durable location, so the Launch-at-Login registration and Dock icon survive rebuilds (the `.build/` dir is wiped each build). `LoginItem` self-heals: if the bundle moves, it re-points the SMAppService registration on next launch.

To request two SwiftPM jobs through that same standard invocation, use
`COMMANDEM_SWIFT_JOBS=2 ./menubar/build.sh release install`; do not add a separate
prebuild and assume the installer will reuse it. Unset or empty preserves the
default arguments; a nonempty value must be a positive decimal integer. This
limits the requested SwiftPM jobs, not frontend-internal WMO threads or measured
CPU/memory use. The wrapper's downloaded-Metal capability probe ignores
`TOOLCHAINS` locally while preserving automatic cryptex discovery; the final
Swift invocation still selects `XcodeDefault` and retains the caller's environment.

**build.sh ad-hoc CODESIGNS the assembled bundle (`codesign --force --deep
--sign -`), and this is load-bearing, not cosmetic.** `swift build` only
LINKER-signs the executable, which leaves the wrapped `.app` with
`Info.plist=not bound` + `Sealed Resources=none` — an incoherent identity that
`UNUserNotificationCenter` refuses to register. The symptom is specific and was
mis-diagnosed for months: notifications fell back to `osascript display
notification`, which macOS attributes to Script Editor, so CLICKING a
notification opened a broken Script Editor document instead of Commandem
(`NotificationManager` posts via UN when authorized, else osascript — and it was
ALWAYS the fallback because the unsigned app could never get authorized). Signing
binds the Info.plist, and `getNotificationSettings`/`requestAuthorization` then
report authorized. Ad-hoc is sufficient (no Developer account). CONSTRAINT this
imposes: SwiftPM resource bundles (SwiftTerm and the grammar packages) must live in
`Contents/Resources`, NOT `Contents/MacOS` or the `.app` root — codesign rejects
a bundle-shaped dir in either of those ("bundle format unrecognized" / "unsealed
contents in the bundle root"). The generated resource accessor resolves them from
`Bundle.main.bundleURL/<name>.bundle` (the unsealed root, which we can't ship)
and falls back to the absolute `.build` path, so on the dev machine loading is
via `.build` regardless — the sealed `Contents/Resources` copy is there for
correctness/future distribution, and the old `Contents/MacOS` copy was never
actually resolved.

The shell is deliberately a separate target from the Go binary: distinct toolchains, distinct languages. The primary contact surface is the `commandem stream` subprocess (one direction) and `commandem <verb>` subprocess calls (the other direction). There are a few sanctioned non-commandem side-channels too, all dispatch/render conveniences that carry no business logic: it spawns `git` (read-only file/diff reads, plus `git add/restore/reset` for the staging pane), `/bin/zsh` (the Shell tab's quick-command runner), `osascript` (notifications), and `code --goto` (open-in-VS-Code). No claude-protocol, attention policy, or safety-policy knowledge lives Swift-side: the attention `bucket` is computed Go-side (rules.Bucket) and emitted in the stream snapshot, so the shell renders the grouping rather than re-deriving it. This means a Swift refresh, an alternative shell (Raycast plugin, web view), or a complete swap doesn't affect the Go core at all.

**Swift dependency (the menubar's first): `SwiftTerm`.** The Shell tab now
offers a *real* interactive terminal (a PTY running `$SHELL` via SwiftTerm's
`LocalProcessTerminalView` — `TerminalPane.swift`) alongside the original fast
quick-command runner (`CommandemShell.swift`, kept as a mode). A PTY + VT100/ANSI
emulator is exactly the "don't hand-roll it" case the dependency doctrine
allows — the same reasoning that took `bubbletea` for the Go TUI — so this is
a deliberate, recorded first Swift dep, pinned in `Package.resolved`. It also
earns its keep against the theme system: the terminal honors `AppTheme` /
`StatusPalette` (background/foreground follow the appearance mode, caret +
selection follow the accent, font follows the chat font-size pref, and the
16-color ANSI palette swaps to a color-blind-safe variant under the same
`polaris.colorBlindSafe` toggle), so it's a themed surface, not a foreign
black box. Terminals PERSIST across project switches via `TerminalRegistry`
(an app-lifetime singleton mirroring `ChatRegistry`): it owns the
`LocalProcessTerminalView` NSViews keyed by project, so switching away and
back returns the SAME live shell -- scrollback, running program, and cwd
intact -- rather than a fresh one. The SwiftUI layer borrows + re-parents the
registry-owned view; theming stays in `PolarisTerminal` (the registry owns
only process lifecycle). Sessions are torn down on window close + app quit
(`stopAll`, alongside the chat one), NOT on switch -- an invisible background
shell the user can't see would be a surprise.

**Swift dependency (the menubar's second): `CodeEditSourceEditor`.** The config
editors (Add-project TOML, the Brief directives, the Config-tab manifests) now
use a REAL code editor -- `CommandemSourceEditor.swift`, a themed wrapper around
CodeEditApp's `CodeEditSourceEditor` (its own layout engine, not TextKit, plus tree-sitter) -- replacing the
plain-NSTextView `CodeEditor` (deleted). Same "don't hand-roll it" doctrine as
SwiftTerm: live syntax highlighting for any tree-sitter language, a line-number
gutter, minimap, and find are not worth re-implementing. It's a themed commandem
surface, not a foreign box: dark/light follows `AppTheme`'s appearance mode, the
caret + selection follow the accent, and the font follows the chat font-size
pref (identical to the terminal). Language is detected from the file URL, or a
short extension hint (`"toml"`, `"md"`) for the pathless config editors.
Three integration facts a future maintainer needs:
- **Platform is now macOS 14** (`Package.swift`), up from 13 -- the editor
  requires it. The single user is on macOS 26, so this is free.
- **Languages come from `menubar/LanguageSupport` (module `CommandemLanguages`).**
  The vendored editor needs a small language type surface (`CodeLanguage`,
  `TreeSitterLanguage`, `TreeSitterModel`); ours is backed by SwiftTreeSitter and
  licensed grammar packages (JSON, TOML, Markdown today; see
  `THIRD_PARTY_LICENSES.md`). The previous language package and the icon
  stand-in had no license and were removed 2026-11-16; `make licence-guard`
  keeps them out. Highlight queries are compiled in as constants, so no bundle
  or file is read on the render path. A file with no grammar opens as plain
  text and still jumps to a line. (The editor's text view is CodeEditTextView's
  own layout engine, not TextKit 1 or 2.)
- **`build.sh` exports `GIT_CONFIG_*` (safe.bareRepository=all), scoped.** The
  editor deps are fetched from GitHub; a machine with git's
  `safe.bareRepository=explicit` hardening blocks SwiftPM's bare-repo clones on a
  (re-)resolve. The export scopes the relaxation to SwiftPM's git subprocesses --
  it does NOT touch the user's global/system git config.

**Render-performance doctrine (written after three real incidents -- the
action-bar storm, the typing-lag grind, the 199MB queue-parse):**
- Any pane holding LIVE state (poll loop, text field, streaming) builds its
  list rows as EQUATABLE CHILD STRUCTS (== over value data, closures excluded
  by design), never as methods on the pane -- a method-built row inherits the
  pane's every invalidation. Reference: ChatMessageRow/ChatTranscriptView +
  MissionStageRow/AgentRunRow/ReceiptRow.
- Poll loops live in .task (they die with the view), assign @State ONLY on
  change, and flip a loading spinner on first load only.
- No shared cross-row hover/animation state, ever; all animation goes through
  Motion.animation (Reduce Motion + storm safety in one gate).
- A new row/pane gets a probe test (PaneRowBoundaryTests /
  ChatMessageRowTests pattern) the way a new verb gets an e2e case.
- EVERY @AppStorage IN A BODY IS A SUBSCRIPTION TO *ALL* DEFAULTS WRITES.
  `@AppStorage` observes UserDefaults' GLOBAL didChangeNotification, so a
  write to ANY key invalidates EVERY @AppStorage property in the view --
  and CommandemWindowView declares twenty-five of them while hosting the sidebar
  List, both pane hosts' key computations, ~6 Pickers and 7 Menus. In
  2026-08-19's soak a per-chat READ BOOKMARK (`commandem.chatLastRead.<p>`,
  restamped on every streamed message: 63 writes in 45s) was re-rendering
  that body at ~1.4/s. Coalescing the bookmark (memory in-session, disk at
  most every 5s, flushAll at terminate) halved window-body evals, 367 ->
  ~184. So: never write a pref on a per-message/per-keystroke path, and
  when a body evaluates far more than its own inputs change, suspect
  defaults before you suspect the model. Both diagnostics are wired and
  off by default -- COMMANDEM_TRACE_CHANGES=1 makes SwiftUI name the
  property that invalidated a body (`Self._printChanges()`), and it also
  arms `RenderWatch.startDefaultsTrace()`, which diffs the defaults suite
  across notifications because the change log names every @AppStorage
  property that moved together and never says which one actually moved.
- AN INDEX-MATCHED INSTRUMENT MUST ASSERT ITS COUNT AGAINST THE THING IT
  NAMES, or it lies exactly when you need it (2026-08-19). `secondPaneKey`
  built SEVEN components against a SIX-entry names array: the project NAME
  LIST had been dropped from the names array -- with a test written to keep
  it out -- while the key kept building it. A half-applied fix, so the pane
  still remounted on every project-list change AND every reassign
  attribution past index 3 was off by one (a names flip logged itself as
  "accent"), on the exact surface the freeze campaign reads to find wedges.
  The old test could not see it because it asserted the NAMES array, which
  was the half that was correct. Build the key as a PURE function of its
  inputs and assert `key.count == names.count`, then verify the guard FAILS
  on the reintroduced drift -- a guard never seen red is not known to work.
- A render path (body, a computed var body reads, a Binding get -- and
  remember a Menu builds its content EAGERLY, so a menu body IS a render
  path) must never block: no XPC (SMAppService.status cost 127 main-thread
  samples from the tray menu's Toggle get, 2026-07-26), no subprocess, no
  whole-file reads. A single stat() is tolerated; anything heavier moves to
  a cache or a Task. Derived data parsed from a pref string gets memoized
  (HiddenProjects.parse).
- @State that means "per LOGICAL instance" (per project, per session) needs
  the view's IDENTITY tied to that instance (.id(project)) -- a reused view
  keeps its @State across a prop change, which INVERTED the two-phase
  first-paint into a triple paint on every project switch (round 3's fix
  silently not working; found only when the switch probe put numbers on it).
- The per-switch latency instrument is SwitchProbe (switch_timings.log under
  the support dir): selection-change -> first COMMITTED transcript frame,
  one line per switch. Frame-count sampling censuses CANNOT see first-frame
  latency (they count deferred work identically) -- use the probe for
  switch-feel questions, censuses for total-work questions.
- CommandemChat is @Observable (per-property tracking), NOT ObservableObject:
  a body READ is a subscription, so pane/transcript bodies must never read
  token-rate properties (chat.streaming/chat.thinking) -- hot reads live only
  in the StreamingTail.swift leaves (enforced by RenderStormGuardTests).
  Live tool/message events COALESCE through liveBuf -> flushRender (they
  used to mutate `messages` at event rate, the measured 40+x/s burst storm).
  @Observable FOOTGUN, twice-learned: passing a tracked property `inout`
  (adopt(&messages)) is a get+SET round-trip that PUBLISHES even when the
  closure mutates nothing -- search read-only, mutate only on a hit.
- CommandemModel is ALSO @Observable now (migrated 2026-07-21), for the same
  reason and with a bigger blast radius: as an ObservableObject its ~14
  @Published properties fired objectWillChange for the WHOLE object, so ANY
  change (a project's runningElapsed string, a claude transcript mtime, a
  last_action_summary landing) re-rendered all 52 `@ObservedObject var model`
  views -- including CommandemWindow, which reads model.projects 24x while
  holding 6 Pickers + 7 Menus. That coarse invalidation was the ROOT of the
  "generally sluggish" feel, and the amplifier behind the Picker storms: a
  SwiftUI `Menu` builds content EAGERLY and every `Picker` is an
  AppKitPopUpAdaptor doing UNCACHED CFBundle localized/AX-label lookups (the
  cost every sample bottomed out in). Call sites are now plain `let model:
  CommandemModel`; internal Tasks are @ObservationIgnored. Measured A/B on the
  live harness: 42.3% -> 34.6% avg CPU. COROLLARY: the app has ~69 Pickers /
  ~53 Menus, so a re-render is never cheap -- keep expensive AppKit-backed
  leaves out of any view that subscribes to frequently-changing state.
- HONEST CAVEAT: SwiftUI's row-skip can be bytewise (fresh capturing closures
  defeat it; EquatableView's == was observed not being called), so the macro
  defenses are the transcript-level gate + the message clamp + RenderWatch
  (13 named tick sites). Real-world proof of the current fix: 0.3% average
  CPU over an hour of use vs 58% before. If RenderWatch ever names a row
  storm, the escalation is pointer-stable action-box classes for row
  closures.
- BOUNDING BIG SESSIONS (why a huge transcript can't be lazily virtualized
  away): the transcript scrolls to the last message on load, which forces the
  LazyVStack to lay out top-to-bottom -- so cutting what's laid out is the
  only lever. TWO clamps do it, both display-only (claude keeps full
  server-side context): (1) the TOTAL message clamp -- paint only the last
  `ChatTranscriptView.maxVisibleCount` (60) messages, the banner expands the
  rest (this replaced the older historical-PREFIX-only clamp, which left a
  long ACTIVE session uncapped); (2) per-message CONTENT FOLDING --
  `ChatMessageRow` folds a bubble over `contentFoldThreshold` (6000) chars to
  a preview + "Show full message", because SwiftUI can't virtualize WITHIN a
  row and a few outlier messages (a giant tool dump, a pasted file) otherwise
  lay out in full. Reuses the existing toolExpanded/toggleTool flag (a bubble
  and a tool row are never the same message). This is the "VS Code loads the
  same session without lag" parity fix -- bound rows AND per-row content.
- A ROW COUNT IS ITSELF A COST, so "make each row cheaper" can LOSE. The
  detail:Diff wedge survived four row-count caps (4000 -> 600 -> 400 + a
  600-line hunk budget) because the cost was never the text -- it was N ROW
  VIEWS participating in layout while the pane's nested stack chain re-proposed
  sizes down the whole tree (the reproduction's stack: StackLayout.placeChildren1
  -> prioritize -> lengthThatFits -> ScrollView -> LazyStack.measureEstimates ->
  ForEachList.applyNodes, at TWO ForEach levels). Giving each row `lineLimit(1)`
  + a fixed height -- the DiffPreview "a fixed answer never needs the child
  measured" idiom -- made it 3x WORSE (main-thread busy 16.7% -> 50.8%,
  StackLayout samples 21k -> 165k), because wrapping had been an accidental
  throttle: tall wrapped rows meant few fit the viewport, short fixed rows meant
  many more materialized. So when a list of uniform text rows is the hot pane,
  the fix is NO ROWS -- one `Text` over an AttributedString with a color run per
  line lays out in a single CoreText pass with no stack, no lazy layout, no
  per-row frames (DiffText.colorize), bounded by BYTES the way FilesPaneView
  bounds its preview. Selection improves as a side effect.

- **THE RULE: A SCROLLED REGION RENDERS AS A DOCUMENT, NEVER AS A STACK OF
  COMPOSED ROWS.** One `NSTextView` (or one `Text` over an `AttributedString`)
  -- not a `ForEach` of composed rows inside a `ScrollView`/`LazyVStack`. This
  is the most expensive lesson in the project's history (a five-week freeze
  campaign, ~90 measured arms, eleven refuted levers) and it binds future work.
  Full evidence: `docs/ax-mode-investigation.md`; the outward-facing story is in
  the README.
  - **MEASURED, matched scroll distance** (`AppKitTranscriptProbeTests`, ratio
    1.05, 5 interleaved reps): SwiftUI `ScrollView`+`LazyVStack` **15328us**
    vs one `NSScrollView`+`NSTextView` **67us** -- **229x**, with NO
    distributional overlap (the SwiftUI minimum is 161x the AppKit maximum).
    Independently on the roadmap (`RoadmapDocProbeTests`, match 1.00): 50
    interactive rows **66401us** vs the same phases as one document **1518us**
    -- **43.7x**.
  - **CONFIRMED IN THE FIELD, pane-to-pane on the SAME build** (2026-08-17,
    owner, unprompted): *"the roadmap froze while scrolling it but the chat
    pane didn't."* Chat's scrolled region is one TextKit document + ~6 rows and
    survived; the roadmap's is 50 composed SwiftUI rows and wedged 5.5s
    (`pane=detail:Roadmap`). Both panes pure SwiftUI, so the variable is what
    is IN the scrolled region.
  - **THE MECHANISM, in brief.** SwiftUI resolves layout by NEGOTIATION, and
    alignment guides make each level re-query its children -- resolving one
    guide on a stack child runs that stack's entire `placeChildren`, which
    re-queries its own children's guides. Cost compounds with nesting depth x
    children, and a scroll view re-runs it per tick. In the wedge samples
    `explicitAlignment` is the largest frame family (1409 occurrences, above
    `StackLayout`'s 1014) with a ~38-level recursion tail. **What remains
    unexplained: why an alignment-guide query triggers a full recursive
    placement pass at all, and what composition avoids it.** We could not find
    one; the question is written up for Apple in
    `apple-feedback-swiftui-layout-wedge` (internal, not in this repo).
  - **FAILED ALTERNATIVES -- do not re-try these, they are measured:** fixed
    frames + `lineLimit(1)` made the diff pane **3x WORSE** (main-thread busy
    16.7% -> 50.8%); flattening the stack chain measured **5-6% worse, twice**
    (matched alignment +5.9%, collapsing a level +5.4%); hosting the CONTAINER
    in AppKit while keeping SwiftUI content changed nothing (6/7 vs 6/8,
    p=0.88); every content/element-count lever was null -- **a wedge reproduced
    at `windowCost=0`, i.e. with the painted content removed**, which closes
    row count, transcript size, row cost, tail count and `layoutBudget` as one
    dead CLASS.
  - **EXCEPTIONS, so this is a rule and not a ritual:** a SHORT, SHALLOW list
    does not need converting -- the cost is rows x depth x re-proposal, so five
    flat rows are fine. Churn has its own cost, and a conversion that trades a
    real affordance for an unmeasured win is a regression. Convert where a
    probe shows a real delta, and write the affordance ledger BEFORE the code
    (what stays per row, what moves to link runs -- `DiffDoc`'s Stage/Discard
    is the precedent -- and what is lost).
  - **PORT THE CONTENT CAPS.** Any document builder that renders arbitrary
    -length content needs the fold/cap class ported into it (chat's
    `contentFoldThreshold`, the roadmap's 280-char title slice, FilesPane's
    `previewDisplayCap`). A read cap is NOT a render cap, and one unbounded
    string in a document re-creates the wedge inside the fix.
  - **CONVERTED SO FAR** (each measured, matched-scroll, knob validated BEFORE
    any timing was read; each with an affordance ledger written first): the
    chat transcript (`TranscriptDoc`, 229x), the diff pane (`DiffDoc`/
    `DiffText.colorize`), the roadmap's done tail (`doneDocText`) and its OPEN
    phases (`openDocText`, 40.5x -- the live row for the SELECTED phase is
    spliced IN POSITION, since a workflow-sorted order is information), the
    LOG pane (`logDocText`, 22.7x at its default 200 lines -- the pane the
    owner reported freezing on, and a conversion that cost nothing because a
    log line has no per-row action), and the History turn list
    (`historyDocText`, which also CLOSED a hole: a per-row fold bounded each
    turn's content but never the row COUNT).
  - **DELIBERATELY NOT CONVERTED:** the sidebar and the inbox. Both are
    primary, keyboard-driven navigation where per-row identity IS the
    affordance -- exactly the "a conversion that trades a real affordance for
    an unmeasured win is a regression" case. Most of SettingsWindow's ForEach
    count is short static lists (picker options), which the short-and-shallow
    exception covers. Convert one of these only if a probe on THAT pane shows
    a delta.

Migration trigger: **OVERSHOT** (~577 Swift files as of 2026-11-12, ~205 kLOC; the sizes below date from the original ~89-file split; CommandemChatPane.swift
is now the largest at ~1,730 LOC, then CommandemWindow.swift ~1,300 -- the old
PolarisDialogs monolith was already split per-dialog). SwiftPM still builds
hermetically + git-friendly. Migrate to Xcode only if the `.app` wrapping in
`build.sh` actually breaks; splitting the largest files into per-pane files
is a mechanical, no-risk option available when either grows further.


