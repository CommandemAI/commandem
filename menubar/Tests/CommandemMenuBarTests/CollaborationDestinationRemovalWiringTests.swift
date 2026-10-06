import Foundation
import XCTest

final class CollaborationDestinationRemovalWiringTests: XCTestCase {
    private func source(_ name: String) throws -> String {
        let test = URL(fileURLWithPath: #filePath)
        let menubar = test.deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        return try String(contentsOf: menubar.appendingPathComponent("Sources/CommandemMenuBar/" + name), encoding: .utf8)
    }

    func testSheetCapturesRequestAcknowledgementAndResetsReview() throws {
        let source = try source("CollaborationDestinationRemovalSheet.swift")
        XCTAssertTrue(source.contains("let request: CollaborationDestinationRemovalRequest"))
        XCTAssertTrue(source.contains("let capturedRequest = request"))
        XCTAssertTrue(source.contains("let capturedAcknowledgement = acknowledged"))
        XCTAssertTrue(source.contains("model.apply(request: capturedRequest, acknowledged: capturedAcknowledgement)"))
        XCTAssertTrue(source.contains(".onChange(of: model.plan?.id) { _, _ in acknowledged = false }"))
        XCTAssertTrue(source.contains(".interactiveDismissDisabled(model.working)"))
        XCTAssertTrue(source.contains(".onDisappear { model.cancel() }"))
        XCTAssertFalse(source.contains("onAppear"))
        XCTAssertFalse(source.contains("FileManager"))
        XCTAssertFalse(source.contains("URLSession"))
    }

    func testValueContentRequiresAllowedAcknowledgedAndDisplaysUncertainty() throws {
        let source = try source("CollaborationDestinationRemovalSheet.swift")
        XCTAssertTrue(source.contains(".disabled(working || !plan.wire.allowed || !acknowledged)"))
        XCTAssertTrue(source.contains("else if result == nil && !unconfirmed"))
        for identifier in ["review", "denied", "error", "confirmed", "acknowledgement"] {
            XCTAssertTrue(source.contains("collaboration.removal." + identifier), identifier)
        }
        XCTAssertTrue(source.contains("A missing receipt is not proof that configuration was left unchanged"))
        XCTAssertTrue(source.contains("Content and files remain"))
    }

    func testModelUsesOnlyPinnedConfigurationCommandsAndExactRawPlan() throws {
        let source = try source("CollaborationDestinationRemoval.swift")
        XCTAssertTrue(source.contains("DestinationSetupJSON(response, payloadKey: \"binding_removal_plan\", action: \"preview\")"))
        XCTAssertTrue(source.contains("\"--apply-binding-removal\", \"-\""))
        XCTAssertTrue(source.contains("\"--approve-digest\", reviewed.id, \"--json\"], reviewed.rawJSON"))
        XCTAssertFalse(source.contains("--apply-local-markdown"))
        XCTAssertFalse(source.contains("FileManager"))
        XCTAssertFalse(source.contains("URLSession"))
        XCTAssertFalse(source.contains("AgentAccountProfiles"))
    }
}
