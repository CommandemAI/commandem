#if DEBUG
import AppKit
import SwiftUI

extension Snapshot {
    /// COMMANDEM_SNAPSHOT_ONLY=reload-reopen-menu: the File "Reopen Closed Tab"
    /// item and the chat tab menu, drawn from the real titles (a native NSMenu
    /// does not render off-screen). An expected item that is missing shows as a
    /// red row; a declared not-built-yet item shows as a grey pending row.
    static func renderReloadReopenMenuSamples(into dir: String) {
        let present = ReloadReopenMenu.presentTitles()
        let verdict = ReloadReopenMenu.evaluate(present: present)
        for (suffix, dark) in [("light", false), ("dark", true)] {
            shot("reload-reopen-menu-\(suffix)", into: dir, size: CGSize(width: 320, height: 330)) {
                VStack(alignment: .leading, spacing: 6) {
                    Text("File and tab menu items").font(.caption).foregroundStyle(.secondary)
                    ForEach(present, id: \.self) { Text($0).font(.callout) }
                    Divider()
                    ForEach(verdict.pending, id: \.self) {
                        Text("\($0) (not built yet)").font(.callout).foregroundStyle(.secondary)
                    }
                    ForEach(verdict.missing, id: \.self) {
                        Text("MISSING: \($0)").font(.callout.bold()).foregroundStyle(.red)
                    }
                }
                .padding(12)
                .frame(width: 300, alignment: .leading)
                .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }
}
#endif
