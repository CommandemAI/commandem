import SwiftUI

/// The `.bridge` work pane with Pop out (Mission m-f94b0e58). Kept out of
/// CommandemWindow, whose body is at the type-check ceiling: the window only
/// swaps `BridgePaneView(...)` for this one view. Docked, it shows the real
/// pane; popped out, the pane lives in its own window over the same model,
/// pane host and lane cache, and this spot shows the placeholder.
struct BridgePopOutSlot: View {
    let model: CommandemModel
    let paneHost: WorkPaneHost
    let coordinationProject: String?
    let coordinationCache: WorkbenchLaneCache

    var body: some View {
        PopOutDockSlot(kind: .allProjects) {
            pane(popOut: { PopOutController.shared.popOut(.allProjects, content: PopOutThemed(content: pane(popOut: nil))) })
        }
    }

    private func pane(popOut: (() -> Void)?) -> BridgePaneView {
        BridgePaneView(model: model, paneHost: paneHost, previewInput: ClickWindowCapture.bridge,
                       coordinationProject: coordinationProject, coordinationCache: coordinationCache,
                       popOut: popOut)
    }
}
