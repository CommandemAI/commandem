import AppKit
import SwiftUI

/// Actual-window offset checks on the two production transcript views. This
/// harness has no provider, registry, or helper-call substitute for scrolling.
@MainActor
enum AutoScrollLiveProbe {
    nonisolated static let enabled: Bool = {
        let env = ProcessInfo.processInfo.environment
        return LiveSnapshot.enabled && LiveSoak.enabled
            && env["COMMANDEM_AUTOSCROLL_ONLY"] == "1"
            && !(env["COMMANDEM_SUPPORT_DIR"] ?? "").isEmpty
    }()

    nonisolated static let settingsAcceptanceEnabled = enabled
        && ProcessInfo.processInfo.environment["COMMANDEM_AUTOSCROLL_SETTINGS_ACCEPTANCE"] == "1"

    nonisolated static let followTraceEnabled = enabled
        && ProcessInfo.processInfo.environment["COMMANDEM_AUTOSCROLL_TRACE_FOLLOW"] == "1"

    private struct FollowGeometry: Codable {
        var delivery: Int
        var label: String
        var phase: String
        var uptime: Double
        var position: Position
        var sentinelFrames: [Double]
        var lastRowFrames: [Double]
    }

    struct Position: Codable {
        var origin: Double
        var bottom: Double
        var viewport: Double
        var nativeBottom: Double
        var distance: Double { max(0, bottom - origin) }
        var atBottom: Bool { distance <= 24 }
    }

    private struct Verdict: Codable {
        let schema = "commandem.autoscroll-verification/2"
        var status: String
        var detail: String
        var positions: [String: Position]
        var assertions: [String: Bool]
        var actualMousePresses: Int
        var actualSettingsMousePresses: Int
        var events: [String]
        var followGeometry: [FollowGeometry]
        var readerRows: [String: [TranscriptReaderOracle.Row]]
        let limitations = [
            "Fictional data in an actual NSWindow hosting the production transcript views; no provider process or real session.",
            "Document streaming is outside its scroll region; streaming movement is checked on the fallback renderer.",
            "View-hierarchy captures can omit composited surfaces; fallback reader checks require realized message UUID/viewport geometry. Native offsets remain diagnostics.",
            "Queued mode-switch and busy callback controls remain unverified: fallback pin/setup did not isolate deferred delivery from synchronous following. They run only as explicit diagnostics.",
        ]
    }

    @MainActor
    final class Fixture: ObservableObject {
        let chat = CommandemChat()
        @Published var jumpToken = 0
        @Published var scrolledUp = false
        @Published var fontSize = "100"
        @Published var expanded: Set<UUID> = []
        @Published var findTarget: UUID?
        var latestFrame: NSView?
        let renderer: String
        @Published var project: String
        init(renderer: String, mode: ChatAutoScrollMode) {
            self.renderer = renderer
            project = "Scroll fixture \(renderer) \(mode.rawValue)"
            chat.messages = (1...24).map { number in
                .init(role: number.isMultiple(of: 2) ? "assistant" : "user",
                      text: "Fixture message \(number).\n" + String(repeating: "A bounded fictional transcript line.\n", count: 3))
            }
            chat.connected = true
            AutoScrollLiveProbe.fixtureChat = chat
        }
        var actions: ChatRowActions {
            .init(copy: { _ in }, reply: { _ in }, editRewind: { _ in }, copyToComposer: { _ in },
                  resend: { _ in }, retry: {}, toggleTool: { id in
                    if self.expanded.contains(id) { self.expanded.remove(id) }
                    else { self.expanded.insert(id) }
                  }, openFile: { _ in })
        }
    }

    @MainActor
    private struct TranscriptFixture: View {
        @ObservedObject var fixture: Fixture
        let mode: ChatAutoScrollMode
        var body: some View {
            VStack(spacing: 8) {
                Text("Auto-scroll: \(mode.title) · \(fixture.renderer)").font(.headline)
                if fixture.renderer == "document" {
                    AppKitTranscriptView(messages: fixture.chat.messages,
                        presentationIdentity: .init(project: fixture.project, provider: "fixture", selection: .auto, reloadNonce: 0),
                        fontSizeName: fixture.fontSize, fontDesignName: "System", newMarker: nil,
                        actions: fixture.actions, canRetry: !fixture.chat.busy, windowBase: fixture.chat.messages.count,
                        findScrollTarget: fixture.findTarget,
                        onScrolledUpChanged: { fixture.scrolledUp = $0 },
                        scrollToLatestToken: fixture.jumpToken)
                        .overlay(alignment: .bottom) {
                            if fixture.scrolledUp {
                                Button { fixture.jumpToken &+= 1 } label: {
                                    Label("Latest", systemImage: "chevron.down")
                                }
                                .background(LatestFrame { fixture.latestFrame = $0 })
                                .padding(12)
                            }
                        }
                } else {
                    ChatTranscriptView(project: fixture.project, chat: fixture.chat,
                        bubbleColorName: "Blue", fontDesignName: "System", fontSizeName: fixture.fontSize,
                        showAllHistory: true, expandedTools: fixture.expanded, findScrollTarget: fixture.findTarget,
                        isResume: false, onShowAllHistory: {}, actions: fixture.actions)
                        .equatable()
                        .id(fixture.project)
                }
            }
            .padding(12)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(Color(nsColor: .windowBackgroundColor))
        }
    }

    struct LatestFrame: NSViewRepresentable {
        var report: (NSView) -> Void
        final class Frame: NSView {
            override func hitTest(_ point: NSPoint) -> NSView? { nil }
        }
        func makeNSView(context: Context) -> Frame { Frame() }
        func updateNSView(_ view: Frame, context: Context) { report(view) }
        func sizeThatFits(_ proposal: ProposedViewSize, nsView: Frame, context: Context) -> CGSize? {
            CGSize(width: proposal.width ?? 16, height: proposal.height ?? 16)
        }
    }

    private static var positions: [String: Position] = [:]
    private static var readerRows: [String: [TranscriptReaderOracle.Row]] = [:]
    private static var readerFrames = NSHashTable<NSView>.weakObjects()
    private static var readerIDs: [ObjectIdentifier: UUID] = [:]
    private static var readerDocuments = NSHashTable<NSTextView>.weakObjects()
    private static var readerRanges: [ObjectIdentifier: [UUID: NSRange]] = [:]
    private static var assertions: [String: Bool] = [:]
    private static var actualMousePresses = 0
    private static var actualSettingsMousePresses = 0
    private static var events: [String] = []
    private static var followGeometry: [FollowGeometry] = []
    private static var followDelivery = 0
    private static weak var tracedScroll: NSScrollView?
    private static var boundsObserver: NSObjectProtocol?
    private static var boundsTraceUntil = 0.0
    private static var lastFollowLabel = ""
    private static var styleButtonFrames: [ChatStylePreset: NSView] = [:]
    private static var cancelNextQueuedFollow = false
    private static var fallbackBottomFrames = NSHashTable<NSView>.weakObjects()
    private static var fallbackSentinelFrames = NSHashTable<NSView>.weakObjects()
    private static var fallbackLastRowFrames = NSHashTable<NSView>.weakObjects()
    private static var lastRowIDs: [ObjectIdentifier: UUID] = [:]
    private static weak var fixtureChat: CommandemChat?
    private static var fallbackThinkingFrames = NSHashTable<NSView>.weakObjects()
    private static var fallbackLatestFrames = NSHashTable<NSView>.weakObjects()
    static func registerReader(_ frame: NSView, id: UUID) {
        guard enabled else { return }
        readerFrames.add(frame)
        readerIDs[ObjectIdentifier(frame)] = id
    }
    static func registerReaderDocument(_ view: NSTextView, ranges: [UUID: NSRange]) {
        guard enabled else { return }
        readerDocuments.add(view)
        readerRanges[ObjectIdentifier(view)] = ranges
    }
    static func registerFallbackBottom(_ frame: NSView, isSentinel: Bool, lastRowID: UUID?) {
        guard enabled else { return }
        fallbackBottomFrames.add(frame)
        (isSentinel ? fallbackSentinelFrames : fallbackLastRowFrames).add(frame)
        if let lastRowID { lastRowIDs[ObjectIdentifier(frame)] = lastRowID }
    }
    static func registerFallbackThinking(_ frame: NSView) {
        guard enabled else { return }
        fallbackThinkingFrames.add(frame)
    }

    static func noteAutomaticFollowRequest(pin: Bool, mode: ChatAutoScrollMode) {
        guard enabled else { return }
        events.append("follow-request: pin=\(pin), mode=\(mode.rawValue)")
    }

    static func noteStreamFollow(id: String, pin: Bool, mode: ChatAutoScrollMode, delivered: Bool) {
        guard enabled else { return }
        events.append("stream-follow: id=\(id), pin=\(pin), mode=\(mode.rawValue), delivered=\(delivered)")
    }

    static func didDeliverAutomaticFollow(_ label: String) {
        guard enabled else { return }
        events.append("callback-delivered: \(label), persisted-mode=\(ChatAutoScrollPrefs.mode().rawValue)")
    }

    /// Observe the real proxy call, without supplying a scroll substitute.
    /// Samples only read geometry. Remounting invalidates deferred readings.
    static func traceAutomaticFollow(_ label: String, action: () -> Void) {
        guard followTraceEnabled, let scroll = tracedScroll else { action(); return }
        followDelivery += 1
        let delivery = followDelivery
        lastFollowLabel = label
        boundsTraceUntil = ProcessInfo.processInfo.systemUptime + 0.4
        traceGeometry(scroll, delivery: delivery, label: label, phase: "before")
        action()
        traceGeometry(scroll, delivery: delivery, label: label, phase: "after")
        for milliseconds in [20, 120, 400] {
            DispatchQueue.main.asyncAfter(deadline: .now() + .milliseconds(milliseconds)) { [weak scroll] in
                guard let scroll, tracedScroll === scroll, scroll.window != nil else { return }
                traceGeometry(scroll, delivery: delivery, label: label, phase: "\(milliseconds)ms")
            }
        }
    }

    private static func traceGeometry(_ scroll: NSScrollView, delivery: Int, label: String, phase: String) {
        guard followGeometry.count < 1024, let document = scroll.documentView else { return }
        func frames(_ witnesses: NSHashTable<NSView>) -> [Double] {
            witnesses.allObjects.compactMap { frame -> Double? in
                guard frame.window === scroll.window, frame.bounds.height > 1,
                      belongsToDocument(frame, document) else { return nil }
                if witnesses === fallbackLastRowFrames,
                   lastRowIDs[ObjectIdentifier(frame)] != fixtureChat?.messages.last?.id { return nil }
                return frame.convert(frame.bounds, to: document).maxY
            }.sorted()
        }
        followGeometry.append(.init(delivery: delivery, label: label, phase: phase,
            uptime: ProcessInfo.processInfo.systemUptime, position: position(scroll),
            sentinelFrames: frames(fallbackSentinelFrames), lastRowFrames: frames(fallbackLastRowFrames)))
    }

    private static func traceScroll(_ scroll: NSScrollView) {
        guard followTraceEnabled else { return }
        tracedScroll = scroll
        if let boundsObserver { NotificationCenter.default.removeObserver(boundsObserver) }
        scroll.contentView.postsBoundsChangedNotifications = true
        boundsObserver = NotificationCenter.default.addObserver(
            forName: NSView.boundsDidChangeNotification, object: scroll.contentView, queue: .main
        ) { [weak scroll] _ in
            MainActor.assumeIsolated {
                guard let scroll, tracedScroll === scroll, scroll.window != nil,
                      ProcessInfo.processInfo.systemUptime <= boundsTraceUntil else { return }
                traceGeometry(scroll, delivery: followDelivery, label: lastFollowLabel, phase: "bounds-change-latest-delivery-context")
            }
        }
    }

    /// Runs after the two production callbacks are enqueued. The paired
    /// control changes only this throwaway bundle's preference before delivery.
    static func didQueueAutomaticFollow(_ source: String = "message-count") {
        guard enabled, cancelNextQueuedFollow else { return }
        cancelNextQueuedFollow = false
        events.append("callbacks-enqueued: \(source); changing private mode to never before delivery")
        UserDefaults.standard.set(ChatAutoScrollMode.never.rawValue, forKey: ChatAutoScrollPrefs.key)
    }

    static func registerFallbackLatest(_ frame: NSView) {
        guard enabled else { return }
        fallbackLatestFrames.add(frame)
    }

    static func registerStyleButton(_ frame: NSView, preset: ChatStylePreset) {
        guard settingsAcceptanceEnabled else { return }
        styleButtonFrames[preset] = frame
    }

    static func run(model: CommandemModel) async {
        guard enabled, let directory = LiveSnapshot.dir else { return }
        let output = URL(fileURLWithPath: directory, isDirectory: true)
        do {
            try FileManager.default.createDirectory(at: output, withIntermediateDirectories: true)
            await settle(0.7)
            guard let launchWindow = MainWindowRegistry.shared.first() ?? NSApp.windows.first(where: {
                $0.isVisible && !($0 is NSPanel) && ($0.contentView?.bounds.width ?? 0) > 500
            }) else { throw ProbeError("No real fixture window.") }
            // The assembled window carries minimum-size/persistence rules.
            // A dedicated actual NSWindow gives this transcript fixture a
            // deterministic viewport without changing production window state.
            launchWindow.orderOut(nil)
            let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 780, height: 610),
                                  styleMask: [.titled, .closable, .resizable], backing: .buffered, defer: false)
            window.title = "Auto-scroll verification"
            window.isReleasedWhenClosed = false
            window.center()
            window.requestFocus(.makeKeyAndOrderFront, because: "autoscroll-probe")
            if ProcessInfo.processInfo.environment["COMMANDEM_AUTOSCROLL_LATEST_GEOMETRY"] == "1" {
                window.setContentSize(NSSize(width: 440, height: 360))
                let mode = ChatAutoScrollMode.atBottomOnly
                UserDefaults.standard.set(mode.rawValue, forKey: ChatAutoScrollPrefs.key)
                let fixture = Fixture(renderer: "fallback", mode: mode)
                window.contentView = NSHostingView(rootView: TranscriptFixture(fixture: fixture, mode: mode))
                await settle(1.2)
                let scroll = try transcriptScroll(window)
                guard let latest = fallbackLatestFrames.allObjects.first(where: { $0.window === window }),
                      latest.bounds.width > 4,
                      let lastRow = fallbackLastRowFrames.allObjects.first(where: {
                          $0.window === window && lastRowIDs[ObjectIdentifier($0)] == fixture.chat.messages.last?.id
                      }) else { throw ProbeError("Narrow fixture is missing Latest or the final message.") }
                let viewport = scroll.contentView.convert(scroll.contentView.bounds, to: nil)
                let chip = latest.convert(latest.bounds, to: nil)
                let row = lastRow.convert(lastRow.bounds, to: nil)
                try capture(window, "latest-narrow", output)
                log("latest geometry: viewport=\(viewport) chip=\(chip) last-row=\(row)")
                try require(row.intersects(viewport), "Narrow fixture did not show the final message.")
                try require(!viewport.intersects(chip), "Latest covers transcript content in the narrow pane.")
                log("PASS: the Latest chip is outside the narrow transcript viewport")
                exit(0)
            }
            let renderers = ProcessInfo.processInfo.environment["COMMANDEM_AUTOSCROLL_RENDERERS"]?.split(separator: ",").map(String.init) ?? ["document", "fallback"]
            let control = ProcessInfo.processInfo.environment["COMMANDEM_AUTOSCROLL_CONTROLS"] ?? ""
            try require(control.isEmpty || ["navigation", "queue", "busy", "find"].contains(control), "Unknown diagnostic control.")
            if control.isEmpty {
            for renderer in renderers {
                for mode in ChatAutoScrollMode.allCases {
                    UserDefaults.standard.set(mode.rawValue, forKey: ChatAutoScrollPrefs.key)
                    let fixture = Fixture(renderer: renderer, mode: mode)
                    window.contentView = NSHostingView(rootView: TranscriptFixture(fixture: fixture, mode: mode))
                    await settle(1)
                    let scroll = try transcriptScroll(window)
                    let prefix = "\(renderer)-\(mode.rawValue)"
                    try require(ChatAutoScrollPrefs.mode() == mode, "The selected persistent mode was not delivered.")
                    assertions["\(prefix)-mode-delivered"] = true
                    let first = try record("\(prefix)-initial", scroll)
                    try capture(window, "\(prefix)-01-initial", output)
                    try require(try atLatest("\(prefix)-initial", renderer: renderer), "\(prefix): initial conversation navigation did not open at latest.")
                    assertions["\(prefix)-initial-navigation"] = true
                    // At-bottom activity differs in Never, so this is also the
                    // discriminating negative control for the instrument.
                    fixture.chat.messages.append(.init(role: "assistant", text: appendedText("At-bottom append")))
                    await settle(0.8)
                    let pinned = try record("\(prefix)-pinned-append", scroll)
                    if renderer == "fallback" {
                        try require(readerRows["\(prefix)-pinned-append"]?.contains(where: { $0.id == fixture.chat.messages.last?.id }) == true,
                                    "\(prefix): appended message has no realized semantic frame.")
                    } else {
                        try require(pinned.bottom > first.bottom + 20, "\(prefix): appended content did not grow the real document.")
                    }
                    assertions["\(prefix)-append-treatment-delivered"] = true
                    let pinnedLatest = try atLatest("\(prefix)-pinned-append", renderer: renderer)
                    try require(try mode == .never ? preservesReader("\(prefix)-initial", "\(prefix)-pinned-append", renderer: renderer) && !pinnedLatest : pinnedLatest,
                                "\(prefix): at-bottom append ignored the selected mode.")
                    assertions["\(prefix)-pinned-append"] = true
                    // A real native scroll changes the production renderer's
                    // own at-bottom observation before the next activity lands.
                    try await readEarlier(scroll)
                    await settle(0.6)
                    let before = try record("\(prefix)-reading-before", scroll)
                    try require(before.distance > 100, "Reading control did not establish a scrolled-up viewport.")
                    try capture(window, "\(prefix)-reading-before", output)
                    fixture.chat.messages.append(.init(role: "assistant", text: appendedText("Reading append")))
                    await settle(0.8)
                    let after = try record("\(prefix)-reading-append", scroll)
                    try capture(window, "\(prefix)-02-append", output)
                    if followTraceEnabled, renderer == "fallback", mode == .always, !after.atBottom {
                        await compareFailedFollow(fixture, scroll: scroll, window: window,
                            prefix: "\(prefix)-failed-append", output: output, sameCount: true)
                    }
                    try require(try mode == .always ? atLatest("\(prefix)-reading-append", renderer: renderer)
                        : preservesReader("\(prefix)-reading-before", "\(prefix)-reading-append", renderer: renderer),
                                "\(prefix): append while reading violated the mode.")
                    assertions["\(prefix)-reading-append"] = true
                    try await readEarlier(scroll)
                    await settle(0.5)
                    let updateBefore = try record("\(prefix)-update-before", scroll)
                    fixture.chat.messages[fixture.chat.messages.count - 1].text += appendedText("Same-message update")
                    await settle(0.8)
                    let updateAfter = try record("\(prefix)-update-after", scroll)
                    try require(try mode == .always ? atLatest("\(prefix)-update-after", renderer: renderer)
                        : preservesReader("\(prefix)-update-before", "\(prefix)-update-after", renderer: renderer),
                                "\(prefix): same-message content update violated the mode.")
                    assertions["\(prefix)-same-message-update"] = true
                    if renderer == "fallback" {
                        try await readEarlier(scroll)
                        await settle(0.5)
                        let streamingBefore = try record("\(prefix)-stream-before", scroll)
                        fixture.chat.streaming = appendedText("Live streaming tick")
                        await settle(0.8)
                        let streamingAfter = try record("\(prefix)-stream-after", scroll)
                        try require(try mode == .always ? atLatest("\(prefix)-stream-after", renderer: renderer)
                            : preservesReader("\(prefix)-stream-before", "\(prefix)-stream-after", renderer: renderer),
                                    "\(prefix): streaming activity violated the mode.")
                        assertions["\(prefix)-streaming"] = true
                        fixture.chat.streaming = ""
                        await settle(0.3)
                    }
                    try await readEarlier(scroll)
                    await settle(0.5)
                    let styleBefore = try record("\(prefix)-style-before", scroll)
                    fixture.fontSize = "110"
                    await settle(0.7)
                    let styleAfter = try record("\(prefix)-style-after", scroll)
                    try require(try preservesReader("\(prefix)-style-before", "\(prefix)-style-after", renderer: renderer),
                                "\(prefix): appearance rebuild moved the reader.")
                    assertions["\(prefix)-appearance-preserves-reader"] = true
                    window.setContentSize(NSSize(width: 1250, height: 850))
                    await settle(0.5)
                    let resized = try record("\(prefix)-resize", scroll)
                    let font = NSFont.systemFont(ofSize: ChatAppearancePrefs.size(fixture.fontSize))
                    let lineTolerance = Double(ceil(font.ascender - font.descender + font.leading))
                    let resizePreserved = try renderer == "fallback"
                        ? preservesReader("\(prefix)-style-after", "\(prefix)-resize", renderer: renderer, tolerance: lineTolerance)
                        : resizePreservesReader(before: styleAfter, after: resized, tolerance: lineTolerance)
                    try require(resizePreserved,
                                "\(prefix): resizing moved a reader beyond one text line or necessary native range clamping.")
                    assertions["\(prefix)-resize-preserves-reader"] = true
                    let expected = min(styleAfter.origin, resized.nativeBottom)
                    events.append("resize-oracle: \(prefix), drift=\(resized.origin - expected), one-line=\(lineTolerance), native-max=\(resized.nativeBottom)")
                    if renderer == "document", resized.nativeBottom - expected > lineTolerance {
                        var bottomJump = resized
                        bottomJump.origin = resized.nativeBottom
                        try require(!resizePreservesReader(before: styleAfter, after: bottomJump, tolerance: lineTolerance),
                                    "The calibrated resize oracle wrongly accepts a bottom jump.")
                        assertions["\(prefix)-resize-oracle-rejects-bottom-jump"] = true
                    }
                    window.setContentSize(NSSize(width: 780, height: 610))
                    await settle(0.4)
                    let latest = renderer == "document" ? fixture.latestFrame : fallbackLatestFrames.allObjects.first(where: { $0.window === window })
                    guard let latest, latest.window === window, latest.bounds.width > 4 else {
                        throw ProbeError("\(prefix): manual Latest is unavailable while reading.")
                    }
                    try capture(window, "\(prefix)-03-latest-visible", output)
                    try press(latest, window: window)
                    await settle(0.8)
                    let jumped = try record("\(prefix)-manual-latest", scroll)
                    try require(try atLatest("\(prefix)-manual-latest", renderer: renderer), "\(prefix): real mouse Latest did not jump to the bottom.")
                    assertions["\(prefix)-manual-latest"] = true
                    try capture(window, "\(prefix)-04-manual-latest", output)
                    // Local sends preserve the fallback's historical default
                    // jump, while Never suppresses them in both renderers.
                    try await readEarlier(scroll)
                    await settle(0.5)
                    let userBefore = try record("\(prefix)-user-before", scroll)
                    if followTraceEnabled { try capture(window, "\(prefix)-user-before", output) }
                    fixture.chat.messages.append(.init(role: "user", text: appendedText("Local user message")))
                    await settle(0.8)
                    let sent = try record("\(prefix)-user-message", scroll)
                    let ownSendFollows = mode == .always || (mode == .atBottomOnly && renderer == "fallback")
                    if followTraceEnabled { try capture(window, "\(prefix)-user-message", output) }
                    if followTraceEnabled, renderer == "fallback", ownSendFollows, !sent.atBottom {
                        await compareFailedFollow(fixture, scroll: scroll, window: window,
                            prefix: "\(prefix)-failed-own-send", output: output, sameCount: mode == .always)
                    }
                    try require(try ownSendFollows ? atLatest("\(prefix)-user-message", renderer: renderer)
                        : preservesReader("\(prefix)-user-before", "\(prefix)-user-message", renderer: renderer),
                                "\(prefix): local send violated current default/Never behavior.")
                    assertions["\(prefix)-user-message"] = true

                }
            }
            }
            if renderers.contains("document"), control.isEmpty || control == "navigation" {
                UserDefaults.standard.set(ChatAutoScrollMode.never.rawValue, forKey: ChatAutoScrollPrefs.key)
                let fixture = Fixture(renderer: "document", mode: .never)
                window.contentView = NSHostingView(rootView: TranscriptFixture(fixture: fixture, mode: .never))
                await settle(1.6)
                window.contentView?.layoutSubtreeIfNeeded()
                window.displayIfNeeded()
                let scroll = try transcriptScroll(window)
                try await readEarlier(scroll)
                await settle(0.4)
                #if DEBUG
                let restartBefore = try record("document-conversation-a-reading", scroll)
                // A provider restart clears/restores the runtime session ID
                // and toggles busy without an explicit conversation selection.
                fixture.chat.setSessionIDForTesting("fixture-session-a")
                fixture.chat.busy = true
                fixture.chat.setSessionIDForTesting(nil)
                await settle(0.4)
                let restarting = try record("document-same-conversation-restarting", scroll)
                try require(abs(restarting.origin - restartBefore.origin) <= 2, "A same-conversation restart moved the reader while runtime ID was nil.")
                fixture.chat.setSessionIDForTesting("fixture-session-a")
                fixture.chat.busy = false
                await settle(0.4)
                let restarted = try record("document-same-conversation-restarted", scroll)
                try require(abs(restarted.origin - restartBefore.origin) <= 2, "A same-conversation restart moved the reader when runtime ID returned.")
                assertions["document-same-conversation-restart-preserves-reader"] = true
                #else
                events.append("Runtime session-ID restart control skipped: its fixture setter is DEBUG-only.")
                #endif
                fixture.project = "Conversation B"
                fixture.chat.messages = (1...30).map { .init(role: "assistant", text: appendedText("Conversation B message \($0)")) }
                await settle(0.8)
                let switched = try record("document-conversation-b-opened", scroll)
                try capture(window, "document-conversation-switch", output)
                try require(switched.atBottom, "Opening conversation B in the same mounted document under Never did not navigate to Latest.")
                assertions["document-mounted-conversation-navigation"] = true
            }
            if renderers.contains("fallback"), control == "queue" || control == "busy" {
                if control != "busy" {
                for cancel in [false, true] {
                    UserDefaults.standard.set(ChatAutoScrollMode.atBottomOnly.rawValue, forKey: ChatAutoScrollPrefs.key)
                    let fixture = Fixture(renderer: "fallback", mode: .atBottomOnly)
                    fixture.project += cancel ? " cancelled hop" : " positive hop"
                    window.contentView = NSHostingView(rootView: TranscriptFixture(fixture: fixture, mode: .atBottomOnly))
                    await settle(1.6)
                    window.contentView?.layoutSubtreeIfNeeded()
                    window.displayIfNeeded()
                    let scroll = try transcriptScroll(window)
                        try await readEarlier(scroll)
                    await settle(0.6)
                    let label = cancel ? "cancelled" : "positive"
                    let before = try record("fallback-queued-\(label)-before", scroll)
                    cancelNextQueuedFollow = cancel
                    fixture.chat.messages.append(.init(role: "user", text: appendedText("Queued own-send control")))
                    await settle(0.8)
                    let after = try record("fallback-queued-\(label)-after", scroll)
                    try capture(window, "fallback-queued-\(label)", output)
                    try require(!cancelNextQueuedFollow, "The cancelled-hop treatment never reached the production queue observer.")
                    try require(try cancel ? preservesReader("fallback-queued-\(label)-before", "fallback-queued-\(label)-after", renderer: "fallback")
                        : atLatest("fallback-queued-\(label)-after", renderer: "fallback"),
                                "\(label) queued own-send callback violated the private mode change.")
                    assertions["fallback-queued-\(label)-control"] = true
                }
                }
                if control != "queue" {
                for cancel in [false, true] {
                    UserDefaults.standard.set(ChatAutoScrollMode.always.rawValue, forKey: ChatAutoScrollPrefs.key)
                    let fixture = Fixture(renderer: "fallback", mode: .always)
                    fixture.chat.thinking = appendedText("Preexisting thinking target")
                    window.contentView = NSHostingView(rootView: TranscriptFixture(fixture: fixture, mode: .always))
                    await settle(1.6)
                    window.contentView?.layoutSubtreeIfNeeded()
                    window.displayIfNeeded()
                    let scroll = try transcriptScroll(window)
                    try await readEarlier(scroll)
                    await settle(0.6)
                    let label = cancel ? "cancelled" : "positive"
                    let before = try record("fallback-busy-\(label)-before", scroll)
                    cancelNextQueuedFollow = cancel
                    fixture.chat.busy = true
                    await settle(0.8)
                    let after = try record("fallback-busy-\(label)-after", scroll)
                    try capture(window, "fallback-busy-\(label)", output)
                    try require(!cancelNextQueuedFollow, "The busy cancellation did not reach its production callback queue.")
                    let thinkingVisible = fallbackThinkingFrames.allObjects.contains { frame in
                        guard frame.window === window else { return false }
                        let rect = frame.convert(frame.bounds, to: scroll.contentView)
                        let visible = scroll.contentView.bounds
                        return rect.intersects(visible) && rect.maxY <= visible.maxY + 24
                    }
                    try require(try cancel ? preservesReader("fallback-busy-\(label)-before", "fallback-busy-\(label)-after", renderer: "fallback")
                        : after.origin > before.origin + 30 && thinkingVisible,
                                "\(label) queued busy callback violated the private mode change.")
                    assertions["fallback-busy-\(label)-control"] = true
                }
                }
            }
            if control.isEmpty || control == "find" {
                for renderer in renderers {
                    UserDefaults.standard.set(ChatAutoScrollMode.never.rawValue, forKey: ChatAutoScrollPrefs.key)
                    let fixture = Fixture(renderer: renderer, mode: .never)
                    window.contentView = NSHostingView(rootView: TranscriptFixture(fixture: fixture, mode: .never))
                    await settle(1.6)
                    window.contentView?.layoutSubtreeIfNeeded()
                    window.displayIfNeeded()
                    let scroll = try transcriptScroll(window)
                    let before = try record("\(renderer)-find-before", scroll)
                    fixture.findTarget = fixture.chat.messages[20].id
                    await settle(0.7)
                    let found = try record("\(renderer)-find-after", scroll)
                    try capture(window, "\(renderer)-explicit-find", output)
                    try require(found.origin < before.origin - 30, "\(renderer): an explicit find without content changes did not navigate under Never.")
                    assertions["\(renderer)-explicit-find-under-never"] = true
                }
            }
            // Render the actual Settings appearance form after behavioral checks.
            UserDefaults.standard.set("appearance", forKey: "commandem.settingsTab")
            window.contentView = NSHostingView(rootView: SettingsWindowView(model: model).background(Color(nsColor: .windowBackgroundColor)))
            window.setContentSize(NSSize(width: 1040, height: 840))
            await settle(1)
            try capture(window, "autoscroll-settings-appearance", output)
            if settingsAcceptanceEnabled {
                UserDefaults.standard.set(6.0, forKey: ChatAppearancePrefs.bubbleRadiusKey)
                await settle(0.4)
                try capture(window, "autoscroll-settings-seeded-custom", output)
                try require(ChatStylePreset.current() == nil, "The nonmatching starting state was not Custom.")
                assertions["settings-nonmatching-start-control"] = true
                for preset in [ChatStylePreset.bubbles, .vsCode, .compact] {
                    guard let frame = styleButtonFrames[preset], frame.window === window,
                          frame.bounds.width > 10, frame.bounds.height > 10 else {
                        throw ProbeError("Mounted Settings did not lay out the \(preset.name) button.")
                    }
                    try press(frame, window: window, isSettings: true)
                    await settle(0.4)
                    try require(ChatStylePreset.Values.read(from: .standard) == preset.values,
                                "Settings \(preset.name) action did not deliver all twelve values.")
                    try require(ChatStylePreset.current() == preset, "The delivered \(preset.name) did not match the current style.")
                    assertions["settings-\(preset.rawValue)-actual-action"] = true
                    try capture(window, "autoscroll-settings-\(preset.rawValue)", output)
                }
                UserDefaults.standard.set(false, forKey: ChatAppearancePrefs.senderKey)
                await settle(0.4)
                try require(ChatStylePreset.current() == nil, "Independent sender preference did not produce Custom.")
                assertions["settings-independent-edit-custom-state"] = true
                try capture(window, "autoscroll-settings-custom", output)
                assertions["settings-assembled-actions-verified"] = true
                events.append("Settings: three mounted button mouse presses delivered all twelve values; current-style labels captured for visual review.")
            }
            let requestedHold = Double(ProcessInfo.processInfo.environment["COMMANDEM_AUTOSCROLL_SETTINGS_HOLD_SECONDS"] ?? "") ?? 0
            let hold = requestedHold.isFinite ? min(120, max(0, requestedHold)) : 0
            if hold > 0 {
                log("SETTINGS_READY; window=\(window.windowNumber); capture=\(output.appendingPathComponent("autoscroll-settings-appearance.png").path); holding \(hold) seconds")
                await settle(hold)
            }
            let scope = control.isEmpty ? "all modes and explicit navigation/find controls; queued controls remain unverified" : "diagnostic \(control) control only"
            try write(Verdict(status: "PASS", detail: "Verified \(renderers.joined(separator: ", ")): \(scope); \(actualMousePresses) real mouse Latest presses.",
                              positions: positions, assertions: assertions, actualMousePresses: actualMousePresses,
                              actualSettingsMousePresses: actualSettingsMousePresses, events: events,
                              followGeometry: followGeometry, readerRows: readerRows), output)
            log("PASS; evidence: \(output.path)")
            exit(0)
        } catch {
            try? write(Verdict(status: "FAIL", detail: error.localizedDescription,
                               positions: positions, assertions: assertions, actualMousePresses: actualMousePresses,
                               actualSettingsMousePresses: actualSettingsMousePresses, events: events,
                               followGeometry: followGeometry, readerRows: readerRows), output)
            log("FAIL: \(error.localizedDescription); evidence: \(output.path)")
            exit(1)
        }
    }

    private struct ProbeError: LocalizedError {
        let message: String
        init(_ message: String) { self.message = message }
        var errorDescription: String? { message }
    }


    private static func appendedText(_ label: String) -> String {
        label + "\n" + String(repeating: "Fictional new transcript content.\n", count: 9)
    }
    /// Comparators never replace the frozen failed matrix assertion.
    private static func compareFailedFollow(_ fixture: Fixture, scroll: NSScrollView,
        window: NSWindow, prefix: String, output: URL, sameCount: Bool) async {
        do {
            guard let frame = fallbackLatestFrames.allObjects.first(where: { $0.window === window }) else {
                throw ProbeError("Failed-follow comparator has no mounted Latest button.")
            }
            try press(frame, window: window)
            await settle(0.8)
            let latest = try record("\(prefix)-manual-latest", scroll)
            assertions["\(prefix)-manual-latest-reached-edge"] = latest.atBottom
            try capture(window, "\(prefix)-manual-latest", output)
            guard sameCount else { return }
            try await readEarlier(scroll)
            await settle(0.5)
            _ = try record("\(prefix)-isolated-update-before", scroll)
            fixture.chat.messages[fixture.chat.messages.count - 1].text += appendedText("Same-count discriminator")
            await settle(0.8)
            _ = try record("\(prefix)-isolated-update-after", scroll)
            try capture(window, "\(prefix)-isolated-update-after", output)
        } catch {
            events.append("\(prefix)-comparator-error: \(error.localizedDescription)")
        }
    }
    private static func transcriptScroll(_ window: NSWindow) throws -> NSScrollView {
        func visit(_ view: NSView) -> [NSScrollView] {
            (view as? NSScrollView).map { [$0] } ?? view.subviews.flatMap(visit)
        }
        guard let root = window.contentView, let scroll = visit(root).first(where: {
            $0.hasVerticalScroller && $0.contentView.bounds.height > 100
        }) else { throw ProbeError("No native transcript scroll view in the real window.") }
        traceScroll(scroll)
        return scroll
    }
    private static func position(_ scroll: NSScrollView) -> Position {
        let nativeBottom = max(0, (scroll.documentView?.bounds.maxY ?? 0) - scroll.contentView.bounds.height)
        // SwiftUI's lazy document height can retain estimates even when the
        // final message is visibly at the bottom. The real chatBottom frame is
        // the production scroll target and is a more exact oracle than those
        // estimates. Keep both readings so the instrumentation is auditable.
        let bottom = fallbackBottomFrames.allObjects.compactMap { frame -> CGFloat? in
            guard frame.window === scroll.window, frame.bounds.height > 1,
                  let document = scroll.documentView, belongsToDocument(frame, document) else { return nil }
            if fallbackLastRowFrames.contains(frame),
               lastRowIDs[ObjectIdentifier(frame)] != fixtureChat?.messages.last?.id { return nil }
            return frame.convert(frame.bounds, to: document).maxY - scroll.contentView.bounds.height
        }.max() ?? nativeBottom
        return Position(origin: scroll.contentView.bounds.minY,
                        bottom: max(0, bottom), viewport: scroll.contentView.bounds.height,
                        nativeBottom: nativeBottom)
    }
    private static func record(_ key: String, _ scroll: NSScrollView) throws -> Position {
        let value = position(scroll)
        positions[key] = value
        readerRows[key] = semanticRows(scroll)
        try require(value.bottom > 100, "The fixture transcript is not scrollable (\(key)).")
        return value
    }
    private static func semanticRows(_ scroll: NSScrollView) -> [TranscriptReaderOracle.Row] {
        guard let document = scroll.documentView, let chat = fixtureChat else { return [] }
        let currentIDs = Set(chat.messages.map(\.id))
        var rows = readerFrames.allObjects.compactMap { frame -> TranscriptReaderOracle.Row? in
            guard frame.window === scroll.window, belongsToDocument(frame, document),
                  let id = readerIDs[ObjectIdentifier(frame)], currentIDs.contains(id) else { return nil }
            let rect = frame.convert(frame.bounds, to: document)
            return .init(id: id, minY: rect.minY, maxY: rect.maxY)
        }
        for view in readerDocuments.allObjects where view.window === scroll.window && belongsToDocument(view, document) {
            guard let layout = view.layoutManager, let container = view.textContainer,
                  let text = view.textStorage, let ranges = readerRanges[ObjectIdentifier(view)] else { continue }
            for (id, range) in ranges where currentIDs.contains(id) && range.length > 0
                && range.location >= 0 && range.location <= text.length && range.length <= text.length - range.location {
                let glyphs = layout.glyphRange(forCharacterRange: range, actualCharacterRange: nil)
                var rect = layout.boundingRect(forGlyphRange: glyphs, in: container)
                rect.origin.x += view.textContainerOrigin.x
                rect.origin.y += view.textContainerOrigin.y
                rect = view.convert(rect, to: document)
                rows.append(.init(id: id, minY: rect.minY, maxY: rect.maxY))
            }
        }
        return rows.sorted { $0.id.uuidString < $1.id.uuidString }
    }
    private static func preservesReader(_ before: String, _ after: String, renderer: String, tolerance: Double = 2) throws -> Bool {
        guard let a = positions[before], let b = positions[after] else { throw ProbeError("Missing reader samples.") }
        guard renderer == "fallback" else { return abs(a.origin - b.origin) <= 2 }
        let anchor = try TranscriptReaderOracle.capture(readerRows[before] ?? [], origin: a.origin, height: a.viewport)
        return try TranscriptReaderOracle.preserves(anchor, rows: readerRows[after] ?? [], origin: b.origin, height: b.viewport, tolerance: tolerance)
    }
    private static func atLatest(_ key: String, renderer: String) throws -> Bool {
        guard let p = positions[key] else { throw ProbeError("Missing Latest sample.") }
        guard renderer == "fallback" else { return p.atBottom }
        guard let id = fixtureChat?.messages.last?.id else { throw ProbeError("Missing Latest message identity.") }
        return try TranscriptReaderOracle.atLatest(id, rows: readerRows[key] ?? [], origin: p.origin, height: p.viewport)
    }
    private static func belongsToDocument(_ frame: NSView, _ document: NSView) -> Bool {
        var ancestor: NSView? = frame
        while let current = ancestor {
            if current === document { return true }
            ancestor = current.superview
        }
        return false
    }
    private static func resizePreservesReader(before: Position, after: Position, tolerance: Double) -> Bool {
        abs(after.origin - min(before.origin, after.nativeBottom)) <= tolerance
    }
    private static func readEarlier(_ scroll: NSScrollView) async throws {
        if scroll.documentView is NSTextView {
            scroll.contentView.scroll(to: NSPoint(x: 0, y: position(scroll).nativeBottom * 0.45))
            scroll.reflectScrolledClipView(scroll.contentView)
            await settle(0.5)
            try require(position(scroll).distance > 100, "Document reader setup did not establish a reading viewport.")
            return
        }
        // Materialize the lazy settled-document region before recording a
        // numeric reader origin. Stopping inside an estimated spacer let an
        // append replace estimates with TextKit height and changed the whole
        // native coordinate system without an automatic follow request.
        func wheel(_ delta: Int32, phase: CGScrollPhase) throws {
            guard let cg = CGEvent(scrollWheelEvent2Source: nil, units: .pixel,
                                   wheelCount: 1, wheel1: delta, wheel2: 0, wheel3: 0) else {
                throw ProbeError("Could not construct a real scroll-wheel event.")
            }
            cg.setIntegerValueField(.scrollWheelEventIsContinuous, value: 1)
            cg.setIntegerValueField(.scrollWheelEventPointDeltaAxis1, value: Int64(delta))
            cg.setIntegerValueField(.scrollWheelEventDeltaAxis1, value: Int64(delta / 10))
            cg.setIntegerValueField(.scrollWheelEventScrollPhase, value: Int64(phase.rawValue))
            guard let event = NSEvent(cgEvent: cg) else { throw ProbeError("Could not deliver scroll-wheel input.") }
            scroll.scrollWheel(with: event)
        }
        for step in 0..<100 {
            try wheel(70, phase: step == 0 ? .began : .changed)
            await settle(0.04)
            if scroll.contentView.bounds.minY <= 1 { break }
        }
        try wheel(0, phase: .ended)
        await settle(0.4)
        try require(scroll.contentView.bounds.minY <= 1, "Fallback reader setup did not materialize the oldest settled content.")
        let target = position(scroll).nativeBottom * 0.45
        for step in 0..<100 {
            try wheel(-70, phase: step == 0 ? .began : .changed)
            await settle(0.04)
            if scroll.contentView.bounds.minY >= target { break }
        }
        try wheel(0, phase: .ended)
        await settle(0.4)
        try require(scroll.contentView.bounds.minY >= 100 && position(scroll).distance > 100,
                    "Scroll-wheel setup did not establish a settled reading viewport.")
    }
    private static func require(_ condition: Bool, _ message: String) throws {
        guard condition else { throw ProbeError(message) }
    }
    private static func press(_ frame: NSView, window: NSWindow, isSettings: Bool = false) throws {
        let point = frame.convert(NSPoint(x: frame.bounds.midX, y: frame.bounds.midY), to: nil)
        let time = ProcessInfo.processInfo.systemUptime
        guard let down = NSEvent.mouseEvent(with: .leftMouseDown, location: point, modifierFlags: [], timestamp: time,
                                            windowNumber: window.windowNumber, context: nil, eventNumber: 0, clickCount: 1, pressure: 1),
              let up = NSEvent.mouseEvent(with: .leftMouseUp, location: point, modifierFlags: [], timestamp: time + 0.01,
                                          windowNumber: window.windowNumber, context: nil, eventNumber: 1, clickCount: 1, pressure: 0)
        else { throw ProbeError("Could not construct real mouse events.") }
        window.sendEvent(down)
        window.sendEvent(up)
        if isSettings { actualSettingsMousePresses += 1 }
        else { actualMousePresses += 1 }
    }
    private static func capture(_ window: NSWindow, _ name: String, _ output: URL) throws {
        _ = try WindowSelfCapture.captureViewHierarchy(window: window, to: output.appendingPathComponent("\(name).png"))
    }
    private static func write(_ verdict: Verdict, _ output: URL) throws {
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
        let path = output.appendingPathComponent("autoscroll-verification.json")
        try encoder.encode(verdict).write(to: path, options: .atomic)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: path.path)
    }
    private static func settle(_ seconds: Double) async { try? await Task.sleep(nanoseconds: UInt64(seconds * 1_000_000_000)) }
    private static func log(_ message: String) { FileHandle.standardError.write(Data("commandem-autoscroll: \(message)\n".utf8)) }
}

struct AutoScrollReaderProbe: NSViewRepresentable {
    let messageID: UUID
    func makeNSView(context: Context) -> AutoScrollLiveProbe.LatestFrame.Frame { .init() }
    func updateNSView(_ view: AutoScrollLiveProbe.LatestFrame.Frame, context: Context) {
        AutoScrollLiveProbe.registerReader(view, id: messageID)
    }
    func sizeThatFits(_ proposal: ProposedViewSize, nsView: AutoScrollLiveProbe.LatestFrame.Frame, context: Context) -> CGSize? {
        CGSize(width: proposal.width ?? 16, height: proposal.height ?? 16)
    }
}

struct AutoScrollLatestProbe: NSViewRepresentable {
    func makeNSView(context: Context) -> AutoScrollLiveProbe.LatestFrame.Frame { .init() }
    func updateNSView(_ view: AutoScrollLiveProbe.LatestFrame.Frame, context: Context) { AutoScrollLiveProbe.registerFallbackLatest(view) }
    func sizeThatFits(_ proposal: ProposedViewSize, nsView: AutoScrollLiveProbe.LatestFrame.Frame, context: Context) -> CGSize? {
        CGSize(width: proposal.width ?? 16, height: proposal.height ?? 16)
    }
}

/// Only mounted by the isolated Settings fixture. It records the production
/// button's frame without intercepting input or replacing its action.
struct ChatStylePresetButtonProbe: NSViewRepresentable {
    let preset: ChatStylePreset
    func makeNSView(context: Context) -> AutoScrollLiveProbe.LatestFrame.Frame { .init() }
    func updateNSView(_ view: AutoScrollLiveProbe.LatestFrame.Frame, context: Context) {
        AutoScrollLiveProbe.registerStyleButton(view, preset: preset)
    }
    func sizeThatFits(_ proposal: ProposedViewSize, nsView: AutoScrollLiveProbe.LatestFrame.Frame, context: Context) -> CGSize? {
        CGSize(width: proposal.width ?? 16, height: proposal.height ?? 16)
    }
}

struct AutoScrollBottomProbe: NSViewRepresentable {
    var isSentinel = false
    var lastRowID: UUID?
    func makeNSView(context: Context) -> AutoScrollLiveProbe.LatestFrame.Frame { .init() }
    func updateNSView(_ view: AutoScrollLiveProbe.LatestFrame.Frame, context: Context) { AutoScrollLiveProbe.registerFallbackBottom(view, isSentinel: isSentinel, lastRowID: lastRowID) }
    func sizeThatFits(_ proposal: ProposedViewSize, nsView: AutoScrollLiveProbe.LatestFrame.Frame, context: Context) -> CGSize? {
        CGSize(width: proposal.width ?? 16, height: proposal.height ?? 12)
    }
}

struct AutoScrollThinkingProbe: NSViewRepresentable {
    func makeNSView(context: Context) -> AutoScrollLiveProbe.LatestFrame.Frame { .init() }
    func updateNSView(_ view: AutoScrollLiveProbe.LatestFrame.Frame, context: Context) { AutoScrollLiveProbe.registerFallbackThinking(view) }
}
