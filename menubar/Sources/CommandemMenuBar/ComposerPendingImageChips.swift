import AppKit
import SwiftUI

/// Existing pending-image row, isolated without pane tasks or provider work.
@MainActor
struct ComposerPendingImageChips: View {
    let chat: CommandemChat
    let namespace: String
    @State private var menuPresentation = ComposerAttachmentPresentation()
    #if DEBUG
    var builderProbe: ComposerAttachmentBuilderProbe? = nil
    #endif

    private func lifetimeObserver(intent: ComposerAttachmentRenderIntent, epoch: UUID, scope: ComposerAttachmentScope) -> ComposerAttachmentLifetimeObserver {
        var observer = ComposerAttachmentLifetimeObserver(presentation: menuPresentation,
            chat: chat, namespace: namespace, epoch: epoch, scope: scope, intent: intent)
        #if DEBUG
        observer.builderProbe = builderProbe
        #endif
        return observer
    }

    var body: some View {
        if !chat.pendingImages.isEmpty {
            let epoch = chat.pendingImagesMenuEpoch
            let scope = chat.composerAttachmentScope(namespace: namespace)
            let intent = menuPresentation.renderIntent(chat: chat, namespace: namespace,
                epoch: epoch, scope: scope)
            let clearAll = { chat.pendingImages.removeAll() }
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: Space.sm) {
                    ForEach(Array(chat.pendingImages.enumerated()),
                            id: \.offset) { idx, b64 in
                        if let data = Data(base64Encoded: b64),
                           let img = NSImage(data: data) {
                            let remove: () -> Void = { chat.pendingImages.remove(at: idx) }
                            ZStack(alignment: .topTrailing) {
                                Image(nsImage: img)
                                    .resizable().scaledToFill()
                                    .frame(width: 56, height: 56)
                                    .clipShape(RoundedRectangle(cornerRadius: Radius.sm))
                                Button(action: remove) {
                                    Image(systemName: "xmark.circle.fill")
                                        .font(.caption)
                                }
                                .buttonStyle(.plain)
                                .offset(x: 4, y: -4)
                                .accessibilityLabel("Remove image \(idx + 1)")
                            }
                            .contextMenu {
                                let entries = menuPresentation.entries(intent: intent, chat: chat,
                                    namespace: namespace, index: idx, epoch: epoch, scope: scope,
                                    remove: remove, removeAll: clearAll)
                                #if DEBUG
                                let _ = builderProbe?.recordBuilder(index: idx, epoch: epoch, scope: scope,
                                    entries: entries, presentation: menuPresentation,
                                    remove: remove, removeAll: clearAll)
                                #endif
                                ContextMenuItems(entries: entries)
                            }
                        }
                    }
                    Text("\(chat.pendingImages.count) image\(chat.pendingImages.count == 1 ? "" : "s")")
                        .font(.caption).foregroundStyle(.secondary)
                    Button("Clear all", action: clearAll)
                        .font(.caption)
                }
                .padding(.horizontal, Space.sm)
            }
            // Same class as ChipScrollRow (ChipRowHeightTests): an unpinned
            // horizontal ScrollView takes vertical space it is offered, so
            // attaching an image would open an empty band in the pane.
            .fixedSize(horizontal: false, vertical: true)
            .padding(.top, 6)
            .background(lifetimeObserver(intent: intent, epoch: epoch, scope: scope)
                .frame(width: 0, height: 0).allowsHitTesting(false).accessibilityHidden(true))
        }
    }
}
#if DEBUG
extension ComposerPendingImageChips {
    static func testing(chat: CommandemChat, namespace: String,
                        builderProbe: ComposerAttachmentBuilderProbe) -> Self {
        var view = Self(chat: chat, namespace: namespace)
        view.builderProbe = builderProbe
        return view
    }
}
#endif
