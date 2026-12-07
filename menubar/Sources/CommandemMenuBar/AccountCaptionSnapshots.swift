#if DEBUG
import AppKit
import SwiftUI

extension Snapshot {
    /// The selected-account caption in the account dialog at its narrowest
    /// (the dialog is a fixed 600pt sheet; Settings itself never goes below
    /// 580pt). Fixture accounts only, nothing reads the real registry.
    /// `COMMANDEM_SNAPSHOT_ONLY=account-caption` renders just these.
    static func renderAccountCaptionSamples(into dir: String) {
        for (provider, selected) in [("claude", "work"), ("antigravity", "work-agy"), ("acp:copilot", "work")] {
            for dark in [false, true] {
                let safe = provider.replacingOccurrences(of: ":", with: "-")
                shot("account-caption-\(safe)-\(dark ? "dark" : "light")", into: dir,
                     size: CGSize(width: 580, height: 820)) {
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
