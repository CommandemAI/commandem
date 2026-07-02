import SwiftUI

// ChatSuggestionBar renders tap-to-insert "next message" chips above the chat
// composer. It is pure transport + presentation: the Go core owns the logic
// (`polaris suggest <project> --json`), which derives suggestions from the
// project's OWN tracked Claude conversations -- relevant/frequent/recent prior
// prompts by default (free), or model-synthesized ones on the ✨ button
// (opt-in). Tapping a chip loads its full text into the composer draft.
//
// Deliberately dumb, like every menubar surface: no ranking, no session
// parsing, no model choice Swift-side.
struct ChatSuggestion: Decodable, Identifiable, Hashable {
    let text: String
    let source: String        // "history" | "generated"
    let reason: String?

    var id: String { source + "\t" + text }
    var isGenerated: Bool { source == "generated" }
}

struct ChatSuggestionBar: View {
    let project: String
    let polarisPath: String?
    // The composer is empty: chips only show then, so tapping one can't clobber
    // text the user is mid-typing. The view stays MOUNTED across typing (the
    // parent renders it unconditionally) so its load .task isn't torn down.
    let visible: Bool
    let onPick: (String) -> Void

    @State private var suggestions: [ChatSuggestion] = []
    @State private var generating = false

    var body: some View {
        Group {
            if visible && (!suggestions.isEmpty || generating) {
                content
            }
        }
        .task(id: project) { await load(generate: false) }
    }

    private var content: some View {
        HStack(spacing: 6) {
            Image(systemName: "sparkles")
                .font(.caption2)
                .foregroundStyle(.secondary)
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 6) {
                    ForEach(suggestions) { s in
                        Button { onPick(s.text) } label: { chip(s) }
                            .buttonStyle(.plain)
                            .help(chipHelp(s))
                    }
                }
                .padding(.vertical, 1)
            }
            Button { Task { await load(generate: true) } } label: {
                if generating {
                    ProgressView().controlSize(.small)
                } else {
                    Image(systemName: "wand.and.stars")
                }
            }
            .buttonStyle(.borderless)
            .disabled(generating)
            .help("Suggest fresh messages from recent context (uses a local model if configured)")
        }
        .padding(.horizontal, 12)
        .padding(.bottom, 3)
    }

    private func chip(_ s: ChatSuggestion) -> some View {
        Text(s.text)
            .font(.caption)
            .lineLimit(1)
            .truncationMode(.tail)
            .frame(maxWidth: 260, alignment: .leading)
            .padding(.horizontal, 10)
            .padding(.vertical, 5)
            .background(
                Capsule().fill(Color.secondary.opacity(s.isGenerated ? 0.16 : 0.08))
            )
            .overlay(
                Capsule().strokeBorder(
                    (s.isGenerated ? StatusPalette.info : Color.secondary).opacity(0.25))
            )
            .foregroundStyle(.primary)
    }

    private func chipHelp(_ s: ChatSuggestion) -> String {
        if let r = s.reason, !r.isEmpty {
            return s.isGenerated ? "AI-suggested: \(s.text)" : "\(r): \(s.text)"
        }
        return s.text
    }

    private func load(generate: Bool) async {
        if generate { generating = true }
        defer { if generate { generating = false } }
        var args = ["suggest", project, "--json", "-n", "6"]
        if generate { args.append("--generate") }
        let r = await PolarisExec.capture(polarisPath: polarisPath, args)
        guard r.ok, let data = r.output.data(using: .utf8),
              let env = try? JSONDecoder().decode(SuggestEnvelope.self, from: data)
        else {
            // On a generate failure, keep whatever history chips were showing.
            return
        }
        suggestions = env.suggestions
    }

    private struct SuggestEnvelope: Decodable { let suggestions: [ChatSuggestion] }
}
