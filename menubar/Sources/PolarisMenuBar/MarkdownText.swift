import SwiftUI

// MarkdownText renders an assistant/user chat message with enough
// markdown to be readable for coding work: fenced ``` code blocks as
// monospaced, scrollable panels, and inline markdown (bold, italic,
// `code`, links) for the prose between them. Deliberately lightweight
// — SwiftUI's Text can't render block-level markdown (lists/headings
// structurally), so prose uses inline parsing with whitespace
// preserved, which keeps newlines and reads correctly without a
// heavyweight markdown engine (no dependency, doctrine intact).
struct MarkdownText: View {
    let text: String

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            ForEach(Array(segments().enumerated()), id: \.offset) { _, seg in
                switch seg {
                case .prose(let s):
                    Text(inlineMarkdown(s))
                        .textSelection(.enabled)
                        .fixedSize(horizontal: false, vertical: true)
                case .code(let s):
                    ScrollView(.horizontal, showsIndicators: false) {
                        Text(s)
                            .font(.system(.callout, design: .monospaced))
                            .textSelection(.enabled)
                            .padding(8)
                    }
                    .background(Color.black.opacity(0.20),
                                in: RoundedRectangle(cornerRadius: 6))
                }
            }
        }
    }

    private enum Segment {
        case prose(String)
        case code(String)
    }

    // segments splits on lines that are exactly a ``` fence (optionally
    // with a language after it). Unterminated fences are still rendered
    // as code so a streaming-in-progress block looks right.
    private func segments() -> [Segment] {
        let lines = text.components(separatedBy: "\n")
        var out: [Segment] = []
        var buf: [String] = []
        var inCode = false

        func flush() {
            guard !buf.isEmpty else { return }
            let joined = buf.joined(separator: "\n")
            if inCode {
                out.append(.code(joined))
            } else if !joined.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                out.append(.prose(joined))
            }
            buf = []
        }

        for line in lines {
            if line.trimmingCharacters(in: .whitespaces).hasPrefix("```") {
                flush()
                inCode.toggle()
                continue
            }
            buf.append(line)
        }
        flush()
        return out
    }

    private func inlineMarkdown(_ s: String) -> AttributedString {
        let opts = AttributedString.MarkdownParsingOptions(
            interpretedSyntax: .inlineOnlyPreservingWhitespace,
            failurePolicy: .returnPartiallyParsedIfPossible)
        if let a = try? AttributedString(markdown: s, options: opts) {
            return a
        }
        return AttributedString(s)
    }
}
