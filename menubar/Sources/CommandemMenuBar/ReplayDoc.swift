import SwiftUI

// ReplayDoc renders commandem replay's bounded causal projection as one text
// document. The CLI owns joins and grades; Swift never upgrades a reconstructed
// relationship into an observed fact.
enum ReplayDoc {
    struct Snapshot: Decodable {
        let run: Run
        let events: [Event]
        let limits: [Limit]
        let truncated: Bool?
        let dropped: Int?
    }
    struct Run: Decodable { let run_id: String; let project: String; let phase: String }
    struct Event: Decodable, Equatable {
        let seq: Int; let ts: String?; let source: String; let kind: String
        let actor: String; let parent: String?; let grade: String
        let relation: String; let summary: String
    }
    struct Limit: Decodable, Equatable { let code: String; let detail: String }

    static let maxRows = 2_000
    static let summarySlice = 180

    static func decode(_ data: Data) -> Snapshot? {
        decodeJSON(Snapshot.self, from: data, context: "replay")
    }

    static func docText(_ snapshot: Snapshot) -> AttributedString {
        var out = AttributedString()
        var heading = AttributedString("Replay · \(snapshot.run.project) · \(snapshot.run.phase)\n")
        heading.font = .headline
        out += heading
        for event in snapshot.events.prefix(maxRows) {
            var prefix = AttributedString("\(time(event.ts))  \(event.grade.uppercased())  ")
            prefix.font = .system(.caption, design: .monospaced)
            prefix.foregroundColor = event.grade == "observed" ? StatusPalette.good : StatusPalette.warn
            out += prefix
            var kind = AttributedString("\(event.kind)  ")
            kind.font = .system(.caption, design: .monospaced, weight: .semibold)
            out += kind
            var summary = AttributedString(slice(event.summary) + "\n")
            summary.font = .system(.caption)
            out += summary
            if let parent = event.parent, !parent.isEmpty {
                var causal = AttributedString("          ↳ \(event.relation) · trigger \(short(parent))\n")
                causal.font = .system(.caption2, design: .monospaced)
                causal.foregroundColor = .secondary
                out += causal
            }
        }
        for limit in snapshot.limits {
            var line = AttributedString("\nLimit · \(limit.code): \(slice(limit.detail))")
            line.font = .caption
            line.foregroundColor = .secondary
            out += line
        }
        if snapshot.truncated == true {
            var line = AttributedString("\n… \(snapshot.dropped ?? 0) event(s) omitted by the replay budget.")
            line.font = .caption
            line.foregroundColor = .secondary
            out += line
        }
        return out
    }

    private static func time(_ value: String?) -> String {
        guard let value, value.count >= 19 else { return "--:--:--" }
        return String(value.dropFirst(11).prefix(8))
    }
    private static func short(_ value: String) -> String { value.count > 28 ? String(value.suffix(28)) : value }
    private static func slice(_ value: String) -> String {
        let one = value.replacingOccurrences(of: "\n", with: " ")
        return one.count > summarySlice ? String(one.prefix(summarySlice)) + "…" : one
    }
}

struct ReplayView: View {
    let model: CommandemModel
    let runID: String
    @Environment(\.dismiss) private var dismiss
    @State private var document = AttributedString("Loading Replay…")

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Label(ProductWorkspace.replay.title, systemImage: ProductWorkspace.replay.systemImage)
                    .font(.title2).bold()
                Spacer()
                Button { Task { await load() } } label: { Image(systemName: "arrow.clockwise") }
                Button("Close") { dismiss() }.keyboardShortcut(.cancelAction)
            }.padding()
            Divider()
            ScrollView {
                Text(document).textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading).padding()
            }
        }
        .frame(minWidth: 680, idealWidth: 780, minHeight: 460, idealHeight: 600)
        .task { await load() }
    }

    private func load() async {
        let result = await CommandemExec.capture(commandemPath: model.commandemPath,
                                                  ["replay", runID, "--json"])
        guard let snapshot = ReplayDoc.decode(Data(result.output.utf8)) else {
            document = AttributedString(result.output.isEmpty ? "Replay could not be loaded." : result.output)
            return
        }
        document = ReplayDoc.docText(snapshot)
    }
}
