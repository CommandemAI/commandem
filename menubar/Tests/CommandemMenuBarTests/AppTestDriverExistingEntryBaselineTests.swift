#if DEBUG
import XCTest
@testable import CommandemMenuBar

@MainActor
final class AppTestDriverExistingEntryBaselineTests: XCTestCase {
    func testAbsentDriverRequestKeepsExistingNormalDispatch() throws {
        var normal = 0, privateApp = 0
        try PrivateDemoLaunch.dispatch(environment: [:], normal: { normal += 1 }, privateDemo: { _ in privateApp += 1 })
        XCTAssertEqual(normal, 1)
        XCTAssertEqual(privateApp, 0)
    }

    func testMalformedExplicitDriverRequestRefusesBeforeAnyAppConstruction() {
        var normal = 0, privateApp = 0
        XCTAssertThrowsError(try PrivateDemoLaunch.dispatch(
            environment: ["COMMANDEM_DEBUG_APP_TEST_DRIVER_SCENARIO": "unsupported"],
            normal: { normal += 1 }, privateDemo: { _ in privateApp += 1 }),
            "EXPLICIT_DRIVER_REQUEST_FELL_THROUGH")
        XCTAssertEqual(normal + privateApp, 0, "APP_CONSTRUCTION_BEFORE_DRIVER_ADMISSION")
    }

    func testPartialDriverRootNeverFallsThroughToNormalApp() {
        var normal = 0, privateApp = 0
        XCTAssertThrowsError(try PrivateDemoLaunch.dispatch(
            environment: ["COMMANDEM_DEBUG_APP_TEST_DRIVER_ROOT": "/"],
            normal: { normal += 1 }, privateDemo: { _ in privateApp += 1 }),
            "PARTIAL_DRIVER_REQUEST_FELL_THROUGH")
        XCTAssertEqual(normal + privateApp, 0, "APP_CONSTRUCTION_BEFORE_DRIVER_ADMISSION")
    }
}
#endif
