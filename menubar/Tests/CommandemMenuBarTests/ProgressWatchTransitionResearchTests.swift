import CryptoKit
import Foundation
import XCTest
@testable import CommandemMenuBar

/// Opt-in study. Actual private ProgressWatch tick, queue adapter and
/// completion emitter; explicitly derived executing predecessors. No start(),
/// App, model, provider, OS notification, or observed provider transition.
@MainActor
final class ProgressWatchTransitionResearchTests: XCTestCase {
    private struct Call: Codable {
        let argv: [String]
        var stdout: String
        var stderr: String
        var exit: Int32
    }
    private struct Saved: Decodable { let calls: [Call] }
    private struct Frame: Codable {
        let ordinal: Int
        let provenance: String
        let reply: Call
    }
    private struct Invocation: Decodable {
        let ordinal: Int
        let argv: [String]
        let matched: Bool
        let stdout_sha256: String
        let stderr_sha256: String
        let exit: Int32
    }
    private final class Memory {
        let values: [String: Int] = [AutoContinuePrefs.progressCadenceKey: 0]
        var cadence: Int { values[AutoContinuePrefs.progressCadenceKey]! }
    }
    private final class Requests: @unchecked Sendable {
        private let lock = NSLock()
        private var values: [NotificationManager.PostRequest] = []
        func append(_ request: NotificationManager.PostRequest) {
            lock.lock(); defer { lock.unlock() }; values.append(request)
        }
        var all: [NotificationManager.PostRequest] {
            lock.lock(); defer { lock.unlock() }; return values
        }
    }
    @MainActor
    private final class Fixture {
        let root: URL
        let executable: URL
        let sources: URL
        let requests = Requests()
        let memory = Memory()
        private(set) var seen: Set<String> = []
        private var ordinal = 0

        init() throws {
            let env = ProcessInfo.processInfo.environment
            guard env["COMMANDEM_PROGRESS_WATCH_RESEARCH"] == "1" else {
                throw XCTSkip("explicit private progress transition research only")
            }
            guard env["COMMANDEM_SNAPSHOT"] == "1", env["COMMANDEM_PRIVATE_DEMO"] == "1",
                  let source = env["COMMANDEM_RECEIPT_RESEARCH_OUTPUT"],
                  let destination = env["COMMANDEM_PROGRESS_WATCH_OUTPUT"],
                  FileManager.default.isExecutableFile(atPath: "/usr/bin/python3") else {
                throw NSError(domain: "ProgressWatchResearch", code: 1,
                              userInfo: [NSLocalizedDescriptionKey: "missing isolated caller contract"])
            }
            sources = URL(fileURLWithPath: source)
            let directory = URL(fileURLWithPath: destination).appendingPathComponent("case-" + UUID().uuidString)
            root = directory
            try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true,
                                                    attributes: [.posixPermissions: 0o700])
            let script = directory.appendingPathComponent("replay.py")
            executable = script
            try Data(Self.replay.utf8).write(to: script)
            try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: script.path)
        }

        func saved(_ relative: String, phase: String) throws -> Call {
            let bytes = try Data(contentsOf: sources.appendingPathComponent(relative))
            let saved = try JSONDecoder().decode(Saved.self, from: bytes)
            let call = try XCTUnwrap(saved.calls.first { $0.argv == ["queue", "--json"] })
            XCTAssertEqual(call.exit, 0)
            let rows = try XCTUnwrap(ProgressWatch.decodeRuns(call.stdout))
            XCTAssertEqual(rows.count, 1)
            XCTAssertEqual(rows.first?.project, "ReceiptFixture")
            XCTAssertEqual(rows.first?.phase, phase)
            // Retain exact source-call bytes, not only the final replay frame.
            try JSONEncoder().encode(call).write(to: root.appendingPathComponent("source-call.json"))
            try FileManager.default.setAttributes([.posixPermissions: 0o600],
                ofItemAtPath: root.appendingPathComponent("source-call.json").path)
            return call
        }

        func predecessor(_ terminal: Call, phase: String = "executing") throws -> Call {
            var value = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(terminal.stdout.utf8)) as? [String: Any])
            var runs = try XCTUnwrap(value["runs"] as? [[String: Any]])
            XCTAssertEqual(runs.count, 1)
            runs[0]["phase"] = phase
            // Explicit source-derived state, never an observed in-flight queue.
            runs[0].removeValue(forKey: "ended_at")
            runs[0].removeValue(forKey: "reason")
            runs[0].removeValue(forKey: "err")
            value["runs"] = runs
            var result = terminal
            result.stdout = String(decoding: try JSONSerialization.data(withJSONObject: value, options: [.sortedKeys]), as: UTF8.self)
            return result
        }

        func tick(_ reply: Call, provenance: String) async throws {
            ordinal += 1
            let frame = Frame(ordinal: ordinal, provenance: provenance, reply: reply)
            let bytes = try JSONEncoder().encode(frame)
            for name in [String(format: "frame-%02d.json", ordinal), "current.json"] {
                let url = root.appendingPathComponent(name)
                try bytes.write(to: url, options: .atomic)
                try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: url.path)
            }
            // This DEBUG entry calls the ACTUAL private tick and restores the
            // process globals afterward. The returned state belongs to fixture.
            seen = try await ProgressWatch.researchCompletionTick(
                commandemPath: executable.path, known: seen, cadenceMinutes: memory.cadence)
            let journal = try String(contentsOf: root.appendingPathComponent("calls.jsonl"), encoding: .utf8)
            let rows = try journal.split(separator: "\n").map {
                try JSONDecoder().decode(Invocation.self, from: Data($0.utf8))
            }
            XCTAssertEqual(rows.count, ordinal, "exactly one capture per tick")
            let row = try XCTUnwrap(rows.first { $0.ordinal == ordinal })
            XCTAssertEqual(row.argv, ["queue", "--json"])
            XCTAssertTrue(row.matched)
            XCTAssertEqual(row.stdout_sha256, Self.hash(reply.stdout))
            XCTAssertEqual(row.stderr_sha256, Self.hash(reply.stderr))
            XCTAssertEqual(row.exit, reply.exit)
        }

        static func hash(_ value: String) -> String {
            SHA256.hash(data: Data(value.utf8)).map { String(format: "%02x", $0) }.joined()
        }
        private static let replay = #"""
        #!/usr/bin/python3
        import hashlib, json, os, pathlib, sys
        root = pathlib.Path(__file__).resolve().parent
        frame = json.loads((root / "current.json").read_text())
        matched = sys.argv[1:] == ["queue", "--json"]
        reply = frame["reply"] if matched else {"stdout":"", "stderr":"undeclared replay argv", "exit":78}
        out, err = reply["stdout"].encode(), reply["stderr"].encode()
        row = {"ordinal":frame["ordinal"], "argv":sys.argv[1:], "matched":matched,
               "stdout_sha256":hashlib.sha256(out).hexdigest(), "stderr_sha256":hashlib.sha256(err).hexdigest(), "exit":reply["exit"]}
        fd = os.open(root / "calls.jsonl", os.O_WRONLY | os.O_CREAT | os.O_APPEND, 0o600)
        try: os.write(fd, (json.dumps(row, separators=(",",":")) + "\n").encode())
        finally: os.close(fd)
        os.write(1, out)
        os.write(2, err)
        sys.exit(reply["exit"])
        """#
    }

    private func run(_ body: (Fixture) async throws -> Void) async throws {
        guard NotificationManager.postInterceptor == nil else {
            throw NSError(domain: "ProgressWatchResearch", code: 2,
                          userInfo: [NSLocalizedDescriptionKey: "producer trap already owned"])
        }
        let fixture = try Fixture()
        // Actual tick/emit may resume off main. Capture a lock-backed value
        // before installing the nonisolated interceptor; do not access an
        // actor-isolated fixture property from the callback.
        let requests = fixture.requests
        NotificationManager.postInterceptor = { requests.append($0) }
        defer { NotificationManager.postInterceptor = nil }
        try await body(fixture)
        // Producer-intent evidence. No content or OS observer is involved.
        try JSONEncoder().encode(fixture.requests.all.map {
            ["kind": $0.kind.rawValue, "title": $0.title, "body": $0.body,
             "destination": $0.destination ?? "", "project": $0.project ?? ""]
        }).write(to: fixture.root.appendingPathComponent("producer-requests.json"))
        try FileManager.default.setAttributes([.posixPermissions: 0o600],
            ofItemAtPath: fixture.root.appendingPathComponent("producer-requests.json").path)
    }

    private func assertRequest(_ f: Fixture, phase: String, file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertEqual(f.requests.all.count, 1, file: file, line: line)
        let actual = f.requests.all.first
        XCTAssertEqual(actual?.kind, .run, file: file, line: line)
        XCTAssertEqual(actual?.title, "Agent run finished", file: file, line: line)
        XCTAssertEqual(actual?.body, "ReceiptFixture agent run finished (\(phase))", file: file, line: line)
        XCTAssertEqual(actual?.project, "ReceiptFixture", file: file, line: line)
        XCTAssertEqual(actual?.destination, NotificationDestination.run, file: file, line: line)
    }

    func testHealthyNeedsObservedInFlightAndDoesNotRepeat() async throws {
        try await run { f in
            let terminal = try f.saved("provider-pilot/healthy.json", phase: "done")
            let runID = try XCTUnwrap(ProgressWatch.decodeRuns(terminal.stdout)?.first?.run_id)
            try await f.tick(terminal, provenance: "actual Go healthy terminal queue; startup without observed predecessor")
            XCTAssertTrue(f.requests.all.isEmpty)
            XCTAssertTrue(f.seen.isEmpty)
            try await f.tick(f.predecessor(terminal), provenance: "explicit executing predecessor derivative")
            XCTAssertEqual(f.seen, Set([runID]))
            XCTAssertTrue(f.requests.all.isEmpty)
            try await f.tick(terminal, provenance: "actual Go healthy terminal queue after observed derivative")
            assertRequest(f, phase: "done")
            XCTAssertTrue(f.seen.isEmpty)
            try await f.tick(terminal, provenance: "same actual terminal queue repeated")
            assertRequest(f, phase: "done")
        }
    }

    func testActualIsErrorQueueFailureEmitsOnceAfterPredecessor() async throws {
        try await run { f in
            let terminal = try f.saved("provider-pilot/is-error.json", phase: "failed")
            let runID = try XCTUnwrap(ProgressWatch.decodeRuns(terminal.stdout)?.first?.run_id)
            try await f.tick(f.predecessor(terminal), provenance: "explicit executing predecessor derivative for actual is-error failure")
            XCTAssertEqual(f.seen, Set([runID])); XCTAssertTrue(f.requests.all.isEmpty)
            try await f.tick(terminal, provenance: "actual Go is-error terminal queue; phase is failed")
            assertRequest(f, phase: "failed"); XCTAssertTrue(f.seen.isEmpty)
            try await f.tick(terminal, provenance: "same actual is-error terminal queue repeated")
            assertRequest(f, phase: "failed")
        }
    }

    func testActualProviderDeathQueueFailureEmitsOnceAfterPredecessor() async throws {
        try await run { f in
            let terminal = try f.saved("additional-provider-faults/provider-death.json", phase: "failed")
            let runID = try XCTUnwrap(ProgressWatch.decodeRuns(terminal.stdout)?.first?.run_id)
            try await f.tick(f.predecessor(terminal), provenance: "explicit executing predecessor derivative for actual provider-death failure")
            XCTAssertEqual(f.seen, Set([runID])); XCTAssertTrue(f.requests.all.isEmpty)
            try await f.tick(terminal, provenance: "actual Go provider-death terminal queue; phase is failed")
            assertRequest(f, phase: "failed"); XCTAssertTrue(f.seen.isEmpty)
            try await f.tick(terminal, provenance: "same actual provider-death terminal queue repeated")
            assertRequest(f, phase: "failed")
        }
    }

    func testKilledOppositionTraversesTickWithoutRequest() async throws {
        try await run { f in
            let source = try f.saved("provider-pilot/healthy.json", phase: "done")
            let runID = try XCTUnwrap(ProgressWatch.decodeRuns(source.stdout)?.first?.run_id)
            try await f.tick(f.predecessor(source), provenance: "explicit executing predecessor derivative")
            XCTAssertEqual(f.seen, Set([runID])); XCTAssertTrue(f.requests.all.isEmpty)
            try await f.tick(f.predecessor(source, phase: "killed"), provenance: "explicit killed phase opposition; not an actual Go kill observation")
            XCTAssertTrue(f.requests.all.isEmpty)
            XCTAssertTrue(f.seen.isEmpty)
        }
    }
}
