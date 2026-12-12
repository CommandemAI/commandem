import XCTest
@testable import CommandemMenuBar

final class RelaunchGroupingTests: XCTestCase {
    private func chat(_ id: String, busy: Bool = false, queued: Bool = false, running: Bool = false,
                      approval: Bool = false, observed: Bool = false, attached: Bool = false,
                      live: Bool = true, pid: Int32? = 41, detach: Bool = false) -> RelaunchGuardChat {
        var c = RelaunchGuardChat(id: id, label: "Project \u{00B7} Agent", agent: "codex",
                                  busy: busy || queued || running || approval, live: live, pid: pid, willDetach: detach)
        c.queued = queued; c.turnRunning = running; c.awaitingApproval = approval
        c.turnEverObserved = observed; c.attached = attached
        return c
    }
    private func ids(_ rows: [RelaunchGroups.Row]) -> [String] { rows.map(\.chat.id) }

    func testAllIdleNeedsNoDecision() {
        let g = RelaunchWorkGuard.grouped(chats: [chat("a", observed: true), chat("b", observed: true, pid: 42),
                                                  chat("c")], descendants: [41: 0, 42: 0])
        XCTAssertTrue(g.busy.isEmpty); XCTAssertTrue(g.unknown.isEmpty)
        XCTAssertEqual(ids(g.idle), ["a", "b", "c"])
        XCTAssertFalse(g.needsDecision)
    }

    func testOneBusyAmongElevenIdleWithNoBaselineIsNotUncertain() {
        var chats = [chat("busy", running: true)]
        for i in 0..<11 { chats.append(chat("idle\(i)", observed: true, pid: Int32(100 + i))) }
        let g = RelaunchWorkGuard.grouped(chats: chats, descendants: [:])
        XCTAssertEqual(ids(g.busy), ["busy"])
        XCTAssertEqual(g.busy.first?.disposition, .busy(.running))
        XCTAssertEqual(g.idle.count, 11)
        XCTAssertTrue(g.unknown.isEmpty)
    }

    func testQueuedSendIsBusyWithQueuedReason() {
        let g = RelaunchWorkGuard.grouped(chats: [chat("q", queued: true, observed: true)], descendants: [:])
        XCTAssertEqual(g.busy.first?.disposition, .busy(.queued))
    }

    func testAwaitingApprovalIsBusyWithoutABusyFlag() {
        var c = chat("a", observed: true); c.awaitingApproval = true
        let g = RelaunchWorkGuard.grouped(chats: [c], descendants: [:])
        XCTAssertEqual(g.busy.first?.disposition, .busy(.approval))
    }

    func testRunningTurnWithAQueuedSendReadsAsRunning() {
        let g = RelaunchWorkGuard.grouped(chats: [chat("r", queued: true, running: true)], descendants: [:])
        XCTAssertEqual(g.busy.first?.disposition, .busy(.running))
    }

    func testMissingEvidenceIsUnknownOnlyWhenNothingElseProvesIdle() {
        // Identical missing census; only the turn history differs, so the rule can fail both ways.
        let g = RelaunchWorkGuard.grouped(chats: [chat("host", attached: true, pid: nil),
                                                  chat("hostSeen", observed: true, attached: true, pid: nil),
                                                  chat("fresh")], descendants: [:])
        XCTAssertEqual(ids(g.unknown), ["host"])
        XCTAssertEqual(g.unknown.first?.disposition, .unknown(.separateHost))
        XCTAssertEqual(Set(ids(g.idle)), ["hostSeen", "fresh"])
        XCTAssertTrue(g.busy.isEmpty)
    }

    func testIdleWithPositiveDescendantsIsBusyBackground() {
        let g = RelaunchWorkGuard.grouped(chats: [chat("bg", observed: true)], descendants: [41: 2])
        XCTAssertEqual(g.busy.first?.disposition, .busy(.background))
    }

    func testDetachedAndDeadChatsAreNotListed() {
        let g = RelaunchWorkGuard.grouped(chats: [chat("d", running: true, detach: true),
                                                  chat("dead", live: false, pid: nil)], descendants: [:])
        XCTAssertTrue(g.busy.isEmpty && g.idle.isEmpty && g.unknown.isEmpty)
    }

    func testKnownZeroCountIsIdleEvenWithoutTurnHistory() {
        let g = RelaunchWorkGuard.grouped(chats: [chat("z")], descendants: [41: 0])
        XCTAssertEqual(ids(g.idle), ["z"])
    }

    private func row(_ id: String, _ d: RelaunchDisposition, label: String = "Commandem \u{00B7} Codex") -> RelaunchGuardChat {
        var c = chat(id); c.disposition = d
        return RelaunchGuardChat(id: id, label: label, agent: "codex", busy: false, live: true, pid: 1, willDetach: false,
                                 disposition: d)
    }

    func testBusyOnlyWording() {
        let c = RelaunchConfirmationContent.make(chats: [row("a", .busy(.running)), row("b", .busy(.queued), label: "Acme Web \u{00B7} Claude")])
        XCTAssertEqual(c.title, "Busy chats will stop")
        XCTAssertEqual(c.document, "Busy (2)\n\u{2022} Commandem, Codex: turn running\n\u{2022} Acme Web, Claude: message queued")
        XCTAssertEqual(c.relaunchButton, "Relaunch, stopping 2 busy chats")
        XCTAssertEqual(c.listLabel, "Busy chats that will stop")
        XCTAssertFalse(c.body.contains("could not tell"))
    }

    func testSingleBusyChatAndIdleSummary() {
        let c = RelaunchConfirmationContent.make(chats: [row("a", .busy(.approval)), row("i1", .idle), row("i2", .idle), row("i3", .idle)])
        XCTAssertEqual(c.title, "A busy chat will stop")
        XCTAssertEqual(c.relaunchButton, "Relaunch, stopping 1 busy chat")
        XCTAssertTrue(c.document.contains("3 idle chats will reopen when the app restarts."))
        XCTAssertFalse(c.document.contains("Idle ("), "idle chats are one line, not rows")
    }

    func testBusyPlusUnknownAndUnknownOnly() {
        let both = RelaunchConfirmationContent.make(chats: [row("a", .busy(.running)), row("b", .busy(.running)),
                                                            row("u", .unknown(.separateHost), label: "Nimbus \u{00B7} Gemini")])
        XCTAssertEqual(both.relaunchButton, "Relaunch, stopping 2 busy chats and 1 unchecked chat")
        XCTAssertTrue(both.document.contains("Could not check (1)\n\u{2022} Nimbus, Gemini: runs on a separate host"))
        XCTAssertTrue(both.body.contains("Commandem could not tell whether these are busy."))
        let only = RelaunchConfirmationContent.make(chats: [row("u", .unknown(.separateHost))])
        XCTAssertEqual(only.title, "Some chats could not be checked")
        XCTAssertEqual(only.relaunchButton, "Relaunch, stopping 1 unchecked chat")
    }

    func testRowsAreCappedAndNoEmDashIsUsed() {
        let many = (0..<60).map { row("b\($0)", .busy(.running)) }
        let c = RelaunchConfirmationContent.make(chats: many)
        XCTAssertTrue(c.document.hasSuffix("and 10 more"))
        XCTAssertEqual(c.document.components(separatedBy: "\u{2022}").count - 1, RelaunchConfirmationContent.rowCap)
        XCTAssertFalse((c.title + c.body + c.document + c.relaunchButton).contains("\u{2014}"))
    }

    func testElevenIdleTabsNeverPromptWithOrWithoutABaseline() {
        let withBaseline = (0..<11).map { chat("w\($0)", pid: Int32(200 + $0)) }
        let counts = Dictionary(uniqueKeysWithValues: (0..<11).map { (Int32(200 + $0), 0) })
        let a = RelaunchWorkGuard.grouped(chats: withBaseline, descendants: counts)
        XCTAssertFalse(a.needsDecision)
        XCTAssertTrue(a.idle.allSatisfy { $0.disposition == .idle })
        let without = (0..<11).map { chat("n\($0)", observed: true, pid: Int32(300 + $0)) }
        let b = RelaunchWorkGuard.grouped(chats: without, descendants: [:])
        XCTAssertFalse(b.needsDecision)
        XCTAssertTrue(b.idle.allSatisfy { $0.disposition == .idleUnchecked })
    }

    func testIdleWithNoBaselineIsUncheckedNotAsked() {
        let g = RelaunchWorkGuard.grouped(chats: [chat("old", observed: true)], descendants: [:])
        XCTAssertEqual(g.idle.first?.disposition, .idleUnchecked)
        XCTAssertFalse(g.needsDecision)
    }

    func testFootnoteCountsUncheckedIdleChatsOnlyWhenTheDialogShows() {
        let busy = row("b", .busy(.running))
        let c = RelaunchConfirmationContent.make(chats: [busy, row("i", .idle), row("u1", .idleUnchecked), row("u2", .idleUnchecked)])
        XCTAssertTrue(c.document.contains("3 idle chats will reopen when the app restarts."))
        XCTAssertTrue(c.document.contains("2 idle chats were not checked for background work."))
        let none = RelaunchConfirmationContent.make(chats: [busy, row("i", .idle)])
        XCTAssertFalse(none.document.contains("not checked"))
        let one = RelaunchConfirmationContent.make(chats: [busy, row("u", .idleUnchecked)])
        XCTAssertTrue(one.document.contains("1 idle chat was not checked for background work."))
    }

    func testEveryCountIsPluralizedCorrectlyAtOneAndTwo() {
        func chats(busy: Int, unknown: Int, idle: Int) -> [RelaunchGuardChat] {
            (0..<busy).map { row("b\($0)", .busy(.running)) } + (0..<unknown).map { row("u\($0)", .unknown(.separateHost)) }
                + (0..<idle).map { row("i\($0)", .idle) }
        }
        for (busy, word) in [(1, "chat"), (2, "chats")] {
            XCTAssertEqual(RelaunchConfirmationContent.make(chats: chats(busy: busy, unknown: 0, idle: 0)).relaunchButton,
                           "Relaunch, stopping \(busy) busy \(word)")
        }
        for (unknown, word) in [(1, "chat"), (2, "chats")] {
            XCTAssertEqual(RelaunchConfirmationContent.make(chats: chats(busy: 0, unknown: unknown, idle: 0)).relaunchButton,
                           "Relaunch, stopping \(unknown) unchecked \(word)")
        }
        for (busy, bw) in [(1, "chat"), (2, "chats")] {
            for (unknown, uw) in [(1, "chat"), (2, "chats")] {
                XCTAssertEqual(RelaunchConfirmationContent.make(chats: chats(busy: busy, unknown: unknown, idle: 0)).relaunchButton,
                               "Relaunch, stopping \(busy) busy \(bw) and \(unknown) unchecked \(uw)")
            }
        }
        let one = RelaunchConfirmationContent.make(chats: chats(busy: 1, unknown: 0, idle: 1))
        XCTAssertTrue(one.document.contains("1 idle chat will reopen when the app restarts."))
        let two = RelaunchConfirmationContent.make(chats: chats(busy: 1, unknown: 0, idle: 2))
        XCTAssertTrue(two.document.contains("2 idle chats will reopen when the app restarts."))
        XCTAssertFalse((one.document + two.document).contains("restart idle"))
    }
}
