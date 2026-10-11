import AppKit
import SwiftUI

extension Notification.Name {
    static let commandemPaneFind = Notification.Name("commandem.paneFind")
}

/// One synchronous, local request. Only its exact native endpoint may claim it.
@MainActor
final class PaneFindRequest {
    weak var window: NSWindow?
    let paneKey: String
    let tab: ProjectDetailView.Tab
    private(set) var handled = false

    init(window: NSWindow, paneKey: String, tab: ProjectDetailView.Tab) {
        self.window = window; self.paneKey = paneKey; self.tab = tab
    }

    func accept(window target: NSWindow?, paneKey key: String?, tab kind: ProjectDetailView.Tab) -> Bool {
        guard !handled, let target, let window, window === target,
              key == paneKey, kind == tab else { return false }
        handled = true
        return true
    }

    /// Unwired or ambiguous panes keep the event's ordinary native handler.
    static func post(in window: NSWindow, paneKey: String, tab: ProjectDetailView.Tab) -> Bool {
        guard window.attachedSheet == nil, window.sheetParent == nil,
              let content = window.contentView else { return false }
        let targets = PaneFindTargetNSView.all(in: content).filter {
            $0.window === window && $0.paneKey == paneKey && $0.tab == tab
                && $0.onFind != nil && !$0.isHiddenOrHasHiddenAncestor
        }
        guard targets.count == 1 else { return false }
        let request = PaneFindRequest(window: window, paneKey: paneKey, tab: tab)
        NotificationCenter.default.post(name: .commandemPaneFind, object: request,
                                        userInfo: ["pane": paneKey, "tab": tab.rawValue])
        return request.handled
    }
}

struct PaneFindTarget: NSViewRepresentable {
    let paneKey: String?
    let tab: ProjectDetailView.Tab
    let onFind: () -> Void

    func makeNSView(context: Context) -> PaneFindTargetNSView {
        let view = PaneFindTargetNSView(frame: .zero)
        updateNSView(view, context: context)
        return view
    }
    func updateNSView(_ view: PaneFindTargetNSView, context: Context) {
        view.paneKey = paneKey; view.tab = tab; view.onFind = onFind
    }
}

final class PaneFindTargetNSView: NSView {
    var paneKey: String?
    var tab: ProjectDetailView.Tab = .files
    var onFind: (() -> Void)?
    private var observer: NSObjectProtocol?

    override init(frame: NSRect) {
        super.init(frame: frame)
        observer = NotificationCenter.default.addObserver(forName: .commandemPaneFind,
            object: nil, queue: .main) { [weak self] note in
                MainActor.assumeIsolated {
                    guard let request = note.object as? PaneFindRequest else { return }
                    self?.receive(request)
                }
            }
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is unsupported") }
    deinit { if let observer { NotificationCenter.default.removeObserver(observer) } }
    override func hitTest(_ point: NSPoint) -> NSView? { nil }

    func receive(_ request: PaneFindRequest) {
        guard let onFind, !isHiddenOrHasHiddenAncestor,
              request.accept(window: window, paneKey: paneKey, tab: tab) else { return }
        onFind()
    }
    static func all(in root: NSView) -> [PaneFindTargetNSView] {
        var result: [PaneFindTargetNSView] = []
        var stack = [root]
        while let view = stack.popLast() {
            if let target = view as? PaneFindTargetNSView { result.append(target) }
            stack.append(contentsOf: view.subviews)
        }
        return result
    }
}

extension View {
    func onPaneFind(paneKey: String?, tab: ProjectDetailView.Tab,
                    perform: @escaping () -> Void) -> some View {
        background(PaneFindTarget(paneKey: paneKey, tab: tab, onFind: perform))
    }
}

