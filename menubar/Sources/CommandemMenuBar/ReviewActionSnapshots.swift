#if DEBUG
import SwiftUI

extension Snapshot {
    /// COMMANDEM_SNAPSHOT_ONLY=review-action: the Review action surface as it
    /// appears in the Review pane's action row, light and dark.
    static func renderReviewActionSamples(into dir: String) {
        for (suffix, dark) in [("light", false), ("dark", true)] {
            shot("review-action-\(suffix)", into: dir, size: CGSize(width: 640, height: 70)) {
                HStack(spacing: 8) {
                    Button("Show raw diff") {}
                    Button("Review in chat") {}
                    Button(ReviewAction.buttonTitle) {}
                        .help(ReviewAction.help)
                    Spacer()
                }
                .buttonStyle(.bordered)
                .controlSize(.small)
                .padding(12)
                .frame(width: 620, alignment: .leading)
                .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }
}
#endif
