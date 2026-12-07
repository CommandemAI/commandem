import XCTest
@testable import CommandemMenuBar

@MainActor
final class NeedsYouAnchorReplayTests: XCTestCase {
    private struct Sample {
        let item: NeedsYouItem
        let message: CommandemChat.ChatMessage
        let expectsPill: Bool
    }

    /// Non-ask rows that are not the asked shape. They stay unflagged because
    /// the pill requires that shape. The recorded Not-for-me shapes are
    /// testEachFalseTriggerShapeStaysOffThePill. No stored owner text leaves
    /// the test.
    private func legacyFalseFlags(kind: NeedsYouItem.Kind) -> [Sample] {
        (0..<15).map { index in
            let project = "fixture-\(index)"
            var item = NeedsYouItem(id: "\(kind.rawValue):\(project):old", kind: kind,
                                   project: project, reason: "An unrelated item needs attention")
            item.anchor = "latest"
            item.reasonKind = kind == .stalled ? "agent_silent" : "waiting_on_you"
            return Sample(item: item, message: .init(role: "assistant", text: "The fixture run finished."),
                          expectsPill: false)
        }
    }

    private func realAsks() -> [Sample] {
        ["Which test should I rerun?", "Which release should I prepare?", "Which branch should I use?"].map { text in
            let message = CommandemChat.ChatMessage(role: "assistant", text: text)
            var item = NeedsYouItem(id: "asked:fixture", kind: .stalled, project: "fixture",
                                   reason: "The chat is waiting on you")
            item.anchor = NeedsYouAnchor.lastAsk
            item.askExcerpt = text
            item.reasonKind = "waiting_on_you"
            return Sample(item: item, message: message, expectsPill: true)
        }
    }

    func testCurrentAnchorSelectionMeetsPrecisionFloorOnFalseFlagReplay() {
        for kind in [NeedsYouItem.Kind.stalled, .ownerStep] {
            var truePositives = 0
            var falsePositives = 0
            let positiveControls = realAsks()
            for sample in legacyFalseFlags(kind: kind) + positiveControls {
                let markers = NeedsYouChatMarkers()
                markers.reconcile(items: [sample.item])
                let predicted = markers.visibleMessage(for: sample.item.project, in: [sample.message]) == sample.message.id
                if predicted && sample.expectsPill { truePositives += 1 }
                if predicted && !sample.expectsPill { falsePositives += 1 }
            }
            XCTAssertEqual(truePositives, positiveControls.count, "every genuine ask still needs a pill")
            XCTAssertEqual(falsePositives, 0, "\(kind.rawValue): legacy false-flag verdicts must stay unflagged")
            let predicted = truePositives + falsePositives
            let precision = predicted == 0 ? 0 : Double(truePositives) / Double(predicted)
            XCTAssertGreaterThanOrEqual(precision, 0.90, "\(kind.rawValue): precision floor")
        }
    }

    func testOnlyTheExactAskRowGetsAutomaticPillProvenance() throws {
        let sample = try XCTUnwrap(realAsks().first)
        let marker = NeedsYouChatMarkers()
        var incidental = NeedsYouItem(id: "stalled:fixture:other", kind: .stalled, project: "fixture",
                                      reason: "A different agent is idle")
        incidental.anchor = NeedsYouAnchor.lastAsk
        incidental.reasonKind = "waiting_on_you"
        incidental.askExcerpt = sample.message.text
        marker.reconcile(items: [incidental])
        XCTAssertNil(marker.visibleMessage(for: "fixture", in: [sample.message]))

        marker.reconcile(items: [incidental, sample.item])
        XCTAssertEqual(marker.marker(for: "fixture")?.itemID, incidental.id)
        XCTAssertEqual(marker.visibleMessage(for: "fixture", in: [sample.message]), sample.message.id)
        let automatic = marker.pillProvenance(for: "fixture", turn: sample.message.id, in: [sample.message])
        XCTAssertEqual(automatic?.sourceItemKind, "stalled")
        XCTAssertEqual(automatic?.rule, "last_ask")
        XCTAssertNil(marker.pillProvenance(for: "fixture", turn: UUID(), in: [sample.message]))

        marker.acknowledge(turn: sample.message.id)
        XCTAssertNil(marker.pillProvenance(for: "fixture", turn: sample.message.id, in: [sample.message]))
        marker.raise(turn: sample.message.id, project: "fixture")
        let manual = marker.pillProvenance(for: "fixture", turn: sample.message.id, in: [sample.message])
        XCTAssertEqual(manual?.sourceItemKind, "owner_feedback")
        XCTAssertEqual(manual?.rule, "manual_raise")
    }

    func testGoToChatDoesNotReplaceTheAskingTurnWithARoadmapAnchor() throws {
        let ask = try XCTUnwrap(realAsks().first)
        let unrelated = CommandemChat.ChatMessage(role: "assistant", text: "The checklist is complete.")
        let markers = NeedsYouChatMarkers()
        markers.reconcile(items: [ask.item])
        markers.goToChat(project: ask.item.project, anchor: unrelated.id.uuidString, itemID: "roadmap")

        XCTAssertEqual(markers.marker(for: ask.item.project)?.anchor, unrelated.id.uuidString,
                       "the roadmap jump still points at its message")
        XCTAssertEqual(markers.visibleMessage(for: ask.item.project, in: [ask.message, unrelated]), ask.message.id)
    }

    /// One case per Not-for-me shape in the local corpus from 2026-11-30
    /// through 2026-12-05 (16 rows: 12 Pathem, 4 scarcrux.com). The stored
    /// rows have text and no source kind or rule. None is a question, an
    /// options fence, or a hand-back, but each is long enough for matchTail,
    /// so an asked row pills it until the excerpt is required to be a real ask.
    func testEachFalseTriggerShapeStaysOffThePill() {
        let triggers: [(String, String)] = [
            ("lane-handoff", "I will leave the rest of this pass to another lane. The notes are already on the branch."),
            ("confirm-in-status", "I recorded the hydration warning as a confirm step in the log."),
            ("next-task", "Next I will mark the phase task done and stay on this branch."),
            ("prior-yes", "I will treat the earlier yes as approval and continue the migration."),
            ("component-appeared", "On this machine the extension showed up in the list after the reload."),
            ("take-lease", "I will take the VM lease and run the next check there."),
            ("continue-work", "I will continue with the activity log after this note is stored."),
            ("inventory-line", "The inventory also stores each plain line beside the parsed row."),
            ("patch-landed", "The first activity patch landed on the branch. The tests for that slice passed."),
            ("bullet-status", "The undo slice finished in this pass.\n- the patch landed\n- the test was updated\n- the branch stayed local"),
            ("check-passed", "The download reservation wiring check passed on the second run."),
            ("keeps-working", "While the reservation commit waits I am reading the next failure."),
            ("finished-with-confirm", "I finished the assigned list. The confirm note sits with the other status lines."),
            ("coverage-passed", "The coverage retry closure and the SDK check both passed in the last run."),
            ("remaining-check", "I will check what is left on the branch and write the count in the next note."),
            ("nothing-to-do", "Nothing you need to do right now. The approval line is already recorded and the branch is quiet."),
        ]
        XCTAssertEqual(triggers.count, 16)
        var falsePositives = 0
        for (index, trigger) in triggers.enumerated() {
            let project = "shape-\(index)"
            let message = CommandemChat.ChatMessage(role: "assistant", text: trigger.1)
            var item = NeedsYouItem(id: "asked:\(project)", kind: .stalled, project: project,
                                   reason: "The chat is waiting on you")
            item.anchor = NeedsYouAnchor.lastAsk
            item.askExcerpt = trigger.1
            item.reasonKind = "waiting_on_you"
            let markers = NeedsYouChatMarkers()
            markers.reconcile(items: [item])
            let pill = markers.visibleMessage(for: project, in: [message])
            if pill != nil { falsePositives += 1 }
            XCTAssertNil(pill, trigger.0)
            XCTAssertFalse(NeedsYouAnchor.isAskExcerpt(trigger.1), trigger.0)
        }
        XCTAssertEqual(falsePositives, 0)

        var truePositives = 0
        for sample in realAsks() {
            let markers = NeedsYouChatMarkers()
            markers.reconcile(items: [sample.item])
            if markers.visibleMessage(for: sample.item.project, in: [sample.message]) == sample.message.id {
                truePositives += 1
            }
        }
        XCTAssertEqual(truePositives, realAsks().count)
        let predicted = truePositives + falsePositives
        let precision = predicted == 0 ? 0.0 : Double(truePositives) / Double(predicted)
        XCTAssertGreaterThanOrEqual(precision, 0.90)
    }

    func testAQuestionFollowedByMoreNarrationIsNotThePillTurn() {
        let question = "Which file should I open next?"
        let continued = question + " I will open the matcher and keep going on the branch."
        let message = CommandemChat.ChatMessage(role: "assistant", text: continued)
        var item = NeedsYouItem(id: "asked:fixture", kind: .stalled, project: "fixture",
                               reason: "The chat is waiting on you")
        item.anchor = NeedsYouAnchor.lastAsk
        item.askExcerpt = question
        item.reasonKind = "waiting_on_you"
        let markers = NeedsYouChatMarkers()
        markers.reconcile(items: [item])
        XCTAssertTrue(NeedsYouAnchor.isAskExcerpt(question))
        XCTAssertFalse(NeedsYouAnchor.isAskExcerpt(continued))
        XCTAssertNil(markers.visibleMessage(for: "fixture", in: [message]))
    }
}
