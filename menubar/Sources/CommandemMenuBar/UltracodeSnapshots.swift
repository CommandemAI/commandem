#if DEBUG
import SwiftUI

extension Snapshot {
    /// COMMANDEM_SNAPSHOT_ONLY=ultracode-chip: the Ultracode mode chip in a
    /// composer-header-like row, light and dark.
    static func renderUltracodeChipSamples(into dir: String) {
        for (suffix, dark) in [("light", false), ("dark", true)] {
            shot("ultracode-chip-\(suffix)", into: dir, size: CGSize(width: 420, height: 60)) {
                HStack(spacing: 6) {
                    Text(ChatAgentPrefs.label("claude")).font(.caption)
                    UltracodeChip()
                    Text(UltracodeKeyword.menuTitle).font(.caption2).foregroundStyle(.secondary)
                }
                .padding(12)
                .frame(width: 400, alignment: .leading)
                .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }
}
#endif
