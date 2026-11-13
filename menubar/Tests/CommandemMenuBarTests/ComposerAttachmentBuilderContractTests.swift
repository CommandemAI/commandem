import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Exactly one builder-contract diagnostic. No menu opening/input, AX, popup
/// observation, direct builder call or substitute source is used.
@MainActor
final class ComposerAttachmentBuilderContractTests: XCTestCase {
    private enum Invalid: Error { case hold }
    private static let png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFAAH/iZk9HQAAAABJRU5ErkJggg=="
    private final class Window: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
    }
    private func require(_ condition: @autoclosure () -> Bool, _ reason: String) throws {
        guard condition() else {
            XCTFail("HOLD_ATTACHMENT_BUILDER_INSTRUMENT: " + reason)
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
        let chat: CommandemChat
        let namespace: String
        let probe: ComposerAttachmentBuilderProbe
        let host: NSHostingView<AnyView>
        let window: Window
        init(namespace: String, defaults: UserDefaults) {
            let chat = CommandemChat()
            let probe = ComposerAttachmentBuilderProbe()
            chat.registryPreferenceKey = namespace
            chat.pendingImages = [ComposerAttachmentBuilderContractTests.png,
                                  ComposerAttachmentBuilderContractTests.png]
            let host = NSHostingView(rootView: AnyView(ComposerPendingImageChips.testing(chat: chat,
                namespace: namespace, builderProbe: probe).defaultAppStorage(defaults)))
            host.frame = NSRect(x: 0, y: 0, width: 420, height: 100)
            let window = Window(contentRect: host.frame, styleMask: .borderless, backing: .buffered, defer: false)
            self.chat = chat; self.namespace = namespace; self.probe = probe
            self.host = host; self.window = window
            window.isReleasedWhenClosed = false
            window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
            window.contentView = host
            window.setIsVisible(true)
        }

        func close() { window.orderOut(nil); window.contentView = nil; window.close() }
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

    func testExactActualChipBuilderArrayAgainstIndependentFreshCanonicalReceiver() throws {
        let previous = TestPrefsOverride.active
        let suite = "commandem-attachment-builder-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite) }
        _ = NSApplication.shared
        let imageData = try XCTUnwrap(Data(base64Encoded: Self.png))
        let image = try XCTUnwrap(NSImage(data: imageData), "private fixture PNG decode must qualify")
        try require(image.size.width == 1 && image.size.height == 1, "known private1x1PNG required")

        // A separate real mounted receiver runs first. Its mutation/epoch/COW
        // feedback cannot alter the as-yet-uncreated treatment model/array.
        let receiver = Fixture(namespace: "synthetic-attachment-receiver", defaults: defaults)
        do {
            defer { receiver.close() }
            let owner = try observer(receiver)
            let source = try captured(receiver, observer: owner)
            let presenter = try XCTUnwrap(owner.presentation)
            let entries = presenter.entries(chat: receiver.chat, namespace: receiver.namespace,
                index: source.index, epoch: source.epoch, scope: source.scope,
                remove: source.remove, removeAll: source.removeAll)
            // This is OPENLY a fresh presenter control using the actual raw
            // canonical callbacks captured in the production builder, not a
            // product opened-menu claim or manually reimplemented deletion.
            let fresh = ContextMenuPresentation.nativeMenu(entries)
            try require(fresh.items.compactMap { $0.identifier?.rawValue } == expectedIDs
                        && fresh.items.allSatisfy(\.isEnabled), "fresh mounted receiver presenter must qualify")
            try require(receiver.chat.pendingImages.count == 2, "construction must be inert")
            try remove(fresh)
            try require(receiver.chat.pendingImages == [Self.png], "fresh real canonical callback must remove exactly one")
            try require(!receiver.probe.overflow, "receiver collector overflow")
        }
        try emit(["phase": "receiverHealthy", "privatePNGQualified": true,
                  "actualBuilderCallbacks": true, "freshPresenterCanonicalRemove": true,
                  "separateTreatmentNotYetCreated": true])

        let f = Fixture(namespace: "synthetic-attachment-treatment", defaults: defaults)
        defer { f.close() }
        let owner = try observer(f)
        let captured = try self.captured(f, observer: owner)
        let actualBuilders = f.probe.builders.filter { $0.index == 0 }
        let lastObserver = try XCTUnwrap(f.probe.observers.last)
        try require(!f.probe.overflow && f.probe.observers.contains { $0.event == .configure },
                    "same-clock actual observer configuration required")
        let native = ContextMenuPresentation.nativeMenu(captured.entries)
        let ids = native.items.compactMap { $0.identifier?.rawValue }
        let enabled = native.items.count == 2 && native.items.allSatisfy(\.isEnabled)
        try require(f.chat.pendingImages == [Self.png, Self.png], "captured construction must preserve exact private values")
        try emit(["phase": "capturedBeforeDispatch", "receiverHealthy": true,
                  "builderCount": actualBuilders.count, "observerEventCount": f.probe.observers.count,
                  "firstBuilderSequence": actualBuilders.first!.sequence,
                  "selectedBuilderSequence": captured.sequence,
                  "latestObserverSequence": lastObserver.sequence,
                  "capturedEntryCount": captured.entries.count, "ids": ids,
                  "capturedAllEnabled": enabled,
                  "builderHadRegistration": captured.state.registration != nil,
                  "builderWasAttached": captured.state.attached,
                  "builderWasRetired": captured.state.retired,
                  "builderRegistrationMatchesCurrent": captured.state.registration === owner.registration,
                  "builderRevisionMatchesCurrent": captured.state.revision == owner.registration.revision,
                  "builderEpochMatchesCurrent": captured.epoch == f.chat.pendingImagesMenuEpoch,
                  "latestObserverIsOwned": lastObserver.view === owner,
                  "actualObserverAttached": owner.registration.attached,
                  "overflow": f.probe.overflow])
        XCTAssertEqual(ids, expectedIDs, "ATTACHMENT_CAPTURED_BUILDER_ACTIONS_CONTRACT")
        XCTAssertTrue(enabled, "ATTACHMENT_CAPTURED_BUILDER_ENABLED_CONTRACT")
        guard ids == expectedIDs && enabled else { return } // retain causal assertion; no target unwrap error
        try remove(native) // EXACT array captured by the real chip contextMenu builder
        let removedExactlyOne = f.chat.pendingImages == [Self.png]
        let unchanged = f.chat.pendingImages == [Self.png, Self.png]
        try emit(["phase": "afterDispatch", "canonicalRemoveExactlyOne": removedExactlyOne,
                  "privateImagesUnchanged": unchanged, "pendingCount": f.chat.pendingImages.count,
                  "overflow": f.probe.overflow])
        XCTAssertTrue(removedExactlyOne, "ATTACHMENT_CAPTURED_BUILDER_CANONICAL_REMOVE_CONTRACT")
        try require(!f.probe.overflow, "treatment collector overflow")
    }
}
