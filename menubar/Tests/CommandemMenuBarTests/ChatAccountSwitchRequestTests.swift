import Foundation
import XCTest
@testable import CommandemMenuBar

/// `commandem chat switch-account <lane> <account>` (Mission m-1b9e9163)
/// stages a switch-account command; the app restarts that one lane on the new
/// account and resumes its session, without relaunching, and says so.
final class ChatAccountSwitchRequestTests: XCTestCase {
    private func record(account: String?, reason: String? = nil, force: Bool? = nil) -> AnnounceRecord {
        var r = AnnounceRecord(id: "s", project: "P", message: "/switch-account work", draft: nil, created_at: nil)
        r.command = "switch-account"
        r.account = account
        r.reason = reason
        r.force = force
        return r
    }

    func testTheWireCarriesTheAccount() {
        XCTAssertEqual(AnnounceWatch.wire(for: record(account: "work", reason: "limit", force: true), composed: "x"),
                       .switchAccount(account: "work", reason: "limit", force: true))
        // No account: nothing to apply, and never a note to the agent.
        XCTAssertEqual(AnnounceWatch.wire(for: record(account: nil), composed: "x"), .none)
        XCTAssertEqual(AnnounceWatch.wire(for: record(account: "  "), composed: "x"), .none)
    }

    func testDecision() {
        typealias R = ChatAccountSwitchRequest
        XCTAssertEqual(R.decide(running: false, busy: false, force: false, current: "default", target: "work"), .refuseNotRunning)
        XCTAssertEqual(R.decide(running: true, busy: false, force: false, current: "default", target: "default"), .refuseSame)
        XCTAssertEqual(R.decide(running: true, busy: false, force: false, current: "", target: "default"), .refuseSame)
        XCTAssertEqual(R.decide(running: true, busy: true, force: false, current: "default", target: "work"), .refuseBusy)
        XCTAssertEqual(R.decide(running: true, busy: true, force: true, current: "default", target: "work"), .switchAccount)
        XCTAssertEqual(R.decide(running: true, busy: false, force: false, current: "default", target: "work"), .switchAccount)
    }

    func testDisclosureAndRefusalsSayWhy() {
        let lines = [
            ChatAccountSwitchRequest.disclosure(from: "default", to: "work", reason: "usage limit", resumed: true),
            ChatAccountSwitchRequest.disclosure(from: "default", to: "work", reason: "", resumed: false),
            ChatAccountSwitchRequest.refusal(target: "work", reason: "", decision: .refuseBusy),
            ChatAccountSwitchRequest.refusal(target: "work", reason: "x", decision: .refuseSame),
            ChatAccountSwitchRequest.refusal(target: "work", reason: "x", decision: .refuseNotRunning),
        ]
        XCTAssertTrue(lines[0].contains("work") && lines[0].contains("usage limit") && lines[0].contains("resumed")
                      && lines[0].contains("carried") && lines[0].contains("from account default"))
        XCTAssertTrue(lines[2].contains("--force"))
        for line in lines { XCTAssertFalse(line.contains("\u{2014}"), line) }
    }

    @MainActor func testAChatThatIsNotRunningRefusesAndSaysSo() {
        let chat = CommandemChat()
        chat.handleAccountSwitchRequest(account: "work", reason: "", force: false)
        XCTAssertTrue(chat.messages.last?.text.contains("not running") == true, chat.messages.last?.text ?? "no message")
    }
}
