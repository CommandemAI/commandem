import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// New mounted-lifecycle proposal copied from unchanged c9d setup.
/// Exact captured entries/native adapter only; no popup/input/AX claim.
@MainActor
final class ComposerAttachmentMountedLifecycleContractTests: XCTestCase {
    private enum Invalid: Error { case hold }
    private static let png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFAAH/iZk9HQAAAABJRU5ErkJggg=="
    private final class Window: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
    }
    private func require(_ condition: @autoclosure () -> Bool, _ reason: String) throws {
        guard condition() else {
            XCTFail("HOLD_ATTACHMENT_MOUNTED_INSTRUMENT: " + reason)
            throw Invalid.hold
        }
    }
    private func wait(_ condition: () -> Bool) throws {
        for _ in 0..<20 {
            if condition() { return }
            RunLoop.main.run(until: Date().addingTimeInterval(0.025))
        }
        try require(condition(), "bounded actual receipt did not arrive")
    }
    private func descendants(_ view: NSView) -> [NSView] {
        [view] + view.subviews.flatMap(descendants)
    }
    private func emit(_ fields: [String: Any]) throws {
        var fields = fields; fields["schema"] = 1
        var line = Data("ATTACHMENT_BUILDER_RECEIPT ".utf8)
        line.append(try JSONSerialization.data(withJSONObject: fields, options: [.sortedKeys]))
        line.append(0x0a)
        try FileHandle.standardOutput.write(contentsOf: line)
    }
    @MainActor private final class Fixture {
        var chat: CommandemChat
        var namespace: String
        let defaults: UserDefaults
        let probe: ComposerAttachmentBuilderProbe
        let host: NSHostingView<AnyView>
        var window: Window
        var ownedWindows: [Window]
        init(namespace: String, defaults: UserDefaults, seed: ((CommandemChat) -> Void)? = nil) {
            let chat = CommandemChat()
            let probe = ComposerAttachmentBuilderProbe()
            chat.registryPreferenceKey = namespace
            seed?(chat) // test-only memory seed, before the actual child or observer exists
            chat.pendingImages = [ComposerAttachmentMountedLifecycleContractTests.png,
                                  ComposerAttachmentMountedLifecycleContractTests.png]
            let host = NSHostingView(rootView: AnyView(ComposerPendingImageChips.testing(chat: chat,
                namespace: namespace, builderProbe: probe).defaultAppStorage(defaults)))
            host.frame = NSRect(x: 0, y: 0, width: 420, height: 100)
            let window = Window(contentRect: host.frame, styleMask: .borderless, backing: .buffered, defer: false)
            self.chat = chat; self.namespace = namespace; self.probe = probe; self.defaults = defaults
            self.host = host; self.window = window; self.ownedWindows = [window]
            window.isReleasedWhenClosed = false
            window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
            window.contentView = host
            window.setIsVisible(true)
        }

        func renderCurrentChild() {
            host.rootView = AnyView(ComposerPendingImageChips.testing(chat: chat,
                namespace: namespace, builderProbe: probe).defaultAppStorage(defaults))
        }
        func close() {
            for owned in ownedWindows {
                owned.orderOut(nil); owned.contentView = nil; owned.close()
            }
        }
    }
    private func observer(_ f: Fixture) throws -> ComposerAttachmentLifetimeObserver.Observer {
        try wait {
            f.host.layoutSubtreeIfNeeded()
            return self.descendants(f.host).compactMap { $0 as? ComposerAttachmentLifetimeObserver.Observer }
                .contains { $0.window === f.window && $0.registration.attached && !$0.registration.retired
                    && $0.presentation != nil }
        }
        let rows = descendants(f.host).compactMap { $0 as? ComposerAttachmentLifetimeObserver.Observer }
        try require(rows.count == 1, "unique actual row observer, no root fallback")
        let view = try XCTUnwrap(rows.first)
        try require(view.window === f.window && view.registration.attached && !view.registration.retired
                    && !f.window.isKeyWindow && !f.window.isMainWindow,
                    "same owned attached nonretired nonkey/nonmain row required")
        return view
    }
    private func captured(_ f: Fixture, observer: ComposerAttachmentLifetimeObserver.Observer)
        throws -> ComposerAttachmentBuilderProbe.BuilderReceipt {
        try require(!f.probe.overflow, "collector overflow")
        // No call to a menu builder, stored builder closure or menu-opening API.
        let rows = f.probe.builders.filter { $0.index == 0 }
        try require(!rows.isEmpty,
                    "normal mount/layout has no ACTUAL contextMenu builder receipt; no product RED")
        let receipt = try XCTUnwrap(rows.last)
        try require(receipt.presentation === observer.presentation
                    && receipt.epoch == f.chat.pendingImagesMenuEpoch
                    && receipt.scope == f.chat.composerAttachmentScope(namespace: f.namespace)
                    && receipt.index == 0, "actual builder must belong to unchanged synthetic model/owner")
        return receipt
    }
    private let expectedIDs = ["composer.attachment.context.removeAttachment",
                               "composer.attachment.context.removeAllAttachments"]
    private func remove(_ menu: NSMenu) throws {
        let matches = menu.items.indices.filter { menu.items[$0].identifier?.rawValue == expectedIDs[0] }
        try require(matches.count == 1, "one real shared adapter Remove target required")
        let index = try XCTUnwrap(matches.first)
        try require(menu.items[index].isEnabled && menu.items[index].target != nil
                    && menu.items[index].action != nil, "enabled native adapter action/target required")
        menu.performActionForItem(at: index)
    }


    // Semantic negatives record one assertion and return from the case; they
    // must not turn an intended product RED into an unhandled throwing error.
    private func contract(_ condition: @autoclosure () -> Bool, _ reason: String) -> Bool {
        let value = condition()
        XCTAssertTrue(value, reason)
        return value
    }
    private func dispatch(_ menu: NSMenu, id: String) throws {
        let indexes = menu.items.indices.filter { menu.items[$0].identifier?.rawValue == id }
        try require(indexes.count == 1, "one captured native item required")
        let index = try XCTUnwrap(indexes.first)
        try require(menu.items[index].isEnabled && menu.items[index].target != nil
                    && menu.items[index].action != nil, "retained enabled target/action must receive dispatch")
        menu.performActionForItem(at: index)
    }
    private func native(_ source: ComposerAttachmentBuilderProbe.BuilderReceipt,
                        fixture: Fixture) throws -> NSMenu {
        let before = fixture.chat.pendingImages
        let menu = ContextMenuPresentation.nativeMenu(source.entries)
        try require(menu.items.compactMap { $0.identifier?.rawValue } == expectedIDs
                    && menu.items.allSatisfy(\.isEnabled), "exact actual captured2 enabled canonical actions required")
        try require(fixture.chat.pendingImages == before, "native adapter construction must be inert")
        return menu
    }
    private func fresh(_ f: Fixture, after sequence: Int) throws
        -> (ComposerAttachmentLifetimeObserver.Observer, ComposerAttachmentBuilderProbe.BuilderReceipt) {
        try wait {
            f.host.layoutSubtreeIfNeeded()
            return !f.probe.overflow && f.probe.builders.contains {
                $0.index == 0 && $0.sequence > sequence && $0.epoch == f.chat.pendingImagesMenuEpoch
                    && $0.scope == f.chat.composerAttachmentScope(namespace: f.namespace)
            }
        }
        let owner = try observer(f)
        let source = try captured(f, observer: owner)
        try require(source.sequence > sequence && !f.probe.overflow,
                    "fresh actual builder after transition required, no collector reset")
        // Configuration can precede first window attachment on a real remount.
        // Join immutable configuration and attachment receipts to the SAME live token.
        let configured = f.probe.observers.last {
            $0.event == .configure && $0.view === owner
                && $0.registration === owner.registration
                && $0.revision == owner.registration.revision && !$0.retired
                && $0.state?.registration === owner.registration
                && $0.state?.revision == owner.registration.revision
                && $0.state?.epoch == source.epoch && $0.state?.scope == source.scope
        }
        let attachedAfterConfiguration = configured.map { configuration in
            f.probe.observers.contains {
                $0.sequence >= configuration.sequence && $0.view === owner
                    && $0.registration === owner.registration
                    && $0.revision == owner.registration.revision
                    && $0.state?.registration === owner.registration
                    && $0.state?.revision == owner.registration.revision
                    && $0.state?.epoch == source.epoch && $0.state?.scope == source.scope
                    && $0.attached && !$0.retired
            }
        } ?? false
        try require(attachedAfterConfiguration && owner.registration.attached
                    && !owner.registration.retired && !owner.permanentlyRetired
                    && owner.window === f.window && owner.presentation === source.presentation,
                    "same actual configured token and current attached owner/epoch/scope required")
        return (owner, source)
    }
    private func withMountedFixture(seed: ((CommandemChat) -> Void)? = nil,
                                    _ body: (Fixture) throws -> Void) throws {
        let previous = TestPrefsOverride.active
        let suite = "commandem-attachment-mounted-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite) }
        _ = NSApplication.shared
        let data = try XCTUnwrap(Data(base64Encoded: Self.png))
        let image = try XCTUnwrap(NSImage(data: data))
        try require(image.size.width == 1 && image.size.height == 1, "private1x1PNG must qualify")

        // Same independent actual mounted receiver and raw canonical callbacks as c9d.
        let receiver = Fixture(namespace: "synthetic-attachment-receiver", defaults: defaults)
        do {
            defer { receiver.close() }
            let owner = try observer(receiver)
            let source = try captured(receiver, observer: owner)
            let presenter = try XCTUnwrap(owner.presentation)
            let entries = presenter.entries(chat: receiver.chat, namespace: receiver.namespace,
                index: source.index, epoch: source.epoch, scope: source.scope,
                remove: source.remove, removeAll: source.removeAll)
            let control = ContextMenuPresentation.nativeMenu(entries)
            try require(control.items.compactMap { $0.identifier?.rawValue } == expectedIDs
                        && control.items.allSatisfy(\.isEnabled), "independent receiver enabled rows required")
            try require(receiver.chat.pendingImages == [Self.png, Self.png], "receiver construction inert")
            try remove(control)
            try require(receiver.chat.pendingImages == [Self.png] && !receiver.probe.overflow,
                        "independent actual raw canonical receiver Remove2to1 required")
        }
        try emit(["phase": "receiverHealthy", "actualBuilderCallbacks": true,
                  "freshPresenterCanonicalRemove": true, "separateTreatmentNotYetCreated": true])
        let f = Fixture(namespace: "synthetic-attachment-treatment", defaults: defaults, seed: seed)
        defer { f.close() }
        try body(f)
        try require(!f.probe.overflow, "actual mounted collector must remain bounded")
    }

    func testMountedDuplicateEpochABARefusesRetainedRemoveAndClearThenFreshDispatches() throws {
        try withMountedFixture { f in
            let owner = try observer(f)
            let old = try captured(f, observer: owner)
            let remove = try native(old, fixture: f)
            let clear = try native(old, fixture: f)
            let epoch = f.chat.pendingImagesMenuEpoch
            let registration = owner.registration
            let revision = registration.revision
            let builderCount = f.probe.builders.count
            f.chat.pendingImages.remove(at: 0)
            f.chat.pendingImages.append(Self.png)
            try require(f.chat.pendingImages == [Self.png, Self.png]
                        && f.chat.pendingImagesMenuEpoch != epoch, "actual duplicate ABA/epoch delivered")
            try require(owner.registration === registration && registration.revision == revision
                        && registration.attached && !registration.retired
                        && f.probe.builders.count == builderCount,
                        "preselection epoch treatment requires same actual mounted owner, no intervening render")
            try emit(["phase": "epochABADelivered", "equalValuesRestored": true, "epochChanged": true,
                      "actualRegistrationRevisionUnchanged": true, "noInterveningBuilder": true])
            try dispatch(remove, id: expectedIDs[0])
            guard contract(f.chat.pendingImages == [Self.png, Self.png], "ATTACHMENT_MOUNTED_STALE_ABA_REMOVE_CONTRACT") else { return }
            try dispatch(clear, id: expectedIDs[1])
            guard contract(f.chat.pendingImages == [Self.png, Self.png], "ATTACHMENT_MOUNTED_STALE_ABA_CLEAR_CONTRACT") else { return }
            let (_, current) = try fresh(f, after: old.sequence)
            try dispatch(native(current, fixture: f), id: expectedIDs[0])
            guard contract(f.chat.pendingImages == [Self.png], "ATTACHMENT_MOUNTED_ABA_FRESH_REMOVE_CONTRACT") else { return }
            try emit(["phase": "epochABAFreshHealthy", "retainedRemoveRefused": true,
                      "retainedClearRefused": true, "freshActualRemove2to1": true])
        }
    }

    func testMountedBusyTransitionKeepsActualRemoveAndClearAllowed() throws {
        try withMountedFixture { f in
            let owner = try observer(f)
            let old = try captured(f, observer: owner)
            let menu = try native(old, fixture: f)
            let epoch = f.chat.pendingImagesMenuEpoch
            let scope = f.chat.composerAttachmentScope(namespace: f.namespace)
            f.chat.busy = true
            try require(f.chat.busy && f.chat.pendingImagesMenuEpoch == epoch
                        && f.chat.composerAttachmentScope(namespace: f.namespace) == scope,
                        "real busy transition must preserve attachment lifetime/scope")
            try emit(["phase": "busyDelivered", "busy": f.chat.busy, "attachmentEpochScopeUnchanged": true])
            try dispatch(menu, id: expectedIDs[0])
            guard contract(f.chat.pendingImages == [Self.png], "ATTACHMENT_MOUNTED_BUSY_REMOVE_CONTRACT") else { return }
            let (_, current) = try fresh(f, after: old.sequence)
            try dispatch(native(current, fixture: f), id: expectedIDs[1])
            guard contract(f.chat.busy && f.chat.pendingImages.isEmpty, "ATTACHMENT_MOUNTED_BUSY_CLEAR_CONTRACT") else { return }
            try emit(["phase": "busyCanonicalHealthy", "remove2to1": true, "freshClear1to0": true])
        }
    }

    func testMountedNamespaceABARefusesOldArrayAndAdmitsFreshActualBuilder() throws {
        try withMountedFixture { f in
            let owner = try observer(f)
            let old = try captured(f, observer: owner)
            let oldRemove = try native(old, fixture: f)
            let oldClear = try native(old, fixture: f)
            let original = f.namespace
            f.namespace = "synthetic-attachment-away"
            f.chat.registryPreferenceKey = f.namespace
            f.renderCurrentChild()
            let (_, away) = try fresh(f, after: old.sequence)
            _ = try native(away, fixture: f)
            try emit(["phase": "namespaceAwayDelivered", "actualFreshBuilder": true])
            try dispatch(oldRemove, id: expectedIDs[0])
            guard contract(f.chat.pendingImages == [Self.png, Self.png], "ATTACHMENT_MOUNTED_NAMESPACE_AWAY_STALE_CONTRACT") else { return }
            f.namespace = original
            f.chat.registryPreferenceKey = original
            f.renderCurrentChild()
            let (_, returned) = try fresh(f, after: away.sequence)
            let current = try native(returned, fixture: f)
            try emit(["phase": "namespaceReturnDelivered", "actualFreshBuilder": true])
            try dispatch(oldRemove, id: expectedIDs[0])
            try dispatch(oldClear, id: expectedIDs[1])
            guard contract(f.chat.pendingImages == [Self.png, Self.png], "ATTACHMENT_MOUNTED_NAMESPACE_ABA_STALE_CONTRACT") else { return }
            try dispatch(current, id: expectedIDs[0])
            guard contract(f.chat.pendingImages == [Self.png], "ATTACHMENT_MOUNTED_NAMESPACE_FRESH_REMOVE_CONTRACT") else { return }
        }
    }

    func testActualSwiftUIChildRemovalPermanentlyRetiresObserverThenRemountWorks() throws {
        try withMountedFixture { f in
            let oldOwner = try observer(f)
            let old = try captured(f, observer: oldOwner)
            let oldRemove = try native(old, fixture: f)
            let oldClear = try native(old, fixture: f)
            let epoch = f.chat.pendingImagesMenuEpoch
            f.host.rootView = AnyView(EmptyView()) // actual SwiftUI child removal; no manual lifecycle callback
            try wait {
                f.host.layoutSubtreeIfNeeded()
                return f.probe.observers.contains {
                    $0.event == .dismantle && $0.view === oldOwner && $0.sequence > old.sequence
                }
            }
            guard contract(oldOwner.permanentlyRetired && oldOwner.registration.retired
                        && !oldOwner.registration.attached,
                        "ATTACHMENT_ACTUAL_DISMANTLE_PERMANENT_RETIREMENT_CONTRACT") else { return }
            try require(!descendants(f.host).contains { $0 === oldOwner }
                        && f.chat.pendingImagesMenuEpoch == epoch,
                        "actual child absent without draft mutation; detach alone is not dismantle")
            let dismantleSequence = try XCTUnwrap(f.probe.observers.last {
                $0.event == .dismantle && $0.view === oldOwner
            }).sequence
            try emit(["phase": "actualDismantleDelivered", "permanentlyRetired": true,
                      "registrationRetired": true, "draftEpochUnchanged": true])
            try dispatch(oldRemove, id: expectedIDs[0])
            try dispatch(oldClear, id: expectedIDs[1])
            guard contract(f.chat.pendingImages == [Self.png, Self.png], "ATTACHMENT_MOUNTED_DISMANTLED_SELECTION_CONTRACT") else { return }
            f.renderCurrentChild()
            let (newOwner, current) = try fresh(f, after: dismantleSequence)
            try require(newOwner !== oldOwner && newOwner.registration !== oldOwner.registration,
                        "fresh actual remount must use distinct nonretired owner registration")
            try dispatch(oldRemove, id: expectedIDs[0])
            guard contract(f.chat.pendingImages == [Self.png, Self.png], "ATTACHMENT_MOUNTED_OLD_OWNER_AFTER_REMOUNT_CONTRACT") else { return }
            try dispatch(native(current, fixture: f), id: expectedIDs[0])
            guard contract(f.chat.pendingImages == [Self.png], "ATTACHMENT_MOUNTED_REMOUNT_FRESH_REMOVE_CONTRACT") else { return }
        }
    }

    // Four independent treatments; the known-A scope is seeded before each mount.
    // No A->B->A claim: old actions are attempted synchronously while B is current.
    func testMountedLiveOwnerFieldsRefuseRetainedRemoveAndClearThenFreshDispatches() throws {
        for field in ["provider", "account", "project", "session"] {
            var armCompleted = false
            try withMountedFixture(seed: { chat in
                chat.setLastStartArgsForTesting(project: "synthetic-project-a", agent: "claude",
                                               account: "synthetic-account-a")
                chat.setSessionIDForTesting("synthetic-session-a")
            }) { f in
                let owner = try observer(f)
                let old = try captured(f, observer: owner)
                let oldRemove = try native(old, fixture: f)
                let oldClear = try native(old, fixture: f)
                let epoch = f.chat.pendingImagesMenuEpoch
                let scope = f.chat.composerAttachmentScope(namespace: f.namespace)
                let registration = owner.registration
                let revision = registration.revision
                let builderCount = f.probe.builders.count
                let observerCount = f.probe.observers.count
                try require(scope.provider == "claude" && scope.account == "synthetic-account-a"
                            && scope.project == "synthetic-project-a" && scope.session == "synthetic-session-a"
                            && scope.generation == 0 && !f.chat.busy && f.chat.messages.isEmpty
                            && f.chat.processIdentifierForTesting == nil,
                            "fresh memory-only seeded owner required: " + field)
                // Existing DEBUG setters assign only memory; no start/adopt/send/registry route.
                switch field {
                case "provider":
                    f.chat.setLastStartArgsForTesting(project: "synthetic-project-a", agent: "codex",
                                                     account: "synthetic-account-a")
                case "account":
                    f.chat.setLastStartArgsForTesting(project: "synthetic-project-a", agent: "claude",
                                                     account: "synthetic-account-b")
                case "project":
                    f.chat.setLastStartArgsForTesting(project: "synthetic-project-b", agent: "claude",
                                                     account: "synthetic-account-a")
                case "session":
                    f.chat.setSessionIDForTesting("synthetic-session-b")
                default:
                    try require(false, "fixed finite owner matrix only")
                }
                let expected = ComposerAttachmentScope(chatObject: scope.chatObject,
                    namespace: scope.namespace, generation: scope.generation,
                    provider: field == "provider" ? "codex" : scope.provider,
                    account: field == "account" ? "synthetic-account-b" : scope.account,
                    project: field == "project" ? "synthetic-project-b" : scope.project,
                    session: field == "session" ? "synthetic-session-b" : scope.session)
                // Intentionally no layout, wait, pump or root replacement between mutation and dispatch.
                try require(expected != scope && f.chat.composerAttachmentScope(namespace: f.namespace) == expected
                            && f.chat.pendingImagesMenuEpoch == epoch && f.chat.pendingImages == [Self.png, Self.png]
                            && owner.registration === registration && registration.revision == revision
                            && registration.attached && !registration.retired && !owner.permanentlyRetired
                            && owner.window === f.window && owner.presentation === old.presentation
                            && f.probe.builders.count == builderCount && f.probe.observers.count == observerCount
                            && !f.probe.overflow,
                            "one live owner field, same epoch/actual registration/revision, no intervening receipt: " + field)
                try emit(["phase": "liveOwnerFieldDelivered", "field": field, "oneScopeFieldChanged": true,
                          "draftEpochUnchanged": true, "actualRegistrationRevisionUnchanged": true,
                          "noInterveningBuilderOrObserver": true, "currentBNotRoundTrip": true])
                try dispatch(oldRemove, id: expectedIDs[0])
                guard contract(f.chat.pendingImages == [Self.png, Self.png] && f.chat.pendingImagesMenuEpoch == epoch,
                    "ATTACHMENT_MOUNTED_LIVE_OWNER_REMOVE_CONTRACT:" + field) else { return }
                try dispatch(oldClear, id: expectedIDs[1])
                guard contract(f.chat.pendingImages == [Self.png, Self.png] && f.chat.pendingImagesMenuEpoch == epoch,
                    "ATTACHMENT_MOUNTED_LIVE_OWNER_CLEAR_CONTRACT:" + field) else { return }
                // Only after both old actions: request normal existing child rendering for current B.
                f.renderCurrentChild()
                let (_, current) = try fresh(f, after: old.sequence)
                try require(current.scope == expected, "fresh actual builder must still belong to B: " + field)
                try dispatch(native(current, fixture: f), id: expectedIDs[0])
                guard contract(f.chat.pendingImages == [Self.png] && f.chat.pendingImagesMenuEpoch != epoch,
                    "ATTACHMENT_MOUNTED_LIVE_OWNER_FRESH_REMOVE_CONTRACT:" + field) else { return }
                try emit(["phase": "liveOwnerFieldFreshHealthy", "field": field,
                          "retainedRemoveRefused": true, "retainedClearRefused": true,
                          "freshActualBRemove2to1": true])
                armCompleted = true
            }
            if !armCompleted { return } // preserve one causal semantic negative, stop later arms
        }
    }

    func testMountedBareCanonicalStopGenerationRefusesRetainedActionsThenFreshDispatches() throws {
        // No seed, start, adopt, send, handle, ledger, recall, or quit registration.
        // Fresh direct CommandemChat() plus isolated chips is the audited bare route.
        // Private nil/empty state is established by pinned construction/source, not guessed getters.
        try withMountedFixture { f in
            let owner = try observer(f)
            let old = try captured(f, observer: owner)
            let oldRemove = try native(old, fixture: f)
            let oldClear = try native(old, fixture: f)
            let epoch = f.chat.pendingImagesMenuEpoch
            let scope = f.chat.composerAttachmentScope(namespace: f.namespace)
            let registration = owner.registration
            let revision = registration.revision
            let builderCount = f.probe.builders.count
            let observerCount = f.probe.observers.count
            try require(f.chat.generation == 0 && scope.generation == 0 && scope.session == nil
                        && scope.provider == "claude" && scope.account == "default" && scope.project.isEmpty
                        && f.chat.messages.isEmpty && f.chat.mentionTurns.isEmpty
                        && !f.chat.busy && !f.chat.connected && !f.chat.loading
                        && f.chat.sessionID == nil && f.chat.permissionCommandemPath == nil
                        && f.chat.processIdentifierForTesting == nil,
                        "strict fresh bare constructor provenance/public preconditions required before stop")
            f.chat.stop() // actual canonical generation transition, only on the new bare treatment chat
            let expected = ComposerAttachmentScope(chatObject: scope.chatObject,
                namespace: scope.namespace, generation: scope.generation + 1,
                provider: scope.provider, account: scope.account, project: scope.project, session: scope.session)
            try require(f.chat.generation == 1 && f.chat.composerAttachmentScope(namespace: f.namespace) == expected
                        && f.chat.pendingImagesMenuEpoch == epoch && f.chat.pendingImages == [Self.png, Self.png]
                        && f.chat.messages.isEmpty && f.chat.mentionTurns.isEmpty
                        && f.chat.sessionID == nil && f.chat.processIdentifierForTesting == nil
                        && !f.chat.busy && !f.chat.connected && !f.chat.loading
                        && owner.registration === registration && registration.revision == revision
                        && registration.attached && !registration.retired && !owner.permanentlyRetired
                        && owner.window === f.window && owner.presentation === old.presentation
                        && f.probe.builders.count == builderCount && f.probe.observers.count == observerCount
                        && !f.probe.overflow,
                        "canonical bare stop must change only generation in scope before observer/render admission changes")
            try emit(["phase": "bareCanonicalStopGenerationDelivered", "generationBefore": scope.generation,
                      "generationAfter": f.chat.generation, "onlyGenerationScopeChanged": true,
                      "draftEpochUnchanged": true, "actualRegistrationRevisionUnchanged": true,
                      "noInterveningBuilderOrObserver": true, "bareConstructionProvenance": true])
            try dispatch(oldRemove, id: expectedIDs[0])
            guard contract(f.chat.pendingImages == [Self.png, Self.png] && f.chat.pendingImagesMenuEpoch == epoch,
                "ATTACHMENT_MOUNTED_BARE_STOP_STALE_REMOVE_CONTRACT") else { return }
            try dispatch(oldClear, id: expectedIDs[1])
            guard contract(f.chat.pendingImages == [Self.png, Self.png] && f.chat.pendingImagesMenuEpoch == epoch,
                "ATTACHMENT_MOUNTED_BARE_STOP_STALE_CLEAR_CONTRACT") else { return }
            f.renderCurrentChild()
            let (_, current) = try fresh(f, after: old.sequence)
            try require(current.scope == expected, "fresh actual builder must belong to stopped generation")
            try dispatch(native(current, fixture: f), id: expectedIDs[0])
            guard contract(f.chat.pendingImages == [Self.png] && f.chat.pendingImagesMenuEpoch != epoch,
                "ATTACHMENT_MOUNTED_BARE_STOP_FRESH_REMOVE_CONTRACT") else { return }
            try emit(["phase": "bareCanonicalStopGenerationFreshHealthy", "retainedRemoveRefused": true,
                      "retainedClearRefused": true, "freshActualRemove2to1": true])
        }
    }

    func testMountedModelReplacementIsolatesRetainedActionsAndFreshOwnerDispatches() throws {
        try withMountedFixture { f in
            let chatA = f.chat
            let host = f.host
            let window = f.window
            let ownerA = try observer(f)
            let old = try captured(f, observer: ownerA)
            let oldRemove = try native(old, fixture: f)
            let oldClear = try native(old, fixture: f)
            let epochA = chatA.pendingImagesMenuEpoch
            let scopeA = chatA.composerAttachmentScope(namespace: f.namespace)
            let registrationA = ownerA.registration
            let revisionA = registrationA.revision
            try require(f.ownedWindows.count == 1 && f.ownedWindows.first === window
                        && chatA.generation == 0 && !chatA.busy && chatA.messages.isEmpty
                        && chatA.processIdentifierForTesting == nil,
                        "new bare A under the sole owned host/window required")
            let chatB = CommandemChat() // independent bare memory model, no registry/start/adopt route
            chatB.registryPreferenceKey = f.namespace
            chatB.pendingImages = [Self.png, Self.png]
            let epochB = chatB.pendingImagesMenuEpoch
            let scopeB = chatB.composerAttachmentScope(namespace: f.namespace)
            let expectedB = ComposerAttachmentScope(chatObject: ObjectIdentifier(chatB),
                namespace: scopeA.namespace, generation: scopeA.generation, provider: scopeA.provider,
                account: scopeA.account, project: scopeA.project, session: scopeA.session)
            try require(chatA !== chatB && epochA != epochB && scopeB == expectedB && scopeB != scopeA
                        && chatA.pendingImages == chatB.pendingImages && chatB.generation == 0
                        && !chatB.busy && chatB.messages.isEmpty && chatB.processIdentifierForTesting == nil,
                        "independent equal-value B draft; only chatObject differs among scope fields")
            f.chat = chatB
            f.renderCurrentChild() // same actual host/root route, never manual presentation configuration
            let (ownerB, current) = try fresh(f, after: old.sequence)
            let configuredB = f.probe.observers.contains {
                $0.event == .configure && $0.sequence > old.sequence && $0.view === ownerB
                    && $0.registration === ownerB.registration && $0.revision == ownerB.registration.revision
                    && $0.state?.chatObject == ObjectIdentifier(chatB)
                    && $0.state?.epoch == epochB && $0.state?.scope == scopeB && !$0.retired
            }
            try require(f.host === host && host.window === window && f.window === window
                        && f.chat === chatB && current.scope == scopeB && current.epoch == epochB
                        && configuredB && ownerB.window === window && !f.probe.overflow,
                        "actual B builder/configuration must bind same host/window to B")
            let samePresentation = current.presentation === old.presentation
            if samePresentation {
                try require(registrationA.retired && !registrationA.attached
                            && ownerB.registration !== registrationA && registrationA.revision != revisionA,
                            "same presentation must actually retire A registration on B rebind")
            } else {
                try wait {
                    ownerA.permanentlyRetired && registrationA.retired && !registrationA.attached
                        && f.probe.observers.contains {
                            $0.event == .dismantle && $0.view === ownerA && $0.sequence > old.sequence
                        }
                }
                try require(ownerA.permanentlyRetired && registrationA.retired && !registrationA.attached
                            && f.probe.observers.contains {
                                $0.event == .dismantle && $0.view === ownerA && $0.sequence > old.sequence
                            }, "replacement presentation requires actual A dismantle/permanent retirement")
            }
            try require(chatA.pendingImages == [Self.png, Self.png] && chatA.pendingImagesMenuEpoch == epochA
                        && chatB.pendingImages == [Self.png, Self.png] && chatB.pendingImagesMenuEpoch == epochB,
                        "both independent drafts unchanged before retained selection")
            let currentMenu = try native(current, fixture: f)
            try emit(["phase": "modelReplacementDelivered", "actualBBuilderAndConfigure": true,
                      "sameHostWindow": true, "independentDrafts": true,
                      "ownerRoute": samePresentation ? "samePresenterRebind" : "actualPresenterRetirement",
                      "oldRegistrationRetired": registrationA.retired, "currentBNotRoundTrip": true])
            try dispatch(oldRemove, id: expectedIDs[0])
            guard contract(chatA.pendingImages == [Self.png, Self.png] && chatA.pendingImagesMenuEpoch == epochA
                        && chatB.pendingImages == [Self.png, Self.png] && chatB.pendingImagesMenuEpoch == epochB,
                        "ATTACHMENT_MOUNTED_MODEL_REPLACEMENT_STALE_REMOVE_CONTRACT") else { return }
            try dispatch(oldClear, id: expectedIDs[1])
            guard contract(chatA.pendingImages == [Self.png, Self.png] && chatA.pendingImagesMenuEpoch == epochA
                        && chatB.pendingImages == [Self.png, Self.png] && chatB.pendingImagesMenuEpoch == epochB,
                        "ATTACHMENT_MOUNTED_MODEL_REPLACEMENT_STALE_CLEAR_CONTRACT") else { return }
            try dispatch(currentMenu, id: expectedIDs[0])
            guard contract(chatA.pendingImages == [Self.png, Self.png] && chatA.pendingImagesMenuEpoch == epochA
                        && chatB.pendingImages == [Self.png] && chatB.pendingImagesMenuEpoch != epochB,
                        "ATTACHMENT_MOUNTED_MODEL_REPLACEMENT_FRESH_B_ONLY_CONTRACT") else { return }
            try emit(["phase": "modelReplacementFreshHealthy", "retainedRemoveRefusedBothDrafts": true,
                      "retainedClearRefusedBothDrafts": true, "freshActualBRemove2to1": true,
                      "oldAUnchanged": true])
        }
    }

    func testMountedWindowReparentRevokesOldRevisionAndFreshActualBuilderDispatches() throws {
        try withMountedFixture { f in
            let chat = f.chat
            let host = f.host
            let windowA = f.window
            let owner = try observer(f)
            let old = try captured(f, observer: owner)
            let oldRemove = try native(old, fixture: f)
            let oldClear = try native(old, fixture: f)
            let epoch = chat.pendingImagesMenuEpoch
            let scope = chat.composerAttachmentScope(namespace: f.namespace)
            let registration = owner.registration
            let originalRevision = registration.revision
            try require(f.ownedWindows.count == 1 && f.ownedWindows.first === windowA,
                        "only the retained test-owned A window may initially contain host")
            windowA.contentView = nil // actual native detach; SAME host/chat/child remain retained
            try wait {
                owner.window == nil && !registration.attached && registration.revision != originalRevision
                    && f.probe.observers.contains {
                        $0.event == .window && $0.sequence > old.sequence && $0.view === owner
                            && $0.registration === registration && $0.revision == registration.revision
                            && !$0.attached && !$0.retired && $0.state?.registration === registration
                            && $0.state?.revision == registration.revision
                            && $0.state?.epoch == epoch && $0.state?.scope == scope
                            && $0.state?.chatObject == ObjectIdentifier(chat)
                    }
            }
            let detached = try XCTUnwrap(f.probe.observers.last {
                $0.event == .window && $0.sequence > old.sequence && $0.view === owner
                    && $0.registration === registration && $0.revision == registration.revision
                    && !$0.attached && !$0.retired
            })
            let detachedRevision = registration.revision
            let detachedRows = descendants(host).compactMap { $0 as? ComposerAttachmentLifetimeObserver.Observer }
            try require(f.chat === chat && f.host === host && host.window == nil && owner.window == nil
                        && detachedRows.count == 1 && detachedRows.first === owner
                        && owner.registration === registration && owner.presentation === old.presentation
                        && !registration.retired && !owner.permanentlyRetired
                        && !f.probe.observers.contains {
                            $0.event == .dismantle && $0.view === owner && $0.sequence > old.sequence
                        } && chat.pendingImagesMenuEpoch == epoch && chat.pendingImages == [Self.png, Self.png]
                        && chat.composerAttachmentScope(namespace: f.namespace) == scope && !f.probe.overflow
                        && !windowA.isKeyWindow && !windowA.isMainWindow,
                        "real detached same observer/current model, changed revision, no dismantle required")
            try emit(["phase": "actualWindowDetached", "sameHostChatObserver": true,
                      "actualWindowReceipt": true, "attached": false, "revisionChanged": true,
                      "scopeAndDraftEpochUnchanged": true, "noDismantle": true])
            try dispatch(oldRemove, id: expectedIDs[0])
            guard contract(chat.pendingImages == [Self.png, Self.png] && chat.pendingImagesMenuEpoch == epoch,
                        "ATTACHMENT_MOUNTED_WINDOW_DETACHED_STALE_REMOVE_CONTRACT") else { return }
            try dispatch(oldClear, id: expectedIDs[1])
            guard contract(chat.pendingImages == [Self.png, Self.png] && chat.pendingImagesMenuEpoch == epoch,
                        "ATTACHMENT_MOUNTED_WINDOW_DETACHED_STALE_CLEAR_CONTRACT") else { return }
            let windowB = Window(contentRect: host.frame, styleMask: .borderless, backing: .buffered, defer: false)
            windowB.isReleasedWhenClosed = false
            windowB.setFrameOrigin(NSPoint(x: -10000, y: -10000))
            f.ownedWindows.append(windowB) // register cleanup BEFORE any attachment/possible HOLD
            f.window = windowB
            windowB.contentView = host
            windowB.setIsVisible(true) // existing nonkey/nonmain Window visibility route, no activation
            try wait {
                owner.window === windowB && registration.attached && registration.revision != detachedRevision
                    && f.probe.observers.contains {
                        $0.event == .window && $0.sequence > detached.sequence && $0.view === owner
                            && $0.registration === registration && $0.revision == registration.revision
                            && $0.attached && !$0.retired && $0.state?.registration === registration
                            && $0.state?.revision == registration.revision
                            && $0.state?.epoch == epoch && $0.state?.scope == scope
                            && $0.state?.chatObject == ObjectIdentifier(chat)
                    }
            }
            let attached = try XCTUnwrap(f.probe.observers.last {
                $0.event == .window && $0.sequence > detached.sequence && $0.view === owner
                    && $0.registration === registration && $0.revision == registration.revision
                    && $0.attached && !$0.retired
            })
            let attachedRevision = registration.revision
            let attachedRows = descendants(host).compactMap { $0 as? ComposerAttachmentLifetimeObserver.Observer }
            try require(windowA !== windowB && f.ownedWindows.count == 2
                        && f.ownedWindows[0] === windowA && f.ownedWindows[1] === windowB
                        && f.window === windowB && host.window === windowB && windowA.contentView !== host
                        && attachedRows.count == 1 && attachedRows.first === owner && owner.registration === registration
                        && owner.presentation === old.presentation && !registration.retired && !owner.permanentlyRetired
                        && registration.revision != originalRevision && f.chat === chat
                        && chat.pendingImages == [Self.png, Self.png] && chat.pendingImagesMenuEpoch == epoch
                        && chat.composerAttachmentScope(namespace: f.namespace) == scope
                        && !f.probe.observers.contains {
                            $0.event == .dismantle && $0.view === owner && $0.sequence > old.sequence
                        } && !f.probe.overflow && !windowA.isKeyWindow && !windowA.isMainWindow
                        && !windowB.isKeyWindow && !windowB.isMainWindow,
                        "actual same observer reparented to retained owned B, old A revision still revoked")
            try emit(["phase": "actualWindowReparentDelivered", "sameHostChatObserver": true,
                      "actualWindowReceipt": true, "attached": true, "secondRevisionChanged": true,
                      "oldRevisionStillRevoked": true, "scopeAndDraftEpochUnchanged": true,
                      "twoOwnedNonkeyNonmainWindows": true, "noDismantle": true])
            try dispatch(oldRemove, id: expectedIDs[0])
            guard contract(chat.pendingImages == [Self.png, Self.png] && chat.pendingImagesMenuEpoch == epoch,
                        "ATTACHMENT_MOUNTED_WINDOW_REPARENT_STALE_REMOVE_CONTRACT") else { return }
            try dispatch(oldClear, id: expectedIDs[1])
            guard contract(chat.pendingImages == [Self.png, Self.png] && chat.pendingImagesMenuEpoch == epoch,
                        "ATTACHMENT_MOUNTED_WINDOW_REPARENT_STALE_CLEAR_CONTRACT") else { return }
            let beforeRemoval = max(attached.sequence, f.probe.builders.last?.sequence ?? attached.sequence)
            try require(registration.revision == attachedRevision,
                        "original reparented revision remains current before real child removal")
            host.rootView = AnyView(EmptyView()) // actual child removal; never manual observer teardown
            try wait {
                host.layoutSubtreeIfNeeded()
                return f.probe.observers.contains {
                    $0.event == .dismantle && $0.view === owner
                        && $0.registration === registration && $0.sequence > beforeRemoval
                }
            }
            guard contract(owner.permanentlyRetired && registration.retired && !registration.attached,
                        "ATTACHMENT_MOUNTED_WINDOW_CHILD_REMOVAL_PERMANENT_RETIREMENT_CONTRACT") else { return }
            try require(!descendants(host).contains { $0 === owner }
                        && f.chat === chat && f.host === host && f.window === windowB
                        && windowB.contentView === host && host.window === windowB
                        && chat.pendingImages == [Self.png, Self.png] && chat.pendingImagesMenuEpoch == epoch
                        && chat.composerAttachmentScope(namespace: f.namespace) == scope
                        && !windowA.isKeyWindow && !windowA.isMainWindow
                        && !windowB.isKeyWindow && !windowB.isMainWindow && !f.probe.overflow,
                        "real child absent on same attached B root, no draft/epoch/scope change")
            let dismantleSequence = try XCTUnwrap(f.probe.observers.last {
                $0.event == .dismantle && $0.view === owner && $0.registration === registration
                    && $0.sequence > beforeRemoval
            }).sequence
            try emit(["phase": "windowReparentActualDismantleDelivered", "actualChildRemoval": true,
                      "permanentlyRetired": true, "sameHostChatWindowB": true,
                      "scopeAndDraftEpochUnchanged": true])
            f.renderCurrentChild()
            let (currentOwner, current) = try fresh(f, after: dismantleSequence)
            try require(currentOwner !== owner && currentOwner.registration !== registration
                        && currentOwner.window === windowB && current.presentation === currentOwner.presentation
                        && current.scope == scope && current.epoch == epoch
                        && f.chat === chat && f.host === host && f.window === windowB
                        && windowB.contentView === host && host.window === windowB
                        && windowA.contentView !== host && f.ownedWindows.count == 2
                        && f.ownedWindows[0] === windowA && f.ownedWindows[1] === windowB
                        && chat.pendingImages == [Self.png, Self.png] && chat.pendingImagesMenuEpoch == epoch
                        && chat.composerAttachmentScope(namespace: f.namespace) == scope,
                        "fresh receiver is NEW actual observer/registration on unchanged chat/host/B/epoch/scope")
            try emit(["phase": "windowReparentActualRemountDelivered", "freshReceiverIsNewObserver": true,
                      "freshRegistration": true, "actualFreshBuilder": true,
                      "sameHostChatWindowB": true, "scopeAndDraftEpochUnchanged": true])
            try dispatch(oldRemove, id: expectedIDs[0])
            guard contract(chat.pendingImages == [Self.png, Self.png] && chat.pendingImagesMenuEpoch == epoch,
                        "ATTACHMENT_MOUNTED_WINDOW_RETIRED_AFTER_REMOUNT_STALE_REMOVE_CONTRACT") else { return }
            try dispatch(oldClear, id: expectedIDs[1])
            guard contract(chat.pendingImages == [Self.png, Self.png] && chat.pendingImagesMenuEpoch == epoch,
                        "ATTACHMENT_MOUNTED_WINDOW_RETIRED_AFTER_REMOUNT_STALE_CLEAR_CONTRACT") else { return }
            try dispatch(native(current, fixture: f), id: expectedIDs[0])
            guard contract(chat.pendingImages == [Self.png] && chat.pendingImagesMenuEpoch != epoch,
                        "ATTACHMENT_MOUNTED_WINDOW_REPARENT_FRESH_REMOVE_CONTRACT") else { return }
            try emit(["phase": "windowReparentFreshHealthy", "detachedOldRemoveAndClearRefused": true,
                      "reattachedOldRemoveAndClearRefusedBeforeRetirement": true,
                      "retiredOldRemoveAndClearRefusedAfterRemount": true,
                      "freshReceiverIsNewObserver": true, "freshActualRemove2to1": true])
        }
    }
}
