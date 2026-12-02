import XCTest

/// Control for `make swift-test-batch-vm`: a check must be able to fail.
/// With COMMANDEM_PLANT_TEST_FAILURE=1 this test fails on purpose, so the batch
/// must exit non-zero; without it the test passes. Never set the variable in
/// ordinary runs. It reads nothing else and touches no app state.
final class PlantedFailureControlTests: XCTestCase {
    func testPlantedFailureOnlyWhenRequested() {
        if ProcessInfo.processInfo.environment["COMMANDEM_PLANT_TEST_FAILURE"] == "1" {
            XCTFail("planted failure (COMMANDEM_PLANT_TEST_FAILURE=1): the batch must go red")
        }
    }
}
