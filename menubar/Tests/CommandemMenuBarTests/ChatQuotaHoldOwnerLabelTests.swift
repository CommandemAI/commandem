import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

/// A message the owner typed stays the owner's through a usage-limit hold and
/// its release; an automatic note queued in the same hold never becomes the
/// owner's. Uses a recording fake proxy, like ChatPrivacyOwnerProvenanceTests.
@MainActor
final class ChatQuotaHoldOwnerLabelTests: XCTestCase {
    private var root: URL!
    private var script: URL!
    private var frames: URL!
    private var suite: String!
    private var defaults: UserDefaults!
    private var priorDefaults: UserDefaults?
    private var priorJournal: URL?
    private var environment: [String: String?] = [:]
    private var chats: [CommandemChat] = []

    override func setUpWithError() throws {
        try super.setUpWithError()
        root = FileManager.default.temporaryDirectory.appendingPathComponent("hold-label-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        script = root.appendingPathComponent("fake-commandem")
        frames = root.appendingPathComponent("frames.jsonl")
        let escaped = frames.path.replacingOccurrences(of: "'", with: "'\\''")
        let body = """
        #!/bin/sh
        umask 077
        [ "$1" = chat ] || { printf '%s\\n' '{}'; exit 0; }
        printf '%s\\n' '{"event":"hello","provider":"codex","resumed":"","capabilities":["steer"]}'
        printf '%s\\n' '{"event":"session","session_id":"synthetic-hold-label-session"}'
        printf '%s\\n' '{"event":"ready"}'
        while IFS= read -r line; do
          printf '%s\\n' "$line" >> '\(escaped)'
        done
        """
        try body.write(to: script, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: script.path)
        suite = "commandem-hold-label-" + UUID().uuidString
        defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        priorDefaults = TestPrefsOverride.active
        priorJournal = InteractionEventJournal.pathOverride
        InteractionEventJournal.pathOverride = root.appendingPathComponent("interaction.jsonl")
        InteractionEventJournal.resetForTesting()
        TestPrefsOverride.active = defaults
        environment = Dictionary(uniqueKeysWithValues: ["COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR"].map {
            ($0, getenv($0).map { String(cString: $0) })
        })
        for key in environment.keys { setenv(key, root.path, 1) }
        defaults.set(false, forKey: ChatTransportPrefs.enabledKey)
        ChatAutoContinuePrefs.setDefaultOn(false)
        defaults.set(false, forKey: RelaunchResumePrefs.key)
    }

    override func tearDownWithError() throws {
        for chat in chats { chat.stop() }
        chats = []
        InteractionEventJournal.flushForTesting()
        InteractionEventJournal.pathOverride = priorJournal
        InteractionEventJournal.resetForTesting()
        TestPrefsOverride.active = priorDefaults
        defaults.removePersistentDomain(forName: suite)
        for (key, value) in environment {
            if let value { setenv(key, value, 1) } else { unsetenv(key) }
        }
        if let root { try FileManager.default.removeItem(at: root) }
        try super.tearDownWithError()
    }

    private func waitFor(_ condition: () -> Bool) async throws {
        for _ in 0..<250 {
            if condition() { return }
            try await Task.sleep(for: .milliseconds(20))
        }
        XCTFail("INSTRUMENT_INVALID: owned fake boundary did not settle")
        throw NSError(domain: "HoldLabelFixture", code: 2)
    }

    private func received() throws -> [[String: Any]] {
        guard let bytes = try? Data(contentsOf: frames) else { return [] }
        return try bytes.split(separator: 10).map {
            try XCTUnwrap(JSONSerialization.jsonObject(with: Data($0)) as? [String: Any])
        }
    }

    private func withHeldChat(authorize: Bool,
                              _ body: (CommandemChat) async throws -> Void) async throws {
        let chat = CommandemChat()
        chats.append(chat)
        chat.start(commandemPath: script.path, project: "synthetic-hold-label-project", mode: "default",
                   resume: nil, agent: "codex", account: "default", privacyMode: .strict,
                   authorizeProjectPrivacy: authorize)
        try await waitFor { chat.isRunning && chat.connected && !chat.loading }
        chat.enterQuotaHold(kind: .limit, raw: "session limit")
        XCTAssertNotNil(chat.quotaHold, "control: the hold is in effect")
        try await body(chat)
        guard let pid = chat.processIdentifierForTesting else { return }
        chat.stop()
        try await waitFor { errno = 0; return Darwin.kill(pid, 0) == -1 && errno == ESRCH }
    }

    private func release(_ chat: CommandemChat, expecting frameCount: Int) async throws -> [[String: Any]] {
        XCTAssertTrue(try received().isEmpty, "control: nothing reaches the proxy while held")
        chat.releaseQuotaHold(dispatch: true)
        try await waitFor { ((try? self.received().count) ?? 0) == frameCount }
        return try received()
    }

    func testHeldOwnerMessageKeepsItsLabelThroughRelease() async throws {
        try await withHeldChat(authorize: false) { chat in
            chat.sendOwnerMessage("synthetic typed ask", authorship: .ownerComposed)
            let held = try XCTUnwrap(chat.messages.last(where: { $0.queued }))
            XCTAssertEqual(held.authorship, .ownerComposed, "the held bubble states who sent it, not unknown")
            XCTAssertNotNil(held.originalPlainText)
            let frame = try await self.release(chat, expecting: 1)[0]
            XCTAssertEqual(frame["authorship"] as? String, ChatPrivacyAuthorship.ownerComposed.rawValue)
            let bubble = try XCTUnwrap(chat.messages.last(where: { $0.role == "user" }))
            XCTAssertEqual(bubble.authorship, .ownerComposed)
            XCTAssertNotNil(bubble.originalPlainText, "an owner turn stays returnable as the owner's text")
        }
    }

    func testMergedOwnerBurstKeepsTheOwnerLabelThroughRelease() async throws {
        try await withHeldChat(authorize: false) { chat in
            chat.sendOwnerMessage("first ask", authorship: .ownerComposed)
            chat.sendOwnerMessage("second ask", authorship: .ownerComposed)
            chat.sendOwnerMessage("third ask", authorship: .ownerComposed)
            XCTAssertEqual(chat.messages.filter(\.queued).map(\.authorship),
                           Array(repeating: .ownerComposed, count: 3), "every held bubble is the owner's")
            let preview = try XCTUnwrap(chat.heldBurstMerge)
            XCTAssertTrue(chat.consumeHeldBurst(preview))
            chat.sendOwnerMessage(preview.combinedText, authorship: .ownerComposed)
            let frames = try await self.release(chat, expecting: 1)
            XCTAssertEqual(frames[0]["authorship"] as? String, ChatPrivacyAuthorship.ownerComposed.rawValue)
            XCTAssertEqual(frames[0]["text"] as? String, "1. first ask\n\n2. second ask\n\n3. third ask")
        }
    }

    func testUnmergedOwnerBurstKeepsEveryLabelInOrder() async throws {
        try await withHeldChat(authorize: false) { chat in
            chat.sendOwnerMessage("one", authorship: .ownerComposed)
            chat.sendOwnerMessage("two", authorship: .ownerComposed)
            let frames = try await self.release(chat, expecting: 2)
            XCTAssertEqual(frames.map { $0["authorship"] as? String },
                           [ChatPrivacyAuthorship.ownerComposed.rawValue, ChatPrivacyAuthorship.ownerComposed.rawValue])
        }
    }

    func testAutomaticNoteQueuedInTheHoldNeverBecomesOwnerLabeled() async throws {
        try await withHeldChat(authorize: false) { chat in
            chat.sendOwnerMessage("owner ask", authorship: .ownerComposed)
            chat.send("synthetic app note", authorship: .automatic, automaticReason: .deferredMessage)
            let frames = try await self.release(chat, expecting: 2)
            let byText = Dictionary(uniqueKeysWithValues: frames.map { (($0["text"] as? String) ?? "", $0) })
            let owner = try XCTUnwrap(byText["owner ask"])
            let note = try XCTUnwrap(frames.first { ($0["text"] as? String)?.contains("synthetic app note") == true })
            XCTAssertEqual(note["authorship"] as? String, ChatPrivacyAuthorship.automatic.rawValue)
            XCTAssertFalse(ChatPrivacyAuthorship(rawValue: note["authorship"] as? String ?? "")?.isOwner ?? true)
        }
    }

    func testAutomaticNoteIsNotOfferedAsPartOfAnOwnerMerge() async throws {
        try await withHeldChat(authorize: false) { chat in
            chat.sendOwnerMessage("owner one", authorship: .ownerComposed)
            chat.sendOwnerMessage("owner two", authorship: .ownerComposed)
            chat.send("synthetic app note", authorship: .automatic, automaticReason: .deferredMessage)
            XCTAssertEqual(chat.heldCount, 3)
            XCTAssertNil(chat.heldBurstMerge,
                         "merging would re-send the app's note as one owner-typed numbered item")
        }
    }

    func testNoOptInSessionHeldOwnerMessageKeepsAuthorship() async throws {
        try await withHeldChat(authorize: false) { chat in
            chat.sendOwnerMessage("synthetic typed ask", authorship: .ownerComposed)
            let frame = try await self.release(chat, expecting: 1)[0]
            XCTAssertEqual(frame["authorship"] as? String, ChatPrivacyAuthorship.ownerComposed.rawValue)
        }
    }

    /// A second hold freezes the queued bubbles again (freezeQueuedIntoHold),
    /// rebuilding each held send from its bubble: the bubble's label is all it has.
    func testSecondFreezeRebuildsHeldSendsWithTheOwnerLabel() async throws {
        try await withHeldChat(authorize: false) { chat in
            chat.sendOwnerMessage("held across two holds", authorship: .ownerComposed)
            chat.releaseQuotaHold(dispatch: false)
            XCTAssertEqual(chat.heldCount, 1, "control: a release without dispatch keeps the message held")
            chat.enterQuotaHold(kind: .limit, raw: "session limit")
            XCTAssertNotNil(chat.quotaHold)
            XCTAssertFalse(chat.heldSends.isEmpty)
            XCTAssertEqual(Set(chat.heldSends.map(\.authorship)), [.ownerComposed],
                           "the rebuilt held send keeps the owner label")
        }
    }
}
