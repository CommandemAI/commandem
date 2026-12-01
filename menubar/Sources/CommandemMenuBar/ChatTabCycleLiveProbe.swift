import AppKit
import SwiftUI

/// Real-window verification of Option+Tab chat-tab cycling (the bug commit
/// 56303e0d describes: "pressing Option+Tab created a new chat tab instead
/// of cycling"). Delivers one real keyDown through `NSApp.sendEvent` -- the
/// SAME technique that commit's own root-cause investigation used ("Drove a
/// real NSEvent through NSApp.sendEvent against the actual composer
/// NSTextView type and recorded which selector AppKit invoked") -- against
/// the isolated fixture window, and reads the verdict from real
/// `ChatTabStore` state: did the tab set stay the same size and the
/// selection cycle (fixed), or did a new tab appear / did nothing happen
/// (the regression)?
///
/// No mouse movement here -- `HIDInput.keyPress` posts through ordinary
/// AppKit event dispatch, which is the level menu key-equivalent matching
/// and a text view's standard key-binding table both resolve at, unlike a
/// drag's hardware-polled `NSDraggingSession` (see HIDInput's header in
/// ChatTabDragLiveProbe.swift).
@MainActor
enum ChatTabCycleLiveProbe {
    nonisolated static let enabled: Bool = {
        let env = ProcessInfo.processInfo.environment
        return LiveSnapshot.enabled && LiveSoak.enabled
            && env["COMMANDEM_TABCYCLE_ONLY"] == "1"
            && !(env["COMMANDEM_SUPPORT_DIR"] ?? "").isEmpty
    }()

    static let project = "Tab Cycle Project"

    private enum Failure: Error {
        case blocked(String)
        var detail: String { if case .blocked(let m) = self { m } else { "" } }
    }

    private struct Verdict: Codable {
        let schema = "commandem.tabcycle-verification/1"
        var status: String
        var detail: String
        var beforeIDs: [Int]
        var beforeSelected: Int
        var afterIDs: [Int]
        var afterSelected: Int
        var createdNewTab: Bool
        var cycledForward: Bool
        let interaction = "A real Option+Tab keyDown/keyUp delivered via NSApp.sendEvent (see HIDInput.keyPress)."
        let limitations = [
            "Runs an isolated throwaway app process (own support dir, defaults domain, bundle id); never the already-running /Applications/Commandem.app.",
            "No live provider process; composer focus is not independently established before the keypress -- the event is delivered to the key window, which is where the menu's key-equivalent match is resolved regardless of first-responder focus.",
        ]
    }

    static func run(model: CommandemModel) async {
        guard enabled, let directory = LiveSnapshot.dir else { return }
        let output = URL(fileURLWithPath: directory, isDirectory: true)
        do {
            try FileManager.default.createDirectory(at: output, withIntermediateDirectories: true)
            try seedProjects(model: model)
            await settle(1)
            guard let window = mainWindow() else { throw Failure.blocked("No fixture document window.") }
            for extra in NSApp.windows where extra !== window && isMainShaped(extra) { extra.close() }
            window.requestFocus(.makeKeyAndOrderFront, because: "tab-cycle-probe")
            NSApp.requestActivation(because: "tab-cycle-probe")
            await settle(0.5)

            try await command("tabCycleFixture:setup", model: model)
            await settle(0.8)
            capture("tabcycle-01-setup")

            let before = try await record(model: model)
            guard before.ids == [0, 1, 2], before.selected == 1 else {
                throw Failure.blocked("Fixture setup did not produce ids [0,1,2] selected 1 "
                    + "(got ids=\(before.ids) selected=\(before.selected)).")
            }

            log("Delivering a real Option+Tab keyDown to the key window (no mouse movement for this check).")
            HIDInput.keyPress(keyCode: 48, characters: "\t", modifiers: [.option], in: window)

            await settle(0.8)
            capture("tabcycle-02-after-optiontab")
            let after = try await record(model: model)

            let createdNewTab = after.ids.count > before.ids.count
            // ids [0,1,2], selected 1 -> next in display order is id 2.
            let cycledForward = after.ids == before.ids && after.selected == 2

            let status: String
            let detail: String
            if cycledForward {
                status = "PASS"
                detail = "Option+Tab cycled the selected chat tab from \(before.selected) to "
                    + "\(after.selected) with the tab set unchanged (\(after.ids))."
            } else if createdNewTab {
                status = "FAIL"
                detail = "Option+Tab added a new chat tab instead of cycling: ids \(before.ids) -> "
                    + "\(after.ids). This reproduces the owner-reported regression."
            } else {
                status = "FAIL"
                detail = "Option+Tab neither cycled the selection nor added a tab: ids "
                    + "\(before.ids) -> \(after.ids), selected \(before.selected) -> \(after.selected)."
            }

            try write(Verdict(status: status, detail: detail, beforeIDs: before.ids, beforeSelected: before.selected,
                afterIDs: after.ids, afterSelected: after.selected,
                createdNewTab: createdNewTab, cycledForward: cycledForward),
                to: output.appendingPathComponent("tabcycle-verification.json"))
            log("\(status): \(detail); evidence: \(output.path)")
            exit(status == "PASS" ? 0 : 1)
        } catch {
            let failure = error as? Failure ?? .blocked("Harness error: \(error.localizedDescription)")
            try? write(Verdict(status: "BLOCKED", detail: failure.detail, beforeIDs: [], beforeSelected: -1,
                afterIDs: [], afterSelected: -1, createdNewTab: false, cycledForward: false),
                to: output.appendingPathComponent("tabcycle-verification.json"))
            log("BLOCKED: \(failure.detail); evidence: \(output.path)")
            exit(2)
        }
    }

    // MARK: - Fixture plumbing

    private struct CycleSnapshot { let ids: [Int]; let selected: Int }

    private static func seedProjects(model: CommandemModel) throws {
        guard let support = ProcessInfo.processInfo.environment["COMMANDEM_SUPPORT_DIR"] else {
            throw Failure.blocked("The fixture support directory is unavailable.")
        }
        LiveSoak.claimTabCycleFixtureProjects()
        let fixtures = URL(fileURLWithPath: support, isDirectory: true)
            .appendingPathComponent("tabcycle-fixtures", isDirectory: true)
        let directory = fixtures.appendingPathComponent("tab-cycle", isDirectory: true)
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        try "name = \"\(project)\"\n".write(to: directory.appendingPathComponent("commandem.toml"),
                                            atomically: true, encoding: .utf8)
        let payload: [[String: Any]] = [["name": project, "working_dir": directory.path,
                                         "bucket": "active", "check_ok": true]]
        let data = try JSONSerialization.data(withJSONObject: payload)
        model.commandemPath = "/usr/bin/false"
        model.projects = try JSONDecoder().decode([CommandemProject].self, from: data)
    }

    private static func command(_ value: String, model: CommandemModel) async throws {
        model.queueWindowCommand(value, because: "tab-cycle-probe")
        for _ in 0..<80 {
            if model.pendingWindowCommand == nil { await settle(0.3); return }
            await settle(0.025)
        }
        throw Failure.blocked("The window did not consume \(value).")
    }

    private static func record(model: CommandemModel) async throws -> CycleSnapshot {
        let path = URL(fileURLWithPath: LiveSnapshot.dir!).appendingPathComponent("tabcycle-state.json")
        if FileManager.default.fileExists(atPath: path.path) { try? FileManager.default.removeItem(at: path) }
        try await command("tabCycleFixture:record", model: model)
        guard FileManager.default.fileExists(atPath: path.path),
              let data = try? Data(contentsOf: path),
              let root = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else {
            throw Failure.blocked("The window did not write a fresh tabcycle-state.json receipt.")
        }
        return CycleSnapshot(ids: (root["ids"] as? [Int]) ?? [], selected: root["selected"] as? Int ?? -1)
    }

    // MARK: - Harness plumbing (mirrors ChatTabClickLiveProbe)

    private static func mainWindow() -> NSWindow? { NSApp.windows.first(where: isMainShaped) }

    private static func isMainShaped(_ window: NSWindow) -> Bool {
        window.isVisible && !(window is NSPanel)
            && (window.contentView?.bounds.width ?? 0) > 500
            && (window.contentView?.bounds.height ?? 0) > 300
    }

    private static func capture(_ name: String) { LiveSnapshot.capture(name) }

    private static func write<T: Encodable>(_ value: T, to path: URL) throws {
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
        try encoder.encode(value).write(to: path, options: .atomic)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: path.path)
    }

    private static func settle(_ seconds: Double) async {
        try? await Task.sleep(nanoseconds: UInt64(seconds * 1_000_000_000))
    }

    private static func log(_ message: String) {
        FileHandle.standardError.write(Data("commandem-tabcycle: \(message)\n".utf8))
    }
}
