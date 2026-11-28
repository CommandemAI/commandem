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

    func testFinalOnlyCaptureNeverFallsBackToAPartial() {
        var onError = VoiceCaptureFinalizer()
        onError.deliversPartialFallback = false
        onError.updatePartial("run")
        XCTAssertEqual(onError.failed("boom"), .fail("boom"))

        var onTimeout = VoiceCaptureFinalizer()
        onTimeout.deliversPartialFallback = false
        onTimeout.updatePartial("run")
        guard case .fail = onTimeout.timedOut() else {
            return XCTFail("a timeout must not deliver the last partial")
        }

        var onFinal = VoiceCaptureFinalizer()
        onFinal.deliversPartialFallback = false
        XCTAssertEqual(onFinal.final("run it"), .deliver("run it"))
        XCTAssertEqual(onFinal.failed("late"), .none)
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

    func testOwnedSavedInputRemainsRepresentableInPicker() throws {
        // Use a connected catalog input saved only in this test's owned suite.
        // Never inspect the installed app's microphone choice.
        guard let selected = MicDevices.inputs().first(where: {
            MicDevices.deviceID(forUID: $0.uid) != nil
        }) else {
            throw XCTSkip("No connected microphone is available for this test fixture")
        }
        let suiteName = "commandem-mic-picker-test-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suiteName),
                                     "The owned microphone preference suite must be available")
        defer { defaults.removePersistentDomain(forName: suiteName) }
        defaults.set(selected.uid, forKey: micDeviceUIDKey)
        let uid = try XCTUnwrap(defaults.string(forKey: micDeviceUIDKey),
                                "The owned microphone preference must contain its seeded input")
        guard uid == selected.uid else {
            XCTFail("The owned microphone preference must round-trip unchanged")
            return
        }
        // Disconnection after selection is a host condition, not a regression.
        // Keep diagnostics categorical so no device UID or name is exported.
        guard MicDevices.deviceID(forUID: uid) != nil else {
            throw XCTSkip("Owned microphone fixture is not currently connected")
        }
        XCTAssertTrue(MicDevices.inputs().contains(where: { $0.uid == uid }),
                      "a connected, resolvable saved mic must appear in the picker inputs")
    }
}
