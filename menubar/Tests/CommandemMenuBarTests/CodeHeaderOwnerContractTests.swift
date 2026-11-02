import XCTest
@testable import CommandemMenuBar

@MainActor
final class CodeHeaderOwnerContractTests: CodePublicOwnerFixture {
    func testActualPublicCodeOwnerCanonicalCopyAndConstructionAreInert() throws {
        try proveFreshCopy("freshCopyHealthy")
    }
}
