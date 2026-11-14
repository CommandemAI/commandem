import CommandemRelaunch
import SwiftUI

struct BuildChangeLedger: Decodable, Equatable {
    struct Change: Decodable, Equatable {
        let build: Int
        let commit: String
        let kind: String
        let scope: String?
        let breaking: Bool
        let summary: String
    }

    let schema: Int
    let baseTag: String
    let targetCommit: String
    let targetBuild: Int
    let changes: [Change]

    enum CodingKeys: String, CodingKey {
        case schema, changes
        case baseTag = "base_tag"
        case targetCommit = "target_commit"
        case targetBuild = "target_build"
    }
}

struct ChangelogPresentation: Equatable {
    let buildLine: String
    let contextLine: String
    let markdown: String

    static func make(ledger: BuildChangeLedger,
                     runningVersion: String?, runningBuild: Int?,
                     targetVersion: String?, targetBuild: Int,
                     installedAt: Date?, limit: Int = 40) -> Self {
        let updating = runningBuild.map { targetBuild > $0 } ?? false
        let eligible = ledger.changes.filter { change in
            guard change.build <= targetBuild else { return false }
            if let runningBuild {
                return updating ? change.build > runningBuild : change.build == targetBuild
            }
            return true
        }
        let newest = eligible.reversed()
        let shown = Array(newest.prefix(limit))

        let buildLine = identityLine(runningVersion: runningVersion,
                                     runningBuild: runningBuild,
                                     targetVersion: targetVersion,
                                     targetBuild: targetBuild,
                                     installedAt: installedAt)
        let noun = eligible.count == 1 ? "change" : "changes"
        let context: String
        if eligible.isEmpty {
            context = updating
                ? "No app or CLI behavior changes were recorded for this update. It contains documentation or internal maintenance."
                : "No app or CLI behavior changes were recorded for this build."
        } else if eligible.count > shown.count {
            context = "Showing \(shown.count) of \(eligible.count) notable \(noun) " +
                (updating ? "in the installed update." : "in this build.")
        } else {
            context = "\(eligible.count) notable \(noun) " +
                (updating ? "in the installed update." : "in this build.")
        }

        let sections: [(String, String)] = [
            ("Added", "feat"), ("Fixed", "fix"), ("Performance", "perf")
        ]
        var lines: [String] = []
        for (title, kind) in sections {
            let matches = shown.filter { $0.kind == kind }
            guard !matches.isEmpty else { continue }
            lines.append("## \(title)")
            lines.append("")
            for change in matches {
                let scope = change.scope.map {
                    "**" + $0.replacingOccurrences(of: "-", with: " ").capitalized + ":** "
                } ?? ""
                let breaking = change.breaking ? "**Breaking:** " : ""
                lines.append("- \(breaking)\(scope)\(change.summary)")
            }
            lines.append("")
        }
        if lines.isEmpty {
            lines = ["_No behavior changes to list._"]
        }
        return .init(buildLine: buildLine, contextLine: context,
                     markdown: lines.joined(separator: "\n"))
    }

    private static func identityLine(runningVersion: String?, runningBuild: Int?,
                                     targetVersion: String?, targetBuild: Int,
                                     installedAt: Date?) -> String {
        let running = versionBuild(version: runningVersion, build: runningBuild)
        let target = versionBuild(version: targetVersion, build: targetBuild)
        var line = runningBuild != nil && runningBuild != targetBuild
            ? "\(running) → \(target)" : target
        if let installedAt {
            let formatter = DateFormatter()
            formatter.dateFormat = "d MMM, HH:mm"
            line += " · installed " + formatter.string(from: installedAt)
        }
        return line
    }

    private static func versionBuild(version: String?, build: Int?) -> String {
        var parts: [String] = []
        if let version, !version.isEmpty { parts.append("v" + version) }
        if let build { parts.append("build \(build)") }
        return parts.isEmpty ? "unknown build" : parts.joined(separator: " · ")
    }
}

// The in-app changelog is opt-in from the update banner. The installed bundle
// carries a generated ledger keyed by build ordinal, so an old running process
// shows only what the update on disk adds rather than the entire hand-maintained
// changelog since the last release.
struct ChangelogView: View {
    @Environment(\.dismiss) private var dismiss
    @State private var presentation: ChangelogPresentation?

    init(presentation: ChangelogPresentation? = nil) {
        _presentation = State(initialValue: presentation)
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
                Text(presentation?.buildLine ?? "Reading installed build…")
                    .font(.caption).foregroundStyle(.secondary)
                    .textSelection(.enabled)
                Spacer()
                Button("Done") { dismiss() }.keyboardShortcut(.cancelAction)
            }
            .padding()
            Divider()
            ScrollView {
                Text(presentation?.contextLine ?? "Comparing the running and installed builds…")
                    .font(.callout)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding([.horizontal, .top])
                // The changelog is headings + long bullets, rendered ONCE in a
                // sheet -- so it uses its OWN renderer with a TRUE hanging indent
                // (top-aligned marker + wrapping body column) rather than the
                // chat's perf-merged MarkdownText, whose one-Text lists let a
                // long bullet's wrapped lines fall flush-left and blur into the
                // next ("the What's-new sheet is illegible"). SwiftUI Text
                // ignores NSParagraphStyle.headIndent, so a layout is the only
                // fix -- affordable here because it is not a scrolled hot path.
                ChangelogMarkdown(text: presentation?.markdown ?? "")
                    .padding()
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .task {
                if presentation == nil { presentation = Self.loadPresentation() }
            }
        }
        .frame(minWidth: 560, idealWidth: 660, minHeight: 460, idealHeight: 620)
    }

    private static func loadPresentation() -> ChangelogPresentation {
        let runningInfo = Bundle.main.infoDictionary ?? [:]
        let runningVersion = runningInfo["CFBundleShortVersionString"] as? String
        let runningBuild = Int(runningInfo["CFBundleVersion"] as? String ?? "")

        let installed = URL(fileURLWithPath: "/Applications/Commandem.app")
        let installedInfo = loadInfo(installed.appendingPathComponent("Contents/Info.plist"))
        let targetVersion = installedInfo?["CFBundleShortVersionString"] as? String ?? runningVersion
        let targetBuild = Int(installedInfo?["CFBundleVersion"] as? String ?? "") ?? runningBuild ?? 0
        let targetCommit = installedInfo?["CommandemGitCommit"] as? String
        let installedAt = CommandemRelaunch.installedBuildDate()

        let installedLedger = installed.appendingPathComponent("Contents/Resources/BuildChanges.json")
        let runningLedger = Bundle.main.url(forResource: "BuildChanges", withExtension: "json")
        let ledgerURL = FileManager.default.fileExists(atPath: installedLedger.path)
            ? installedLedger : runningLedger
        if let ledgerURL, let data = try? Data(contentsOf: ledgerURL),
           let ledger = try? JSONDecoder().decode(BuildChangeLedger.self, from: data),
           ledger.schema == 1, ledger.targetBuild == targetBuild,
           targetCommit == nil || ledger.targetCommit == targetCommit {
            return .make(ledger: ledger,
                         runningVersion: runningVersion, runningBuild: runningBuild,
                         targetVersion: targetVersion, targetBuild: targetBuild,
                         installedAt: installedAt)
        }

        // Old installed builds have no ledger. Keep their bundled release notes
        // available, but label the limitation rather than presenting them as an
        // exact running-to-installed delta.
        let fallbackURL = installed.appendingPathComponent("Contents/Resources/CHANGELOG.md")
        let fallback = (try? String(contentsOf: fallbackURL, encoding: .utf8))
            ?? "_This build carries no bundled release notes._"
        let line = ChangelogPresentation.make(
            ledger: .init(schema: 1, baseTag: "", targetCommit: "",
                          targetBuild: targetBuild, changes: []),
            runningVersion: runningVersion, runningBuild: runningBuild,
            targetVersion: targetVersion, targetBuild: targetBuild,
            installedAt: installedAt).buildLine
        return .init(buildLine: line,
                     contextLine: "Exact build-to-build notes are unavailable for this older bundle; showing its release notes.",
                     markdown: fallback)
    }

    private static func loadInfo(_ url: URL) -> [String: Any]? {
        guard let data = try? Data(contentsOf: url),
              let value = try? PropertyListSerialization.propertyList(from: data, format: nil)
        else { return nil }
        return value as? [String: Any]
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
        // Links in the bundled notes go through LinkOpen's one decision.
        .linkOpenRouted()
    }
}
