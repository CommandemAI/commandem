#if DEBUG
import AppKit
import SwiftUI

extension Snapshot {
    /// The selected-account caption in the account dialog at its narrowest
    /// (the dialog is a fixed 600pt sheet; Settings itself never goes below
    /// 580pt). Fixture accounts only, nothing reads the real registry.
    /// The cases also show the sign-in instruction line and the "Locally
    /// reviews under-specified drafts" note, which the same squeeze used to
    /// cut to one line. `COMMANDEM_SNAPSHOT_ONLY=account-caption` renders just these.
    static func renderAccountCaptionSamples(into dir: String) {
        let cases: [(String, String, CGFloat, String)] = [
            ("claude", "work", 820, ""), ("claude", "work", 560, "-short"), ("codex", "work", 820, ""), ("claude", "work", 1500, "-tall"), ("codex", "work", 1500, "-tall"),
            ("antigravity", "work-agy", 820, ""), ("acp:copilot", "work", 820, ""),
        ]
        defer { ProviderAccountView.viewportCap = 560 }
        for (provider, selected, height, tag) in cases {
            // The "-tall" cases lift the cap so the PNG shows every line, scrolled or not.
            ProviderAccountView.viewportCap = tag == "-tall" ? 1400 : 560
            for dark in [false, true] {
                let safe = provider.replacingOccurrences(of: ":", with: "-")
                shot("account-caption-\(safe)\(tag)-\(dark ? "dark" : "light")", into: dir,
                     size: CGSize(width: 580, height: height)) {
                    ProviderAccountView(accountFixtureProvider: provider,
                                        accounts: ["default", selected], selected: selected)
                        .background(Color(nsColor: .windowBackgroundColor))
                        .preferredColorScheme(dark ? .dark : .light)
                }
            }
        }
    }
}
#endif
