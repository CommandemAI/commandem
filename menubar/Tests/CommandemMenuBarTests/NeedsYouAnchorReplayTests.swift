import XCTest
@testable import CommandemMenuBar

@MainActor
final class NeedsYouAnchorReplayTests: XCTestCase {
    private struct Sample {
        let item: NeedsYouItem
        let message: CommandemChat.ChatMessage
        let expectsPill: Bool
    }

    /// The 15 legacy false-flag verdicts lack both original item kind and
    /// anchor. Replay each against both eligible legacy item shapes using
    /// synthetic transcript text. No stored owner text or project IDs leave
    /// the corpus. This tests the known selection mechanism, not a historical
    /// reconstruction of which row produced any individual verdict.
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
}
