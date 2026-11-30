import Foundation
import XCTest
@testable import CommandemMenuBar

// Probe tests for AnnounceWatch: the app-side delivery of operator notes staged
// by `commandem announce`. The proxy is never spawned (zero quota) -- the pure
// routing (plan), the "[operator]" marker, the staged-record decode, and the
// non-live pendingDraft branch are all exercised without a claude turn.
@MainActor
final class AnnounceWatchTests: XCTestCase {

    private func rec(project: String = "repoA", message: String = "hold the pushes",
                     draft: Bool? = nil, createdAt: String? = nil) -> AnnounceRecord {
        AnnounceRecord(id: "1-abc", project: project, message: message,
                       draft: draft, created_at: createdAt)
    }

    func testMixedCaseDottedAPIProfileKeepsExactInstanceRouting() {
        let sender = "api:TeamCase.v2@11111111-1111-4111-8111-111111111111"
        let peer = "api:TeamCase.v2@22222222-2222-4222-8222-222222222222"
        XCTAssertFalse(AnnounceWatch.accepts(agent: sender, to: "api:TeamCase.v2", from: sender))
        XCTAssertTrue(AnnounceWatch.accepts(agent: peer, to: peer, from: sender))
        XCTAssertFalse(AnnounceWatch.accepts(agent: sender, to: peer, from: nil))
        XCTAssertFalse(AnnounceWatch.accepts(agent: peer, to: nil, from: "api:TeamCase.v2"))
        XCTAssertFalse(AnnounceWatch.accepts(agent: "codex@22222222-2222-4222-8222-222222222222", to: peer, from: nil))
    }

    func testExactLaneRoutingExcludesOnlyTheSender() {
        let sender = "codex@11111111-1111-4111-8111-111111111111"
        let peer = "codex@22222222-2222-4222-8222-222222222222"
        XCTAssertTrue(AnnounceWatch.accepts(agent: peer, to: "codex", from: sender))
        XCTAssertFalse(AnnounceWatch.accepts(agent: sender, to: "codex", from: sender))
        XCTAssertTrue(AnnounceWatch.accepts(agent: peer, to: peer, from: sender))
        XCTAssertFalse(AnnounceWatch.accepts(agent: sender, to: peer, from: nil))
        XCTAssertFalse(AnnounceWatch.accepts(agent: "claude@22222222-2222-4222-8222-222222222222", to: peer, from: nil))
        XCTAssertFalse(AnnounceWatch.accepts(agent: peer, to: "codex", from: "codex"),
                       "legacy provider-only exclusion stays conservative")
    }

    func testExactMissingTargetNeverDraftsIntoPreferredPane() {
        let project = "announce-exact-missing-\(UUID().uuidString)"
        let count = ChatRegistry.shared.allChats().count
        let source = AnnounceRecord(id: "exact-missing", project: project, message: "coordinate",
                                    draft: true, created_at: nil,
                                    to: "codex@22222222-2222-4222-8222-222222222222")
        let result = AnnounceWatch.deliverResolved(source)
        XCTAssertEqual(result.outcome, .skipped)
        XCTAssertEqual(result.reason, .noMatchingLiveLane)
        XCTAssertEqual(ChatRegistry.shared.allChats().count, count,
                       "missing exact recipients must never create a fallback chat")
    }

    func testRegistryChatInstancesHaveDistinctStableAddresses() {
        let project = "announce-address-\(UUID().uuidString)"
        let primary = ChatRegistry.shared.chat(for: project, agent: "codex")
        let secondary = ChatRegistry.shared.chat(for: project, secondary: true, agent: "codex")
        XCTAssertNotEqual(primary.announceAddress, secondary.announceAddress)
        XCTAssertTrue(primary.announceAddress.hasPrefix("codex@"))
        XCTAssertNotNil(UUID(uuidString: primary.announceLaneID))
        let address = primary.announceAddress
        primary.stop()
        XCTAssertEqual(primary.announceAddress, address, "process stop cannot change instance identity")
        XCTAssertTrue(AnnounceWatch.accepts(agent: secondary.announceAddress, to: "codex", from: address))
        XCTAssertFalse(AnnounceWatch.accepts(agent: primary.announceAddress, to: "codex", from: address))
    }

    func testAddressFollowsLiveProviderAfterCrossProviderTierRouting() {
        let chat = CommandemChat()
        let token = chat.announceLaneID
        XCTAssertEqual(chat.registryAgent, "claude")
        chat.setLastStartArgsForTesting(agent: "codex")
        XCTAssertEqual(chat.announceAddress, "codex@" + token)
        XCTAssertTrue(AnnounceWatch.accepts(agent: chat.announceAddress, to: "codex", from: nil))
        XCTAssertFalse(AnnounceWatch.accepts(agent: chat.announceAddress, to: nil, from: "codex@" + token))
        chat.setLastStartArgsForTesting(agent: "claude")
        XCTAssertEqual(chat.announceAddress, "claude@" + token)
        XCTAssertFalse(AnnounceWatch.accepts(agent: chat.announceAddress, to: "codex@" + token, from: nil),
                       "an exact old-provider reply must not rebound after the lane changes provider")
    }

    func testExactReplyReturnsToSourceProjectWithSafeShellArguments() throws {
        let project = "-Source $(printf INJECTED)'s project"
        let sender = "codex@11111111-1111-4111-8111-111111111111"
        let source = AnnounceRecord(id: "reply", project: "Destination", message: "status?",
                                    draft: false, created_at: nil, from: sender,
                                    from_project: project)
        let text = AnnounceWatch.composed(source)
        XCTAssertTrue(text.contains("--to \(sender) --yes --"), text)
        XCTAssertFalse(text.contains("--draft"), text)
        XCTAssertTrue(text.contains("--yes -- \(AnnounceWatch.shellArgument(project))"), text)
        let start = try XCTUnwrap(text.range(of: "commandem announce "))
        let command = String(text[start.lowerBound...].dropLast())
        let process = Process()
        process.executableURL = URL(fileURLWithPath: "/bin/sh")
        process.arguments = ["-c", "commandem() { printf '%s\\n' \"$@\"; }; " + command]
        let pipe = Pipe()
        process.standardOutput = pipe
        try process.run()
        let output = pipe.fileHandleForReading.readDataToEndOfFile()
        process.waitUntilExit()
        XCTAssertEqual(process.terminationStatus, 0)
        XCTAssertEqual(String(decoding: output, as: UTF8.self),
                       "announce\n--to\n" + sender + "\n--yes\n--\n" + project + "\n<your reply>\n")
    }

    func testSenderNicknameDoesNotInventAnUnroutableReplyCommand() {
        let source = AnnounceRecord(id: "label", project: "Commandem", message: "status?",
                                    draft: false, created_at: nil, from: "codex-render-oct4")
        let text = AnnounceWatch.composed(source)
        XCTAssertTrue(text.contains("not a chat address"), text)
        XCTAssertFalse(text.contains("--to codex-render-oct4"), text)
    }

    // The marker is applied by the delivering app so a live send and a
    // pendingDraft tee are marked identically; the record carries the RAW text.
    func testOperatorMarker() {
        XCTAssertEqual(AnnounceWatch.marked("hold"), "[note] hold")
    }

    // plan routes each combination correctly (pure, no side effects).
    func testPlanBranches() {
        // A live session gets the note as the next turn.
        XCTAssertEqual(AnnounceWatch.plan(rec(), live: true), .delivered)
        // Non-live + --draft tees a draft; non-live without --draft is skipped.
        XCTAssertEqual(AnnounceWatch.plan(rec(draft: true), live: false), .drafted)
        XCTAssertEqual(AnnounceWatch.plan(rec(draft: false), live: false), .skipped)
        XCTAssertEqual(AnnounceWatch.plan(rec(draft: nil), live: false), .skipped)
    }

    func testResolutionCarriesCausalOutcomeEvidence() {
        var addressed = rec(draft: false)
        addressed.to = "claude"
        let delivered = AnnounceWatch.resolution(addressed, liveLaneCount: 2)
        XCTAssertEqual(delivered.outcome, .delivered)
        XCTAssertEqual(delivered.matchingLanes, 2)
        XCTAssertEqual(delivered.reason, .liveLaneAccepted)

        let skipped = AnnounceWatch.resolution(addressed, liveLaneCount: 0)
        XCTAssertEqual(skipped.outcome, .skipped)
        XCTAssertEqual(skipped.reason, .noMatchingLiveLane)

        let draftAddressed = AnnounceRecord(id: "draft", project: "repoA", message: "hold",
                                           draft: true, created_at: nil, to: "claude")
        let drafted = AnnounceWatch.resolution(draftAddressed, liveLaneCount: 0)
        XCTAssertEqual(drafted.outcome, .drafted)
        XCTAssertEqual(drafted.reason, .pendingNoteSaved)
    }

    // A note staged long ago (app was down) is dropped rather than fired as a
    // surprise turn -- but only when the timestamp actually parses.
    func testPlanExpiry() {
        let old = ISO8601DateFormatter().string(from: Date(timeIntervalSince1970: 1000))
        XCTAssertEqual(AnnounceWatch.plan(rec(createdAt: old), live: true), .expired)
        // A missing/unparseable timestamp must NOT expire (deliver, don't drop).
        XCTAssertEqual(AnnounceWatch.plan(rec(createdAt: nil), live: true), .delivered)
        XCTAssertEqual(AnnounceWatch.plan(rec(createdAt: "not-a-date"), live: true), .delivered)
    }

    // The Swift decoder matches internal/announce.Record's JSON (additive
    // tolerant; the RAW message, no baked-in marker).
    func testDecodeStagedRecord() throws {
        let json = """
        {
          "id": "1789083231-878866537327",
          "project": "repoA",
          "message": "pausing pushes, hold",
          "draft": true,
          "created_at": "2026-09-10T23:33:51.793979Z",
          "author_pid": 71339
        }
        """.data(using: .utf8)!
        let r = try JSONDecoder().decode(AnnounceRecord.self, from: json)
        XCTAssertEqual(r.project, "repoA")
        XCTAssertEqual(r.message, "pausing pushes, hold")
        XCTAssertFalse(r.message.hasPrefix("[operator]"), "record must carry the RAW message")
        XCTAssertEqual(r.draft, true)
        XCTAssertNotNil(r.createdDate, "RFC3339 with fractional seconds must parse")
    }

    // deliver on a NON-LIVE project (no process spawned) stages the note as a
    // labeled card (pendingAnnounceNote), NOT a silent dump into the
    // free-text composer -- 2026-09-26: a --draft note previously landed in
    // pendingDraft, indistinguishable from something the owner typed. The
    // full composed() text (marker + reply hint) rides as sendText so Send
    // still delivers it verbatim; the card's own preview uses the RAW
    // message instead.
    func testDeliverNonLiveStagesAPendingAnnounceNoteNotADraft() {
        let project = "announce-probe-\(UUID().uuidString.prefix(8))"
        let outcome = AnnounceWatch.deliver(
            AnnounceRecord(id: "x", project: project, message: "review the diff",
                           draft: true, created_at: nil))
        XCTAssertEqual(outcome, .drafted)
        let chat = ChatRegistry.shared.existingChat(for: project)
        XCTAssertNil(chat?.pendingDraft, "must not silently fill the free-text composer")
        let note = chat?.pendingAnnounceNote
        XCTAssertEqual(note?.message, "review the diff", "the card previews the RAW message")
        XCTAssertEqual(note?.sendText, "[note] review the diff", "Send still delivers the composed text")
        XCTAssertEqual(note?.from, "")
    }

    // The addressed case: from/options ride onto the card so it can name the
    // sender and show suggested replies, matching composed()'s own content.
    func testDeliverNonLiveAddressedNoteCarriesFromAndOptions() {
        let project = "announce-addr-\(UUID().uuidString.prefix(8))"
        let outcome = AnnounceWatch.deliver(
            AnnounceRecord(id: "z", project: project, message: "which mission?",
                           draft: true, created_at: nil, to: "codex", from: "claude",
                           options: ["558", "none"]))
        XCTAssertEqual(outcome, .drafted)
        let note = ChatRegistry.shared.existingChat(for: project, agent: "codex")?.pendingAnnounceNote
        XCTAssertEqual(note?.from, "claude")
        XCTAssertEqual(note?.options ?? [], ["558", "none"])
        XCTAssertTrue(note?.sendText.contains("Suggested replies: 558 | none") ?? false)
    }

    // A non-live project without --draft is dropped (no chat created, no card).
    func testDeliverNonLiveNoDraftSkips() {
        let project = "announce-skip-\(UUID().uuidString.prefix(8))"
        let outcome = AnnounceWatch.deliver(
            AnnounceRecord(id: "y", project: project, message: "fyi",
                           draft: false, created_at: nil))
        XCTAssertEqual(outcome, .skipped)
        XCTAssertNil(ChatRegistry.shared.existingChat(for: project)?.pendingDraft)
        XCTAssertNil(ChatRegistry.shared.existingChat(for: project)?.pendingAnnounceNote)
    }

    // 2026-09-25: a Claude chat and a Codex chat were both live on the same
    // project; the announce reached only the pane's preferred-agent lane.
    // Every lane of THIS project (both panes, every agent) must be selected,
    // and a sibling project sharing the name prefix must not.
    func testRunningChatKeysCoverEveryLaneOfTheProjectOnly() {
        let keys = [
            ChatRegistry.chatStorageKey(for: "Commandem", agent: "claude"),
            ChatRegistry.chatStorageKey(for: "Commandem", agent: "codex"),
            ChatRegistry.chatStorageKey(for: "Commandem", secondary: true, agent: "codex"),
            ChatRegistry.chatStorageKey(for: "Commandem-opus3", agent: "claude"),
        ]
        let got = ChatRegistry.runningChatKeys(for: "Commandem", in: keys)
        XCTAssertEqual(got.count, 3)
        XCTAssertFalse(got.contains { $0.hasPrefix("Commandem-opus3") })
    }

    // Agent-to-agent addressing (2026-09-25).
    func testAcceptsFiltersByRecipientAndSkipsTheSender() {
        XCTAssertTrue(AnnounceWatch.accepts(agent: "codex", to: "codex", from: "claude"))
        XCTAssertFalse(AnnounceWatch.accepts(agent: "claude", to: "codex", from: "claude"))
        XCTAssertFalse(AnnounceWatch.accepts(agent: "gemini", to: "codex", from: nil))
        XCTAssertFalse(AnnounceWatch.accepts(agent: "claude", to: nil, from: "Claude"),
                       "the sender's own lane never receives its note")
        XCTAssertTrue(AnnounceWatch.accepts(agent: "claude", to: nil, from: nil),
                      "an unaddressed human announce still reaches every lane")
    }

    func testComposedNoteNamesSenderOptionsAndReplyCommand() {
        let rec = AnnounceRecord(id: "a", project: "Commandem", message: "which mission?",
                                 draft: nil, created_at: nil, to: "codex", from: "claude",
                                 options: ["558", "none"])
        let text = AnnounceWatch.composed(rec)
        XCTAssertTrue(text.hasPrefix("[note from claude] " + AnnounceWatch.peerNotice + "\n\nwhich mission?"), text)
        XCTAssertTrue(text.contains("Suggested replies: 558 | none"), text)
        XCTAssertTrue(text.contains("commandem announce --to claude --draft --yes -- Commandem"), text)
    }

    // Item 2 (2026-11-03): instance addresses change on every relaunch, so a
    // sender tab with a permanent @name is shown by that name and replied to
    // through the named mailbox; the exact address stays in the hint tail.
    func testComposedNoteShowsPermanentSenderNameInHeaderAndReplyHint() {
        let address = "claude@11111111-1111-4111-8111-111111111111"
        let rec = AnnounceRecord(id: "n", project: "Commandem", message: "status?",
                                 draft: nil, created_at: nil, to: "codex", from: address,
                                 from_project: "Commandem", from_name: "commandem-side")
        let text = AnnounceWatch.composed(rec)
        XCTAssertTrue(text.hasPrefix("[note from @commandem-side] " + AnnounceWatch.peerNotice + "\n\nstatus?"), text)
        XCTAssertTrue(text.contains("commandem announce --to @commandem-side --yes -- Commandem"), text)
        XCTAssertFalse(text.contains("--to " + address), "the reply must not target a relaunch-fragile address")
        XCTAssertTrue(text.contains(address), "the exact address stays available for diagnostics")
    }

    func testUnnamedSenderAndMalformedNameFallBackToTheExactAddress() {
        let address = "claude@11111111-1111-4111-8111-111111111111"
        for name in [nil, "", "Bad Name", "@x", "../etc"] as [String?] {
            let rec = AnnounceRecord(id: "u", project: "Commandem", message: "status?",
                                     draft: nil, created_at: nil, to: "codex", from: address,
                                     from_name: name)
            let text = AnnounceWatch.composed(rec)
            XCTAssertTrue(text.hasPrefix("[note from \(address)] " + AnnounceWatch.peerNotice + "\n\nstatus?"), text)
            XCTAssertTrue(text.contains("--to " + address), text)
        }
    }

    func testUnaddressedNoteKeepsTheClassicMarker() {
        let rec = AnnounceRecord(id: "b", project: "P", message: "hold pushes",
                                 draft: nil, created_at: nil)
        XCTAssertEqual(AnnounceWatch.composed(rec), "[note] hold pushes")
    }

    func testRecordDecodesAddressingFieldsAndOlderRecords() throws {
        let new = try JSONDecoder().decode(AnnounceRecord.self, from: Data(
            #"{"id":"x","project":"P","message":"m","to":"codex","from":"claude","options":["a"]}"#.utf8))
        XCTAssertEqual(new.to, "codex"); XCTAssertEqual(new.options ?? [], ["a"])
        let old = try JSONDecoder().decode(AnnounceRecord.self, from: Data(
            #"{"id":"y","project":"P","message":"m"}"#.utf8))
        XCTAssertNil(old.to); XCTAssertNil(old.from)
    }

    func testReceiptStoreIsContentFreeMode600AndReplayVisible() throws {
        let directory = FileManager.default.temporaryDirectory
            .appendingPathComponent("announce-receipt-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: directory) }
        let source = AnnounceRecord(id: "receipt-1", project: "Commandem",
                                    message: "private operator text", draft: false,
                                    created_at: "2026-09-29T12:00:00Z",
                                    to: "claude", from: "codex", options: ["yes", "no"])
        let resolution = AnnounceWatch.Resolution(
            outcome: .skipped, matchingLanes: 0,
            reason: .noMatchingLiveLane)
        let receipt = AnnounceReceiptStore.receipt(
            for: source, resolution: resolution,
            resolvedAt: Date(timeIntervalSince1970: 1_800_000_000))
        try AnnounceReceiptStore.write(receipt, directory: directory)

        XCTAssertTrue(AnnounceReceiptStore.hasValidReceipt(id: "receipt-1", directory: directory),
                      "a durable receipt suppresses replay of a leftover staged file")
        let target = AnnounceReceiptStore.path(for: "receipt-1", directory: directory)
        let data = try Data(contentsOf: target)
        let text = String(decoding: data, as: UTF8.self)
        XCTAssertFalse(text.contains("private operator text"))
        XCTAssertFalse(text.contains("\"message\""))
        XCTAssertFalse(text.contains("\"options\""))
        let attrs = try FileManager.default.attributesOfItem(atPath: target.path)
        XCTAssertEqual((attrs[.posixPermissions] as? NSNumber)?.intValue, 0o600)

        let decoded = try JSONDecoder().decode(AnnounceOutcomeReceipt.self, from: data)
        XCTAssertEqual(decoded.outcome, .skipped)
        XCTAssertEqual(decoded.to, "claude")
        XCTAssertEqual(decoded.from, "codex")
        XCTAssertEqual(decoded.matching_lanes, 0)
    }

    func testExactAndCustomAPILaneReceiptsRemainReplayVisible() throws {
        let directory = FileManager.default.temporaryDirectory
            .appendingPathComponent("announce-exact-" + UUID().uuidString, isDirectory: true)
        defer { try? FileManager.default.removeItem(at: directory) }
        let uuid = "11111111-1111-4111-8111-111111111111"
        for (index, lane) in ["codex@" + uuid, "api:" + uuid, "api:" + uuid + "@" + uuid,
                              "api:TeamCase.v2", "api:TeamCase@" + uuid,
                              "api:team.v2@" + uuid, "api:9Team.API_-@" + uuid].enumerated() {
            let source = AnnounceRecord(id: "exact-\(index)", project: "P", message: "private", draft: false,
                                        created_at: "2026-09-29T12:00:00Z", to: lane, from: lane)
            let receipt = AnnounceReceiptStore.receipt(for: source, resolution:
                AnnounceWatch.Resolution(outcome: .delivered, matchingLanes: 1, reason: .liveLaneAccepted))
            XCTAssertNoThrow(try AnnounceReceiptStore.write(receipt, directory: directory), lane)
            guard AnnounceReceiptStore.hasValidReceipt(id: source.id, directory: directory) else {
                XCTFail("Missing replay receipt for " + lane)
                continue
            }
            let data = try Data(contentsOf: AnnounceReceiptStore.path(for: source.id, directory: directory))
            let decoded = try JSONDecoder().decode(AnnounceOutcomeReceipt.self, from: data)
            XCTAssertEqual(decoded.to, lane)
            XCTAssertEqual(decoded.from, lane)
            XCTAssertFalse(String(decoding: data, as: UTF8.self).contains("private"))
        }
    }

    func testReceiptLaneGrammarRejectsMalformedAddressesAndKeepsIDsRestricted() throws {
        let directory = FileManager.default.temporaryDirectory
            .appendingPathComponent("announce-invalid-lane-" + UUID().uuidString, isDirectory: true)
        defer { try? FileManager.default.removeItem(at: directory) }
        for lane in ["codex@broken", "codex@11111111-1111-4111-8111-111111111111\n", "codex@@11111111-1111-4111-8111-111111111111",
                     "../codex", "codex lane", String(repeating: "a", count: 129)] {
            let source = AnnounceRecord(id: "invalid", project: "P", message: "private", draft: false,
                                        created_at: "2026-09-29T12:00:00Z", to: lane, from: nil)
            let receipt = AnnounceReceiptStore.receipt(for: source, resolution:
                AnnounceWatch.Resolution(outcome: .delivered, matchingLanes: 1, reason: .liveLaneAccepted))
            XCTAssertThrowsError(try AnnounceReceiptStore.write(receipt, directory: directory), lane)
        }
        let source = AnnounceRecord(id: "codex@11111111-1111-4111-8111-111111111111",
                                    project: "P", message: "private", draft: false, created_at: nil)
        let receipt = AnnounceReceiptStore.receipt(for: source, resolution:
            AnnounceWatch.Resolution(outcome: .delivered, matchingLanes: 1, reason: .liveLaneAccepted))
        XCTAssertThrowsError(try AnnounceReceiptStore.write(receipt, directory: directory))
    }

    func testInvalidReceiptDoesNotSuppressReplay() throws {
        let directory = FileManager.default.temporaryDirectory
            .appendingPathComponent("announce-invalid-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: directory) }
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        let target = AnnounceReceiptStore.path(for: "same", directory: directory)
        let malformed = #"{"schema_version":1,"id":"same","project":"P","outcome":"skipped","staged_at":"not-a-timestamp","resolved_at":"2026-09-29T00:00:01Z","draft_requested":false,"matching_lanes":0,"reason":"no_matching_live_lane"}"#
        try Data(malformed.utf8).write(to: target)
        XCTAssertFalse(AnnounceReceiptStore.hasValidReceipt(id: "same", directory: directory))
    }

    func testReceiptWriteFailureStillRoutesAndRemovesStageExactlyOnce() async throws {
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("announce-write-failure-\(UUID().uuidString)", isDirectory: true)
        let stageDirectory = root.appendingPathComponent("announce", isDirectory: true)
        let receiptBlocker = root.appendingPathComponent("receipt-blocker")
        try FileManager.default.createDirectory(at: stageDirectory, withIntermediateDirectories: true)
        XCTAssertTrue(FileManager.default.createFile(atPath: receiptBlocker.path, contents: Data("block".utf8)))
        AnnounceWatch.dirOverride = stageDirectory
        AnnounceReceiptStore.dirOverride = receiptBlocker
        var events: [String] = []
        AnnounceWatch.sink = { events.append($0) }
        defer {
            AnnounceWatch.sink = nil
            AnnounceWatch.dirOverride = nil
            AnnounceReceiptStore.dirOverride = nil
            try? FileManager.default.removeItem(at: root)
        }

        let project = "announce-failure-\(UUID().uuidString.prefix(8))"
        let source = AnnounceRecord(id: "failure-1", project: project, message: "route once",
                                    draft: true, created_at: nil)
        let stage = stageDirectory.appendingPathComponent("failure-1.json")
        try JSONEncoder().encode(source).write(to: stage)

        await AnnounceWatch.tick()
        XCTAssertEqual(events, ["drafted:\(project)"], "receipt I/O must not block routing")
        XCTAssertFalse(FileManager.default.fileExists(atPath: stage.path),
                       "a receipt failure must not retain a replayable stage")
        XCTAssertEqual(ChatRegistry.shared.existingChat(for: project)?.pendingAnnounceNote?.message,
                       "route once")

        await AnnounceWatch.tick()
        XCTAssertEqual(events, ["drafted:\(project)"], "the removed stage must not route twice")
    }

    func testValidReceiptSuppressesLeftoverStage() async throws {
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("announce-replay-\(UUID().uuidString)", isDirectory: true)
        let stageDirectory = root.appendingPathComponent("announce", isDirectory: true)
        let receiptDirectory = root.appendingPathComponent("receipts", isDirectory: true)
        try FileManager.default.createDirectory(at: stageDirectory, withIntermediateDirectories: true)
        AnnounceWatch.dirOverride = stageDirectory
        AnnounceReceiptStore.dirOverride = receiptDirectory
        var events: [String] = []
        AnnounceWatch.sink = { events.append($0) }
        defer {
            AnnounceWatch.sink = nil
            AnnounceWatch.dirOverride = nil
            AnnounceReceiptStore.dirOverride = nil
            try? FileManager.default.removeItem(at: root)
        }

        let project = "announce-replay-\(UUID().uuidString.prefix(8))"
        let source = AnnounceRecord(id: "already-routed", project: project,
                                    message: "must not repeat", draft: true, created_at: nil)
        let resolution = AnnounceWatch.Resolution(
            outcome: .drafted, matchingLanes: 0, reason: .pendingNoteSaved)
        try AnnounceReceiptStore.write(
            AnnounceReceiptStore.receipt(for: source, resolution: resolution))
        let stage = stageDirectory.appendingPathComponent("already-routed.json")
        try JSONEncoder().encode(source).write(to: stage)

        await AnnounceWatch.tick()
        XCTAssertTrue(events.isEmpty, "a valid receipt proves the effect already ran")
        XCTAssertFalse(FileManager.default.fileExists(atPath: stage.path))
        XCTAssertNil(ChatRegistry.shared.existingChat(for: project)?.pendingAnnounceNote)
    }

    func testOversizedReceiptCannotSuppressDelivery() async throws {
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("announce-oversized-\(UUID().uuidString)", isDirectory: true)
        let stageDirectory = root.appendingPathComponent("announce", isDirectory: true)
        let receiptDirectory = root.appendingPathComponent("receipts", isDirectory: true)
        try FileManager.default.createDirectory(at: stageDirectory, withIntermediateDirectories: true)
        try FileManager.default.createDirectory(at: receiptDirectory, withIntermediateDirectories: true)
        AnnounceWatch.dirOverride = stageDirectory
        AnnounceReceiptStore.dirOverride = receiptDirectory
        var events: [String] = []
        AnnounceWatch.sink = { events.append($0) }
        defer {
            AnnounceWatch.sink = nil
            AnnounceWatch.dirOverride = nil
            AnnounceReceiptStore.dirOverride = nil
            try? FileManager.default.removeItem(at: root)
        }

        let project = "announce-oversized-\(UUID().uuidString.prefix(8))"
        let source = AnnounceRecord(id: "oversized", project: project,
                                    message: "still route", draft: true, created_at: nil)
        let stage = stageDirectory.appendingPathComponent("oversized.json")
        try JSONEncoder().encode(source).write(to: stage)
        let bogus = AnnounceReceiptStore.path(for: source.id, directory: receiptDirectory)
        try Data(repeating: 0x78, count: AnnounceReceiptStore.maxReceiptBytes + 1).write(to: bogus)

        await AnnounceWatch.tick()
        XCTAssertEqual(events, ["drafted:\(project)"])
        XCTAssertFalse(FileManager.default.fileExists(atPath: stage.path))
        XCTAssertTrue(AnnounceReceiptStore.hasValidReceipt(id: source.id, directory: receiptDirectory),
                      "routing replaces the oversized artifact with a valid receipt")
    }
}
