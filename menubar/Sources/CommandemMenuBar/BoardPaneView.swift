import SwiftUI

// BoardPaneView is the per-project view of the cross-project message board: the
// thread of notes to/from this project (and broadcasts), plus a composer to post
// a note to another project. Posting is PULL-BASED -- the recipient reads it on
// its own Board tab, it never starts a run there (the swarm line held Go-side).
//
// The thread renders as ONE document (boardDocText -> AttributedString in a
// single Text), never a ForEach of composed rows -- the repo's render doctrine.
struct BoardPaneView: View {
    let project: String
    let model: CommandemModel
    var previewMessages: [CommandemBoard.Message]? = nil
    var previewHistory: MessagingHistory.Report? = nil
    var findPaneKey: String? = nil
    @State private var showsFind = false
    @State private var findQuery = ""
    @State private var findRequest = 0
    @State private var showsHistory = false

    init(project: String, model: CommandemModel, previewMessages: [CommandemBoard.Message]? = nil,
         previewHistory: MessagingHistory.Report? = nil, findPaneKey: String? = nil) {
        self.project = project; self.model = model; self.findPaneKey = findPaneKey
        self.previewMessages = previewMessages
        self.previewHistory = previewHistory; _showsHistory = State(initialValue: previewHistory != nil)
    }

    @State private var messages: [CommandemBoard.Message] = []
    @State private var loading = true
    @State private var failed = false

    // Composer state.
    @State private var recipient: String = ""
    @State private var kind: String = "note"
    @State private var draft: String = ""
    @State private var reload = 0

    private let kinds = ["note", "handoff", "status"]

    // Every other registered project, plus the broadcast target.
    private var recipients: [String] {
        let others = model.projects
            .map(\.name)
            .filter { $0 != project }
            .sorted()
        return others + ["all"]
    }

    var body: some View {
        VStack(spacing: 0) {
            if showsFind {
                PaneFilterBar(placeholder: "Filter loaded board records…", query: $findQuery,
                              request: findRequest) { showsFind = false }
                Divider()
            }
            HStack {
                Picker("Board view", selection: $showsHistory) {
                    Text("Messages").tag(false); Text("History").tag(true)
                }.pickerStyle(.segmented).labelsHidden().frame(maxWidth: 220)
                    .accessibilityLabel("Board messages or messaging history")
                Spacer()
                Button { reload += 1 } label: { Image(systemName: "arrow.clockwise") }
                    .help("Refresh messages or messaging history").accessibilityLabel("Refresh board")
            }.padding(8)
            Divider()
            if showsHistory {
                MessagingHistoryPane(project: project, commandemPath: model.commandemPath, refresh: reload,
                                     preview: previewHistory, findQuery: findQuery)
            } else {
                threadRegion
                Divider()
                composer
            }
        }
        .onPaneFind(paneKey: findPaneKey, tab: .board) { showsFind = true; findRequest &+= 1 }
        .task(id: "\(project)|\(reload)|\(showsHistory)") {
            guard !showsHistory else { return }
            if let previewMessages {
                messages = previewMessages
                loading = false
                failed = false
                if recipient.isEmpty { recipient = recipients.first ?? "all" }
                return
            }
            if reload == 0 { loading = messages.isEmpty }
            let fetched = await CommandemBoard.list(
                commandemPath: model.commandemPath, project: project)
            guard !Task.isCancelled else { return }
            if let fetched {
                messages = fetched
                failed = false
                // Opening the tab clears this project's unread, like a chat.
                CommandemDispatch.markBoardRead(
                    commandemPath: model.commandemPath, project: project)
                model.notificationCenter.markBoardProjectRead(project)
            } else if messages.isEmpty {
                failed = true
            }
            loading = false
            if recipient.isEmpty { recipient = recipients.first ?? "all" }
        }
    }

    @ViewBuilder private var threadRegion: some View {
        if loading && messages.isEmpty {
            ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if messages.isEmpty {
            ContentUnavailableCompat(
                title: failed ? "Board unavailable" : "No Board Messages yet",
                systemImage: ConversationLanguage.boardMessageIcon,
                description: failed
                    ? "Could not read the board."
                    : "Board Messages other projects send \(project) show here. Post one below.")
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else {
            let doc = Self.boardDocText(messages, me: project, query: findQuery)
            if doc.text.characters.isEmpty {
                ContentUnavailableCompat(title: "No loaded Board Messages match", systemImage: "magnifyingglass",
                    description: "Try another filter or clear Find to show the loaded thread.")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ScrollView {
                    VStack(alignment: .leading, spacing: 0) {
                        if doc.hidden > 0 {
                            Text("\(doc.hidden) earlier \(findQuery.isEmpty ? "" : "matching ")message\(doc.hidden == 1 ? "" : "s") not shown")
                                .font(.caption2).foregroundStyle(.tertiary)
                                .padding(.bottom, 4)
                        }
                        Text(doc.text)
                            .id([AnyHashable(Array(String(doc.text.characters).utf16)), AnyHashable(doc.text),
                                 AnyHashable(doc.text.runs.map { Array(($0.link?.absoluteString ?? "").utf16) })])
                            .accessibilityIdentifier("board.find.messages.document")
                            .textSelection(.enabled)
                            .fixedSize(horizontal: false, vertical: true)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .padding(10)
                }
            }
        }
    }

    @ViewBuilder private var composer: some View {
        let canSend = !draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            && !recipient.isEmpty
        VStack(spacing: Space.sm) {
            HStack(spacing: Space.sm) {
                Label("Board Message", systemImage: ConversationLanguage.boardMessageIcon)
                    .font(.caption).foregroundStyle(.secondary)
                Text("to").font(.caption).foregroundStyle(.secondary)
                Picker("", selection: $recipient) {
                    ForEach(recipients, id: \.self) { r in
                        Text(r == "all" ? "all projects" : r).tag(r)
                    }
                }
                .labelsHidden()
                .frame(maxWidth: 200)
                Picker("", selection: $kind) {
                    ForEach(kinds, id: \.self) { k in Text(k).tag(k) }
                }
                .labelsHidden()
                .frame(maxWidth: 120)
                Spacer()
            }
            HStack(alignment: .bottom, spacing: Space.sm) {
                TextField("Addressed handoff to \(recipient == "all" ? "the fleet" : recipient)…",
                          text: $draft, axis: .vertical)
                    .textFieldStyle(.roundedBorder)
                    .lineLimit(1...5)
                    .onSubmit(send)
                Button("Send", action: send)
                    .buttonStyle(.borderedProminent)
                    .disabled(!canSend)
            }
        }
        .padding(Space.sm)
    }

    private func send() {
        let msg = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !msg.isEmpty, !recipient.isEmpty else { return }
        CommandemDispatch.tell(
            commandemPath: model.commandemPath,
            from: project, to: recipient, kind: kind, message: msg)
        draft = ""
        model.flash("Board Message posted to \(recipient)")
        // Give the append a beat, then reload the thread.
        Task {
            try? await Task.sleep(nanoseconds: 250_000_000)
            reload += 1
        }
    }

    // boardDocText renders the thread as ONE AttributedString: newest-anchored,
    // byte-budgeted (DisplaySlice.cap), each message a colored header
    // (sender -> recipient, kind, time; unread in accent) + its body. Pure, so
    // the caps are testable without mounting the view. Mirrors historyDocText.
    static func boardDocText(_ messages: [CommandemBoard.Message], me: String, query: String = "")
        -> (text: AttributedString, hidden: Int) {
        // The same single-message document is the visible search projection:
        // owner label, short stamp, non-note kind and folded body only.
        // Filter before the total budget so older loaded matches stay reachable.
        let matching = query.isEmpty ? messages : messages.filter {
            String(boardDocText([$0], me: me).text.characters)
                .range(of: query, options: .caseInsensitive) != nil
        }
        var kept: [AttributedString] = []
        var budget = DisplaySlice.cap
        var shown = 0
        // messages arrive newest-first. Walk them in that order so the BUDGET
        // keeps the NEWEST, then reverse `kept` at the end so the document reads
        // chronologically (oldest at top, newest at the bottom).
        for m in matching {
            var block = AttributedString()
            var head = AttributedString("\(m.sender) \u{2192} \(m.to)")
            head.font = .caption2
            head.foregroundColor = m.read ? .secondary : .accentColor
            block += head
            if m.kind != "note" {
                var k = AttributedString("  (\(m.kind))")
                k.font = .caption2
                k.foregroundColor = .secondary
                block += k
            }
            let stamp = shortStamp(m.at)
            if !stamp.isEmpty {
                var when = AttributedString("  " + stamp)
                when.font = .caption2
                when.foregroundColor = .secondary
                block += when
            }
            let fold = DisplaySlice.head(m.body, cap: DisplaySlice.rowCap)
            var body = AttributedString("\n" + String(fold.shown)
                + (fold.hidden > 0 ? "\n\u{2026} (\(m.body.count) chars)" : ""))
            body.font = .callout
            block += body

            let cost = block.characters.count
            if shown > 0 && cost > budget { break }
            budget -= cost
            kept.append(block)
            shown += 1
        }
        var out = AttributedString()
        for (i, block) in kept.reversed().enumerated() {
            if i > 0 { out += AttributedString("\n\n") }
            out += block
        }
        return (out, max(0, matching.count - shown))
    }

    private static func shortStamp(_ rfc: String) -> String {
        let iso = ISO8601DateFormatter()
        iso.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let d = iso.date(from: rfc) ?? ISO8601DateFormatter().date(from: rfc)
        guard let d else { return "" }
        let f = DateFormatter()
        f.dateFormat = "MM-dd HH:mm"
        return f.string(from: d)
    }
}
