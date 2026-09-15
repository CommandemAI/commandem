import SwiftUI

// The Chat tab: pick a project -> see its Claude sessions -> open one to read
// the transcript and CONTINUE the conversation, with the resumed turn streaming
// live from the Mac. The full Cursor "steer the agent from your phone" leg,
// data never leaving the machine.

struct ChatView: View {
    @EnvironmentObject var api: CommandemAPI
    @EnvironmentObject var reach: ReachabilityModel
    @State private var projects: [Project] = []
    @State private var loading = true
    @State private var error: String?

    var body: some View {
        NavigationStack {
            Group {
                if loading && projects.isEmpty {
                    ProgressView("Loading projects…")
                } else if let error {
                    ContentUnavailableView("Couldn't load projects", systemImage: "bubble.left.and.exclamationmark.bubble.right", description: Text(error))
                } else {
                    List(projects) { p in
                        NavigationLink(value: p.name) {
                            HStack {
                                Text(p.name).font(.body.weight(.medium))
                                Spacer()
                                Image(systemName: "bubble.left.and.bubble.right").foregroundStyle(.secondary)
                            }
                        }
                    }
                    .mobileThemedScrollableBackground()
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

    private func retry() async {
        await reach.refresh(api)
        await load()
    }

    private func load() async {
        do {
            let resp = try await api.status()
            projects = (resp.attention + resp.active + resp.idle).sorted { $0.name < $1.name }
            error = nil
        } catch {
            self.error = error.localizedDescription
        }
        loading = false
    }
}

// The sessions for one project, newest first, plus a "New chat" entry.
struct SessionListView: View {
    @EnvironmentObject var api: CommandemAPI
    @EnvironmentObject var reach: ReachabilityModel
    let project: String
    @State private var sessions: [ChatSession] = []
    @State private var loading = true
    @State private var error: String?

    var body: some View {
        List {
            Section {
                NavigationLink(value: ChatRoute(project: project, sessionID: "", title: "New chat")) {
                    Label("New chat", systemImage: "plus.bubble")
                }
            }
            if !sessions.isEmpty {
                Section("Recent") {
                    ForEach(sessions) { s in
                        NavigationLink(value: ChatRoute(project: project, sessionID: s.id, title: s.title ?? "Session")) {
                            VStack(alignment: .leading, spacing: 3) {
                                Text(s.title?.isEmpty == false ? s.title! : "Session \(s.id.prefix(6))")
                                    .font(.body).lineLimit(1)
                                HStack(spacing: 8) {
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
            ChatSessionView(project: route.project, sessionID: route.sessionID, title: route.title)
        }
        .task { await load() }
        .refreshable { await load() }
    }

    private func retry() async {
        await reach.refresh(api)
        await load()
    }

    private func load() async {
        do {
            sessions = try await api.sessions(project: project)
            error = nil
        } catch {
            self.error = error.localizedDescription
        }
        loading = false
    }
}

struct ChatRoute: Hashable {
    let project: String
    let sessionID: String
    let title: String
}

// One conversation: the transcript, plus a composer that resumes the session
// and streams the reply. The resumed session id updates as the Mac assigns one,
// so the next turn continues the same thread.
struct ChatSessionView: View {
    @EnvironmentObject var api: CommandemAPI
    @EnvironmentObject var reach: ReachabilityModel
    @Environment(\.mobileTheme) private var mobileTheme
    let project: String
    @State var sessionID: String
    let title: String

    @State private var messages: [ChatMessage] = []
    @State private var draft = ""
    @State private var streaming = false
    @State private var streamText = ""       // the assistant turn accumulating live
    @State private var loadError: String?
    @State private var sendError: String?
    @State private var streamTask: Task<Void, Never>?
    @State private var streamID: UUID?
    // Mobile STEERING: a tool wants approval mid-turn. The turn is paused
    // server-side until we POST a decision; this drives the Allow/Deny sheet.
    @State private var pendingApproval: PendingApproval?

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
                            MessageBubble(role: m.role, text: m.text)
                        }
                        if streaming {
                            MessageBubble(role: "assistant", text: streamText.isEmpty ? "…" : streamText)
                                .id("streaming")
                        }
                    }
                    .padding()
                }
                .onChange(of: messages.count) { _, _ in scrollToEnd(proxy) }
                .onChange(of: streamText) { _, _ in scrollToEnd(proxy) }
            }
            if let sendError {
                Text(sendError).font(.caption).foregroundStyle(.red).padding(.horizontal)
            }
            composer
        }
        .navigationTitle(title)
        .navigationBarTitleDisplayMode(.inline)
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
        .task { await loadTranscript() }
        .onDisappear { stopStreaming(preservePartial: false) }
        .sheet(item: $pendingApproval) { a in
            ApprovalSheet(approval: a,
                          onAllow: { scope in decide(a, "allow", scope: scope) },
                          onDeny: { decide(a, "deny") })
                .presentationDetents([.height(360)])
        }
    }

    // decide answers the pending tool-approval and resumes the paused turn.
    private func decide(_ a: PendingApproval, _ decision: String, scope: String = "") {
        pendingApproval = nil
        Task {
            do {
                try await api.chatDecision(key: a.key, confirmID: a.confirmID,
                                           decision: decision, scope: scope,
                                           pattern: scope.isEmpty ? "" : a.pattern)
            }
            catch { sendError = "approval failed: \(error.localizedDescription)" }
        }
    }

    private var composer: some View {
        HStack(spacing: 8) {
            TextField("Message…", text: $draft, axis: .vertical)
                .textFieldStyle(.roundedBorder)
                .lineLimit(1...5)
                .disabled(streaming)
            Button {
                if streaming { stopStreaming(preservePartial: true) }
                else { startSend() }
            } label: {
                Image(systemName: streaming ? "stop.circle.fill" : "arrow.up.circle.fill")
                    .font(.title)
            }
            .disabled(draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && !streaming)
            .accessibilityLabel(streaming ? "Stop response" : "Send message")
        }
        .padding(10)
        .background(mobileTheme.map { Color(hex: $0.surfaces.elevated) } ?? Color(.secondarySystemBackground))
    }

    private func loadTranscript() async {
        guard !sessionID.isEmpty else { return } // new chat: empty transcript
        do {
            messages = try await api.sessionMessages(project: project, id: sessionID)
            loadError = nil
        } catch {
            loadError = error.localizedDescription
        }
    }

    private func retryTranscript() async {
        await reach.refresh(api)
        await loadTranscript()
    }

    private func startSend() {
        guard streamTask == nil else { return }
        let id = UUID()
        streamID = id
        streamTask = Task { await send(id: id) }
    }

    private func stopStreaming(preservePartial: Bool) {
        guard streamTask != nil || streaming else { return }
        // Invalidate the id before cancelling. Any already-buffered event from
        // the old request then fails its identity guard and cannot mutate a
        // later turn that starts after cancellation settles.
        streamID = nil
        streamTask?.cancel()
        streamTask = nil
        pendingApproval = nil
        if preservePartial && !streamText.isEmpty {
            messages.append(ChatMessage(role: "assistant", text: streamText, ts: Date()))
        }
        streaming = false
        streamText = ""
    }

    private func send(id: UUID) async {
        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty, !streaming, streamID == id else { return }
        // Optimistically append the user's turn, clear the composer, stream the reply.
        messages.append(ChatMessage(role: "user", text: text, ts: Date()))
        draft = ""
        streaming = true
        streamText = ""
        sendError = nil
        let key = UUID().uuidString // idempotency: a retry of THIS turn won't double-spend
        do {
            for try await ev in api.chatStream(project: project, resume: sessionID, message: text,
                                               idempotencyKey: key, approve: true) {
                guard streamID == id, !Task.isCancelled else { return }
                switch ev.event {
                case "delta":
                    if let t = ev.text { streamText += t }
                case "assistant":
                    if let t = ev.text, !t.isEmpty { streamText = t }
                case "session", "result":
                    if let sid = ev.sessionId, !sid.isEmpty { sessionID = sid }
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
            if !streamText.isEmpty {
                messages.append(ChatMessage(role: "assistant", text: streamText, ts: Date()))
            }
        } catch {
            guard streamID == id else { return }
            if !Task.isCancelled && (error as? URLError)?.code != .cancelled {
                sendError = error.localizedDescription
            }
        }
        guard streamID == id else { return }
        streaming = false
        streamText = ""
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

// A chat bubble: user right-aligned accent, assistant left-aligned neutral.
struct MessageBubble: View {
    let role: String
    let text: String
    @Environment(\.mobileTheme) private var mobileTheme
    private var isUser: Bool { role == "user" }

    var body: some View {
        HStack {
            if isUser { Spacer(minLength: 40) }
            Text(text)
                .textSelection(.enabled)
                .padding(.horizontal, 12).padding(.vertical, 8)
                .background(isUser ? Color.accentColor
                            : mobileTheme.map { Color(hex: $0.surfaces.surface) } ?? Color(.secondarySystemBackground),
                            in: RoundedRectangle(cornerRadius: 14))
                .foregroundStyle(isUser ? .white : .primary)
                .frame(maxWidth: .infinity, alignment: isUser ? .trailing : .leading)
            if !isUser { Spacer(minLength: 40) }
        }
        .id("\(role)-\(text.hashValue)")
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
        VStack(spacing: 16) {
            Image(systemName: "hand.raised.fill")
                .font(.largeTitle).foregroundStyle(.orange)
            Text("Allow this tool?").font(.headline)
            Text(approval.tool).font(.system(.body, design: .monospaced)).bold()
            if !approval.input.isEmpty {
                Text(approval.input)
                    .font(.system(.caption, design: .monospaced))
                    .foregroundStyle(.secondary).lineLimit(5)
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
        .interactiveDismissDisabled()  // a decision is required; no swipe-away
    }
}
