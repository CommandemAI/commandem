import XCTest
import Darwin
@testable import CommandemMenuBar

@MainActor
final class ChatReconnectCheckpointStoreTests: XCTestCase {
    typealias Checkpoint = ChatReconnectCheckpoint
    typealias Store = ChatReconnectCheckpointStore
    private let scope = String(repeating: "a", count: 64)
    private let epoch = "synthetic-checkpoint-writer-epoch"

    struct Fixture: Sendable {
        let root: URL
        let state: URL
        let moved: URL
        init(temporaryRoot: String? = nil) throws {
            // Foundation may return /var even after resolvingSymlinksInPath.
            // Inject the owned TMP and canonicalize it with actual POSIX realpath.
            let temporary = temporaryRoot ?? ProcessInfo.processInfo.environment["TMPDIR"]
                ?? FileManager.default.temporaryDirectory.path
            guard let canonical = realpath(temporary, nil) else {
                throw Store.Refusal.system(.openDirectory, errno)
            }
            defer { free(canonical) }
            root = URL(fileURLWithPath: String(cString: canonical), isDirectory: true)
                .appendingPathComponent("checkpoint-writer-\(UUID().uuidString)", isDirectory: true)
            state = root.appendingPathComponent("state", isDirectory: true)
            moved = root.appendingPathComponent("moved", isDirectory: true)
            try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                attributes: [.posixPermissions: 0o700])
            try FileManager.default.createDirectory(at: state, withIntermediateDirectories: false,
                attributes: [.posixPermissions: 0o700])
            print("checkpoint_writer_owned_fixture path=\(state.path)")
            guard let stateCanonical = realpath(state.path, nil) else { throw ProcessFixtureError.setup }
            defer { free(stateCanonical) }
            print("checkpoint_writer_url_guard fileURL=\(state.isFileURL) absolute=\(state.path.hasPrefix("/")) bytes=\(state.path.utf8.count) pathMax=\(PATH_MAX) posixCanonical=\(state.path == String(cString: stateCanonical)) foundationEquality=\(state.path == state.standardizedFileURL.path) foundationPath=\(state.standardizedFileURL.path)")
        }
        var file: URL { state.appendingPathComponent(Store.fileName) }
        func cleanup() {
            do { try FileManager.default.removeItem(at: root) }
            catch { XCTFail("owned writer fixture cleanup failed: \(error)") }
        }
    }
    final class Trace: @unchecked Sendable {
        private let lock = NSLock()
        private var events: [Store.Observation] = []
        private var syncAttempts = 0
        private var rebindIdentities: [Store.Identity] = []
        func record(_ event: Store.Observation) {
            lock.lock(); defer { lock.unlock() }; events.append(event)
        }
        func attemptedSync() {
            lock.lock(); defer { lock.unlock() }; syncAttempts += 1
        }
        func rebound(_ old: Store.Identity, _ new: Store.Identity) {
            lock.lock(); defer { lock.unlock() }; rebindIdentities = [old, new]
        }
        func observed() -> (events: [Store.Observation], syncAttempts: Int, identities: [Store.Identity]) {
            lock.lock(); defer { lock.unlock() }
            return (events, syncAttempts, rebindIdentities)
        }
    }
    actor Acknowledgements {
        private var values: [UInt64] = []
        func receive(_ offset: UInt64) { values.append(offset) }
        func observed() -> [UInt64] { values }
    }

    private func makeStore(_ fixture: Fixture, sync: @escaping Store.DirectorySync = Store.checkedDirectorySync,
                           observer: Store.Observer? = nil) throws -> Store {
        try Store(directoryURL: fixture.state, privacyMode: .standard, effectiveIncognito: false,
                  maximumFileBytes: 8192, maximumSnapshotBytes: 4096,
                  syncDirectory: sync, observer: observer)
    }
    private func fence(_ store: Store, _ acknowledgements: Acknowledgements,
                       restored: Data? = nil) throws -> ChatReconnectCheckpointFence {
        try ChatReconnectCheckpointFence(scope: scope, epoch: epoch,
            privacyMode: .standard, effectiveIncognito: false,
            maximumFileBytes: 8192, maximumSnapshotBytes: 4096, restored: restored,
            commit: { try store.commit($0, expectedPrevious: $1, expectedNext: $2) },
            acknowledge: { await acknowledgements.receive($0) },
            confirmDirectoryBinding: { try store.confirmDirectoryBinding() })
    }
    private nonisolated static func identity(at url: URL) throws -> Store.Identity {
        var attributes = stat()
        guard lstat(url.path, &attributes) == 0 else { throw Store.Refusal.system(.inspect, errno) }
        return Store.Identity(attributes)
    }
    private func checkpoint(_ offset: UInt64, scope: String? = nil, epoch: String? = nil) throws -> Checkpoint {
        try Checkpoint.make(scope: scope ?? self.scope, epoch: epoch ?? self.epoch, offset: offset,
            snapshot: Data("synthetic-reducer-and-outbox-\(offset)".utf8), maximumSnapshotBytes: 4096)
    }
    private nonisolated static func writePrivate(_ bytes: Data, to url: URL) throws {
        try bytes.write(to: url)
        guard chmod(url.path, mode_t(0o600)) == 0 else { throw Store.Refusal.system(.inspect, errno) }
    }

    private enum ProcessFixtureError: Error { case setup, missingRelease, identity, timeout }
    private struct ChildReceipt: Codable, Sendable {
        let pid: Int32
        let birth: String
        let stage: String
        let device: UInt64
        let inode: UInt64
    }
    private final class ChildOutput: @unchecked Sendable {
        private let lock = NSLock()
        private var bytes = Data()
        private var transcript = Data()
        private var errors = Data()
        private var receipt: ChildReceipt?
        private var acknowledgements: [UInt64] = []
        func append(_ data: Data) -> Bool {
            lock.lock(); defer { lock.unlock() }
            if transcript.count < 256 * 1024 { transcript.append(data.prefix(256 * 1024 - transcript.count)) }
            bytes.append(data)
            var becameReady = false
            while let newline = bytes.firstIndex(of: 10) {
                let line = String(decoding: bytes[..<newline], as: UTF8.self)
                bytes.removeSubrange(...newline)
                let prefix = "checkpoint_writer_child_ready "
                if line.hasPrefix(prefix), receipt == nil,
                   let value = try? JSONDecoder().decode(ChildReceipt.self, from: Data(line.dropFirst(prefix.count).utf8)) {
                    receipt = value; becameReady = true
                }
                let ack = "checkpoint_writer_child_ack "
                if line.hasPrefix(ack), let value = UInt64(line.dropFirst(ack.count)) { acknowledgements.append(value) }
            }
            return becameReady
        }
        func observed() -> (receipt: ChildReceipt?, acknowledgements: [UInt64]) {
            lock.lock(); defer { lock.unlock() }; return (receipt, acknowledgements)
        }
        func appendError(_ data: Data) {
            lock.lock(); defer { lock.unlock() }
            if errors.count < 256 * 1024 { errors.append(data.prefix(256 * 1024 - errors.count)) }
        }
        func diagnostics() -> String {
            lock.lock(); defer { lock.unlock() }
            return String(decoding: transcript + errors, as: UTF8.self)
        }
    }
    private nonisolated static func birth(_ pid: Int32) throws -> String? {
        var info = kinfo_proc()
        var length = MemoryLayout<kinfo_proc>.size
        var mib: [Int32] = [CTL_KERN, KERN_PROC, KERN_PROC_PID, pid]
        let status = mib.withUnsafeMutableBufferPointer {
            sysctl($0.baseAddress, UInt32($0.count), &info, &length, nil, 0)
        }
        if status != 0 {
            if errno == ESRCH { return nil }
            throw ProcessFixtureError.identity
        }
        if length == 0 { return nil }
        guard length == MemoryLayout<kinfo_proc>.size else { throw ProcessFixtureError.identity }
        let start = info.kp_proc.p_un.__p_starttime
        return "\(start.tv_sec).\(start.tv_usec)"
    }
    private nonisolated static func childBarrier(stage: String, descriptor: Int32) throws {
        var attributes = stat()
        guard fstat(descriptor, &attributes) == 0,
              let birth = try Self.birth(getpid()) else { throw ProcessFixtureError.identity }
        let identity = Store.Identity(attributes)
        let value = ChildReceipt(pid: getpid(), birth: birth, stage: stage,
                                 device: identity.device, inode: identity.inode)
        var line = Data("checkpoint_writer_child_ready ".utf8)
        line.append(try JSONEncoder().encode(value)); line.append(10)
        try FileHandle.standardOutput.write(contentsOf: line)
        guard try FileHandle.standardInput.read(upToCount: 1) == Data("R".utf8) else {
            throw ProcessFixtureError.missingRelease
        }
    }

    /// The only executable fixture is this already-built XCTest bundle. An
    /// ordinary parent-suite visit is an explicit helper skip.
    func testOwnedProcessFixture() async throws {
        let environment = ProcessInfo.processInfo.environment
        guard let role = environment["COMMANDEM_CHECKPOINT_TEST_ROLE"] else {
            throw XCTSkip("owned-child helper; exercised by lock/crash controls")
        }
        guard let root = environment["COMMANDEM_CHECKPOINT_TEST_ROOT"],
              ["lock", "fileSynced", "renamed", "beforeACK"].contains(role) else {
            throw ProcessFixtureError.setup
        }
        let url = URL(fileURLWithPath: root, isDirectory: true)
        if role == "lock" {
            let descriptor = open(url.appendingPathComponent(Store.lockName).path,
                O_RDWR | O_CREAT | O_CLOEXEC | O_NOFOLLOW, mode_t(0o600))
            guard descriptor >= 0 else { throw ProcessFixtureError.setup }
            var failure: (any Error)?
            do {
                guard flock(descriptor, LOCK_EX | LOCK_NB) == 0 else { throw ProcessFixtureError.setup }
                try Self.childBarrier(stage: role, descriptor: descriptor)
                guard flock(descriptor, LOCK_UN) == 0 else { throw ProcessFixtureError.setup }
            } catch { failure = error }
            guard close(descriptor) == 0 else { throw ProcessFixtureError.setup }
            if let failure { throw failure }
        } else {
            let store = try Store(directoryURL: url, privacyMode: .standard, effectiveIncognito: false,
                maximumFileBytes: 8192, maximumSnapshotBytes: 4096, observer: { event in
                    guard event.stage.rawValue == role else { return }
                    let descriptor = open(url.path, O_RDONLY | O_DIRECTORY | O_CLOEXEC | O_NOFOLLOW)
                    guard descriptor >= 0 else { throw ProcessFixtureError.setup }
                    var failure: (any Error)?
                    do { try Self.childBarrier(stage: role, descriptor: descriptor) }
                    catch { failure = error }
                    guard close(descriptor) == 0 else { throw ProcessFixtureError.setup }
                    if let failure { throw failure }
                })
            let initial = try XCTUnwrap(store.load(scope: scope, epoch: epoch))
            let subject = try ChatReconnectCheckpointFence(scope: scope, epoch: epoch,
                privacyMode: .standard, effectiveIncognito: false,
                maximumFileBytes: 8192, maximumSnapshotBytes: 4096,
                restored: initial.encoded(maximumFileBytes: 8192),
                commit: { try store.commit($0, expectedPrevious: $1, expectedNext: $2) },
                acknowledge: { offset in
                    try FileHandle.standardOutput.write(contentsOf: Data("checkpoint_writer_child_ack \(offset)\n".utf8))
                }, confirmDirectoryBinding: {
                    try store.confirmDirectoryBinding()
                    if role == "beforeACK" {
                        let descriptor = open(url.path, O_RDONLY | O_DIRECTORY | O_CLOEXEC | O_NOFOLLOW)
                        guard descriptor >= 0 else { throw ProcessFixtureError.setup }
                        var failure: (any Error)?
                        do { try Self.childBarrier(stage: role, descriptor: descriptor) }
                        catch { failure = error }
                        guard close(descriptor) == 0 else { throw ProcessFixtureError.setup }
                        if let failure { throw failure }
                    }
                })
            try await subject.checkpoint(sequences: [2], snapshot: Data("child-complete-state-and-outbox".utf8))
        }
    }

    private func ownedChild(_ fixture: Fixture, role: String, killAtBarrier: Bool,
                            whileHeld: (ChildReceipt) throws -> Void) async throws -> [UInt64] {
        // Locate the matching XCTest executable from the loaded XCTest framework,
        // avoiding an interpreter dependency or a wrapper process to signal.
        let framework = Bundle(for: XCTestCase.self).bundleURL.path
        guard let marker = framework.range(of: "/Contents/Developer/") else { throw ProcessFixtureError.setup }
        let developer = String(framework[..<marker.lowerBound]) + "/Contents/Developer"
        let process = Process()
        process.executableURL = URL(fileURLWithPath: developer + "/usr/bin/xctest")
        process.arguments = ["-XCTest", String(reflecting: Self.self) + "/testOwnedProcessFixture",
                             Bundle(for: Self.self).bundleURL.path]
        let home = fixture.root.appendingPathComponent("child-home", isDirectory: true)
        let temporary = fixture.root.appendingPathComponent("child-tmp", isDirectory: true)
        for directory in [home, temporary] {
            try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false,
                attributes: [.posixPermissions: 0o700])
        }
        process.environment = ["PATH": "/usr/bin:/bin:/usr/sbin:/sbin", "HOME": home.path,
            "CFFIXED_USER_HOME": home.path, "TMPDIR": temporary.path + "/", "DEVELOPER_DIR": developer,
            "COMMANDEM_CHECKPOINT_TEST_ROLE": role, "COMMANDEM_CHECKPOINT_TEST_ROOT": fixture.state.path]
        let input = Pipe(), output = Pipe(), errors = Pipe()
        process.standardInput = input; process.standardOutput = output; process.standardError = errors
        let ready = expectation(description: "actual owned child barrier \(role)")
        let finished = expectation(description: "owned child joined \(role)")
        let drained = expectation(description: "owned child stdout drained \(role)")
        let errorDrained = expectation(description: "owned child stderr drained \(role)")
        let observed = ChildOutput()
        output.fileHandleForReading.readabilityHandler = { handle in
            let data = handle.availableData
            if data.isEmpty { handle.readabilityHandler = nil; drained.fulfill() }
            else if observed.append(data) { ready.fulfill() }
        }
        errors.fileHandleForReading.readabilityHandler = { handle in
            let data = handle.availableData
            if data.isEmpty { handle.readabilityHandler = nil; errorDrained.fulfill() }
            else { observed.appendError(data) }
        }
        process.terminationHandler = { _ in finished.fulfill() }
        do { try process.run() }
        catch let launchFailure {
            output.fileHandleForReading.readabilityHandler = nil
            errors.fileHandleForReading.readabilityHandler = nil
            var failure: any Error = launchFailure
            for handle in [input.fileHandleForWriting, input.fileHandleForReading,
                           output.fileHandleForReading, output.fileHandleForWriting,
                           errors.fileHandleForReading, errors.fileHandleForWriting] {
                do { try handle.close() }
                catch { failure = Store.CompoundFailure(primary: failure, cleanup: error) }
            }
            throw failure
        }
        let pid = process.processIdentifier
        var initialBirth: String?
        var lookupFailure: (any Error)?
        do { initialBirth = try Self.birth(pid) }
        catch { lookupFailure = error }
        await fulfillment(of: [ready], timeout: 5)
        var outcome: (any Error)?
        var expectedKill = false
        do {
            if let lookupFailure { throw lookupFailure }
            let receipt = try XCTUnwrap(observed.observed().receipt)
            guard receipt.pid == pid, initialBirth == receipt.birth,
                  try Self.birth(pid) == receipt.birth else { throw ProcessFixtureError.identity }
            XCTAssertEqual(receipt.stage, role)
            try whileHeld(receipt)
            if killAtBarrier {
                // Only this exact ready child birth, never names or stale PIDs.
                guard try Self.birth(pid) == receipt.birth else { throw ProcessFixtureError.identity }
                guard Darwin.kill(pid, SIGKILL) == 0 else { throw ProcessFixtureError.setup }
                expectedKill = true
            } else { try input.fileHandleForWriting.write(contentsOf: Data("R".utf8)) }
        } catch { outcome = error }
        do { try input.fileHandleForWriting.close() }
        catch { outcome = outcome ?? error }
        await fulfillment(of: [finished], timeout: 5)
        if process.isRunning {
            if let initialBirth, try Self.birth(pid) == initialBirth { process.terminate() }
            await fulfillment(of: [finished], timeout: 2)
        }
        if process.isRunning {
            if let initialBirth, try Self.birth(pid) == initialBirth { _ = Darwin.kill(pid, SIGKILL) }
            await fulfillment(of: [finished], timeout: 2)
        }
        guard !process.isRunning else { throw ProcessFixtureError.timeout }
        await fulfillment(of: [drained, errorDrained], timeout: 2)
        try output.fileHandleForReading.close(); try errors.fileHandleForReading.close()
        if let outcome {
            print("checkpoint_writer_child_setup_or_control_failure \(observed.diagnostics())")
            throw outcome
        }
        XCTAssertEqual(process.terminationReason, expectedKill ? .uncaughtSignal : .exit)
        XCTAssertEqual(process.terminationStatus, expectedKill ? SIGKILL : 0)
        XCTAssertNotEqual(try Self.birth(pid), initialBirth)
        let acknowledgements = observed.observed().acknowledgements
        let receipt = observed.observed().receipt
        print("checkpoint_writer_child role=\(role) pid=\(pid) birth=\(initialBirth ?? "unknown") device=\(receipt?.device ?? 0) inode=\(receipt?.inode ?? 0) barrier_witnessed=true killed=\(expectedKill) joined=true streams_drained=true ack_offsets=\(acknowledgements)")
        return acknowledgements
    }

    func testOwnedProcessLockContentionRefusesThenExplicitReleaseAllowsCommit() async throws {
        let fixture = try Fixture(); defer { fixture.cleanup() }
        let store = try makeStore(fixture)
        let acknowledgements = try await ownedChild(fixture, role: "lock", killAtBarrier: false) { receipt in
            let lockIdentity = try Self.identity(at: fixture.state.appendingPathComponent(Store.lockName))
            XCTAssertEqual(lockIdentity.device, receipt.device)
            XCTAssertEqual(lockIdentity.inode, receipt.inode)
            let start = ProcessInfo.processInfo.systemUptime
            XCTAssertThrowsError(try store.load(scope: scope, epoch: epoch)) {
                XCTAssertEqual($0 as? Store.Refusal, .busy)
            }
            let next = try checkpoint(1)
            XCTAssertThrowsError(try store.commit(next.encoded(maximumFileBytes: 8192),
                expectedPrevious: nil, expectedNext: next.receipt)) {
                XCTAssertEqual($0 as? Store.Refusal, .busy)
            }
            XCTAssertLessThan(ProcessInfo.processInfo.systemUptime - start, 1,
                              "delivered lock contention should refuse immediately")
            XCTAssertFalse(FileManager.default.fileExists(atPath: fixture.file.path))
        }
        XCTAssertTrue(acknowledgements.isEmpty)
        let next = try checkpoint(1)
        XCTAssertEqual(try store.commit(next.encoded(maximumFileBytes: 8192),
            expectedPrevious: nil, expectedNext: next.receipt), next.receipt)
        XCTAssertEqual(try store.load(scope: scope, epoch: epoch)?.receipt, next.receipt)
    }

    func testOwnedProcessCrashCutsReopenActualStateAndRetryWithoutRecommit() async throws {
        for stage in ["fileSynced", "renamed", "beforeACK"] {
            for killAtBarrier in [false, true] {
                let fixture = try Fixture(); defer { fixture.cleanup() }
                let initialStore = try makeStore(fixture)
                let initial = try checkpoint(1)
                _ = try initialStore.commit(initial.encoded(maximumFileBytes: 8192),
                    expectedPrevious: nil, expectedNext: initial.receipt)
                let acknowledgements = try await ownedChild(fixture, role: stage, killAtBarrier: killAtBarrier) { receipt in
                    XCTAssertEqual(try Self.identity(at: fixture.state).inode, receipt.inode)
                    let current = try Checkpoint.restore(Data(contentsOf: fixture.file), scope: scope,
                        epoch: epoch, maximumFileBytes: 8192, maximumSnapshotBytes: 4096)
                    XCTAssertEqual(current.payload.offset, stage == "fileSynced" ? 1 : 2)
                }
                XCTAssertEqual(acknowledgements, killAtBarrier ? [] : [2])
                let trace = Trace()
                let reopened = try makeStore(fixture, observer: { trace.record($0) })
                let restored = try XCTUnwrap(reopened.load(scope: scope, epoch: epoch))
                XCTAssertEqual(restored.payload.offset, killAtBarrier && stage == "fileSynced" ? 1 : 2)
                if killAtBarrier && stage == "beforeACK" {
                    let retried = Acknowledgements()
                    let subject = try fence(reopened, retried, restored: restored.encoded(maximumFileBytes: 8192))
                    try await subject.retryCommittedAcknowledgement()
                    let offsets = await retried.observed()
                    XCTAssertEqual(offsets, [2])
                    XCTAssertFalse(trace.observed().events.contains { $0.stage == .renamed },
                                   "confirmed-offset retry must not commit state twice")
                }
                print("checkpoint_writer_crash stage=\(stage) kill=\(killAtBarrier) actual_reopen_offset=\(restored.payload.offset) original_ack_offsets=\(acknowledgements)")
            }
        }
    }

    func testSampleHealthyPhysicalCommitReopensExactCheckpointAndAcknowledges() async throws {
        let fixture = try Fixture(); defer { fixture.cleanup() }
        let trace = Trace()
        let store = try makeStore(fixture, observer: { trace.record($0) })
        let acknowledgements = Acknowledgements()
        let subject = try fence(store, acknowledgements)
        try await subject.checkpoint(sequences: [1], snapshot: Data("state-and-outbox-one".utf8))
        try await subject.checkpoint(sequences: [2], snapshot: Data("state-and-outbox-two".utf8))
        let fresh = try makeStore(fixture)
        let reloaded = try XCTUnwrap(fresh.load(scope: scope, epoch: epoch))
        XCTAssertEqual(reloaded.payload.offset, 2)
        XCTAssertEqual(reloaded.payload.snapshot, Data("state-and-outbox-two".utf8))
        let offsets = await acknowledgements.observed()
        XCTAssertEqual(offsets, [1, 2])
        let events = trace.observed().events
        XCTAssertEqual(events.filter { $0.stage == .fileSynced }.count, 2)
        XCTAssertEqual(events.filter { $0.stage == .directorySynced }.count, 2)
        XCTAssertEqual(events.filter { $0.stage == .bindingVerified }.count, 2)
        XCTAssertTrue(events.allSatisfy { $0.directory == events.first?.directory })
        XCTAssertEqual(try Self.identity(at: fixture.state), events.first?.directory)
        print("checkpoint_writer_sample healthy commits=2 ack_offsets=1,2 reopen_offset=2 checked_file_sync=2 checked_directory_sync=2")
    }

    func testSamplePostRenameDirectorySyncFailureFencesAcknowledgement() async throws {
        for failSync in [false, true] {
            let fixture = try Fixture(); defer { fixture.cleanup() }
            let trace = Trace()
            let store = try makeStore(fixture, sync: { descriptor in
                trace.attemptedSync()
                if failSync { throw Store.Refusal.system(.directorySync, EIO) }
                try Store.checkedDirectorySync(descriptor)
            }, observer: { trace.record($0) })
            let acknowledgements = Acknowledgements()
            let subject = try fence(store, acknowledgements)
            do {
                try await subject.checkpoint(sequences: [1], snapshot: Data("new-record-visible".utf8))
                if failSync { XCTFail("post-rename directory-sync failure authorized ACK") }
            } catch {
                XCTAssertTrue(failSync)
                XCTAssertEqual(error as? Store.Refusal, .system(.directorySync, EIO))
            }
            let observed = trace.observed()
            XCTAssertEqual(observed.syncAttempts, 1)
            XCTAssertTrue(observed.events.contains { $0.stage == .renamed })
            XCTAssertTrue(observed.events.contains { $0.stage == .fileSynced })
            let disk = try Checkpoint.restore(Data(contentsOf: fixture.file), scope: scope, epoch: epoch,
                maximumFileBytes: 8192, maximumSnapshotBytes: 4096)
            XCTAssertEqual(disk.payload.offset, 1)
            let offsets = await acknowledgements.observed()
            let reload = await subject.requiresReload
            if failSync {
                XCTAssertTrue(offsets.isEmpty, "unconfirmed directory sync must produce zero ACK")
                XCTAssertTrue(reload)
                do {
                    try await subject.retryCommittedAcknowledgement()
                    XCTFail("unknown storage outcome allowed retry ACK")
                } catch { XCTAssertEqual(error as? Checkpoint.Refusal, .reloadRequired) }
            } else {
                XCTAssertEqual(offsets, [1]); XCTAssertFalse(reload)
                XCTAssertTrue(observed.events.contains { $0.stage == .directorySynced })
            }
            print("checkpoint_writer_sample postrename sync_ordinal=1 injected_errno=\(failSync ? EIO : 0) actual_file_offset=1 ack_count=\(offsets.count) reload=\(reload)")
        }
    }

    func testSampleActualCanonicalDirectoryReplacementRefusesOldDirectoryReceipt() async throws {
        for rebind in [false, true] {
            let fixture = try Fixture(); defer { fixture.cleanup() }
            let trace = Trace()
            let sentinel = Data("owned-replacement-sentinel".utf8)
            let store = try makeStore(fixture, observer: { event in
                trace.record(event)
                guard event.stage == .renamed, rebind else { return }
                // Actual old-dir write is readable before the real rename.
                let original = try Data(contentsOf: fixture.file)
                let old = try Self.identity(at: fixture.state)
                try FileManager.default.moveItem(at: fixture.state, to: fixture.moved)
                try FileManager.default.createDirectory(at: fixture.state, withIntermediateDirectories: false,
                    attributes: [.posixPermissions: 0o700])
                try sentinel.write(to: fixture.state.appendingPathComponent("keep"))
                let new = try Self.identity(at: fixture.state)
                trace.rebound(old, new)
                guard original == (try Data(contentsOf: fixture.moved.appendingPathComponent(Store.fileName))) else {
                    throw Store.Refusal.changedBinding
                }
            })
            let acknowledgements = Acknowledgements()
            let subject = try fence(store, acknowledgements)
            do {
                try await subject.checkpoint(sequences: [1], snapshot: Data("old-directory-record".utf8))
                if rebind { XCTFail("old directory receipt authorized canonical replacement ACK") }
            } catch {
                XCTAssertTrue(rebind)
                XCTAssertEqual(error as? Store.Refusal, .changedBinding)
            }
            let observed = trace.observed()
            XCTAssertTrue(observed.events.contains { $0.stage == .fileSynced })
            // Directory sync ran against the old held dirFD after replacement.
            XCTAssertTrue(observed.events.contains { $0.stage == .directorySynced })
            let offsets = await acknowledgements.observed()
            let reload = await subject.requiresReload
            if rebind {
                XCTAssertEqual(observed.identities.count, 2)
                XCTAssertNotEqual(observed.identities.first, observed.identities.last)
                XCTAssertEqual(observed.identities.first, observed.events.first?.directory)
                XCTAssertTrue(offsets.isEmpty); XCTAssertTrue(reload)
                XCTAssertFalse(FileManager.default.fileExists(atPath: fixture.file.path))
                XCTAssertEqual(try Data(contentsOf: fixture.state.appendingPathComponent("keep")), sentinel)
                XCTAssertTrue(FileManager.default.fileExists(atPath: fixture.moved.appendingPathComponent(Store.fileName).path))
                print("checkpoint_writer_sample actual_rebind old_device=\(observed.identities[0].device) old_inode=\(observed.identities[0].inode) new_device=\(observed.identities[1].device) new_inode=\(observed.identities[1].inode) old_dir_sync=true ack_count=0 reload=true")
            } else {
                XCTAssertEqual(offsets, [1]); XCTAssertFalse(reload)
                print("checkpoint_writer_sample unchanged_binding old_dir_sync=true ack_count=1 reload=false")
            }
        }
    }

    func testWritableAncestorRefusesBeforeLockCreationAndPrivateOppositeCommits() throws {
        let fixture = try Fixture(); defer { fixture.cleanup() }
        XCTAssertEqual(chmod(fixture.root.path, mode_t(0o770)), 0)
        var attributes = stat()
        XCTAssertEqual(lstat(fixture.root.path, &attributes), 0)
        XCTAssertEqual(attributes.st_mode & mode_t(0o022), mode_t(0o020))
        XCTAssertThrowsError(try makeStore(fixture)) { error in
            guard case .unsafeAncestor = error as? Store.Refusal else {
                return XCTFail("actual group-writable ancestor was not refused: \(error)")
            }
        }
        XCTAssertFalse(FileManager.default.fileExists(atPath: fixture.state.appendingPathComponent(Store.lockName).path))
        XCTAssertEqual(chmod(fixture.root.path, mode_t(0o700)), 0)
        let store = try makeStore(fixture)
        let next = try Checkpoint.make(scope: scope, epoch: epoch, offset: 1,
            snapshot: Data("healthy-ancestor-opposite".utf8), maximumSnapshotBytes: 4096)
        XCTAssertEqual(try store.commit(next.encoded(maximumFileBytes: 8192),
            expectedPrevious: nil, expectedNext: next.receipt), next.receipt)
        print("checkpoint_writer_ancestor actual_group_write_bit=020 refused_before_lock=true restored_mode=0700 committed=true")
    }

    func testActualTemporaryModeAndLinkChangesRefuseBeforePublication() async throws {
        for changeMode in [false, true] {
            let fixture = try Fixture(); defer { fixture.cleanup() }
            let trace = Trace()
            let alias = fixture.state.appendingPathComponent("owned-extra-link")
            let store = try makeStore(fixture, observer: { event in
                trace.record(event)
                guard event.stage == .fileSynced, let name = event.temporaryName else { return }
                let temporary = fixture.state.appendingPathComponent(name)
                if changeMode {
                    guard chmod(temporary.path, mode_t(0o640)) == 0 else {
                        throw Store.Refusal.system(.inspect, errno)
                    }
                } else {
                    guard link(temporary.path, alias.path) == 0 else {
                        throw Store.Refusal.system(.inspect, errno)
                    }
                }
                var attributes = stat()
                guard lstat(temporary.path, &attributes) == 0 else {
                    throw Store.Refusal.system(.inspect, errno)
                }
                guard (changeMode && attributes.st_mode & mode_t(0o777) == mode_t(0o640))
                        || (!changeMode && attributes.st_nlink == 2) else {
                    // Failure to deliver the treatment must differ from the
                    // store's expected unsafe-file refusal.
                    throw ProcessFixtureError.setup
                }
                print("checkpoint_writer_temp ordinal=fileSynced actual_mode=\(attributes.st_mode & mode_t(0o777)) actual_links=\(attributes.st_nlink)")
            })
            let acknowledgements = Acknowledgements()
            let subject = try fence(store, acknowledgements)
            do {
                try await subject.checkpoint(sequences: [1], snapshot: Data("synthetic-private-state".utf8))
                XCTFail("changed temporary metadata was published")
            } catch { XCTAssertEqual(error as? Store.Refusal, .unsafeFile) }
            let offsets = await acknowledgements.observed()
            let reload = await subject.requiresReload
            XCTAssertTrue(offsets.isEmpty); XCTAssertTrue(reload)
            XCTAssertFalse(FileManager.default.fileExists(atPath: fixture.file.path))
            XCTAssertTrue(trace.observed().events.contains { $0.stage == .fileSynced })
            XCTAssertFalse(trace.observed().events.contains { $0.stage == .renamed })
            if !changeMode { XCTAssertTrue(FileManager.default.fileExists(atPath: alias.path)) }
        }
    }

    func testActualPriorCASPreservesWinnerAndRejectsStaleOrUnexpectedAbsence() throws {
        let fixture = try Fixture(); defer { fixture.cleanup() }
        let firstStore = try makeStore(fixture)
        let rivalStore = try makeStore(fixture)
        let first = try checkpoint(1), winner = try checkpoint(2), stale = try checkpoint(3)
        _ = try firstStore.commit(first.encoded(maximumFileBytes: 8192),
            expectedPrevious: nil, expectedNext: first.receipt)
        _ = try firstStore.commit(winner.encoded(maximumFileBytes: 8192),
            expectedPrevious: first.receipt, expectedNext: winner.receipt)
        let winnerBytes = try Data(contentsOf: fixture.file)
        var preservedOutcomes: [Bool] = []
        for expected in [nil, first.receipt] {
            XCTAssertThrowsError(try rivalStore.commit(stale.encoded(maximumFileBytes: 8192),
                expectedPrevious: expected, expectedNext: stale.receipt)) { error in
                XCTAssertEqual(error as? Store.Refusal, .conflict)
            }
            let actualBytes = try Data(contentsOf: fixture.file)
            preservedOutcomes.append(actualBytes == winnerBytes)
            XCTAssertEqual(actualBytes, winnerBytes,
                           "stale writer overwrote the actual winner")
        }
        let observedWinner = try rivalStore.load(scope: scope, epoch: epoch)
        XCTAssertEqual(observedWinner?.receipt, winner.receipt)
        _ = try rivalStore.commit(stale.encoded(maximumFileBytes: 8192),
            expectedPrevious: winner.receipt, expectedNext: stale.receipt)
        XCTAssertEqual(try firstStore.load(scope: scope, epoch: epoch)?.receipt, stale.receipt)
        print("checkpoint_writer_cas expected_winner_offset=2 observed_after_losers_offset=\(observedWinner?.payload.offset ?? 0) stale_attempts=\(preservedOutcomes.count) preserved=\(preservedOutcomes.allSatisfy { $0 }) exact_prior_opposite_offset=3")
    }

    func testUnsafeOrCorruptPriorNeverCreatesTemporaryOrChangesOwnedCanary() throws {
        for kind in ["malformed", "scope", "epoch", "digest", "oversized", "directory", "symlink", "hardlink", "mode", "fifo"] {
            let fixture = try Fixture(); defer { fixture.cleanup() }
            let canary = fixture.root.appendingPathComponent("owned-canary")
            let canaryBytes = Data("owned-prior-canary".utf8)
            try Self.writePrivate(canaryBytes, to: canary)
            let next = try checkpoint(1)
            switch kind {
            case "directory":
                try FileManager.default.createDirectory(at: fixture.file, withIntermediateDirectories: false,
                    attributes: [.posixPermissions: 0o700])
            case "symlink":
                XCTAssertEqual(symlink(canary.path, fixture.file.path), 0)
            case "hardlink":
                XCTAssertEqual(link(canary.path, fixture.file.path), 0)
            case "fifo": XCTAssertEqual(mkfifo(fixture.file.path, mode_t(0o600)), 0)
            default:
                let bytes: Data
                switch kind {
                case "scope": bytes = try checkpoint(1, scope: String(repeating: "b", count: 64)).encoded(maximumFileBytes: 8192)
                case "epoch": bytes = try checkpoint(1, epoch: "other-synthetic-epoch").encoded(maximumFileBytes: 8192)
                case "digest": bytes = try JSONEncoder().encode(Checkpoint.Envelope(payload: next.payload, digest: "changed"))
                case "oversized": bytes = Data(repeating: 0, count: 8193)
                case "mode": bytes = try next.encoded(maximumFileBytes: 8192)
                default: bytes = Data("not-json".utf8)
                }
                try Self.writePrivate(bytes, to: fixture.file)
                if kind == "mode" { XCTAssertEqual(chmod(fixture.file.path, mode_t(0o640)), 0) }
            }
            let identity = try Self.identity(at: fixture.file)
            let trace = Trace()
            let store = try makeStore(fixture, observer: { trace.record($0) })
            XCTAssertThrowsError(try store.commit(next.encoded(maximumFileBytes: 8192),
                expectedPrevious: nil, expectedNext: next.receipt))
            XCTAssertEqual(try Self.identity(at: fixture.file), identity)
            XCTAssertEqual(try Data(contentsOf: canary), canaryBytes)
            XCTAssertFalse(trace.observed().events.contains { $0.stage == .priorMatched })
            XCTAssertFalse(trace.observed().events.contains { $0.stage == .temporaryCreated })
            print("checkpoint_writer_prior case=\(kind) prior_identity_preserved=true temporary_created=false canary_preserved=true")
        }
    }

    func testWrongNextReceiptAndPrivateAdmissionRefuseBeforeCreatingState() throws {
        let fixture = try Fixture(); defer { fixture.cleanup() }
        let missing = fixture.root.appendingPathComponent("never-created", isDirectory: true)
        for (mode, incognito): (PrivacyMode, Bool) in [(.incognito, false), (.strict, false), (.standard, true)] {
            XCTAssertThrowsError(try Store(directoryURL: missing, privacyMode: mode,
                effectiveIncognito: incognito, maximumFileBytes: 8192, maximumSnapshotBytes: 4096)) {
                XCTAssertEqual($0 as? Checkpoint.Refusal, .privateRetentionRefused)
            }
        }
        XCTAssertFalse(FileManager.default.fileExists(atPath: missing.path))
        let store = try makeStore(fixture)
        let next = try checkpoint(1)
        let wrong = Checkpoint.Receipt(scope: scope, epoch: epoch, offset: 2, digest: next.digest)
        XCTAssertThrowsError(try store.commit(next.encoded(maximumFileBytes: 8192),
            expectedPrevious: nil, expectedNext: wrong)) {
            XCTAssertEqual($0 as? Store.Refusal, .unmatchedInput)
        }
        XCTAssertFalse(FileManager.default.fileExists(atPath: fixture.state.appendingPathComponent(Store.lockName).path))
        XCTAssertFalse(FileManager.default.fileExists(atPath: fixture.file.path))
    }

    func testSymlinkAncestorRefusesAndRealPrivateDirectoryOppositeWorks() throws {
        let fixture = try Fixture(); defer { fixture.cleanup() }
        let alias = fixture.root.appendingPathComponent("symlink-state", isDirectory: true)
        XCTAssertEqual(symlink(fixture.state.path, alias.path), 0)
        XCTAssertThrowsError(try Store(directoryURL: alias, privacyMode: .standard, effectiveIncognito: false,
            maximumFileBytes: 8192, maximumSnapshotBytes: 4096))
        XCTAssertFalse(FileManager.default.fileExists(atPath: fixture.state.appendingPathComponent(Store.lockName).path))
        let store = try makeStore(fixture)
        let next = try checkpoint(1)
        XCTAssertEqual(try store.commit(next.encoded(maximumFileBytes: 8192),
            expectedPrevious: nil, expectedNext: next.receipt), next.receipt)
    }

    func testCanonicalShortAndLongOwnedRootsAcceptWhileURLGrammarAndAliasRefuse() throws {
        let home = ProcessInfo.processInfo.environment["HOME"] ?? FileManager.default.homeDirectoryForCurrentUser.path
        let longTop = URL(fileURLWithPath: home, isDirectory: true)
            .appendingPathComponent("checkpoint-long-\(UUID().uuidString)", isDirectory: true)
        let longParent = longTop.appendingPathComponent(String(repeating: "a", count: 70), isDirectory: true)
            .appendingPathComponent(String(repeating: "b", count: 70), isDirectory: true)
            .appendingPathComponent(String(repeating: "c", count: 70), isDirectory: true)
        try FileManager.default.createDirectory(at: longParent, withIntermediateDirectories: true,
            attributes: [.posixPermissions: 0o700])
        defer {
            do { try FileManager.default.removeItem(at: longTop) }
            catch { XCTFail("owned long-root cleanup failed: \(error)") }
        }
        for parent in ["/private/tmp", longParent.path] {
            let fixture = try Fixture(temporaryRoot: parent); defer { fixture.cleanup() }
            let next = try checkpoint(1)
            let store = try makeStore(fixture)
            XCTAssertEqual(try store.commit(next.encoded(maximumFileBytes: 8192),
                expectedPrevious: nil, expectedNext: next.receipt), next.receipt)
            var local = URLComponents()
            local.scheme = "file"; local.host = "localhost"; local.path = fixture.state.path
            let localStore = try Store(directoryURL: XCTUnwrap(local.url), privacyMode: .standard,
                effectiveIncognito: false, maximumFileBytes: 8192, maximumSnapshotBytes: 4096)
            XCTAssertEqual(try localStore.load(scope: scope, epoch: epoch)?.receipt, next.receipt)
            print("checkpoint_writer_url_opposite canonical_bytes=\(fixture.state.path.utf8.count) localhost=true actual_commit=true")
        }
        let fixture = try Fixture(); defer { fixture.cleanup() }
        let literalPercent = fixture.state.appendingPathComponent("literal%00", isDirectory: true)
        try FileManager.default.createDirectory(at: literalPercent, withIntermediateDirectories: false,
            attributes: [.posixPermissions: 0o700])
        let literalEncoding = try XCTUnwrap(URLComponents(url: literalPercent, resolvingAgainstBaseURL: false)?.percentEncodedPath)
        XCTAssertTrue(literalEncoding.contains("%2500"))
        _ = try Store(directoryURL: literalPercent, privacyMode: .standard, effectiveIncognito: false,
            maximumFileBytes: 8192, maximumSnapshotBytes: 4096)
        for kind in ["remote", "userinfo", "port", "query", "fragment", "nul", "dot", "dotdot"] {
            var components = URLComponents()
            components.scheme = "file"; components.path = fixture.state.path
            switch kind {
            case "remote": components.host = "unsupported.invalid"
            case "userinfo": components.host = "localhost"; components.user = "synthetic"
            case "port": components.host = "localhost"; components.port = 7
            case "query": components.query = "synthetic"
            case "fragment": components.fragment = "synthetic"
            case "nul": components.path += "\0suffix"
            case "dot": components.path += "/./"
            default: components.path += "/../state"
            }
            let url = try XCTUnwrap(components.url)
            let encoded = try XCTUnwrap(URLComponents(url: url, resolvingAgainstBaseURL: false)?.percentEncodedPath)
            print("checkpoint_writer_url_case kind=\(kind) raw_path_nul=\(url.path.utf8.contains(0)) encoded_nul=\(encoded.lowercased().contains("%00")) encoded_last=\(encoded.split(separator: "/").last ?? "")")
            if kind == "dot" || kind == "dotdot" {
                XCTAssertTrue(url.path.split(separator: "/").contains(kind == "dot" ? "." : ".."),
                              "URL construction did not deliver the lexical treatment")
            }
            XCTAssertThrowsError(try Store(directoryURL: url, privacyMode: .standard,
                effectiveIncognito: false, maximumFileBytes: 8192, maximumSnapshotBytes: 4096)) {
                XCTAssertEqual($0 as? Store.Refusal, .invalidDirectory)
            }
        }
        let short = try Fixture(temporaryRoot: "/private/tmp"); defer { short.cleanup() }
        XCTAssertTrue(short.state.path.hasPrefix("/private/tmp/"))
        let alias = URL(fileURLWithPath: String(short.state.path.dropFirst("/private".count)), isDirectory: true)
        XCTAssertTrue(alias.path.hasPrefix("/tmp/"))
        XCTAssertThrowsError(try Store(directoryURL: alias, privacyMode: .standard, effectiveIncognito: false,
            maximumFileBytes: 8192, maximumSnapshotBytes: 4096)) { error in
            guard case .componentOpen(1, _) = error as? Store.Refusal else {
                return XCTFail("actual /tmp symlink was not refused by nofollow walk: \(error)")
            }
        }
    }

    func testReplacedTemporaryPathIsPreservedOnFailedCommitCleanup() async throws {
        let fixture = try Fixture(); defer { fixture.cleanup() }
        let moved = fixture.root.appendingPathComponent("owned-original-temporary")
        let foreignBytes = Data("owned-replacement-temporary".utf8)
        let trace = Trace()
        let store = try makeStore(fixture, observer: { event in
            trace.record(event)
            guard event.stage == .fileSynced, let name = event.temporaryName else { return }
            let temporary = fixture.state.appendingPathComponent(name)
            try FileManager.default.moveItem(at: temporary, to: moved)
            try Self.writePrivate(foreignBytes, to: temporary)
        })
        let acknowledgements = Acknowledgements()
        let subject = try fence(store, acknowledgements)
        do {
            try await subject.checkpoint(sequences: [1], snapshot: Data("original-private-bytes".utf8))
            XCTFail("replaced temporary pathname was published")
        } catch {
            let compound = try XCTUnwrap(error as? Store.CompoundFailure)
            XCTAssertEqual(compound.primary as? Store.Refusal, .cleanupIdentityChanged)
            XCTAssertEqual(compound.cleanup as? Store.Refusal, .cleanupIdentityChanged)
        }
        let name = try XCTUnwrap(trace.observed().events.first { $0.stage == .temporaryCreated }?.temporaryName)
        XCTAssertEqual(try Data(contentsOf: fixture.state.appendingPathComponent(name)), foreignBytes)
        XCTAssertTrue(FileManager.default.fileExists(atPath: moved.path))
        XCTAssertFalse(FileManager.default.fileExists(atPath: fixture.file.path))
        let offsets = await acknowledgements.observed()
        let reload = await subject.requiresReload
        XCTAssertTrue(offsets.isEmpty); XCTAssertTrue(reload)
    }
}
