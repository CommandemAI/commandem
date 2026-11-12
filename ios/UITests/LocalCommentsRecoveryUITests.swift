import XCTest

// These tests navigate the shipped SwiftUI view. The transport runs inside the
// app process; the UI runner observes only its synthetic accessibility ledger.
// The original baseline reproduced false empty after a failed first read.
// Retained cases verify C1 recovery and calibration; broader cases stay archived.
final class LocalCommentsRecoveryUITests: XCTestCase {
    private var app: XCUIApplication!
    private let draftText = "Draft preserved by read retry"
    private let receiptBody = "Fixture receipt body"

    override func setUp() {
        super.setUp()
        continueAfterFailure = false
    }

    override func tearDown() {
        app?.terminate()
        app = nil
        super.tearDown()
    }

    func testInitialReadFailureAndReadOnlyRetry() {
        openFixture("initial-failure", holdInitialRead: true)
        waitForLedger(["runtimeGET": "1", "runtimePOST": "0", "completed": "0",
                       "invalid": "0", "dynamicType": "large"])
        XCTAssertTrue(app.staticTexts["Loading comments…"].exists,
                      "The failed read must first pass through actual loading UI")
        capture("initial-held-loading-before-release")
        tap(element("comments.local.fixture.release.initial-read"))
        waitForRuntime(get: 1)
        // Instrument guard: completion alone does not prove the API/catch rendered 503.
        let readError = element("comments.local.read.error")
        XCTAssertTrue(readError.waitForExistence(timeout: 2),
                      "Missing the actual read-error selector invalidates this transport sample")
        let received503 = NSPredicate { _, _ in readError.label == "Server returned 503." }
        let responseWitness = XCTNSPredicateExpectation(predicate: received503, object: nil)
        XCTAssertEqual(XCTWaiter.wait(for: [responseWitness], timeout: 2), .completed,
                       "Only the original API 503 catch/render can qualify this transport sample")
        capture("initial-failed-get-before-recovery-assertion")

        // Authentic baseline failure: the original view shows false empty.
        XCTAssertFalse(app.staticTexts["No local comments yet."].exists)
        XCTAssertTrue(element("comments.local.read.error").waitForExistence(timeout: 2))
        let retry = reveal(element("comments.local.retry"))
        XCTAssertTrue(retry.isHittable)
        enterDraft(draftText)
        tap(retry)
        waitForRuntime(get: 2)
        XCTAssertTrue(app.staticTexts["No local comments yet."].waitForExistence(timeout: 2))
        XCTAssertEqual(composerValue(), draftText)
        XCTAssertFalse(element("comments.local.read.error").exists)
        assertRuntime(get: 2, post: 0)
        capture("initial-read-retry-verified-empty-draft-kept")
    }

    func testInitialReadErrorSelectorPositiveControl() {
        openFixture("initial-failure")
        waitForRuntime(get: 1)
        capture("initial-read-error-selector-positive-control")
        // Stage A tags the existing error Text without changing its catch or
        // copy. This must PASS before missing stale-error UI can convict C2.
        XCTAssertTrue(element("comments.local.read.error").waitForExistence(timeout: 2))
        assertRuntime(get: 1, post: 0)
    }

    func testVerifiedEmptyOppositeControl() {
        openFixture("verified-empty")
        waitForRuntime(get: 1)
        capture("successful-empty-opposite-control")
        XCTAssertTrue(app.staticTexts["No local comments yet."].waitForExistence(timeout: 2))
        XCTAssertFalse(element("comments.local.read.error").exists)
        XCTAssertFalse(element("comments.local.retry").exists)
        assertRuntime(get: 1, post: 0)
    }

    func testCalibrationRejectsAlwaysSuccessTransport() {
        openFixture("calibration-always-success", expectCalibrationPass: false)
        waitForLedger(["ready": "0", "calibration": "failed", "calGET": "1", "calPOST": "1",
                       "calDeniedPOST": "0", "calAcceptedPOST": "1", "calCompleted": "2",
                       "runtimeGET": "0", "runtimePOST": "0", "invalid": "0"])
        capture("always-success-calibration-rejected")
    }

    func testCalibrationRejectsGETOnlyRecorderWithoutNetworkFallback() {
        openFixture("calibration-get-only", expectCalibrationPass: false)
        waitForLedger(["ready": "0", "calibration": "failed", "calGET": "1", "calPOST": "0",
                       "calDeniedPOST": "0", "calAcceptedPOST": "0", "calCompleted": "2", "runtimeGET": "0", "runtimePOST": "0",
                       "invalid": "1"])
        capture("get-only-under-recording-calibration-rejected")
    }

    // Composer Done sample only. Existing cases and helpers remain unchanged.
    func testComposerDonePreservesDraftWithoutReadOrPost() throws {
        openFixture("initial-failure")
        let expected = C2ExpectedRead(mode: "initial-failure", ordinal: 1, outcome: "status503")
        let terminal = NSPredicate { [weak self] _, _ in
            guard let self else { return false }
            return (try? self.c2ReadCheckpoint(expected)) != nil
        }
        _ = XCTWaiter.wait(for: [XCTNSPredicateExpectation(predicate: terminal, object: nil)], timeout: 5)
        var baseline = composerDoneObserve("baseline_unfocused", expected: expected, empty: true)
        let baselineOK = baseline.checkpointState == "valid_unchanged" && baseline.draftState == "empty"
            && baseline.keyboardCount == 0 && !baseline.keyboardExists
            && baseline.doneCount == 0 && !baseline.doneExists && baseline.composerUsable
        if !baselineOK { baseline.packet["failure_stage"] = "baseline" }
        try composerDoneEmit(baseline.packet)
        guard baselineOK, let checkpoint = baseline.checkpoint else {
            try composerDoneInvalid("Unfocused/empty baseline or terminal checkpoint was not delivered")
        }

        composer().tap()
        _ = app.keyboards.firstMatch.waitForExistence(timeout: 2)
        _ = app.buttons["comments.local.dismiss-keyboard"].waitForExistence(timeout: 2)
        var focused = composerDoneObserve("focused_empty_draft_control", expected: expected,
                                           checkpoint: checkpoint, empty: true)
        let focusedOK = composerDoneReady(focused, draft: "empty")
        if !focusedOK { focused.packet["failure_stage"] = "focus_empty" }
        try composerDoneEmit(focused.packet)
        guard focusedOK else { try composerDoneInvalid("Empty focused composer has no qualified usable Done") }

        composer().typeText(draftText)
        var before = composerDoneObserve("before_done_tap", expected: expected, checkpoint: checkpoint)
        let beforeOK = composerDoneReady(before, draft: "exact_existing_synthetic")
        if !beforeOK { before.packet["failure_stage"] = "pre_tap" }
        if beforeOK {
            do { try composerDoneCapture("composer-done-keyboard-present-before-tap", observation: before) }
            catch { before.packet["failure_stage"] = "artifact_capture" }
        }
        try composerDoneEmit(before.packet)
        guard beforeOK, before.packet["failure_stage"] as? String == "none" else {
            try composerDoneInvalid("Typed draft, pre-tap control or actual capture was not qualified")
        }

        // One directly identified treatment, with no reveal or alternate action.
        app.buttons["comments.local.dismiss-keyboard"].tap()
        let tapCheckpoint = try? c2ReadCheckpoint(expected)
        let absent = NSPredicate { [weak self] _, _ in self?.app.keyboards.count == 0 }
        let waiter = XCTWaiter.wait(for: [XCTNSPredicateExpectation(predicate: absent, object: nil)], timeout: 2)
        var after = composerDoneObserve("after_done_wait", expected: expected, checkpoint: checkpoint)
        after.packet["action"] = "done_tap_returned"
        after.packet["waiter_result_name"] = composerDoneWaiterName(waiter)
        after.packet["waiter_result_raw"] = waiter.rawValue
        let bounded = waiter == .completed || waiter == .timedOut
        let unchanged = tapCheckpoint == checkpoint && after.checkpointState == "valid_unchanged"
            && after.draftState == "exact_existing_synthetic"
        let absentNow = after.keyboardCount == 0 && !after.keyboardExists
        let presentNow = after.keyboardCount == 1 && after.keyboardExists
            && composerDoneInside(after.keyboardFrame, window: after.windowFrame)
        let postGeometry = after.composerFrame != nil && after.windowFrame != nil
            && (absentNow || presentNow) && (after.doneCount == 0 && !after.doneExists
                || after.doneCount == 1 && after.doneExists
                    && composerDoneInside(after.doneFrame, window: after.windowFrame))
        let passed = bounded && unchanged && postGeometry && waiter == .completed && absentNow
        let nonpass = bounded && unchanged && postGeometry && presentNow
        if !unchanged {
            after.packet["failure_stage"] = "post_checkpoint"
            if tapCheckpoint == nil { after.packet["checkpoint_state"] = "unavailable" }
            else if tapCheckpoint != checkpoint { after.packet["checkpoint_state"] = "drifted" }
        }
        else if !bounded || waiter != .completed { after.packet["failure_stage"] = "wait" }
        else if !passed { after.packet["failure_stage"] = "post_snapshot" }
        if unchanged {
            do { try composerDoneCapture("composer-done-post-tap-observation", observation: after) }
            catch { after.packet["failure_stage"] = "artifact_capture" }
        }
        // Actual enum, numerical count, fresh checkpoint/draft and geometry
        // reach the retained raw stream before any outcome assertion.
        try composerDoneEmit(after.packet)
        guard after.packet["failure_stage"] as? String != "artifact_capture" else {
            try composerDoneInvalid("Neutral post capture or capture checkpoint was not qualified")
        }
        if passed {
            try composerDoneRaw("COMPOSER_DONE_PASS\n")
        } else if nonpass {
            try composerDoneRaw("COMPOSER_DONE_BEHAVIOR_NONPASS\n")
            XCTFail("BEHAVIOR_NONPASS: Actual keyboard remains at the bounded post observation")
        } else {
            try composerDoneInvalid("Unsupported/incomplete post observation or changed draft/checkpoint")
        }
    }

    private struct ComposerDoneObservation {
        var packet: [String: Any]
        let checkpoint: C2Checkpoint?
        let checkpointState: String
        let draftState: String
        let keyboardCount: Int
        let keyboardExists: Bool
        let doneCount: Int
        let doneExists: Bool
        let doneEnabled: Bool?
        let doneHittable: Bool?
        let windowFrame: CGRect?
        let keyboardFrame: CGRect?
        let doneFrame: CGRect?
        let composerFrame: CGRect?
        let composerUsable: Bool
    }

    private func composerDoneObserve(_ phase: String, expected: C2ExpectedRead,
                                     checkpoint: C2Checkpoint? = nil, empty: Bool = false) -> ComposerDoneObservation {
        var current: C2Checkpoint?, checkpointState = "unavailable"
        do {
            current = try c2ReadCheckpoint(expected)
            checkpointState = checkpoint == nil || current == checkpoint ? "valid_unchanged" : "drifted"
        } catch let error as C2InstrumentInvalid {
            switch error.reason {
            case "Missing or mismatched fixed witness": checkpointState = "unavailable"
            case "Read, calibration, size or terminal outcome mismatch": checkpointState = "drifted"
            default: checkpointState = "malformed"
            }
        } catch { checkpointState = "unavailable" }
        // Convert only strings already accepted by the unchanged strict parser.
        func cells(_ text: String) -> [String: String] {
            Dictionary(uniqueKeysWithValues: text.split(separator: ";").map {
                let parts = $0.split(separator: "=", omittingEmptySubsequences: false)
                return (String(parts[0]), String(parts[1]))
            })
        }
        let field = composer(), value = field.exists ? field.value as? String : nil
        let draftState: String
        if let value {
            draftState = empty && (value.isEmpty || value == "Comment") ? "empty"
                : value == draftText ? "exact_existing_synthetic" : "mismatch"
        } else { draftState = "unavailable" }
        let keyboards = app.keyboards, keyboard = keyboards.firstMatch
        // Type-qualified: a keyboard-toolbar Button is exposed on iOS 18 as an
        // Other wrapper AND the Button carrying the same identifier, so an
        // any-type query always counts 2 and the exactly-one gate below could
        // never qualify (done_match_count 2 in the failing witness).
        let dones = app.buttons.matching(identifier: "comments.local.dismiss-keyboard")
        let done = dones.firstMatch, window = app.windows.firstMatch
        let keyboardCount = keyboards.count, keyboardExists = keyboard.exists
        let doneCount = dones.count, doneExists = done.exists
        func frame(_ target: XCUIElement, queried: Bool) -> CGRect? {
            guard queried else { return nil }
            let result = target.frame
            return c2ValidFrame(result) ? result : nil
        }
        let w = frame(window, queried: window.exists)
        let k = frame(keyboard, queried: keyboardCount == 1 && keyboardExists)
        let d = frame(done, queried: doneCount == 1 && doneExists)
        let c = frame(field, queried: field.exists)
        let enabled = doneCount == 1 && doneExists ? done.isEnabled : nil
        let hittable = doneCount == 1 && doneExists ? done.isHittable : nil
        let null = NSNull()
        let frames: [String: CGRect?] = ["window_frame": w, "keyboard_frame": k,
                                       "done_frame": d, "composer_frame": c]
        var qualifications: [String: String] = [:]
        for (name, rectangle) in frames {
            let absenceAllowed = phase == "baseline_unfocused" || phase == "after_done_wait"
            let absent = absenceAllowed && (name == "keyboard_frame" && keyboardCount == 0 && !keyboardExists
                || name == "done_frame" && doneCount == 0 && !doneExists)
            qualifications[name] = rectangle != nil ? "observed_finite" : absent ? "absent_not_queried" : "unknown"
        }
        var packet: [String: Any] = [
            "schema": 1, "case": "composer_done_preserves_draft", "phase": phase,
            "transport": current.map { cells($0.transport) } as Any? ?? null,
            "read_handler": current.map { cells($0.handler) } as Any? ?? null,
            "checkpoint_state": checkpointState, "draft_state": draftState,
            "keyboard_count": keyboardCount, "keyboard_exists": keyboardExists,
            "done_match_count": doneCount, "done_exists": doneExists,
            "done_enabled": enabled as Any? ?? null, "done_hittable": hittable as Any? ?? null,
            "frame_qualifications": qualifications, "action": "none",
            "waiter_result_name": "not_run", "waiter_result_raw": null, "failure_stage": "none"
        ]
        for (name, rectangle) in frames { packet[name] = rectangle.map(c2Frame) as Any? ?? null }
        return ComposerDoneObservation(packet: packet, checkpoint: current, checkpointState: checkpointState,
            draftState: draftState, keyboardCount: keyboardCount, keyboardExists: keyboardExists,
            doneCount: doneCount, doneExists: doneExists, doneEnabled: enabled, doneHittable: hittable,
            windowFrame: w, keyboardFrame: k, doneFrame: d, composerFrame: c,
            composerUsable: field.exists && field.isHittable && composerDoneInside(c, window: w))
    }

    private func composerDoneInside(_ frame: CGRect?, window: CGRect?) -> Bool {
        guard let frame, let window else { return false }
        return window.contains(frame)
    }

    /// With a hardware keyboard attached to the simulator (the host Mac's, the
    /// default here: AutomaticMinimizationEnabled in the device's keyboard
    /// preferences) iOS minimizes the software keyboard to its input-accessory
    /// bar. XCUI still reports one keyboard element but parks its frame below
    /// the window (observed 0,924,393x233 in a 393x852 window, stable for 3s,
    /// not an animation), while the toolbar Done sits on screen. The Done
    /// control stays required to be on screen, hittable and unique, so this
    /// only accepts the minimized keyboard, never a missing Done.
    private func composerDoneKeyboardMinimized(_ frame: CGRect?, window: CGRect?) -> Bool {
        guard let frame, let window else { return false }
        return frame.minY >= window.maxY && frame.width > 0 && frame.height > 0
    }

    private func composerDoneReady(_ observation: ComposerDoneObservation, draft: String) -> Bool {
        observation.checkpointState == "valid_unchanged" && observation.draftState == draft
            && observation.keyboardCount == 1 && observation.keyboardExists
            && observation.doneCount == 1 && observation.doneExists
            && observation.doneEnabled == true && observation.doneHittable == true
            && observation.composerUsable
            && (composerDoneInside(observation.keyboardFrame, window: observation.windowFrame)
                || composerDoneKeyboardMinimized(observation.keyboardFrame, window: observation.windowFrame))
            && composerDoneInside(observation.doneFrame, window: observation.windowFrame)
    }

    private func composerDoneWaiterName(_ result: XCTWaiter.Result) -> String {
        switch result {
        case .completed: return "completed"
        case .timedOut: return "timedOut"
        case .incorrectOrder: return "incorrectOrder"
        case .invertedFulfillment: return "invertedFulfillment"
        case .interrupted: return "interrupted"
        @unknown default: return "unknown"
        }
    }

    private func composerDoneRaw(_ text: String) throws {
        try FileHandle.standardOutput.write(contentsOf: Data(text.utf8))
    }

    private func composerDoneEmit(_ packet: [String: Any]) throws {
        do {
            let data = try JSONSerialization.data(withJSONObject: packet, options: [.sortedKeys])
            guard let text = String(data: data, encoding: .utf8) else {
                throw C2InstrumentInvalid(reason: "Raw packet is not UTF8")
            }
            try composerDoneRaw("C2_COMPOSER_DONE_WITNESS_V1 " + text + "\n")
        } catch { try composerDoneInvalid("Raw observational packet could not be emitted") }
    }

    private func composerDoneCapture(_ name: String, observation: ComposerDoneObservation) throws {
        guard let checkpoint = observation.checkpoint,
              try c2ReadCheckpoint(checkpoint.expected) == checkpoint else {
            throw C2InstrumentInvalid(reason: "Capture checkpoint unavailable or changed")
        }
        let screenshot = XCUIScreen.main.screenshot(), png = screenshot.pngRepresentation
        guard png.count >= 24, Array(png.prefix(8)) == [137, 80, 78, 71, 13, 10, 26, 10] else {
            throw C2InstrumentInvalid(reason: "Capture is not an actual dimensioned PNG")
        }
        func dimension(_ offset: Int) -> UInt32 {
            (UInt32(png[offset]) << 24) | (UInt32(png[offset + 1]) << 16)
                | (UInt32(png[offset + 2]) << 8) | UInt32(png[offset + 3])
        }
        guard dimension(16) > 0, dimension(20) > 0 else {
            throw C2InstrumentInvalid(reason: "Capture has empty PNG dimensions")
        }
        var geometry = observation.packet
        geometry["pngWidth"] = Int(dimension(16))
        geometry["pngHeight"] = Int(dimension(20))
        let data = try JSONSerialization.data(withJSONObject: geometry, options: [.sortedKeys])
        guard let text = String(data: data, encoding: .utf8) else {
            throw C2InstrumentInvalid(reason: "Capture geometry is not UTF8")
        }
        let image = XCTAttachment(screenshot: screenshot)
        image.name = name
        image.lifetime = .keepAlways
        add(image)
        for (suffix, value) in [("-transport-and-delivered-size", checkpoint.transport),
                                ("-read-handler", checkpoint.handler), ("-viewport-geometry", text)] {
            let attachment = XCTAttachment(string: value)
            attachment.name = name + suffix
            attachment.lifetime = .keepAlways
            add(attachment)
        }
        guard try c2ReadCheckpoint(checkpoint.expected) == checkpoint else {
            throw C2InstrumentInvalid(reason: "Capture changed the full checkpoint")
        }
    }

    private func composerDoneInvalid(_ reason: String, file: StaticString = #filePath,
                                     line: UInt = #line) throws -> Never {
        do { try composerDoneRaw("COMPOSER_DONE_INVALID_INSTRUMENT\n") }
        catch { /* Missing raw delivery remains INVALID, never qualified. */ }
        XCTFail("INVALID_INSTRUMENT: \(reason)", file: file, line: line)
        throw C2InstrumentInvalid(reason: reason)
    }

    private struct C2ExpectedRead: Equatable {
        let mode: String
        let ordinal: Int
        let outcome: String
    }

    private struct C2Checkpoint: Equatable {
        let expected: C2ExpectedRead
        let transport: String
        let handler: String
    }


    private struct C2InstrumentInvalid: LocalizedError {
        let reason: String
        var errorDescription: String? { "INVALID_INSTRUMENT: \(reason)" }
    }


    private func c2ParseWitness(_ identifier: String, keys: Set<String>) throws -> (String, [String: String]) {
        let marker = element(identifier)
        guard marker.exists, let value = marker.value as? String, marker.label == value else {
            throw C2InstrumentInvalid(reason: "Missing or mismatched fixed witness")
        }
        var parsed: [String: String] = [:]
        for cell in value.split(separator: ";", omittingEmptySubsequences: false) {
            let parts = cell.split(separator: "=", omittingEmptySubsequences: false)
            guard parts.count == 2, !parts[0].isEmpty, !parts[1].isEmpty,
                  parsed[String(parts[0])] == nil else {
                throw C2InstrumentInvalid(reason: "Malformed or duplicate fixed witness cell")
            }
            parsed[String(parts[0])] = String(parts[1])
        }
        guard Set(parsed.keys) == keys else {
            throw C2InstrumentInvalid(reason: "Wrong fixed witness key set")
        }
        return (value, parsed)
    }

    private func c2ReadCheckpoint(_ expected: C2ExpectedRead) throws -> C2Checkpoint {
        let transportExpected = [
            "case": expected.mode, "ready": "1", "calibration": "pass",
            "calGET": "1", "calPOST": "1", "calDeniedPOST": "1", "calAcceptedPOST": "0",
            "calCompleted": "2", "runtimeGET": String(expected.ordinal), "runtimePOST": "0",
            "invalid": "0", "completed": String(expected.ordinal), "dynamicType": "large"
        ]
        let handlerExpected = ["schema": "1", "acceptedRead": String(expected.ordinal),
                               "terminalRead": String(expected.ordinal), "outcome": expected.outcome,
                               "invalid": "0"]
        let transport = try c2ParseWitness("comments.local.fixture.ledger",
                                           keys: Set(transportExpected.keys))
        let handler = try c2ParseWitness("comments.local.fixture.read-handler",
                                         keys: Set(handlerExpected.keys))
        guard transport.1 == transportExpected, handler.1 == handlerExpected else {
            throw C2InstrumentInvalid(reason: "Read, calibration, size or terminal outcome mismatch")
        }
        return C2Checkpoint(expected: expected, transport: transport.0, handler: handler.0)
    }


    private func c2ValidFrame(_ frame: CGRect) -> Bool {
        frame.minX.isFinite && frame.minY.isFinite && frame.maxX.isFinite && frame.maxY.isFinite
            && frame.width > 0 && frame.height > 0
    }


    private func c2Frame(_ frame: CGRect) -> [String: Double] {
        ["x": Double(frame.minX), "y": Double(frame.minY),
         "width": Double(frame.width), "height": Double(frame.height)]
    }

    private func checkReadability(accessibility: Bool) {
        let size = accessibility ? "accessibility5" : "large"
        openFixture("readability", accessibility: accessibility)
        waitForRuntime(get: 1, dynamicType: size)
        XCTAssertTrue(reveal(app.staticTexts["Readable parent comment"]).isHittable)
        let created = app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "Created 2026-10-01 12:00 UTC")).firstMatch
        XCTAssertTrue(reveal(created).isHittable)
        let edited = app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "Edited 2026-10-02 13:30 UTC")).firstMatch
        XCTAssertTrue(reveal(edited).isHittable)
        let author = app.staticTexts["Fixture author · Local"].firstMatch
        XCTAssertTrue(reveal(author).isHittable)
        capture("readability-\(size)-author-created-edited")

        XCTAssertTrue(reveal(app.staticTexts["Reply with loaded parent"]).isHittable)
        XCTAssertTrue(reveal(app.staticTexts["Reply to Fixture author · Local"]).isHittable)
        capture("readability-\(size)-loaded-parent-context")
        XCTAssertTrue(reveal(app.staticTexts["[deleted]"]).isHittable)
        XCTAssertTrue(reveal(app.staticTexts["Reply to a deleted comment"]).isHittable)
        XCTAssertFalse(app.staticTexts["DELETED BODY MUST NOT APPEAR"].exists)
        capture("readability-\(size)-deleted-parent-without-body")
        XCTAssertTrue(reveal(app.staticTexts["Reply to unloaded parent"]).isHittable)
        let unloaded = app.staticTexts["Reply to a comment not loaded here"].firstMatch
        XCTAssertTrue(reveal(unloaded).isHittable)
        XCTAssertTrue(reveal(app.staticTexts["Reply to unknown parent"]).isHittable)
        XCTAssertFalse(app.staticTexts["unknown-fixture-parent"].exists)
        XCTAssertTrue(reveal(app.staticTexts["Showing the newest 6 of 8 comments."]).isHittable)
        assertRuntime(get: 1, post: 0, dynamicType: size)
        capture("readability-\(size)-unloaded-unknown-truncated")
    }

    private func openFixture(_ mode: String, accessibility: Bool = false,
                             expectCalibrationPass: Bool = true, holdInitialRead: Bool = false) {
        app = commandemUITestApplication()
        app.launchEnvironment["COMMANDEM_IOS_DEMO"] = "1"
        app.launchEnvironment["COMMANDEM_IOS_FORCE_SETUP"] = "0"
        app.launchEnvironment["COMMANDEM_IOS_PROFILES"] = "0"
        app.launchEnvironment["COMMANDEM_IOS_TAB"] = "roadmap"
        app.launchEnvironment["COMMANDEM_IOS_COMMENTS_FIXTURE"] = mode
        app.launchEnvironment["COMMANDEM_IOS_COMMENTS_HOLD_INITIAL_READ"] = holdInitialRead ? "1" : "0"
        app.launchArguments = ["-UIPreferredContentSizeCategoryName",
                               accessibility ? "UICTContentSizeCategoryAccessibilityExtraExtraExtraLarge"
                                             : "UICTContentSizeCategoryL"]
        app.launch()
        let mission = app.staticTexts["Mobile usefulness hardening"].firstMatch
        XCTAssertTrue(mission.waitForExistence(timeout: 8))
        tap(reveal(mission))
        XCTAssertTrue(element("comments.local.thread").waitForExistence(timeout: 5))
        XCTAssertTrue(element("comments.local.fixture.ledger").waitForExistence(timeout: 5),
                      "Missing app-process ledger invalidates this transport sample")
        waitForLedger(["case": mode])
        if expectCalibrationPass { assertCalibrationEventually() }
    }

    private func element(_ identifier: String) -> XCUIElement {
        app.descendants(matching: .any).matching(identifier: identifier).firstMatch
    }

    private func readLedger() -> [String: String] {
        let witness = element("comments.local.fixture.ledger")
        guard witness.exists, let value = witness.value as? String else { return [:] }
        var result: [String: String] = [:]
        for cell in value.split(separator: ";", omittingEmptySubsequences: false) {
            let parts = cell.split(separator: "=", maxSplits: 1, omittingEmptySubsequences: false)
            guard parts.count == 2, result[String(parts[0])] == nil else { return [:] }
            result[String(parts[0])] = String(parts[1])
        }
        return result
    }

    private func waitForLedger(_ expected: [String: String], timeout: TimeInterval = 5,
                               file: StaticString = #filePath, line: UInt = #line) {
        let predicate = NSPredicate { [weak self] _, _ in
            guard let values = self?.readLedger() else { return false }
            return expected.allSatisfy { values[$0.key] == $0.value }
        }
        let expectation = XCTNSPredicateExpectation(predicate: predicate, object: nil)
        let result = XCTWaiter.wait(for: [expectation], timeout: timeout)
        if result != .completed {
            capture("ledger-witness-failure")
            // Ledger values are allowlisted synthetic values, never observed
            // credentials, request URLs, bodies or arbitrary server errors.
            XCTFail("Expected fixture ledger \(expected); observed \(readLedger())", file: file, line: line)
        }
    }

    private func assertCalibrationEventually() {
        waitForLedger(["ready": "1", "calibration": "pass", "calGET": "1", "calPOST": "1",
                       "calDeniedPOST": "1", "calAcceptedPOST": "0", "calCompleted": "2", "invalid": "0"])
    }

    private func waitForRuntime(get: Int, post: Int = 0, dynamicType: String? = nil) {
        var expected = ["runtimeGET": String(get), "runtimePOST": String(post),
                        "completed": String(get + post), "invalid": "0"]
        if let dynamicType { expected["dynamicType"] = dynamicType }
        waitForLedger(expected)
        assertCalibrationEventually()
    }

    private func assertRuntime(get: Int, post: Int, dynamicType: String? = nil) {
        waitForRuntime(get: get, post: post, dynamicType: dynamicType)
        let value = element("comments.local.fixture.ledger").value as? String ?? "missing"
        let attachment = XCTAttachment(string: value)
        attachment.name = "synthetic-app-process-transport-ledger"
        attachment.lifetime = .keepAlways
        add(attachment)
    }

    private func composer() -> XCUIElement {
        let field = app.textFields["comments.local.draft"].firstMatch
        if field.exists { return field }
        let view = app.textViews["comments.local.draft"].firstMatch
        if view.exists { return view }
        return element("comments.local.draft")
    }

    private func composerValue() -> String? { composer().value as? String }

    private func enterDraft(_ text: String) {
        let field = reveal(composer())
        XCTAssertTrue(field.isHittable)
        field.tap()
        field.typeText(text)
        XCTAssertEqual(composerValue(), text)
    }

    private func waitForComposerEmpty() {
        let predicate = NSPredicate { [weak self] _, _ in
            guard let value = self?.composerValue() else { return false }
            return value.isEmpty || value == "Comment"
        }
        let expectation = XCTNSPredicateExpectation(predicate: predicate, object: nil)
        XCTAssertEqual(XCTWaiter.wait(for: [expectation], timeout: 3), .completed)
    }

    @discardableResult
    private func reveal(_ target: XCUIElement) -> XCUIElement {
        if target.exists && target.isHittable { return target }
        let beforeGET = Int(readLedger()["runtimeGET"] ?? "")
        for _ in 0..<8 {
            app.swipeUp()
            if !navigationReadUnchanged(beforeGET) { return target }
            if target.exists && target.isHittable { return target }
        }
        for _ in 0..<8 {
            app.swipeDown()
            if !navigationReadUnchanged(beforeGET) { return target }
            if target.exists && target.isHittable { return target }
        }
        return target
    }

    private func navigationReadUnchanged(_ beforeGET: Int?) -> Bool {
        guard let beforeGET else { return true } // Before entering the fixture.
        guard Int(readLedger()["runtimeGET"] ?? "") == beforeGET else {
            capture("invalid-navigation-caused-extra-read")
            XCTFail("Visibility navigation changed the request count; sample is invalid")
            return false
        }
        return true
    }

    private func tap(_ target: XCUIElement) {
        XCTAssertTrue(target.exists)
        XCTAssertTrue(target.isHittable)
        target.tap()
    }

    private func pullToRefresh(expectedGET: Int) {
        for _ in 0..<3 {
            if Int(readLedger()["runtimeGET"] ?? "") == expectedGET { return }
            // Put the thread at its leading edge; the resulting request count
            // must discriminate a genuine refresh from an ineffective gesture.
            let thread = element("comments.local.thread")
            let start = thread.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.18))
            let end = thread.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.85))
            start.press(forDuration: 0.1, thenDragTo: end)
            let seen = NSPredicate { [weak self] _, _ in
                Int(self?.readLedger()["runtimeGET"] ?? "") == expectedGET
            }
            if XCTWaiter.wait(for: [XCTNSPredicateExpectation(predicate: seen, object: nil)], timeout: 2) == .completed {
                return
            }
        }
        capture("invalid-pull-refresh-no-get-witness")
        XCTFail("Pull-to-refresh did not produce the expected app-process GET; sample is invalid")
    }

    private func capture(_ name: String) {
        let screenshot = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        screenshot.name = name
        screenshot.lifetime = .keepAlways
        add(screenshot)
        let ledger = XCTAttachment(string: element("comments.local.fixture.ledger").value as? String ?? "missing")
        ledger.name = name + "-transport-and-delivered-size"
        ledger.lifetime = .keepAlways
        add(ledger)
    }
}
