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
                        projectSection("Needs attention", data.attention)
                        projectSection("Active", data.active)
                        projectSection("Idle", data.idle, collapsible: true)
                    }
                    .mobileThemedScrollableBackground()
                    .accessibilityIdentifier("chat.project.list")
                    .searchable(text: $searchText, placement: .navigationBarDrawer(displayMode: .automatic),
                                prompt: "Search projects")
                    .overlay { if noSearchMatches(data) { ContentUnavailableView.search(text: searchText) } }
                    .navigationDestination(for: String.self) { project in
                        SessionListView(project: project)
                    }
                }
            }
            .navigationTitle("Chat")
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
            self.error = error.localizedDescription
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
        return matching(d.attention).isEmpty && matching(d.active).isEmpty && matching(d.idle).isEmpty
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
    @State private var providers = ChatProviderOption.fallbacks
    @State private var provider = "all"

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
        providers.first(where: { $0.id == creationProviderID }) ?? ChatProviderOption.fallbacks[0]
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
                        NavigationLink(value: ChatRoute(project: project, sessionID: s.id, title: s.title ?? "Session",
                                                        provider: s.provider ?? provider,
                                                        model: "default", effort: "default")) {
                            VStack(alignment: .leading, spacing: 3) {
                                Text(s.title?.isEmpty == false ? s.title! : "Session \(s.id.prefix(6))")
                                    .font(.body).lineLimit(1)
                                HStack(spacing: 8) {
                                    Text(providerLabel(s.provider ?? provider))
                                        .font(.caption2.weight(.medium))
                                        .foregroundStyle(.tint)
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
            else if let error { ContentUnavailableView("Couldn't load sessions", systemImage: "exclamationmark.bubble", description: Text(error)) }
        }
        .navigationTitle(project)
        .navigationBarTitleDisplayMode(.inline)
        .safeAreaInset(edge: .top) {
            ReachabilityBanner(state: reach.state, lastReachable: reach.lastReachable,
                               onRetry: { Task { await retry() } })
        }
        .navigationDestination(for: ChatRoute.self) { route in
            ChatSessionView(project: route.project, sessionID: route.sessionID, title: route.title,
                            provider: route.provider, model: route.model, effort: route.effort)
        }
        .task(id: provider) {
            if providers == ChatProviderOption.fallbacks { await loadOptions() }
            await load()
        }
        .refreshable { await load() }
    }

    private func retry() async {
        await reach.refresh(api)
        await load()
    }

    private var newChatContextLabel: String {
        if provider == "all" {
            return "\(selectedProvider.label) · project default · choose before sending"
        }
        return "\(selectedProvider.label) · selected agent"
    }

    private func load() async {
        do {
            sessions = try await api.sessions(project: project, provider: provider)
            error = nil
        } catch {
            self.error = error.localizedDescription
        }
        loading = false
    }

    private func loadOptions() async {
        if let loaded = try? await api.chatOptions(project: project), !loaded.isEmpty { providers = loaded }
    }

    private func providerLabel(_ id: String) -> String {
        providers.first(where: { $0.id == id })?.label ?? id.capitalized
    }
}

struct ChatRoute: Hashable {
    let project: String
    let sessionID: String
    let title: String
    let provider: String
    let model: String
    let effort: String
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
    // A notice shown once per session switch: the Mac silently starts a NEW
    // session when `--resume` targets one it already holds open (claude
    // can't resume a session another process is live-holding), so the phone
    // would otherwise just show a different session id with no explanation.
    @State private var continuedInNewSession = false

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
                                    details: streamTurn.details, usage: streamTurn.usage),
                                fallbackProvider: provider)
                                .id("streaming")
                        }
                    }
                    .padding()
                }
                .accessibilityIdentifier("chat.transcript")
                .onChange(of: messages.count) { _, _ in scrollToEnd(proxy) }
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
                    HStack(spacing: 4) {
                        Image(systemName: "dot.radiowaves.left.and.right")
                        Text("Live")
                    }
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(StatusPalette.good(theme: mobileTheme))
                        .accessibilityLabel("Transcript refreshes live")
                }
            }
        }
        .safeAreaInset(edge: .top) {
            VStack(spacing: 8) {
                ReachabilityBanner(state: reach.state, lastReachable: reach.lastReachable,
                                   onRetry: { Task { await retryTranscript() } })
                if let loadError {
                    InlineErrorBanner(
                        title: "Couldn't load this transcript",
                        message: loadError,
                        onRetry: { Task { await retryTranscript() } })
                }
            }
        }
        .task {
            if let loaded = try? await api.chatOptions(project: project), !loaded.isEmpty { providers = loaded }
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
    private func decide(_ a: PendingApproval, _ decision: String, scope: String = "") {
        pendingApproval = nil
        Task {
            do {
                try await api.chatDecision(key: a.key, confirmID: a.confirmID,
                                           decision: decision, scope: scope,
                                           pattern: scope.isEmpty ? "" : a.pattern,
                                           sessionID: sessionID)
            }
            catch { sendError = "approval failed: \(error.localizedDescription)" }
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
        providers.first(where: { $0.id == provider })
            ?? ChatProviderOption.fallbacks[0]
    }

    private var providerControls: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 8) {
                Picker("Agent", selection: $provider) {
                    ForEach(providers) { Text($0.label).tag($0.id) }
                }
                .disabled(!sessionID.isEmpty || streaming)
                Picker("Model", selection: $model) {
                    ForEach(selectedProvider.models, id: \.self) { value in
                        Text(selectedProvider.modelLabel(value)).tag(value)
                    }
                }
                .disabled(streaming)
                Picker("Effort", selection: $effort) {
                    ForEach(selectedProvider.effortChoices(model: model), id: \.self) { value in
                        Text(selectedProvider.effortLabel(value)).tag(value)
                    }
                }
                .disabled(streaming || selectedProvider.effortChoices(model: model).count == 1)
            }
            .pickerStyle(.menu)
            .font(.caption)
        }
        .padding(.horizontal, 10).padding(.top, 8)
        .onChange(of: provider) { _, _ in
            model = selectedProvider.initialModel
            effort = selectedProvider.initialEffort
        }
        .onChange(of: model) { _, _ in
            if !selectedProvider.effortChoices(model: model).contains(effort) { effort = "default" }
        }
    }

    private func normalizeSelections() {
        if !providers.contains(where: { $0.id == provider }) { provider = "claude" }
        if !selectedProvider.models.contains(model) { model = "default" }
        if !selectedProvider.effortChoices(model: model).contains(effort) { effort = "default" }
    }

    private func loadTranscript() async {
        guard !sessionID.isEmpty else { return } // new chat: empty transcript
        loadingTranscript = true
        defer { loadingTranscript = false }
        do {
            let snapshot = try await api.sessionSnapshot(project: project, id: sessionID,
                                                         provider: provider)
            let held = messages.filter { steering.states[$0.id] == .unknown || steering.states[$0.id] == .failed }
            messages = snapshot.messages + held
            applySessionSelection(snapshot)
            transcriptRevision = snapshot.revision
            loadError = nil
        } catch {
            loadError = error.localizedDescription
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
            let refreshed = snapshot.messages + held
            if messages != refreshed { messages = refreshed }
            applySessionSelection(snapshot)
            transcriptRevision = snapshot.revision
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
        if let resolvedEffort = selectedProvider.sessionEffort(snapshot.effort, model: model) {
            effort = resolvedEffort
        }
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
        if !streamText.isEmpty || !streamTurn.details.isEmpty {
            messages.append(ChatMessage(role: "assistant", text: streamText, ts: Date(),
                                        provider: streamTurn.provider,
                                        details: streamTurn.details, usage: streamTurn.usage))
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
        if preservePartial && !streamText.isEmpty {
            messages.append(ChatMessage(role: "assistant", text: streamText, ts: Date(),
                                        provider: streamTurn.provider,
                                        details: streamTurn.details, usage: streamTurn.usage))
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
        do {
            for try await ev in api.chatStream(project: project, resume: sessionID, message: text,
                                               agent: provider, model: model, effort: effort,
                                               idempotencyKey: key, approve: true,
                                               steering: provider == "claude" || provider == "codex") {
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
                    if ev.event == "result" { finishAssistantTurn() }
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
                    sendError = ev.message ?? "The turn failed."
                default:
                    break
                }
            }
            guard streamID == id, !Task.isCancelled else { return }
            finishAssistantTurn()
        } catch {
            guard streamID == id else { return }
            if !Task.isCancelled && (error as? URLError)?.code != .cancelled {
                sendError = error.localizedDescription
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
                if showActivity {
                    ForEach(MobileDetailGrouping.group(message.details ?? [])) { group in
                        switch group {
                        case .single(let detail):
                            MobileDetailRow(detail: detail)
                        case .toolRun(let run):
                            ToolRunRow(run: run)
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

struct MobileRichText: View {
    let text: String

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            ForEach(Array(MobileTranscriptParser.blocks(text).enumerated()), id: \.offset) { _, block in
                switch block.kind {
                case .markdown:
                    Text(markdown(block.text)).textSelection(.enabled)
                case .code(let language):
                    VStack(alignment: .leading, spacing: 4) {
                        if let language { Text(language).font(.caption2).foregroundStyle(.secondary) }
                        ScrollView(.horizontal, showsIndicators: false) {
                            Text(block.text)
                                .font(.system(.caption, design: .monospaced))
                                .textSelection(.enabled)
                                .fixedSize(horizontal: true, vertical: false)
                        }
                    }
                    .padding(8)
                    .background(Color.primary.opacity(0.07), in: RoundedRectangle(cornerRadius: 7))
                }
            }
        }
    }

    private func markdown(_ source: String) -> AttributedString {
        (try? AttributedString(markdown: source,
                               options: .init(interpretedSyntax: .full,
                                              failurePolicy: .returnPartiallyParsedIfPossible)))
            ?? AttributedString(source)
    }
}

struct MobileDetailRow: View {
    let detail: MobileChatDetail
    @State private var expanded = false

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
                ForEach(run) { detail in MobileDetailRow(detail: detail) }
            }
            .padding(.top, 5)
        } label: {
            Label(MobileDetailGrouping.summary(for: run), systemImage: "wrench.and.screwdriver")
                .font(.caption.weight(.medium))
                .foregroundStyle(failed ? .red : .secondary)
                .accessibilityLabel("\(run.count) tool calls, tap to expand")
                .accessibilityIdentifier("chat.toolrun")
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
