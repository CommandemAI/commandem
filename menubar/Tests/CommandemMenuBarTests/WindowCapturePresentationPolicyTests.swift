import XCTest
@testable import CommandemMenuBar

@MainActor
final class WindowCapturePresentationPolicyTests: XCTestCase {
    func testOnlySavedViewsCaptureMarkerPresenceRequestsNonactivatingPresentation() {
        // The marker's finite-mode validation belongs to LiveSnapshot. Even a
        // present invalid value must refuse foreground fallback before validation.
        let cases: [(String, String?, Bool)] = [
            ("absent", nil, false),
            ("present-empty", "", true),
            ("normal", "normal", true),
            ("icons-only", "icons-only", true),
            ("invalid", "not-a-capture-mode", true),
        ]
        for (name, marker, expectedCapture) in cases {
            XCTAssertEqual(CommandemApp.capturePresentationRequested(savedViewsOnly: true,
                marker: marker), expectedCapture, "Saved-view fixture policy: \(name)")
            XCTAssertFalse(CommandemApp.capturePresentationRequested(savedViewsOnly: false,
                marker: marker), "Ordinary launch remains foreground-capable: \(name)")
        }
    }
}
