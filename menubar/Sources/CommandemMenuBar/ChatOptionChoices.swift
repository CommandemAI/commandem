import SwiftUI

/// Actions an options fence needs, threaded from the chat pane. Plain
/// closures (no hot reads): the same two the document renderer's links reach.
struct ChatOptionActions {
    /// Single choice tapped: load its text into the composer (never sends).
    var load: (String) -> Void
    /// Multi block's checked set changed (every toggle, and the send tap).
    var selectionChanged: (([String]) -> Void)?
}

/// SwiftUI twin of `TranscriptDoc.optionChips` for the ordinary row path
/// (short chats and the live tail), which used to route an ```options fence
/// to CodeBlockView (a code card titled OPTIONS). It reuses the document's
/// parser (`optionLines`), payload registry and checked-set
/// (`toggleOption` / `optionIsChecked` / `checkedOptionTexts` /
/// `clearOptionChecks`), so checks carry across renderers and every message
/// is actionable, exactly as in the document (which has no latest-only gate).
/// Parsed once in init; the only state is a tick that re-reads the static
/// checked set after a toggle, so a toggle re-renders this leaf only.
struct ChatOptionChoices: View {
    @Environment(\.renderContext) private var renderContext
    let multi: Bool
    let actions: ChatOptionActions
    private let options: [String]
    private let ids: [Int]
    @State private var tick = 0

    /// Test seam (the bodyEvalProbe pattern): reports each body eval that
    /// actually rendered choices (multi flag + parsed options).
    nonisolated(unsafe) static var renderProbe: ((Bool, [String]) -> Void)?

    /// Pure action cores, shared by the buttons and the tests.
    static func toggle(ids: [Int], index: Int, actions: ChatOptionActions) {
        TranscriptDoc.toggleOption(ids[index])
        actions.selectionChanged?(TranscriptDoc.checkedOptionTexts(
            blockSpec: ids.map(String.init).joined(separator: ",")))
    }
    @discardableResult
    static func send(ids: [Int], actions: ChatOptionActions) -> Bool {
        let picked = TranscriptDoc.checkedOptionTexts(
            blockSpec: ids.map(String.init).joined(separator: ","))
        guard !picked.isEmpty else { return false }
        actions.selectionChanged?(picked)
        TranscriptDoc.clearOptionChecks()
        return true
    }

    init(body: String, multi: Bool, actions: ChatOptionActions) {
        self.multi = multi
        self.actions = actions
        let opts = TranscriptDoc.optionLines(body)
        self.options = opts
        self.ids = opts.map { TranscriptDoc.registerCopyPayload($0) }
    }

    var body: some View {
        let _ = RenderWatch.tick("ChatOptionChoices", context: renderContext)
        let _ = tick
        let _ = Self.renderProbe?(multi, options)
        if !options.isEmpty {
            let n = ids.filter { TranscriptDoc.optionIsChecked($0) }.count
            VStack(alignment: .leading, spacing: Space.xs) {
                Text(multi ? "Pick any  \u{00B7}  tap a box to check, then send"
                           : "Pick one  \u{00B7}  tap a choice to load it")
                    .font(.system(size: 10, weight: .semibold))
                    .foregroundStyle(.secondary)
                ForEach(Array(options.enumerated()), id: \.offset) { i, o in
                    Button {
                        if multi {
                            Self.toggle(ids: ids, index: i, actions: actions)
                            tick += 1
                        } else {
                            actions.load(o)
                        }
                    } label: {
                        HStack(alignment: .firstTextBaseline, spacing: 6) {
                            Text(multi ? (TranscriptDoc.optionIsChecked(ids[i]) ? "\u{2611}" : "\u{2610}")
                                       : "\(i + 1).")
                                .font(.system(size: 12, weight: .bold).monospacedDigit())
                            Text(o).multilineTextAlignment(.leading)
                            Spacer(minLength: 0)
                            if !multi { Text("\u{203A}").fontWeight(.semibold) }
                        }
                        .foregroundStyle(Color.accentColor)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityIdentifier(multi ? "option-toggle-\(i)" : "option-\(i)")
                }
                if multi {
                    Button {
                        if Self.send(ids: ids, actions: actions) { tick += 1 }
                    } label: {
                        Text(n > 0 ? "\u{2191} Send \(n) selected" : "\u{2191} check one or more")
                            .font(.system(size: 11.5, weight: n > 0 ? .bold : .semibold))
                            .foregroundStyle(n > 0 ? Color.white : Color.secondary)
                            .padding(.horizontal, 8).padding(.vertical, 3)
                            .background(n > 0 ? Color.accentColor : Color.secondary.opacity(0.2),
                                        in: Capsule())
                    }
                    .buttonStyle(.plain)
                    .disabled(n == 0)
                    .accessibilityIdentifier("option-send")
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }
}
