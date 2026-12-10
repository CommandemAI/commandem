import Foundation
import XCTest
@testable import CommandemMenuBar

/// Roadmap 778 S4 (model half): decode `setup --json` and keep the last good
/// rows, off the main thread.
final class SetupInventoryTests: XCTestCase {
    private let sample = """
    {"schema_version":1,"inventory_scope":"agents","omitted_kinds":["api"],"items":[
     {"id":"claude.anthropic.default","kind":"agent","vendor":"anthropic","profile":"default","state":"ok",
      "reason":"signed_in","billing_kind":"subscription","posture":"unknown",
      "evidence":{"probe":"claude auth status --json","free":true,"checked_at":"2026-12-09T22:00:00.123Z","last_real_use_state":"unknown"}},
     {"id":"codex.openai.work","kind":"agent","vendor":"openai","profile":"work","state":"needs_attention",
      "reason":"signed_out","billing_kind":"unknown","posture":"unknown",
      "evidence":{"probe":"codex login status","free":true,"checked_at":"2026-12-09T22:00:00Z","last_real_use_state":"unknown"},
      "fix":"commandem account --agent codex login work","future_field":{"x":1}}
    ]}
    """

    func testDecodesRowsAndIgnoresUnknownFields() throws {
        let rows = try SetupInventory.decode(Data(sample.utf8))
        XCTAssertEqual(rows.map(\.id), ["claude.anthropic.default", "codex.openai.work"])
        XCTAssertEqual(rows[0].needsYou, false)
        XCTAssertNil(rows[0].fix)
        XCTAssertNotNil(rows[0].checkedAt, "fractional-second timestamps decode")
        XCTAssertEqual(rows[1].needsYou, true)
        XCTAssertEqual(rows[1].fix, "commandem account --agent codex login work")
        XCTAssertNotNil(rows[1].checkedAt)
    }

    func testRefusesNewerSchemaAndMalformedInput() {
        XCTAssertThrowsError(try SetupInventory.decode(Data(#"{"schema_version":2,"items":[]}"#.utf8))) {
            XCTAssertEqual($0 as? SetupInventory.Failure, .newerSchema(2))
        }
        XCTAssertThrowsError(try SetupInventory.decode(Data("not json".utf8))) {
            XCTAssertEqual($0 as? SetupInventory.Failure, .malformed)
        }
    }

    private final class Calls: @unchecked Sendable {
        let lock = NSLock()
        var count = 0
        var onMain = false
        var output: String
        var exit: Int32 = 0
        init(_ output: String) { self.output = output }
        /// Synchronous so the lock and thread check are not taken from an
        /// async context.
        func record() -> (String, Int32) {
            lock.lock(); defer { lock.unlock() }
            count += 1
            if Thread.isMainThread { onMain = true }
            return (output, exit)
        }
    }

    @MainActor
    func testStoreRunsOffMainCachesAndKeepsLastGoodRows() async {
        let calls = Calls(sample)
        let store = SetupInventoryStore(ttl: 3600) { _, args, _ in
            XCTAssertEqual(args, ["setup", "--json"])
            let (output, exit) = calls.record()
            return CommandemExec.Result(ok: exit == 0, output: output, stderr: "", exitCode: exit)
        }
        XCTAssertTrue(store.rows.isEmpty, "reading rows never runs the CLI")
        XCTAssertEqual(calls.count, 0)
        let first = await store.refresh(commandemPath: "/fake/commandem")
        XCTAssertEqual(first.count, 2)
        XCTAssertFalse(calls.onMain, "setup --json must run off the main thread")
        _ = await store.refresh(commandemPath: "/fake/commandem")
        XCTAssertEqual(calls.count, 1, "a fresh cache must not rerun the CLI")

        // A failed or malformed read keeps the known-good rows and says why.
        calls.output = "garbage"
        let kept = await store.refresh(commandemPath: "/fake/commandem", force: true)
        XCTAssertEqual(kept.count, 2)
        XCTAssertEqual(store.lastError, .malformed)
        calls.output = sample; calls.exit = 1
        _ = await store.refresh(commandemPath: "/fake/commandem", force: true)
        XCTAssertEqual(store.rows.count, 2)
        XCTAssertEqual(store.lastError, .malformed)

        // No resolved CLI path: nothing runs.
        let before = calls.count
        _ = await store.refresh(commandemPath: nil, force: true)
        XCTAssertEqual(calls.count, before)
    }
}
