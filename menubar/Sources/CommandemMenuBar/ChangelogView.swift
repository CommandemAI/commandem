import AppRelaunch
import SwiftUI

// The in-app changelog: OPT-IN reading. A "What's new" button rides the update
// banner (and only there) -- users who want release notes get them in one
// click, and nobody is ever forced through them to relaunch. Content is the
// repo's CHANGELOG.md, bundled into Contents/Resources at build time.
struct ChangelogView: View {
    @Environment(\.dismiss) private var dismiss

    // Audit #18: this was a COMPUTED var doing Bundle lookup + a file read
    // from body -- IO in a render path (the doctrine violation the sweep
    // flagged). Loaded once in .task; size bounded by MarkdownText's cap.
    @State private var text = ""

    /// "v1.1.0 (build 8 Aug, 06:13)" -- version from the bundle, timestamp
    /// from the installed executable's mtime (the same value the staleness
    /// watch compares, so the two can never disagree).
    private static var buildLine: String {
        let info = Bundle.main.infoDictionary
        let short = info?["CFBundleShortVersionString"] as? String
        let build = info?["CFBundleVersion"] as? String
        var parts: [String] = []
        if let short, !short.isEmpty { parts.append("v" + short) }
        else if let build, !build.isEmpty { parts.append("build " + build) }
        if let d = AppRelaunch.installedBuildDate() {
            let f = DateFormatter()
            f.dateFormat = "d MMM, HH:mm"
            parts.append("(installed " + f.string(from: d) + ")")
        }
        return parts.joined(separator: " ")
    }

    private static func loadText() -> String {
        guard let url = Bundle.main.url(forResource: "CHANGELOG", withExtension: "md"),
              let s = try? String(contentsOf: url, encoding: .utf8) else {
            return "_This build carries no bundled changelog._"
        }
        return s
    }

    var body: some View {
        VStack(spacing: 0) {
            HStack(alignment: .firstTextBaseline) {
                Label("What's new", systemImage: "sparkles").font(.title3.bold())
                // WHICH build, and from when. The notes alone never answered
                // the question actually being asked at this moment -- "what am
                // I running, and what am I about to move to?" -- and the
                // bundled CHANGELOG.md carries only an [Unreleased] heading
                // with no version or date. These are DERIVED from the running
                // process and the bundle on disk, so they cannot go stale the
                // way a hand-maintained heading does.
                Text(Self.buildLine)
                    .font(.caption).foregroundStyle(.secondary)
                    .textSelection(.enabled)
                Spacer()
                Button("Done") { dismiss() }.keyboardShortcut(.cancelAction)
            }
            .padding()
            Divider()
            ScrollView {
                // The changelog is headings + long bullets, rendered ONCE in a
                // sheet -- so it uses its OWN renderer with a TRUE hanging indent
                // (top-aligned marker + wrapping body column) rather than the
                // chat's perf-merged MarkdownText, whose one-Text lists let a
                // long bullet's wrapped lines fall flush-left and blur into the
                // next ("the What's-new sheet is illegible"). SwiftUI Text
                // ignores NSParagraphStyle.headIndent, so a layout is the only
                // fix -- affordable here because it is not a scrolled hot path.
                ChangelogMarkdown(text: text)
                    .padding()
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .task { text = Self.loadText() }
        }
        .frame(minWidth: 560, idealWidth: 660, minHeight: 460, idealHeight: 620)
    }
}

// ChangelogMarkdown: a small, legible renderer for the release notes. It covers
// exactly what CHANGELOG.md uses -- ATX headings, `-`/`*` bullets (with a TRUE
// hanging indent), fenced code, blanks, and paragraphs -- reusing
// MarkdownText.inlineMarkdown for inline bold/italic/`code`. Not a general
// markdown engine; the chat keeps MarkdownText.
struct ChangelogMarkdown: View {
    let text: String

    private enum Row: Identifiable {
        case heading(level: Int, String)
        case bullet(indent: Int, String)
        case code(String)
        case para(String)
        case gap
        var id: String { UUID().uuidString }
    }

    private var rows: [Row] {
        var out: [Row] = []
        var inCode = false
        var code: [String] = []
        for raw in text.components(separatedBy: "\n") {
            let line = raw
            let trimmed = line.trimmingCharacters(in: .whitespaces)
            if trimmed.hasPrefix("```") {
                if inCode { out.append(.code(code.joined(separator: "\n"))); code = [] }
                inCode.toggle()
                continue
            }
            if inCode { code.append(line); continue }
            if trimmed.isEmpty { out.append(.gap); continue }
            if let h = trimmed.range(of: #"^#{1,6}\s"#, options: .regularExpression) {
                let level = trimmed.distance(from: trimmed.startIndex, to: h.upperBound) - 1
                out.append(.heading(level: level, String(trimmed[h.upperBound...])))
                continue
            }
            if trimmed.hasPrefix("- ") || trimmed.hasPrefix("* ") {
                let indent = (line.prefix(while: { $0 == " " }).count) / 2
                out.append(.bullet(indent: indent, String(trimmed.dropFirst(2))))
                continue
            }
            out.append(.para(trimmed))
        }
        if inCode, !code.isEmpty { out.append(.code(code.joined(separator: "\n"))) }
        return out
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 5) {
            ForEach(rows) { row in
                switch row {
                case .heading(let level, let s):
                    Text(MarkdownText.inlineMarkdown(s))
                        .font(.system(size: [1: 22, 2: 18, 3: 15][level] ?? 14, weight: .bold))
                        .padding(.top, level <= 2 ? 8 : 4)
                case .bullet(let indent, let s):
                    HStack(alignment: .top, spacing: 6) {
                        Text("•").foregroundStyle(.secondary)
                        Text(MarkdownText.inlineMarkdown(s))
                            .fixedSize(horizontal: false, vertical: true)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .textSelection(.enabled)
                    }
                    .padding(.leading, CGFloat(indent) * 16)
                case .code(let s):
                    Text(s).font(.system(.caption, design: .monospaced))
                        .padding(8)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .themedSurface(.inset, fallback: Color.secondary.opacity(0.08),
                                       in: RoundedRectangle(cornerRadius: 6))
                        .textSelection(.enabled)
                case .para(let s):
                    Text(MarkdownText.inlineMarkdown(s))
                        .fixedSize(horizontal: false, vertical: true)
                        .textSelection(.enabled)
                case .gap:
                    Spacer().frame(height: 2)
                }
            }
        }
    }
}
