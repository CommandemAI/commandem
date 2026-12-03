import SwiftUI
import UIKit

// The Chat tab: pick a project -> see its provider-qualified sessions -> open
// one to read the transcript and CONTINUE the conversation, with the resumed
// turn streaming live from the Mac. Data never leaves the paired machine.

struct ChatView: View {
    @EnvironmentObject var api: CommandemAPI
    @EnvironmentObject var reach: ReachabilityModel
    @State private var data: StatusResponse?
    @State private var loading = true
    @State private var error: String?
    @State private var searchText = ""
    // Idle is almost always the largest bucket of a ~80-project fleet;
    // collapsed by default so the project list opens on what's actually
    // active, matching the same convention as the Status tab.
    @State private var idleExpanded = false

    private var directTranscriptFixture: Bool {
        #if DEBUG
        ProcessInfo.processInfo.environment["COMMANDEM_IOS_CHAT_TRANSCRIPT"] == "1"
        #else
        false
        #endif
    }

    private var directHistoryFixture: Bool {
        #if DEBUG
        ProcessInfo.processInfo.environment["COMMANDEM_IOS_CHAT_HISTORY"] == "1"
        #else
        false
        #endif
    }

    var body: some View {
        if directHistoryFixture {
            NavigationStack { SessionListView(project: "commandem") }
        } else if directTranscriptFixture {
            NavigationStack {
                ChatSessionView(project: "commandem", sessionID: "a1b2c3d4",
                                title: "Mobile transcript", provider: directFixtureProvider,
                                model: "default", effort: "high")
            }
        } else {
          NavigationStack {
            Group {
                if loading && data == nil {
                    ProgressView("Loading projects…")
                } else if let error {
                    ContentUnavailableView("Couldn't load projects", systemImage: "bubble.left.and.exclamationmark.bubble.right", description: Text(error))
                } else if let data {
                    List {
                        continueSection(data)
                        projectSection("Needs attention", data.visibleAttention)
                        projectSection("Active", data.visibleActive)
                        projectSection("Idle", data.visibleIdle, collapsible: true)
                    }
                    .mobileThemedScrollableBackground()
                    .accessibilityIdentifier("chat.project.list")
                    .searchable(text: $searchText, placement: .navigationBarDrawer(displayMode: .automatic),
                                prompt: "Search projects")
                    .overlay { if noSearchMatches(data) { ContentUnavailableView.search(text: searchText) } }
                    .navigationDestination(for: String.self) { project in
                        SessionListView(project: project)
                    }
                    .navigationDestination(for: ChatContinue.self) { target in
                        ChatLatestView(project: target.project)
                    }
                }
            }
            .loadedMarker("chats.loaded", when: !(loading && data == nil))
            .navigationTitle("Chats")
            .safeAreaInset(edge: .top) {
                ReachabilityBanner(state: reach.state, lastReachable: reach.lastReachable,
                                   onRetry: { Task { await retry() } })
            }
            .task { await load() }
            .refreshable { await load() }
        }
        }
    }

    private func retry() async {
        await reach.refresh(api)
        await load()
    }

    private var directFixtureProvider: String {
        #if DEBUG
        if ProcessInfo.processInfo.environment["COMMANDEM_IOS_STEERING_UI"] == "claude" { return "claude" }
        #endif
        return "codex"
    }

    private func load() async {
        loading = true
        data = nil
        do {
            data = try await api.status()
            error = nil
        } catch {
            self.error = MobileReadFailure.reason(for: error)
        }
        loading = false
    }

    private func matching(_ projects: [Project]) -> [Project] {
        let sorted = projects.sorted { $0.name < $1.name }
        guard !searchText.trimmingCharacters(in: .whitespaces).isEmpty else { return sorted }
        return sorted.filter { $0.name.localizedCaseInsensitiveContains(searchText) }
    }

    private func noSearchMatches(_ d: StatusResponse) -> Bool {
        guard !searchText.trimmingCharacters(in: .whitespaces).isEmpty else { return false }
        return matching(d.visibleAttention).isEmpty && matching(d.visibleActive).isEmpty && matching(d.visibleIdle).isEmpty
    }

    /// The shared layout's two-tap reply: one tap opens the newest
    /// conversation of a project the Mac ranked as needing you or active,
    /// the second is Send. Every other project stays in the lists below.
    @ViewBuilder
    private func continueSection(_ d: StatusResponse) -> some View {
        let shown = MobileChatEntry.continueProjects(attention: d.visibleAttention, active: d.visibleActive)
        if searchText.isEmpty, !shown.isEmpty {
            Section("Continue") {
                ForEach(shown) { p in
                    NavigationLink(value: ChatContinue(project: p.name)) {
                        HStack {
                            VStack(alignment: .leading, spacing: 2) {
                                Text(p.name).font(.body.weight(.medium))
                                Text(p.summary).font(.caption).foregroundStyle(.secondary).lineLimit(1)
                            }
                            Spacer()
                            Image(systemName: "arrowshape.turn.up.left").foregroundStyle(.secondary)
                        }
                    }
                    .accessibilityIdentifier("chat.continue.\(p.name)")
                }
            }
        }
    }

    @ViewBuilder
    private func projectSection(_ title: String, _ projects: [Project], collapsible: Bool = false) -> some View {
        let shown = matching(projects)
        // A search in progress always force-expands a collapsed section, so
        // a match living in Idle is never hidden by the default collapse.
        let expanded = !collapsible || idleExpanded || !searchText.isEmpty
        if !shown.isEmpty {
            Section {
                if expanded {
                    ForEach(shown) { p in
                        NavigationLink(value: p.name) {
                            HStack {
                                Text(p.name).font(.body.weight(.medium))
                                Spacer()
                                Image(systemName: "bubble.left.and.bubble.right").foregroundStyle(.secondary)
                            }
                        }
                        .accessibilityIdentifier("chat.project.\(p.name)")
                    }
                }
            } header: {
                if collapsible {
                    Button {
                        withAnimation { idleExpanded.toggle() }
                    } label: {
                        HStack {
                            Text("\(title) (\(shown.count))")
                            Spacer()
                            Image(systemName: expanded ? "chevron.down" : "chevron.right")
                        }
                    }
                    .buttonStyle(.plain)
                    .accessibilityIdentifier("chat.section.\(title).toggle")
                } else {
                    Text("\(title) (\(shown.count))")
                }
            }
        }
    }
}

struct ChatContinue: Hashable {
    let project: String
}

// Opens a project's newest conversation directly (a new chat when it has
// none), so replying is: tap the project, type, Send.
struct ChatLatestView: View {
    @EnvironmentObject var api: CommandemAPI
    let project: String
    @State private var route: ChatRoute?
    @State private var error: String?

    var body: some View {
        Group {
            if let route {
                ChatSessionView(project: route.project, sessionID: route.sessionID, title: route.title,
                                provider: route.provider, model: route.model, effort: route.effort)
            } else if let error {
                ContentUnavailableView("Couldn't open the chat", systemImage: "exclamationmark.bubble",
                                       description: Text(error))
            } else {
                ProgressView("Opening…").navigationTitle(project)
            }
        }
        .task { await resolve() }
    }

    private func resolve() async {
        guard route == nil else { return }
        if let cached = MobileChatCache.sessions(project: project, provider: "all"), !cached.isEmpty {
            route = MobileChatEntry.route(project: project, sessions: cached, fallbackProvider: "claude")
            return
        }
        do {
            let fresh = try await api.sessions(project: project, provider: "all")
            MobileChatCache.saveSessions(fresh, project: project, provider: "all")
            route = MobileChatEntry.route(project: project, sessions: fresh, fallbackProvider: "claude")
        } catch {
            self.error = MobileReadFailure.reason(for: error)
        }
    }
}

// The sessions for one project, newest first, plus a "New chat" entry.
private struct ChatHistoryFilter: Identifiable {
    let id: String
    let label: String
}

struct SessionListView: View {
    @EnvironmentObject var api: CommandemAPI
    @EnvironmentObject var reach: ReachabilityModel
    let project: String
    @State private var sessions: [ChatSession] = []
    @State private var loading = true
    @State private var error: String?
    @State private var stale: String?
    @State private var providers = ChatProviderOption.fallbacks
    @State private var provider = "all"
    // true while the agent/model list is the built-in fallback (the server
    // call failed or returned nothing); shown as a retry caption.
    @State private var optionsStale = true
    // TestFlight report ("loads too slowly"): true while the list on screen
    // is the ON-DEVICE CACHE and a background fetch is still confirming it.
    // Stale-while-revalidate -- the list paints instantly instead of a blank
    // spinner, with a subtle inline indicator rather than a loading screen.
    @State private var refreshingFromCache = false

    private var historyFilters: [ChatHistoryFilter] {
        [ChatHistoryFilter(id: "all", label: "All agents")]
            + providers.map { ChatHistoryFilter(id: $0.id, label: $0.label) }
    }

    private var creationProviderID: String {
        provider == "all"
            ? (providers.first(where: { $0.isDefault == true })?.id ?? "claude")
            : provider
    }

    private var selectedProvider: ChatProviderOption {
        ChatPickerResolution.provider(in: providers, id: creationProviderID)
    }

    var body: some View {
        List {
            Section {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 8) {
                        ForEach(historyFilters) { filter in
                            Button {
                                provider = filter.id
                            } label: {
                                Text(filter.label)
                                    .font(.caption.weight(provider == filter.id ? .semibold : .regular))
                                    .foregroundStyle(provider == filter.id ? Color.white : Color.primary)
                                    .padding(.horizontal, 12)
                                    .padding(.vertical, 7)
                                    .background {
                                        Capsule().fill(provider == filter.id
                                            ? Color.accentColor
                                            : Color(.secondarySystemFill))
                                    }
                            }
                            .buttonStyle(.plain)
                            .accessibilityAddTraits(provider == filter.id ? .isSelected : [])
                        }
                    }
                    .padding(.vertical, 2)
                }
                .listRowInsets(EdgeInsets(top: 6, leading: 12, bottom: 6, trailing: 12))
                .accessibilityLabel("Chat history agent filter")
            }
            Section {
                NavigationLink(value: ChatRoute(project: project, sessionID: "", title: "New chat",
                                                provider: creationProviderID, model: selectedProvider.initialModel,
                                                effort: selectedProvider.initialEffort)) {
                    HStack(spacing: 12) {
                        Image(systemName: "plus.bubble")
                        VStack(alignment: .leading, spacing: 2) {
                            Text("New chat")
                            Text(newChatContextLabel)
                                .font(.caption)
                                .foregroundStyle(.secondary)
                        }
                    }
                    .accessibilityElement(children: .combine)
                }
            }
            if !sessions.isEmpty {
                Section("Recent") {
                    ForEach(sessions) { s in
                        // A session folded in from a workbench lane (mobile
                        // workbench-clutter fix) must resume against its OWN
                        // project -- the lane's working dir, not the base's --
                        // or /api/session|/api/chat can't find it.
                        NavigationLink(value: ChatRoute(project: s.effectiveProject(fallback: project), sessionID: s.id,
                                                        title: s.title.map(MobilePreviewText.plain) ?? "Session",
                                                        provider: s.provider ?? provider,
                                                        model: "default", effort: "default")) {
                            VStack(alignment: .leading, spacing: 3) {
                                Text(s.listTitle)
                                    .font(.body).lineLimit(1)
                                HStack(spacing: 8) {
                                    Text(providerLabel(s.provider ?? provider))
                                        .font(.caption2.weight(.medium))
                                        .foregroundStyle(.tint)
                                    if let agent = s.workbenchAgent, !agent.isEmpty {
                                        Text(agent)
                                            .font(.caption2.weight(.medium))
                                            .foregroundStyle(.secondary)
                                            .padding(.horizontal, 6).padding(.vertical, 2)
                                            .background(Color.secondary.opacity(0.15), in: Capsule())
                                            .accessibilityLabel("workbench lane \(agent)")
                                    }
                                    Text("\(s.messages) msgs").font(.caption).foregroundStyle(.secondary)
                                    if let d = s.lastActivity {
                                        StalenessLabel(date: d)
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
        .mobileThemedScrollableBackground()
        .overlay {
            if loading && sessions.isEmpty { ProgressView() }
            else if let error { ReadFailureView(reason: error, onRetry: { Task { await load() } }) }
        }
        .navigationTitle(project)
        .navigationBarTitleDisplayMode(.inline)
        .safeAreaInset(edge: .top) {
            VStack(spacing: 6) {
                ReachabilityBanner(state: reach.state, lastReachable: reach.lastReachable,
                                   onRetry: { Task { await retry() } })
                if refreshingFromCache { UpdatingIndicator() }
                if let stale { StaleDataBanner(reason: stale, onRetry: { Task { await load() } }).padding(.horizontal, 12) }
            }
        }
        .navigationDestination(for: ChatRoute.self) { route in
            ChatSessionView(project: route.project, sessionID: route.sessionID, title: route.title,
                            provider: route.provider, model: route.model, effort: route.effort)
        }
        .task(id: provider) {
            if optionsStale { await loadOptions() }
            await load()
        }
        .refreshable { await load() }
    }

    private func retry() async {
        await reach.refresh(api)
        await load()
    }

    private var newChatContextLabel: String {
        let base = provider == "all"
            ? "\(selectedProvider.label) · project default · choose before sending"
            : "\(selectedProvider.label) · selected agent"
        return optionsStale ? base + " · built-in list, pull to refresh" : base
    }

    private func load() async {
        // Stale-while-revalidate: paint the cached list immediately (if this
        // is the first paint -- a pull-to-refresh already has a list on
        // screen and should show the normal `loading` state, not flash
        // cached content over what's already visible).
        if sessions.isEmpty, let cached = MobileChatCache.sessions(project: project, provider: provider), !cached.isEmpty {
            sessions = cached
            loading = false
            refreshingFromCache = true
        }
        do {
            let fresh = try await api.sessions(project: project, provider: provider)
            sessions = fresh
            MobileChatCache.saveSessions(fresh, project: project, provider: provider)
            error = nil
            stale = nil
        } catch {
            // A failed refresh keeps the rows on screen (cached or earlier) and says why; the blocking
            // error is only for an empty list (audit item 4).
            let outcome = MobileRefresh.applyList(current: sessions, result: .failure(error))
            if let reason = outcome.blockingReason { self.error = reason }
            stale = outcome.staleReason
        }
        loading = false
        refreshingFromCache = false
    }

    private func loadOptions() async {
        let result: Result<[ChatProviderOption], Error>
        do { result = .success(try await api.chatOptions(project: project)) } catch { result = .failure(error) }
        let catalog = ChatPickerResolution.catalog(from: result)
        if !catalog.isFallback { providers = catalog.providers }
        optionsStale = catalog.isFallback
    }

    private func providerLabel(_ id: String) -> String {
        providers.first(where: { $0.id == id })?.label ?? id.capitalized
    }
}

// One conversation: the transcript, plus a composer that resumes the session
// and streams the reply. The resumed session id updates as the Mac assigns one,
// so the next turn continues the same thread.
struct ChatSessionView: View {
    @EnvironmentObject var api: CommandemAPI
    @EnvironmentObject var reach: ReachabilityModel
    @Environment(\.mobileTheme) private var mobileTheme
    @Environment(\.scenePhase) private var scenePhase
    let project: String
    @State var sessionID: String
    let title: String
    @State var provider: String
    @State var model: String
    @State var effort: String

    @State private var messages: [ChatMessage] = []
    @State private var draft = ""
    @State private var streaming = false
    @State private var streamText = ""       // the assistant turn accumulating live
    @State private var streamTurn = MobileTurnAccumulator(provider: "claude")
    @State private var loadError: String?
    @State private var loadingTranscript = false
    @State private var sendError: String?
    @State private var streamTask: Task<Void, Never>?
    @State private var streamID: UUID?
    @State private var transcriptRevision: String?
    @State private var steering = MobileChatSteering(provider: "claude")
    @State private var activeTurnKey: String?
    @State private var correctionTask: Task<Void, Never>?
    // Mobile STEERING: a tool wants approval mid-turn. The turn is paused
    // server-side until we POST a decision; this drives the Allow/Deny sheet.
    @State private var pendingApproval: PendingApproval?
    @State private var providers = ChatProviderOption.fallbacks
    // The chat's Access mode (MobileAccessMode). Saved per chat once the
    // session has an id; a new chat starts in Ask.
    @State private var accessMode = MobileAccessMode.ask
    @State private var accessNotice: String?
    @ObservedObject private var ownerUnlock = MobileOwnerUnlock.shared
    // true whenever `providers` is the static fallback list because the
    // live /api/chat/options call either failed or came back genuinely
    // empty -- distinct from "providers == fallbacks because that's just
    // what the server reported" (TestFlight: "the list of models doesn't
    // update and isn't accurate"). Drives a visible staleness label +
    // retry instead of letting a stale picker masquerade as a live one.
    @State private var optionsStale = false
    // A notice shown once per session switch: the Mac silently starts a NEW
    // session when `--resume` targets one it already holds open (claude
    // can't resume a session another process is live-holding), so the phone
    // would otherwise just show a different session id with no explanation.
    @State private var continuedInNewSession = false
    // TestFlight report ("loads too slowly"): true while the transcript on
    // screen is the ON-DEVICE CACHE and the real fetch hasn't landed yet.
    @State private var usingCachedTranscript = false
    // Older-page pagination (the /api/session has_more/next_before fields
    // this build already decodes but had never wired to a gesture -- see
    // ChatSessionSnapshot's doc comment). before is a 0-based index into the
    // oldest-first message list; nil once the server reports no more history.
    @State private var hasOlderMessages = false
    @State private var olderMessagesCursor: Int?
    @State private var loadingOlderMessages = false
    @State private var suppressNextAutoScroll = false
    // How many entries at the FRONT of `messages` came from an explicit
    // "Load earlier messages" tap rather than the live newest-page window.
    // refreshTranscriptSilently's periodic poll only ever re-fetches the
    // newest page (no `before`), so without this split it would silently
    // overwrite the older pages the user just loaded on its next 2s tick --
    // this preserves them by only replacing messages[olderHeadCount...].
    @State private var olderHeadCount = 0

    // Reachability.allowsDispatch is false when the Mac's `commandem web` is
    // running status-only (no --allow-dispatch): /api/chat would 403. Disable
    // the composer up front instead of letting every send fail silently.
    private var dispatchDisabled: Bool {
        if case let .reachable(allowDispatch, _) = reach.state { return !allowDispatch }
        return false
    }

    struct PendingApproval: Identifiable {
        let id = UUID()
        let confirmID: String
        let key: String        // the turn's idempotency key = the decision channel
        let tool: String
        let input: String
        let pattern: String
    }

    var body: some View {
        VStack(spacing: 0) {
            ScrollViewReader { proxy in
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 12) {
                        if hasOlderMessages {
                            Button {
                                Task { await loadOlderMessages() }
                            } label: {
                                if loadingOlderMessages {
                                    ProgressView().frame(maxWidth: .infinity)
                                } else {
                                    Text("Load earlier messages").frame(maxWidth: .infinity)
                                }
                            }
                            .buttonStyle(.bordered)
                            .disabled(loadingOlderMessages)
                            .accessibilityIdentifier("chat.loadOlder")
                        }
                        ForEach(messages) { m in
                            MessageBubble(message: m, fallbackProvider: provider,
                                          deliveryLabel: steering.states[m.id]?.label)
                        }
                        if streaming {
                            MessageBubble(
                                message: ChatMessage(
                                    role: "assistant",
                                    text: streamText.isEmpty ? "Waiting for \(selectedProvider.label)…" : streamText,
                                    ts: nil, provider: streamTurn.provider,
                                    details: streamTurn.details, usage: streamTurn.usage,
                                    earlierSteps: streamTurn.earlierSteps),
                                fallbackProvider: provider)
                                .id("streaming")
                        }
                    }
                    .padding()
                }
                .accessibilityIdentifier("chat.transcript")
                .onChange(of: messages.count) { _, _ in
                    // Prepending an older page (loadOlderMessages) also
                    // changes this count; it must NOT yank the reader down
                    // to the newest message -- the whole point of "load
                    // earlier messages" is reading further up.
                    if suppressNextAutoScroll { suppressNextAutoScroll = false; return }
                    scrollToEnd(proxy)
                }
                .onChange(of: streamText) { _, _ in scrollToEnd(proxy) }
            }
            // The initial transcript fetch can legitimately take a few
            // seconds on a slow link even with the server-side cache (a
            // large or just-changed session still pays a real parse once);
            // show a loading state instead of a silently blank transcript
            // (the mobile-chat-timeout fix, 2026-10-13).
            .overlay {
                if loadingTranscript && messages.isEmpty {
                    ProgressView("Loading conversation…")
                }
            }
            if let sendError {
                Text(sendError).font(.caption).foregroundStyle(.red).padding(.horizontal)
            }
            if continuedInNewSession {
                Label("Continued in a new conversation because this one is open on the Mac.",
                      systemImage: "arrow.triangle.branch")
                    .font(.caption).foregroundStyle(.secondary).padding(.horizontal)
                    .accessibilityIdentifier("chat.continued-new-session")
            }
            if dispatchDisabled {
                Label("This Mac is status-only (dispatch is off). Turn on --allow-dispatch there to chat from this phone.",
                      systemImage: "exclamationmark.triangle.fill")
                    .font(.caption).foregroundStyle(.orange).padding(.horizontal)
                    .accessibilityIdentifier("chat.dispatch-disabled")
            }
            providerControls
            composer
        }
        .navigationTitle(title)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if !sessionID.isEmpty {
                ToolbarItem(placement: .topBarTrailing) {
                    // TestFlight report: this badge wrapped its label into
                    // "L / iv" under a long navigation title (the title
                    // truncates and takes the squeeze; the toolbar item next
                    // to it still has to fit SOMETHING, and without a fixed
                    // intrinsic size SwiftUI wraps the Text instead).
                    // lineLimit(1) + fixedSize forces this badge to its own
                    // ideal single-line width regardless of available space,
                    // at any Dynamic Type size.
                    HStack(spacing: 4) {
                        Image(systemName: "dot.radiowaves.left.and.right")
                        Text("Live").lineLimit(1)
                    }
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(StatusPalette.good(theme: mobileTheme))
                        .padding(.horizontal, 8).padding(.vertical, 4)
                        .background(StatusPalette.good(theme: mobileTheme).opacity(0.15), in: Capsule())
                        .fixedSize()
                        .accessibilityElement(children: .combine)
                        .accessibilityLabel("Transcript refreshes live")
                }
            }
        }
        .safeAreaInset(edge: .top) {
            VStack(spacing: 8) {
                ReachabilityBanner(state: reach.state, lastReachable: reach.lastReachable,
                                   onRetry: { Task { await retryTranscript() } })
                if usingCachedTranscript { UpdatingIndicator() }
                if let loadError {
                    InlineErrorBanner(
                        title: "Couldn't load this transcript",
                        message: loadError,
                        onRetry: { Task { await retryTranscript() } })
                }
            }
        }
        .task {
            accessMode = MobileAccessModeStore().mode(project: project, agent: provider, sessionID: sessionID)
            await refreshOptions()
            normalizeSelections()
            await loadTranscript()
            #if DEBUG
            // UI-only fixture: no process/network/provider. The demo POST
            // refuses, so this proves compose/status/Stop bindings, not uptake.
            if api.demo, let fixture = ProcessInfo.processInfo.environment["COMMANDEM_IOS_STEERING_UI"],
               ["codex", "claude", "legacy"].contains(fixture) {
                streaming = true
                streamID = UUID()
                activeTurnKey = "ui-only-fixture"
                steering.provider = provider
                steering.consume(ChatEvent(event: "hello", text: nil, sessionId: nil, message: nil,
                                           capabilities: fixture == "legacy" ? [] : ["mobile_steer"]))
            }
            #endif
        }
        .task(id: "\(scenePhase)-\(sessionID)") {
            guard scenePhase == .active, !sessionID.isEmpty else { return }
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(2))
                guard !Task.isCancelled, !streaming, pendingApproval == nil else { continue }
                await refreshTranscriptSilently()
            }
        }
        .onDisappear { stopStreaming(preservePartial: false) }
        .sheet(item: $pendingApproval) { a in
            ApprovalSheet(approval: a,
                          onAllow: { scope in decide(a, "allow", scope: scope) },
                          onDeny: { decide(a, "deny") })
                .presentationDetents([.medium, .large])
        }
    }

    // decide answers the pending tool-approval and resumes the paused turn.
    // A remembered scope passes the owner check first (MobileApprovalScopeGate);
    // when that check fails nothing is sent and the sheet stays open.
    private func decide(_ a: PendingApproval, _ decision: String, scope: String = "") {
        Task {
            let gate = await MobileApprovalScopeGate.resolve(decision: decision, scope: scope, unlock: ownerUnlock)
            guard case .send(let scope) = gate else {
                sendError = MobileApprovalScopeGate.blockedNotice
                return
            }
            pendingApproval = nil
            do {
                try await api.chatDecision(key: a.key, confirmID: a.confirmID,
                                           decision: decision, scope: scope,
                                           pattern: scope.isEmpty ? "" : a.pattern,
                                           sessionID: sessionID)
            }
            catch { sendError = "approval failed: \(MobileReadFailure.reason(for: error))" }
        }
    }

    private var composer: some View {
        HStack(spacing: 8) {
            TextField(streaming ? "Correction…" : (dispatchDisabled ? "Chat is off (status-only Mac)…" : "Message…"),
                      text: $draft, axis: .vertical)
                .textFieldStyle(.roundedBorder)
                .lineLimit(1...5)
                .disabled((streaming && !steering.available) || correctionTask != nil || dispatchDisabled)
                .accessibilityIdentifier("chat.composer")
            Button {
                if streaming { startCorrection() }
                else { startSend() }
            } label: {
                Image(systemName: "arrow.up.circle.fill")
                    .font(.title)
            }
            .disabled(draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                      || (streaming && (!steering.available || !MobileChatSteering.eligible(draft)))
                      || correctionTask != nil || dispatchDisabled)
            .accessibilityLabel(streaming ? "Send correction" : "Send message")
            .accessibilityIdentifier("chat.send")
            if streaming {
                Button { stopStreaming(preservePartial: true) } label: {
                    Image(systemName: "stop.circle.fill").font(.title)
                }
                .accessibilityLabel("Stop response")
                .accessibilityIdentifier("chat.stop")
            }
        }
        .padding(10)
        .background(mobileTheme.map { Color(hex: $0.surfaces.elevated) } ?? Color(.secondarySystemBackground))
    }

    private var selectedProvider: ChatProviderOption {
        ChatPickerResolution.provider(in: providers, id: provider)
    }

    // sessionModel/sessionEffort (ChatModels.swift) now surface a session's
    // REAL model/effort even when this build's known catalog (live or the
    // static ChatProviderOption.fallbacks) doesn't list it -- so the picker
    // must be able to DISPLAY that value too, not just hold it in `model`/
    // `effort` with no matching Picker row (which would render as an
    // unselected-looking control). Inject the current value into its own
    // options list when the catalog doesn't already contain it.
    private var modelOptions: [String] {
        let known = selectedProvider.models
        return known.contains(model) ? known : known + [model]
    }
    private var effortOptionsForCurrentModel: [String] {
        let known = selectedProvider.effortChoices(model: model)
        return known.contains(effort) ? known : known + [effort]
    }

    private var providerControls: some View {
        VStack(alignment: .leading, spacing: 2) {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 8) {
                    Picker("Agent", selection: $provider) {
                        ForEach(ChatPickerResolution.agentOptions(providers: providers, providerID: provider)) { Text($0.label).tag($0.id) }
                    }
                    .disabled(!sessionID.isEmpty || streaming)
                    Picker("Model", selection: $model) {
                        ForEach(modelOptions, id: \.self) { value in
                            Text(selectedProvider.modelLabel(value)).tag(value)
                        }
                    }
                    .disabled(streaming)
                    Picker("Effort", selection: $effort) {
                        ForEach(effortOptionsForCurrentModel, id: \.self) { value in
                            Text(selectedProvider.effortLabel(value)).tag(value)
                        }
                    }
                    .disabled(streaming || effortOptionsForCurrentModel.count == 1)
                    accessMenu
                }
                .pickerStyle(.menu)
                .font(.caption)
            }
            accessCaptions
            if optionsStale {
                Button {
                    Task { await refreshOptions() }
                } label: {
                    Label("Agent list may be outdated. Tap to refresh.", systemImage: "exclamationmark.arrow.triangle.2.circlepath")
                        .font(.caption2.weight(.medium))
                }
                .buttonStyle(.plain)
                .foregroundStyle(.orange)
                .accessibilityIdentifier("chat.options.stale")
            }
        }
        .padding(.horizontal, 10).padding(.top, 8)
        .onChange(of: provider) { _, _ in
            model = selectedProvider.initialModel
            effort = selectedProvider.initialEffort
            // A new chat that changes agent keeps its mode only when the
            // new agent can run it; otherwise it falls back to Ask.
            accessMode = MobileAccessMode.effective(accessMode, agent: provider)
        }
        .onChange(of: sessionID) { _, _ in
            // The server just named (or renamed) this chat: save its mode
            // under the id so reopening the chat restores it.
            MobileAccessModeStore().save(accessMode, project: project, agent: provider, sessionID: sessionID)
        }
        .onChange(of: model) { _, _ in
            if !selectedProvider.effortChoices(model: model).contains(effort) { effort = "default" }
        }
    }

    // The Access menu: the rows the selected agent supports, in the Mac's
    // order and words. A mode the agent cannot run is listed disabled with
    // its reason instead of being hidden.
    private var accessMenu: some View {
        let current = MobileAccessMode.effective(accessMode, agent: provider)
        return Menu {
            ForEach(MobileAccessMode.modes(for: provider), id: \.self) { mode in
                if let reason = MobileAccessMode.unavailableReason(for: mode, agent: provider) {
                    Button {} label: {
                        Text("Plan unavailable")
                        Text(reason)
                    }
                    .disabled(true)
                } else {
                    Button { pickAccessMode(mode) } label: {
                        if mode == current {
                            Label(MobileAccessMode.label(mode, agent: provider), systemImage: "checkmark")
                        } else {
                            Text(MobileAccessMode.label(mode, agent: provider))
                        }
                        if let warning = MobileAccessMode.warning(agent: provider, mode: mode) {
                            Text(warning)
                        } else if let detail = MobileAccessMode.detail(agent: provider, mode: mode) {
                            Text(detail)
                        }
                    }
                }
            }
        } label: {
            Label("Access: \(MobileAccessMode.label(current, agent: provider))",
                  systemImage: current == MobileAccessMode.full ? "exclamationmark.shield.fill" : "wrench.and.screwdriver")
        }
        .disabled(streaming)
        .accessibilityIdentifier("chat.access")
    }

    @ViewBuilder
    private var accessCaptions: some View {
        let current = MobileAccessMode.effective(accessMode, agent: provider)
        if let warning = MobileAccessMode.warning(agent: provider, mode: current) {
            Label(warning, systemImage: "exclamationmark.triangle.fill")
                .font(.caption2)
                .foregroundStyle(current == MobileAccessMode.full ? Color.orange : Color.secondary)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityIdentifier("chat.access.warning")
        }
        if let accessNotice {
            Text(accessNotice).font(.caption2).foregroundStyle(.red)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityIdentifier("chat.access.notice")
        }
        if ownerUnlock.showsUnlocked {
            HStack(spacing: 8) {
                Label(MobileOwnerUnlock.unlockedLabel, systemImage: "lock.open.fill")
                    .foregroundStyle(.secondary)
                Button(MobileOwnerUnlock.lockNowLabel) { ownerUnlock.lockNow() }
                    .accessibilityIdentifier("chat.access.lock-now")
            }
            .font(.caption2)
            .accessibilityIdentifier("chat.access.unlocked")
        }
    }

    // Only `.applied` changes the mode: an unavailable row, a failed check
    // and a canceled check all leave the chat as it was.
    private func pickAccessMode(_ mode: String) {
        accessNotice = nil
        Task {
            switch await MobileAccessModeSwitch.request(to: mode, agent: provider, unlock: ownerUnlock) {
            case .applied(let applied):
                accessMode = applied
                MobileAccessModeStore().save(applied, project: project, agent: provider, sessionID: sessionID)
            case .unavailable(let reason):
                accessNotice = reason
            case .authenticationFailed:
                accessNotice = MobileAccessModeSwitch.failedNotice
            case .authenticationCanceled:
                break
            }
        }
    }

    private func normalizeSelections() {
        if !providers.contains(where: { $0.id == provider }) { provider = "claude" }
        if !selectedProvider.models.contains(model) { model = "default" }
        if !selectedProvider.effortChoices(model: model).contains(effort) { effort = "default" }
    }

    // Fetches the live /api/chat/options catalog, marking `optionsStale`
    // whenever the picker ends up showing the static fallback list instead
    // of a real one -- a failed request AND a genuinely empty response both
    // count (TestFlight: "the list of models doesn't update and isn't
    // accurate" -- a silently stale list reading as live was exactly the
    // complaint). `chatOptions` itself no longer substitutes fallbacks
    // internally for a non-demo empty response, so this is the one place
    // that decides when to fall back AND whether to disclose it.
    private func refreshOptions() async {
        let result: Result<[ChatProviderOption], Error>
        do { result = .success(try await api.chatOptions(project: project)) } catch { result = .failure(error) }
        let catalog = ChatPickerResolution.catalog(from: result)
        if !catalog.isFallback { providers = catalog.providers }
        optionsStale = catalog.isFallback
    }

    private func loadTranscript() async {
        guard !sessionID.isEmpty else { return } // new chat: empty transcript
        // Stale-while-revalidate (TestFlight "loads too slowly" report):
        // paint the last cached transcript immediately instead of a blank
        // "Loading conversation…" spinner, then replace it with the live
        // fetch below. Only on the FIRST paint for this session -- a
        // silent background poll already has real messages on screen.
        if messages.isEmpty, let cached = MobileChatCache.transcript(project: project, provider: provider, id: sessionID) {
            messages = cached.messages
            applySessionSelection(ChatSessionSnapshot(messages: cached.messages, model: cached.model,
                                                       effort: cached.effort, revision: nil, notModified: false))
            usingCachedTranscript = true
        }
        loadingTranscript = messages.isEmpty
        defer { loadingTranscript = false }
        do {
            let snapshot = try await api.sessionSnapshot(project: project, id: sessionID,
                                                         provider: provider)
            let held = messages.filter { steering.states[$0.id] == .unknown || steering.states[$0.id] == .failed }
            messages = snapshot.messages + held
            applySessionSelection(snapshot)
            transcriptRevision = snapshot.revision
            hasOlderMessages = snapshot.hasMore
            olderMessagesCursor = snapshot.nextBefore
            olderHeadCount = 0 // a full (re)load starts back at just the newest page
            loadError = nil
            usingCachedTranscript = false
            MobileChatCache.saveTranscript(messages: snapshot.messages, model: snapshot.model, effort: snapshot.effort,
                                           project: project, provider: provider, id: sessionID)
        } catch {
            // A failed refresh keeps showing cached content (if any) rather
            // than blanking it; only surface the error when there was
            // nothing to fall back to.
            usingCachedTranscript = false
            // The cached transcript stays, and the banner (reason plus Try again) now shows over it too.
            loadError = MobileRefresh.applyList(current: messages, result: .failure(error)).blockingReason
                ?? MobileRefresh.applyList(current: messages, result: .failure(error)).staleReason
        }
    }

    // loadOlderMessages pages BACKWARD using the has_more/next_before cursor
    // GET /api/session already returns (pageWebChatMessages, server-side) --
    // wired to an explicit "Load earlier messages" tap rather than an
    // infinite-scroll trigger, so a slow link never fires it by accident.
    private func loadOlderMessages() async {
        guard !loadingOlderMessages, let before = olderMessagesCursor else { return }
        loadingOlderMessages = true
        defer { loadingOlderMessages = false }
        do {
            let older = try await api.sessionSnapshot(project: project, id: sessionID,
                                                      provider: provider, before: before)
            suppressNextAutoScroll = true
            messages = older.messages + messages
            olderHeadCount += older.messages.count
            hasOlderMessages = older.hasMore
            olderMessagesCursor = older.nextBefore
        } catch {
            // Keep the current page; the button stays visible to retry.
        }
    }

    private func refreshTranscriptSilently() async {
        do {
            let snapshot = try await api.sessionSnapshot(project: project, id: sessionID,
                                                         provider: provider,
                                                         revision: transcriptRevision)
            guard !snapshot.notModified else { return }
            // Unknown/refused local corrections must not vanish on the first
            // history poll. They were never added to an automatic resend queue.
            let held = messages.filter { steering.states[$0.id] == .unknown || steering.states[$0.id] == .failed }
            // This fetch has no `before`, so it only ever returns the newest
            // page -- replace exactly that span (messages[olderHeadCount...]),
            // never the "Load earlier messages" head the user already pulled in.
            let olderHead = Array(messages.prefix(olderHeadCount))
            let refreshed = olderHead + snapshot.messages + held
            if messages != refreshed { messages = refreshed }
            applySessionSelection(snapshot)
            transcriptRevision = snapshot.revision
            hasOlderMessages = snapshot.hasMore
            olderMessagesCursor = snapshot.nextBefore
            MobileChatCache.saveTranscript(messages: snapshot.messages, model: snapshot.model, effort: snapshot.effort,
                                           project: project, provider: provider, id: sessionID)
        } catch {
            // Preserve the last good transcript. Reachability owns the visible
            // offline state; a single foreground poll must not blank the chat.
        }
    }

    private func retryTranscript() async {
        await reach.refresh(api)
        await loadTranscript()
    }

    private func applySessionSelection(_ snapshot: ChatSessionSnapshot) {
        if let resolvedModel = selectedProvider.sessionModel(snapshot.model) {
            model = resolvedModel
        }
        guard let resolvedEffort = selectedProvider.sessionEffort(snapshot.effort, model: model) else { return }
        // Deferred one run-loop turn, deliberately: assigning `effort`
        // synchronously here races providerControls' own
        // `.onChange(of: model)`, which resets `effort` to "default"
        // whenever it isn't in `effortChoices(model:)` for the (just-set)
        // model -- and since sessionModel/sessionEffort now surface a
        // session's REAL, possibly catalog-unknown model/effort (the
        // generalization this fixes), that handler would otherwise fire
        // right after this function returns and immediately clobber the
        // value back to "default". Running after lets the session's real
        // effort win, which is the whole point.
        Task { @MainActor in effort = resolvedEffort }
    }

    private func startSend() {
        guard streamTask == nil else { return }
        let id = UUID()
        streamID = id
        streamTask = Task { await send(id: id) }
    }

    private func startCorrection() {
        guard streaming, steering.available, correctionTask == nil,
              let key = activeTurnKey, let stream = streamID,
              MobileChatSteering.eligible(draft) else { return }
        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        let id = UUID().uuidString
        sendError = nil
        messages.append(ChatMessage(role: "user", text: text, ts: Date(), localID: id))
        draft = ""
        steering.begin(id)
        correctionTask = Task {
            defer { if streamID == stream { correctionTask = nil } }
            do {
                try await api.chatSteer(key: key, id: id, text: text)
                guard streamID == stream else { return }
                steering.submitted(id)
            } catch {
                guard streamID == stream else { return }
                let status: Int?
                if case let APIError.status(code) = error { status = code } else { status = nil }
                // Only known refusal statuses certify no channel submission.
                let refused = status.map { [400, 401, 403, 404, 409, 429].contains($0) } ?? false
                steering.refused(id, uncertain: !refused)
                // A matching stream receipt can outrun a lost POST response.
                // Do not contradict that known delivery with an unknown banner.
                sendError = steering.states[id]?.refusalNotice
            }
        }
    }

    private func finishAssistantTurn() {
        if !streamText.isEmpty || !streamTurn.details.isEmpty || streamTurn.earlierSteps != nil {
            messages.append(ChatMessage(role: "assistant", text: streamText, ts: Date(),
                                        provider: streamTurn.provider,
                                        details: streamTurn.details, usage: streamTurn.usage,
                                        earlierSteps: streamTurn.earlierSteps))
        }
        streamText = ""
        streamTurn = MobileTurnAccumulator(provider: provider)
    }

    private func stopStreaming(preservePartial: Bool) {
        guard streamTask != nil || streaming else { return }
        // Invalidate the id before cancelling. Any already-buffered event from
        // the old request then fails its identity guard and cannot mutate a
        // later turn that starts after cancellation settles.
        streamID = nil
        correctionTask?.cancel()
        correctionTask = nil
        activeTurnKey = nil
        steering.finish()
        streamTask?.cancel()
        streamTask = nil
        pendingApproval = nil
        if preservePartial && (!streamText.isEmpty || !streamTurn.details.isEmpty || streamTurn.earlierSteps != nil) {
            messages.append(ChatMessage(role: "assistant", text: streamText, ts: Date(),
                                        provider: streamTurn.provider,
                                        details: streamTurn.details, usage: streamTurn.usage,
                                        earlierSteps: streamTurn.earlierSteps))
        }
        streaming = false
        streamText = ""
        streamTurn = MobileTurnAccumulator(provider: provider)
    }

    private func send(id: UUID) async {
        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty, !streaming, streamID == id else { return }
        // Captured BEFORE sessionID is possibly overwritten below -- the
        // signal for "the Mac silently started a new session" is simply
        // that the server handed back a DIFFERENT id than the one we asked
        // it to resume (claude can't --resume a session another process
        // already holds open live; see chat.go's resumeFellBack).
        let requestedResume = sessionID
        // Optimistically append the user's turn, clear the composer, stream the reply.
        messages.append(ChatMessage(role: "user", text: text, ts: Date()))
        draft = ""
        streaming = true
        streamText = ""
        streamTurn = MobileTurnAccumulator(provider: provider)
        sendError = nil
        let key = UUID().uuidString // idempotency: a retry of THIS turn won't double-spend
        activeTurnKey = key
        steering.provider = provider
        steering.availableReset()
        var sawTerminal = false
        do {
            for try await ev in api.chatStream(project: project, resume: sessionID, message: text,
                                               mode: MobileAccessMode.effective(accessMode, agent: provider),
                                               agent: provider, model: model, effort: effort,
                                               idempotencyKey: key, approve: true,
                                               steering: MobileAccessMode.steeringAllowed(agent: provider, mode: accessMode)) {
                guard streamID == id, !Task.isCancelled else { return }
                streamTurn.consume(ev)
                streamText = streamTurn.text
                steering.consume(ev)
                switch ev.event {
                case "session", "result":
                    if let sid = ev.sessionId, !sid.isEmpty {
                        if !requestedResume.isEmpty && sid != requestedResume {
                            continuedInNewSession = true
                        }
                        sessionID = sid
                    }
                    if ev.event == "result" { sawTerminal = true; finishAssistantTurn() }
                case "confirm":
                    // A tool wants permission; pause with an Allow/Deny sheet.
                    // The turn stays open server-side until we POST the decision.
                    if let cid = ev.confirmId {
                        pendingApproval = PendingApproval(
                            confirmID: cid, key: key,
                            tool: ev.tool ?? "a tool", input: ev.toolInput ?? "",
                            pattern: ev.pattern ?? "")
                    }
                case "error":
                    sawTerminal = true
                    sendError = ev.message ?? "The turn failed."
                default:
                    break
                }
            }
            guard streamID == id, !Task.isCancelled else { return }
            finishAssistantTurn()
            // The stream ended cleanly but the turn never said how it ended: the reply may be cut short.
            if let notice = MobileStreamEnd.notice(error: nil, sawTerminal: sawTerminal, cancelled: false) {
                sendError = notice
            }
        } catch {
            guard streamID == id else { return }
            // Keep what already streamed, then say the reply was interrupted (not a raw transport string).
            finishAssistantTurn()
            if let notice = MobileStreamEnd.notice(error: error, sawTerminal: sawTerminal, cancelled: Task.isCancelled) {
                sendError = notice
            }
        }
        guard streamID == id else { return }
        streaming = false
        correctionTask?.cancel()
        correctionTask = nil
        activeTurnKey = nil
        steering.finish()
        streamText = ""
        streamTurn = MobileTurnAccumulator(provider: provider)
        streamID = nil
        streamTask = nil
    }

    private func scrollToEnd(_ proxy: ScrollViewProxy) {
        withAnimation(.easeOut(duration: 0.15)) {
            if streaming {
                proxy.scrollTo("streaming", anchor: .bottom)
            } else if let last = messages.last {
                proxy.scrollTo(last.id, anchor: .bottom)
            }
        }
    }
}

// A chat turn: Markdown/code answer plus the redacted thinking, tool, file, and
// usage context that makes an agent response actionable from a phone.
struct MessageBubble: View {
    let message: ChatMessage
    let fallbackProvider: String
    var deliveryLabel: String? = nil
    @Environment(\.mobileTheme) private var mobileTheme
    @AppStorage(MobileChatDisplay.showActivityKey) private var showActivity = true
    private var isUser: Bool { message.role == "user" }
    private var provider: String { message.provider ?? fallbackProvider }

    var body: some View {
        HStack {
            if isUser { Spacer(minLength: 40) }
            VStack(alignment: .leading, spacing: 8) {
                if !isUser {
                    Label(provider.capitalized, systemImage: "sparkles")
                        .font(.caption2.weight(.semibold))
                        .foregroundStyle(.secondary)
                }
                // Omitted source activity is a message-level fact. Keep it
                // visible even when the user hides the activity projection.
                if let notice = message.earlierStepsNotice {
                    Text(notice)
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                        .accessibilityIdentifier("chat.earlier-steps")
                }
                if showActivity {
                    ForEach(MobileDetailGrouping.group(message.details ?? [])) { group in
                        switch group {
                        case .single(let detail):
                            MobileDetailRow(detail: detail,
                                initiallyExpanded: detail.kind == .thinking
                                    && !detail.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                        case .toolRun(let run):
                            ToolRunRow(run: run)
                        case .thinkingRun(let run):
                            ThinkingRunRow(run: run)
                        }
                    }
                }
                // Scoped to just the message text (not the whole bubble): a
                // sighted user distinguishes "from me" vs "from the agent" by
                // side + color alone, but VoiceOver has no such cue, so name
                // the sender explicitly here. Deliberately does NOT combine
                // the thinking/tool rows above into this element -- they keep
                // their own accessibilityIdentifier (chat.thinking/chat.tool)
                // so VoiceOver can still reach and expand them individually.
                MobileRichText(text: message.text)
                    .accessibilityElement(children: .combine)
                    .accessibilityLabel("\(isUser ? "You" : provider.capitalized) said: \(message.text)")
                if let deliveryLabel {
                    Text(deliveryLabel).font(.caption2)
                        .accessibilityIdentifier("chat.correction.status")
                }
                if let usage = message.usage, usage.hasValues {
                    MobileUsageRow(usage: usage)
                }
            }
                .padding(.horizontal, 12).padding(.vertical, 8)
                .background(isUser ? Color.accentColor
                            : mobileTheme.map { Color(hex: $0.surfaces.surface) } ?? Color(.secondarySystemBackground),
                            in: RoundedRectangle(cornerRadius: 14))
                .foregroundStyle(isUser ? .white : .primary)
                .frame(maxWidth: .infinity, alignment: isUser ? .trailing : .leading)
            if !isUser { Spacer(minLength: 40) }
        }
        .id(message.id)
        .accessibilityIdentifier("chat.message.\(message.role)")
    }
}

// MobileRichText renders a chat message's BLOCK structure (paragraphs,
// headings, lists, code, tables) as distinct SwiftUI views instead of one
// flattened Text -- see MobileTranscriptBlock's doc comment for why a
// single Text(AttributedString(markdown:)) silently drops paragraph breaks,
// list markers, and headings (TestFlight report: "giant blocks of text").
// Long messages FOLD past contentFoldThreshold -- a phone-tuned budget
// (MobileTranscriptParser.defaultFoldBudget) smaller than the macOS
// menubar's ChatMessageRow.contentFoldThreshold = 6000 chars, since a
// phone's narrower bubble column fits far fewer characters per line. A
// read cap is not a render cap, so an unbounded multi-thousand-character
// message -- including a single giant paragraph with no block boundary at
// all -- must not be laid out in full by default.
struct MobileRichText: View {
    let text: String
    @State private var expanded = false

    // Phone-tuned budget, shared with the pure/testable fold() logic in
    // MobileTranscript.swift (smaller than the Mac menubar's 6000-char
    // contentFoldThreshold -- see MobileTranscriptParser.defaultFoldBudget
    // for why). Kept as its own named constant here (rather than every
    // call site reaching into the parser enum) so a future UI-only tuning
    // pass has one obvious place to change.
    static let contentFoldThreshold = MobileTranscriptParser.defaultFoldBudget

    private var blocks: [MobileTranscriptBlock] { MobileTranscriptParser.blocks(text) }

    private var isLong: Bool { text.count > Self.contentFoldThreshold }

    private var visibleBlocks: [MobileTranscriptBlock] {
        let all = blocks
        guard !expanded, isLong else { return all }
        return MobileTranscriptParser.fold(all, budget: Self.contentFoldThreshold)
    }

    // Equality, not a block-COUNT comparison: a single giant paragraph
    // folds to a single, shorter block (fold() now truncates WITHIN a
    // block via MobileTranscriptBlock.truncated(to:), not just by dropping
    // whole ones), so `visibleBlocks.count < blocks.count` would stay
    // false -- 1 block in, 1 (truncated) block out -- and silently hide
    // the "Show full message" control on exactly the message this exists
    // for. MobileTranscriptBlock is Equatable, so comparing the arrays
    // catches a same-count-but-shorter-content fold too.
    private var folded: Bool { !expanded && isLong && visibleBlocks != blocks }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            ForEach(Array(visibleBlocks.enumerated()), id: \.offset) { _, block in
                blockView(block)
            }
            if folded {
                Button {
                    withAnimation { expanded = true }
                } label: {
                    Label("Show full message", systemImage: "chevron.down.circle")
                        .font(.caption.weight(.medium))
                }
                .buttonStyle(.plain)
                .foregroundStyle(.tint)
                .accessibilityIdentifier("chat.message.showFull")
            }
        }
    }

    @ViewBuilder
    private func blockView(_ block: MobileTranscriptBlock) -> some View {
        switch block.kind {
        case .paragraph:
            Text(inline(block.text)).textSelection(.enabled)
        case .heading(let level):
            Text(inline(block.text))
                .font(headingFont(level)).fontWeight(.semibold)
                .textSelection(.enabled)
        case .bulletList(let items):
            VStack(alignment: .leading, spacing: 5) {
                ForEach(Array(items.enumerated()), id: \.offset) { _, item in
                    HStack(alignment: .firstTextBaseline, spacing: 6) {
                        Text("\u{2022}").foregroundStyle(.secondary)
                        Text(inline(item)).textSelection(.enabled)
                    }
                }
            }
        case .numberedList(let start, let items):
            VStack(alignment: .leading, spacing: 5) {
                ForEach(Array(items.enumerated()), id: \.offset) { offset, item in
                    HStack(alignment: .firstTextBaseline, spacing: 6) {
                        Text("\(start + offset).").foregroundStyle(.secondary).monospacedDigit()
                        Text(inline(item)).textSelection(.enabled)
                    }
                }
            }
        case .code(let language) where MobileTranscriptParser.isOptionsFence(language):
            // An `options` / `options-multi` fence is a choice, one option per
            // line, not code: draw each as its own row (contract fixture).
            VStack(alignment: .leading, spacing: 6) {
                Text(language == "options-multi" ? "Choose any" : "Choose one")
                    .font(.caption2).foregroundStyle(.secondary)
                ForEach(Array(MobileTranscriptParser.optionLines(block.text).enumerated()), id: \.offset) { _, option in
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        Image(systemName: language == "options-multi" ? "square" : "circle")
                            .font(.caption).foregroundStyle(.secondary)
                        Text(option).textSelection(.enabled)
                    }
                    .padding(.horizontal, 10).padding(.vertical, 7)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(Color.primary.opacity(0.07), in: RoundedRectangle(cornerRadius: 8))
                }
            }
            .accessibilityIdentifier("chat.message.options")
        case .code(let language):
            VStack(alignment: .leading, spacing: 4) {
                if let language { Text(language).font(.caption2).foregroundStyle(.secondary) }
                ScrollView(.horizontal, showsIndicators: false) {
                    Text(block.text)
                        .font(.system(.caption, design: .monospaced))
                        .textSelection(.enabled)
                        .fixedSize(horizontal: true, vertical: true)
                }
            }
            .padding(8)
            .background(Color.primary.opacity(0.07), in: RoundedRectangle(cornerRadius: 7))
        case .table(let header, let rows):
            MobileTableView(header: header, rows: rows)
        }
    }

    private func headingFont(_ level: Int) -> Font {
        switch level {
        case 1: return .title3
        case 2: return .headline
        default: return .subheadline
        }
    }

    private func inline(_ source: String) -> AttributedString {
        (try? AttributedString(markdown: source,
                               options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace,
                                              failurePolicy: .returnPartiallyParsedIfPossible)))
            ?? AttributedString(source)
    }
}

// MobileTableView degrades a markdown table for a phone-width screen: a
// wide grid rarely fits, and truncated/scrolled columns lose their header
// context as you scroll. Each row renders as its own "label: value" stack
// instead -- every cell stays attached to its column header, bounded width,
// no horizontal scroll required.
struct MobileTableView: View {
    let header: [String]
    let rows: [[String]]

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            ForEach(Array(rows.enumerated()), id: \.offset) { index, row in
                VStack(alignment: .leading, spacing: 3) {
                    ForEach(Array(header.enumerated()), id: \.offset) { col, label in
                        let value = col < row.count ? row[col] : ""
                        if !value.isEmpty {
                            HStack(alignment: .firstTextBaseline, spacing: 6) {
                                Text(label).font(.caption2.weight(.semibold)).foregroundStyle(.secondary)
                                Text(value).font(.caption).textSelection(.enabled)
                            }
                        }
                    }
                }
                if index < rows.count - 1 { Divider() }
            }
        }
        .padding(8)
        .background(Color.primary.opacity(0.045), in: RoundedRectangle(cornerRadius: 7))
    }
}

struct MobileDetailRow: View {
    let detail: MobileChatDetail
    @State private var expanded = false

    init(detail: MobileChatDetail, initiallyExpanded: Bool = false) {
        self.detail = detail
        _expanded = State(initialValue: initiallyExpanded)
    }

    var body: some View {
        DisclosureGroup(isExpanded: $expanded) {
            VStack(alignment: .leading, spacing: 6) {
                if !detail.text.isEmpty {
                    Text(detail.text).font(.system(.caption, design: .monospaced)).textSelection(.enabled)
                }
                if let output = detail.output, !output.isEmpty {
                    Text(output).font(.system(.caption, design: .monospaced))
                        .foregroundStyle(detail.failed && !detail.isNeutralFailure ? .red : .secondary)
                        .textSelection(.enabled)
                }
                if let path = detail.filePath, !path.isEmpty {
                    Button {
                        UIPasteboard.general.string = path
                    } label: {
                        Label(path, systemImage: "doc.on.doc")
                            .font(.caption).lineLimit(1)
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Copy file path \(path)")
                }
            }
            .padding(.top, 5)
        } label: {
            Label(detail.title,
                  systemImage: detail.kind == .thinking ? "brain.head.profile" : "wrench.and.screwdriver")
                .font(.caption.weight(.medium))
                .foregroundStyle(detail.failed && !detail.isNeutralFailure ? .red : .secondary)
                .accessibilityLabel(detail.kind == .thinking ? "Thinking summary" : "Tool \(detail.title)")
                .accessibilityIdentifier(detail.kind == .thinking ? "chat.thinking" : "chat.tool")
        }
        .padding(7)
        .background(Color.primary.opacity(0.055), in: RoundedRectangle(cornerRadius: 7))
    }
}

struct ToolRunRow: View {
    let run: [MobileChatDetail]
    @State private var expanded = false
    // Same neutral-vs-alarm judgment the Mac menubar's collapsed-group
    // header applies: an ordinary non-zero exit never turns the group red.
    private var failed: Bool { run.contains { $0.failed && !$0.isNeutralFailure } }

    var body: some View {
        DisclosureGroup(isExpanded: $expanded) {
            VStack(alignment: .leading, spacing: 6) {
                Text(MobileDetailGrouping.summary(for: run))
                    .font(.caption).foregroundStyle(.secondary)
                ForEach(run) { detail in MobileDetailRow(detail: detail) }
            }
            .padding(.top, 5)
        } label: {
            Label(MobileDetailGrouping.stepSummary(for: run), systemImage: "gearshape")
                .font(.caption.weight(.medium))
                .foregroundStyle(failed ? .red : .secondary)
                .accessibilityLabel("\(run.count) steps, tap to expand")
                .accessibilityIdentifier("chat.toolrun")
        }
        .padding(7)
        .background(Color.primary.opacity(0.055), in: RoundedRectangle(cornerRadius: 7))
    }
}

struct ThinkingRunRow: View {
    let run: [MobileChatDetail]
    @State private var expanded = false
    private var readable: Bool {
        run.contains { !$0.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }
    }

    var body: some View {
        Group {
            if readable {
                DisclosureGroup(isExpanded: $expanded) {
                    VStack(alignment: .leading, spacing: 6) {
                        // Distinct records with equal text remain distinct.
                        ForEach(Array(run.enumerated()), id: \.offset) { index, detail in
                            if detail.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                                Text("Reasoning text unavailable").font(.caption).foregroundStyle(.secondary)
                            } else {
                                Text(detail.text)
                                    .font(.system(.caption, design: .monospaced))
                                    .textSelection(.enabled)
                                    .accessibilityIdentifier("chat.thinking.member.\(index)")
                            }
                        }
                    }
                    .padding(.top, 5)
                } label: {
                    Label(MobileDetailGrouping.thinkingSummary(for: run), systemImage: "brain.head.profile")
                        .font(.caption.weight(.medium)).foregroundStyle(.secondary)
                        .accessibilityIdentifier("chat.thinkingrun")
                }
            } else {
                Label("\(MobileDetailGrouping.thinkingSummary(for: run)) (Reasoning text unavailable)",
                      systemImage: "brain.head.profile")
                    .font(.caption).foregroundStyle(.secondary)
                    .accessibilityIdentifier("chat.thinkingrun.encrypted")
            }
        }
        .padding(7)
        .background(Color.primary.opacity(0.055), in: RoundedRectangle(cornerRadius: 7))
    }
}

struct MobileUsageRow: View {
    let usage: MobileChatUsage

    var body: some View {
        HStack(spacing: 7) {
            Label("\(usage.inputTokens) in", systemImage: "arrow.down")
            Text("\(usage.outputTokens) out")
            if usage.contextWindow > 0 { Text("of \(usage.contextWindow)") }
            if usage.costUSD > 0 { Text(usage.costUSD, format: .currency(code: "USD")) }
        }
        .font(.caption2.monospacedDigit())
        .foregroundStyle(.secondary)
        .accessibilityElement(children: .combine)
        .accessibilityLabel("Usage: \(usage.inputTokens) input tokens, \(usage.outputTokens) output tokens")
    }
}

// ApprovalSheet -- the mobile STEERING Allow/Deny prompt for a tool call the
// agent wants to run mid-turn. Deny is the safe default (destructive styling);
// the turn resumes the instant a decision is POSTed.
struct ApprovalSheet: View {
    let approval: ChatSessionView.PendingApproval
    let onAllow: (String) -> Void
    let onDeny: () -> Void
    @State private var duration = ApprovalDuration.once

    var body: some View {
        ScrollView {
            VStack(spacing: 16) {
                Image(systemName: "hand.raised.fill")
                    .font(.largeTitle).foregroundStyle(.orange)
                Text("Allow this tool?").font(.headline)
                Text(approval.tool).font(.system(.body, design: .monospaced)).bold()
                if !approval.input.isEmpty {
                    Text(approval.input)
                        .font(.system(.caption, design: .monospaced))
                        .foregroundStyle(.secondary).lineLimit(8)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(8)
                        .background(Color.secondary.opacity(0.12), in: RoundedRectangle(cornerRadius: 8))
                }
                if !approval.pattern.isEmpty {
                    HStack {
                        Text("Allow for").foregroundStyle(.secondary)
                        Spacer()
                        Picker("Permission duration", selection: $duration) {
                            ForEach(ApprovalDuration.allCases) { duration in
                                Text(duration.label).tag(duration)
                            }
                        }
                        .labelsHidden().pickerStyle(.menu).fixedSize()
                    }
                }
                HStack(spacing: 12) {
                    Button(role: .destructive, action: onDeny) {
                        Text("Deny").frame(maxWidth: .infinity)
                    }.buttonStyle(.bordered)
                    Button { onAllow(duration.rawValue) } label: {
                        Text("Allow").frame(maxWidth: .infinity)
                    }.buttonStyle(.borderedProminent)
                }
            }
            .padding()
        }
        .interactiveDismissDisabled()  // a decision is required; no swipe-away
    }
}
