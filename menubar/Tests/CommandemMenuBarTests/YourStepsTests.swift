import XCTest
@testable import CommandemMenuBar

private final class CallLog: @unchecked Sendable {
    private let lock = NSLock()
    private var entries: [String] = []
    private var mainFlags: [Bool] = []
    func record(_ s: String) {
        lock.lock(); entries.append(s); mainFlags.append(Thread.isMainThread); lock.unlock()
    }
    var calls: [String] { lock.lock(); defer { lock.unlock() }; return entries }
    var anyOnMain: Bool { lock.lock(); defer { lock.unlock() }; return mainFlags.contains(true) }
}

private struct RecordingRunner: YourStepRunner {
    let log: CallLog
    var succeed = true
    var stderr = ""
    func done(project: String, taskID: String) async -> YourStepResult {
        log.record("done \(project) \(taskID)"); return succeed ? .success : .failure(stderr)
    }
    func snooze(project: String, taskID: String, hours: Int) async -> YourStepResult {
        log.record("snooze \(project) \(taskID) \(hours)"); return succeed ? .success : .failure(stderr)
    }
}

@MainActor
final class YourStepsTests: XCTestCase {
    private func step(_ id: String = "owner_step:P:t-1", anchor: String? = "latest") -> YourStep {
        YourStep(id: id, project: "P", taskID: "t-1", title: "Create the record", anchor: anchor)
    }

    // MARK: note parsing

    func testNoteSegmentsSeparateTextLinkAndCommand() {
        let segs = StepNoteParser.segments("Open https://example.com/apps now.\n$ xcrun altool --list-apps\nRun `make install` after.")
        XCTAssertTrue(segs.contains(.link(URL(string: "https://example.com/apps")!)))
        XCTAssertTrue(segs.contains(.command("xcrun altool --list-apps")))
        XCTAssertTrue(segs.contains(.command("make install")))
        XCTAssertTrue(segs.contains(.text("Open")))
    }

    func testNoteWithoutMarkupIsOneTextSegment() {
        XCTAssertEqual(StepNoteParser.segments("Pick the signing provider."), [.text("Pick the signing provider.")])
        XCTAssertEqual(StepNoteParser.segments(""), [])
    }

    // MARK: Done and Snooze call the verb off main

    func testDoneRunsTheVerbOffMainAndHidesTheCard() async {
        let log = CallLog()
        let c = YourStepsController(runner: RecordingRunner(log: log))
        let s = step()
        await c.markDone(s)
        XCTAssertEqual(log.calls, ["done P t-1"])
        XCTAssertFalse(log.anyOnMain, "the verb must not run on the main thread")
        XCTAssertTrue(c.visible([s]).isEmpty)
        XCTAssertNil(c.failure)
    }

    func testSnoozeRunsTheVerbOffMain() async {
        let log = CallLog()
        let c = YourStepsController(runner: RecordingRunner(log: log))
        await c.snooze(step(), hours: 4)
        XCTAssertEqual(log.calls, ["snooze P t-1 4"])
        XCTAssertFalse(log.anyOnMain)
    }

    func testFailedVerbRestoresTheCardAndSaysSo() async {
        let c = YourStepsController(runner: RecordingRunner(log: CallLog(), succeed: false))
        let s = step()
        await c.markDone(s)
        XCTAssertEqual(c.visible([s]), [s], "a failed Done must not hide the step")
        XCTAssertNotNil(c.failure)
    }

    func testFailedVerbShowsTheVerbsOwnReason() async {
        let c = YourStepsController(runner: RecordingRunner(log: CallLog(), succeed: false,
            stderr: "commandem: a push holds the build slot\nsecond line\n"))
        await c.markDone(step())
        XCTAssertEqual(c.failure, "Could not update \"Create the record\": a push holds the build slot. Nothing was changed.")
    }

    func testRealRunnerCapturesStderrOfAFailingVerb() async throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("yoursteps-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        let script = dir.appendingPathComponent("fake-commandem")
        try "#!/bin/sh\necho 'commandem: roadmap is locked' >&2\nexit 1\n".write(to: script, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: script.path)
        let c = YourStepsController(runner: CommandemYourStepRunner(commandemPath: script.path))
        await c.markDone(step())
        XCTAssertEqual(c.failure, "Could not update \"Create the record\": roadmap is locked. Nothing was changed.")
    }

    func testResultReasonFallsBackWhenStderrIsEmpty() async {
        XCTAssertEqual(YourStepResult.failure("  \n").reason, "")
        let c = YourStepsController(runner: RecordingRunner(log: CallLog(), succeed: false))
        await c.markDone(step())
        XCTAssertEqual(c.failure, "Could not update \"Create the record\". Nothing was changed.")
    }

    func testVerbArguments() {
        XCTAssertEqual(CommandemYourStepRunner.doneArgs(project: "P", taskID: "t-1"), ["owner-steps", "P", "--done", "t-1"])
        XCTAssertEqual(CommandemYourStepRunner.snoozeArgs(project: "P", taskID: "t-1", hours: 24),
                       ["owner-steps", "P", "--snooze", "t-1", "--for", "24h"])
    }

    // MARK: wire to item to step

    private func wire(_ json: String) throws -> NextItemWire {
        try JSONDecoder().decode(NextItemWire.self, from: Data(json.utf8))
    }

    func testOwnerStepWireDecodesIntoAStep() throws {
        let w = try wire(#"""
        {"id":"owner_step:P:t-1","kind":"owner_step","project":"P","reason":"Create the record","ref":"t-1",
         "category":"your_steps","mission_id":"m-1","mission_title":"Ship","note":"$ make install",
         "chat_session":"claude:tab-1","anchor":"msg-9","age":"2d"}
        """#)
        let item = NeedsYouBuilder.item(from: w)
        XCTAssertEqual(item.kind, .ownerStep)
        let s = YourStep(item: item)
        XCTAssertEqual(s?.taskID, "t-1")
        XCTAssertEqual(s?.missionTitle, "Ship")
        XCTAssertEqual(s?.anchor, "msg-9")
        XCTAssertEqual(s?.note, "$ make install")
        XCTAssertEqual(NeedsYouCategoryVocab.yourSteps.rawValue, "your_steps")
    }

    func testUnreadableAnswerDetectionGetsAPlainReason() throws {
        let w = try wire(#"""
        {"id":"owner_step:P:t-9","kind":"owner_step","project":"P","reason":"Pick","ref":"t-9",
         "category":"your_steps","step_kind":"decision","answer_status":"unreadable","answer_note":"anchor_not_found"}
        """#)
        let s = try XCTUnwrap(YourStep(item: NeedsYouBuilder.item(from: w)))
        XCTAssertEqual(s.answerNote, "anchor_not_found")
        let line = try XCTUnwrap(YourStepCardText.unreadableLine(status: s.answerStatus, note: s.answerNote))
        XCTAssertTrue(line.contains("too far back"))
        XCTAssertFalse(line.contains("\u{2014}"), "no em-dashes in user-facing strings")
        XCTAssertNil(YourStepCardText.unreadableLine(status: "waiting", note: nil))
        XCTAssertNil(YourStepCardText.unreadableLine(status: nil, note: nil))
    }

    func testAnsweredTaskKeepsItsCardWithDoneAndDecisionIsHidden() throws {
        let task = try wire(#"""
        {"id":"owner_step:P:t-1","kind":"owner_step","project":"P","reason":"Sign in","ref":"t-1",
         "category":"your_steps","step_kind":"task","answered_at":"2026-11-25T11:00:00Z","answer_excerpt":"signed in"}
        """#)
        let t = try XCTUnwrap(YourStep(item: NeedsYouBuilder.item(from: task)))
        XCTAssertEqual(t.stepKind, .task)
        XCTAssertTrue(t.isAnsweredInChat)
        XCTAssertEqual(YourStepCardText.answeredLine(t.answerExcerpt), "Answered in chat: signed in")
        let c = YourStepsController(runner: FakeYourStepRunner())
        XCTAssertEqual(c.visible([t]).count, 1, "an answered task stays open for a one-click Done")
        // A decision that slipped through still answered is not shown open.
        let d = YourStep(id: "owner_step:P:t-2", project: "P", taskID: "t-2", title: "Pick",
                         stepKind: .decision, answeredAt: "2026-11-25T11:00:00Z")
        XCTAssertTrue(c.visible([d]).isEmpty)
        // A missing step_kind reads as task; an unanswered step has no answered line.
        let old = try wire(#"{"id":"owner_step:P:t-3","kind":"owner_step","project":"P","reason":"Old","ref":"t-3","category":"your_steps"}"#)
        let o = try XCTUnwrap(YourStep(item: NeedsYouBuilder.item(from: old)))
        XCTAssertEqual(o.stepKind, .task)
        XCTAssertFalse(o.isAnsweredInChat)
        XCTAssertEqual(YourStepCardText.answeredLine(nil), "Answered in chat")
        XCTAssertEqual(OwnerStepKindVocab.allCases.map(\.rawValue), ["decision", "task"])
    }

    func testRoutingOpensChatAtTheAnchor() throws {
        let step = NeedsYouBuilder.item(from: try wire(#"{"id":"owner_step:P:t-1","kind":"owner_step","project":"P","reason":"x","ref":"t-1","anchor":"msg-9"}"#))
        XCTAssertEqual(NeedsYouRoute.route(for: step), .chatAnchor(project: "P", anchor: "msg-9", itemID: "owner_step:P:t-1"))
        let waiting = NeedsYouBuilder.item(from: try wire(#"{"id":"asked:P","kind":"stalled","project":"P","reason":"asked","anchor":"last-ask","question":"Which region?","options":["us","eu"]}"#))
        XCTAssertEqual(NeedsYouRoute.route(for: waiting), .chatAnchor(project: "P", anchor: "last-ask", itemID: "asked:P"))
        XCTAssertEqual(waiting.question, "Which region?")
        XCTAssertEqual(waiting.options, ["us", "eu"])
        // A stalled row with no anchor keeps the old route.
        let plain = NeedsYouBuilder.item(from: try wire(#"{"id":"stalled:P:claude:s1","kind":"stalled","project":"P","reason":"quiet"}"#))
        XCTAssertEqual(NeedsYouRoute.route(for: plain), .projectTab("P", .chat))
    }

    // MARK: anchor resolution and the marker

    func testAnchorResolution() {
        let u = CommandemChat.ChatMessage(role: "user", text: "hi")
        var a1 = CommandemChat.ChatMessage(role: "assistant", text: "first"); a1.sourceID = "s-1"
        let a2 = CommandemChat.ChatMessage(role: "assistant", text: "Which region?")
        let msgs = [u, a1, a2]
        XCTAssertEqual(NeedsYouAnchor.resolve("latest", in: msgs), a2.id)
        // last-ask is excerpt-only: no excerpt or a non-matching one marks nothing.
        XCTAssertNil(NeedsYouAnchor.resolve("last-ask", in: msgs))
        XCTAssertEqual(NeedsYouAnchor.resolve("last-ask", in: msgs, excerpt: "Which region?"), a2.id)
        XCTAssertNil(NeedsYouAnchor.resolve("last-ask", in: msgs, excerpt: "A question no message contains"))
        XCTAssertEqual(NeedsYouAnchor.resolve("src:s-1", in: msgs), a1.id)
        XCTAssertEqual(NeedsYouAnchor.resolve(a1.id.uuidString, in: msgs), a1.id)
        XCTAssertEqual(NeedsYouAnchor.resolve("gone-message", in: msgs), a2.id, "a stale anchor lands on the last assistant message")
        XCTAssertNil(NeedsYouAnchor.resolve(nil, in: msgs))
        XCTAssertNil(NeedsYouAnchor.resolve("", in: msgs))
    }

    func testMarkerFollowsTheItemAndClearsOnDoneAndSnooze() async throws {
        let markers = NeedsYouChatMarkers.shared
        let item = NeedsYouBuilder.item(from: try wire(#"{"id":"owner_step:MK:t-1","kind":"owner_step","project":"MK","reason":"x","ref":"t-1","anchor":"latest"}"#))
        markers.reconcile(items: [item])
        XCTAssertEqual(markers.marker(for: "MK")?.anchor, "latest")
        // Done clears it at once.
        let c = YourStepsController(runner: RecordingRunner(log: CallLog()))
        await c.markDone(YourStep(item: item)!)
        XCTAssertNil(markers.marker(for: "MK"))
        // Snooze clears it too.
        markers.reconcile(items: [item])
        XCTAssertNotNil(markers.marker(for: "MK"))
        await c.snooze(YourStep(item: item)!)
        XCTAssertNil(markers.marker(for: "MK"))
        // And a list that no longer holds the item drops the marker.
        markers.reconcile(items: [item])
        markers.reconcile(items: [])
        XCTAssertNil(markers.marker(for: "MK"))
    }

    func testGoToChatBumpsTheJumpTokenAndSetsTheMarker() {
        let markers = NeedsYouChatMarkers.shared
        let before = markers.token(for: "GT")
        markers.goToChat(project: "GT", anchor: "msg-3")
        XCTAssertEqual(markers.token(for: "GT"), before + 1)
        XCTAssertEqual(markers.marker(for: "GT")?.anchor, "msg-3")
        markers.clear(itemID: "goto:GT")
    }

    // MARK: option chips draft, never send

    func testChipDraftsInTheComposerWithoutSending() {
        let project = "ChipDraftProject"
        let chat = ChatRegistry.shared.chat(for: project)
        let before = chat.messages.count
        AskedQuestionChips.draft("Add tests now", project: project)
        XCTAssertEqual(chat.pendingDraft, "Add tests now")
        XCTAssertEqual(chat.messages.count, before, "a chip must not send a message")
        XCTAssertFalse(chat.busy)
    }
}
