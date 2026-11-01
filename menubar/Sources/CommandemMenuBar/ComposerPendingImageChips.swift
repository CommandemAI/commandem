import AppKit
import SwiftUI

/// Existing pending-image row, isolated without pane tasks or provider work.
@MainActor
struct ComposerPendingImageChips: View {
    let chat: CommandemChat
    let namespace: String

    var body: some View {
        if !chat.pendingImages.isEmpty {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: Space.sm) {
                    ForEach(Array(chat.pendingImages.enumerated()),
                            id: \.offset) { idx, b64 in
                        if let data = Data(base64Encoded: b64),
                           let img = NSImage(data: data) {
                            ZStack(alignment: .topTrailing) {
                                Image(nsImage: img)
                                    .resizable().scaledToFill()
                                    .frame(width: 56, height: 56)
                                    .clipShape(RoundedRectangle(cornerRadius: Radius.sm))
                                Button {
                                    chat.pendingImages.remove(at: idx)
                                } label: {
                                    Image(systemName: "xmark.circle.fill")
                                        .font(.caption)
                                }
                                .buttonStyle(.plain)
                                .offset(x: 4, y: -4)
                                .accessibilityLabel("Remove image \(idx + 1)")
                            }
                        }
                    }
                    Text("\(chat.pendingImages.count) image\(chat.pendingImages.count == 1 ? "" : "s")")
                        .font(.caption).foregroundStyle(.secondary)
                    Button("Clear all") { chat.pendingImages.removeAll() }
                        .font(.caption)
                }
                .padding(.horizontal, Space.sm)
            }
            // Same class as ChipScrollRow (ChipRowHeightTests): an unpinned
            // horizontal ScrollView takes vertical space it is offered, so
            // attaching an image would open an empty band in the pane.
            .fixedSize(horizontal: false, vertical: true)
            .padding(.top, 6)
        }
    }
}
