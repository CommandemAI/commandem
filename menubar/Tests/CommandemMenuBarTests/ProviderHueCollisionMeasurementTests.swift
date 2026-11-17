#if DEBUG
import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ProviderHueCollisionMeasurementTests: XCTestCase {
    private let identities: [String: NSColor] = [
        "claude": .red, "codex": .gray, "gemini": .green, "antigravity": .blue, "copilot": .magenta, "other": .purple,
    ]
    private let references: [String: NSColor] = [
        "warning": .yellow, "failure": .black, "success": .white, "disabled": .brown,
    ]
    func testIndependentEqualityControlIsDetectedButDistinctCandidateIsNot() throws {
        XCTAssertEqual(try ProviderHueMeasurement.finiteCollisions(inks: identities, references: references), [])
        var control = identities
        control["claude"] = references["warning"]
        control["codex"] = references["disabled"]
        XCTAssertEqual(Set(try ProviderHueMeasurement.finiteCollisions(inks: control, references: references)),
                       Set(["claude=warning", "codex=disabled"]))
        XCTAssertEqual(identities["claude"], .red, "the independently supplied bad input cannot edit the candidate")
        XCTAssertEqual(identities["codex"], .gray)
    }
    func testMalformedOrUnboundedIdentityAndReferenceInputsRefuse() throws {
        var missing = identities; missing.removeValue(forKey: "other")
        XCTAssertThrowsError(try ProviderHueMeasurement.finiteCollisions(inks: missing, references: references))
        var extra = identities; extra["invented"] = .blue
        XCTAssertThrowsError(try ProviderHueMeasurement.finiteCollisions(inks: extra, references: references))
        var extraReference = references; extraReference["invented"] = .blue
        XCTAssertThrowsError(try ProviderHueMeasurement.finiteCollisions(inks: identities, references: extraReference))
    }
}
#endif
