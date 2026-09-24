import SwiftTerm
import XCTest
@testable import CommandemMenuBar

// Mission 276-sibling: in-app cloud-session dispatch (no external Terminal.app).
final class CloudDispatchTests: XCTestCase {

    private var dir: URL!

    override func setUp() {
        super.setUp()
        dir = URL(fileURLWithPath: NSTemporaryDirectory())
            .appendingPathComponent("cloud-\(UUID().uuidString)", isDirectory: true)
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        CloudDispatchLog.pathOverride = dir.appendingPathComponent("cloud_sessions.jsonl")
    }

    override func tearDown() {
        CloudDispatchLog.pathOverride = nil
        try? FileManager.default.removeItem(at: dir)
        super.tearDown()
    }

    /// The exact bytes captured 2026-09-24 from a real `claude --cloud` run
    /// under a bare `pty.fork()` (docs: the probe that validated no
    /// Terminal.app is needed). Fed through a REAL Terminal emulator, not a
    /// hand-rolled ANSI strip -- proves the resolved-screen-text approach
    /// against the actual escape sequences claude emits, not a synthetic
    /// approximation of them.
    private static let realProbeBytes: [UInt8] = {
        var s: String = "\u{1B}7\u{1B}[r\u{1B}8\u{1B}[?25h\u{1B}[?25l\u{1B}[?2004h\u{1B}[?2031h\u{1B}[?1004h"
        s += "\u{1B}[>0q\u{1B}[?u\u{1B}[c\u{1B}[>4m\u{1B}[<u\u{1B}[?1004l\u{1B}[?2031l\u{1B}[?2004l"
        s += "Created cloud session: PTY validation probe\r\n"
        s += "View: https://claude.ai/code/session_015DTRg5Mu6SykzcdmhnGC4R?from=cli&m=0\r\n"
        s += "Resume with: claude --teleport session_015DTRg5Mu6SykzcdmhnGC4R\r\n"
        s += "\u{1B}[?1006l\u{1B}[?1003l\u{1B}[?1002l\u{1B}[?1000l"
        return Array(s.utf8)
    }()

    private func resolvedScreenText(_ bytes: [UInt8]) -> String {
        let term = Terminal(delegate: NoopTerminalDelegate(), options: TerminalOptions(cols: 200, rows: 400))
        term.feed(buffer: bytes[...])
        return term.getText(start: Position(col: 0, row: 0),
                            end: Position(col: term.cols - 1, row: term.rows - 1))
    }

    func testParsesTheRealCapturedProbeOutput() {
        let screen = resolvedScreenText(Self.realProbeBytes)
        let parsed = CloudDispatchParse.parse(screenText: screen)
        XCTAssertEqual(parsed?.title, "PTY validation probe")
        XCTAssertEqual(parsed?.url, "https://claude.ai/code/session_015DTRg5Mu6SykzcdmhnGC4R?from=cli&m=0")
        XCTAssertEqual(parsed?.sessionID, "session_015DTRg5Mu6SykzcdmhnGC4R")
    }

    func testParseFailsCleanlyOnOrdinaryOutputNoFalsePositive() {
        XCTAssertNil(CloudDispatchParse.parse(screenText: "Just thinking...\nWorking on it\n"))
        XCTAssertNil(CloudDispatchParse.parse(screenText: ""))
    }

    func testParseRequiresAllThreeFields() {
        // Title without the other two lines -- e.g. an error before the
        // session actually provisioned -- must not be reported as success.
        XCTAssertNil(CloudDispatchParse.parse(screenText: "Created cloud session: Orphan title\n"))
    }

    func testOutcomeLineCarriesTheFieldSetAndTruncatesTheTaskPreview() throws {
        let longTask = String(repeating: "x", count: 500)
        let o = CloudDispatchOutcome(project: "Commandem", task: longTask, status: "created",
                                     title: "T", url: "https://claude.ai/code/session_x",
                                     sessionID: "session_x", durationS: 4.2)
        let obj = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(o.line().utf8)) as? [String: Any])
        XCTAssertEqual(obj["project"] as? String, "Commandem")
        XCTAssertEqual(obj["status"] as? String, "created")
        XCTAssertEqual(obj["title"] as? String, "T")
        XCTAssertEqual(obj["session_id"] as? String, "session_x")
        XCTAssertEqual((obj["task_preview"] as? String)?.count, 200,
                       "the log is a record of what was dispatched, not a transcript")
    }

    func testLogAppendAndReadRoundTrips() {
        let a = CloudDispatchOutcome(project: "Commandem", task: "fix X", status: "created",
                                     title: "A", url: "u1", sessionID: "s1")
        let b = CloudDispatchOutcome(project: "Commandem", task: "fix Y", status: "error",
                                     error: "claude not found")
        CloudDispatchLog.append(a)
        CloudDispatchLog.append(b)
        let read = CloudDispatchLog.read()
        XCTAssertEqual(read.map(\.status), ["created", "error"])
        XCTAssertEqual(read.last?.error, "claude not found")
    }

    /// Manual, opt-in, real spend: exercises the ACTUAL integration
    /// (LocalProcess spawn, __resolve-claude-bin, HeadlessTerminal, live
    /// claude.ai provisioning) end to end, not just the pure parsing logic
    /// above. Skipped unless COMMANDEM_LIVE_CLOUD_TEST=1 -- never runs in a
    /// normal `swiftpm.sh test` pass or CI, the same discipline as
    /// COMMANDEM_SOAK/COMMANDEM_LIVE_SNAPSHOT.
    @MainActor
    func testLiveDispatchCreatesARealSession() async throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_LIVE_CLOUD_TEST"] != nil,
                          "opt-in only (spends real cloud session credits)")
        let commandemPath = ProcessInfo.processInfo.environment["COMMANDEM_BIN"] ?? "/opt/homebrew/bin/commandem"
        let cwd = ProcessInfo.processInfo.environment["COMMANDEM_LIVE_CLOUD_CWD"]
            ?? FileManager.default.currentDirectoryPath
        let outcome = try await withCheckedThrowingContinuation { (cont: CheckedContinuation<CloudDispatchOutcome, Error>) in
            CloudDispatcher.dispatch(
                project: "CloudDispatchTests-live", workingDir: cwd,
                task: "In-app dispatch integration test (CloudDispatchTests.testLiveDispatchCreatesARealSession). " +
                      "Reply with exactly the word PROBE_OK and stop. Do not read or edit any files.",
                commandemPath: commandemPath
            ) { cont.resume(returning: $0) }
        }
        XCTAssertEqual(outcome.status, "created", "outcome: \(outcome)")
        XCTAssertNotNil(outcome.url)
        XCTAssertNotNil(outcome.session_id)
        print("LIVE DISPATCH RESULT: \(outcome.line())")
    }

    func testLogFileIsPrivate() {
        CloudDispatchLog.append(CloudDispatchOutcome(project: "P", task: "t", status: "created"))
        let attrs = try? FileManager.default.attributesOfItem(atPath: CloudDispatchLog.url.path)
        // Only asserted on the create-new-file path (matches the
        // AutoContinueOutcomeLog precedent: perms are set there, not on append).
        if let perms = attrs?[.posixPermissions] as? NSNumber {
            XCTAssertEqual(perms.uint16Value & 0o077, 0)
        }
    }
}

private final class NoopTerminalDelegate: TerminalDelegate {
    func send(source: Terminal, data: ArraySlice<UInt8>) {}
    func showCursor(source: Terminal) {}
    func hideCursor(source: Terminal) {}
    func sizeChanged(source: Terminal) {}
    func setTerminalTitle(source: Terminal, title: String) {}
    func setTerminalIconTitle(source: Terminal, title: String) {}
    func windowCommand(source: Terminal, command: Terminal.WindowManipulationCommand) -> [UInt8]? { nil }
}
