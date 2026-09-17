import XCTest
@testable import CommandemMenuBar

final class VoiceCaptureTests: XCTestCase {
    func testSilenceEndpointArmsOnlyAfterNonemptyPartialSpeech() {
        XCTAssertFalse(VoiceCaptureEndpoint.shouldArm(for: "", isFinal: false))
        XCTAssertFalse(VoiceCaptureEndpoint.shouldArm(for: "   ", isFinal: false))
        XCTAssertTrue(VoiceCaptureEndpoint.shouldArm(for: "hello", isFinal: false))
        XCTAssertFalse(VoiceCaptureEndpoint.shouldArm(for: "hello", isFinal: true))
    }

    func testManualStopCanWaitWithoutCompletingCapture() {
        var finalizer = VoiceCaptureFinalizer()
        finalizer.updatePartial("hello from commandem")

        XCTAssertFalse(finalizer.completed)
        XCTAssertEqual(finalizer.partial, "hello from commandem")
    }

    func testFinalResultIsDeliveredExactlyOnce() {
        var finalizer = VoiceCaptureFinalizer()

        XCTAssertEqual(finalizer.final("final transcript"), .deliver("final transcript"))
        XCTAssertEqual(finalizer.timedOut(), .none)
        XCTAssertEqual(finalizer.failed("late failure"), .none)
    }

    func testTimeoutPreservesBestPartial() {
        var finalizer = VoiceCaptureFinalizer()
        finalizer.updatePartial("best partial")

        XCTAssertEqual(finalizer.timedOut(), .deliver("best partial"))
    }

    func testEmptyTimeoutExplainsNoSpeech() {
        var finalizer = VoiceCaptureFinalizer()

        XCTAssertEqual(
            finalizer.timedOut(),
            .fail("No speech was detected. Check the selected microphone and try again."))
    }

    func testRecognitionFailureKeepsUsablePartial() {
        var finalizer = VoiceCaptureFinalizer()
        finalizer.updatePartial("usable words")

        XCTAssertEqual(finalizer.failed("recognizer unavailable"), .deliver("usable words"))
    }
}

final class MicDevicesTests: XCTestCase {
    func testEveryCatalogInputResolvesBackToCoreAudio() throws {
        let devices = MicDevices.inputs()
        guard !devices.isEmpty else { throw XCTSkip("No audio inputs on this test host") }
        for device in devices {
            XCTAssertNotNil(MicDevices.deviceID(forUID: device.uid), device.name)
        }
    }

    func testSavedAppInputRemainsRepresentableInPicker() throws {
        let domain = UserDefaults.standard.persistentDomain(
            forName: "com.scarcrux.commandem.menubar")
        guard let uid = domain?[micDeviceUIDKey] as? String, !uid.isEmpty else {
            throw XCTSkip("No saved Commandem microphone on this test host")
        }
        // A saved microphone that is no longer CONNECTED (unplugged since it
        // was chosen) is a host condition, not a regression -- its device can
        // neither be resolved nor listed, so there is nothing to assert.
        guard MicDevices.deviceID(forUID: uid) != nil else {
            throw XCTSkip("Saved microphone \(uid) is not currently connected")
        }
        XCTAssertTrue(MicDevices.inputs().contains(where: { $0.uid == uid }),
                      "a connected, resolvable saved mic must appear in the picker inputs")
    }
}
