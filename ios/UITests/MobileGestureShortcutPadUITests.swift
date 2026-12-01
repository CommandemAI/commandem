import XCTest
import CoreFoundation

// These controls navigate the shipped RootView and deliver real UIKit touches.
// They are declarations only until the separately reserved native runner runs.
// Sequential XCUI calls do not certify held-touch close/profile/setting races.
final class MobileGestureShortcutPadUITests: XCTestCase {
    private var app: XCUIApplication!

    override func setUp() {
        super.setUp()
        continueAfterFailure = false
        app = commandemUITestApplication()
        app.launchEnvironment.merge([
            "COMMANDEM_IOS_DEMO": "1",
            "COMMANDEM_IOS_FORCE_SETUP": "0",
            "COMMANDEM_IOS_PROFILES": "0",
            "COMMANDEM_IOS_TAB": "needs_you",
            "COMMANDEM_IOS_SHORTCUTS_UI_TEST": "1",
            "COMMANDEM_IOS_SHORTCUTS_RESET_PREFERENCE": "1",
        ]) { _, value in value }
    }

    override func tearDown() {
        app?.terminate()
        app = nil
        super.tearDown()
    }

    func testDefaultOffOrdinaryButtonsSelectAllExistingRoots() {
        launch()
        openPanel()
        XCTAssertEqual(drawToggle.value as? String, "0")
        XCTAssertTrue(element("shortcuts.feedback").label.contains("Draw is off"))
        tap("shortcuts.close")
        assertRoot("status", dispatches: 0)

        // Independent native destination expectations, not the gesture table.
        let expected = ["chat", "fleet", "roadmap", "approvals", "status"]
        for (index, destination) in expected.enumerated() {
            openPanel()
            XCTAssertEqual(drawToggle.value as? String, "0")
            let button = element("shortcuts.action.\(destination)")
            XCTAssertGreaterThanOrEqual(button.frame.height, 44)
            button.tap()
            assertRoot(destination, dispatches: UInt64(index + 1))
        }
        capture("ordinary-five-roots-default-off")
    }

    func testExplicitOptInPersistsAndColdResetReturnsOff() {
        launch()
        openPanel()
        XCTAssertEqual(drawToggle.value as? String, "0")
        enableDraw()
        tap("shortcuts.close")
        app.terminate()
        app.launchEnvironment.removeValue(forKey: "COMMANDEM_IOS_SHORTCUTS_RESET_PREFERENCE")
        launch()
        openPanel()
        XCTAssertEqual(drawToggle.value as? String, "1")
        tap("shortcuts.close")
        app.terminate()
        app.launchEnvironment["COMMANDEM_IOS_SHORTCUTS_RESET_PREFERENCE"] = "1"
        launch()
        openPanel()
        XCTAssertEqual(drawToggle.value as? String, "0")
        assertRoot("status", dispatches: 0)
        capture("explicit-local-opt-in-reset-off")
    }

    func testStandardDirectionsSelectActualRootExactlyOnce() {
        launch()
        let controls: [(dx: CGFloat, dy: CGFloat, destination: String)] = [
            (0.80, 0.50, "chat"), (0.50, 0.20, "fleet"),
            (0.50, 0.80, "roadmap"), (0.20, 0.50, "status"),
        ]
        for (index, control) in controls.enumerated() {
            openPanel()
            enableDraw()
            stroke(dx: control.dx, dy: control.dy)
            // The debug witness survives the closed sheet without persistence.
            // A dispatch-omission control can leave it open. Inspect real input
            // delivery BEFORE a wrong-root assertion can stop the method.
            if !element("shortcuts.panel").exists { openPanel() }
            let witness = nativeWitness()
            XCTAssertEqual(witness?["direct_down"], UInt64(index + 1))
            XCTAssertEqual(witness?["direct_up"], UInt64(index + 1))
            XCTAssertEqual(witness?["candidate"], UInt64(index + 1))
            XCTAssertEqual(witness?["action_attempt"], UInt64(index + 1))
            XCTAssertEqual(witness?["outside_end"], 0)
            assertRoot(control.destination, dispatches: UInt64(index + 1))
            XCTAssertEqual(witness?["action_success"], UInt64(index + 1))
            XCTAssertEqual(witnessReason(), "performed")
            capture("standard-root-\(control.destination)")
            tap("shortcuts.close")
        }
    }

    func testOutsideReleaseCancelsBeforeInteriorHealthyRelease() {
        launch()
        openPanel()
        enableDraw()
        let pad = drawPad
        let frame = pad.frame
        let window = app.windows.firstMatch.frame
        let outsideX = frame.maxX + 6
        guard frame.width > 80, outsideX < window.maxX - 1 else {
            XCTFail("NOT-DELIVERED: this layout has no on-screen point beyond the pad end bound.")
            return
        }
        let start = pad.coordinate(withNormalizedOffset: CGVector(dx: 0.50, dy: 0.50))
        let outside = pad.coordinate(
            withNormalizedOffset: CGVector(dx: (outsideX - frame.minX) / frame.width, dy: 0.50)
        )
        start.press(forDuration: 0.10, thenDragTo: outside)
        XCTAssertTrue(element("shortcuts.panel").exists)
        assertRoot("status", dispatches: 0)
        let rejected = nativeWitness()
        // This is the delivery witness, not merely a no-action assertion.
        XCTAssertEqual(rejected?["direct_down"], 1)
        XCTAssertEqual(rejected?["direct_up"], 1,
                       "NOT-DELIVERED if UIKit cancelled before the outside end callback.")
        XCTAssertEqual(rejected?["outside_end"], 1,
                       "NOT-DELIVERED if the actual native end did not cross the production bounds guard.")
        XCTAssertEqual(rejected?["candidate"], 0)
        XCTAssertEqual(rejected?["action_attempt"], 0)
        XCTAssertEqual(witnessReason(), "outsideSurface")
        XCTAssertTrue(element("shortcuts.feedback").label.contains("End outside"))
        capture("outside-native-end-refused")

        stroke(dx: 0.80, dy: 0.50)
        assertRoot("chat", dispatches: 1)
        openPanel()
        let healthy = nativeWitness()
        XCTAssertEqual(healthy?["direct_down"], 2)
        XCTAssertEqual(healthy?["direct_up"], 2)
        XCTAssertEqual(healthy?["outside_end"], 1)
        XCTAssertEqual(healthy?["candidate"], 1)
        XCTAssertEqual(healthy?["action_success"], 1)
        capture("interior-native-end-healthy-opposite")
    }

    func testStationaryTouchCloseReopenAndOptOutDoNotDispatch() {
        launch()
        openPanel()
        enableDraw()
        drawPad.coordinate(withNormalizedOffset: CGVector(dx: 0.50, dy: 0.50)).tap()
        assertRoot("status", dispatches: 0)
        XCTAssertEqual(nativeWitness()?["direct_down"], 1)
        XCTAssertEqual(nativeWitness()?["direct_up"], 1)
        XCTAssertEqual(nativeWitness()?["candidate"], 0)
        XCTAssertEqual(witnessReason(), "empty")
        do {
            let target = try measuredSwitchTarget(drawToggle, witness: "shortcuts.native-switches", expectedOn: true)
            try measuredSwitchFresh(target)
            target.coordinate.tap()
        } catch {
            XCTFail("NOT-DELIVERED: \(error.localizedDescription)")
            return
        }
        XCTAssertEqual(drawToggle.value as? String, "0")
        XCTAssertTrue(element("shortcuts.feedback").label.contains("Draw is off"))
        tap("shortcuts.close")
        openPanel()
        XCTAssertEqual(drawToggle.value as? String, "0")
        enableDraw()
        assertRoot("status", dispatches: 0)
        XCTAssertEqual(nativeWitness()?["candidate"], 0)
        // This proves ordinary control/lifetime transitions, not overlapping
        // held-touch cancellation. That separate native criterion stays open.
        capture("stationary-close-reopen-explicit-opt-out")
    }

    func testProductionDeadlineExpiresActualHeldContact() {
        launch()
        openPanel()
        enableDraw()
        // No debug clock or fake cancel action. The production common-mode
        // timer must deliver while UIKit still owns this real held contact.
        drawPad.coordinate(withNormalizedOffset: CGVector(dx: 0.50, dy: 0.50))
            .press(forDuration: 10.6)
        assertRoot("status", dispatches: 0)
        let witness = nativeWitness()
        XCTAssertEqual(witness?["direct_down"], 1)
        XCTAssertEqual(witness?["direct_up"], 1)
        XCTAssertGreaterThanOrEqual(witness?["clock"] ?? 0, 1,
                                    "NOT-DELIVERED if the production clock never ran before up.")
        XCTAssertEqual(witness?["expired"], 1)
        XCTAssertEqual(witness?["candidate"], 0)
        XCTAssertEqual(witnessReason(), "timeout")
        XCTAssertTrue(element("shortcuts.feedback").label.contains("Time limit"))
        capture("held-native-contact-production-clock-expired")
        stroke(dx: 0.80, dy: 0.50)
        assertRoot("chat", dispatches: 1)
        openPanel()
        XCTAssertEqual(nativeWitness()?["action_success"], 1)
        XCTAssertEqual(nativeWitness()?["expired"], 1)
    }

    func testNativeStatusScrollingAndUnsentComposerRemainAvailable() {
        app.launchEnvironment["COMMANDEM_IOS_CHAT_TRANSCRIPT"] = "1"
        // The existing five-row fixture uses the existing large-text seam.
        // Actual scrolling still must be delivered; a stationary list cannot pass.
        app.launchEnvironment["COMMANDEM_IOS_SHORTCUTS_LARGE_TEXT"] = "1"
        for drawEnabled in [false, true] {
            app.terminate()
            app.launchEnvironment["COMMANDEM_IOS_SHORTCUTS_RESET_PREFERENCE"] = "1"
            launch()
            assertRoot("status", dispatches: 0)
            openPanel()
            XCTAssertEqual(drawToggle.value as? String, "0")
            if drawEnabled { enableDraw() }
            XCTAssertEqual(drawToggle.value as? String, drawEnabled ? "1" : "0")
            tap("shortcuts.close")

            let list = element("status.list")
            // The Status home is attention-first now (no status.project.* rows
            // in the demo's first screen). Use a row that is visible there: the
            // demo approval card's title text.
            let row = app.staticTexts.matching(NSPredicate(
                format: "identifier == %@ AND label == %@",
                "needsyou.approval:demo-approval", "Bash wants to run")).firstMatch
            XCTAssertTrue(list.waitForExistence(timeout: 3))
            XCTAssertTrue(row.waitForExistence(timeout: 3))
            let beforeFrame = row.frame
            guard row.isHittable, beforeFrame.intersects(list.frame),
                  beforeFrame.width > 0, beforeFrame.height > 0 else {
                XCTFail("NOT-DELIVERED: the existing Status row is not initially visible.")
                return
            }
            list.swipeUp()
            let moved = NSPredicate { _, _ in
                guard list.exists else { return false }
                if !row.exists { return true }
                return !row.frame.intersects(list.frame)
                    || row.frame.midY < beforeFrame.midY - 24
            }
            let movement = XCTNSPredicateExpectation(predicate: moved, object: nil)
            let delivered = XCTWaiter.wait(for: [movement], timeout: 3) == .completed
            let afterExists = row.exists
            let afterFrame = afterExists ? row.frame : .zero
            let afterVisible = afterExists && afterFrame.intersects(list.frame)
            print("SHORTCUTS_NATIVE_SCROLL_WITNESS draw=\(drawEnabled ? 1 : 0) "
                  + "visible_before=true visible_after=\(afterVisible) "
                  + "upward_displacement=\(afterExists ? beforeFrame.midY - afterFrame.midY : 0)")
            XCTAssertTrue(delivered,
                          "NOT-DELIVERED: native swipe did not move the existing visible Status row.")
            guard delivered else { return }
            XCTAssertTrue(list.exists)
            assertRoot("status", dispatches: 0)

            let sidebarChat = app.buttons["root.sidebar.chat"]
            if sidebarChat.exists {
                sidebarChat.tap()
            } else {
                let ordinaryChat = app.buttons["Chat"]
                XCTAssertTrue(ordinaryChat.exists)
                ordinaryChat.tap()
            }
            assertRoot("chat", dispatches: 0)
            XCTAssertTrue(element("chat.transcript").waitForExistence(timeout: 5))
            // The composer is addressed by its identifier; its "Message…" text is
            // only the placeholder, which XCUI does not match by subscript.
            let composer = element("chat.composer").firstMatch
            XCTAssertTrue(composer.waitForExistence(timeout: 3))
            composer.tap()
            composer.typeText("Unsent shortcut control")
            XCTAssertTrue((composer.value as? String)?.contains("Unsent shortcut control") == true)
            XCTAssertTrue(app.buttons["Send message"].exists)
            assertRoot("chat", dispatches: 0)
            // Never tap Send: this remains the existing demo composer.
            capture("native-scroll-and-unsent-composer-draw-\(drawEnabled ? "on" : "off")")
        }
    }

    func testLargeTextPanelKeepsOrdinaryControlsAndCloseReachable() {
        app.launchEnvironment["COMMANDEM_IOS_SHORTCUTS_LARGE_TEXT"] = "1"
        launch()
        openPanel()
        XCTAssertEqual(drawToggle.value as? String, "0")
        for destination in ["status", "chat", "fleet", "roadmap", "approvals"] {
            let button = element("shortcuts.action.\(destination)")
            XCTAssertTrue(button.isHittable)
            XCTAssertGreaterThanOrEqual(button.frame.height, 44)
        }
        XCTAssertTrue(element("shortcuts.close").isHittable)
        XCTAssertTrue(element("shortcuts.draw.support").label.contains("Direct touch only"))
        XCTAssertTrue(element("shortcuts.draw.support").label.contains("pointer input are unavailable"))
        capture("large-text-default-off-panel")
        tap("shortcuts.close")
        assertRoot("status", dispatches: 0)
    }

    // These separate controls observe preference delivery; they do not relax
    // the original immediate enableDraw assertion or certify a gesture.
    func testPreferenceWitnessSettingsHealthyDelivery() throws {
        app.launchEnvironment["COMMANDEM_IOS_SHORTCUTS_PREFERENCE_WITNESS"] = "1"
        launch()
        let baseline = try preferenceBaseline(presented: false, phase: "settings-baseline")

        let settings = app.buttons["status.settings"]
        try preferenceRequire(settings.waitForExistence(timeout: 3) && settings.isHittable,
                              "Settings entry is not delivered.")
        settings.tap()
        let setupDeadline = preferenceClock + 10
        let setting = element("settings.shortcuts.draw")
        var exposed = false
        for attempt in 0..<5 {
            let visible = setting.exists && setting.isHittable
            try preferenceWithin(setupDeadline)
            if visible { exposed = true; break }
            if attempt < 4 {
                // Setup-only scrolling exposes the existing row. It never
                // supplies an alternate Switch tap or a new view fixture.
                app.swipeUp()
                try preferenceWithin(setupDeadline)
            }
        }
        try preferenceRequire(exposed, "Existing Settings Draw row was not exposed within setup bounds.")
        try preferenceRecordSwitch(setting, target: "settings", expectedOff: true)
        let target = try measuredSwitchTarget(setting, witness: "settings.shortcuts.native-switches",
                                              expectedOn: false, deadline: setupDeadline)
        try measuredSwitchFresh(target, deadline: setupDeadline)
        let tapStart = preferenceClock
        target.coordinate.tap()
        let tapReturn = preferenceClock
        let observationDeadline = tapReturn + 5
        try preferencePrint("event", ["target": "settings", "call_start": tapStart,
                                       "call_return": tapReturn, "window_seconds": 5])
        let postAX = try preferenceAX(setting, deadline: observationDeadline)
        let doneMatches = app.buttons.matching(identifier: "Done")
        let doneCount = doneMatches.count
        try preferenceWithin(observationDeadline)
        try preferenceRequire(doneCount == 1, "Settings Done is missing or ambiguous.")
        let done = doneMatches.element(boundBy: 0)
        let doneHittable = done.isHittable
        try preferenceWithin(observationDeadline)
        try preferenceRequire(doneHittable, "Settings Done is not hittable.")
        done.tap()
        try preferenceWithin(observationDeadline)
        // The native witness is reacquired only after Settings closes. This
        // does not claim continuous Root observation behind the Settings sheet.
        try preferenceWitnessReady(deadline: observationDeadline)
        let first = try preferencePacket(phase: "settings-post-1", deadline: observationDeadline)
        let last = try preferencePacket(phase: "settings-post-2", deadline: observationDeadline)
        try preferenceRequire(first.getterSequence > baseline.1.getterSequence
                              && last.getterSequence > first.getterSequence,
                              "Settings post-tap getter route did not advance.")
        try preferenceEligible(first.projectionContext, presented: false)
        try preferenceEligible(last.projectionContext, presented: false)
        try preferenceCompleted(first, baseline: baseline.1)
        try preferenceCompleted(last, baseline: baseline.1)
        try preferenceRequire(first.sameLedger(as: last) && first.storage == last.storage,
                              "Settings final ledger or lookup was not stable across fresh packets.")
        try preferenceRequire(last.storage.kind != "invalid", "Settings lookup type is invalid.")
        try preferencePrint("settings-delivered", [
            "baseline_lookup": baseline.1.storage.json,
            "first_packet": first.json, "last_packet": last.json,
            "post_tap_ax": postAX, "observed_end": preferenceClock,
            "deadline": observationDeadline,
        ])
        try preferenceWithin(observationDeadline)
        // These actual-state expectations occur AFTER all delivered packets
        // are printed. An assignment-only compiled omission must therefore
        // retain its true entry/return and exact OFF lookup before ordinary RED.
        XCTAssertEqual(last.storage, PreferenceStorage(kind: "bool", value: true),
                       "Healthy Settings requires the actual resolved backing lookup ON.")
        XCTAssertEqual(last.after, true)
        XCTAssertEqual(postAX, "1")
    }

    func testPreferenceWitnessPadSingleTapDiagnostic() throws {
        app.launchEnvironment["COMMANDEM_IOS_SHORTCUTS_PREFERENCE_WITNESS"] = "1"
        launch()
        openPanel()
        let baseline = try preferenceBaseline(presented: true, phase: "pad-baseline")
        try preferenceRecordSwitch(drawToggle, target: "pad", expectedOff: true)
        let tapStart = preferenceClock
        drawToggle.tap()
        let tapReturn = preferenceClock
        let deadline = tapReturn + 2
        try preferencePrint("event", ["target": "pad", "call_start": tapStart,
                                       "call_return": tapReturn, "window_seconds": 2])
        // Fixed schedule, independent of apparent success. These are point
        // samples inside one two-second bound, never continuous AX monitoring.
        let offsets: [TimeInterval] = [0, 0.45, 1.10, 1.55]
        var samples: [PreferenceSample] = []
        var previousSequence = baseline.1.getterSequence
        for (index, offset) in offsets.enumerated() {
            let remaining = tapReturn + offset - preferenceClock
            if remaining > 0 { Thread.sleep(forTimeInterval: remaining) }
            try preferenceWithin(deadline)
            let packet = try preferencePacket(phase: "pad-sample-\(index + 1)", deadline: deadline)
            try preferenceRequire(packet.getterSequence > previousSequence,
                                  "Pad post-tap getter route was cached or did not advance.")
            previousSequence = packet.getterSequence
            try preferenceEligible(packet.projectionContext, presented: true)
            let ax = try preferenceAX(drawToggle, deadline: deadline)
            let sample = PreferenceSample(packet: packet, ax: ax, observedAt: preferenceClock)
            try preferencePrint("pad-sample", ["cycle": index + 1, "observed_uptime": sample.observedAt,
                                               "ax": ax, "packet": packet.json])
            try preferenceWithin(deadline)
            samples.append(sample)
        }
        try preferenceRequire(samples.count == offsets.count && samples.count <= 12,
                              "Pad fixed sample schedule was not fully delivered.")
        let finalFirst = samples[samples.count - 2].packet
        let finalLast = samples[samples.count - 1].packet
        try preferenceRequire(finalLast.getterSequence > finalFirst.getterSequence
                              && finalFirst.sameLedger(as: finalLast)
                              && finalFirst.storage == finalLast.storage,
                              "Pad final fresh packets have conflicting ledger or lookup state.")
        let verdict = try preferencePadVerdict(samples, baseline: baseline.1)
        try preferencePrint("pad-verdict", [
            "verdict": verdict, "sample_count": samples.count,
            "baseline_lookup": baseline.1.storage.json,
            "window_start": tapReturn, "window_deadline": deadline,
            "last_sample_uptime": samples.last!.observedAt,
            "continuous_ax_observation": false, "gesture_claim": false,
        ])
        try preferenceWithin(deadline)
        // This method diagnoses one tap. It never retaps, substitutes a hit
        // coordinate, asserts successful ON, draws, or replays the old RED.
    }

    // Observe the actual Settings presentation before changing any preference.
    // Screenshots and AX queries perturb timing; this is not the healthy control.
    func testPreferenceWitnessSettingsPresentationDiagnostic() throws {
        app.launchEnvironment["COMMANDEM_IOS_SHORTCUTS_PREFERENCE_WITNESS"] = "1"
        launch()
        let deadline = preferenceClock + 30

        func observe<T>(_ query: () -> T) throws -> T {
            try preferenceWithin(deadline)
            let value = query()
            try preferenceWithin(deadline)
            return value
        }

        func boundedText(_ text: String, limit: Int) -> [String: Any] {
            let bytes = Data(text.utf8)
            return ["text": String(decoding: bytes.prefix(limit), as: UTF8.self),
                    "utf8_bytes": bytes.count, "truncated": bytes.count > limit]
        }

        func matchStatus(_ count: Int) -> String {
            count == 0 ? "missing" : (count == 1 ? "unique" : "ambiguous")
        }

        let paletteLabel = "status.settings" // the Status gear (label "Settings"); the old "Appearance and accessibility" palette entry no longer exists
        let paletteMatches = app.buttons.matching(NSPredicate(
            format: "identifier == %@ OR label == %@", paletteLabel, paletteLabel
        ))

        func snapshot(_ phase: String) throws -> Bool {
            let started = preferenceClock
            let matches = app.descendants(matching: .any).matching(identifier: "settings.shortcuts.draw")
            let count = try observe { matches.count }
            var draw: [String: Any] = [
                "match_count": count, "match_status": matchStatus(count),
                "exists": NSNull(), "hittable": NSNull(), "element_type_raw": NSNull(),
                "label": NSNull(), "value_kind": "unobserved", "value": NSNull(),
                "frame_finite": NSNull(), "frame_positive": NSNull(), "frame": NSNull(),
            ]
            var visible = false
            var frameFinite = true
            if count == 1 {
                let control = matches.element(boundBy: 0)
                let exists = try observe { control.exists }
                draw["exists"] = exists
                if exists {
                    let hittable = try observe { control.isHittable }
                    let type = try observe { control.elementType }
                    let label = try observe { control.label }
                    let value = try observe { control.value }
                    let frame = try observe { control.frame }
                    frameFinite = frame.origin.x.isFinite && frame.origin.y.isFinite
                        && frame.width.isFinite && frame.height.isFinite
                    draw["hittable"] = hittable
                    draw["element_type_raw"] = type.rawValue
                    draw["label"] = boundedText(label, limit: 4_096)
                    if let text = value as? String {
                        draw["value_kind"] = "string"
                        draw["value"] = boundedText(text, limit: 4_096)
                    } else if let value {
                        draw["value_kind"] = "other"
                        draw["value"] = ["type": String(reflecting: Swift.type(of: value)),
                                         "description": boundedText(String(describing: value), limit: 4_096)]
                    } else {
                        draw["value_kind"] = "nil"
                    }
                    draw["frame_finite"] = frameFinite
                    draw["frame_positive"] = frame.width > 0 && frame.height > 0
                    if frameFinite {
                        draw["frame"] = ["x": frame.origin.x, "y": frame.origin.y,
                                         "width": frame.width, "height": frame.height]
                    }
                    visible = hittable
                }
            }
            let doneCount = try observe { app.buttons.matching(identifier: "Done").count }
            let paletteCount = try observe { paletteMatches.count }
            let hierarchy = try observe { app.debugDescription }
            _ = try observe { capture("settings-presentation-\(phase)") }
            try preferencePrint("settings-presentation-\(phase)", [
                "snapshot_start": started, "snapshot_end": preferenceClock, "deadline": deadline,
                "draw": draw, "done_match_count": doneCount, "done_match_status": matchStatus(doneCount),
                "palette_match_count": paletteCount, "palette_match_status": matchStatus(paletteCount),
                "hierarchy": boundedText(hierarchy, limit: 131_072),
                "screenshot_attachment": "settings-presentation-\(phase)",
                "continuous_observation": false, "draw_or_done_tap": false,
            ])
            try preferenceWithin(deadline)
            try preferenceRequire(count <= 1, "Settings diagnostic Draw identifier is ambiguous.")
            try preferenceRequire(frameFinite, "Settings diagnostic observed a nonfinite Draw frame.")
            return visible
        }

        let witnessMatches = app.descendants(matching: .any).matching(identifier: "shortcuts.preference-state")
        let witnessCount = try observe { witnessMatches.count }
        try preferenceRequire(witnessCount == 1, "Settings diagnostic native witness is missing or ambiguous.")
        let witness = witnessMatches.element(boundBy: 0)
        let witnessExists = try observe { witness.exists }
        try preferenceRequire(witnessExists, "Settings diagnostic native witness is missing.")
        let witnessFrame = try observe { witness.frame }
        try preferenceRequire(preferenceFiniteFrame(witnessFrame), "Settings diagnostic native witness frame is invalid.")
        let baselineFirst = try preferencePacket(phase: "settings-presentation-baseline-1", deadline: deadline)
        let baselineLast = try preferencePacket(phase: "settings-presentation-baseline-2", deadline: deadline)
        try preferenceRequire(baselineLast.getterSequence > baselineFirst.getterSequence,
                              "Settings diagnostic baseline getter route did not advance.")
        for packet in [baselineFirst, baselineLast] {
            try preferenceNoEntry(packet)
            try preferenceEligible(packet.projectionContext, presented: false)
            try preferenceRequire(!packet.projectionDraw, "Settings diagnostic baseline projection is not OFF.")
            try preferenceRequire(packet.storage == PreferenceStorage(kind: "missing", value: nil)
                                  || packet.storage == PreferenceStorage(kind: "bool", value: false),
                                  "Settings diagnostic baseline lookup is not missing or Boolean false.")
        }
        try preferenceRequire(baselineFirst.projectionContext == baselineLast.projectionContext
                              && baselineFirst.storage == baselineLast.storage,
                              "Settings diagnostic baseline context or lookup changed.")
        try preferenceWithin(deadline)
        _ = try snapshot("root-before")
        let paletteCount = try observe { paletteMatches.count }
        try preferenceRequire(paletteCount == 1, "Settings diagnostic palette is missing or ambiguous.")
        let palette = paletteMatches.element(boundBy: 0)
        let paletteExists = try observe { palette.waitForExistence(timeout: 3) }
        try preferenceRequire(paletteExists, "Settings diagnostic palette is missing.")
        let paletteHittable = try observe { palette.isHittable }
        try preferenceRequire(paletteHittable, "Settings diagnostic palette is not hittable.")
        let tapStart = preferenceClock
        _ = try observe { palette.tap() }
        try preferencePrint("settings-presentation-palette-tap", [
            "call_start": tapStart, "call_return": preferenceClock, "deadline": deadline,
        ])
        try preferenceWithin(deadline)
        var visible = try snapshot("after-palette")
        var scrolls = 0
        for index in 1...4 {
            if visible { break }
            let scrollStart = preferenceClock
            _ = try observe { app.swipeUp() }
            scrolls += 1
            try preferencePrint("settings-presentation-scroll", [
                "index": index, "call_start": scrollStart, "call_return": preferenceClock,
                "deadline": deadline,
            ])
            try preferenceWithin(deadline)
            visible = try snapshot("after-scroll-\(index)")
        }
        try preferencePrint("settings-presentation-verdict", [
            "verdict": visible ? "row-exposed" : "row-not-exposed-after-four-scrolls",
            "scrolls": scrolls, "snapshot_count": 2 + scrolls,
            "observed_end": preferenceClock, "deadline": deadline,
            "draw_or_done_tap": false, "gesture_claim": false, "product_cause_claim": false,
        ])
        try preferenceWithin(deadline)
    }

    private var drawToggle: XCUIElement { element("shortcuts.draw.enabled") }
    private var drawPad: XCUIElement { element("shortcuts.draw.pad") }

    private func launch() {
        app.launch()
        XCTAssertTrue(element("shortcuts.open").waitForExistence(timeout: 5))
        XCTAssertTrue(element("shortcuts.root-state").exists)
    }

    private func openPanel() {
        element("shortcuts.open").tap()
        XCTAssertTrue(element("shortcuts.panel").waitForExistence(timeout: 3))
        // ROOT CAUSE (reproduced on an iPhone 16/iOS 18.2 simulator, 2026-10-12):
        // the sheet's accessibility element is mounted (and so "exists") before
        // its presentation transition finishes, so an immediate isHittable
        // check on the toolbar Close button raced the animation and could read
        // false for over a second under load even though it always eventually
        // became true. This was the blocker long attributed to "shortcuts.panel
        // never appearing" -- the panel DOES appear; the very next assertion,
        // on Close, was the one that actually failed. Measured transition
        // delay on this machine ranged ~0.1s-2.1s depending on concurrent
        // system load; 5s (matching the existing "shortcuts.open" launch
        // timeout above) gives headroom without a magic number. Wait for
        // hittable rather than sampling it once.
        XCTAssertTrue(waitForHittable(element("shortcuts.close"), timeout: 5))
    }

    @discardableResult
    private func waitForHittable(_ target: XCUIElement, timeout: TimeInterval) -> Bool {
        let predicate = NSPredicate(format: "hittable == true")
        let expectation = XCTNSPredicateExpectation(predicate: predicate, object: target)
        return XCTWaiter().wait(for: [expectation], timeout: timeout) == .completed
    }

    private func enableDraw() {
        if drawToggle.value as? String == "0" {
            do {
                let target = try measuredSwitchTarget(drawToggle, witness: "shortcuts.native-switches", expectedOn: false)
                try measuredSwitchFresh(target)
                target.coordinate.tap()
            } catch {
                XCTFail("NOT-DELIVERED: \(error.localizedDescription)")
                return
            }
        }
        XCTAssertEqual(drawToggle.value as? String, "1")
        XCTAssertTrue(drawPad.isHittable)
    }

    private struct MeasuredSwitchTarget {
        let coordinate: XCUICoordinate
        let sampleUptime: TimeInterval
    }

    // XCUI exposes the label and control as one wide Switch row. Deliver the
    // positive input at the passive UIKit witness's actual UISwitch center.
    // The full-row tap in the separate negative diagnostic stays unchanged.
    private func measuredSwitchTarget(_ control: XCUIElement, witness identifier: String,
                                      expectedOn: Bool, deadline: TimeInterval? = nil) throws -> MeasuredSwitchTarget {
        func within() throws {
            if let deadline { try preferenceWithin(deadline) }
        }
        func number(_ value: Any?) throws -> Double {
            guard let value = value as? NSNumber,
                  CFGetTypeID(value) != CFBooleanGetTypeID(), value.doubleValue.isFinite else {
                throw PreferenceHold(reason: "Native switch geometry is not a finite number.")
            }
            return value.doubleValue
        }
        func rect(_ value: Any?) throws -> CGRect {
            guard let value = value as? [String: Any],
                  Set(value.keys) == Set(["x", "y", "width", "height"]) else {
                throw PreferenceHold(reason: "Native switch rectangle has unknown or missing fields.")
            }
            let frame = CGRect(x: try number(value["x"]), y: try number(value["y"]),
                               width: try number(value["width"]), height: try number(value["height"]))
            try preferenceRequire(preferenceFiniteFrame(frame), "Native switch rectangle is empty or nonfinite.")
            return frame
        }
        func jsonRect(_ frame: CGRect) -> [String: Double] {
            ["x": frame.minX, "y": frame.minY, "width": frame.width, "height": frame.height]
        }

        try within()
        let type = control.elementType
        try within()
        let hittable = control.isHittable
        try within()
        let row = control.frame
        try within()
        let ax = control.value as? String
        try within()
        // UISwitch visual rows may be shorter than ordinary action targets.
        // Keep the existing ordinary-button 44-point assertions unchanged.
        try preferenceRequire(type == .switch && hittable && preferenceFiniteFrame(row),
                              "Measured input row is not a hittable finite Switch.")
        try preferenceRequire(ax == (expectedOn ? "1" : "0"), "Measured input row has an unexpected AX state.")
        let window = app.windows.firstMatch
        let windowFrame = window.frame
        try within()
        try preferenceRequire(preferenceFiniteFrame(windowFrame) && windowFrame.contains(row),
                              "Measured Switch row is outside the actual XCUI window.")
        let matches = app.descendants(matching: .any).matching(identifier: identifier)
        let count = matches.count
        try within()
        try preferenceRequire(count == 1, "Native switch geometry witness is missing or ambiguous.")
        let raw = matches.element(boundBy: 0).value as? String
        try within()
        guard let raw, raw.utf8.count <= 64 * 1024, let data = raw.data(using: .utf8),
              let packet = try JSONSerialization.jsonObject(with: data) as? [String: Any] else {
            throw PreferenceHold(reason: "Native switch geometry witness is missing, malformed or overbound.")
        }
        try preferenceRequire(Set(packet.keys) == Set([
            "schema", "status", "coordinate_space", "uptime", "scans", "views", "count", "window_frame", "switches",
        ]), "Native switch geometry schema fields changed.")
        let schema = try preferenceInteger(packet["schema"])
        try preferenceRequire(schema == 1 && packet["status"] as? String == "observed"
                              && packet["coordinate_space"] as? String == "window",
                              "Native switch geometry refused or its schema/coordinate space is unknown.")
        let sampleUptime = try number(packet["uptime"])
        try preferenceRequire(sampleUptime > 0, "Native switch sample uptime is invalid.")
        let nativeWindow = try rect(packet["window_frame"])
        try preferenceRequire(abs(nativeWindow.minX - windowFrame.minX) <= 0.5
                              && abs(nativeWindow.minY - windowFrame.minY) <= 0.5
                              && abs(nativeWindow.width - windowFrame.width) <= 0.5
                              && abs(nativeWindow.height - windowFrame.height) <= 0.5,
                              "Native and XCUI window ownership or geometry differ.")
        guard let switches = packet["switches"] as? [[String: Any]] else {
            throw PreferenceHold(reason: "Native switch inventory is missing.")
        }
        let nativeCount = try preferenceInteger(packet["count"])
        let views = try preferenceInteger(packet["views"])
        let scans = try preferenceInteger(packet["scans"])
        try preferenceRequire(nativeCount == UInt64(switches.count) && nativeCount <= views
                              && views <= 1024 && scans > 0 && scans <= 150,
                              "Native switch inventory is incomplete or overbudget.")
        var candidates: [(CGRect, Bool)] = []
        for item in switches {
            try preferenceRequire(Set(item.keys) == Set(["frame", "isOn", "visible"]),
                                  "Native switch inventory fields changed.")
            let local = try rect(item["frame"])
            let visible = try preferenceBoolean(item["visible"])
            let isOn = try preferenceBoolean(item["isOn"])
            let screen = local.offsetBy(dx: nativeWindow.minX, dy: nativeWindow.minY)
            // A tap anywhere in the AX row toggles the switch in UIKit, so
            // requiring the native switch's CENTER inside the row is the
            // actual semantic property; requiring the whole native rect to
            // be a strict subset of the row's rect is not -- the native
            // view can legitimately extend a couple points past its
            // reported accessibility row (observed: right edge +2pt) with
            // no effect on which row a tap at that center lands in.
            let center = CGPoint(x: screen.midX, y: screen.midY)
            if visible && row.contains(center) { candidates.append((screen, isOn)) }
        }
        try preferenceRequire(candidates.count == 1, "Physical UISwitch inside the actual row is missing or ambiguous.")
        let native = candidates[0].0
        try preferenceRequire(candidates[0].1 == expectedOn, "Physical UISwitch has an unexpected baseline state.")
        let point = CGPoint(x: native.midX, y: native.midY)
        let coordinate = window.coordinate(withNormalizedOffset: CGVector(dx: 0, dy: 0))
            .withOffset(CGVector(dx: point.x - windowFrame.minX, dy: point.y - windowFrame.minY))
        let target = MeasuredSwitchTarget(coordinate: coordinate, sampleUptime: sampleUptime)
        try measuredSwitchFresh(target, deadline: deadline)
        try preferencePrint("measured-switch-target", [
            "witness": identifier, "screen_point": ["x": point.x, "y": point.y],
            "native_frame": jsonRect(native), "row_frame": jsonRect(row),
            "native_window": jsonRect(nativeWindow), "xcui_window": jsonRect(windowFrame),
            "sample_uptime": sampleUptime, "observed_uptime": preferenceClock,
        ])
        try within()
        return target
    }

    private func measuredSwitchFresh(_ target: MeasuredSwitchTarget, deadline: TimeInterval? = nil) throws {
        if let deadline { try preferenceWithin(deadline) }
        let now = preferenceClock
        try preferenceRequire(now >= target.sampleUptime && now - target.sampleUptime <= 1,
                              "Native switch geometry is stale; no fallback target or retry.")
    }

    private func stroke(dx: CGFloat, dy: CGFloat) {
        let pad = drawPad
        XCTAssertGreaterThan(pad.frame.width, 80)
        XCTAssertGreaterThan(pad.frame.height, 80)
        let start = pad.coordinate(withNormalizedOffset: CGVector(dx: 0.50, dy: 0.50))
        let end = pad.coordinate(withNormalizedOffset: CGVector(dx: dx, dy: dy))
        start.press(forDuration: 0.10, thenDragTo: end)
    }

    private func element(_ identifier: String) -> XCUIElement {
        // On iOS 18 a toolbar Button is exposed as an Other wrapper AND the
        // Button, both carrying the identifier, so an any-type query for it is
        // ambiguous and never reports hittable (observed 2026-11-11: the sheet
        // was up and Close at {324,75,53,44} while every any-type probe read
        // false). Query the actual Button type for that one control.
        if identifier == "shortcuts.close" { return app.buttons[identifier] }
        return app.descendants(matching: .any)[identifier]
    }

    private func tap(_ identifier: String) {
        let target = element(identifier)
        XCTAssertTrue(target.isHittable)
        target.tap()
    }

    private func object(_ identifier: String) -> [String: Any]? {
        let value = element(identifier)
        guard value.exists, let data = value.label.data(using: .utf8),
              let object = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else {
            XCTFail("Missing or malformed actual UI witness \(identifier).")
            return nil
        }
        return object
    }

    private func unsigned(_ value: Any?) -> UInt64? {
        guard let number = value as? NSNumber, CFGetTypeID(number) != CFBooleanGetTypeID(),
              number.doubleValue.isFinite, number.doubleValue >= 0,
              number.doubleValue <= 10_000,
              number.doubleValue.rounded(.down) == number.doubleValue else { return nil }
        return number.uint64Value
    }

    /// The three root tabs, in order. Saved shortcut ids from before the
    /// shared layout (status, chat, fleet, roadmap, approvals) still bind to a
    /// pad button; the app resolves them to these. This table is the
    /// independent expectation, not the app's own resolver.
    private static let rootTabIDs = ["needs_you", "chats", "fleet"]
    private static let resolvedRoot = [
        "status": "needs_you", "approvals": "needs_you",
        "chat": "chats", "roadmap": "fleet", "fleet": "fleet",
    ]

    /// `shortcutID` is the saved id the control carries; the root-state witness
    /// reports the resolved tab id.
    private func assertRoot(_ shortcutID: String, dispatches: UInt64) {
        guard let destination = Self.resolvedRoot[shortcutID] else {
            XCTFail("Unknown shortcut id \(shortcutID)")
            return
        }
        let witness = element("shortcuts.root-state")
        XCTAssertTrue(witness.waitForExistence(timeout: 3))
        if let before = object("shortcuts.root-state"),
           Set(before.keys) == Set(["selected", "dispatch_count"]),
           let selected = before["selected"] as? String,
           Self.rootTabIDs.contains(selected),
           let count = unsigned(before["dispatch_count"]) {
            print("SHORTCUTS_ROOT_WITNESS selected=\(selected) dispatch_count=\(count)")
        }
        let expected = NSPredicate { _, _ in
            guard let data = witness.label.data(using: .utf8),
                  let object = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else { return false }
            return object["selected"] as? String == destination
                && self.unsigned(object["dispatch_count"]) == dispatches
        }
        XCTAssertEqual(XCTWaiter.wait(
            for: [XCTNSPredicateExpectation(predicate: expected, object: nil)], timeout: 3
        ), .completed)
        guard let state = object("shortcuts.root-state") else { return }
        XCTAssertEqual(Set(state.keys), Set(["selected", "dispatch_count"]))
        XCTAssertEqual(state["selected"] as? String, destination)
        XCTAssertEqual(unsigned(state["dispatch_count"]), dispatches)
    }

    private func nativeWitness() -> [String: UInt64]? {
        guard let value = object("shortcuts.native-events") else { return nil }
        let countKeys: Set<String> = [
            "direct_down", "direct_up", "clock", "expired", "candidate",
            "action_attempt", "action_success", "outside_end",
        ]
        XCTAssertEqual(Set(value.keys), countKeys.union(["last_reason"]))
        guard value["last_reason"] is String else {
            XCTFail("Native witness has no fixed terminal reason.")
            return nil
        }
        var counts: [String: UInt64] = [:]
        for key in countKeys {
            guard let count = unsigned(value[key]) else {
                XCTFail("Native witness counter \(key) is not an unsigned integer.")
                return nil
            }
            counts[key] = count
        }
        let allowedReasons: Set<String> = [
            "idle", "capturing", "candidate", "performed", "empty", "unbound",
            "disabledBinding", "unsupportedPlatform", "unsupportedSurface", "unknownAction",
            "actionUnavailable", "projectRequired", "noNativeMenu", "invalidCoordinates",
            "invalidTimestamp", "outOfOrderTimestamp", "segmentLimit", "escape",
            "windowDeactivated", "appBackgrounded", "viewRemoved", "platformCancelled",
            "timeout", "lostRelease", "additionalTouch", "outsideSurface",
            "accessibilityArbitration", "tapSlopExceeded", "originUnavailable", "windowChanged",
            "viewChanged", "paneChanged", "projectChanged", "sessionChanged",
            "contextChanged", "bindingsChanged",
        ]
        guard let reason = value["last_reason"] as? String, allowedReasons.contains(reason) else {
            XCTFail("Native witness contains an unknown fixed reason.")
            return nil
        }
        let fields = counts.keys.sorted().map { "\($0)=\(counts[$0]!)" }.joined(separator: " ")
        print("SHORTCUTS_NATIVE_WITNESS \(fields) last_reason=\(reason)")
        return counts
    }

    private func witnessReason() -> String? {
        object("shortcuts.native-events")?["last_reason"] as? String
    }

    private func capture(_ name: String) {
        let attachment = XCTAttachment(screenshot: app.screenshot())
        attachment.name = name
        attachment.lifetime = .keepAlways
        add(attachment)
    }

    // The dedicated preference instrument has a separate value schema. None
    // of these readers changes the existing label-based gesture witnesses.
    private struct PreferenceContext: Equatable {
        let contextRevision: UInt64
        let bindingRevision: UInt64
        let selected: String
        let configured: Bool
        let demo: Bool
        let profilePresent: Bool
        let presented: Bool
        let sessionPresent: Bool
        let active: Bool
        let exhausted: Bool

        func samePredicates(as other: Self) -> Bool {
            selected == other.selected && configured == other.configured
                && demo == other.demo && profilePresent == other.profilePresent
                && presented == other.presented && sessionPresent == other.sessionPresent
                && active == other.active && exhausted == other.exhausted
        }
    }

    private struct PreferenceStorage: Equatable {
        let kind: String
        let value: Bool?

        var json: [String: Any] {
            ["kind": kind, "value": value.map { $0 as Any } ?? NSNull()]
        }
    }

    private struct PreferencePacket {
        let getterSequence: UInt64
        let entries: UInt64
        let returns: UInt64
        let overflow: Bool
        let requested: Bool?
        let before: Bool?
        let after: Bool?
        let returnPath: String
        let entryContext: PreferenceContext?
        let returnContext: PreferenceContext?
        let projectionDraw: Bool
        let projectionContext: PreferenceContext
        let storage: PreferenceStorage
        let json: [String: Any]

        func sameLedger(as other: Self) -> Bool {
            entries == other.entries && returns == other.returns
                && overflow == other.overflow && requested == other.requested
                && before == other.before && after == other.after
                && returnPath == other.returnPath && entryContext == other.entryContext
                && returnContext == other.returnContext
        }
    }

    private struct PreferenceSample {
        let packet: PreferencePacket
        let ax: String
        let observedAt: TimeInterval
    }

    private struct PreferenceHold: Error, LocalizedError {
        let reason: String
        var errorDescription: String? { "HOLD: \(reason)" }
    }

    private var preferenceClock: TimeInterval { ProcessInfo.processInfo.systemUptime }

    private func preferenceRequire(_ condition: @autoclosure () -> Bool, _ reason: String) throws {
        if !condition() { throw PreferenceHold(reason: reason) }
    }

    private func preferenceWithin(_ deadline: TimeInterval) throws {
        try preferenceRequire(preferenceClock <= deadline,
                              "Preference observation deadline expired; no restart or extension.")
    }

    private func preferencePrint(_ phase: String, _ object: [String: Any]) throws {
        let data = try JSONSerialization.data(withJSONObject: object, options: [.sortedKeys])
        guard let text = String(data: data, encoding: .utf8) else {
            throw PreferenceHold(reason: "Preference observation could not be serialized.")
        }
        print("SHORTCUTS_PREFERENCE_WITNESS phase=\(phase) json=\(text)")
    }

    private func preferenceInteger(_ value: Any?) throws -> UInt64 {
        guard let number = value as? NSNumber,
              CFGetTypeID(number) != CFBooleanGetTypeID(),
              Set(["c", "s", "i", "l", "q", "C", "S", "I", "L", "Q"])
                .contains(String(cString: number.objCType)),
              number.doubleValue.isFinite, number.doubleValue >= 0,
              number.doubleValue <= 10_000,
              number.doubleValue.rounded(.down) == number.doubleValue else {
            throw PreferenceHold(reason: "Preference witness integer is missing, Boolean, floating or out of bounds.")
        }
        return number.uint64Value
    }

    private func preferenceBoolean(_ value: Any?) throws -> Bool {
        guard let number = value as? NSNumber, CFGetTypeID(number) == CFBooleanGetTypeID() else {
            throw PreferenceHold(reason: "Preference witness flag is not a genuine Boolean.")
        }
        return number.boolValue
    }

    private func preferenceNullableBoolean(_ value: Any?) throws -> Bool? {
        if value is NSNull { return nil }
        return try preferenceBoolean(value)
    }

    private func preferenceContext(_ value: Any?) throws -> PreferenceContext {
        let keys: Set<String> = [
            "context_revision", "binding_revision", "selected", "configured", "demo",
            "profile_present", "presented", "session_present", "active", "exhausted",
        ]
        guard let object = value as? [String: Any], Set(object.keys) == keys,
              let selected = object["selected"] as? String,
              Set(["status", "chat", "fleet", "roadmap", "approvals"]).contains(selected) else {
            throw PreferenceHold(reason: "Preference witness context has invalid fixed fields.")
        }
        return try PreferenceContext(
            contextRevision: preferenceInteger(object["context_revision"]),
            bindingRevision: preferenceInteger(object["binding_revision"]), selected: selected,
            configured: preferenceBoolean(object["configured"]), demo: preferenceBoolean(object["demo"]),
            profilePresent: preferenceBoolean(object["profile_present"]),
            presented: preferenceBoolean(object["presented"]),
            sessionPresent: preferenceBoolean(object["session_present"]),
            active: preferenceBoolean(object["active"]), exhausted: preferenceBoolean(object["exhausted"])
        )
    }

    private func preferenceNullableContext(_ value: Any?) throws -> PreferenceContext? {
        if value is NSNull { return nil }
        return try preferenceContext(value)
    }

    private func preferenceStorage(_ value: Any?) throws -> PreferenceStorage {
        guard let object = value as? [String: Any], Set(object.keys) == Set(["kind", "value"]),
              let kind = object["kind"] as? String, Set(["missing", "bool", "invalid"]).contains(kind) else {
            throw PreferenceHold(reason: "Preference resolved lookup has invalid fixed fields.")
        }
        if kind == "bool" {
            return PreferenceStorage(kind: kind, value: try preferenceBoolean(object["value"]))
        }
        try preferenceRequire(object["value"] is NSNull, "Non-Boolean lookup must have a null value.")
        return PreferenceStorage(kind: kind, value: nil)
    }

    private func preferenceWitnessReady(deadline: TimeInterval? = nil) throws {
        let matches = app.descendants(matching: .any).matching(identifier: "shortcuts.preference-state")
        let count = matches.count
        if let deadline { try preferenceWithin(deadline) }
        try preferenceRequire(count == 1, "Preference native witness is missing or duplicated.")
        let witness = matches.element(boundBy: 0)
        let exists = witness.exists
        if let deadline { try preferenceWithin(deadline) }
        let frame = witness.frame
        if let deadline { try preferenceWithin(deadline) }
        try preferenceRequire(exists && preferenceFiniteFrame(frame),
                              "Preference native witness has no finite nonzero frame.")
        // This deliberately noninteractive witness need not be hittable.
    }

    private func preferencePacket(phase: String, deadline: TimeInterval? = nil) throws -> PreferencePacket {
        if let deadline { try preferenceWithin(deadline) }
        // Only the value query runs on every sample. Setup separately proves
        // uniqueness/frame; the native sequence proves this route is live.
        let raw = element("shortcuts.preference-state").value as? String
        let observedAt = preferenceClock
        if let deadline { try preferenceWithin(deadline) }
        guard let raw, let data = raw.data(using: .utf8), data.count <= 16_384,
              let object = try JSONSerialization.jsonObject(with: data) as? [String: Any] else {
            throw PreferenceHold(reason: "Preference native value is missing or malformed.")
        }
        let keys: Set<String> = [
            "schema", "getter_sequence", "entries", "returns", "overflow", "requested",
            "before", "after", "return_path", "entry_context", "return_context", "projection", "storage",
        ]
        try preferenceRequire(Set(object.keys) == keys, "Preference native schema fields changed.")
        let schema = try preferenceInteger(object["schema"])
        try preferenceRequire(schema == 1, "Preference native schema is unknown.")
        guard let path = object["return_path"] as? String,
              Set(["none", "early_equal", "completed"]).contains(path),
              let projection = object["projection"] as? [String: Any],
              Set(projection.keys) == Set(["draw_enabled", "context"]) else {
            throw PreferenceHold(reason: "Preference native return path or projection is invalid.")
        }
        let packet = try PreferencePacket(
            getterSequence: preferenceInteger(object["getter_sequence"]),
            entries: preferenceInteger(object["entries"]), returns: preferenceInteger(object["returns"]),
            overflow: preferenceBoolean(object["overflow"]),
            requested: preferenceNullableBoolean(object["requested"]),
            before: preferenceNullableBoolean(object["before"]), after: preferenceNullableBoolean(object["after"]),
            returnPath: path, entryContext: preferenceNullableContext(object["entry_context"]),
            returnContext: preferenceNullableContext(object["return_context"]),
            projectionDraw: preferenceBoolean(projection["draw_enabled"]),
            projectionContext: preferenceContext(projection["context"]),
            storage: preferenceStorage(object["storage"]), json: object
        )
        try preferenceRequire(!packet.overflow, "Preference native counters overflowed.")
        try preferencePrint(phase, ["observed_uptime": observedAt, "packet": object])
        if let deadline { try preferenceWithin(deadline) }
        return packet
    }

    private func preferenceEligible(_ context: PreferenceContext, presented: Bool) throws {
        try preferenceRequire(context.selected == "status" && context.configured && context.demo
                              && !context.profilePresent && context.presented == presented
                              && context.sessionPresent == presented && context.active && !context.exhausted,
                              "Preference observation root or presentation eligibility changed.")
    }

    private func preferenceNoEntry(_ packet: PreferencePacket) throws {
        try preferenceRequire(packet.entries == 0 && packet.returns == 0
                              && packet.requested == nil && packet.before == nil && packet.after == nil
                              && packet.returnPath == "none" && packet.entryContext == nil
                              && packet.returnContext == nil,
                              "Zero-entry preference ledger has fabricated or conflicting fields.")
    }

    private func preferenceBaseline(presented: Bool, phase: String) throws -> (PreferencePacket, PreferencePacket) {
        try preferenceWitnessReady()
        let first = try preferencePacket(phase: "\(phase)-1")
        let last = try preferencePacket(phase: "\(phase)-2")
        try preferenceRequire(last.getterSequence > first.getterSequence,
                              "Preference baseline getter route was cached or did not advance.")
        for packet in [first, last] {
            try preferenceNoEntry(packet)
            try preferenceEligible(packet.projectionContext, presented: presented)
            try preferenceRequire(!packet.projectionDraw,
                                  "Preference baseline projection is not OFF.")
            try preferenceRequire(packet.storage == PreferenceStorage(kind: "missing", value: nil)
                                  || packet.storage == PreferenceStorage(kind: "bool", value: false),
                                  "Preference baseline lookup is not missing or genuine Boolean false.")
        }
        try preferenceRequire(first.projectionContext == last.projectionContext && first.storage == last.storage,
                              "Preference baseline context or exact resolved lookup changed.")
        return (first, last)
    }

    private func preferenceCompleted(_ packet: PreferencePacket, baseline: PreferencePacket) throws {
        try preferenceRequire(packet.entries == 1 && packet.returns == 1 && packet.requested == true
                              && packet.before == false && packet.after != nil && packet.returnPath == "completed",
                              "One actual true entry and completed preference return was not delivered.")
        guard let entry = packet.entryContext, let returned = packet.returnContext else {
            throw PreferenceHold(reason: "Completed preference call has no actual entry/return context.")
        }
        try preferenceRequire(entry == baseline.projectionContext && returned.samePredicates(as: entry)
                              && entry.contextRevision < 10_000 && entry.bindingRevision < 10_000
                              && returned.contextRevision == entry.contextRevision + 1
                              && returned.bindingRevision == entry.bindingRevision + 1,
                              "Preference setter entry or exact revision increments were not delivered.")
        try preferenceRequire(packet.projectionContext == entry || packet.projectionContext == returned,
                              "Preference captured projection has an unrelated context transition.")
        // Captured projection may still be the entry value. Neither it nor a
        // completed return substitutes for the independent resolved lookup.
    }

    private func preferenceFiniteFrame(_ frame: CGRect) -> Bool {
        frame.origin.x.isFinite && frame.origin.y.isFinite
            && frame.width.isFinite && frame.height.isFinite && frame.width > 0 && frame.height > 0
    }

    private func preferenceRecordSwitch(_ control: XCUIElement, target: String, expectedOff: Bool) throws {
        let type = control.elementType
        let hittable = control.isHittable
        let frame = control.frame
        let ax = control.value as? String
        try preferenceRequire(type == .switch && hittable && preferenceFiniteFrame(frame),
                              "Controlled preference element is not a hittable finite Switch.")
        try preferenceRequire(ax == "0" || ax == "1", "Controlled Switch AX value is not Boolean-shaped.")
        if expectedOff { try preferenceRequire(ax == "0", "Controlled preference Switch is not initially OFF.") }
        try preferencePrint("switch-before", [
            "target": target, "element_type": "switch", "hittable": hittable,
            "frame": ["x": frame.minX, "y": frame.minY, "width": frame.width, "height": frame.height],
            "ax": ax!, "observed_uptime": preferenceClock,
        ])
    }

    private func preferenceAX(_ control: XCUIElement, deadline: TimeInterval) throws -> String {
        try preferenceWithin(deadline)
        let value = control.value as? String
        try preferenceWithin(deadline)
        guard let value, value == "0" || value == "1" else {
            throw PreferenceHold(reason: "Post-tap Switch AX query is missing or malformed.")
        }
        return value
    }

    private func preferencePadVerdict(_ samples: [PreferenceSample], baseline: PreferencePacket) throws -> String {
        guard let last = samples.last else { throw PreferenceHold(reason: "Pad observation has no delivered samples.") }
        for sample in samples {
            try preferenceRequire(sample.packet.entries <= 1 && sample.packet.returns <= 1
                                  && sample.packet.storage.kind != "invalid",
                                  "Pad has multiple requests or an invalid resolved lookup.")
            if sample.packet.entries == 0 {
                try preferenceNoEntry(sample.packet)
                try preferenceRequire(sample.packet.projectionContext == baseline.projectionContext,
                                      "Pad zero-entry projection has an unrelated context transition.")
            } else {
                try preferenceCompleted(sample.packet, baseline: baseline)
            }
        }
        let entries = samples.map { $0.packet.entries }
        try preferenceRequire(zip(entries, entries.dropFirst()).allSatisfy { $0.0 <= $0.1 },
                              "Pad actual entry count went backwards.")
        if last.packet.entries == 0 {
            return "setter-treatment-unobserved-hit-versus-binding-route-unknown"
        }
        if last.packet.storage == baseline.storage {
            return "completed-return-with-resolved-lookup-still-off-refusal-or-reversion-cause-unknown"
        }
        let on = PreferenceStorage(kind: "bool", value: true)
        try preferenceRequire(last.packet.storage == on, "Pad final OFF lookup changed its exact missing/false kind.")
        if samples.allSatisfy({ $0.packet.storage == on && $0.ax == "0" }) {
            return "sampled-on-lookup-ax-zero-discrepancy-cause-unknown"
        }
        if let zero = samples.firstIndex(where: { $0.packet.storage == on && $0.ax == "0" }),
           samples.dropFirst(zero + 1).contains(where: { $0.packet.storage == on && $0.ax == "1" }) {
            return "bounded-observed-ax-zero-to-one-settling-original-immediate-red-preserved"
        }
        if samples.first?.packet.storage == on && samples.allSatisfy({ $0.packet.storage == on && $0.ax == "1" }) {
            return "initial-post-observation-current-consistency-only"
        }
        throw PreferenceHold(reason: "Pad mixed lookup/AX samples do not discriminate a preregistered verdict.")
    }
}
