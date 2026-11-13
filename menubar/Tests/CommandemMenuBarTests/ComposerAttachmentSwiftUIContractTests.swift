import Foundation
import Observation
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Scalar/model contracts only. Registration attachment/rebind/retire below
/// are simulated receipt transitions, NOT native observer/menu/inline delivery.
@MainActor
final class ComposerAttachmentSwiftUIContractTests: XCTestCase {
    private func isolateDefaults() throws -> () -> Void {
        let previous = TestPrefsOverride.active
        let suite = "commandem-attachment-contract-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        TestPrefsOverride.active = defaults
        return {
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suite)
        }
    }
    @MainActor private final class Fixture {
        var chat = CommandemChat()
        var namespace = "synthetic-attachment-namespace"
        let presentation = ComposerAttachmentPresentation()
        var registration = ComposerAttachmentRegistration()
        var calls: [String] = []
        init() {
            chat.registryPreferenceKey = namespace
            chat.pendingImages = ["synthetic-a", "synthetic-b"]
            chat.setLastStartArgsForTesting(project: "synthetic-project", agent: "claude", account: "default")
            chat.setSessionIDForTesting("synthetic-session")
            registration.moved(attached: true)
            refresh()
        }
        func refresh() {
            presentation.configure(registration: registration, chat: chat, namespace: namespace,
                epoch: chat.pendingImagesMenuEpoch, scope: chat.composerAttachmentScope(namespace: namespace))
        }
        func actions(index: Int = 0) -> [ContextMenuAction<ComposerAttachmentContextMenu.Action>] {
            let chat = chat
            return presentation.entries(chat: chat, namespace: namespace, index: index,
                epoch: chat.pendingImagesMenuEpoch, scope: chat.composerAttachmentScope(namespace: namespace),
                remove: { [weak self] in self?.calls.append("remove"); chat.pendingImages.remove(at: index) },
                removeAll: { [weak self] in self?.calls.append("clear"); chat.pendingImages.removeAll() })
                .compactMap { if case .action(let action) = $0 { return action }; return nil }
        }
    }
    private func enabled(_ actions: [ContextMenuAction<ComposerAttachmentContextMenu.Action>]) throws {
        XCTAssertEqual(actions.map(\.id), [.removeAttachment, .removeAllAttachments])
        XCTAssertEqual(actions.map(\.title), ["Remove Attachment", "Remove All Attachments"])
        XCTAssertEqual(Set(actions.map { $0.id.menuIdentifier }).count, 2)
        try XCTUnwrap(actions.first)
        XCTAssertTrue(actions.allSatisfy(\.isEnabled), "HEALTHY_FRESH_DESCRIPTOR_REQUIRED")
    }

    func testEveryActualFacadeWriterAdvancesEpochAndRefusesRetainedSelection() throws {
        let restore = try isolateDefaults(); defer { restore() }
        let mutations: [(String, (CommandemChat) -> Void)] = [
            ("same setter", { let same = $0.pendingImages; $0.pendingImages = same }),
            ("append", { $0.pendingImages.append("synthetic-c") }),
            ("subscript", { $0.pendingImages[0] = "synthetic-c" }),
            ("remove", { $0.pendingImages.remove(at: 0) }),
            ("removeAll/send clear", { $0.pendingImages.removeAll() }),
            ("empty/ready assignment", { $0.pendingImages = [] }),
            ("restore replacement", { $0.pendingImages = ["synthetic-restored"] }),
            ("inout", { chat in
                func same(_ values: inout [String]) { let old = values; values = old }
                same(&chat.pendingImages)
            }),
            ("explicit binding", { chat in
                let binding = Binding(get: { chat.pendingImages }, set: { chat.pendingImages = $0 })
                let same = binding.wrappedValue; binding.wrappedValue = same
            }),
            ("real Observable projection", { chat in
                @Bindable var projected = chat
                let same = $projected.pendingImages.wrappedValue
                $projected.pendingImages.wrappedValue = same
            })
        ]
        for (name, mutate) in mutations {
            let f = Fixture(); let actions = f.actions(); try enabled(actions)
            XCTAssertTrue(f.calls.isEmpty)
            let oldEpoch = f.chat.pendingImagesMenuEpoch
            mutate(f.chat)
            XCTAssertNotEqual(f.chat.pendingImagesMenuEpoch, oldEpoch, "MISSING_EPOCH: " + name)
            let afterMutation = f.chat.pendingImages
            actions[0].perform()
            XCTAssertEqual(f.chat.pendingImages, afterMutation, "STALE_WRITER_SELECTED: " + name)
            XCTAssertTrue(f.calls.isEmpty)
            f.chat.pendingImages = ["synthetic-a", "synthetic-b"]; f.refresh()
            let fresh = f.actions(); try enabled(fresh); fresh[0].perform()
            XCTAssertEqual(f.chat.pendingImages, ["synthetic-b"], "MISSING_FRESH_CALLBACK: " + name)
        }
    }

    @MainActor private final class Count { var value = 0 }
    func testFacadeStillObservesImageMutationAndDoesNotObserveBusy() throws {
        let restore = try isolateDefaults(); defer { restore() }
        let chat = CommandemChat(); let count = Count()
        withObservationTracking { _ = chat.pendingImages.count } onChange: {
            MainActor.assumeIsolated { count.value += 1 }
        }
        chat.busy = true
        XCTAssertEqual(count.value, 0)
        chat.pendingImages.append("synthetic-no-image-decode")
        XCTAssertEqual(count.value, 1)
    }

    func testFreshEnabledSelectionPreservesBusyRemoveAndClearAdmission() throws {
        let restore = try isolateDefaults(); defer { restore() }
        let f = Fixture(); let actions = f.actions(); try enabled(actions)
        XCTAssertEqual(f.calls, [])
        let epoch = f.chat.pendingImagesMenuEpoch
        f.chat.busy = true
        XCTAssertEqual(f.chat.pendingImagesMenuEpoch, epoch)
        actions[0].perform()
        XCTAssertEqual(f.chat.pendingImages, ["synthetic-b"], "MISSING_BUSY_ALLOWED_CALLBACK")
        XCTAssertEqual(f.calls, ["remove"])
        f.refresh(); let fresh = f.actions(); try enabled(fresh)
        fresh[1].perform()
        XCTAssertTrue(f.chat.pendingImages.isEmpty, "MISSING_FRESH_CLEAR_CALLBACK")
        XCTAssertEqual(f.calls, ["remove", "clear"])
    }

    func testActualMemoryOwnerScopeChangesRefuseThenFreshReceiptWorks() throws {
        let restore = try isolateDefaults(); defer { restore() }
        let changes: [(String, (CommandemChat) -> Void)] = [
            ("provider", { $0.setLastStartArgsForTesting(project: "synthetic-project", agent: "codex", account: "default") }),
            ("account", { $0.setLastStartArgsForTesting(project: "synthetic-project", agent: "claude", account: "synthetic-other-account") }),
            ("project", { $0.setLastStartArgsForTesting(project: "synthetic-other-project", agent: "claude", account: "default") }),
            ("session", { $0.setSessionIDForTesting("synthetic-other-session") })
        ]
        for (name, mutate) in changes {
            let f = Fixture(); let old = f.actions(); try enabled(old)
            mutate(f.chat); old[0].perform()
            XCTAssertEqual(f.chat.pendingImages, ["synthetic-a", "synthetic-b"], "STALE_OWNER_SELECTED: " + name)
            XCTAssertTrue(f.calls.isEmpty)
            f.refresh(); let fresh = f.actions(); try enabled(fresh); fresh[0].perform()
            XCTAssertEqual(f.chat.pendingImages, ["synthetic-b"])
        }
        let f = Fixture(); let oldChat = f.chat; let old = f.actions(); try enabled(old)
        let replacement = CommandemChat(); replacement.registryPreferenceKey = f.namespace
        replacement.pendingImages = ["synthetic-a", "synthetic-b"]
        f.chat = replacement; f.refresh(); old[0].perform()
        XCTAssertEqual(oldChat.pendingImages, ["synthetic-a", "synthetic-b"])
        XCTAssertEqual(replacement.pendingImages, ["synthetic-a", "synthetic-b"])
        let fresh = f.actions(); try enabled(fresh); fresh[0].perform()
        XCTAssertEqual(replacement.pendingImages, ["synthetic-b"])
    }

    func testScalarNamespaceABAAndDetachRetirementRefuseWithFreshOpposites() throws {
        let restore = try isolateDefaults(); defer { restore() }
        let f = Fixture(); let old = f.actions(); try enabled(old)
        let original = f.namespace
        f.namespace = "synthetic-away"; f.chat.registryPreferenceKey = f.namespace; f.refresh()
        f.namespace = original; f.chat.registryPreferenceKey = original; f.refresh()
        old[0].perform()
        XCTAssertEqual(f.chat.pendingImages, ["synthetic-a", "synthetic-b"], "STALE_REGISTRATION_ABA_SELECTED")
        let attached = f.actions(); try enabled(attached)
        f.registration.moved(attached: false); attached[0].perform()
        XCTAssertTrue(f.calls.isEmpty)
        f.registration.moved(attached: true); attached[0].perform()
        XCTAssertTrue(f.calls.isEmpty, "STALE_DETACH_REGISTRATION_SELECTED")
        let reattached = f.actions(); try enabled(reattached)
        f.registration.retire(); f.registration.moved(attached: true)
        reattached[0].perform()
        XCTAssertTrue(f.calls.isEmpty)
        XCTAssertTrue(f.actions().allSatisfy { !$0.isEnabled }, "RETIRED_SCALAR_RECEIPT_REACTIVATED")
        f.registration = ComposerAttachmentRegistration(); f.registration.moved(attached: true); f.refresh()
        let fresh = f.actions(); try enabled(fresh); fresh[0].perform()
        XCTAssertEqual(f.chat.pendingImages, ["synthetic-b"])
    }

    func testDuplicateRemoveReaddABAAndAppendedClearKeepExactValues() throws {
        let restore = try isolateDefaults(); defer { restore() }
        let f = Fixture(); f.chat.pendingImages = ["same", "same"]; f.refresh()
        let old = f.actions(index: 1); try enabled(old)
        f.chat.pendingImages.remove(at: 1); f.chat.pendingImages.append("same")
        old[0].perform()
        XCTAssertEqual(f.chat.pendingImages, ["same", "same"])
        XCTAssertTrue(f.calls.isEmpty)
        f.refresh(); let fresh = f.actions(index: 1); try enabled(fresh); fresh[0].perform()
        XCTAssertEqual(f.chat.pendingImages, ["same"])
        f.refresh(); let clear = f.actions()[1]
        f.chat.pendingImages.append("new"); clear.perform()
        XCTAssertEqual(f.chat.pendingImages, ["same", "new"], "STALE_CLEAR_REMOVED_APPENDED_VALUE")
        f.refresh(); f.actions()[1].perform(); XCTAssertTrue(f.chat.pendingImages.isEmpty)
    }

    func testUnavailableAndBoundsSnapshotsRefuseWithoutFabricatingCapabilities() throws {
        let restore = try isolateDefaults(); defer { restore() }
        let f = Fixture()
        let invalid = f.actions(index: 8)
        XCTAssertEqual(invalid.count, 2)
        XCTAssertTrue(invalid.allSatisfy { !$0.isEnabled && $0.disabledReason != nil })
        invalid.forEach { $0.perform() }
        f.registration.moved(attached: false)
        let detached = f.actions(); detached.forEach { $0.perform() }
        XCTAssertTrue(detached.allSatisfy { !$0.isEnabled })
        XCTAssertEqual(f.calls, [])
        XCTAssertEqual(f.chat.pendingImages, ["synthetic-a", "synthetic-b"])
    }
}
