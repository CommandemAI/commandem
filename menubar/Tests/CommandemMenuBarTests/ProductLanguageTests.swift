import XCTest
@testable import CommandemMenuBar

final class ProductLanguageTests: XCTestCase {
    func testCanonicalWorkspaceLanguageIsCompleteAndDistinct() {
        XCTAssertEqual(ProductWorkspace.allCases.map(\.title), [
            "Command Center", "Matrix", "All signals", "Replay", "Experiments", "Automations", "Fleet", "Bridge", "Review",
        ])
        XCTAssertTrue(ProductWorkspace.allCases.allSatisfy { !$0.explanation.isEmpty })
        XCTAssertEqual(Set(ProductWorkspace.allCases.map(\.systemImage)).count,
                       ProductWorkspace.allCases.count)
    }

    func testMatrixPresentationPreservesGraphCompatibilityIdentifiers() {
        XCTAssertEqual(ProjectDetailView.Tab.graph.rawValue, "Graph")
        XCTAssertEqual(ProjectDetailView.Tab.graph.displayName, "Matrix")

        let matrix = KBCommandAction.palette.first { $0.id == "matrix" }
        XCTAssertEqual(matrix?.title, "Matrix")
        XCTAssertEqual(matrix?.command, "allGraph")
    }
}
