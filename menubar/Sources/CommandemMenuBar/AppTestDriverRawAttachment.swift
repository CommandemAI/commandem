#if DEBUG
import AppKit
import SwiftUI

/// Optional local witnesses. Production initializers and normal callers omit
/// these; only an installed root binding and installed leaf StateObject report.
@MainActor
final class AppTestDriverRawAttachment {
    let environment: SettingsFileEditorEnvironment
    let rootMounted: (NSWindow, @escaping () -> Void, @escaping () -> Bool) -> Void
    let rootUnmounted: (NSWindow) -> Void
    let leafMounted: (SettingsFileEditorState, NSWindow) -> Void
    let leafUnmounted: (SettingsFileEditorState, NSWindow) -> Void
    let bindingRequested: (Bool) -> Void
    let sheetDismissed: () -> Void
    let leafDisappearEntered: (SettingsFileEditorState) -> Void
    let leafDisappeared: (SettingsFileEditorState) -> Void
    init(environment: SettingsFileEditorEnvironment,
         rootMounted: @escaping (NSWindow, @escaping () -> Void, @escaping () -> Bool) -> Void,
         rootUnmounted: @escaping (NSWindow) -> Void,
         leafMounted: @escaping (SettingsFileEditorState, NSWindow) -> Void,
         leafUnmounted: @escaping (SettingsFileEditorState, NSWindow) -> Void,
         bindingRequested: @escaping (Bool) -> Void,
         sheetDismissed: @escaping () -> Void,
         leafDisappearEntered: @escaping (SettingsFileEditorState) -> Void,
         leafDisappeared: @escaping (SettingsFileEditorState) -> Void) {
        self.environment = environment; self.rootMounted = rootMounted; self.rootUnmounted = rootUnmounted
        self.leafMounted = leafMounted; self.leafUnmounted = leafUnmounted
        self.bindingRequested = bindingRequested; self.sheetDismissed = sheetDismissed
        self.leafDisappearEntered = leafDisappearEntered
        self.leafDisappeared = leafDisappeared
    }
}

@MainActor
struct AppTestDriverRawRootMount: NSViewRepresentable {
    let attachment: AppTestDriverRawAttachment
    let presented: Binding<Bool>
    let open: () -> Void
    func makeNSView(context: Context) -> MountView {
        MountView(attachment: attachment, presented: presented, open: open)
    }
    func updateNSView(_ view: MountView, context: Context) {
        view.update(presented: presented, open: open)
    }
    static func dismantleNSView(_ view: MountView, coordinator: ()) { view.retire() }
    @MainActor final class MountView: NSView {
        let attachment: AppTestDriverRawAttachment
        var presented: Binding<Bool>
        var open: () -> Void
        private weak var attachedWindow: NSWindow?
        init(attachment: AppTestDriverRawAttachment, presented: Binding<Bool>, open: @escaping () -> Void) {
            self.attachment = attachment; self.presented = presented; self.open = open
            super.init(frame: .zero)
        }
        required init?(coder: NSCoder) { fatalError("init(coder:) is unavailable") }
        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            guard attachedWindow !== window else { return }
            retire()
            if let window {
                attachedWindow = window
                attachment.rootMounted(window, { [weak self] in self?.open() },
                                       { [weak self] in self?.presented.wrappedValue == true })
            }
        }
        func update(presented: Binding<Bool>, open: @escaping () -> Void) {
            self.presented = presented; self.open = open
        }
        func retire() {
            if let previous = attachedWindow { attachedWindow = nil; attachment.rootUnmounted(previous) }
        }
    }
}

@MainActor
struct AppTestDriverRawLeafMount: NSViewRepresentable {
    let state: SettingsFileEditorState
    let attachment: AppTestDriverRawAttachment
    func makeNSView(context: Context) -> MountView { MountView(state: state, attachment: attachment) }
    func updateNSView(_ view: MountView, context: Context) { view.update(state: state) }
    static func dismantleNSView(_ view: MountView, coordinator: ()) { view.retire() }
    @MainActor final class MountView: NSView {
        private var state: SettingsFileEditorState
        private let attachment: AppTestDriverRawAttachment
        private weak var attachedWindow: NSWindow?
        init(state: SettingsFileEditorState, attachment: AppTestDriverRawAttachment) {
            self.state = state; self.attachment = attachment; super.init(frame: .zero)
        }
        required init?(coder: NSCoder) { fatalError("init(coder:) is unavailable") }
        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            publishAttachment()
        }
        func update(state: SettingsFileEditorState) {
            guard self.state !== state else { return }
            retire(); self.state = state; publishAttachment()
        }
        private func publishAttachment() {
            guard attachedWindow !== window else { return }
            retire()
            if let window { attachedWindow = window; attachment.leafMounted(state, window) }
        }
        func retire() {
            if let previous = attachedWindow {
                attachedWindow = nil; attachment.leafUnmounted(state, previous)
            }
        }
    }
}
#endif
