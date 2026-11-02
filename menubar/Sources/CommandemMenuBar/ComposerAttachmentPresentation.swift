import AppKit
import SwiftUI

/// Scalar mount receipt. Production changes it only from the passive native
/// observer; pure contracts may exercise these transitions without claiming UI delivery.
@MainActor
final class ComposerAttachmentRegistration {
    private(set) var revision = UUID()
    private(set) var attached = false
    private(set) var retired = false
    private(set) var hasObservedAttachment = false

    /// Preserve pre-mount intent through initial nil/first attached callbacks.
    /// Once attached, every observed native identity change revokes old actions.
    func observeAttachment(_ attached: Bool, identityChanged: Bool) {
        guard !retired else { return }
        if identityChanged || (hasObservedAttachment && self.attached != attached) { invalidate() }
        if attached { hasObservedAttachment = true }
        self.attached = attached
    }

    func invalidate() { revision = UUID() }
    func moved(attached: Bool) {
        invalidate()
        self.attached = attached && !retired
    }
    func refreshAttachment(_ attached: Bool) {
        guard self.attached != (attached && !retired) else { return }
        moved(attached: attached)
    }
    func retire() {
        retired = true
        attached = false
        invalidate()
    }
}

/// A bounded intended render binding, not native mount admission. The same
/// registration reaches the actual observer; captured actions still require it.
@MainActor
final class ComposerAttachmentRenderIntent {
    let registration = ComposerAttachmentRegistration()
    private weak var chat: CommandemChat?
    let namespace: String
    let epoch: UUID
    let scope: ComposerAttachmentScope

    init(chat: CommandemChat, namespace: String, epoch: UUID, scope: ComposerAttachmentScope) {
        self.chat = chat; self.namespace = namespace; self.epoch = epoch; self.scope = scope
    }
    func matches(chat: CommandemChat, namespace: String, epoch: UUID,
                 scope: ComposerAttachmentScope) -> Bool {
        self.chat === chat && self.namespace == namespace && self.epoch == epoch && self.scope == scope
    }
}

/// The sole pending-image array remains on the chat draft. This owner stores
/// only bounded scalar identity, no code/image values, decoding or lookup.
@MainActor
final class ComposerAttachmentPresentation {
    // Plain scalar memo only: no Observable publication or SwiftUI state write.
    private var intended: ComposerAttachmentRenderIntent?
    private weak var registration: ComposerAttachmentRegistration?
    private weak var chat: CommandemChat?
    private var namespace = ""
    private var epoch: UUID?
    private var scope: ComposerAttachmentScope?

    func renderIntent(chat: CommandemChat, namespace: String, epoch: UUID,
                      scope: ComposerAttachmentScope) -> ComposerAttachmentRenderIntent {
        if let intended, !intended.registration.retired,
           intended.matches(chat: chat, namespace: namespace, epoch: epoch, scope: scope) {
            return intended
        }
        intended?.registration.retire()
        let next = ComposerAttachmentRenderIntent(chat: chat, namespace: namespace, epoch: epoch, scope: scope)
        intended = next
        return next
    }

    /// Only the actual observer binds mount admission. Its first configuration
    /// must not revoke the exact intent that SwiftUI already built menu rows for.
    func configure(intent: ComposerAttachmentRenderIntent, chat: CommandemChat,
                   namespace: String, epoch: UUID, scope: ComposerAttachmentScope) -> Bool {
        guard intended === intent, !intent.registration.retired,
              intent.matches(chat: chat, namespace: namespace, epoch: epoch, scope: scope)
        else { return false }
        if registration !== intent.registration { registration?.retire() }
        registration = intent.registration
        self.chat = chat; self.namespace = namespace; self.epoch = epoch; self.scope = scope
        return true
    }

    func configure(registration: ComposerAttachmentRegistration, chat: CommandemChat,
                   namespace: String, epoch: UUID, scope: ComposerAttachmentScope) {
        guard !registration.retired else { return }
        if self.registration !== registration || self.chat !== chat || self.namespace != namespace
            || self.epoch != epoch || self.scope != scope {
            registration.invalidate()
        }
        self.registration = registration
        self.chat = chat
        self.namespace = namespace
        self.epoch = epoch
        self.scope = scope
    }

    func unregister(_ registration: ComposerAttachmentRegistration) {
        guard self.registration === registration else { return }
        self.registration = nil
        chat = nil; epoch = nil; scope = nil
    }

    func entries(chat: CommandemChat, namespace: String, index: Int, epoch: UUID,
                 scope: ComposerAttachmentScope, remove: @escaping () -> Void,
                 removeAll: @escaping () -> Void) -> [ContextMenuEntry<ComposerAttachmentContextMenu.Action>] {
        let registration = self.registration
        let revision = registration?.revision
        let current = isCurrent(registration, revision: revision, chat: chat, namespace: namespace,
                                index: index, epoch: epoch, scope: scope)
        return makeEntries(chat: chat, namespace: namespace, index: index, epoch: epoch, scope: scope,
            registration: registration, revision: revision, current: current, intent: nil,
            remove: remove, removeAll: removeAll)
    }

    func entries(intent: ComposerAttachmentRenderIntent, chat: CommandemChat, namespace: String,
                 index: Int, epoch: UUID, scope: ComposerAttachmentScope, remove: @escaping () -> Void,
                 removeAll: @escaping () -> Void) -> [ContextMenuEntry<ComposerAttachmentContextMenu.Action>] {
        let registration = intent.registration
        let current = intended === intent && !registration.retired
            && (!registration.hasObservedAttachment || registration.attached)
            && intent.matches(chat: chat, namespace: namespace, epoch: epoch, scope: scope)
            && chat.pendingImagesMenuEpoch == epoch
            && chat.composerAttachmentScope(namespace: namespace) == scope
            && (chat.registryPreferenceKey.isEmpty || chat.registryPreferenceKey == namespace)
            && chat.pendingImages.indices.contains(index)
        return makeEntries(chat: chat, namespace: namespace, index: index, epoch: epoch, scope: scope,
            registration: registration, revision: registration.revision, current: current, intent: intent,
            remove: remove, removeAll: removeAll)
    }

    private func makeEntries(chat: CommandemChat, namespace: String, index: Int, epoch: UUID,
        scope: ComposerAttachmentScope, registration: ComposerAttachmentRegistration?, revision: UUID?,
        current: Bool, intent: ComposerAttachmentRenderIntent?, remove: @escaping () -> Void,
        removeAll: @escaping () -> Void) -> [ContextMenuEntry<ComposerAttachmentContextMenu.Action>] {
        let requiresIntent = intent != nil
        return ComposerAttachmentContextMenu.entries(snapshot: .init(
            unavailableReason: current ? nil : "The pending attachment presentation changed. Reopen its menu.",
            hasSelectedAttachment: chat.pendingImages.indices.contains(index),
            hasAttachments: !chat.pendingImages.isEmpty)) { [weak self, weak registration, weak chat, weak intent] action in
                guard let self, let chat else { return }
                if requiresIntent {
                    guard let intent, self.intended === intent else { return }
                }
                guard self.isCurrent(registration, revision: revision, chat: chat, namespace: namespace,
                                     index: index, epoch: epoch, scope: scope) else { return }
                switch action {
                case .removeAttachment: remove()
                case .removeAllAttachments: removeAll()
                }
            }
    }

    #if DEBUG
    fileprivate var debugBuilderState: ComposerAttachmentBuilderProbe.State {
        .init(registration: registration, revision: registration?.revision,
              epoch: epoch, scope: scope, attached: registration?.attached == true,
              retired: registration?.retired == true, chatObject: chat.map(ObjectIdentifier.init))
    }
    #endif

    private func isCurrent(_ registration: ComposerAttachmentRegistration?, revision: UUID?,
                           chat: CommandemChat, namespace: String, index: Int, epoch: UUID,
                           scope: ComposerAttachmentScope) -> Bool {
        guard let registration, let revision else { return false }
        return self.registration === registration && registration.revision == revision
            && registration.attached && !registration.retired && self.chat === chat
            && self.namespace == namespace && self.epoch == epoch && self.scope == scope
            && chat.pendingImagesMenuEpoch == epoch
            && chat.composerAttachmentScope(namespace: namespace) == scope
            && (chat.registryPreferenceKey.isEmpty || chat.registryPreferenceKey == namespace)
            && chat.pendingImages.indices.contains(index)
    }
}

/// No text/image host, hit handling, menu override or capture route. This
/// zero-size observer supplies native lifetime only; SwiftUI retains its chip menu.
@MainActor
struct ComposerAttachmentLifetimeObserver: NSViewRepresentable {
    let presentation: ComposerAttachmentPresentation
    let chat: CommandemChat
    let namespace: String
    let epoch: UUID
    let scope: ComposerAttachmentScope
    let intent: ComposerAttachmentRenderIntent
    #if DEBUG
    var builderProbe: ComposerAttachmentBuilderProbe? = nil
    #endif

    func makeNSView(context: Context) -> Observer {
        let view = Observer(frame: .zero)
        view.useRegistration(intent.registration)
        #if DEBUG
        view.builderProbe = builderProbe
        builderProbe?.recordObserver(.make, view: view)
        #endif
        return view
    }
    func updateNSView(_ view: Observer, context: Context) {
        guard !view.permanentlyRetired,
              presentation.configure(intent: intent, chat: chat, namespace: namespace, epoch: epoch, scope: scope)
        else { return }
        #if DEBUG
        view.builderProbe = builderProbe
        #endif
        if view.presentation !== presentation { view.presentation?.unregister(view.registration) }
        view.useRegistration(intent.registration)
        view.presentation = presentation
        view.observeAttachment()
        #if DEBUG
        builderProbe?.recordObserver(.configure, view: view)
        #endif
    }
    static func dismantleNSView(_ view: Observer, coordinator: ()) {
        view.retirePermanently()
        view.presentation?.unregister(view.registration)
        #if DEBUG
        view.builderProbe?.recordObserver(.dismantle, view: view)
        #endif
    }

    final class Observer: NSView {
        private(set) var registration = ComposerAttachmentRegistration()
        private(set) var permanentlyRetired = false
        private var observedWindow: ObjectIdentifier?
        private var observedSuperview: ObjectIdentifier?
        weak var presentation: ComposerAttachmentPresentation?
        #if DEBUG
        weak var builderProbe: ComposerAttachmentBuilderProbe?
        #endif
        func useRegistration(_ next: ComposerAttachmentRegistration) {
            guard !permanentlyRetired, registration !== next else { return }
            registration.retire()
            registration = next
            observedWindow = nil; observedSuperview = nil
        }
        func retirePermanently() {
            permanentlyRetired = true
            registration.retire()
        }
        func observeAttachment() {
            guard !permanentlyRetired else { return }
            let currentWindow = window.map(ObjectIdentifier.init)
            let currentSuperview = superview.map(ObjectIdentifier.init)
            // Initial nil→first parent/window is discovery. Replacement or
            // removal of an already observed identity is a real revocation,
            // even if this observer has not reached its first window yet.
            let changed = (observedWindow != nil && observedWindow != currentWindow)
                || (observedSuperview != nil && observedSuperview != currentSuperview)
                || (registration.hasObservedAttachment
                    && (observedWindow != currentWindow || observedSuperview != currentSuperview))
            registration.observeAttachment(window != nil, identityChanged: changed)
            observedWindow = currentWindow; observedSuperview = currentSuperview
        }
        override func hitTest(_ point: NSPoint) -> NSView? { nil }
        override var intrinsicContentSize: NSSize { .zero }
        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            observeAttachment()
            #if DEBUG
            builderProbe?.recordObserver(.window, view: self)
            #endif
        }
        override func viewDidMoveToSuperview() {
            super.viewDidMoveToSuperview()
            observeAttachment()
            #if DEBUG
            builderProbe?.recordObserver(.superview, view: self)
            #endif
        }
    }
}
#if DEBUG
/// Plain per-instance diagnostic, not an ObservableObject or new menu carrier.
/// Exact entry/callback/token retention can affect deinit; no retirement proof.
@MainActor
final class ComposerAttachmentBuilderProbe {
    struct State {
        let registration: ComposerAttachmentRegistration?
        let revision: UUID?
        let epoch: UUID?
        let scope: ComposerAttachmentScope?
        let attached: Bool
        let retired: Bool
        let chatObject: ObjectIdentifier?
    }
    struct BuilderReceipt {
        let sequence: Int
        let index: Int
        let epoch: UUID
        let scope: ComposerAttachmentScope
        let entries: [ContextMenuEntry<ComposerAttachmentContextMenu.Action>]
        let presentation: ComposerAttachmentPresentation
        let state: State
        // Actual local inline operations captured by the real chip builder.
        // Only the independent fresh receiver may rebind these in the test.
        let remove: () -> Void
        let removeAll: () -> Void
    }
    enum ObserverEvent: String { case make, configure, window, superview, dismantle }
    struct ObserverReceipt {
        let sequence: Int
        let event: ObserverEvent
        let view: ComposerAttachmentLifetimeObserver.Observer
        let registration: ComposerAttachmentRegistration
        let revision: UUID
        let attached: Bool
        let retired: Bool
        let state: State?
    }
    private(set) var builders: [BuilderReceipt] = []
    private(set) var observers: [ObserverReceipt] = []
    private(set) var overflow = false
    private var sequence = 0
    private func nextSequence() -> Int? {
        guard sequence < 32 else { overflow = true; return nil }
        sequence += 1
        return sequence
    }
    func recordBuilder(index: Int, epoch: UUID, scope: ComposerAttachmentScope,
                       entries: [ContextMenuEntry<ComposerAttachmentContextMenu.Action>],
                       presentation: ComposerAttachmentPresentation,
                       remove: @escaping () -> Void, removeAll: @escaping () -> Void) {
        guard let sequence = nextSequence() else { return }
        builders.append(.init(sequence: sequence, index: index, epoch: epoch, scope: scope,
            entries: entries, presentation: presentation, state: presentation.debugBuilderState,
            remove: remove, removeAll: removeAll))
    }
    fileprivate func recordObserver(_ event: ObserverEvent, view: ComposerAttachmentLifetimeObserver.Observer) {
        guard let sequence = nextSequence() else { return }
        observers.append(.init(sequence: sequence, event: event, view: view,
            registration: view.registration, revision: view.registration.revision,
            attached: view.registration.attached, retired: view.registration.retired,
            state: view.presentation?.debugBuilderState))
    }
}
#endif
