import XCTest
@testable import CommandemMenuBar

final class DictationContextMenuTests: XCTestCase {
    private func actions(_ entries: [ContextMenuEntry<DictationContextMenu.Action>])
        -> [ContextMenuAction<DictationContextMenu.Action>] {
        entries.compactMap { entry in
            if case .action(let action) = entry { return action }
            return nil
        }
    }

    private func snapshot(listening: Bool = false, finishing: Bool = false,
                          armed: Bool = false, selected: String = "") -> DictationContextMenu.Snapshot {
        .init(listening: listening, finishing: finishing, spokenLoopArmed: armed,
              selectedUID: selected, handsFreeConfirmation: true,
              catalog: .init(devices: [MicDevice(uid: "test-input-a", name: "Test Input A")]))
    }

    func testIdleLabelsAndChecksRetainCurrentOperations() {
        var dispatches: [DictationContextMenu.Action] = []
        let content = DictationContextMenu.content(snapshot: snapshot()) { dispatches.append($0) }
        XCTAssertEqual(actions(content.primary).map(\.title), ["Start Dictation", "Start Spoken Conversation"])
        XCTAssertEqual(content.inputTitle, "Input: System Default")
        XCTAssertNil(content.inputDisabledReason)
        XCTAssertEqual(actions(content.inputs).map(\.title), ["System Default", "Test Input A"])
        XCTAssertEqual(actions(content.inputs).map(\.checked), [true, false])
        XCTAssertEqual(actions(content.settings).map(\.title),
                       ["Refresh Input Devices", "Audio Settings…", "Spoken Command Confirmation"])
        XCTAssertTrue(dispatches.isEmpty, "Descriptor construction must perform no operation")
        actions(content.settings)[0].perform()
        XCTAssertEqual(dispatches, [.refreshInputDevices])
    }

    func testListeningAllowsStopButRefusesInputChangesAndRefresh() {
        var dispatches: [DictationContextMenu.Action] = []
        let content = DictationContextMenu.content(snapshot: snapshot(listening: true)) { dispatches.append($0) }
        let primary = actions(content.primary)
        XCTAssertEqual(primary[0].title, "Stop Dictation")
        XCTAssertTrue(primary[0].isEnabled)
        XCTAssertTrue(primary[1].isEnabled, "Existing Start Spoken Conversation is disabled only while finishing")
        XCTAssertNotNil(content.inputDisabledReason)
        for action in actions(content.inputs) + [actions(content.settings)[0]] {
            XCTAssertFalse(action.isEnabled)
            XCTAssertFalse(action.disabledReason?.isEmpty ?? true)
            action.perform()
        }
        XCTAssertTrue(dispatches.isEmpty)
        primary[0].perform()
        XCTAssertEqual(dispatches, [.toggleDictation])
    }

    func testFinishingKeepsEndConversationAndSettingsAvailable() {
        let content = DictationContextMenu.content(snapshot: snapshot(finishing: true, armed: true)) { _ in }
        XCTAssertFalse(actions(content.primary)[0].isEnabled)
        XCTAssertEqual(actions(content.primary)[1].id, .endSpokenConversation)
        XCTAssertTrue(actions(content.primary)[1].isEnabled)
        XCTAssertTrue(actions(content.settings)[1].isEnabled)
        XCTAssertTrue(actions(content.settings)[2].isEnabled)
    }

    func testCatalogBoundRetainsSelectedChoiceAndDisclosesOverflow() {
        let devices = (0..<70).map { MicDevice(uid: "test-input-\($0)", name: "Test Input \($0)") }
        let catalog = DictationContextMenu.Catalog(devices: devices, selectedUID: "test-input-69")
        XCTAssertEqual(catalog.devices.count, DictationContextMenu.Catalog.maximumChoices)
        XCTAssertEqual(catalog.devices.last?.uid, "test-input-69")
        XCTAssertTrue(catalog.truncated)
        let content = DictationContextMenu.content(snapshot: .init(listening: false, finishing: false,
            spokenLoopArmed: false, selectedUID: "test-input-69", handsFreeConfirmation: true,
            catalog: catalog)) { _ in }
        XCTAssertEqual(content.inputTitle, "Input: Test Input 69")
        XCTAssertNotNil(content.catalogNotice)
        XCTAssertEqual(actions(content.inputs).filter { $0.checked == true }.count, 1)
        XCTAssertTrue(actions(content.inputs).allSatisfy { !$0.id.menuIdentifier.contains("test-input") })
    }

    func testMissingSavedInputRemainsExplicitlyUnavailable() {
        let content = DictationContextMenu.content(snapshot: snapshot(selected: "test-input-missing")) { _ in }
        XCTAssertEqual(content.inputTitle, "Input: Unavailable Device")
        XCTAssertFalse(actions(content.inputs).contains { $0.checked == true })
    }
}
