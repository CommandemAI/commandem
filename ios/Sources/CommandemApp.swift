import SwiftUI
import UIKit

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
        case .approvals: "Review"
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
    @StateObject private var reachability = ReachabilityModel()
    @StateObject private var reviews = MobileReviewModel()
    @State private var selectedTab: MobileRootTab

    init() {
        // Debug-only visual harness seam: simulator screenshots can choose a
        // tab without UI automation or changing a user's persisted choice.
        #if DEBUG
        let requested = ProcessInfo.processInfo.environment["COMMANDEM_IOS_TAB"]
        _selectedTab = State(initialValue: MobileRootTab(rawValue: requested ?? "") ?? .status)
        #else
        _selectedTab = State(initialValue: .status)
        #endif
    }

    private var navigationMode: MobileNavigationMode {
        return MobileLayoutPolicy.navigationMode(hasRegularHorizontalSizeClass: horizontalSizeClass == .regular)
    }

    var body: some View {
        if api.configured {
            configuredContent
        } else {
            SetupView()
        }
    }

    private var configuredContent: some View {
        Group {
            switch navigationMode {
            case .tabs:
                compactTabs
            case .sidebar:
                regularSidebar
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
        .onDisappear { reachability.stop() }
    }

    private var compactTabs: some View {
        TabView(selection: $selectedTab) {
            StatusView()
                .tabItem { Label("Status", systemImage: "list.bullet.rectangle") }
                .tag(MobileRootTab.status)
            ChatView()
                .tabItem { Label("Chat", systemImage: "bubble.left.and.bubble.right") }
                .tag(MobileRootTab.chat)
            NavigationStack { FleetView() }
                .tabItem { Label("Fleet", systemImage: "point.3.connected.trianglepath.dotted") }
                .tag(MobileRootTab.fleet)
            RoadmapView()
                .tabItem { Label("Roadmap", systemImage: "map") }
                .tag(MobileRootTab.roadmap)
            ApprovalsView()
                .tabItem { Label("Review", systemImage: "tray.full") }
                .tag(MobileRootTab.approvals)
                .badge(reviews.pendingCount)
        }
        .accessibilityIdentifier("root.tabs")
    }

    private var regularSidebar: some View {
        NavigationSplitView {
            List {
                Section("Commandem") {
                    ForEach(MobileRootTab.allCases) { tab in
                        Button {
                            selectedTab = tab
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
                }
            }
            .navigationTitle("Commandem")
            .accessibilityIdentifier("root.sidebar")
        } detail: {
            destination(for: selectedTab)
        }
        .navigationSplitViewStyle(.balanced)
    }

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
