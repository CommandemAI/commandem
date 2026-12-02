import Foundation
import XCTest

// The submitted identity must match the launch: marketing version 1.0.0, the
// ai.commandem bundle id, and an export-compliance answer baked into the
// Info.plist so TestFlight never stops on that question. Written red against
// the 0.2.0 spec.
final class ReleaseIdentityTests: XCTestCase {
    private func spec() throws -> String {
        let url = IOSSourceTree.root.appendingPathComponent("project.yml")
        return try String(contentsOf: url, encoding: .utf8)
    }

    func testMarketingVersionIsTheLaunchVersion() throws {
        XCTAssertTrue(try spec().contains("MARKETING_VERSION: \"1.0.0\""))
    }

    func testBundleIdentifierIsTheSubmittedOne() throws {
        XCTAssertTrue(try spec().contains("PRODUCT_BUNDLE_IDENTIFIER: ai.commandem\n"))
    }

    func testExportComplianceIsDeclaredExempt() throws {
        XCTAssertTrue(try spec().contains("ITSAppUsesNonExemptEncryption: false"))
    }
}
