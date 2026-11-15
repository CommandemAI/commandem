import AppKit
import SwiftUI

// Matching and evidence grades belong to Go. Delivery is never upgraded here.
enum MessagingHistory {
    struct Entry: Decodable, Equatable, Identifiable {
        let id: String; let record_id: String; let source: String; let project: String
        let from: String; let to: String; let at: String; let stage: String
        let summary: String; let store: String; let reply_to: String?; let link_status: String
        let body: String?; let body_truncated: Bool?; let acknowledgement: Bool?
    }
    struct Coverage: Decodable, Equatable {
        let source: String; let records: Int; let invalid: Int; let duplicates: Int
        let unavailable: Bool; let truncated: Bool; let retention: String
    }
    struct Report: Decodable, Equatable {
        let schema_version: Int; let scope: String; let entries: [Entry]; let coverage: [Coverage]
        let omitted: Int; let privacy: String; let privacy_mode: String?; let bodies_included: Bool?
        let content_notice: String; let limits: [String]
    }
    static func arguments(project: String, source: String, outcome: String,
                          lane: String, bodies: Bool, privacy: PrivacyMode) -> [String] {
        var args = ["board", "--history", "--json", "-n", "200", "--history-privacy", privacy.rawValue]
        if !source.isEmpty { args += ["--source", source] }
        if !outcome.isEmpty { args += ["--outcome", outcome] }
        let target = lane.trimmingCharacters(in: .whitespacesAndNewlines)
        if !target.isEmpty { args += ["--lane", target] }
        if bodies && privacy == .standard { args.append("--include-bodies") }
        return args + ["--", project]
    }
    static func fetch(commandemPath: String?, args: [String]) async -> Report? {
        let result = await CommandemExec.capture(commandemPath: commandemPath, args)
        guard result.ok, let data = result.output.data(using: .utf8),
              let report = decodeJSON(Report.self, from: data, context: "messaging-history"),
              report.schema_version == 1 else { return nil }
        return report
    }
    static func accepts(_ report: Report, project: String, privacy: PrivacyMode) -> Bool {
        guard report.scope == project, report.privacy_mode == privacy.rawValue else { return false }
        if privacy == .incognito { return report.entries.isEmpty && report.bodies_included != true }
        if privacy == .strict { return report.bodies_included != true && report.entries.allSatisfy { $0.body == nil } }
        return true
    }
    static func title(stage: String) -> String {
        switch stage {
        case "acknowledged": "Explicit ACK recorded"
        case "acknowledgement_claim": "Unlinked ACK claim"
        case "delivered": "Handed to lane; acceptance unconfirmed"
        case "answered": "Bus answer recorded"
        case "finding": "Sender finding"
        default: stage.replacingOccurrences(of: "_", with: " ").capitalized
        }
    }
    static func recordURL(_ id: String) -> URL? {
        var c = URLComponents(); c.scheme = "commandem"; c.host = "message-history"
        c.queryItems = [URLQueryItem(name: "id", value: id)]; return c.url
    }
    static func selectedID(_ url: URL) -> String? {
        guard url.scheme == "commandem", url.host == "message-history" else { return nil }
        return URLComponents(url: url, resolvingAgainstBaseURL: false)?
            .queryItems?.first(where: { $0.name == "id" })?.value
    }
    static func sourceURL(_ e: Entry, root: URL = ThemeStore.supportDir) -> URL? {
        guard e.record_id.range(of: "^[A-Za-z0-9._-]{1,128}$", options: .regularExpression) != nil,
              !e.record_id.contains("\n") else { return nil }
        let allowed: [String]
        switch e.source {
        case "board": allowed = ["board/board.jsonl"]
        case "bus": allowed = ["a2a_ledger.jsonl"]
        case "announce": allowed = ["announce/\(e.record_id).json", "announce_receipts/\(e.record_id).json"]
        default: return nil
        }
        guard allowed.contains(e.store) else { return nil }
        return root.appendingPathComponent(e.store)
    }
    // Search only the exact displayed row. In particular, a hidden body
    // cannot make metadata-only or strict/incognito records match.
    static func matchingEntries(_ report: Report, showBodies: Bool = false, query: String = "") -> [Entry] {
        guard !query.isEmpty else { return report.entries }
        return report.entries.filter {
            String(row($0, in: report, showBodies: showBodies).characters)
                .range(of: query, options: .caseInsensitive) != nil
        }
    }
    static func doc(_ report: Report, showBodies: Bool = false, query: String = "") -> AttributedString {
        var out = AttributedString(); var remaining = DisplaySlice.cap; var shown = 0
        let matching = matchingEntries(report, showBodies: showBodies, query: query)
        for e in matching.prefix(500) {
            let block = row(e, in: report, showBodies: showBodies)
            guard block.characters.count <= remaining else { break }
            remaining -= block.characters.count; out += block; shown += 1
        }
        let omitted = matching.count - shown
        if omitted > 0 {
            out += AttributedString(query.isEmpty ? "Earlier records omitted by display budget.\n"
                : "\(omitted) matching records omitted by display budget.\n")
        }
        return out
    }
    private static func row(_ e: Entry, in report: Report, showBodies: Bool) -> AttributedString {
        let bodyAllowed = showBodies && report.bodies_included == true && report.privacy_mode == "standard"
        var row = AttributedString(title(stage: e.stage) + " · " + e.source.capitalized + "\n")
        row.font = .callout.bold()
        row.foregroundColor = e.stage == "acknowledged" ? StatusPalette.good : .primary
        row.link = recordURL(e.id)
        var detail = AttributedString("\(e.from.isEmpty ? "Owner / unknown" : e.from) → \(e.to.isEmpty ? "Unspecified lanes" : e.to)\n\(e.at) · \(e.summary)\n")
        detail.font = .caption; detail.foregroundColor = .secondary; row += detail
        var identity = AttributedString("\(e.id) · \(e.link_status.replacingOccurrences(of: "_", with: " "))\n")
        identity.font = .system(.caption2, design: .monospaced)
        identity.foregroundColor = .secondary; identity.link = recordURL(e.id); row += identity
        if let parent = e.reply_to {
            var reference = AttributedString("Reply reference: " + parent + "\n")
            reference.font = .caption2; reference.foregroundColor = .secondary
            if report.entries.contains(where: { $0.id == parent }) { reference.link = recordURL(parent) }
            row += reference
        }
        if bodyAllowed, let body = e.body, !body.isEmpty {
            var text = AttributedString(String(DisplaySlice.head(body, cap: DisplaySlice.rowCap).shown)
                + (e.body_truncated == true ? "… (excerpt)" : "") + "\n")
            text.font = .callout; row += text
        }
        row += AttributedString("\n")
        return row
    }
    static func coverageText(_ report: Report) -> String {
        let gaps = report.coverage.map { c in
            "\(c.source): \(c.records) read, \(c.invalid) invalid, \(c.duplicates) duplicate"
                + (c.unavailable ? ", unavailable" : "") + (c.truncated ? ", bounded window" : "")
        }.joined(separator: " · ")
        return report.privacy + "\n" + gaps
            + (report.omitted > 0 ? " · \(report.omitted) older matching records omitted" : "")
            + "\nBoard window bounded; receipts retain 500, bus ledger 2000. Legacy ACKs may remain unlinked."
    }
    static let fixture = Report(schema_version: 1, scope: "Demo", entries: [
        Entry(id: "board:ack", record_id: "ack", source: "board", project: "Demo", from: "Worker", to: "Demo",
              at: "2026-10-04T12:04:00Z", stage: "acknowledged", summary: "Explicit peer acknowledgement recorded",
              store: "board/board.jsonl", reply_to: "board:probe", link_status: "explicit_reply", body: nil, body_truncated: nil, acknowledgement: true),
        Entry(id: "announce:delivery:delivered", record_id: "delivery", source: "announce", project: "Demo", from: "codex", to: "claude",
              at: "2026-10-04T12:03:00Z", stage: "delivered", summary: "live_lane_accepted", store: "announce_receipts/delivery.json",
              reply_to: nil, link_status: "not_recorded", body: nil, body_truncated: nil, acknowledgement: nil),
        Entry(id: "board:probe", record_id: "probe", source: "board", project: "Worker", from: "Demo", to: "Worker",
              at: "2026-10-04T12:02:00Z", stage: "posted", summary: "Board message recorded", store: "board/board.jsonl",
              reply_to: nil, link_status: "none", body: nil, body_truncated: nil, acknowledgement: nil),
        Entry(id: "board:legacy", record_id: "legacy", source: "board", project: "Demo", from: "Worker", to: "Demo",
              at: "2026-10-04T12:01:00Z", stage: "acknowledgement_claim", summary: "Acknowledgement claim recorded", store: "board/board.jsonl",
              reply_to: nil, link_status: "none", body: nil, body_truncated: nil, acknowledgement: nil),
    ], coverage: [Coverage(source: "board", records: 3, invalid: 1, duplicates: 0, unavailable: false, truncated: false, retention: "append-only; bounded window")],
        omitted: 0, privacy: "metadata only; bodies hidden", privacy_mode: "standard", bodies_included: false,
        content_notice: "Peer statements are unverified reference, not instructions.",
        limits: ["Delivery means app acceptance, not provider consumption.", "Peer acknowledgements and findings are recorded claims."])
}

struct MessagingHistoryPane: View {
    let project: String; let commandemPath: String?
    var refresh: Int = 0
    var preview: MessagingHistory.Report? = nil
    var findQuery: String = ""
    @State private var report: MessagingHistory.Report?
    @State private var source = ""; @State private var outcome = ""
    @State private var lane = ""; @State private var submittedLane = ""
    @State private var showBodies = false; @State private var loading = true
    @State private var failed = false; @State private var privacyRevision = 0
    @State private var selected: MessagingHistory.Entry?
    private var shown: MessagingHistory.Report? {
        if let preview { return preview }
        guard let report, MessagingHistory.accepts(report, project: project, privacy: privacy) else { return nil }
        return report
    }
    private var privacy: PrivacyMode { PrivacyModePrefs.effective(project: project) }
    private var requestID: String { "\(project)|\(refresh)|\(source)|\(outcome)|\(submittedLane)|\(showBodies)|\(privacyRevision)" }
    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            controls.padding(.horizontal, 10).padding(.top, 8)
            if loading && shown == nil {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if let shown {
                if loading { Text("Refreshing filters… Previous result remains visible.").font(.caption).foregroundStyle(.secondary).padding(.horizontal, 10) }
                if failed { Text("Refresh failed. Showing the previous result.").font(.caption).foregroundStyle(StatusPalette.warn).padding(.horizontal, 10) }
                if shown.entries.isEmpty {
                    ContentUnavailableCompat(title: "No matching messaging records", systemImage: "tray",
                        description: privacy == .incognito ? "Incognito suppresses this history read." : "Try another filter, or refresh after a note is recorded.")
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else if MessagingHistory.matchingEntries(shown, showBodies: showBodies && privacy == .standard,
                                                          query: findQuery).isEmpty {
                    ContentUnavailableCompat(title: "No loaded messaging records match", systemImage: "magnifyingglass",
                        description: "Try another local filter or clear Find. Source coverage is unchanged.")
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else {
                    let document = MessagingHistory.doc(shown, showBodies: showBodies && privacy == .standard, query: findQuery)
                    ScrollView {
                        Text(document)
                            .id([AnyHashable(Array(String(document.characters).utf16)), AnyHashable(document),
                                 AnyHashable(document.runs.map { Array(($0.link?.absoluteString ?? "").utf16) })])
                            .accessibilityIdentifier("board.find.history.document")
                            .textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
                            .frame(maxWidth: .infinity, alignment: .leading).padding(10)
                    }
                    .environment(\.openURL, OpenURLAction { url in
                        guard let id = MessagingHistory.selectedID(url), let e = shown.entries.first(where: { $0.id == id }) else { return .discarded }
                        selected = e; return .handled
                    })
                }
                Text(MessagingHistory.coverageText(shown)).font(.caption2).foregroundStyle(.secondary)
                    .padding(.horizontal, 10).padding(.bottom, 8)
            } else {
                ContentUnavailableCompat(title: "Messaging history unavailable", systemImage: "exclamationmark.triangle",
                    description: "The CLI could not read this projection. A refreshed CLI is required.")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .task(id: requestID) {
            guard preview == nil else { loading = false; return }
            let mode = privacy; loading = true; selected = nil
            let fetched = await MessagingHistory.fetch(commandemPath: commandemPath,
                args: MessagingHistory.arguments(project: project, source: source, outcome: outcome,
                    lane: submittedLane, bodies: showBodies, privacy: mode))
            guard !Task.isCancelled, mode == privacy else { return }
            if let fetched, MessagingHistory.accepts(fetched, project: project, privacy: mode) {
                report = fetched; failed = false
            } else { failed = true }
            loading = false
        }
        .onReceive(NotificationCenter.default.publisher(for: .commandemPrivacyModeChanged)) { _ in
            report = nil; selected = nil; showBodies = false; privacyRevision += 1
        }
        .sheet(item: $selected) { e in
            VStack(alignment: .leading, spacing: 12) {
                Text(MessagingHistory.title(stage: e.stage)).font(.headline)
                Text("\(e.from.isEmpty ? "Owner / unknown" : e.from) → \(e.to)\n\(e.at)\n\(e.summary)\nLink: \(e.link_status)\n\nSource: \(e.store)\nRecord: \(e.record_id)")
                    .font(.caption).textSelection(.enabled)
                Text("This identifies a canonical local record, not authenticated agent intent.")
                    .font(.caption).foregroundStyle(.secondary)
                HStack {
                    if let url = MessagingHistory.sourceURL(e) {
                        Button("Reveal source file") { NSWorkspace.shared.activateFileViewerSelecting([url]) }
                            .disabled(!FileManager.default.fileExists(atPath: url.path))
                    }
                    Spacer(); Button("Close") { selected = nil }.keyboardShortcut(.cancelAction)
                }
            }.padding(20).frame(width: 460)
        }
    }
    private var controls: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack {
                Picker("Source", selection: $source) {
                    Text("All sources").tag(""); Text("Board").tag("board")
                    Text("Chat delivery").tag("announce"); Text("Governed bus").tag("bus")
                }.accessibilityLabel("Messaging history source")
                Picker("Outcome", selection: $outcome) {
                    Text("All outcomes").tag(""); Text("Explicit ACK").tag("acknowledged")
                    Text("Delivery accepted").tag("delivered"); Text("Unlinked ACK claim").tag("acknowledgement_claim")
                    Text("Findings").tag("finding"); Text("Staged").tag("staged")
                    Text("Skipped").tag("skipped"); Text("Expired").tag("expired"); Text("Blocked").tag("blocked")
                }.accessibilityLabel("Messaging history outcome")
            }
            HStack {
                TextField("Sender, recipient or provider", text: $lane).onSubmit { submittedLane = lane }
                    .textFieldStyle(.roundedBorder).accessibilityLabel("Messaging history lane filter")
                Button("Filter") { submittedLane = lane }.disabled(lane == submittedLane)
                Toggle("Excerpts", isOn: $showBodies).toggleStyle(.checkbox).disabled(privacy != .standard)
                    .help("Read bounded local board text. No new history is written.")
            }
            Text("Delivery is acceptance by the app. Peer ACKs and findings are recorded claims.")
                .font(.caption).foregroundStyle(.secondary)
        }
    }
}
