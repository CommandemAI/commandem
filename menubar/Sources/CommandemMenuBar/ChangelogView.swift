import SwiftUI

// The in-app changelog: OPT-IN reading. A "What's new" button rides the update
// banner (and only there) -- users who want release notes get them in one
// click, and nobody is ever forced through them to relaunch. Content is the
// repo's CHANGELOG.md, bundled into Contents/Resources at build time.
struct ChangelogView: View {
    @Environment(\.dismiss) private var dismiss

    private var text: String {
        guard let url = Bundle.main.url(forResource: "CHANGELOG", withExtension: "md"),
              let s = try? String(contentsOf: url, encoding: .utf8) else {
            return "_This build carries no bundled changelog._"
        }
        return s
    }

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                Label("What's new", systemImage: "sparkles").font(.title3.bold())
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
        }
        .frame(minWidth: 560, idealWidth: 660, minHeight: 460, idealHeight: 620)
    }
}
