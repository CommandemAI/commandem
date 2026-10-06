import Foundation
import XCTest

/// Source evidence, not live synthesized Picker or native-event certification.
final class CollaborationDestinationReferenceChoicesWiringTests: XCTestCase {
    func testValueCatalogIsPassedToExistingReviewedContent() throws {
        let view = try source("CollaborationDestinationSetupSheet.swift")
        XCTAssertTrue(view.contains("referenceChoices: CollaborationDestinationReferenceChoices = .init()"))
        XCTAssertTrue(view.contains("referenceChoices: referenceChoices,"))
        XCTAssertTrue(view.contains("catalog: referenceChoices.projects"))
        XCTAssertTrue(view.contains("catalog: referenceChoices.profiles"))
        XCTAssertTrue(view.contains("Saved Local Markdown destination references"))
        XCTAssertTrue(view.contains("not AI account Profiles"))
    }

    func testSelectionsUseExactPolicyAndExistingWholeDraftInvalidation() throws {
        let view = try source("CollaborationDestinationSetupSheet.swift")
        XCTAssertTrue(view.contains("catalog.reference(forSelectedID: selectedID,"))
        XCTAssertTrue(view.contains("preserving: value.wrappedValue"))
        XCTAssertTrue(view.contains("Text(\"Custom reference\")"))
        XCTAssertTrue(view.contains("TextField(hint, text: value)"))
        XCTAssertTrue(view.contains(".onChange(of: draft)"))
        XCTAssertTrue(view.contains("model.invalidate()"))
        XCTAssertTrue(view.contains("let capturedDraft = draft"))
        XCTAssertTrue(view.contains("model.preview(draft: capturedDraft, privacyMode: capturedPrivacy)"))
        XCTAssertTrue(view.contains("model.apply(draft: currentDraft, privacyMode: currentPrivacy)"))
        XCTAssertTrue(view.contains("PrivacyModePrefs.effective(project: draft.projectID).rawValue"))
    }

    func testChoicePathContainsNoProviderReadsNormalizationOrNewWrites() throws {
        let view = try source("CollaborationDestinationSetupSheet.swift")
        let policy = try source("CollaborationDestinationReferenceChoices.swift")
        for forbidden in ["AgentAccountProfiles", "CommandemExec.capture", "UserDefaults",
                          "setGlobal", "--sign-in", "--set-default", "--push", "--watch"] {
            XCTAssertFalse(view.contains(forbidden), forbidden)
            XCTAssertFalse(policy.contains(forbidden), forbidden)
        }
        XCTAssertFalse(view.contains("trimmingCharacters"))
        XCTAssertFalse(policy.contains("precomposedStringWithCanonicalMapping"))
        XCTAssertTrue(policy.contains("reference.utf8.elementsEqual(exactReference.utf8)"))
        XCTAssertTrue(view.contains(".onDisappear { model.cancel() }"))
        XCTAssertTrue(view.contains("privacyMode == \"incognito\""))
    }

    private func source(_ filename: String) throws -> String {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
        return try String(contentsOf: root.appendingPathComponent("Sources/CommandemMenuBar")
            .appendingPathComponent(filename), encoding: .utf8)
    }
}
