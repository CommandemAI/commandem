import XCTest
@testable import CommandemMenuBar

@MainActor
final class SpeechPlaybackSnapshotTests: XCTestCase {
    func testSnapshotVoiceChoicesDoNotQuerySystemService() {
        var calls = 0
        let voices = SpeechPlaybackSettingsSection.settingsVoices(snapshotting: true) {
            calls += 1
            return []
        }
        print("snapshot voice supplier calls=\(calls)")
        XCTAssertEqual(calls, 0, "snapshot rendering must not block on the real speech service")
        XCTAssertTrue(voices.isEmpty, "the fixture retains the System default choice")
    }

    func testNormalVoiceChoicesStillQuerySupplier() {
        var calls = 0
        let voices = SpeechPlaybackSettingsSection.settingsVoices(snapshotting: false) {
            calls += 1
            return []
        }
        print("normal voice supplier calls=\(calls)")
        XCTAssertEqual(calls, 1, "normal settings must not silently lose the real voice catalog")
        XCTAssertTrue(voices.isEmpty)
    }
}
