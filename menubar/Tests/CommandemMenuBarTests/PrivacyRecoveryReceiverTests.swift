import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class PrivacyRecoveryReceiverTests: XCTestCase {
    private func episode(retention: PrivacyRecoveryDescriptor.Retention = .standard,
                         id: String = "pvr-000000000000000000000001",
                         scope: PrivacyRecoveryDescriptor.Scope = .turn) -> PrivacyRecoveryEpisode {
        .init(descriptor: .init(schemaVersion: 1, id: id, project: "native-recovery-fixture",
              createdAt: "2026-01-01T00:00:00Z", kind: .blocked, scope: scope,
              auditFailed: false, retention: retention),
              publication: retention == .standard ? .saved : .ephemeral, reason: .none,
              reviewState: .unreviewed, reviewedAt: nil)
    }

    private func reviewed(_ original: PrivacyRecoveryEpisode,
                          at: String = "2026-01-01T01:00:00Z") -> PrivacyRecoveryEpisode {
        .init(descriptor: original.descriptor, publication: original.publication,
              reason: original.reason, reviewState: .reviewed, reviewedAt: at)
    }

    private func response(_ episode: PrivacyRecoveryEpisode, extra: String = "") throws -> String {
        let encoded = try JSONEncoder().encode(episode)
        return "{\"schema_version\":1,\"episode\":" + String(decoding: encoded, as: UTF8.self) + extra + "}"
    }

    private func review(_ episode: PrivacyRecoveryEpisode, executable: String,
                        fixture: RecoveryReceiverFixture, now: Date = Date()) async -> PrivacyRecoveryInboxStore.ReviewResult {
        await PrivacyRecoveryReceiver.review(episode, executable: executable, now: now,
            transport: { executable, operation, request, root in
                let result = await ProjectNewsTransport.reviewPrivacyRecovery(executable: executable,
                    operation: operation, request: request, root: root,
                    configuration: fixture.configuration())
                XCTAssertTrue(result.closed, "Response admission requires actual worker/descriptor closure")
                return result
            })
    }

    func testTransportSendsActualStdinExactArgumentsAndClosedEnvironment() async throws {
        for operation in [ProjectNewsTransport.RecoveryOperation.review, .reviewEphemeral, .list] {
            let pure = operation == .reviewEphemeral
            let fixture = try RecoveryReceiverFixture()
            defer { fixture.close() }
            let request = Data(("{\"operation\":\"" + operation.rawValue + "\",\"literal\":\"stdin-only-value\"}").utf8)
            let binary = try fixture.script("""
            printf '%s\\n' "$@" > \(fixture.quote(fixture.path("args")))
            /usr/bin/env > \(fixture.quote(fixture.path("environment")))
            /bin/cat > \(fixture.quote(fixture.path("input")))
            printf '%s' '{"ok":true}'
            """)
            let result = await ProjectNewsTransport.reviewPrivacyRecovery(executable: binary.path,
                operation: operation, request: request,
                root: pure ? "/must-not-be-transmitted" : fixture.root.path,
                configuration: fixture.configuration())
            XCTAssertTrue(result.ok)
            XCTAssertTrue(result.closed)
            XCTAssertEqual(result.output, Data("{\"ok\":true}".utf8))
            XCTAssertEqual(try Data(contentsOf: URL(fileURLWithPath: fixture.path("input"))), request)
            XCTAssertEqual(try String(contentsOfFile: fixture.path("args")).split(separator: "\n").map(String.init),
                           ["__privacy-recovery", operation.rawValue])
            let environment = try String(contentsOfFile: fixture.path("environment"))
            XCTAssertFalse(environment.contains("HOME="))
            XCTAssertFalse(environment.contains("COMMANDEM_HOME="))
            XCTAssertFalse(environment.contains("POLARIS_HOME="))
            XCTAssertFalse(environment.contains("stdin-only-value"))
            if pure {
                XCTAssertFalse(environment.contains("COMMANDEM_PRIVACY_RECOVERY_ROOT="))
                XCTAssertFalse(environment.contains("must-not-be-transmitted"))
            } else {
                XCTAssertTrue(environment.contains("COMMANDEM_PRIVACY_RECOVERY_ROOT=" + fixture.root.path))
            }
            XCTAssertEqual(fixture.pool.activeCount, 0)
        }
    }

    func testTimeoutReturnsUnknownWhileExactLeaseRemainsHeldUntilActualClosure() async throws {
        let fixture = try RecoveryReceiverFixture()
        defer { fixture.close() }
        let unresolved = expectation(description: "finite refused-cleanup result")
        let once = RecoveryReceiverOnce()
        let binary = try fixture.script("IFS= read -r -t 8 end <&4")
        var configuration = fixture.configuration()
        configuration.duration = 0.05
        configuration.unresolvedReturnAfter = 0.05
        configuration.terminate = { _ in false }
        configuration.cleanupUnresolved = { once.run { unresolved.fulfill() } }
        let result = await ProjectNewsTransport.reviewPrivacyRecovery(executable: binary.path,
            operation: .review, request: Data("{}".utf8), root: fixture.root.path,
            configuration: configuration)
        await fulfillment(of: [unresolved], timeout: 2)
        XCTAssertEqual(result.failure, .deadline)
        XCTAssertFalse(result.closed)
        XCTAssertTrue(fixture.running)
        XCTAssertEqual(fixture.pool.activeCount, 1)
        let busy = await ProjectNewsTransport.reviewPrivacyRecovery(executable: binary.path,
            operation: .reviewEphemeral, request: Data("{}".utf8), root: nil,
            configuration: fixture.configuration())
        XCTAssertEqual(busy.failure, .busy)
        XCTAssertFalse(busy.launched)
        XCTAssertEqual(fixture.launches, 1)
        fixture.releaseWork()
        let released = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in fixture.pool.activeCount == 0 }, object: nil)
        await fulfillment(of: [released], timeout: 2)
        XCTAssertFalse(fixture.running)
        let next = try RecoveryReceiverFixture(pool: fixture.pool)
        defer { next.close() }
        let healthy = try next.script("/bin/cat >/dev/null; printf '%s' '{}'")
        let later = await ProjectNewsTransport.reviewPrivacyRecovery(executable: healthy.path,
            operation: .reviewEphemeral, request: Data("{}".utf8), root: nil,
            configuration: next.configuration())
        XCTAssertTrue(later.ok)
        XCTAssertEqual(fixture.pool.activeCount, 0)
    }

    func testIndependentDeadlineReturnsWhilePreparationQueueIsHeldBeforeProcessRun() async throws {
        let fixture = try RecoveryReceiverFixture()
        defer { fixture.close() }
        let preparation = RecoveryReceiverPreparationGate()
        defer { preparation.release() }
        let entered = expectation(description: "capture preparation reached before Process.run")
        let binary = try fixture.script("/bin/cat >/dev/null; printf '%s' '{}'")
        var configuration = fixture.configuration()
        configuration.duration = 0.05
        configuration.unresolvedReturnAfter = 0.05
        configuration.didPreparePipes = { _, _ in entered.fulfill(); preparation.hold() }
        let frozen = configuration
        let task = Task { await ProjectNewsTransport.reviewPrivacyRecovery(executable: binary.path,
            operation: .review, request: Data("{}".utf8), root: fixture.root.path,
            configuration: frozen) }
        await fulfillment(of: [entered], timeout: 2)
        let result = await task.value
        XCTAssertEqual(result.failure, .deadline)
        XCTAssertFalse(result.closed)
        XCTAssertEqual(fixture.launches, 0, "The capture queue was held before the real Process.run boundary")
        XCTAssertEqual(fixture.pool.activeCount, 1)
        let busy = await ProjectNewsTransport.reviewPrivacyRecovery(executable: binary.path,
            operation: .reviewEphemeral, request: Data("{}".utf8), root: nil,
            configuration: fixture.configuration())
        XCTAssertEqual(busy.failure, .busy)
        XCTAssertFalse(busy.launched)
        preparation.release()
        let released = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in fixture.pool.activeCount == 0 }, object: nil)
        await fulfillment(of: [released], timeout: 2)
        XCTAssertFalse(fixture.running)
    }

    func testTransportCapsAndInvalidInputsPreserveFiniteAdmission() async throws {
        let fixture = try RecoveryReceiverFixture()
        defer { fixture.close() }
        let binary = try fixture.script("/bin/cat >/dev/null; printf '%s' 'too much output'")
        var configuration = fixture.configuration()
        configuration.stdoutCap = 4
        let overflow = await ProjectNewsTransport.reviewPrivacyRecovery(executable: binary.path,
            operation: .reviewEphemeral, request: Data("{}".utf8), root: nil,
            configuration: configuration)
        XCTAssertEqual(overflow.failure, .stdoutLimit)
        XCTAssertTrue(overflow.closed)
        XCTAssertTrue(overflow.output.isEmpty)
        XCTAssertEqual(fixture.pool.activeCount, 0)
        for request in [Data(), Data(repeating: 32, count: 4097)] {
            let invalid = await ProjectNewsTransport.reviewPrivacyRecovery(executable: binary.path,
                operation: .reviewEphemeral, request: request, root: nil,
                configuration: fixture.configuration())
            XCTAssertEqual(invalid.failure, .invalidRequest)
            XCTAssertFalse(invalid.launched)
        }
        let absentRoot = await ProjectNewsTransport.reviewPrivacyRecovery(executable: binary.path,
            operation: .review, request: Data("{}".utf8), root: nil,
            configuration: fixture.configuration())
        XCTAssertEqual(absentRoot.failure, .invalidRequest)
        XCTAssertEqual(fixture.launches, 1)
    }

    func testReviewResponseBindsExactDescriptorAndRejectsUnavailableOrWrongTimestamp() async throws {
        let original = episode()
        let correct = try response(reviewed(original))
        let wrongID = try response(reviewed(episode(id: "pvr-000000000000000000000002")))
        let wrongScope = try response(reviewed(episode(scope: .steer)))
        for (name, body, accepted) in [
            ("correct", correct, true),
            ("wrong-id", wrongID, false),
            ("wrong-scope", wrongScope, false),
            ("unknown", "{\"schema_version\":1,\"reason\":\"worker_unresolved\",\"unknown\":true}", false),
            ("malformed", "{", false),
            ("known-refusal", "{\"schema_version\":1,\"reason\":\"unsafe_source\"}", false),
            ("unknown-top-key", try response(reviewed(original), extra: ",\"unexpected\":true"), false),
            ("duplicate-top-key", correct.replacingOccurrences(of: "\"schema_version\":1", with: "\"schema_version\":1,\"schema_version\":1"), false)
        ] {
            let fixture = try RecoveryReceiverFixture()
            defer { fixture.close() }
            let binary = try fixture.script("/bin/cat >/dev/null; printf '%s' " + fixture.quote(body))
            let result = await review(original, executable: binary.path, fixture: fixture)
            switch result {
            case .confirmed(let actual):
                XCTAssertTrue(accepted, "Unexpected confirmation: " + name)
                XCTAssertEqual(actual.descriptor, original.descriptor)
            case .unresolved:
                XCTAssertFalse(accepted, "Valid response became unresolved: " + name)
                XCTAssertNotEqual(name, "known-refusal")
            case .unavailable:
                XCTAssertEqual(name, "known-refusal", "Launched Standard outcome must remain unresolved: " + name)
            }
        }
        let privateOriginal = episode(retention: .ephemeral)
        let fixture = try RecoveryReceiverFixture()
        defer { fixture.close() }
        let wrongTime = try response(reviewed(privateOriginal))
        let binary = try fixture.script("/bin/cat >/dev/null; printf '%s' " + fixture.quote(wrongTime))
        let result = await review(privateOriginal, executable: binary.path, fixture: fixture)
        guard case .unavailable = result else { return XCTFail("Closed invalid pure response must remain unavailable") }
    }

    func testStandardReceiverThatWritesThenExitsNonzeroRemainsUnresolved() async throws {
        let original = episode()
        let fixture = try RecoveryReceiverFixture()
        defer { fixture.close() }
        let marker = fixture.path("mutation-delivered")
        let binary = try fixture.script("/bin/cat >/dev/null; printf '%s' 'synthetic mutation reached' > "
            + fixture.quote(marker) + "; exit 1")
        let result = await review(original, executable: binary.path, fixture: fixture)
        XCTAssertEqual(try String(contentsOfFile: marker), "synthetic mutation reached",
                       "The synthetic side effect must occur before the invalid terminal response")
        guard case .unresolved = result else {
            return XCTFail("A launched mutation with unconfirmed output became replayable or falsely confirmed")
        }
        XCTAssertEqual(fixture.launches, 1)
        XCTAssertEqual(fixture.pool.activeCount, 0, "Actual process closure does not prove the mutation result")
    }

    func testPureReviewConfirmsExactTimestampReceivedOverStdin() async throws {
        let original = episode(retention: .ephemeral)
        let fixture = try RecoveryReceiverFixture()
        defer { fixture.close() }
        let template = try response(reviewed(original, at: "TIME_SENTINEL"))
        let binary = try fixture.script("""
        input="$(/bin/cat)"
        printf '%s' "$input" > \(fixture.quote(fixture.path("input")))
        timestamp="$(printf '%s' "$input" | /usr/bin/sed -E 's/.*"reviewed_at":"([^"]+)".*/\\1/')"
        response=\(fixture.quote(template))
        printf '%s' "${response//TIME_SENTINEL/$timestamp}"
        """)
        let result = await review(original, executable: binary.path, fixture: fixture)
        guard case .confirmed(let actual) = result else { return XCTFail("Valid pure reducer response was not confirmed") }
        let body = try Data(contentsOf: URL(fileURLWithPath: fixture.path("input")))
        let request = try XCTUnwrap(JSONSerialization.jsonObject(with: body) as? [String: Any])
        XCTAssertEqual(request["operation"] as? String, "review-ephemeral")
        XCTAssertEqual(request["id"] as? String, original.descriptor.id)
        XCTAssertEqual(request["reviewed_at"] as? String, actual.reviewedAt)
        XCTAssertEqual(actual.descriptor, original.descriptor)
        XCTAssertEqual(actual.publication, .ephemeral)
    }

    func testPureReviewAcceptsGoCanonicalFractionalTimestampWithoutLosingBinding() async throws {
        let original = episode(retention: .ephemeral)
        let fixture = try RecoveryReceiverFixture()
        defer { fixture.close() }
        let instant = try XCTUnwrap(PrivacyRecoveryDescriptor.utcDate("2026-01-01T01:00:00.120Z"))
        let canonical = try response(reviewed(original, at: "2026-01-01T01:00:00.12Z"))
        let binary = try fixture.script("/bin/cat > " + fixture.quote(fixture.path("input"))
            + "; printf '%s' " + fixture.quote(canonical))
        let result = await review(original, executable: binary.path, fixture: fixture, now: instant)
        guard case .confirmed(let actual) = result else { return XCTFail("Equivalent Go-canonical timestamp was rejected") }
        let body = try Data(contentsOf: URL(fileURLWithPath: fixture.path("input")))
        let request = try XCTUnwrap(JSONSerialization.jsonObject(with: body) as? [String: Any])
        XCTAssertEqual(request["reviewed_at"] as? String, "2026-01-01T01:00:00.120Z")
        XCTAssertEqual(actual.reviewedAt, "2026-01-01T01:00:00.12Z")
        XCTAssertEqual(actual.descriptor, original.descriptor)
    }

    func testSupportRootNarrowOverridesMatchTheGoProducerWithDifferentBroadRoots() {
        let cases: [(String, [String: String], String?)] = [
            ("absolute narrow without HOME", ["COMMANDEM_SUPPORT_DIR": "/fixture/native"], "/fixture/native"),
            ("different broad root", ["COMMANDEM_SUPPORT_DIR": "/fixture/native", "COMMANDEM_HOME": "/fixture/go"], "/fixture/native"),
            ("legacy narrow", ["POLARIS_SUPPORT_DIR": "/fixture/legacy-native", "POLARIS_HOME": "/fixture/legacy-go"], "/fixture/legacy-native"),
            ("canonical narrow wins", ["COMMANDEM_SUPPORT_DIR": "/fixture/native", "POLARIS_SUPPORT_DIR": "/fixture/legacy-native", "COMMANDEM_HOME": "/fixture/go"], "/fixture/native"),
            ("blank canonical", ["COMMANDEM_SUPPORT_DIR": " ", "POLARIS_SUPPORT_DIR": "/fixture/legacy-native", "COMMANDEM_HOME": "/fixture/go"], "/fixture/legacy-native"),
            ("narrow root retained", ["COMMANDEM_SUPPORT_DIR": "/", "COMMANDEM_HOME": "/fixture/go"], "/"),
            ("relative refuses without fallback", ["COMMANDEM_SUPPORT_DIR": "relative", "COMMANDEM_HOME": "/fixture/go"], nil),
            ("NUL refuses without fallback", ["COMMANDEM_SUPPORT_DIR": "/fixture/invalid\0root", "COMMANDEM_HOME": "/fixture/go"], nil),
        ]
        for (name, environment, want) in cases {
            XCTAssertEqual(PrivacyRecoveryReceiver.goSupportRoot(environment: environment), want, name)
        }
    }

    func testSupportRootTildeUsesOnlyAnExplicitHome() {
        let cases: [(String, [String: String], String?, String?)] = [
            ("environment HOME wins", ["COMMANDEM_SUPPORT_DIR": "~/state", "HOME": "/fixture/home", "COMMANDEM_HOME": "/fixture/go"], "/fixture/fallback", "/fixture/home/state"),
            ("injected home", ["POLARIS_SUPPORT_DIR": "~/state"], "/fixture/fallback", "/fixture/fallback/state"),
            ("bare tilde", ["COMMANDEM_SUPPORT_DIR": "~", "HOME": "/fixture/home"], nil, "/fixture/home"),
            ("lexical cleanup", ["COMMANDEM_SUPPORT_DIR": "~/a/../state///", "HOME": "/fixture/home"], nil, "/fixture/home/state"),
            ("no HOME never consults owner", ["COMMANDEM_SUPPORT_DIR": "~/state"], nil, nil),
            ("relative HOME refuses", ["COMMANDEM_SUPPORT_DIR": "~/state", "HOME": "relative"], nil, nil),
            ("other user never expanded", ["COMMANDEM_SUPPORT_DIR": "~fixture-user/state", "HOME": "/fixture/home", "COMMANDEM_HOME": "/fixture/go"], nil, nil),
        ]
        for (name, environment, explicitHome, want) in cases {
            XCTAssertEqual(PrivacyRecoveryReceiver.goSupportRoot(environment: environment, home: explicitHome), want, name)
        }
    }

    func testSupportRootResolutionUsesOnlyGoOverridesAndDoesNotProbeLegacyState() {
        XCTAssertEqual(PrivacyRecoveryReceiver.goSupportRoot(environment: ["COMMANDEM_HOME": " /fixture/current/// ", "POLARIS_HOME": "/fixture/legacy"], home: "/fixture/home"), "/fixture/current")
        XCTAssertEqual(PrivacyRecoveryReceiver.goSupportRoot(environment: ["POLARIS_HOME": "/fixture/legacy/"], home: "/fixture/home"), "/fixture/legacy")
        XCTAssertNil(PrivacyRecoveryReceiver.goSupportRoot(environment: ["COMMANDEM_HOME": "relative"], home: "/fixture/home"))
        XCTAssertEqual(PrivacyRecoveryReceiver.goSupportRoot(environment: [:], home: "/fixture/home"), "/fixture/home/Library/Application Support/commandem")
        XCTAssertEqual(PrivacyRecoveryReceiver.goSupportRoot(environment: ["HOME": "/fixture/override"], home: "/different"), "/fixture/override/Library/Application Support/commandem")
        XCTAssertNil(PrivacyRecoveryReceiver.goSupportRoot(environment: [:]))
        XCTAssertNil(PrivacyRecoveryReceiver.goSupportRoot(environment: ["HOME": ""]))
        XCTAssertEqual(PrivacyRecoveryReceiver.goSupportRoot(environment: ["COMMANDEM_HOME": "/", "POLARIS_HOME": "/fixture/legacy", "HOME": "/fixture/override"]), "/fixture/override/Library/Application Support/commandem")
    }
}

private final class RecoveryReceiverOnce: @unchecked Sendable {
    private let lock = NSLock()
    private var done = false
    func run(_ body: () -> Void) {
        lock.lock(); let first = !done; done = true; lock.unlock()
        if first { body() }
    }
}

private final class RecoveryReceiverPreparationGate: @unchecked Sendable {
    private let semaphore = DispatchSemaphore(value: 0)
    private let once = RecoveryReceiverOnce()
    func hold() { _ = semaphore.wait(timeout: .now() + 3) }
    func release() { once.run { semaphore.signal() } }
}

private final class RecoveryReceiverFixture: @unchecked Sendable {
    let root: URL
    let pool: ProjectNewsTransport.Admission
    private let lock = NSLock()
    private var process: Process?
    private var birth: String?
    private var launchCount = 0
    private let startGate: Int32
    private let workGate: Int32

    init(pool: ProjectNewsTransport.Admission = .init(limit: 1)) throws {
        self.pool = pool
        root = FileManager.default.temporaryDirectory.appendingPathComponent("privacy-receiver-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        let start = root.appendingPathComponent("start"), work = root.appendingPathComponent("work")
        guard mkfifo(start.path, 0o600) == 0, mkfifo(work.path, 0o600) == 0 else { throw NSError(domain: "recovery-fixture", code: 1) }
        startGate = Darwin.open(start.path, O_RDWR | O_NONBLOCK)
        workGate = Darwin.open(work.path, O_RDWR | O_NONBLOCK)
        guard startGate >= 0, workGate >= 0 else { throw NSError(domain: "recovery-fixture", code: 2) }
    }

    func path(_ name: String) -> String { root.appendingPathComponent(name).path }
    func quote(_ text: String) -> String { "'" + text.replacingOccurrences(of: "'", with: "'\\''") + "'" }
    func script(_ body: String, gated: Bool = true) throws -> URL {
        let prologue = "#!/bin/bash\nexec 3<> " + quote(path("start")) + "\nexec 4<> " + quote(path("work")) + "\n"
            + (gated ? "IFS= read -r -t 8 launch <&3 || exit 91\n" : "") + "exec 3>&-\n"
        let binary = root.appendingPathComponent("fixed-receiver")
        try Data((prologue + body + "\n").utf8).write(to: binary)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: binary.path)
        return binary
    }

    func configuration() -> ProjectNewsTransport.Configuration {
        var configuration = ProjectNewsTransport.Configuration()
        configuration.admission = pool
        configuration.duration = 1
        configuration.stdoutCap = 512 * 1024
        configuration.stderrCap = 1024
        configuration.unresolvedReturnAfter = 0.1
        configuration.didLaunch = { [self] process in
            let birth = Self.birth(process.processIdentifier)
            lock.lock(); self.process = process; self.birth = birth; launchCount += 1; lock.unlock()
            var bytes = Array("start\n".utf8)
            _ = Darwin.write(startGate, &bytes, bytes.count)
        }
        return configuration
    }

    var running: Bool { lock.lock(); defer { lock.unlock() }; return process?.isRunning ?? false }
    var launches: Int { lock.lock(); defer { lock.unlock() }; return launchCount }
    func releaseWork() { var bytes = Array("end\n".utf8); _ = Darwin.write(workGate, &bytes, bytes.count) }

    func close() {
        releaseWork()
        lock.lock(); let process = self.process, birth = self.birth; lock.unlock()
        if let process, pool.activeCount != 0, process.isRunning,
           let birth, Self.birth(process.processIdentifier) == birth {
            _ = Darwin.kill(process.processIdentifier, SIGKILL)
        }
        _ = Darwin.close(startGate); _ = Darwin.close(workGate)
        // A released transport lease means its actual termination callback and
        // descriptor closures ran. isRunning by itself is never that proof.
        let exactBirthAbsent = process == nil || (birth != nil && Self.birth(process!.processIdentifier) != birth)
        guard pool.activeCount == 0, exactBirthAbsent else {
            XCTFail("Owned recovery fixture closure is unconfirmed; artifacts retained")
            return
        }
        try? FileManager.default.removeItem(at: root)
    }

    private static func birth(_ pid: Int32) -> String? {
        var info = kinfo_proc(), length = MemoryLayout<kinfo_proc>.size
        var mib: [Int32] = [CTL_KERN, KERN_PROC, KERN_PROC_PID, pid]
        let status = mib.withUnsafeMutableBufferPointer { sysctl($0.baseAddress, UInt32($0.count), &info, &length, nil, 0) }
        guard status == 0, length == MemoryLayout<kinfo_proc>.size else { return nil }
        let start = info.kp_proc.p_un.__p_starttime
        return "\(start.tv_sec).\(start.tv_usec)"
    }
}
