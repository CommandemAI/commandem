import SwiftUI

// A squadron member's messages: what the lane was briefed with, what it said,
// the notes in and out, its tool calls and its commits, in time order. Go
// builds the list (`squadron messages <project> <id> --as <member> --json`);
// this file only decodes and renders. The verb runs off the main thread, and
// the whole list paints as ONE Text over ONE AttributedString (never a stack
// of rows), with the content caps ported from Go below.

struct SquadronMessageJSON: Decodable, Equatable {
    let at: String?
    let kind: String
    let from: String?
    let to: String?
    let text: String?
    let truncated: Bool?
    let tool: String?
}

struct SquadronMessagesJSON: Decodable, Equatable {
    let messages: [SquadronMessageJSON]
    let reason: String?
}

/// Pure document builder. Caps: Go keeps the newest 200 messages and 4 KB per
/// text; the app repeats them so a hostile or future CLI cannot make the
/// document unbounded, and adds a total cap on the painted characters.
enum SquadronMessagesDoc {
    static let maxMessages = 200
    static let maxTextChars = 4 * 1024
    static let maxTotalChars = 120_000

    static func decode(_ output: String) -> SquadronMessagesJSON? {
        try? JSONDecoder().decode(SquadronMessagesJSON.self, from: Data(output.utf8))
    }

    static func label(_ kind: String) -> String {
        switch SquadronMessageKindVocab(rawValue: kind) {
        case .brief: return "Brief"
        case .text: return "Said"
        case .noteIn: return "Note in"
        case .noteOut: return "Note out"
        case .toolCall: return "Tool"
        case .toolResult: return "Result"
        case .beat: return "Beat"
        case .commit: return "Commit"
        case .landing: return "Landing"
        case nil: return kind.isEmpty ? "Message" : kind
        }
    }

    static func clip(_ s: String, _ cap: Int) -> String {
        s.count > cap ? String(s.prefix(cap)) + "..." : s
    }

    static func stamp(_ raw: String?) -> String {
        guard let raw, !raw.isEmpty else { return "" }
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let g = ISO8601DateFormatter()
        guard let d = f.date(from: raw) ?? g.date(from: raw) else { return "" }
        let out = DateFormatter()
        out.dateFormat = "MMM d HH:mm"
        return out.string(from: d)
    }

    private static func color(_ kind: String) -> Color {
        switch SquadronMessageKindVocab(rawValue: kind) {
        case .noteIn, .noteOut: return .orange
        case .commit, .landing: return .green
        case .toolCall, .toolResult, .beat: return .secondary
        default: return .primary
        }
    }

    static func build(_ result: SquadronMessagesJSON) -> AttributedString {
        var out = AttributedString()
        var budget = maxTotalChars
        let shown = result.messages.suffix(maxMessages)
        let hidden = result.messages.count - shown.count
        if hidden > 0 {
            var note = AttributedString("\(hidden) earlier messages not shown\n\n")
            note.foregroundColor = .secondary
            out += note
        }
        for m in shown {
            if budget <= 0 {
                var note = AttributedString("Output cut at \(maxTotalChars) characters\n")
                note.foregroundColor = .secondary
                out += note
                break
            }
            var head = label(m.kind)
            let when = stamp(m.at)
            if !when.isEmpty { head += "  " + when }
            if m.kind == SquadronMessageKindVocab.noteIn.rawValue, let f = m.from, !f.isEmpty { head += "  from " + f }
            if m.kind == SquadronMessageKindVocab.noteOut.rawValue, let t = m.to, !t.isEmpty { head += "  to " + t }
            if let tool = m.tool, !tool.isEmpty { head += "  " + tool }
            var h = AttributedString(head + "\n")
            h.font = .system(size: 11, weight: .semibold)
            h.foregroundColor = color(m.kind)
            var body = clip(m.text ?? "", maxTextChars)
            if m.truncated == true { body += " (shortened)" }
            budget -= body.count + head.count
            var b = AttributedString(body + "\n\n")
            b.font = .system(size: 12, design: m.kind == SquadronMessageKindVocab.toolCall.rawValue
                             || m.kind == SquadronMessageKindVocab.toolResult.rawValue ? .monospaced : .default)
            out += h
            out += b
        }
        return out
    }
}

/// Runs the verb off the main thread and publishes the finished document.
@MainActor
final class SquadronMemberMessagesModel: ObservableObject {
    enum Phase: Equatable { case loading, empty(String), failed(String), ready }
    @Published private(set) var phase: Phase = .loading
    @Published private(set) var document = AttributedString()

    func load(commandemPath: String?, project: String, squadron: String, member: String) async {
        phase = .loading
        let args = ["squadron", "messages", project, squadron, "--as", member, "--json"]
        let r = await CommandemExec.capture(commandemPath: commandemPath, args, timeout: 20)
        guard r.ok else {
            phase = .failed("Could not read the messages.")
            return
        }
        apply(output: r.output)
    }

    func apply(output: String) {
        guard let result = SquadronMessagesDoc.decode(output) else {
            phase = .failed("The messages were not readable.")
            return
        }
        if let reason = result.reason, !reason.isEmpty {
            phase = .empty("No messages shown (\(reason)).")
        } else if result.messages.isEmpty {
            phase = .empty("No messages yet.")
        } else {
            document = SquadronMessagesDoc.build(result)
            phase = .ready
        }
    }
}

struct SquadronMemberMessagesView: View {
    @ObservedObject var model: SquadronMemberMessagesModel
    let title: String
    @Environment(\.overviewAppearance) private var appearance

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            Text(title).font(.system(size: 13, weight: .semibold))
            switch model.phase {
            case .loading:
                Text("Loading messages").font(.system(size: 12)).foregroundStyle(appearance.secondary)
            case .empty(let why), .failed(let why):
                Text(why).font(.system(size: 12)).foregroundStyle(appearance.secondary)
                    .accessibilityIdentifier("bridge.squadron.messages.reason")
            case .ready:
                ScrollView {
                    Text(model.document)
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                .accessibilityIdentifier("bridge.squadron.messages.document")
            }
            Spacer(minLength: 0)
        }
        .padding(Space.md)
    }
}

/// The sheet a member row opens. Owns its model; the read starts when it shows.
struct SquadronMemberMessagesSheet: View {
    let project: String
    let squadron: String
    let member: String
    let title: String
    @Environment(\.squadronExpandedHost) private var host
    @Environment(\.dismiss) private var dismiss
    @StateObject private var model = SquadronMemberMessagesModel()

    var body: some View {
        VStack(alignment: .trailing, spacing: 0) {
            SquadronMemberMessagesView(model: model, title: title)
            Button("Close") { dismiss() }.padding(Space.md)
        }
        .frame(minWidth: 560, minHeight: 440)
        .task { await model.load(commandemPath: host.commandemPath, project: project, squadron: squadron, member: member) }
    }
}
