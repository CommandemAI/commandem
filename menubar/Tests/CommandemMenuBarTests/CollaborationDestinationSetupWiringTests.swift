import Foundation
import XCTest

/// Source wiring guards supplement the behavioral model controls and actual
/// app snapshots. They do not claim synthesized SwiftUI input-event coverage.
final class CollaborationDestinationSetupWiringTests: XCTestCase {
    func testPanelOpensConfigurationSheetAndRefreshesThroughExistingCoalescer() throws {
        let panel = try source("CollaborationAdaptersPanel.swift")
        XCTAssertTrue(panel.contains("Button(\"Add destination\", systemImage: \"plus\")"))
        XCTAssertTrue(panel.contains(".sheet(isPresented: $addingDestination)"))
        XCTAssertTrue(panel.contains("CollaborationDestinationSetupSheet(commandemPath: model.commandemPath"))
        XCTAssertTrue(panel.contains("onSaved: { Task { await model.reloadAfterRecovery() } }"))
        XCTAssertFalse(panel.contains("This read-only surface cannot create bindings"))
    }

    func testActionsCaptureDraftAndCurrentProjectPrivacyTogether() throws {
        let view = try source("CollaborationDestinationSetupSheet.swift")
        XCTAssertTrue(view.contains("let capturedDraft = draft"))
        XCTAssertTrue(view.contains("let currentDraft = draft"))
        XCTAssertTrue(view.contains("PrivacyModePrefs.effective(project: draft.projectID).rawValue"))
        XCTAssertTrue(view.contains("model.preview(draft: capturedDraft, privacyMode: capturedPrivacy)"))
        XCTAssertTrue(view.contains("model.apply(draft: currentDraft, privacyMode: currentPrivacy)"))
        XCTAssertFalse(view.contains("model.preview(draft: draft,"))
        XCTAssertFalse(view.contains("model.apply(draft: draft,"))
        XCTAssertTrue(view.contains(".onChange(of: draft)"))
        XCTAssertTrue(view.contains(".commandemPrivacyModeChanged"))
        XCTAssertTrue(view.contains(".onDisappear { model.cancel() }"))
        XCTAssertTrue(view.contains("privacyMode == \"incognito\""))
    }

    func testNewSetupPathDoesNotUseContentExportDefaultsOrDaemonOperations() throws {
        let model = try source("CollaborationDestinationSetup.swift")
        let view = try source("CollaborationDestinationSetupSheet.swift")
        XCTAssertTrue(model.contains("\"--preview-local-markdown-setup\""))
        XCTAssertTrue(model.contains("\"--apply-local-markdown-setup\""))
        XCTAssertTrue(model.contains("reviewed.rawJSON"))
        for forbidden in ["\"--apply-local-markdown\"", "\"--preview-local-markdown\"",
                          "\"--set-default\"", "\"--push\"", "\"--pull\"", "\"--watch\""] {
            XCTAssertFalse(model.contains(forbidden), forbidden)
            XCTAssertFalse(view.contains(forbidden), forbidden)
        }
    }

    func testFolderPickerIsExplicitAndAllNewRenderStatesAreMandatory() throws {
        let view = try source("CollaborationDestinationSetupSheet.swift")
        let body = try XCTUnwrap(view.range(of: "var body: some View"))
        let chooser = try XCTUnwrap(view.range(of: "private func chooseDirectory()"))
        XCTAssertFalse(view[body.lowerBound..<chooser.lowerBound].contains("NSOpenPanel()"))
        XCTAssertTrue(view[chooser.lowerBound...].contains("picker.canCreateDirectories = false"))
        XCTAssertTrue(view.contains("collaboration.setup.choose-folder"))
        XCTAssertTrue(view.contains("collaboration.setup.preview"))
        XCTAssertTrue(view.contains("collaboration.setup.save"))
        let snapshots = try String(contentsOf: URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().appendingPathComponent("SnapshotTests.swift"), encoding: .utf8)
        for state in ["form", "incognito", "review", "refusal", "created", "replay"] {
            XCTAssertTrue(snapshots.contains("00z-destination-setup-\(state).png"), state)
        }
    }

    private func source(_ filename: String) throws -> String {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
        return try String(contentsOf: root.appendingPathComponent("Sources/CommandemMenuBar")
            .appendingPathComponent(filename), encoding: .utf8)
    }
}
