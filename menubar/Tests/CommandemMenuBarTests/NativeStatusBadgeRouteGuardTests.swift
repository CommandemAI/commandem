import Foundation
import XCTest

final class NativeStatusBadgeRouteGuardTests: XCTestCase {
    func testStatusPreferenceIsObservedOnlyByTheHostAndDeliveredAsPlainNativeInput() throws {
        let sources = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("Sources/CommandemMenuBar")
        let source = try String(contentsOf: sources.appendingPathComponent("ChatTabBarAppKit.swift"), encoding: .utf8)
        XCTAssertTrue(source.contains("@AppStorage(StatusPalette.styleKey)"))
        XCTAssertTrue(source.contains("@AppStorage(StatusPalette.cbSafeKey)"), "Legacy CVD choice still migrates through the existing resolver")
        XCTAssertGreaterThanOrEqual(source.components(separatedBy: "statusStyle: statusStyle").count - 1, 3)
        let native = try XCTUnwrap(source.range(of: "final class ChatTabBarView:"))
        let nativeSource = String(source[native.lowerBound...])
        XCTAssertFalse(nativeSource.contains("StatusPalette.style"), "No preference-backed status lookup in a native chip/apply")
        XCTAssertFalse(nativeSource.contains("TestPrefsOverride.defaults"))
        let window = try String(contentsOf: sources.appendingPathComponent("CommandemWindow.swift"), encoding: .utf8)
        XCTAssertFalse(window.contains("@AppStorage(StatusPalette.styleKey)"), "Do not add another root-window subscription")
        XCTAssertTrue(window.contains("IconStatusBadgeAppearance.statusColour(signal:"))
    }
}
