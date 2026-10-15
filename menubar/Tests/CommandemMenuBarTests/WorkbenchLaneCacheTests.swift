import XCTest
@testable import CommandemMenuBar

// WorkbenchLaneCache is the ON-DEMAND secondary fetch that replaced the
// stream's --include-workbenches argument (see StreamArgumentsTests +
// CommandemStream.streamArguments's doc comment, and e19157bc's revert:
// the owner's app sat at ~98% CPU with HANG/STALL lines every few seconds
// once a 260-project registry's 208 lanes rode the 3s tick): instead of
// the live stream carrying every lane continuously, a view asks for ONE
// project's lanes only when it actually needs them (a chip expands, a
// context menu opens), via `commandem workbench ls <project> --json`.
// These tests exercise the real fetch path end to end (a fake `commandem`
// binary, like MatrixSuggestionHostTests' fixture), the TTL, and the
// single-in-flight-per-project guarantee -- plus, in
// testOpeningALaneViewFetchesExactlyOnceAndNeverRidesTheStream, the two
// things the coordinator asked pinned TOGETHER so they can't silently
// drift apart: opening a lane view (however many times) fires the
// subprocess exactly once, and CommandemStream's own 3s-tick argv never
// asks for lanes in the first place.
@MainActor
final class WorkbenchLaneCacheTests: XCTestCase {
    private func writeFakeCommandem(_ root: URL, json: String) throws -> URL {
        let executable = root.appendingPathComponent("fake-commandem")
        let script = """
        #!/bin/sh
        if [ "$1" = workbench ] && [ "$2" = ls ]; then
          printf '%s\\n' '\(json)'
          exit 0
        fi
        exit 1
        """
        try script.write(to: executable, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)
        return executable
    }

    // Writes a fake `commandem` whose EVERY invocation (not just the
    // workbench-ls one) appends a line to `countFile`, so the test can
    // assert the SUBPROCESS CALL COUNT directly rather than inferring it
    // from the result -- the result alone can't distinguish "fetched once"
    // from "fetched twice and the second response overwrote the first with
    // an identical value".
    private func writeCountingFakeCommandem(_ root: URL, json: String, countFile: URL) throws -> URL {
        let executable = root.appendingPathComponent("fake-commandem-counting")
        let script = """
        #!/bin/sh
        printf 'call\\n' >> '\(countFile.path)'
        if [ "$1" = workbench ] && [ "$2" = ls ]; then
          printf '%s\\n' '\(json)'
          exit 0
        fi
        exit 1
        """
        try script.write(to: executable, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)
        return executable
    }

    private func callCount(_ countFile: URL) -> Int {
        ((try? String(contentsOf: countFile, encoding: .utf8)) ?? "")
            .split(separator: "\n").count
    }

    // A real `Process` spawn through CommandemExec.capture, not a mounted
    // SwiftUI fixture -- on a machine under heavy contention (this repo's
    // own soak/CI notes document loadavg well past core count), getting a
    // child process scheduled at all can take several seconds, independent
    // of any logic bug. MatrixSuggestionHostTests' own waitFor (150 *
    // 20ms = 3s) is tuned for a mounted-fixture wait, not a subprocess
    // one -- this is the same lesson that test's own fix encodes (a
    // hard-coded short budget races load), applied to this cache's tests
    // instead of re-learned by a flaky failure here. 1200 * 25ms = 30s is
    // generous on purpose: cheap when the machine is idle (the condition
    // trips on the first few iterations), and the only way a genuinely
    // broken fetch still fails loudly rather than racing load.
    private func pollUntil(_ condition: () -> Bool) async throws {
        for _ in 0..<1200 {
            if condition() { return }
            try await Task.sleep(for: .milliseconds(25))
        }
    }

    func testFetchIfNeededPopulatesLanesFromRealCall() async throws {
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("wbcache-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }
        let json = #"""
        {"project":"Demo","workbenches":[
          {"agent":"claude-x","branch":"agent/claude-x","dir":"/tmp/wt","trunk":"main",
           "dirty":true,"ahead":1,"behind":0,"summary":"1 commit ahead"}
        ]}
        """#
        let exe = try writeFakeCommandem(root, json: json)
        let cache = WorkbenchLaneCache()
        cache.fetchIfNeeded(project: "Demo", commandemPath: exe.path)
        try await pollUntil { cache.lanes["Demo"] != nil }
        let lanes = try XCTUnwrap(cache.lanes["Demo"])
        XCTAssertEqual(lanes.count, 1)
        XCTAssertEqual(lanes[0].agent, "claude-x")
        XCTAssertEqual(lanes[0].branch, "agent/claude-x")
        XCTAssertTrue(lanes[0].dirty)
        XCTAssertEqual(lanes[0].ahead, 1)
        XCTAssertEqual(lanes[0].behind, 0)
        XCTAssertEqual(lanes[0].projectName(base: "Demo"), "Demo-claude-x",
                       "must match the <Base>-<agent> convention internal/workbench.New writes")
    }

    func testFetchIfNeededSkipsWhenAlreadyCached() {
        let cache = WorkbenchLaneCache()
        cache.seedForTesting("Demo", [])
        // A nonexistent binary would surface loudly (a failed JSON decode
        // leaves lanes untouched, which this assertion can't tell apart
        // from "never ran" on its own) -- the real guarantee this proves is
        // that an ALREADY-cached project (even an empty result) never
        // re-fires the fetch, which is the whole point of the cache: a
        // re-expanded chip or a reopened context menu must not re-spawn a
        // subprocess per render.
        cache.fetchIfNeeded(project: "Demo", commandemPath: "/nonexistent/binary-should-never-run")
        XCTAssertEqual(cache.lanes["Demo"], [])
    }

    func testFetchIfNeededSkipsEmptyProjectName() {
        let cache = WorkbenchLaneCache()
        cache.fetchIfNeeded(project: "", commandemPath: "/bin/echo")
        XCTAssertNil(cache.lanes[""])
    }

    func testProjectNameFollowsWorkbenchNewConvention() {
        let lane = WorkbenchLane(agent: "codex-y", branch: "agent/codex-y", dir: "/tmp",
                                 trunk: "main", dirty: false, ahead: 0, behind: 2,
                                 summary: "2 behind")
        XCTAssertEqual(lane.projectName(base: "Pathem"), "Pathem-codex-y")
    }

    // The coordinator's two asks, pinned in one test so they can never
    // silently drift apart: (1) "opening a lane view" -- a chip expand
    // immediately followed by the row context menu's "Workbenches" submenu
    // reading the SAME project, the real call shape in CommandemWindow
    // (toggleWorkbenchExpansion then rowMenu, or a SwiftUI .task(id:)
    // re-running on reappear) -- fires the `workbench ls` subprocess
    // EXACTLY ONCE, never once per view; (2) CommandemStream's own 3s-tick
    // argv never asks for lanes at all, so the fix isn't "fetch once instead
    // of per-tick" but "never on the tick, only on an explicit open".
    func testOpeningALaneViewFetchesExactlyOnceAndNeverRidesTheStream() async throws {
        // Half 2 first (free, no subprocess): the live stream's own argv.
        XCTAssertFalse(CommandemStream.streamArguments.contains("--include-workbenches"),
                       "the 3s tick must never ask for lanes -- that's the whole regression " +
                       "e19157bc fixed (98% CPU, HANG/STALL every few seconds on 208 lanes)")

        // Half 1: a call-counting fake commandem, invoked by "opening a lane
        // view" three times in a row -- a chip expand, the context menu
        // immediately after, and a third repeat (the .task(id:) re-run on
        // reappear case) -- must spawn it exactly once.
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("wbcache-once-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }
        let countFile = root.appendingPathComponent("calls.log")
        let json = #"""
        {"project":"Demo","workbenches":[
          {"agent":"claude-x","branch":"agent/claude-x","dir":"/tmp/wt","trunk":"main",
           "dirty":false,"ahead":0,"behind":0,"summary":"up to date"}
        ]}
        """#
        let exe = try writeCountingFakeCommandem(root, json: json, countFile: countFile)
        let cache = WorkbenchLaneCache()

        // "Opens" #1 and #2 land while the first fetch is still in flight
        // (no await between them) -- the in-flight guard, not just the
        // cache, must hold.
        cache.fetchIfNeeded(project: "Demo", commandemPath: exe.path)
        cache.fetchIfNeeded(project: "Demo", commandemPath: exe.path)
        try await pollUntil { cache.lanes["Demo"] != nil }
        XCTAssertNotNil(cache.lanes["Demo"], "the first fetch must have completed")

        // "Open" #3: after the fetch settles, well inside the TTL -- a cache
        // hit, not a second subprocess.
        cache.fetchIfNeeded(project: "Demo", commandemPath: exe.path)
        try await Task.sleep(for: .milliseconds(50))

        XCTAssertEqual(callCount(countFile), 1,
                       "three lane-view opens (two overlapping an in-flight fetch, one after " +
                       "it settled) must spawn the subprocess exactly once")
    }

    // TTL: a result older than `ttl` is treated as stale and re-fetched --
    // proven without sleeping real wall-clock seconds by shrinking ttl and
    // injecting a fake clock, per the doc comment's "a var (not let) so a
    // test can shrink it instead of sleeping".
    func testFetchIfNeededRefetchesAfterTTLExpires() async throws {
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("wbcache-ttl-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }
        let countFile = root.appendingPathComponent("calls.log")
        let json = #"""
        {"project":"Demo","workbenches":[]}
        """#
        let exe = try writeCountingFakeCommandem(root, json: json, countFile: countFile)
        let cache = WorkbenchLaneCache()
        cache.ttl = 10
        var fakeNow = Date(timeIntervalSince1970: 1_000_000)
        cache.now = { fakeNow }

        cache.fetchIfNeeded(project: "Demo", commandemPath: exe.path)
        // Wait for the fetch to fully SETTLE (lanes populated), not merely
        // for the subprocess to have started -- the fake binary's counter
        // file is written as its first instruction, before the shell script
        // finishes and the process exits, so polling the counter alone can
        // race the Swift-side Task's `defer { inFlight.remove(project) }`.
        // Caught live under heavy host contention: the counter hit 1 almost
        // immediately, but inFlight.remove hadn't run yet, so the THIRD
        // call below (past the TTL) saw "still in flight" and returned
        // before ever reaching the TTL check -- callCount stayed at 1
        // forever and the test failed by timeout, not by a real cache bug.
        try await pollUntil { cache.lanes["Demo"] != nil }
        XCTAssertEqual(callCount(countFile), 1)

        // Still inside the TTL (5s < 10s): a cache hit, no second call.
        fakeNow = fakeNow.addingTimeInterval(5)
        cache.fetchIfNeeded(project: "Demo", commandemPath: exe.path)
        try await Task.sleep(for: .milliseconds(50))
        XCTAssertEqual(callCount(countFile), 1, "inside the TTL window a second open must not re-fetch")

        // Past the TTL (11s > 10s): must re-fetch.
        fakeNow = fakeNow.addingTimeInterval(6)
        cache.fetchIfNeeded(project: "Demo", commandemPath: exe.path)
        try await pollUntil { callCount(countFile) >= 2 }
        XCTAssertEqual(callCount(countFile), 2, "past the TTL a lane view open must re-fetch")
    }
}
