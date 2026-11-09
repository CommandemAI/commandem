import XCTest
import SwiftUI
import AppKit
@testable import CommandemMenuBar

final class ChatChecksPresentationTests: XCTestCase {
    func testArgumentsRetainExactProjectAndProfileAndUseOwnerGateActions() {
        XCTAssertEqual(ChatCheckPresentation.arguments(action: "create", project: "A B", id: "m-12345678", provider: "codex", account: "work"),
            ["gate", "chat-create", "A B", "--id", "m-12345678", "--json", "--agent", "codex", "--account", "work"])
        XCTAssertEqual(ChatCheckPresentation.arguments(action: "check", project: "P", id: "scope"), ["gate", "chat-check", "P", "--id", "scope", "--json"])
    }
    func testOnlyFreshNonprivateIdleChatCanCreateScope() {
        XCTAssertTrue(ChatCheckPresentation.canCreate(hasMessages: false, session: nil, busy: false, ephemeral: false))
        for state in [(true, nil as String?, false, false), (false, "saved", false, false), (false, nil, true, false), (false, nil, false, true)] {
            XCTAssertFalse(ChatCheckPresentation.canCreate(hasMessages: state.0, session: state.1, busy: state.2, ephemeral: state.3))
        }
    }
    func testUnknownAndFailedEvidenceNeverUsesVerifiedLabel() {
        XCTAssertEqual(ChatCheckPresentation.label("verified"), "Verified candidate")
        XCTAssertEqual(ChatCheckPresentation.label("failed"), "Check failed")
        XCTAssertEqual(ChatCheckPresentation.label("unverified"), "Unverified")
        for status in ["passed", "error", "", "future"] { XCTAssertEqual(ChatCheckPresentation.label(status), "No bound verdict") }
    }
    func testSummaryCountsAreUnavailableForPartialInvalidOrFutureStates() throws {
        func decoded(_ body: String) throws -> ProjectDashboardSnapshot.ChatCheckSummary {
            try JSONDecoder().decode(ProjectDashboardSnapshot.ChatCheckSummary.self, from: Data(body.utf8))
        }
        XCTAssertTrue(try decoded(#"{"status":"available","reason":"Recorded only","linked":3,"verified":1,"failed":1,"unverified":1}"#).available)
        for body in [#"{"status":"stale","reason":"","linked":3,"verified":1,"failed":1,"unverified":1}"#,
                     #"{"status":"available","reason":"","linked":0,"verified":1,"failed":0,"unverified":0}"#,
                     #"{"status":"available","reason":"","linked":-1,"verified":0,"failed":0,"unverified":0}"#] {
            XCTAssertFalse(try decoded(body).available)
        }
    }
    @MainActor func testMissionChecksPaneFixtureRender() throws {
        let chat = CommandemChat()
        let view = NSHostingView(rootView: ChatChecksPane(commandemPath: nil, project: "Fixture", provider: "codex", account: "default", chat: chat, ephemeral: false, adopt: { _ in })
            .frame(width: 600, height: 420).background(Color(nsColor: .windowBackgroundColor)))
        view.frame = NSRect(x: 0, y: 0, width: 600, height: 420)
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 600, height: 420), styleMask: [.borderless], backing: .buffered, defer: false)
        window.contentView = view; window.initialFirstResponder = nil; window.setIsVisible(true); window.makeFirstResponder(nil)
        defer { window.orderOut(nil); window.contentView = nil }
        RunLoop.current.run(until: Date().addingTimeInterval(0.8)); view.layoutSubtreeIfNeeded()
        let bitmap = try XCTUnwrap(view.bitmapImageRepForCachingDisplay(in: view.bounds)); view.cacheDisplay(in: view.bounds, to: bitmap)
        let png = try XCTUnwrap(bitmap.representation(using: .png, properties: [:])); XCTAssertGreaterThan(png.count, 4000)
        if let root = ProcessInfo.processInfo.environment["COMMANDEM_POST_TALK_RENDER_DIR"] {
            let dir = URL(fileURLWithPath: root); try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            try png.write(to: dir.appendingPathComponent("unit3-mission-checks.png"))
        }
        XCTAssertFalse(chat.isRunning, "Fixture must never launch a real provider")
    }
    func testActualAttemptShapeIsChatScopedAndDoesNotRequirePaidRunFields() throws {
        let bytes = Data(#"{"id":"attempt","status":"failed","reason":"Candidate check failed","subject_kind":"chat"}"#.utf8)
        let a = try JSONDecoder().decode(ChatCheckPresentation.Attempt.self, from: bytes)
        XCTAssertEqual(a.subjectKind, "chat"); XCTAssertEqual(a.status, "failed")
    }
}
