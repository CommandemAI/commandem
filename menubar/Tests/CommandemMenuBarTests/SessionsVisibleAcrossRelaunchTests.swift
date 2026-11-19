import Foundation
import Darwin
import XCTest
@testable import CommandemMenuBar

/// Mission 800, t-a917921a: "Chat sessions missing (reported in Aug, Sep and
/// Oct, three different causes): a standing regression check that every
/// project with sessions shows them after relaunch and after a workbench
/// switch."
///
/// Each prior occurrence (a stale provider resume pointer, a leaked
/// per-project proxy lock, a cross-provider history pin) was root-caused and
/// fixed separately -- there was never a standing guard asking the more
/// basic question this file asks: with real session files sitting on disk,
/// does `CommandemSessions` -- the read-only transport History actually
/// calls -- keep reporting them (a) once its in-memory cache is empty, the
/// exact state of a freshly launched app, and (b) after the window has
/// switched which project it is asking about and switched back? A workbench
/// is registered as its OWN project sharing the SAME commandem support dir
/// (`commandem workbench new` writes it directly into the SAME registry, per
/// CLAUDE.md), so this fixture puts both projects' registry entries and
/// session files under ONE COMMANDEM_HOME/one commandemPath -- the actual
/// shape of selecting a workbench in the sidebar and back, not two unrelated
/// installs.
///
/// Uses the SAME fixture-transcript technique as LocalIntegrationTests (a
/// real `commandem` CLI, pointed at a throwaway COMMANDEM_HOME holding real
/// `localchat/<encoded-dir>/*.jsonl` session files) rather than a synthetic
/// in-memory double, because the three real incidents all lived in the
/// Go<->Swift boundary or the on-disk encoding -- exactly what a pure-Swift
/// mock cannot exercise. Skips cleanly (as the sibling integration tests do)
/// when COMMANDEM_TEST_CHAT_CLI is not set, so a plain `swift test` run is
/// unaffected; `go build -o ./commandem ./cmd/commandem` then
/// `COMMANDEM_TEST_CHAT_CLI=$PWD/commandem swift test --filter
/// SessionsVisibleAcrossRelaunchTests` runs it for real.
final class SessionsVisibleAcrossRelaunchTests: XCTestCase {

    /// One shared COMMANDEM_HOME registering BOTH `base` and `workbench` as
    /// ordinary projects (as two real workbenches would be), each with its
    /// own real `localchat/<encoded-dir>/*.jsonl` session file. Returns one
    /// `commandemPath` shim both projects are queried through.
    private func makeSharedFixture(cli: String, root: URL,
                                  projects: [(name: String, sessionID: String, firstLine: String)])
        throws -> String {
        let state = root.appendingPathComponent("state")
        let registry = state.appendingPathComponent("projects")
        try FileManager.default.createDirectory(at: registry, withIntermediateDirectories: true)

        for p in projects {
            let workingDir = root.appendingPathComponent("work-" + p.name)
            try FileManager.default.createDirectory(at: workingDir, withIntermediateDirectories: true)
            let pathJSON = String(data: try JSONSerialization.data(
                withJSONObject: workingDir.path, options: [.fragmentsAllowed, .withoutEscapingSlashes]),
                encoding: .utf8)!
            try "name = \"\(p.name)\"\nworking_dir = \(pathJSON)\n".write(
                to: registry.appendingPathComponent("\(p.name).toml"),
                atomically: true, encoding: .utf8)

            // Mirror localchat.encodeDir's filepath.EvalSymlinks (the same
            // /var vs /private/var mismatch LocalIntegrationTests documents).
            let canonical = workingDir.path.withCString { raw -> String in
                guard let resolved = realpath(raw, nil) else { return workingDir.path }
                defer { free(resolved) }
                return String(cString: resolved)
            }
            let encoded = canonical.replacingOccurrences(of: "/", with: "-")
            let historyDir = state.appendingPathComponent("localchat/" + encoded)
            try FileManager.default.createDirectory(at: historyDir, withIntermediateDirectories: true)
            let history = [
                #"{"role":"user","text":"\#(p.firstLine)","ts":"2026-09-14T12:00:00Z"}"#,
                #"{"role":"assistant","text":"fixture reply","ts":"2026-09-14T12:00:02Z"}"#,
            ].joined(separator: "\n") + "\n"
            try history.write(to: historyDir.appendingPathComponent("\(p.sessionID).jsonl"),
                              atomically: true, encoding: .utf8)
        }

        let shim = root.appendingPathComponent("fixture-commandem")
        let quote: (String) -> String = { "'" + $0.replacingOccurrences(of: "'", with: "'\\''") + "'" }
        try """
        #!/bin/sh
        export COMMANDEM_HOME=\(quote(state.path))
        export COMMANDEM_SUPPORT_DIR=\(quote(state.path))
        exec \(quote(cli)) "$@"
        """.write(to: shim, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: shim.path)
        return shim.path
    }

    func testSessionsSurviveAnEmptyCacheAndAWorkbenchSwitchAndBack() async throws {
        guard let cli = ProcessInfo.processInfo.environment["COMMANDEM_TEST_CHAT_CLI"],
              FileManager.default.isExecutableFile(atPath: cli) else {
            throw XCTSkip("Build commandem and set COMMANDEM_TEST_CHAT_CLI to test the desktop/Go boundary")
        }
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("sessions-visible-" + UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: root) }

        let base = "sessions-base-" + UUID().uuidString
        let workbench = "sessions-workbench-" + UUID().uuidString
        let commandemPath = try makeSharedFixture(cli: cli, root: root, projects: [
            (base, "base-session", "base project prompt"),
            (workbench, "workbench-session", "workbench project prompt"),
        ])

        // (1) Fresh fetch: the session on disk must show up at all.
        let firstLoadResult = await CommandemSessions.list(
            commandemPath: commandemPath, project: base, agent: "local")
        let firstLoad = try XCTUnwrap(firstLoadResult)
        XCTAssertEqual(firstLoad.map(\.id), ["base-session"],
                       "a project with a real session file on disk must list it")

        // (2) "Relaunch": a freshly launched app has NO warm cache. A second
        // session is written to disk here, BEFORE the invalidate+refetch --
        // so this step actually DISCRIMINATES a real cache-clear-and-reread
        // from a lucky cache hit of unchanged data (the two are
        // indistinguishable if the fixture never changes between fetches,
        // which would make this step prove nothing). Invalidate explicitly
        // (CommandemSessions.cache is a process-lifetime singleton -- the
        // test cannot literally kill-and-relaunch -- so emptying its entry
        // for this key is the honest model of cold start) and confirm BOTH
        // sessions are now visible: the warm freshWindow (60s) would
        // otherwise still be holding the stale one-session answer.
        let historyDir = root.appendingPathComponent("state/localchat")
        let baseHistoryDir = try XCTUnwrap(
            try FileManager.default.contentsOfDirectory(at: historyDir, includingPropertiesForKeys: nil)
                .first { $0.lastPathComponent.hasSuffix("work-" + base) })
        try """
        {"role":"user","text":"a second base session, written after relaunch","ts":"2026-09-15T09:00:00Z"}
        {"role":"assistant","text":"fixture reply 2","ts":"2026-09-15T09:00:02Z"}
        """.write(to: baseHistoryDir.appendingPathComponent("base-session-2.jsonl"),
                  atomically: true, encoding: .utf8)
        CommandemSessions.invalidate(commandemPath: commandemPath, project: base, agent: "local")
        let afterRelaunchResult = await CommandemSessions.list(
            commandemPath: commandemPath, project: base, agent: "local")
        let afterRelaunch = try XCTUnwrap(afterRelaunchResult)
        XCTAssertEqual(Set(afterRelaunch.map(\.id)), Set(["base-session", "base-session-2"]),
                       "a session written since the last fetch must appear once the cache that "
                       + "predates it is gone -- an empty-cache miss must re-read disk, not keep "
                       + "serving the stale pre-relaunch answer")

        // (3) Workbench switch: ask for the workbench project's sessions
        // (what selecting it in the sidebar does), THEN switch back to base --
        // through the SAME commandemPath/registry, as a real workbench
        // selection would. Both projects' own sessions must remain correct
        // and non-empty: neither leaking into the other's cache key (which
        // is keyed on project name, not just commandemPath) nor going empty
        // because a different project was queried in between.
        let workbenchLoadResult = await CommandemSessions.list(
            commandemPath: commandemPath, project: workbench, agent: "local")
        let workbenchLoad = try XCTUnwrap(workbenchLoadResult)
        XCTAssertEqual(workbenchLoad.map(\.id), ["workbench-session"],
                       "the workbench project's own session must be visible when it is selected")

        let backToBaseResult = await CommandemSessions.list(
            commandemPath: commandemPath, project: base, agent: "local")
        let backToBase = try XCTUnwrap(backToBaseResult)
        XCTAssertEqual(Set(backToBase.map(\.id)), Set(["base-session", "base-session-2"]),
                       "switching back to the base project must show ITS sessions, not the "
                       + "workbench's, and not an empty list")
        XCTAssertTrue(backToBase.contains { $0.displayTitle == "base project prompt" },
                       "the content, not just the id, must match the base project's own fixture")

        // historyInventory is what HistoryPaneView actually calls (it merges
        // every provider); confirm the same two invariants hold through that
        // real call path, not just the single-provider `list` primitive.
        let baseInventory = await CommandemSessions.historyInventory(
            commandemPath: commandemPath, project: base)
        XCTAssertEqual(Set(baseInventory.sessions.map(\.id)), Set(["base-session", "base-session-2"]))
        let workbenchInventory = await CommandemSessions.historyInventory(
            commandemPath: commandemPath, project: workbench)
        XCTAssertEqual(workbenchInventory.sessions.map(\.id), ["workbench-session"])
    }
}
