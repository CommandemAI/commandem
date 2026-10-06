import Foundation
import XCTest
@testable import CommandemMenuBar

final class CollaborationDestinationReferenceChoicesTests: XCTestCase {
    private typealias Catalog = CollaborationDestinationReferenceChoices.Catalog

    func testUnavailableAndSuccessfullyEmptyCatalogsAreDifferent() {
        let missing = CollaborationDestinationReferenceChoices()
        let empty = CollaborationDestinationReferenceChoices(projectNames: [], profileReferences: [])
        XCTAssertFalse(missing.projects.available)
        XCTAssertFalse(missing.profiles.available)
        XCTAssertTrue(empty.projects.available)
        XCTAssertTrue(empty.profiles.available)
        XCTAssertNotEqual(missing, empty)
        XCTAssertTrue(missing.projects.status.contains("unavailable"))
        XCTAssertTrue(empty.projects.status.contains("No selectable"))
    }

    func testProjectAndSavedProfileSelectionsPreserveExactValues() throws {
        let context = CollaborationDestinationReferenceChoices(
            projectNames: ["fixture Project", "project:Exact"], profileReferences: ["Default", "work.profile"])
        let project = try XCTUnwrap(context.projects.option(exactReference: "project:Exact"))
        let profile = try XCTUnwrap(context.profiles.option(exactReference: "work.profile"))
        XCTAssertEqual(context.projects.reference(forSelectedID: project.id, preserving: "old"), "project:Exact")
        XCTAssertEqual(context.profiles.reference(forSelectedID: profile.id, preserving: "Default"), "work.profile")
        XCTAssertNil(context.projects.option(exactReference: "project:exact"))
        XCTAssertNil(context.profiles.option(exactReference: "work.Profile"))
    }

    func testExactDuplicatesCollapseWithoutLosingUnicodeByteVariants() throws {
        let nfc = "caf\u{e9}"
        let nfd = "cafe\u{301}"
        XCTAssertEqual(nfc, nfd, "Swift's canonical String equality is not reference identity")
        let catalog = Catalog(references: [nfc, nfd, nfc, "Default", "Default"])
        XCTAssertEqual(catalog.options.count, 3)
        let first = try XCTUnwrap(catalog.option(exactReference: nfc))
        let second = try XCTUnwrap(catalog.option(exactReference: nfd))
        XCTAssertNotEqual(first.id, second.id)
        XCTAssertNotEqual(first.label, second.label)
        XCTAssertTrue(first.label.contains("UTF-8 variant"))
        XCTAssertTrue(second.label.contains("UTF-8 variant"))
        XCTAssertEqual(Data(catalog.reference(forSelectedID: first.id, preserving: "").utf8), Data(nfc.utf8))
        XCTAssertEqual(Data(catalog.reference(forSelectedID: second.id, preserving: "").utf8), Data(nfd.utf8))
        XCTAssertNotEqual(first, second)
    }

    func testChoiceOrderIDsAndVariantLabelsAreIndependentOfInputOrder() {
        let references = ["Z", "caf\u{e9}", "cafe\u{301}", "a", "Z", "A"]
        let first = Catalog(references: references)
        let second = Catalog(references: references.reversed())
        XCTAssertEqual(first, second)
        XCTAssertEqual(first.options.map(\.reference).prefix(2), ["A", "Z"])
    }

    func testUnknownStaleAndCustomOptionIDsNeverChangeCurrentReference() throws {
        let before = Catalog(references: ["registered", "removed"])
        let removed = try XCTUnwrap(before.option(exactReference: "removed"))
        let after = Catalog(references: ["registered"])
        for id in [removed.id, "unknown-id", Catalog.customID, ""] {
            let current = "existing.custom:Exact"
            XCTAssertEqual(after.reference(forSelectedID: id, preserving: current), current, id)
        }
        XCTAssertEqual(after.selectedID(for: "removed"), Catalog.customID)
        XCTAssertTrue(after.currentReferenceStatus("removed").contains("preserved"))
    }

    func testCatalogRefreshNeverSelectsDefaultOrReplacesCustomReference() {
        let current = "custom.project"
        for catalog in [Catalog(references: nil), Catalog(references: []), Catalog(references: ["Default"]),
                        Catalog(references: ["custom.project", "Default"])] {
            XCTAssertEqual(catalog.reference(forSelectedID: Catalog.customID, preserving: current), current)
            XCTAssertEqual(catalog.selectedID(for: ""), Catalog.customID)
            XCTAssertEqual(catalog.reference(forSelectedID: Catalog.customID, preserving: ""), "")
        }
    }

    func testInvalidConvenienceValuesAreOmittedButNotRewrittenAsCustom() {
        let invalid = ["", " padded", "padded ", "line\nbreak", "control\u{0000}",
                       String(repeating: "x", count: Catalog.maxReferenceBytes + 1)]
        let catalog = Catalog(references: invalid + ["valid"])
        XCTAssertEqual(catalog.options.map(\.reference), ["valid"])
        XCTAssertEqual(catalog.omittedCount, invalid.count)
        XCTAssertTrue(catalog.status.contains("omitted"))
        let onlyInvalid = Catalog(references: invalid)
        XCTAssertTrue(onlyInvalid.options.isEmpty)
        XCTAssertTrue(onlyInvalid.status.contains("omitted"))
        XCTAssertNotEqual(onlyInvalid.status, Catalog(references: []).status)
        for current in invalid {
            XCTAssertEqual(Data(catalog.reference(forSelectedID: Catalog.customID, preserving: current).utf8),
                           Data(current.utf8))
        }
    }

    func testUTF8ByteBudgetIncludesMultibyteIdentitiesAtExactBoundary() {
        let boundary = String(repeating: "🚀", count: Catalog.maxReferenceBytes / 4)
        XCTAssertEqual(boundary.utf8.count, Catalog.maxReferenceBytes)
        let catalog = Catalog(references: [boundary, boundary + "x"])
        XCTAssertEqual(catalog.options.count, 1)
        XCTAssertEqual(Data(catalog.options[0].reference.utf8), Data(boundary.utf8))
        XCTAssertEqual(catalog.omittedCount, 1)
        XCTAssertLessThanOrEqual(catalog.options[0].label.count, 81)
    }

    func testChoiceIDNamespaceCannotCollideWithCustomOption() throws {
        let values = [Catalog.customID, "reference:QQ==", "A", "B"]
        let catalog = Catalog(references: values)
        XCTAssertEqual(Set(catalog.options.map(\.id)).count, values.count)
        XCTAssertFalse(catalog.options.contains { $0.id == Catalog.customID })
        let namedCustom = try XCTUnwrap(catalog.option(exactReference: Catalog.customID))
        XCTAssertEqual(catalog.selectedID(for: Catalog.customID), namedCustom.id)
        XCTAssertEqual(catalog.reference(forSelectedID: Catalog.customID, preserving: "keep"), "keep")
    }

    func testUnavailableCatalogCanPreserveARecognizedEarlierReference() throws {
        let known = Catalog(references: ["work"])
        let id = try XCTUnwrap(known.option(exactReference: "work")).id
        let unavailable = Catalog(references: nil)
        XCTAssertEqual(unavailable.reference(forSelectedID: id, preserving: "work"), "work")
        XCTAssertEqual(unavailable.selectedID(for: "work"), Catalog.customID)
        XCTAssertFalse(unavailable.currentReferenceStatus("work").isEmpty)
    }
}
