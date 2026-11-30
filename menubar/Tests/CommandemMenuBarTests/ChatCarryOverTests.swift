import Foundation
import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Wire words and Settings for cross-account chat carry-over (mission
/// m-ee802714). Throwaway defaults suite only; no real preferences are read.
@MainActor
final class ChatCarryOverTests: XCTestCase {
    private struct Vocab: Decodable {
        struct Carry: Decodable {
            let mode_key: String
            let limit_key: String
            let modes: [String]
            let default_limit: Int
            let notice_category: String
            let choice_category: String
            let start_fresh_label: String
        }
        let chat_carry_over: Carry
    }

    private func vocab() throws -> Vocab.Carry {
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { url.deleteLastPathComponent() }
        url.appendPathComponent("contract/vocab.json")
        return try JSONDecoder().decode(Vocab.self, from: Data(contentsOf: url)).chat_carry_over
    }

    func testWireWordsMatchContract() throws {
        let v = try vocab()
        XCTAssertEqual(ChatCarryOverMode.allCases.map(\.rawValue), v.modes)
        XCTAssertEqual(ChatCarryOverVocab.modeKey, v.mode_key)
        XCTAssertEqual(ChatCarryOverVocab.limitKey, v.limit_key)
        XCTAssertEqual(ChatCarryOverVocab.defaultLimit, v.default_limit)
        XCTAssertEqual(ChatCarryOverVocab.noticeCategory, v.notice_category)
        XCTAssertEqual(ChatCarryOverVocab.choiceCategory, v.choice_category)
        XCTAssertEqual(ChatCarryOverVocab.startFreshLabel, v.start_fresh_label)
    }

    func testOnlyACarryNoticeOffersStartFresh() {
        XCTAssertTrue(ChatNoticeOccurrence(text: "x", category: ChatCarryOverVocab.noticeCategory).offersStartFresh)
        XCTAssertFalse(ChatNoticeOccurrence(text: "x", category: ChatCarryOverVocab.choiceCategory).offersStartFresh)
        XCTAssertFalse(ChatNoticeOccurrence(text: "x").offersStartFresh)
        XCTAssertFalse(ChatCarryOverVocab.startFreshLabel.contains("\u{2014}"), "no em-dashes")
    }

    func testNoticeEventKeepsItsCategory() throws {
        let chat = CommandemChat()
        let line = #"{"event":"notice","ts":"2026-11-28T10:00:00Z","text":"Continued from your \"a\" session (3 messages).","notice_category":"carry_over"}"#
        chat.handle(Data(line.utf8))
        XCTAssertEqual(chat.noticeOccurrence?.category, ChatCarryOverVocab.noticeCategory)
        XCTAssertTrue(chat.noticeOccurrence?.offersStartFresh == true)
    }

    func testSettingsModelWritesThroughTheCLIAndMirrorsToItsSuite() async throws {
        let name = "carry-over-" + UUID().uuidString
        let suite = try XCTUnwrap(ScratchDefaults(suiteName: name))
        defer { suite.removePersistentDomain(forName: name) }
        var calls: [[String]] = []
        let model = ChatCarryOverSettingsModel(commandemPath: "/x", defaults: suite) { _, args, _ in
            calls.append(args)
            return CommandemExec.Result(ok: true, output: "", stderr: "", exitCode: 0)
        }
        XCTAssertEqual(model.mode, .carryOver)
        XCTAssertEqual(model.limit, ChatCarryOverVocab.defaultLimit)
        await model.setMode(.digest)
        await model.setLimit(500)
        XCTAssertEqual(calls, [["prefs", "carry_over_mode", "digest"], ["prefs", "carry_over_limit", "500"]])
        XCTAssertEqual(model.mode, .digest)
        XCTAssertEqual(suite.string(forKey: ChatCarryOverSettingsModel.modeDefaultsKey), "digest")
        XCTAssertEqual(suite.integer(forKey: ChatCarryOverSettingsModel.limitDefaultsKey), 500)
        await model.setLimit(0)
        XCTAssertEqual(model.limit, 500, "an invalid limit is refused, not saved")
        XCTAssertNotNil(model.failure)
    }

    func testFailedWriteKeepsTheOldValueAndSaysSo() async throws {
        let name = "carry-over-" + UUID().uuidString
        let suite = try XCTUnwrap(ScratchDefaults(suiteName: name))
        defer { suite.removePersistentDomain(forName: name) }
        let model = ChatCarryOverSettingsModel(commandemPath: "/x", defaults: suite) { _, _, _ in
            CommandemExec.Result(ok: false, output: "", stderr: "boom", exitCode: 1)
        }
        await model.setMode(.full)
        XCTAssertEqual(model.mode, .carryOver)
        XCTAssertNotNil(model.failure)
    }

    private static let longNotice = "Started with context from project memory (6 files: project_phase46_diff_wedge.md, feedback_fully_permissive_chat_posture.md, project_capstone_experiments.md) and the project handoff note (just now) and 2 recent sessions (share-scarcrux-com, just now, share-scarcrux-com, 2h ago)."

    /// 2026-11-28: the Details popover sized to the unwrapped notice text and
    /// drew across the screen. Its content must stay inside the banner's width.
    func testLongNoticeWrapsInsideTheBannerWidth() {
        let host = NSHostingView(rootView: ChatNoticeBanner(
            notice: ChatNoticeOccurrence(text: Self.longNotice), onDismiss: {}))
        let size = host.fittingSize
        XCTAssertLessThanOrEqual(size.width, ChatNoticeBanner.maxWidth,
                                 "a long notice must wrap, not widen its popover")
        XCTAssertGreaterThan(size.height, 40, "the text wraps onto several lines")
    }

    func testCopyPutsTheFullNoticeTextOnThePasteboard() {
        let board = NSPasteboard(name: NSPasteboard.Name("commandem-test-" + UUID().uuidString))
        defer { board.releaseGlobally() }
        XCTAssertTrue(ChatNoticeBanner.copy(Self.longNotice, to: board))
        XCTAssertEqual(board.string(forType: .string), Self.longNotice)
    }
}
