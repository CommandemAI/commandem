#if DEBUG
import AppKit
import SwiftUI

enum ChatModelBulkSnapshotCatalog {
    static let cases = ["notice", "status", "status-skipped"]
    static var names: [String] {
        cases.flatMap { name in ["light", "dark"].map { "model-bulk-\(name)-\($0).png" } }
    }
}

extension Snapshot {
    /// Synthetic data only: the real picker row with the real notice and
    /// confirmation views composed beneath it (the picker itself shows them
    /// from live catalog state, which a harness must not read).
    static func renderModelBulkSamples(into dir: String) {
        for dark in [false, true] {
            for name in ChatModelBulkSnapshotCatalog.cases {
                shot("model-bulk-\(name)-\(dark ? "dark" : "light")", into: dir,
                     size: CGSize(width: 520, height: 150)) {
                    VStack(alignment: .leading, spacing: 4) {
                        ChatProviderPicker(agent: .constant("claude"), model: .constant("opus"))
                        switch name {
                        case "notice":
                            NewModelNoticeRow(agent: "Claude", model: "Fable 5", onUse: {}, onDismiss: {})
                        case "status":
                            BulkStatusLine(text: "Opus is now used by 5 Claude chats and by new Claude chats.")
                        default:
                            BulkStatusLine(text: "Opus is now used by 4 Claude chats; 2 skipped because their account does not list it.")
                        }
                        Spacer(minLength: 0)
                    }
                    .padding(8)
                    .preferredColorScheme(dark ? .dark : .light)
                }
            }
        }
    }
}
#endif
