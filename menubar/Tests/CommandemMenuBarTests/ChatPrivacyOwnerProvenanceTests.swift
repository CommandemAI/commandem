import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

/// Candidate-only protocol qualification. This file uses the new explicit
/// entry/helper and MUST NOT be included in the untreated baseline build.
/// The baseline-compatible host/receiving files provide the semantic REDs.
@MainActor
final class ChatPrivacyOwnerProvenanceTests: XCTestCase {
    private var root: URL!
    private var script: URL!
    private var frames: URL!
    private var suite: String!
    private var defaults: UserDefaults!
    private var priorDefaults: UserDefaults?
    private var priorJournal: URL?
    private var environment: [String: String?] = [:]
    private var chats: [CommandemChat] = []
    private var preserveRootForUnjoinedChild = false

    override func setUpWithError() throws {
        try super.setUpWithError()
        if let expected = ProcessInfo.processInfo.environment["COMMANDEM_PRIVACY_EXPECT_HOME"],
           NSHomeDirectory() != expected {
            throw NSError(domain: "PrivacyProvenanceFixture", code: 1)
        }
        root = FileManager.default.temporaryDirectory.appendingPathComponent("privacy-origin-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        script = root.appendingPathComponent("fake-commandem")
        frames = root.appendingPathComponent("frames.jsonl")
        let escaped = frames.path.replacingOccurrences(of: "'", with: "'\\''")
        let escapedRoot = root.path.replacingOccurrences(of: "'", with: "'\\''")
        let body = """
        #!/bin/sh
        umask 077
        [ "$1" = chat ] || { printf '%s\\n' '{}'; exit 0; }
        receipt_root='\(escapedRoot)'
        printf '%s\\n' "$@" > "$receipt_root/$$.argv"
        printf '%s\\n' "$COMMANDEM_PRIVACY_MODE" > "$receipt_root/$$.mode"
        provider=codex
        resumed=''
        previous=''
        for arg in "$@"; do
          [ "$previous" = --agent ] && provider="$arg"
          [ "$previous" = --resume ] && resumed="$arg"
          previous="$arg"
        done
        printf '%s\\n' "{\\"event\\":\\"hello\\",\\"provider\\":\\"$provider\\",\\"resumed\\":\\"$resumed\\",\\"capabilities\\":[\\"steer\\"]}"
        printf '%s\\n' '{"event":"session","session_id":"synthetic-origin-session"}'
        printf '%s\\n' '{"event":"ready"}'
        while IFS= read -r line; do
          printf '%s\\n' "$line" >> '\(escaped)'
        done
        """
        try body.write(to: script, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: script.path)
        suite = "commandem-privacy-origin-" + UUID().uuidString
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
        defaults.set("off", forKey: ChatAutoContinuePrefs.restartModeKey)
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
        // Each case explicitly joins its owned child before teardown.
        if let root, !preserveRootForUnjoinedChild { try FileManager.default.removeItem(at: root) }
        try super.tearDownWithError()
    }

    private func waitFor(_ condition: () -> Bool) async throws {
        for _ in 0..<250 {
            if condition() { return }
            try await Task.sleep(for: .milliseconds(20))
        }
        XCTFail("INSTRUMENT_INVALID: owned fake boundary did not settle")
        throw NSError(domain: "PrivacyProvenanceFixture", code: 2)
    }

    private func received() throws -> [[String: Any]] {
        guard let bytes = try? Data(contentsOf: frames) else { return [] }
        return try bytes.split(separator: 10).map {
            try XCTUnwrap(JSONSerialization.jsonObject(with: Data($0)) as? [String: Any])
        }
    }

    private func start(_ chat: CommandemChat, authorize: Bool, account: String = "default",
                       provider: String = "codex", privacyMode: PrivacyMode = .strict) async throws {
        chat.start(commandemPath: script.path, project: "synthetic-origin-project", mode: "default",
                   resume: nil, agent: provider, account: account, privacyMode: privacyMode,
                   authorizeProjectPrivacy: authorize)
        try await waitFor { chat.isRunning && chat.connected && !chat.loading }
    }

    private func stopAndJoin(_ chat: CommandemChat) async throws {
        guard let pid = chat.processIdentifierForTesting else { return }
        chat.stop()
        do {
            try await waitFor { errno = 0; return Darwin.kill(pid, 0) == -1 && errno == ESRCH }
        } catch {
            preserveRootForUnjoinedChild = true
            throw error
        }
    }

    private func argv(for pid: Int32) throws -> [String] {
        try String(contentsOf: root.appendingPathComponent("\(pid).argv"), encoding: .utf8)
            .split(separator: "\n").map(String.init)
    }

    private func withChat(authorize: Bool, privacyMode: PrivacyMode = .strict,
                          _ body: (CommandemChat) async throws -> Void) async throws {
        let chat = CommandemChat()
        chats.append(chat)
        do {
            try await start(chat, authorize: authorize, privacyMode: privacyMode)
            try await body(chat)
        }
        catch { try await stopAndJoin(chat); throw error }
        try await stopAndJoin(chat)
    }

    func testNoOptInKeepsLegacyWireEvenThroughOwnerHelper() async throws {
        try await withChat(authorize: false) { chat in
            chat.sendOwnerMessage("synthetic legacy text")
            try await self.waitFor { ((try? self.received().count) ?? 0) == 1 }
            let frame = try XCTUnwrap(self.received().first)
            // Every turn now states its authorship and names its bubble; the
            // override-only origin marker stays absent without the opt-in.
            XCTAssertEqual(Set(frame.keys), ["text", "authorship", "privacy_message_id"])
            XCTAssertNil(frame["privacy_origin"], "no opt-in: no override origin marker")
            XCTAssertEqual(frame["text"] as? String, "synthetic legacy text")
        }
    }

    // MARK: authorship on every turn line (privacy redesign S1)

    private func authorship(ofFrame index: Int) throws -> String? {
        try received()[index]["authorship"] as? String
    }

    /// One fresh chat per send, so each case is an idle turn of its own.
    private func sentAuthorship(privacyMode: PrivacyMode = .strict,
                                _ body: (CommandemChat) -> Void) async throws -> [String: Any] {
        var frame: [String: Any] = [:]
        let before = try received().count
        try await withChat(authorize: false, privacyMode: privacyMode) { chat in
            body(chat)
            try await self.waitFor { ((try? self.received().count) ?? 0) == before + 1 }
            frame = try XCTUnwrap(self.received().last)
            let bubble = try XCTUnwrap(chat.messages.last(where: { $0.role == "user" }))
            XCTAssertEqual(frame["privacy_message_id"] as? String, bubble.id.uuidString,
                           "every turn names its bubble so a label can find it")
            XCTAssertEqual(bubble.authorship.rawValue, frame["authorship"] as? String)
        }
        return frame
    }

    func testASendThatStatesNoAuthorshipIsUnknownNeverOwner() async throws {
        let frame = try await sentAuthorship { $0.send("synthetic unclassified site") }
        XCTAssertEqual(frame["authorship"] as? String, ChatPrivacyAuthorship.unknown.rawValue)
    }

    func testComposerSendCarriesTheComposerVerdict() async throws {
        var frame = try await sentAuthorship { $0.sendOwnerMessage("synthetic typed", authorship: .ownerComposed) }
        XCTAssertEqual(frame["authorship"] as? String, ChatPrivacyAuthorship.ownerComposed.rawValue)
        frame = try await sentAuthorship { $0.sendOwnerMessage("synthetic teed", authorship: .ownerRelayed) }
        XCTAssertEqual(frame["authorship"] as? String, ChatPrivacyAuthorship.ownerRelayed.rawValue)
        frame = try await sentAuthorship { $0.sendOwnerMessage("synthetic default helper") }
        XCTAssertEqual(frame["authorship"] as? String, ChatPrivacyAuthorship.ownerRelayed.rawValue,
                       "the helper's default is the weaker owner claim")
        frame = try await sentAuthorship {
            $0.sendOwnerMessage("@Commander synthetic", wire: "synthetic delegation prompt", authorship: .ownerComposed)
        }
        XCTAssertEqual(frame["authorship"] as? String, ChatPrivacyAuthorship.ownerRelayed.rawValue,
                       "a rewritten wire is not the text the owner typed")
    }

    func testAutomaticAndRelayedTurnsCannotCarryAnOwnerClaim() async throws {
        var frame = try await sentAuthorship {
            $0.send("synthetic continuation", auto: true, authorship: .ownerComposed, automaticReason: .idleContinue)
        }
        XCTAssertEqual(frame["authorship"] as? String, ChatPrivacyAuthorship.automatic.rawValue)
        frame = try await sentAuthorship {
            $0.send("synthetic resume", tierRouted: true, authorship: .ownerComposed, automaticReason: .quotaResume)
        }
        XCTAssertEqual(frame["authorship"] as? String, ChatPrivacyAuthorship.automatic.rawValue)
        frame = try await sentAuthorship {
            $0.send("synthetic live note", tierRouted: true, authorship: .ownerComposed, automaticReason: .operatorNote)
        }
        XCTAssertEqual(frame["authorship"] as? String, ChatPrivacyAuthorship.relayed.rawValue)
        // A named note is never accepted into an ephemeral chat: standard mode.
        frame = try await sentAuthorship(privacyMode: .standard) { $0.sendNamedAnnounce("synthetic named note") { _ in } }
        XCTAssertEqual(frame["authorship"] as? String, ChatPrivacyAuthorship.relayed.rawValue)
        frame = try await sentAuthorship(privacyMode: .standard) {
            $0.sendNamedAnnounce("synthetic mounted note", authorship: .automatic) { _ in }
        }
        XCTAssertEqual(frame["authorship"] as? String, ChatPrivacyAuthorship.automatic.rawValue,
                       "a mounted note the app sends unprompted is automatic")
        frame = try await sentAuthorship { $0.send("synthetic agent claim", tierRouted: true, authorship: .agent) }
        XCTAssertEqual(frame["authorship"] as? String, ChatPrivacyAuthorship.unknown.rawValue,
                       "the app never claims agent")
    }

    func testOwnerClickOnAppTextIsRelayed() async throws {
        var frame = try await sentAuthorship { $0.continueFromInterruption() }
        XCTAssertEqual(frame["authorship"] as? String, ChatPrivacyAuthorship.ownerRelayed.rawValue)
        frame = try await sentAuthorship {
            $0.restoredUnsent = [.init(text: "synthetic restored", images: [], wire: nil, roadmapRef: nil)]
            $0.sendRestoredUnsent()
        }
        XCTAssertEqual(frame["authorship"] as? String, ChatPrivacyAuthorship.ownerRelayed.rawValue)
    }

    func testHeldSendKeepsItsClaimAndAnUnstatedOneStaysUnknown() async throws {
        var frame = try await sentAuthorship {
            $0.testSetHeldSends([CommandemChat.HeldSend(id: UUID(), text: "synthetic held typed", images: [],
                                                        wire: nil, roadmapRef: nil, authorship: .ownerComposed)])
            $0.releaseQuotaHold(dispatch: true)
        }
        XCTAssertEqual(frame["authorship"] as? String, ChatPrivacyAuthorship.ownerComposed.rawValue)
        frame = try await sentAuthorship {
            $0.testSetHeldSends([CommandemChat.HeldSend(id: UUID(), text: "synthetic held unstated", images: [],
                                                        wire: nil, roadmapRef: nil)])
            $0.releaseQuotaHold(dispatch: true)
        }
        XCTAssertEqual(frame["authorship"] as? String, ChatPrivacyAuthorship.unknown.rawValue)
    }

    func testParkedResendForgetsAnEarlierOwnerClaim() {
        let chat = CommandemChat()
        chat.pendingResend = "synthetic typed"
        chat.pendingResendAuthorship = .ownerComposed
        chat.pendingResend = "synthetic text parked by an unclassified site"
        XCTAssertEqual(chat.pendingResendAuthorship, .unknown,
                       "assigning the text resets the claim; a site must state it again")
    }

    func testOwnerAndGenericSteeringUseExactBubbleIdentityAndClosedOrigins() async throws {
        try await withChat(authorize: true) { chat in
            chat.sendOwnerMessage("synthetic owner text")
            try await self.waitFor { ((try? self.received().count) ?? 0) == 1 }
            let owner = try XCTUnwrap(self.received().first)
            let bubble = try XCTUnwrap(chat.messages.last(where: { $0.role == "user" }))
            XCTAssertEqual(owner["privacy_origin"] as? String, "owner")
            XCTAssertEqual(owner["privacy_message_id"] as? String, bubble.id.uuidString)
            chat.send("synthetic generic correction") // auto=false is not owner evidence
            try await self.waitFor { ((try? self.received().count) ?? 0) == 2 }
            let correction = try XCTUnwrap(self.received().last)
            let queued = try XCTUnwrap(chat.messages.last(where: { $0.role == "user" }))
            XCTAssertEqual(correction["privacy_origin"] as? String, "automatic")
            XCTAssertEqual(correction["privacy_message_id"] as? String, queued.id.uuidString)
            XCTAssertEqual(correction["id"] as? String, queued.id.uuidString, "existing steering identity retained")
        }
    }

    func testHeldAndRestoredDispatchCannotManufactureOwnerProvenance() async throws {
        try await withChat(authorize: true) { chat in
            let held = CommandemChat.HeldSend(id: UUID(), text: "synthetic held", images: [], wire: nil, roadmapRef: nil)
            chat.testSetHeldSends([held])
            chat.releaseQuotaHold(dispatch: true)
            try await self.waitFor { ((try? self.received().count) ?? 0) == 1 }
            chat.restoredUnsent = [.init(text: "synthetic restored", images: [], wire: nil, roadmapRef: nil)]
            chat.sendRestoredUnsent()
            try await self.waitFor { ((try? self.received().count) ?? 0) == 2 }
            for frame in try self.received() {
                XCTAssertEqual(frame["privacy_origin"] as? String, "automatic")
            }
        }
    }

    func testOldGenerationTokenCannotBindFreshExplicitAuthorization() async throws {
        try await withChat(authorize: true) { chat in
            let old = chat.generation
            try await self.stopAndJoin(chat)
            try await self.start(chat, authorize: true)
            XCTAssertNotEqual(chat.generation, old)
            chat.send("synthetic stale routed text", tierRouted: true, privacyOwnerGeneration: old)
            try await self.waitFor { ((try? self.received().count) ?? 0) == 1 }
            XCTAssertEqual(try self.received().first?["privacy_origin"] as? String, "automatic")
        }
    }

    func testGenericProfileRestartDoesNotRecaptureOrLabelOwner() async throws {
        try await withChat(authorize: true) { chat in
            try await self.stopAndJoin(chat)
            try await self.start(chat, authorize: false, account: "synthetic-profile")
            chat.sendOwnerMessage("synthetic after profile change")
            try await self.waitFor { ((try? self.received().count) ?? 0) == 1 }
            XCTAssertNil(try self.received().first?["privacy_origin"])
            // Every turn names its bubble now (so a label can find it); that is
            // an identifier, not an owner claim. The claim is the weaker helper
            // default, never owner_composed.
            XCTAssertNotNil(try self.received().first?["privacy_message_id"])
            XCTAssertEqual(try self.received().first?["authorship"] as? String, ChatPrivacyAuthorship.ownerRelayed.rawValue)
        }
    }

    func testEphemeralOwnerAuthorizationStartsFreshWithoutResumeOrFork() async throws {
        // The fake peer proves native argv/lifecycle behavior only; this is
        // not acceptance of Strict eligibility or of any provider's retention.
        for privacyMode in [PrivacyMode.incognito, .strict] {
            let chat = CommandemChat()
            chats.append(chat)
            var retiredPID: Int32?
            do {
                try await start(chat, authorize: false, provider: "claude", privacyMode: privacyMode)
                XCTAssertEqual(chat.sessionID, "synthetic-origin-session",
                               "INSTRUMENT_INVALID: existing ephemeral session identity was not delivered")
                let before = chat.generation
                let oldPID = try XCTUnwrap(chat.processIdentifierForTesting)
                retiredPID = oldPID
                let initial = try argv(for: oldPID)
                XCTAssertFalse(initial.contains { $0.hasPrefix("--authorize-project-privacy") })

                chat.startProjectPrivacyOwnerSession()
                try await waitFor {
                    chat.isRunning && chat.connected && !chat.loading
                        && chat.processIdentifierForTesting != oldPID
                }
                try await waitFor { errno = 0; return Darwin.kill(oldPID, 0) == -1 && errno == ESRCH }
                let ownerPID = try XCTUnwrap(chat.processIdentifierForTesting)
                XCTAssertNotEqual(chat.generation, before, "owner authorization requires a fresh generation")
                let owner = try argv(for: ownerPID)
                XCTAssertEqual(owner.first, "chat")
                XCTAssertEqual(owner.last, "synthetic-origin-project")
                let agent = try XCTUnwrap(owner.firstIndex(of: "--agent"))
                XCTAssertLessThan(agent + 1, owner.count)
                if agent + 1 < owner.count { XCTAssertEqual(owner[agent + 1], "claude") }
                XCTAssertEqual(owner.filter { $0 == "--authorize-project-privacy" }.count, 1)
                XCTAssertEqual(owner.filter { $0 == "--privacy-override-client=chat-v1" }.count, 1)
                XCTAssertFalse(owner.contains { $0 == "--resume" || $0.hasPrefix("--resume=") },
                               "EPHEMERAL_OWNER_RESUME: an owner restart must never reload an ephemeral session")
                XCTAssertFalse(owner.contains { $0 == "--fork" || $0.hasPrefix("--fork=") },
                               "an owner restart must never fork retained ephemeral history")
                let deliveredMode = try String(contentsOf: root.appendingPathComponent("\(ownerPID).mode"),
                                               encoding: .utf8).trimmingCharacters(in: .whitespacesAndNewlines)
                XCTAssertEqual(deliveredMode, privacyMode.rawValue)
                XCTAssertTrue(try received().isEmpty, "owner restart must not send or resume the original text")
            } catch {
                if let retiredPID {
                    errno = 0
                    if Darwin.kill(retiredPID, 0) != -1 || errno != ESRCH {
                        preserveRootForUnjoinedChild = true
                    }
                }
                try await stopAndJoin(chat)
                throw error
            }
            try await stopAndJoin(chat)
        }
    }

    func testUnsupportedAndUnresolvedStartsNeverRememberAuthorization() async throws {
        let chat = CommandemChat()
        chats.append(chat)
        defaults.set(true, forKey: ChatTransportPrefs.enabledKey)
        chat.start(commandemPath: script.path, project: "synthetic-origin-project", mode: "default",
                   resume: nil, agent: "codex", authorizeProjectPrivacy: true)
        XCTAssertFalse(chat.isRunning, "unix-host preference must refuse before either child starts")
        defaults.set(false, forKey: ChatTransportPrefs.enabledKey)
        chat.start(commandemPath: nil, project: "synthetic-origin-project", mode: "default",
                   resume: nil, authorizeProjectPrivacy: true)
        XCTAssertFalse(chat.isRunning)
        do {
            try await start(chat, authorize: false)
            chat.sendOwnerMessage("synthetic after unresolved start")
            try await waitFor { ((try? self.received().count) ?? 0) == 1 }
            XCTAssertNil(try received().first?["privacy_origin"])
        } catch { try await stopAndJoin(chat); throw error }
        try await stopAndJoin(chat)
    }
}
