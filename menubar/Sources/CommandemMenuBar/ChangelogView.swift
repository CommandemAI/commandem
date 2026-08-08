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
                MarkdownText(text: text)
                    .padding()
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .task { text = Self.loadText() }
        }
        .frame(minWidth: 560, idealWidth: 660, minHeight: 460, idealHeight: 620)
    }
}
