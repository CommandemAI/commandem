import SwiftUI
import UIKit
import GestureContract

#if DEBUG
import CoreFoundation

// A separately opted-in diagnostic reads setter delivery without making that
// delivery observable SwiftUI state. It changes no preference or input route.
@MainActor
private struct MobileShortcutPreferenceContext {
    let contextRevision: UInt64
    let bindingRevision: UInt64
    let selected: String
    let configured: Bool
    let demo: Bool
    let profilePresent: Bool
    let presented: Bool
    let sessionPresent: Bool
    let active: Bool
    let exhausted: Bool

    var object: [String: Any] {
        ["context_revision": contextRevision, "binding_revision": bindingRevision,
         "selected": selected, "configured": configured, "demo": demo,
         "profile_present": profilePresent, "presented": presented,
         "session_present": sessionPresent, "active": active, "exhausted": exhausted]
    }
}

@MainActor
private enum MobileShortcutPreferenceWitness {
    static let enabled = ProcessInfo.processInfo.environment["COMMANDEM_IOS_SHORTCUTS_UI_TEST"] == "1"
        && ProcessInfo.processInfo.environment["COMMANDEM_IOS_SHORTCUTS_PREFERENCE_WITNESS"] == "1"
    private static let limit: UInt64 = 10_000
    private static var getterSequence: UInt64 = 0
    private static var entries: UInt64 = 0
    private static var returns: UInt64 = 0
    private static var overflow = false
    private static var requested: Bool?
    private static var before: Bool?
    private static var after: Bool?
    private static var returnPath = "none"
    private static var entryContext: MobileShortcutPreferenceContext?
    private static var returnContext: MobileShortcutPreferenceContext?

    private static func increment(_ value: inout UInt64) {
        if value < limit { value += 1 } else { overflow = true }
    }

    static func enter(_ value: Bool, before observed: Bool, context: MobileShortcutPreferenceContext) {
        guard enabled else { return }
        increment(&entries)
        requested = value
        before = observed
        after = nil
        entryContext = context
        returnContext = nil
        returnPath = "none"
    }

    static func returned(_ path: String, after observed: Bool, context: MobileShortcutPreferenceContext) {
        guard enabled else { return }
        increment(&returns)
        after = observed
        returnContext = context
        returnPath = path
    }

    static func value(projection: [String: Any]) -> String {
        increment(&getterSequence)
        let stored = UserDefaults.standard.object(forKey: MobileGestureShortcutPreferences.drawEnabledKey)
        let storage: [String: Any]
        if stored == nil {
            storage = ["kind": "missing", "value": NSNull()]
        } else if let number = stored as? NSNumber, CFGetTypeID(number) == CFBooleanGetTypeID() {
            storage = ["kind": "bool", "value": number.boolValue]
        } else {
            storage = ["kind": "invalid", "value": NSNull()]
        }
        let packet: [String: Any] = [
            "schema": 1, "getter_sequence": getterSequence, "entries": entries,
            "returns": returns, "overflow": overflow,
            "requested": requested.map { $0 as Any } ?? NSNull(),
            "before": before.map { $0 as Any } ?? NSNull(),
            "after": after.map { $0 as Any } ?? NSNull(), "return_path": returnPath,
            "entry_context": entryContext.map { $0.object as Any } ?? NSNull(),
            "return_context": returnContext.map { $0.object as Any } ?? NSNull(),
            "projection": projection, "storage": storage,
        ]
        guard let data = try? JSONSerialization.data(withJSONObject: packet, options: [.sortedKeys]),
              let text = String(data: data, encoding: .utf8) else { return "{}" }
        return text
    }
}

@MainActor
private struct MobileShortcutPreferenceReadout: UIViewRepresentable {
    let projection: () -> [String: Any]

    func makeUIView(context: Context) -> MobileShortcutPreferenceReadoutView {
        let view = MobileShortcutPreferenceReadoutView(frame: .zero)
        view.readProjection = projection
        return view
    }

    func updateUIView(_ view: MobileShortcutPreferenceReadoutView, context: Context) {
        // This closure may capture an older Root projection. The ledger and
        // resolved preference lookup are read separately in the native getter.
        view.readProjection = projection
    }
}

@MainActor
private final class MobileShortcutPreferenceReadoutView: UIView {
    var readProjection: (() -> [String: Any])?

    override init(frame: CGRect) {
        super.init(frame: frame)
        isUserInteractionEnabled = false
        isAccessibilityElement = true
        accessibilityIdentifier = "shortcuts.preference-state"
        accessibilityLabel = "Preference delivery witness"
        accessibilityTraits = .staticText
        backgroundColor = .clear
    }

    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    override var accessibilityValue: String? {
        get {
            guard let projection = readProjection else { return "{}" }
            return MobileShortcutPreferenceWitness.value(projection: projection())
        }
        set { /* Read-only fixture; accessibility must not write a preference. */ }
    }
}
#endif

// CommandemApp is the iOS client for the Commandem command center: a phone-native
// view of "what needs me across every repo" over the Go core's HTTP API, with
// tap-to-dispatch (ack/snooze/open). Deliberately thin -- attention bucketing,
// summaries, and suggested actions are all computed Go-side and rendered here,
// the same contract the macOS shell has with `commandem stream`.
@main
struct CommandemApp: App {
    @StateObject private var api = CommandemAPI()
    @AppStorage(MobileAppearance.key) private var appearance = MobileAppearance.system.rawValue
    @AppStorage(MobileAccent.key) private var accent = MobileAccent.blue.rawValue
    @AppStorage(MobileThemeSelection.key) private var fullPalette = ""

    private var selectedTheme: MobileTheme? {
        api.mobileTheme(selection: fullPalette)
    }

    private var preferredScheme: ColorScheme? {
        if let theme = selectedTheme { return theme.isDark ? .dark : .light }
        switch MobileAppearance.resolve(appearance) {
        case .system: return nil
        case .light: return .light
        case .dark: return .dark
        }
    }

    private var accentColor: Color {
        if let theme = selectedTheme { return Color(hex: theme.accent) }
        switch MobileAccent.resolve(accent) {
        case .blue: return .blue
        case .indigo: return .indigo
        case .purple: return .purple
        case .teal: return .teal
        case .orange: return .orange
        case .pink: return .pink
        }
    }

    var body: some Scene {
        WindowGroup {
            RootView()
                .environmentObject(api)
                .mobileThemeRoot(selectedTheme)
                .preferredColorScheme(preferredScheme)
                .tint(accentColor)
                .task(id: api.configured) {
                    if api.configured { await api.refreshThemes() }
                }
                .onOpenURL { url in
                    Task { await api.handlePairingURL(url, deviceName: UIDevice.current.name) }
                }
                .alert("Pairing failed", isPresented: Binding(
                    get: { api.configured && api.pairingError != nil },
                    set: { if !$0 { api.pairingError = nil } }
                )) {
                    Button("OK") { api.pairingError = nil }
                } message: {
                    Text(api.pairingError ?? "The pairing link could not be completed.")
                }
        }
    }
}

enum MobileRootTab: String, CaseIterable, Identifiable {
    case status, chat, fleet, roadmap, approvals

    var id: String { rawValue }

    var label: String {
        switch self {
        case .status: "Status"
        case .chat: "Chat"
        case .fleet: "Fleet"
        case .roadmap: "Roadmap"
        case .approvals: "Inbox"
        }
    }

    var symbol: String {
        switch self {
        case .status: "list.bullet.rectangle"
        case .chat: "bubble.left.and.bubble.right"
        case .fleet: "point.3.connected.trianglepath.dotted"
        case .roadmap: "map"
        case .approvals: "tray.full"
        }
    }
}

struct RootView: View {
    @EnvironmentObject var api: CommandemAPI
    @Environment(\.horizontalSizeClass) private var horizontalSizeClass
    @Environment(\.scenePhase) private var scenePhase
    @StateObject private var reachability = ReachabilityModel()
    @StateObject private var reviews = MobileReviewModel()
    @State private var selectedTab: MobileRootTab
    @AppStorage(MobileGestureShortcutPreferences.drawEnabledKey) private var drawEnabled = false
    @State private var showShortcuts = false
    @State private var shortcutSession: MobileGestureShortcutSession?
    @State private var padLifetime = UUID()
    @State private var contextRevision: UInt64 = 0
    @State private var bindingRevision: UInt64 = 0
    @State private var shortcutDispatchCount: UInt64 = 0
    @State private var captureRevisionExhausted = false
    @State private var shortcutOpenError = false

    init() {
        // Debug-only visual harness seam: simulator screenshots can choose a
        // tab without UI automation or changing a user's persisted choice.
        #if DEBUG
        _ = Self.resetDrawPreferenceOnce
        let requested = ProcessInfo.processInfo.environment["COMMANDEM_IOS_TAB"]
        _selectedTab = State(initialValue: MobileRootTab(rawValue: requested ?? "") ?? .status)
        #else
        _selectedTab = State(initialValue: .status)
        #endif
        _drawEnabled = AppStorage(wrappedValue: false, MobileGestureShortcutPreferences.drawEnabledKey)
    }

    #if DEBUG
    private static let resetDrawPreferenceOnce: Void = {
        if ProcessInfo.processInfo.environment["COMMANDEM_IOS_SHORTCUTS_RESET_PREFERENCE"] == "1" {
            // Reset only the owned fixture preference once per process. View
            // reconstruction must not erase an opt-in later in this launch.
            UserDefaults.standard.removeObject(forKey: MobileGestureShortcutPreferences.drawEnabledKey)
        }
    }()
    #endif

    private var navigationMode: MobileNavigationMode {
        return MobileLayoutPolicy.navigationMode(hasRegularHorizontalSizeClass: horizontalSizeClass == .regular)
    }

    var body: some View {
        #if DEBUG
        if ProcessInfo.processInfo.environment["COMMANDEM_IOS_SHORTCUTS_LARGE_TEXT"] == "1" {
            rootContent.dynamicTypeSize(.accessibility3)
        } else {
            rootContent
        }
        #else
        rootContent
        #endif
    }

    private var rootContent: some View {
        Group {
            if api.configured {
                configuredContent
            } else {
                SetupView()
            }
        }
    }

    private var configuredContent: some View {
        Group {
            switch navigationMode {
            case .tabs:
                compactTabs
            case .sidebar:
                regularSidebar
                    .safeAreaInset(edge: .bottom) { shortcutEntry }
            }
        }
        .id(api.activeProfileID ?? (api.demo ? "demo" : "unprofiled"))
        .environmentObject(reachability)
        .environmentObject(reviews)
        .task(id: api.activeProfileID) { reachability.start(api) }
        .task(id: "\(api.activeProfileID ?? "unprofiled"):\(api.demo)") {
            reviews.reset()
            await reviews.poll(api)
        }
        .environment(\.mobileGestureShortcuts, MobileGestureShortcutControls(
            drawEnabled: drawPreferenceBinding, openPanel: openShortcuts
        ))
        .sheet(isPresented: shortcutPresentationBinding) {
            if let session = shortcutSession {
                let presentedLifetime = padLifetime
                MobileGestureShortcutPad(
                    session: session,
                    environment: { shortcutEnvironment(for: presentedLifetime) },
                    eligibility: shortcutEligibility,
                    onAction: { selectShortcut($0, presentedLifetime: presentedLifetime) }
                )
                .environment(\.mobileGestureShortcuts, MobileGestureShortcutControls(
                    drawEnabled: drawPreferenceBinding, openPanel: openShortcuts
                ))
                #if DEBUG
                .overlay(alignment: .bottomTrailing) { shortcutRootWitness }
                .overlay(alignment: .bottomLeading) {
                    if showShortcuts { shortcutPreferenceWitness }
                }
                #endif
            }
        }
        .alert("Shortcuts unavailable", isPresented: $shortcutOpenError) {
            Button("OK") {}
        } message: {
            Text("The shortcut panel could not be opened.")
        }
        .onChange(of: api.activeProfileID) { _, _ in
            // This observes a profile change after it occurred. It does not
            // certify unseen A-to-B-to-A history in the excluded API model.
            retireShortcutCapture(.viewChanged)
            showShortcuts = false
        }
        .onChange(of: api.configured) { _, _ in
            retireShortcutCapture(.originUnavailable)
            showShortcuts = false
        }
        .onChange(of: api.demo) { _, _ in
            retireShortcutCapture(.viewChanged)
            showShortcuts = false
        }
        .onChange(of: scenePhase) { _, phase in
            if phase != .active { retireShortcutCapture(.appBackgrounded) }
            // The owner-check window (MobileOwnerUnlock) counts background
            // time only; an inactive phase such as the app switcher or the
            // Face ID sheet itself does not start the clock.
            if phase == .background { MobileOwnerUnlock.shared.didEnterBackground() }
            if phase == .active { MobileOwnerUnlock.shared.didBecomeActive() }
        }
        .onReceive(NotificationCenter.default.publisher(for: UIApplication.protectedDataWillBecomeUnavailableNotification)) { _ in
            // The device locked.
            MobileOwnerUnlock.shared.deviceDidLock()
        }
        .onReceive(NotificationCenter.default.publisher(for: UIAccessibility.voiceOverStatusDidChangeNotification)) { _ in
            retireShortcutCapture(.accessibilityArbitration)
        }
        .onReceive(NotificationCenter.default.publisher(for: UIAccessibility.switchControlStatusDidChangeNotification)) { _ in
            retireShortcutCapture(.accessibilityArbitration)
        }
        .onDisappear {
            reachability.stop()
            retireShortcutCapture(.viewRemoved)
            removeShortcutPresentation()
        }
    }

    private var compactTabs: some View {
        TabView(selection: rootSelectionBinding) {
            StatusView()
                .safeAreaInset(edge: .bottom) { shortcutEntry }
                .tabItem { Label("Status", systemImage: "list.bullet.rectangle") }
                .tag(MobileRootTab.status)
            ChatView()
                .safeAreaInset(edge: .bottom) { shortcutEntry }
                .tabItem { Label("Chat", systemImage: "bubble.left.and.bubble.right") }
                .tag(MobileRootTab.chat)
            NavigationStack { FleetView() }
                .safeAreaInset(edge: .bottom) { shortcutEntry }
                .tabItem { Label("Fleet", systemImage: "point.3.connected.trianglepath.dotted") }
                .tag(MobileRootTab.fleet)
            RoadmapView()
                .safeAreaInset(edge: .bottom) { shortcutEntry }
                .tabItem { Label("Roadmap", systemImage: "map") }
                .tag(MobileRootTab.roadmap)
            ApprovalsView()
                .safeAreaInset(edge: .bottom) { shortcutEntry }
                .tabItem { Label("Inbox", systemImage: "tray.full") }
                .tag(MobileRootTab.approvals)
                .badge(reviews.pendingCount)
        }
        .accessibilityIdentifier("root.tabs")
    }

    private var regularSidebar: some View {
        NavigationSplitView {
            List {
                Section {
                    ForEach(MobileRootTab.allCases) { tab in
                        Button {
                            selectRoot(tab)
                        } label: {
                            HStack {
                                Label(tab.label, systemImage: tab.symbol)
                                Spacer()
                                if tab == .approvals && reviews.pendingCount > 0 {
                                    Text(reviews.pendingCount, format: .number)
                                        .font(.caption.weight(.semibold))
                                        .foregroundStyle(.white)
                                        .padding(.horizontal, 7)
                                        .padding(.vertical, 2)
                                        .background(.red, in: Capsule())
                                }
                            }
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .listRowBackground(
                            selectedTab == tab ? Color.accentColor.opacity(0.14) : Color.clear
                        )
                        .accessibilityIdentifier("root.sidebar.\(tab.rawValue)")
                        .accessibilityAddTraits(selectedTab == tab ? .isSelected : [])
                    }
                } header: {
                    MobileWordmarkView()
                }
            }
            .navigationTitle("Commandem")
            .accessibilityIdentifier("root.sidebar")
        } detail: {
            destination(for: selectedTab)
        }
        .navigationSplitViewStyle(.balanced)
    }

    private var rootSelectionBinding: Binding<MobileRootTab> {
        Binding(get: { selectedTab }, set: { selectRoot($0) })
    }

    private var shortcutPresentationBinding: Binding<Bool> {
        let lifetime = padLifetime
        return Binding(get: { showShortcuts && padLifetime == lifetime }, set: { presented in
            // A dismissed older sheet cannot clear a replacement session.
            guard padLifetime == lifetime else { return }
            if !presented { removeShortcutPresentation() }
            showShortcuts = presented
        })
    }

    private var drawPreferenceBinding: Binding<Bool> {
        Binding(get: { drawEnabled }, set: { enabled in
            #if DEBUG
            if MobileShortcutPreferenceWitness.enabled {
                MobileShortcutPreferenceWitness.enter(enabled, before: drawEnabled, context: shortcutPreferenceContext)
            }
            #endif
            guard enabled != drawEnabled else {
                #if DEBUG
                if MobileShortcutPreferenceWitness.enabled {
                    MobileShortcutPreferenceWitness.returned("early_equal", after: drawEnabled, context: shortcutPreferenceContext)
                }
                #endif
                return
            }
            // Explicit local changes retire BEFORE the preference is written.
            retireShortcutCapture(.bindingsChanged)
            if bindingRevision < UInt64.max {
                bindingRevision += 1
            } else {
                captureRevisionExhausted = true
            }
            drawEnabled = enabled
            #if DEBUG
            if MobileShortcutPreferenceWitness.enabled {
                MobileShortcutPreferenceWitness.returned("completed", after: drawEnabled, context: shortcutPreferenceContext)
            }
            #endif
        })
    }

    private func selectRoot(_ tab: MobileRootTab) {
        // Native tabs, sidebar and Shortcuts share one existing destination
        // assignment. Retire before the write, even if the destination repeats.
        retireShortcutCapture(.contextChanged)
        selectedTab = tab
    }

    private func retireShortcutCapture(_ reason: GestureCancellationReason) {
        _ = shortcutSession?.retire(reason: reason)
        if contextRevision < UInt64.max {
            contextRevision += 1
        } else {
            captureRevisionExhausted = true
        }
    }

    private func openShortcuts() {
        guard api.configured, !showShortcuts else { return }
        retireShortcutCapture(.viewRemoved)
        let lifetime = UUID()
        let platform: GesturePlatform = UIDevice.current.userInterfaceIdiom == .pad ? .iPadOS : .iOS
        guard let session = try? MobileGestureShortcutSession(
            platform: platform,
            configuration: MobileGestureShortcutSession.mobileStandardConfiguration,
            lifetimeID: lifetime
        ) else {
            shortcutOpenError = true
            return
        }
        padLifetime = lifetime
        shortcutSession = session
        showShortcuts = true
    }

    private func removeShortcutPresentation() {
        retireShortcutCapture(.viewRemoved)
        // A removed pad may never deliver another original contact callback.
        // Reopening gets a new session/lifetime, rather than reviving draining.
        shortcutSession = nil
        showShortcuts = false
    }

    private func shortcutEnvironment(for presentedLifetime: UUID) -> MobileGestureShortcutEnvironment {
        let current = api.configured && showShortcuts && padLifetime == presentedLifetime
        let profile = api.activeProfileID ?? (api.demo ? "demo" : "unprofiled")
        let context = current ? InvocationContext(
            windowID: "mobile-root",
            viewID: "\(padLifetime.uuidString):\(profile)",
            contextRevision: contextRevision,
            bindingRevision: bindingRevision
        ) : nil
        return MobileGestureShortcutEnvironment(
            context: context,
            drawEnabled: drawEnabled && !captureRevisionExhausted,
            accessibilityAllowsCapture: !UIAccessibility.isVoiceOverRunning
                && !UIAccessibility.isSwitchControlRunning
        )
    }

    private func shortcutEligibility(_ input: GestureInput, _ action: ActionRef) -> GestureUnavailableReason? {
        guard input.platform == .iOS || input.platform == .iPadOS else { return .unsupportedPlatform }
        guard input.surface == .shortcutPad else { return .unsupportedSurface }
        guard action.family == .mobileRootDestination,
              let tab = MobileRootTab(rawValue: action.id),
              [.status, .chat, .fleet, .roadmap].contains(tab) else { return .unknownAction }
        return nil
    }

    private func selectShortcut(_ action: ActionRef, presentedLifetime: UUID) -> Bool {
        guard api.configured, showShortcuts, padLifetime == presentedLifetime,
              action.family == .mobileRootDestination,
              let tab = MobileRootTab(rawValue: action.id),
              MobileRootTab.allCases.contains(tab),
              shortcutDispatchCount < UInt64.max else { return false }
        selectRoot(tab)
        // This counter follows the actual selectedTab assignment. It never
        // substitutes an intended candidate for the native destination state.
        shortcutDispatchCount += 1
        return true
    }

    // Mission 661 (the mobile gesture shortcut pad) is still unfinished --
    // its own UI-test suite has an open, unresolved blocker (see the
    // roadmap note). Gate the entire entry bar out of release builds so an
    // in-progress feature never ships visible; the DEBUG build (and its
    // UI tests) keeps the full, working surface unchanged.
    #if DEBUG
    // The bar is a bottom safeAreaInset on each root tab. Pushed pages and a
    // focused composer do NOT inherit that inset, so while it was always on it
    // sat over the bottom ~90pt of every pushed screen and over the chat
    // composer/Send button with the keyboard up (measured 2026-11-11: it hid
    // the Local Comments fixture's release button and the steering composer,
    // failing both UI test classes). Show it only when the shortcut UI tests
    // arm it or a developer opts in with COMMANDEM_IOS_SHORTCUTS_ENTRY=1.
    private static let shortcutEntryVisible: Bool = {
        let env = ProcessInfo.processInfo.environment
        return env["COMMANDEM_IOS_SHORTCUTS_UI_TEST"] == "1"
            || env["COMMANDEM_IOS_SHORTCUTS_ENTRY"] == "1"
    }()
    #endif

    @ViewBuilder
    private var shortcutEntry: some View {
        #if DEBUG
        if Self.shortcutEntryVisible {
            HStack {
                Spacer()
                Button("Shortcuts", systemImage: "hand.draw", action: openShortcuts)
                    .frame(minHeight: 44)
                    .accessibilityIdentifier("shortcuts.open")
                if !showShortcuts { shortcutRootWitness }
            }
            .padding(.horizontal)
            .background(.thinMaterial)
            .overlay(alignment: .bottomLeading) {
                if !showShortcuts { shortcutPreferenceWitness }
            }
        }
        #else
        EmptyView()
        #endif
    }

    #if DEBUG
    private var shortcutPreferenceContext: MobileShortcutPreferenceContext {
        MobileShortcutPreferenceContext(
            contextRevision: contextRevision, bindingRevision: bindingRevision,
            selected: selectedTab.rawValue, configured: api.configured, demo: api.demo,
            profilePresent: api.activeProfileID != nil, presented: showShortcuts,
            sessionPresent: shortcutSession != nil, active: scenePhase == .active,
            exhausted: captureRevisionExhausted
        )
    }

    @ViewBuilder
    private var shortcutPreferenceWitness: some View {
        if MobileShortcutPreferenceWitness.enabled {
            MobileShortcutPreferenceReadout(projection: {
                ["draw_enabled": drawEnabled, "context": shortcutPreferenceContext.object]
            })
            .frame(width: 8, height: 8)
            .allowsHitTesting(false)
        }
    }

    @ViewBuilder
    private var shortcutRootWitness: some View {
        if ProcessInfo.processInfo.environment["COMMANDEM_IOS_SHORTCUTS_UI_TEST"] == "1" {
            Text(shortcutRootState)
                .font(.system(size: 1))
                .frame(width: 1, height: 1)
                .accessibilityLabel(shortcutRootState)
                .accessibilityIdentifier("shortcuts.root-state")
        }
    }

    private var shortcutRootState: String {
        let state: [String: Any] = ["selected": selectedTab.rawValue, "dispatch_count": shortcutDispatchCount]
        guard let data = try? JSONSerialization.data(withJSONObject: state, options: [.sortedKeys]),
              let text = String(data: data, encoding: .utf8) else { return "{}" }
        return text
    }
    #endif

    @ViewBuilder
    private func destination(for tab: MobileRootTab) -> some View {
        switch tab {
        case .status:
            StatusView()
        case .chat:
            ChatView()
        case .fleet:
            NavigationStack { FleetView() }
        case .roadmap:
            RoadmapView()
        case .approvals:
            ApprovalsView()
        }
    }
}
