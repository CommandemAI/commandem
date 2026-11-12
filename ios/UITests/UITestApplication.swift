import XCTest

/// Scope the simulator logging workaround to apps launched by this UI target.
/// XCTest's injected AX attribute logger emits tens of thousands of default
/// records per method and can crash Apple's logging-quarantine callback.
/// Runner activities, XCTest failures and screenshot attachments stay enabled.
func commandemUITestApplication(systemLogging: Bool = false) -> XCUIApplication {
    let app = XCUIApplication()
    if !systemLogging {
        app.launchEnvironment["OS_ACTIVITY_MODE"] = "disable"
    }
    return app
}
