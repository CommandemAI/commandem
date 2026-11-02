import AppKit
import SwiftUI
#if DEBUG
import CryptoKit
#endif

/// Code-only presentation. No code hash, lookup, preference or clipboard read
/// occurs while registering/building. Canonical owner operations arrive as closures.
@MainActor
enum CodeContextMenu {
    enum Action: String, CaseIterable, ContextMenuActionID {
        case copyCode, expandCode
        var menuIdentifier: String { "code.context." + rawValue }
    }

    /// Immutable intended callbacks; admission is local, bounded and terminal
    /// once an actual attachment has been retired.
    final class Registration {
        let copy: () -> Void
        let expand: () -> Void
        #if DEBUG
        // Set only by explicit CodeBlockView.testing + diagnostic opt-in.
        var bodyInputFingerprint: BodyInputFingerprint? = nil
        #endif
        fileprivate enum Phase { case pending, active, retired }
        fileprivate var phase: Phase = .pending
        fileprivate weak var boundHost: Host?
        fileprivate weak var boundWindow: NSWindow?

        init(copy: @escaping () -> Void, expand: @escaping () -> Void) {
            self.copy = copy; self.expand = expand
        }

        fileprivate func retire() {
            phase = .retired; boundHost = nil; boundWindow = nil
        }
    }

    final class Lifetime {
        private weak var host: Host?
        private var registration: Registration?

        fileprivate func update(_ host: Host, registration: Registration) {
            guard !host.retired, let window = host.window else { retire(host); return }
            switch registration.phase {
            case .pending:
                registration.boundHost = host; registration.boundWindow = window
                registration.phase = .active
            case .active:
                guard registration.boundHost === host, registration.boundWindow === window else {
                    registration.retire(); retire(host); return
                }
            case .retired:
                retire(host); return
            }
            if self.registration !== registration { self.registration?.retire() }
            self.host = host; self.registration = registration
        }

        fileprivate func retire(_ host: Host) {
            guard self.host === host else { return }
            registration?.retire()
            registration = nil; self.host = nil
        }

        #if DEBUG
        fileprivate var debugRegistration: ObjectIdentifier? { registration.map(ObjectIdentifier.init) }
        fileprivate var debugRegistrationObject: Registration? { registration }
        fileprivate var debugHost: Host? { host }
        #endif

        /// Fresh-current controls retain their original current-only meaning.
        var entries: [ContextMenuEntry<Action>] {
            guard let host, let registration, isCurrent(host, registration) else { return [] }
            return entries(for: registration)
        }

        /// Finite descriptors can precede attachment. Only selection admits
        /// their exact intended token against the actual current host/window.
        func entries(for registration: Registration) -> [ContextMenuEntry<Action>] {
            func row(_ action: Action, _ title: String) -> ContextMenuEntry<Action> {
                .action(ContextMenuAction(id: action, title: title) { [weak self] in
                    let host = self?.host
                    guard let self, let host, self.isCurrent(host, registration) else { return }
                    switch action {
                    case .copyCode: registration.copy()
                    case .expandCode: registration.expand()
                    }
                })
            }
            return [row(.copyCode, "Copy Code"), row(.expandCode, "Expand Code")]
        }

        private func isCurrent(_ host: Host, _ registration: Registration) -> Bool {
            guard case .active = registration.phase else { return false }
            return self.host === host && self.registration === registration
                && host.lifetime === self && !host.retired && host.window != nil
                && registration.boundHost === host && registration.boundWindow === host.window
        }
    }

    /// A zero-size, non-hit-testable lifecycle observer, never a text/menu host.
    /// No menu(for:) override and no replacement of the existing Text renderer.
    final class Host: NSView {
        weak var lifetime: Lifetime?
        private var registration: Registration?
        private(set) var retired = false
        #if DEBUG
        weak var probe: Probe?
        weak var builderProbe: BuilderProbe?
        var observation = Observation(copied: false, copyFailed: false, expanded: false)
        #endif

        override func hitTest(_ point: NSPoint) -> NSView? { nil }
        override var intrinsicContentSize: NSSize { .zero }

        func install(lifetime: Lifetime, registration: Registration) {
            #if DEBUG
            recordLifecycle()
            defer { recordLifecycle() }
            #endif
            guard !retired else { return }
            if self.lifetime !== lifetime || self.registration !== registration {
                self.registration?.retire()
                self.lifetime?.retire(self)
            }
            self.lifetime = lifetime; self.registration = registration
            refresh()
        }

        override func viewDidMoveToWindow() {
            #if DEBUG
            recordLifecycle()
            defer { recordLifecycle() }
            #endif
            super.viewDidMoveToWindow()
            refresh()
        }

        private func refresh() {
            #if DEBUG
            recordLifecycle()
            defer { recordLifecycle() }
            #endif
            if !retired, window != nil, let registration {
                lifetime?.update(self, registration: registration)
            } else {
                // A never-attached intended token remains pending. Once active,
                // detachment is terminal even if this physical host is reparented.
                if let registration, case .active = registration.phase { registration.retire() }
                lifetime?.retire(self)
            }
            #if DEBUG
            probe?.latest = Snapshot(host: self, lifetime: lifetime, registration: lifetime?.debugRegistration, observation: observation)
            recordBodyInput()
            builderProbe?.recordMount(host: self, lifetime: lifetime)
            #endif
        }

        #if DEBUG
        /// Scalar receipt from this actual installed input token; no history.
        private func recordBodyInput() {
            guard let probe, probe.collectBodyInputDiagnostics,
                  let registration, let input = registration.bodyInputFingerprint else { return }
            probe.latest?.bodyInput = .init(fingerprint: input,
                inputRegistration: ObjectIdentifier(registration),
                currentRegistration: lifetime?.debugRegistration,
                hostIdentity: ObjectIdentifier(self), windowIdentity: window.map(ObjectIdentifier.init),
                inputTokenIsInstalled: self.registration === registration,
                inputTokenIsLifetimeCurrent: lifetime?.debugRegistrationObject === registration,
                lifetimeHostMatches: lifetime?.debugHost === self,
                tokenBoundToHost: registration.boundHost === self,
                tokenBoundToWindow: window != nil && registration.boundWindow === window,
                hostRetired: retired)
        }

        /// Same opt-in tap count/overflow bound, without retaining event history.
        private func recordLifecycle() {
            guard let probe, probe.collectLifecycleDiagnostics else { return }
            probe.recordLifecycle()
        }
        #endif

        func dismantle() {
            #if DEBUG
            recordLifecycle()
            defer { recordLifecycle() }
            #endif
            retired = true
            registration?.retire()
            lifetime?.retire(self)
            registration = nil
            #if DEBUG
            probe?.dismantles += 1
            probe?.latest = Snapshot(host: self, lifetime: lifetime, registration: lifetime?.debugRegistration, observation: observation)
            #endif
        }
    }

    struct Mount: NSViewRepresentable {
        let lifetime: Lifetime
        let registration: Registration
        #if DEBUG
        var probe: Probe?
        var builderProbe: BuilderProbe?
        var observation = Observation(copied: false, copyFailed: false, expanded: false)
        #endif

        func makeNSView(context: Context) -> Host { Host(frame: .zero) }
        func updateNSView(_ host: Host, context: Context) {
            #if DEBUG
            host.probe = probe
            host.builderProbe = builderProbe
            host.observation = observation
            #endif
            host.install(lifetime: lifetime, registration: registration)
        }
        static func dismantleNSView(_ host: Host, coordinator: ()) { host.dismantle() }
    }

    #if DEBUG
    struct Observation: Equatable {
        let copied: Bool
        let copyFailed: Bool
        let expanded: Bool
    }
    struct BodyInputFingerprint: Equatable {
        let utf16Count: Int
        let utf8SHA256: String
        static func boundedSynthetic(_ code: String) -> Self? {
            let count = code.utf16.prefix(4097).count
            guard count <= 4096 else { return nil }
            return .init(utf16Count: count,
                utf8SHA256: SHA256.hash(data: Data(code.utf8)).map { String(format: "%02x", $0) }.joined())
        }
    }
    struct BodyInputReceipt {
        let fingerprint: BodyInputFingerprint
        let inputRegistration: ObjectIdentifier
        let currentRegistration: ObjectIdentifier?
        let hostIdentity: ObjectIdentifier
        let windowIdentity: ObjectIdentifier?
        let inputTokenIsInstalled: Bool
        let inputTokenIsLifetimeCurrent: Bool
        let lifetimeHostMatches: Bool
        let tokenBoundToHost: Bool
        let tokenBoundToWindow: Bool
        let hostRetired: Bool
    }
    struct Snapshot {
        let host: Host
        let lifetime: Lifetime?
        let registration: ObjectIdentifier?
        let observation: Observation
        var bodyInput: BodyInputReceipt? = nil
    }
    final class Probe {
        fileprivate(set) var latest: Snapshot?
        fileprivate(set) var dismantles = 0
        // Explicit diagnostic opt-in, never an observable/render invalidation.
        var collectLifecycleDiagnostics = false
        // Existing callers remain off; no new body subscription/publication.
        var collectBodyInputDiagnostics = false
        private var lifecycleEventCount = 0
        private(set) var lifecycleOverflow = false
        fileprivate func recordLifecycle() {
            guard collectLifecycleDiagnostics else { return }
            guard lifecycleEventCount < 64 else { lifecycleOverflow = true; return }
            lifecycleEventCount += 1
        }
    }
    /// Diagnostic-only receipt of the exact production builder return input.
    /// Neither this collector nor its receipts publish SwiftUI invalidations.
    struct BuilderReceipt {
        let sequence: Int
        let origin: String
        let entries: [ContextMenuEntry<Action>]
        let host: Host?
        let registration: Registration?
        let intendedRegistration: Registration?
    }
    struct MountReceipt {
        let sequence: Int
        let host: Host
        let registration: Registration?
    }
    final class BuilderProbe {
        private(set) var builders: [BuilderReceipt] = []
        private(set) var mounts: [MountReceipt] = []
        private(set) var overflow = false
        private var sequence = 0
        private func nextSequence() -> Int? {
            guard sequence < 32 else { overflow = true; return nil }
            sequence += 1
            return sequence
        }
        func recordBuilder(origin: String, entries: [ContextMenuEntry<Action>], lifetime: Lifetime,
                           intendedRegistration: Registration? = nil) {
            guard let sequence = nextSequence() else { return }
            builders.append(.init(sequence: sequence, origin: origin, entries: entries,
                host: lifetime.debugHost, registration: lifetime.debugRegistrationObject,
                intendedRegistration: intendedRegistration))
        }
        fileprivate func recordMount(host: Host, lifetime: Lifetime?) {
            guard let sequence = nextSequence() else { return }
            mounts.append(.init(sequence: sequence, host: host,
                registration: lifetime?.debugRegistrationObject))
        }
    }
    struct TestContext {
        let pasteboard: NSPasteboard
        let probe: Probe
        var builderProbe: BuilderProbe? = nil
    }
    #endif
}
