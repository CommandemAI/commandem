import SwiftUI
#if DEBUG
import UIKit
#endif

// StatusView is the phone home screen, redesigned attention-first (part 2 of
// the 2026-10-13 iOS UX audit): "Needs you" merges attention projects with
// the pending-approval and review-inbox queues into ONE urgency-ranked list
// (the Go core's rules.Urgency/AttentionReason, never re-derived here), each
// row carrying its own inline primary action so a quick decision never needs
// a second screen. "Running" surfaces in-flight agent work with a Kill brake.
// Everything else collapses into the existing searchable Active/Idle lists.
struct StatusView: View {
    @EnvironmentObject var api: CommandemAPI
    @EnvironmentObject var reach: ReachabilityModel
    @EnvironmentObject var reviews: MobileReviewModel
    @EnvironmentObject var ownerSteps: MobileOwnerStepsModel
    @EnvironmentObject var feed: MobileChangeFeed
    @Environment(\.mobileTheme) private var mobileTheme
    @State private var data: StatusResponse?
    @State private var queueState = StatusQueueState()
    /// Why the last status read failed while the previous projects stay on screen (audit item 4).
    @State private var dataStale: String?
    /// The one entry to load(): timer, pull to refresh, change ticks and
    /// post-action reloads all share it, so fetches never double up or race.
    @StateObject private var guardedLoad = GuardedLoad()
    @State private var error: String?
    @State private var loading = true
    @State private var lastChecked: Date?
    @State private var searchText = ""
    @State private var resolving: Set<String> = []
    // UI acceptance uses synthetic presentation only; demo decisions are
    // filtered locally (DemoData.approvals/inbox are a static fixture reread
    // every poll tick, so writing through MobileReviewModel's shared remove
    // would just reappear 5s later -- same pattern ApprovalsView uses).
    @State private var resolvedDemo: Set<String> = []
    @State private var actionMessage: String?
    @State private var actionMessageIsError = false
    @State private var killTarget: WebRun?
    // Idle is almost always the largest, least-actionable bucket (~80
    // projects renders flat without this); collapsed by default so the
    // list opens on what matters, expandable with a tap on its header.
    @State private var idleExpanded = false
    @State private var showSettings = {
        #if DEBUG
        // Simulator screenshot seam: open the real settings sheet without UI
        // automation. Release builds always begin with the sheet closed.
        return ProcessInfo.processInfo.environment["COMMANDEM_IOS_SHOW_SETTINGS"] == "1"
        #else
        return false
        #endif
    }()

    private var needsYouRows: [NeedsYouRow] {
        NeedsYouRow.merged(attention: data?.visibleAttention ?? [], approvals: reviews.approvals, inbox: reviews.visibleInbox)
            .filter { !resolvedDemo.contains($0.id) }
    }

    private var inFlightRuns: [WebRun] {
        (queueState.queue?.runs ?? []).filter { ["queued", "planning", "executing"].contains($0.phase) }
    }

    var body: some View {
        NavigationStack {
            Group {
                if loading && data == nil {
                    ProgressView("Loading…")
                } else if let data {
                    List {
                        MobileOwnerStepsSection(model: ownerSteps, service: api)
                        needsYouSection
                        runningSection
                        bucket("Active", data.visibleActive, tint: StatusPalette.info(theme: mobileTheme), showSuggest: false)
                        bucket("Idle", data.visibleIdle, tint: .secondary, showSuggest: false, collapsible: true)
                    }
                    .listStyle(.insetGrouped)
                    .mobileThemedScrollableBackground()
                    .accessibilityIdentifier("status.list")
                    .searchable(text: $searchText, placement: .navigationBarDrawer(displayMode: .automatic),
                                prompt: "Search projects")
                } else if let error {
                    ReadFailureView(reason: error, onRetry: { Task { await load() } })
                }
            }
            .safeAreaInset(edge: .top) {
                VStack(spacing: 8) {
                    ReachabilityBanner(state: reach.state, lastReachable: reach.lastReachable,
                                       onRetry: { Task { await retry() } })
                    if let stale = dataStale {
                        StaleDataBanner(reason: stale, onRetry: { Task { await load() } })
                            .padding(.horizontal, 12)
                    }
                    if let actionMessage {
                        Label(actionMessage, systemImage: actionMessageIsError ? "exclamationmark.triangle.fill" : "checkmark.circle")
                            .font(.caption)
                            .foregroundStyle(actionMessageIsError ? .red : .secondary)
                            .padding(.horizontal, 12).padding(.vertical, 8)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .background(.ultraThinMaterial)
                            .accessibilityIdentifier("status.action.message")
                    }
                }
            }
            .navigationTitle("Commandem")
            .navigationBarTitleDisplayMode(.inline)
            .navigationDestination(for: Project.self) { p in
                ProjectDetailView(project: p)
            }
            .loadedMarker("needsYou.loaded", when: !(loading && data == nil))
            .toolbar {
                ToolbarItem(placement: .principal) { MobileWordmarkView() }
                ToolbarItem(placement: .topBarTrailing) {
                    Button { showSettings = true } label: {
                        Image(systemName: "gearshape")
                    }
                    .accessibilityLabel("Settings")
                    .accessibilityIdentifier("status.settings")
                }
                ToolbarItem(placement: .topBarTrailing) {
                    Menu {
                        Button("Refresh", systemImage: "arrow.clockwise") { Task { await guardedLoad.trigger() } }
                        if api.demo {
                            Button("Exit demo", systemImage: "xmark.circle") { api.signOut() }
                        } else {
                            Button("Remove this Mac", systemImage: "rectangle.portrait.and.arrow.right", role: .destructive) {
                                api.signOut()
                            }
                        }
                    } label: { Image(systemName: "ellipsis.circle") }
                }
            }
            .confirmationDialog("Kill this run?", isPresented: killDialogShown, titleVisibility: .visible,
                                presenting: killTarget) { run in
                Button("Kill \(run.project)", role: .destructive) { killRun(run) }
            } message: { _ in
                Text("Stops this worker at its next turn boundary.")
            }
            .refreshable { await guardedLoad.trigger() }
            .sheet(isPresented: $showSettings) { SettingsView() }
            // Auto-refresh honoring the server's refresh_ms (its --interval),
            // floor 3s. The .task dies with the view, so no loop outlives it.
            .task {
                guardedLoad.work = { await load() }
                await pollLoop()
            }
            // A needs_you or lanes change reads sooner than the next tick.
            // One tick covers both topics, and every trigger goes through the
            // one guarded load, so a hello is one fetch and none overlap.
            .onChange(of: feed.statusTick) { _, _ in Task { await guardedLoad.trigger() } }
        }
    }

    private var killDialogShown: Binding<Bool> {
        Binding(get: { killTarget != nil }, set: { if !$0 { killTarget = nil } })
    }

    @ViewBuilder
    private var needsYouSection: some View {
        Section(needsYouRows.isEmpty ? "Needs you" : "Needs you (\(needsYouRows.count))") {
            if needsYouRows.isEmpty {
                VStack(alignment: .leading, spacing: 4) {
                    Label("Nothing needs you", systemImage: "checkmark.circle")
                        .foregroundStyle(.secondary)
                    if let lastChecked {
                        StalenessLabel(date: lastChecked)
                    } else {
                        Text("Checking…").font(.caption2).foregroundStyle(.tertiary)
                    }
                }
                .padding(.vertical, 4)
                .accessibilityIdentifier("needsyou.empty")
            } else {
                ForEach(needsYouRows) { row in
                    NeedsYouRowView(
                        row: row, actions: row.actions(inFlight: inFlightRuns),
                        resolving: resolving.contains(row.id),
                        onAction: { perform($0, on: row) })
                    .mobileThemedRowBackground()
                }
            }
        }
    }

    @ViewBuilder
    private var runningSection: some View {
        if !inFlightRuns.isEmpty || queueState.error != nil {
            Section(inFlightRuns.isEmpty ? "Running" : "Running (\(inFlightRuns.count))") {
                if let queueError = queueState.error {
                    HStack(spacing: 8) {
                        Label(queueError, systemImage: "exclamationmark.triangle.fill")
                            .font(.caption)
                            .foregroundStyle(.red)
                        Spacer()
                        Button(MobileReadFailure.retryLabel) {
                            Task { await guardedLoad.trigger() }
                        }
                        .font(.caption)
                        .buttonStyle(.bordered)
                        .accessibilityIdentifier("status.queue.retry")
                    }
                    .accessibilityIdentifier("status.queue.error")
                    .mobileThemedRowBackground()
                }
                ForEach(inFlightRuns) { run in
                    RunRow(run: run) { killTarget = run }
                        .mobileThemedRowBackground()
                }
            }
        }
    }

    private func pollLoop() async {
        await guardedLoad.trigger()
        while !Task.isCancelled {
            let ms = max(data?.refreshMs ?? 5000, 3000)
            try? await Task.sleep(for: .milliseconds(ms))
            if Task.isCancelled { return }
            await guardedLoad.trigger()
        }
    }

    private func retry() async {
        await reach.refresh(api)
        await guardedLoad.trigger()
    }

    /// Routes one inline Needs you action to the existing endpoint. Approve is
    /// the single tap: tool approval allow, or plan approve.
    private func perform(_ action: NeedsYouAction, on row: NeedsYouRow) {
        switch (action, row.source) {
        case (.approve, .approval): decideApproval(row, "allow")
        case (.deny, .approval): decideApproval(row, "deny")
        case (.approve, .inbox): decidePlan(row, "approve")
        case (.deny, .inbox): decidePlan(row, "deny")
        case (.stop, _): if let run = row.stoppableRun(in: inFlightRuns) { killRun(run) }
        case (.open, _): openOnMac(row.projectName)
        case (.ack, _): ack(row)
        case (.snooze, .project(let project)): snooze(project)
        default: break
        }
    }

    private func openOnMac(_ project: String) {
        actionMessage = nil
        Task {
            do {
                try await api.dispatch(action: "open", project: project)
                MobileHaptics.notify(.success)
                actionMessage = "Opening \(project) on the Mac."
                actionMessageIsError = false
            } catch {
                actionMessage = MobileReadFailure.reason(for: error)
                actionMessageIsError = true
            }
        }
    }

    private func ack(_ row: NeedsYouRow) {
        guard case .project(let project) = row.source, !resolving.contains(row.id) else { return }
        resolving.insert(row.id)
        actionMessage = nil
        Task {
            defer { resolving.remove(row.id) }
            do {
                try await api.dispatch(action: "ack", project: project.name)
                MobileHaptics.notify(.success)
                actionMessage = "Acknowledged \(project.name)."
                actionMessageIsError = false
                await guardedLoad.trigger()
            } catch {
                actionMessage = MobileReadFailure.reason(for: error)
                actionMessageIsError = true
            }
        }
    }

    private func snooze(_ project: Project) {
        actionMessage = nil
        Task {
            do {
                try await api.dispatch(action: "snooze", project: project.name)
                MobileHaptics.notify(.success)
                actionMessage = "Snoozed \(project.name) for 24h."
                actionMessageIsError = false
                await guardedLoad.trigger()
            } catch {
                actionMessage = MobileReadFailure.reason(for: error)
                actionMessageIsError = true
            }
        }
    }

    private func decideApproval(_ row: NeedsYouRow, _ decision: String) {
        guard case .approval(let approval) = row.source, !resolving.contains(row.id) else { return }
        resolving.insert(row.id)
        actionMessage = nil
        Task {
            defer { resolving.remove(row.id) }
            do {
                let accepted = try await api.approvalDecision(
                    id: approval.id, decision: decision, scope: "", runID: approval.runID)
                if api.demo { resolvedDemo.insert(row.id) } else { reviews.removeApproval(id: approval.id) }
                MobileHaptics.notify(accepted == "deny" ? .warning : .success)
                actionMessage = accepted == "deny" ? "Denied from this phone." : "Allowed from this phone."
                actionMessageIsError = false
            } catch {
                actionMessage = MobileReadFailure.reason(for: error)
                actionMessageIsError = true
            }
        }
    }

    private func decidePlan(_ row: NeedsYouRow, _ decision: String) {
        guard case .inbox(let item) = row.source, item.kind == "plan", !resolving.contains(row.id) else { return }
        resolving.insert(row.id)
        actionMessage = nil
        Task {
            defer { resolving.remove(row.id) }
            do {
                try await api.inboxDecision(ref: item.ref, decision: decision)
                if api.demo { resolvedDemo.insert(row.id) } else { reviews.removeInboxItem(id: item.id) }
                MobileHaptics.notify(decision == "deny" ? .warning : .success)
                actionMessage = decision == "deny" ? "Plan denied." : "Plan approved."
                actionMessageIsError = false
            } catch {
                actionMessage = MobileReadFailure.reason(for: error)
                actionMessageIsError = true
            }
        }
    }

    private func killRun(_ run: WebRun) {
        actionMessage = nil
        Task {
            do {
                try await api.dispatch(action: "kill", flags: ["run": run.id])
                MobileHaptics.notify(.warning)
                actionMessage = "Kill sent for \(run.project)."
                actionMessageIsError = false
                await guardedLoad.trigger()
            } catch {
                actionMessage = MobileReadFailure.reason(for: error)
                actionMessageIsError = true
            }
        }
    }

    private func filtered(_ projects: [Project]) -> [Project] {
        guard !searchText.trimmingCharacters(in: .whitespaces).isEmpty else { return projects }
        return projects.filter { $0.name.localizedCaseInsensitiveContains(searchText) }
    }

    @ViewBuilder
    private func bucket(_ title: String, _ projects: [Project], tint: Color, showSuggest: Bool,
                        collapsible: Bool = false) -> some View {
        let shown = filtered(projects)
        // A search in progress always force-expands a collapsed section --
        // otherwise a match living in Idle would be invisible by default.
        let expanded = !collapsible || idleExpanded || !searchText.isEmpty
        if !shown.isEmpty {
            Section {
                if expanded {
                    ForEach(shown) { p in
                        NavigationLink(value: p) {
                            ProjectRow(project: p, tint: tint, showSuggest: showSuggest)
                        }
                        .accessibilityIdentifier("status.project.\(p.name)")
                        .mobileThemedRowBackground()
                    }
                }
            } header: {
                if collapsible {
                    Button {
                        withAnimation { idleExpanded.toggle() }
                    } label: {
                        HStack {
                            Text("\(title) (\(shown.count))").foregroundStyle(tint)
                            Spacer()
                            Image(systemName: expanded ? "chevron.down" : "chevron.right")
                        }
                    }
                    .buttonStyle(.plain)
                    .accessibilityIdentifier("status.section.\(title).toggle")
                    .accessibilityAddTraits(.isButton)
                } else {
                    Text("\(title) (\(shown.count))").foregroundStyle(tint)
                }
            }
        }
    }

    private func load() async {
        if data == nil { loading = true }
        async let queueResult: Result<QueueResponse, Error> = {
            do {
                return .success(try await api.queue())
            } catch {
                return .failure(error)
            }
        }()
        do {
            let fresh = try await api.status()
            // Change-detected on the BUCKETS: ts changes every fetch, so a
            // whole-payload compare would re-render every poll for nothing.
            if fresh.attention != data?.attention || fresh.active != data?.active
                || fresh.idle != data?.idle {
                data = fresh
            }
            error = nil
            dataStale = nil
            lastChecked = Date()
        } catch {
            // Keep the last good data on a failed poll, and say so (audit item 4).
            let outcome = MobileRefresh.apply(current: data, result: Result<StatusResponse, Error>.failure(error))
            if let reason = outcome.blockingReason { self.error = reason }
            dataStale = outcome.staleReason
        }
        queueState.apply(await queueResult)
        loading = false
    }
}

struct ProjectRow: View {
    let project: Project
    let tint: Color
    let showSuggest: Bool
    @Environment(\.mobileTheme) private var mobileTheme

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            HStack(spacing: 8) {
                Circle().fill(tint).frame(width: 8, height: 8)
                Text(project.name).font(.body).fontWeight(.medium)
            }
            Text(project.summary).font(.caption).foregroundStyle(.secondary).lineLimit(2)
            if showSuggest, let s = project.suggest, !s.isEmpty {
                Text(MobileInlineCode.attributed(s)).font(.caption2).foregroundStyle(StatusPalette.warn(theme: mobileTheme)).italic().lineLimit(2)
            }
        }
        .padding(.vertical, 2)
    }
}

// SettingsView owns the phone shell's chat display, palette, native fallback
// appearance, accent, and accessible semantic status colors. Editor, terminal,
// and syntax tokens remain desktop-only.
struct SettingsView: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.mobileGestureShortcuts) private var gestureShortcuts
    @EnvironmentObject private var api: CommandemAPI
    // @AppStorage writes UserDefaults.standard under the same key StatusPalette
    // reads, so flipping this drives the palette on the next view refresh.
    @AppStorage(StatusPalette.colorBlindKey) private var colorBlindSafe = false
    @AppStorage(MobileAppearance.key) private var appearance = MobileAppearance.system.rawValue
    @AppStorage(MobileAccent.key) private var accent = MobileAccent.blue.rawValue
    @AppStorage(MobileThemeSelection.key) private var fullPalette = ""
    @AppStorage(MobileChatDisplay.showActivityKey) private var showChatActivity = true
    @ObservedObject private var ownerUnlock = MobileOwnerUnlock.shared
    @State private var ownerCheckKind = MobileSecurityPrefs.CheckKind.passcode
    @State private var ownerCheckNotice: String?
    @State private var showAddMac = false
    @State private var showRemoval = false
    @State private var pendingRemoval: MacConnectionProfile?
    @State private var connectionError: String?

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    ForEach(api.profiles) { profile in
                        Button {
                            connectionError = api.switchProfile(profile.id)
                                ? nil
                                : "The saved credential for \(profile.name) is missing. Pair it again."
                        } label: {
                            HStack(spacing: 10) {
                                Image(systemName: profile.id == api.activeProfileID
                                      ? "checkmark.circle.fill" : "desktopcomputer")
                                    .foregroundStyle(profile.id == api.activeProfileID
                                                     ? Color.accentColor : Color.secondary)
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(profile.name).foregroundStyle(.primary)
                                    Text(profile.baseURL)
                                        .font(.caption).foregroundStyle(.secondary).lineLimit(1)
                                    Text("Used \(profile.lastUsedAt, style: .relative)")
                                        .font(.caption2).foregroundStyle(.tertiary)
                                }
                                Spacer()
                                profileReachability(profile.id)
                            }
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityIdentifier("settings.mac.\(profile.id)")
                        .swipeActions {
                            Button("Remove", systemImage: "trash", role: .destructive) {
                                pendingRemoval = profile
                                showRemoval = true
                            }
                        }
                    }

                    Button("Add another Mac", systemImage: "plus") { showAddMac = true }
                        .accessibilityIdentifier("settings.mac.add")

                    if let connectionError {
                        Label(connectionError, systemImage: "exclamationmark.triangle.fill")
                            .font(.caption).foregroundStyle(.red)
                    }
                } header: {
                    Text("Connected Macs")
                } footer: {
                    Text("Each Mac keeps a separate Keychain credential. Switching never reuses another Mac's token.")
                }
                .mobileThemedRowBackground()

                Section("Theme & appearance") {
                    Picker("Palette", selection: $fullPalette) {
                        Text("Phone presets").tag("")
                        if !api.themeCatalog.active.isEmpty {
                            Text("Follow Mac selection").tag(MobileThemeSelection.followMac)
                        }
                        if api.themeCatalog.themes.contains(where: \.isIncluded) {
                            Section("Included") {
                                ForEach(api.themeCatalog.themes.filter(\.isIncluded)) { theme in
                                    themeLabel(theme).tag(theme.id)
                                }
                            }
                        }
                        if api.themeCatalog.themes.contains(where: { !$0.isIncluded }) {
                            Section("Imported from editors") {
                                ForEach(api.themeCatalog.themes.filter { !$0.isIncluded }) { theme in
                                    themeLabel(theme).tag(theme.id)
                                }
                            }
                        }
                    }
                    .pickerStyle(.navigationLink)

                    Picker("Appearance", selection: $appearance) {
                        ForEach(MobileAppearance.allCases) { choice in
                            Text(choice.label).tag(choice.rawValue)
                        }
                    }
                    .pickerStyle(.segmented)
                    .disabled(!fullPalette.isEmpty)

                    Picker("Accent", selection: $accent) {
                        ForEach(MobileAccent.allCases) { choice in
                            Text(choice.label).tag(choice.rawValue)
                        }
                    }
                    .disabled(!fullPalette.isEmpty)

                    if let reason = api.themeLoadError {
                        Label("Using the last downloaded themes. \(reason)", systemImage: "wifi.slash")
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    } else if api.themeCatalog.themes.isEmpty {
                        ProgressView("Loading palettes…")
                    }
                }
                .mobileThemedRowBackground()
                Section {
                    Toggle("Show thinking and tools", isOn: $showChatActivity)
                } header: {
                    Text("Chat")
                } footer: {
                    Text("Show provider-exposed thinking summaries and tool activity, collapsed by default. Private model reasoning is never requested or inferred.")
                }
                .mobileThemedRowBackground()
                Section {
                    // The binding reads the gate's own state, so a refused
                    // turn-off leaves the switch on.
                    Toggle(MobileSecurityPrefs.toggleTitle(ownerCheckKind), isOn: Binding(
                        get: { ownerUnlock.required },
                        set: { on in
                            ownerCheckNotice = nil
                            Task {
                                if await ownerUnlock.setRequired(on) == .failed {
                                    ownerCheckNotice = MobileOwnerUnlock.turnOffFailedNotice
                                }
                            }
                        }))
                        .accessibilityIdentifier("settings.security.owner-check")
                    if ownerUnlock.showsUnlocked {
                        HStack {
                            Label(MobileOwnerUnlock.unlockedLabel, systemImage: "lock.open.fill")
                                .foregroundStyle(.secondary)
                            Spacer()
                            Button(MobileOwnerUnlock.lockNowLabel) { ownerUnlock.lockNow() }
                                .accessibilityIdentifier("settings.security.lock-now")
                        }
                        .font(.callout)
                    }
                    if let ownerCheckNotice {
                        Text(ownerCheckNotice).font(.caption).foregroundStyle(.red)
                    }
                } header: {
                    Text("Security")
                } footer: {
                    Text(MobileSecurityPrefs.toggleFooter)
                }
                .mobileThemedRowBackground()
                .task { ownerCheckKind = MobileSecurityPrefs.deviceCheckKind() }
                #if DEBUG
                // Mission 661 (the mobile gesture shortcut pad) is still
                // unfinished and its entry bar is release-gated (see
                // CommandemApp.swift); this control would otherwise be an
                // orphaned toggle for a feature with no reachable entry point.
                Section {
                    Toggle("Draw in Shortcuts", isOn: gestureShortcuts.drawEnabled)
                        .accessibilityIdentifier("settings.shortcuts.draw")
                } header: {
                    Text("Input")
                } footer: {
                    Text("Draw starts off. When enabled, use direct touch inside the Shortcuts pad. Ordinary shortcut buttons work with Draw off.")
                }
                .mobileThemedRowBackground()
                #endif
                Section {
                    Toggle("Color-blind-safe colors", isOn: $colorBlindSafe)
                } header: {
                    Text("Accessibility")
                } footer: {
                    Text("Swap the green/red status colors for the Okabe-Ito blue/vermilion set, which stays distinguishable across color-vision types.")
                }
                .mobileThemedRowBackground()
                Section {
                    NavigationLink {
                        MobileRecoveryInboxView()
                    } label: {
                        Label("Recovery inbox", systemImage: "arrow.triangle.2.circlepath")
                    }
                    .accessibilityIdentifier("diagnostics.recovery-inbox")
                    NavigationLink {
                        DiagnosticsPlanningSyncView()
                    } label: {
                        Label("Planning Sync", systemImage: "point.3.connected.trianglepath.dotted")
                    }
                    .accessibilityIdentifier("diagnostics.planning-sync")
                    NavigationLink {
                        DiagnosticsDestinationsPickerView()
                    } label: {
                        Label("Saved destinations", systemImage: "tray.full")
                    }
                    .accessibilityIdentifier("diagnostics.destinations")
                } header: {
                    Text("Diagnostics")
                } footer: {
                    Text("Read-only evidence screens: saved sync state, retained retries/conflicts, and saved collaboration destinations. None of these configure, authorize, or retry anything.")
                }
                .mobileThemedRowBackground()
            }
            .mobileThemedScrollableBackground()
            .navigationTitle("Settings")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done") { dismiss() }
                }
            }
            .task {
                await api.refreshAllProfileReachability()
                await api.refreshThemes()
            }
            .sheet(isPresented: $showAddMac) {
                SetupView(addingProfile: true) { showAddMac = false }
                    .environmentObject(api)
            }
            .confirmationDialog(
                "Remove \(pendingRemoval?.name ?? "this Mac")?",
                isPresented: $showRemoval,
                presenting: pendingRemoval
            ) { profile in
                if api.profileReachability[profile.id]?.isReachable == true {
                    Button("Revoke on Mac and remove", role: .destructive) {
                        Task {
                            do {
                                try await api.revokeOnMacAndRemoveProfile(profile.id)
                                pendingRemoval = nil
                            } catch {
                                connectionError = MobileReadFailure.reason(for: error)
                            }
                        }
                    }
                }
                Button("Remove only from this device", role: .destructive) {
                    api.removeProfileLocally(profile.id)
                    pendingRemoval = nil
                }
                Button("Cancel", role: .cancel) { pendingRemoval = nil }
            } message: { profile in
                Text("Revoking also invalidates this phone's credential on \(profile.name). Local removal leaves the server credential available for manual revocation.")
            }
        }
        #if DEBUG
        .overlay(alignment: .bottomLeading) {
            if ProcessInfo.processInfo.environment["COMMANDEM_IOS_SHORTCUTS_PREFERENCE_WITNESS"] == "1"
                || ProcessInfo.processInfo.environment["COMMANDEM_IOS_SHORTCUTS_UI_TEST"] == "1" {
                MobileNativeSwitchGeometryWitness(accessibilityIdentifier: "settings.shortcuts.native-switches")
                    .frame(width: 2, height: 2).allowsHitTesting(false)
            }
        }
        #endif
    }

    @ViewBuilder
    private func profileReachability(_ id: String) -> some View {
        switch api.profileReachability[id] {
        case .reachable:
            Image(systemName: "checkmark.circle.fill").foregroundStyle(.green)
                .accessibilityLabel("Reachable")
        case .unreachable:
            Image(systemName: "moon.zzz.fill").foregroundStyle(.orange)
                .accessibilityLabel("Unreachable")
        case .badToken:
            Image(systemName: "key.slash.fill").foregroundStyle(.red)
                .accessibilityLabel("Credential rejected")
        case .error:
            Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(.red)
                .accessibilityLabel("Connection error")
        case .checking:
            ProgressView().controlSize(.small).accessibilityLabel("Checking")
        case .unknown, .none:
            Image(systemName: "circle.dotted").foregroundStyle(.secondary)
                .accessibilityLabel("Not checked")
        }
    }

    private func themeLabel(_ theme: MobileTheme) -> some View {
        HStack {
            Circle().fill(Color(hex: theme.accent)).frame(width: 9, height: 9)
            Text(theme.name)
            Spacer()
            Text(theme.appearance.capitalized).foregroundStyle(.secondary)
        }
    }
}

#if DEBUG
// Passive point samples only. Accessibility reads return the stored JSON;
// neither reading nor sampling invokes a control action or preference binding.
@MainActor
struct MobileNativeSwitchGeometryWitness: UIViewRepresentable {
    let accessibilityIdentifier: String

    func makeCoordinator() -> Coordinator { Coordinator() }
    func makeUIView(context: Context) -> UILabel {
        let label = UILabel()
        label.isUserInteractionEnabled = false
        label.isAccessibilityElement = true
        label.accessibilityIdentifier = accessibilityIdentifier
        label.accessibilityLabel = "Native switch geometry"
        context.coordinator.start(label)
        return label
    }
    func updateUIView(_ label: UILabel, context: Context) {}
    static func dismantleUIView(_ label: UILabel, coordinator: Coordinator) { coordinator.stop() }

    @MainActor
    final class Coordinator {
        private weak var label: UILabel?
        private var timer: Timer?
        private let started = ProcessInfo.processInfo.systemUptime
        private var scans = 0
        private var attached = false

        func start(_ label: UILabel) {
            self.label = label
            publish("detached")
            let timer = Timer(timeInterval: 0.2, repeats: true) { [weak self] timer in
                MainActor.assumeIsolated {
                    guard let self else { timer.invalidate(); return }
                    self.sample()
                }
            }
            self.timer = timer
            RunLoop.main.add(timer, forMode: .common)
        }
        func stop() { timer?.invalidate(); timer = nil }
        private func finite(_ rect: CGRect) -> Bool {
            rect.origin.x.isFinite && rect.origin.y.isFinite
                && rect.width.isFinite && rect.height.isFinite
        }
        private func fields(_ rect: CGRect) -> [String: Double] {
            ["x": Double(rect.minX), "y": Double(rect.minY),
             "width": Double(rect.width), "height": Double(rect.height)]
        }
        private func publish(_ status: String, views: Int = 0,
                             window: CGRect? = nil, switches: [[String: Any]] = []) {
            let uptime = ProcessInfo.processInfo.systemUptime
            let object: [String: Any] = [
                "schema": 1, "status": status, "uptime": uptime,
                "scans": scans, "views": views, "coordinate_space": "window",
                "count": status == "observed" ? switches.count as Any : NSNull(),
                "window_frame": window.map { fields($0) as Any } ?? NSNull(), "switches": switches,
            ]
            if let data = try? JSONSerialization.data(withJSONObject: object, options: [.sortedKeys]),
               let value = String(data: data, encoding: .utf8) {
                if status == "observed" && ProcessInfo.processInfo.systemUptime - started >= 30 {
                    publish("deadline"); stop(); return
                }
                label?.accessibilityValue = value
            } else {
                label?.accessibilityValue = "{\"schema\":1,\"status\":\"serialization-refusal\",\"uptime\":\(uptime),\"scans\":\(scans),\"views\":0,\"coordinate_space\":\"window\",\"count\":null,\"window_frame\":null,\"switches\":[]}"
                stop()
            }
        }
        private func sample() {
            guard label != nil else { stop(); return }
            guard ProcessInfo.processInfo.systemUptime - started < 30 else {
                publish("deadline"); stop(); return
            }
            guard scans < 150 else { publish("scan-budget"); stop(); return }
            guard let window = label?.window else {
                publish("detached"); if attached { stop() }; return
            }
            attached = true
            guard window.windowScene?.interfaceOrientation == .portrait,
                  window.transform.isIdentity, window.bounds.origin == .zero else {
                publish("coordinate-transform-refusal"); stop(); return
            }
            let screenFrame = window.convert(window.bounds, to: window.screen.coordinateSpace)
            guard finite(screenFrame), screenFrame.width > 0, screenFrame.height > 0,
                  abs(screenFrame.width - window.bounds.width) < 0.01,
                  abs(screenFrame.height - window.bounds.height) < 0.01 else {
                publish("coordinate-transform-refusal"); stop(); return
            }
            scans += 1
            var pending: [(UIView, Bool, CGRect)] = [(window, true, window.bounds)]
            var records: [[String: Any]] = []
            var views = 0
            while let (view, ancestorsVisible, ancestorClip) = pending.popLast() {
                views += 1
                guard view === window || view.window === window else {
                    publish("window-ownership-refusal", views: views); stop(); return
                }
                let frame = view.convert(view.bounds, to: window)
                guard finite(frame), view.alpha.isFinite else {
                    publish("nonfinite-frame", views: views); stop(); return
                }
                let intersection = ancestorClip.intersection(frame)
                let branchVisible = ancestorsVisible && !view.isHidden && view.alpha > 0.01
                let visible = branchVisible
                    && !intersection.isNull && intersection.width > 0 && intersection.height > 0
                if let control = view as? UISwitch {
                    records.append(["frame": fields(frame), "isOn": control.isOn, "visible": visible])
                }
                let children = view.subviews
                guard views + pending.count + children.count <= 1_024 else {
                    publish("view-budget", views: views); stop(); return
                }
                let childClip = (view === window || view.clipsToBounds) ? intersection : ancestorClip
                pending.append(contentsOf: children.map { ($0, branchVisible, childClip) })
            }
            guard ProcessInfo.processInfo.systemUptime - started < 30 else {
                publish("deadline", views: views); stop(); return
            }
            publish("observed", views: views, window: screenFrame, switches: records)
        }
    }
}
#endif
