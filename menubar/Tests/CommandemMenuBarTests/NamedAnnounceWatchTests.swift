import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class NamedAnnounceWatchTests: XCTestCase {
    private let instant = Date(timeIntervalSince1970: 1_700_000_000)
    private let addressA = "codex@11111111-1111-4111-8111-111111111111"
    private let addressB = "codex@22222222-2222-4222-8222-222222222222"
    private let key = "Fixture\u{1}tab:alpha"

    private func note(id: String = "note-1", from: String? = nil,
                      created: Date? = nil, expires: Date? = nil) -> NamedAnnounceRecord {
        let creation = created ?? expires?.addingTimeInterval(-7 * 24 * 3600) ?? instant.addingTimeInterval(-60)
        return NamedAnnounceRecord(schema_version: 1, id: id, name: "finisher", project: "Fixture",
                            preference_key: key, message: "Continue the bounded fixture task.",
                            from: from, from_project: from == nil ? nil : "Source Fixture",
                            options: ["Ready", "Blocked"],
                            created_at: NamedAnnounceRecord.stamp(creation),
                            expires_at: NamedAnnounceRecord.stamp(expires ?? creation.addingTimeInterval(7 * 24 * 3600)),
                            outcome: .stored, resolved_at: nil, recipient_address: nil)
    }

    private func lane(_ address: String, project: String = "Fixture", preference: String? = nil) -> NamedAnnounceWatch.LiveLane {
        NamedAnnounceWatch.LiveLane(project: project, preferenceKey: preference ?? key, address: address)
    }

    private func directory() throws -> URL {
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("named-announce-test-" + UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        addTeardownBlock { try? FileManager.default.removeItem(at: root) }
        let raw = root.appendingPathComponent("announce_named", isDirectory: true)
        try FileManager.default.createDirectory(at: raw, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        guard let buffer = Darwin.realpath(raw.path, nil) else {
            throw NSError(domain: "NamedAnnounceFixture", code: Int(errno),
                          userInfo: [NSLocalizedDescriptionKey: "INSTRUMENT_INVALID: fixture realpath failed"])
        }
        defer { free(buffer) }
        let physical = String(cString: buffer)
        // Foundation resolvingSymlinksInPath can rewrite /private/var to /var.
        // Keep the physical string and verify the URL preserves it exactly.
        let path = URL(fileURLWithPath: physical, isDirectory: true)
        var rawAttributes = stat(), physicalAttributes = stat()
        guard path.path == physical,
              Darwin.lstat(raw.path, &rawAttributes) == 0,
              Darwin.lstat(physical, &physicalAttributes) == 0,
              rawAttributes.st_dev == physicalAttributes.st_dev,
              rawAttributes.st_ino == physicalAttributes.st_ino,
              rawAttributes.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR),
              physicalAttributes.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR),
              rawAttributes.st_mode & mode_t(0o7777) == mode_t(0o700),
              physicalAttributes.st_mode & mode_t(0o7777) == mode_t(0o700),
              rawAttributes.st_uid == geteuid(), physicalAttributes.st_uid == geteuid() else {
            throw NSError(domain: "NamedAnnounceFixture", code: 1,
                          userInfo: [NSLocalizedDescriptionKey: "INSTRUMENT_INVALID: physical fixture identity, mode or owner mismatch"])
        }
        return path
    }

    private func stage(_ record: NamedAnnounceRecord, in directory: URL) throws {
        let data = try JSONEncoder().encode(record)
        let file = directory.appendingPathComponent(record.id + ".json")
        XCTAssertTrue(FileManager.default.createFile(atPath: file.path, contents: data,
                                                     attributes: [.posixPermissions: 0o600]))
    }

    private func read(_ id: String = "note-1", in directory: URL) throws -> NamedAnnounceRecord {
        try JSONDecoder().decode(NamedAnnounceRecord.self,
                                 from: Data(contentsOf: directory.appendingPathComponent(id + ".json")))
    }

    private func drain(_ worker: NamedAnnounceDrain, directory: URL, clock: Date,
                       delivery: NamedAnnounceTestDelivery) async {
        await worker.drain(directory: directory, now: { clock }, select: { record in
            await delivery.select(record)
        }, dispatch: { record, lane, acknowledge in
            let succeeded = await delivery.dispatch(record, to: lane)
            await acknowledge(succeeded)
        })
    }

    func testRestartResolvesReplacementSessionByExactStableTab() {
        let record = note()
        XCTAssertEqual(NamedAnnounceWatch.recipient(record, live: [lane(addressA)], now: instant)?.address, addressA)
        XCTAssertNil(NamedAnnounceWatch.recipient(record, live: [], now: instant))
        XCTAssertEqual(NamedAnnounceWatch.recipient(record, live: [lane(addressB)], now: instant)?.address, addressB)
        XCTAssertFalse(AnnounceWatch.accepts(agent: addressB, to: addressA, from: nil),
                       "legacy exact A must never redirect to replacement B")
    }

    func testWrongProjectAndFullPreferenceKeyNeverReceive() {
        let record = note()
        XCTAssertNil(NamedAnnounceWatch.recipient(record, live: [lane(addressB, project: "Other")], now: instant))
        XCTAssertNil(NamedAnnounceWatch.recipient(record, live: [lane(addressB, preference: "Fixture")], now: instant))
        XCTAssertNil(NamedAnnounceWatch.recipient(record, live: [lane(addressB, preference: key + "-other")], now: instant))
        XCTAssertNil(NamedAnnounceWatch.recipient(record, live: [lane("codex")], now: instant))
    }

    func testAmbiguousLiveTabRemainsStoredAndSenderExclusionIsExact() {
        XCTAssertNil(NamedAnnounceWatch.recipient(note(), live: [lane(addressA), lane(addressB)], now: instant))
        XCTAssertEqual(NamedAnnounceWatch.recipient(note(from: addressA), live: [lane(addressA), lane(addressB)], now: instant)?.address,
                       addressB)
        XCTAssertNil(NamedAnnounceWatch.recipient(note(from: "codex"), live: [lane(addressA), lane(addressB)], now: instant))
    }

    func testExpiryBoundaryAndFutureTimestampRefuseDelivery() {
        XCTAssertNil(NamedAnnounceWatch.recipient(note(expires: instant), live: [lane(addressB)], now: instant))
        XCTAssertNil(NamedAnnounceWatch.recipient(note(created: instant.addingTimeInterval(1)), live: [lane(addressB)], now: instant))
        XCTAssertNotNil(NamedAnnounceWatch.recipient(note(), live: [lane(addressB)], now: instant))
    }

    func testComposedNamedNotePreservesOperatorAndReplyAndRulesPointer() {
        let text = NamedAnnounceWatch.composed(note(from: addressA))
        XCTAssertTrue(text.hasPrefix("[note from " + addressA + "]"))
        XCTAssertTrue(text.contains("--to " + addressA))
        XCTAssertTrue(text.contains("Suggested replies: Ready | Blocked"))
        XCTAssertTrue(text.contains("Lane instructions: ~/Library/Application Support/commandem/orchestration/lane-rules.md"))
    }

    func testComposedNamedNoteUsesStampedSenderName() {
        var named = note(from: addressA)
        named.from_name = "commandem-side"
        let text = NamedAnnounceWatch.composed(named)
        XCTAssertTrue(text.hasPrefix("[note from @commandem-side]"), text)
        XCTAssertTrue(text.contains("--to @commandem-side"), text)
        XCTAssertTrue(text.contains(addressA), "exact address kept for diagnostics")
        XCTAssertTrue(named.valid())
        named.from_name = "Bad Name"
        XCTAssertFalse(named.valid(), "a malformed stamped name must invalidate the record")
        XCTAssertTrue(NamedAnnounceWatch.composed(note(from: addressA)).hasPrefix("[note from " + addressA + "]"),
                      "unnamed sender keeps the exact address")
    }

    func testOfflinePendingSurvivesThenReplacementReceivesOnceAcrossFreshDrain() async throws {
        let dir = try directory()
        let record = note()
        try stage(record, in: dir)
        let delivery = NamedAnnounceTestDelivery(now: instant)
        let worker = NamedAnnounceDrain()
        let clock = instant
        await drain(worker, directory: dir, clock: clock, delivery: delivery)
        XCTAssertEqual(try read(in: dir), record, "offline note must retain its payload for the replacement")
        await delivery.setLive([lane(addressB)])
        await drain(worker, directory: dir, clock: clock, delivery: delivery)
        let terminal = try read(in: dir)
        XCTAssertEqual(terminal.outcome, .delivered)
        XCTAssertEqual(terminal.recipient_address, addressB)
        XCTAssertNil(terminal.message)
        XCTAssertNil(terminal.options)
        await drain(worker, directory: dir, clock: clock, delivery: delivery)
        await drain(NamedAnnounceDrain(), directory: dir, clock: clock, delivery: delivery)
        let sent = await delivery.sent
        XCTAssertEqual(sent, [addressB])
    }

    func testAmbiguousAndWrongTabStayStoredUntilUniqueExactBinding() async throws {
        let dir = try directory()
        let record = note()
        try stage(record, in: dir)
        let delivery = NamedAnnounceTestDelivery(now: instant)
        let worker = NamedAnnounceDrain()
        let clock = instant
        await delivery.setLive([lane(addressA), lane(addressB)])
        await drain(worker, directory: dir, clock: clock, delivery: delivery)
        XCTAssertEqual(try read(in: dir).outcome, .stored)
        await delivery.setLive([lane(addressB, preference: key + "wrong")])
        await drain(worker, directory: dir, clock: clock, delivery: delivery)
        XCTAssertEqual(try read(in: dir).outcome, .stored)
        await delivery.setLive([lane(addressB)])
        await drain(worker, directory: dir, clock: clock, delivery: delivery)
        let sent = await delivery.sent
        XCTAssertEqual(sent, [addressB])
    }

    func testExpiredFileIsContentFreeAndNeverDispatched() async throws {
        let dir = try directory()
        try stage(note(expires: instant), in: dir)
        let delivery = NamedAnnounceTestDelivery(now: instant)
        await delivery.setLive([lane(addressB)])
        let clock = instant
        await drain(NamedAnnounceDrain(), directory: dir, clock: clock, delivery: delivery)
        let record = try read(in: dir)
        XCTAssertEqual(record.outcome, .expired)
        XCTAssertNil(record.message)
        XCTAssertNil(record.options)
        XCTAssertNil(record.recipient_address)
        let sent = await delivery.sent
        XCTAssertEqual(sent, [])
    }

    // Integration discriminator: remove only the named tick line from the
    // existing AnnounceWatch.tick and this assertion must fail. A missing
    // legacy stage directory must not suppress the separate named mailbox.
    func testExistingTickDrainsExpiredNamedNoteWhenLegacyDirectoryAbsent() async throws {
        let named = try directory()
        let record = note(expires: Date().addingTimeInterval(-60))
        try stage(record, in: named)
        let previousNamed = NamedAnnounceStore.dirOverride
        let previousLegacy = AnnounceWatch.dirOverride
        NamedAnnounceStore.dirOverride = named
        AnnounceWatch.dirOverride = named.appendingPathComponent("legacy-does-not-exist")
        defer {
            NamedAnnounceStore.dirOverride = previousNamed
            AnnounceWatch.dirOverride = previousLegacy
        }
        await AnnounceWatch.tick()
        XCTAssertEqual(try read(in: named).outcome, .expired,
                       "NAMED_MAILBOX_IGNORED_WHEN_LEGACY_STORE_ABSENT")
    }

    func testTerminalPersistenceFailureDoesNotReplayInSameProcess() async throws {
        let dir = try directory()
        try stage(note(), in: dir)
        // Claim persistence must succeed before dispatch. A symlinked lock
        // therefore permits zero attempts, while retaining the stored payload.
        let sentinel = dir.appendingPathComponent("sentinel")
        try Data("untouched".utf8).write(to: sentinel)
        try FileManager.default.createSymbolicLink(atPath: dir.appendingPathComponent(".mailbox.lck").path,
                                                   withDestinationPath: sentinel.path)
        let delivery = NamedAnnounceTestDelivery(now: instant)
        await delivery.setLive([lane(addressB)])
        let clock = instant
        let worker = NamedAnnounceDrain()
        await drain(worker, directory: dir, clock: clock, delivery: delivery)
        await drain(worker, directory: dir, clock: clock, delivery: delivery)
        let sent = await delivery.sent
        XCTAssertEqual(sent, [])
        XCTAssertEqual(try read(in: dir).outcome, .stored)
        XCTAssertEqual(try String(contentsOf: sentinel, encoding: .utf8), "untouched")
    }

    func testAcknowledgedDeliverySurvivesOneBusyFinishWithoutRedispatch() async throws {
        let dir = try directory()
        try stage(note(), in: dir)
        let delivery = NamedAnnounceTestDelivery(now: instant)
        await delivery.setLive([lane(addressB)])
        let fault = OneBusyNamedFinish()
        let worker = NamedAnnounceDrain(finishLock: .init(
            flockCall: { fd, operation in fault.flock(fd, operation) },
            close: { Darwin.close($0) }))
        let clock = instant

        await drain(worker, directory: dir, clock: clock, delivery: delivery)
        await drain(worker, directory: dir, clock: clock, delivery: delivery)

        let sent = await delivery.sent
        XCTAssertEqual(sent, [addressB], "receipt retries must never send again")
        XCTAssertEqual(fault.attemptCount, 2, "one contention refusal then one persistence attempt")
        XCTAssertEqual(try read(in: dir).outcome, .delivered)
    }

    func testCompetingDrainsClaimOnlyOneAttempt() async throws {
        let dir = try directory()
        try stage(note(), in: dir)
        let delivery = NamedAnnounceTestDelivery(now: instant)
        await delivery.setLive([lane(addressB)])
        let barrier = NamedAnnounceSelectionBarrier()
        let clock = instant
        let select: @Sendable (NamedAnnounceRecord) async -> NamedAnnounceWatch.LiveLane? = { record in
            await barrier.meet()
            return await delivery.select(record)
        }
        let dispatch: @Sendable (NamedAnnounceRecord, NamedAnnounceWatch.LiveLane,
                                @escaping @Sendable (Bool) async -> Void) async -> Void = { record, lane, acknowledge in
            let succeeded = await delivery.dispatch(record, to: lane)
            await acknowledge(succeeded)
        }
        async let first: Void = NamedAnnounceDrain().drain(
            directory: dir, now: { clock }, select: select, dispatch: dispatch)
        async let second: Void = NamedAnnounceDrain().drain(
            directory: dir, now: { clock }, select: select, dispatch: dispatch)
        _ = await (first, second)
        let sent = await delivery.sent
        XCTAssertEqual(sent, [addressB], "both actors observed pending; only one atomic claim may dispatch")
        XCTAssertEqual(try read(in: dir).outcome, .delivered)
    }

    func testInterruptedClaimIsContentFreeAndFreshDrainNeverReplaysIt() async throws {
        let dir = try directory()
        let original = note()
        try stage(original, in: dir)
        let claimed = try NamedAnnounceStore.claim(original, recipient: addressB,
                                                   now: instant, directory: dir)
        XCTAssertEqual(claimed.outcome, .uncertain)
        XCTAssertEqual(claimed.recipient_address, addressB, "intended target is not a delivery acknowledgment")
        XCTAssertNil(claimed.message)
        XCTAssertNil(claimed.options)
        XCTAssertTrue(claimed.valid())
        var invalid = claimed
        invalid.recipient_address = nil
        XCTAssertFalse(invalid.valid(), "uncertain wire requires the exact attempted target")
        invalid = claimed
        invalid.message = original.message
        XCTAssertFalse(invalid.valid(), "uncertain terminals cannot retain payload")

        let delivery = NamedAnnounceTestDelivery(now: instant)
        await delivery.setLive([lane(addressB)])
        await drain(NamedAnnounceDrain(), directory: dir, clock: instant, delivery: delivery)
        let sent = await delivery.sent
        XCTAssertEqual(sent, [])
        XCTAssertEqual(try read(in: dir), claimed, "interruption before dispatch never becomes an automatic retry")
    }

    func testFailedPipeAcknowledgmentStaysUncertainAcrossFreshDrain() async throws {
        let dir = try directory()
        try stage(note(), in: dir)
        let delivery = NamedAnnounceTestDelivery(now: instant)
        await delivery.setLive([lane(addressB)])
        let clock = instant
        await NamedAnnounceDrain().drain(directory: dir, now: { clock }, select: { record in
            await delivery.select(record)
        }, dispatch: { record, lane, acknowledge in
            _ = await delivery.dispatch(record, to: lane)
            await acknowledge(false)
        })
        let claimed = try read(in: dir)
        XCTAssertEqual(claimed.outcome, .uncertain)
        XCTAssertNil(claimed.message)
        await drain(NamedAnnounceDrain(), directory: dir, clock: instant, delivery: delivery)
        let sent = await delivery.sent
        XCTAssertEqual(sent, [addressB], "a failed or partial write must not be replayed")
        XCTAssertEqual(try read(in: dir), claimed)
    }

    func testOnlyPositivePipeAcknowledgmentCompletesClaimedRecord() async throws {
        let dir = try directory()
        try stage(note(), in: dir)
        let delivery = NamedAnnounceTestDelivery(now: instant)
        await delivery.setLive([lane(addressB)])
        let pending = NamedAnnounceTestAcknowledgment()
        let clock = instant
        await NamedAnnounceDrain().drain(directory: dir, now: { clock }, select: { record in
            await delivery.select(record)
        }, dispatch: { record, lane, acknowledge in
            _ = await delivery.dispatch(record, to: lane)
            await pending.capture(acknowledge)
        })
        XCTAssertEqual(try read(in: dir).outcome, .uncertain, "scheduling a write is not successful delivery")
        await pending.reply(true)
        let delivered = try read(in: dir)
        XCTAssertEqual(delivered.outcome, .delivered)
        XCTAssertEqual(delivered.recipient_address, addressB)
        XCTAssertNil(delivered.message)
        await drain(NamedAnnounceDrain(), directory: dir, clock: instant, delivery: delivery)
        let sent = await delivery.sent
        XCTAssertEqual(sent, [addressB])
    }

    func testScheduledNoncompletionDoesNotBlockOtherRecords() async throws {
        let dir = try directory()
        try stage(note(id: "a-blocked"), in: dir)
        try stage(note(id: "b-acknowledged"), in: dir)
        let delivery = NamedAnnounceTestDelivery(now: instant)
        await delivery.setLive([lane(addressB)])
        let pending = NamedAnnounceTestAcknowledgment()
        let clock = instant
        await NamedAnnounceDrain().drain(directory: dir, now: { clock }, select: { record in
            await delivery.select(record)
        }, dispatch: { record, lane, acknowledge in
            let succeeded = await delivery.dispatch(record, to: lane)
            if record.id == "a-blocked" {
                await pending.capture(acknowledge)
            } else {
                await acknowledge(succeeded)
            }
        })
        XCTAssertEqual(try read("a-blocked", in: dir).outcome, .uncertain)
        XCTAssertEqual(try read("b-acknowledged", in: dir).outcome, .delivered)
        let sent = await delivery.sent
        XCTAssertEqual(sent, [addressB, addressB], "one missing callback cannot stall the rest of a drain")
        await pending.reply(false)
        XCTAssertEqual(try read("a-blocked", in: dir).outcome, .uncertain)
    }

    func testFilePipelineRejectsSymlinkOversizeFilenameMismatchAndPublicModes() throws {
        let dir = try directory()
        let record = note()
        try stage(record, in: dir)
        let target = dir.appendingPathComponent("note-1.json")
        let original = try Data(contentsOf: target)
        try FileManager.default.moveItem(at: target, to: dir.appendingPathComponent("wrong-id.json"))
        XCTAssertEqual(try NamedAnnounceStore.pending(directory: dir), [])
        try FileManager.default.removeItem(at: dir.appendingPathComponent("wrong-id.json"))
        let outside = try directory().appendingPathComponent("source.json")
        try original.write(to: outside)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: outside.path)
        try FileManager.default.createSymbolicLink(atPath: target.path, withDestinationPath: outside.path)
        XCTAssertEqual(try NamedAnnounceStore.pending(directory: dir), [])
        try FileManager.default.removeItem(at: target)
        XCTAssertTrue(FileManager.default.createFile(atPath: target.path,
                                                     contents: Data(repeating: 65, count: NamedAnnounceStore.maxBytes + 1),
                                                     attributes: [.posixPermissions: 0o600]))
        XCTAssertEqual(try NamedAnnounceStore.pending(directory: dir), [])
        try original.write(to: target)
        try FileManager.default.setAttributes([.posixPermissions: 0o644], ofItemAtPath: target.path)
        XCTAssertEqual(try NamedAnnounceStore.pending(directory: dir), [])
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: target.path)
        XCTAssertEqual(try NamedAnnounceStore.pending(directory: dir), [record])
    }

    func testSymlinkedDirectoryAndPublicDirectoryAreRefused() throws {
        let root = try directory()
        let actual = try directory()
        let alias = root.appendingPathComponent("alias", isDirectory: true)
        try FileManager.default.createSymbolicLink(atPath: alias.path, withDestinationPath: actual.path)
        XCTAssertThrowsError(try NamedAnnounceStore.pending(directory: alias))
        try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: actual.path)
        XCTAssertThrowsError(try NamedAnnounceStore.pending(directory: actual))
    }

    func testTerminalWriteUsesPrivateModeAndClearsContent() throws {
        let dir = try directory()
        do {
            let record = note()
            try stage(record, in: dir)
            // Go's generic lock writer may leave an empty owned 0644 lock in
            // the private 0700 store. It is compatible; payloads still need0600.
            XCTAssertTrue(FileManager.default.createFile(atPath: dir.appendingPathComponent(".mailbox.lck").path,
                                                         contents: Data(), attributes: [.posixPermissions: 0o644]))
            XCTAssertThrowsError(try NamedAnnounceStore.finish(record, outcome: .delivered,
                                                              recipient: addressB, now: instant, directory: dir))
            let claimed = try NamedAnnounceStore.claim(record, recipient: addressB, now: instant, directory: dir)
            try NamedAnnounceStore.finish(claimed, outcome: .delivered, recipient: addressB, now: instant, directory: dir)
            let attrs = try FileManager.default.attributesOfItem(atPath: dir.appendingPathComponent("note-1.json").path)
            XCTAssertEqual((attrs[.posixPermissions] as? NSNumber)?.intValue, 0o600)
            let data = try Data(contentsOf: dir.appendingPathComponent("note-1.json"))
            let json = try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [String: Any])
            XCTAssertNil(json["message"])
            XCTAssertNil(json["options"])
            XCTAssertEqual(try read(in: dir).recipient_address, addressB)
        } catch {
            // Failure-only observations of this fixture's exact ancestor walk.
            // Keep the original action/assertions and rethrow its original error.
            let flags = O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC
            var descriptor = Darwin.open("/", flags)
            let rootErrno = descriptor < 0 ? errno : 0
            defer { if descriptor >= 0 { Darwin.close(descriptor) } }
            var prefix = ""
            var facts: [[String: Any]] = []
            for component in dir.path.split(separator: "/").prefix(64) {
                prefix += "/" + component
                var attributes = stat()
                let status = Darwin.lstat(prefix, &attributes)
                let statusErrno = status < 0 ? errno : 0
                var fact: [String: Any] = ["path": prefix, "component": String(component),
                                           "lstat_rc": status, "lstat_errno": statusErrno]
                if status == 0 {
                    fact["mode_octal"] = String(attributes.st_mode, radix: 8)
                    fact["uid"] = attributes.st_uid
                    fact["gid"] = attributes.st_gid
                    fact["device"] = attributes.st_dev
                    fact["inode"] = attributes.st_ino
                    fact["links"] = attributes.st_nlink
                    fact["symlink"] = attributes.st_mode & mode_t(S_IFMT) == mode_t(S_IFLNK)
                }
                if descriptor >= 0 {
                    let next = openat(descriptor, String(component), flags)
                    let openErrno = next < 0 ? errno : 0
                    fact["openat_rc"] = next >= 0 ? 0 : -1
                    fact["openat_errno"] = openErrno
                    Darwin.close(descriptor)
                    descriptor = next
                } else {
                    fact["openat_not_attempted"] = "prior component refused"
                }
                facts.append(fact)
            }
            let observation: [String: Any] = [
                "event": "NAMED_DIRECTORY_FAILURE_DIAGNOSTIC",
                "original_error": String(describing: error),
                "fixture_url": dir.absoluteString, "fixture_path": dir.path,
                "resolved_fixture_path": dir.resolvingSymlinksInPath().path,
                "temporary_path": FileManager.default.temporaryDirectory.path,
                "tmpdir_environment": ProcessInfo.processInfo.environment["TMPDIR"] ?? "",
                "effective_uid": geteuid(), "root_open_errno": rootErrno,
                "flags": flags, "components": facts
            ]
            if let data = try? JSONSerialization.data(withJSONObject: observation, options: [.sortedKeys]),
               var line = String(data: data, encoding: .utf8) {
                line += "\n"
                try? FileHandle.standardError.write(contentsOf: Data(line.utf8))
            }
            throw error
        }
    }

    func testChangedRecordRefusesTerminalWrite() throws {
        let dir = try directory()
        let original = note()
        try stage(original, in: dir)
        var changed = original
        changed.message = "A different stored payload."
        try stage(changed, in: dir)
        XCTAssertThrowsError(try NamedAnnounceStore.claim(original, recipient: addressB,
                                                        now: instant, directory: dir))
        XCTAssertEqual(try read(in: dir), changed)
    }

    func testSchemaTimestampAndSevenDayBoundsAreStrict() {
        var record = note()
        XCTAssertTrue(record.valid())
        record = NamedAnnounceRecord(schema_version: 2, id: record.id, name: record.name,
                                     project: record.project, preference_key: record.preference_key,
                                     message: record.message, from: nil, from_project: nil, options: nil,
                                     created_at: record.created_at, expires_at: record.expires_at,
                                     outcome: .stored, resolved_at: nil, recipient_address: nil)
        XCTAssertFalse(record.valid())
        XCTAssertFalse(note(created: instant, expires: instant.addingTimeInterval(8 * 24 * 3600)).valid())
    }

    func testPendingLimitRefusesWholeBatchWithoutDispatch() async throws {
        let dir = try directory()
        for index in 0...NamedAnnounceStore.maxPending {
            try stage(note(id: "note-\(index)"), in: dir)
        }
        XCTAssertThrowsError(try NamedAnnounceStore.pending(directory: dir, now: instant))
        let delivery = NamedAnnounceTestDelivery(now: instant)
        await delivery.setLive([lane(addressB)])
        let clock = instant
        await drain(NamedAnnounceDrain(), directory: dir, clock: clock, delivery: delivery)
        let sent = await delivery.sent
        XCTAssertEqual(sent, [])
        XCTAssertEqual(try read("note-0", in: dir).outcome, .stored)
    }

    func testDirectoryEntryLimitAndHardLinkedPayloadFailClosed() throws {
        let dir = try directory()
        let record = note()
        try stage(record, in: dir)
        try FileManager.default.linkItem(at: dir.appendingPathComponent("note-1.json"),
                                        to: dir.appendingPathComponent("hard-link"))
        XCTAssertEqual(try NamedAnnounceStore.pending(directory: dir), [])
        try FileManager.default.removeItem(at: dir.appendingPathComponent("hard-link"))
        for index in 0..<(NamedAnnounceStore.maxFiles + 2) {
            XCTAssertTrue(FileManager.default.createFile(atPath: dir.appendingPathComponent("bounded-\(index)").path,
                                                         contents: Data(), attributes: [.posixPermissions: 0o600]))
        }
        XCTAssertThrowsError(try NamedAnnounceStore.pending(directory: dir))
    }

    func testDispatchBoundaryCanRefuseChangedLivenessOrExpiredClock() async throws {
        let dir = try directory()
        try stage(note(), in: dir)
        let delivery = NamedAnnounceTestDelivery(now: instant)
        let worker = NamedAnnounceDrain()
        let clock = instant
        let live = lane(addressB)
        await delivery.setLive([live])
        await worker.drain(directory: dir, now: { clock }, select: { record in
            await delivery.setLive([])
            return await delivery.select(record)
        }, dispatch: { record, lane, acknowledge in
            let succeeded = await delivery.dispatch(record, to: lane)
            await acknowledge(succeeded)
        })
        XCTAssertEqual(try read(in: dir).outcome, .stored)
        let expiredClock = instant.addingTimeInterval(7 * 24 * 3600)
        await worker.drain(directory: dir, now: { clock }, select: { record in
            await delivery.setLive([live])
            await delivery.setNow(expiredClock)
            return await delivery.select(record)
        }, dispatch: { record, lane, acknowledge in
            let succeeded = await delivery.dispatch(record, to: lane)
            await acknowledge(succeeded)
        })
        XCTAssertEqual(try read(in: dir).outcome, .stored)
        let sent = await delivery.sent
        XCTAssertEqual(sent, [])
    }

    func testGoNanosecondIdentityStringsSurviveMillisecondTerminalQuantization() throws {
        let dir = try directory()
        let record = NamedAnnounceRecord(
            schema_version: 1, id: "nano-note", name: "finisher", project: "Fixture",
            preference_key: key, message: "A bounded note.", from: nil, from_project: nil, options: nil,
            created_at: "2023-11-14T22:13:20.123456789Z", expires_at: "2023-11-21T22:13:20.123456789Z",
            outcome: .stored, resolved_at: nil, recipient_address: nil)
        XCTAssertTrue(record.valid())
        try stage(record, in: dir)
        let claimTime = try XCTUnwrap(record.createdDate)
        let claimed = try NamedAnnounceStore.claim(record, recipient: addressB, now: claimTime, directory: dir)
        try NamedAnnounceStore.finish(claimed, outcome: .delivered, recipient: addressB,
                                     now: claimTime, directory: dir)
        let terminal = try read("nano-note", in: dir)
        XCTAssertEqual(terminal.created_at, record.created_at)
        XCTAssertEqual(terminal.expires_at, record.expires_at)
        let resolved = try XCTUnwrap(terminal.resolved_at)
        XCTAssertGreaterThan(resolved, record.created_at,
                             "quantized terminal observation cannot precede the Go nanosecond identity")
    }

    func testDeliveredTerminalObservationMayFollowExpiryAndExpiredCannotPrecedeIt() throws {
        let dir = try directory()
        let record = note()
        try stage(record, in: dir)
        let expiry = try XCTUnwrap(record.expiryDate)
        // Dispatch acceptance is checked before expiry. A delayed terminal
        // persistence observation is not the time that send was accepted.
        let claimed = try NamedAnnounceStore.claim(record, recipient: addressB, now: instant, directory: dir)
        try NamedAnnounceStore.finish(claimed, outcome: .delivered, recipient: addressB,
                                     now: expiry.addingTimeInterval(1), directory: dir)
        XCTAssertTrue(try read(in: dir).valid())
        var malformed = try read(in: dir)
        malformed.outcome = .expired
        malformed.recipient_address = nil
        malformed.resolved_at = NamedAnnounceRecord.stamp(instant)
        XCTAssertFalse(malformed.valid())
        malformed = try read(in: dir)
        malformed.message = "A terminal receipt must not retain this body."
        XCTAssertFalse(malformed.valid())
    }

    func testTickPrunesFullTerminalHistoryWithoutStoredNotesAndCapacityRecovers() async throws {
        let dir = try directory()
        for index in 0..<NamedAnnounceStore.maxFiles {
            var terminal = note(id: "terminal-\(index)")
            terminal.outcome = .delivered
            terminal.message = nil
            terminal.options = nil
            terminal.recipient_address = addressB
            terminal.resolved_at = NamedAnnounceRecord.stamp(instant.addingTimeInterval(Double(index)))
            XCTAssertTrue(terminal.valid())
            try stage(terminal, in: dir)
        }
        let delivery = NamedAnnounceTestDelivery(now: instant)
        let clock = instant
        await drain(NamedAnnounceDrain(), directory: dir, clock: clock, delivery: delivery)
        let names = try FileManager.default.contentsOfDirectory(atPath: dir.path).filter { $0.hasSuffix(".json") }
        XCTAssertEqual(names.count, NamedAnnounceStore.maxHistory)
        XCTAssertFalse(names.contains("terminal-0.json"), "oldest content-free history is pruned")
        XCTAssertTrue(names.contains("terminal-1023.json"), "newest history remains available")
        XCTAssertLessThan(names.count, NamedAnnounceStore.maxFiles, "a full terminal store can accept a new CLI stage")
        let sent = await delivery.sent
        XCTAssertEqual(sent, [], "history maintenance does not dispatch a turn")
    }

    func testHistoryPruneKeepsPendingBodiesIncludingExpiredAndRefusesSymlinkVictims() throws {
        let dir = try directory()
        let active = note(id: "active-note")
        let expired = note(id: "expired-stored", expires: instant.addingTimeInterval(-1))
        try stage(active, in: dir)
        try stage(expired, in: dir)
        for index in 0..<(NamedAnnounceStore.maxHistory + 1) {
            var terminal = note(id: "history-\(index)")
            terminal.outcome = .delivered
            terminal.message = nil
            terminal.options = nil
            terminal.recipient_address = addressB
            terminal.resolved_at = NamedAnnounceRecord.stamp(instant.addingTimeInterval(Double(index)))
            try stage(terminal, in: dir)
        }
        let outside = try directory().appendingPathComponent("outside.json")
        let bytes = Data("never-delete-external-content".utf8)
        try bytes.write(to: outside)
        try FileManager.default.createSymbolicLink(atPath: dir.appendingPathComponent("symlink-note.json").path,
                                                   withDestinationPath: outside.path)
        try NamedAnnounceStore.pruneHistory(directory: dir)
        XCTAssertEqual(try read("active-note", in: dir), active)
        XCTAssertEqual(try read("expired-stored", in: dir), expired,
                       "expired stored payload must become a content-free expiry terminal through drain, not deletion")
        XCTAssertEqual(try Data(contentsOf: outside), bytes)
        XCTAssertTrue(FileManager.default.fileExists(atPath: dir.appendingPathComponent("symlink-note.json").path))
        let remaining = try FileManager.default.contentsOfDirectory(atPath: dir.path).filter { $0.hasPrefix("history-") }
        XCTAssertEqual(remaining.count, NamedAnnounceStore.maxHistory)
    }
}

// This fake is the dispatch boundary, not a provider or live-chat claim.
private actor NamedAnnounceTestDelivery {
    private var now: Date
    private var live: [NamedAnnounceWatch.LiveLane] = []
    private(set) var sent: [String] = []

    init(now: Date) { self.now = now }
    func setNow(_ value: Date) { now = value }
    func setLive(_ value: [NamedAnnounceWatch.LiveLane]) { live = value }
    func select(_ record: NamedAnnounceRecord) -> NamedAnnounceWatch.LiveLane? {
        NamedAnnounceWatch.recipient(record, live: live, now: now)
    }
    func dispatch(_ record: NamedAnnounceRecord, to lane: NamedAnnounceWatch.LiveLane) -> Bool {
        guard select(record) == lane else { return false }
        sent.append(lane.address)
        return true
    }
}

private actor NamedAnnounceTestAcknowledgment {
    private var acknowledge: (@Sendable (Bool) async -> Void)?
    func capture(_ value: @escaping @Sendable (Bool) async -> Void) { acknowledge = value }
    func reply(_ succeeded: Bool) async {
        let callback = acknowledge
        acknowledge = nil
        await callback?(succeeded)
    }
}

private actor NamedAnnounceSelectionBarrier {
    private var waiting: [CheckedContinuation<Void, Never>] = []
    func meet() async {
        await withCheckedContinuation { continuation in
            waiting.append(continuation)
            if waiting.count == 2 {
                let pair = waiting
                waiting.removeAll()
                for waiter in pair { waiter.resume() }
            }
        }
    }
}

private final class OneBusyNamedFinish: @unchecked Sendable {
    private let lock = NSLock()
    private var attempts = 0

    var attemptCount: Int {
        lock.lock()
        defer { lock.unlock() }
        return attempts
    }

    func flock(_ fd: Int32, _ operation: Int32) -> Int32 {
        if operation == LOCK_EX | LOCK_NB {
            lock.lock()
            attempts += 1
            let refuse = attempts == 1
            lock.unlock()
            if refuse {
                errno = EWOULDBLOCK
                return -1
            }
        }
        return NamedAnnounceStore.LockSystemCalls.system.flockCall(fd, operation)
    }
}
