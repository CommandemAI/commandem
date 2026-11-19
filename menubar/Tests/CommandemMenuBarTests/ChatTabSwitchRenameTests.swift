import XCTest
@testable import CommandemMenuBar

final class ChatTabSwitchRenameTests: XCTestCase {
    private final class Calls: @unchecked Sendable {
        private let lock = NSLock()
        private var stored: [[String]] = []
        func add(_ args: [String]) { lock.lock(); stored.append(args); lock.unlock() }
        var all: [[String]] { lock.lock(); defer { lock.unlock() }; return stored }
    }

    private func target(_ agent: String) -> OpenChatTabName {
        OpenChatTabName(project: "P", preferenceKey: "P\u{1}tab:a", agent: agent, commandemPath: "/bin/commandem")
    }

    func testFirstSightingNeverCallsGoAndAChangeCallsItOnce() async {
        let calls = Calls()
        let reader = ChatTabNameReader(capture: { _, args, _ in
            calls.add(args)
            return ChatTabNameReader.CaptureResult(ok: true, output: "{}")
        })
        let registrar = ChatTabNameRegistrar(reader: reader)
        await registrar.switchIfChanged(target("codex"))
        await registrar.switchIfChanged(target("codex"))
        XCTAssertTrue(calls.all.isEmpty, "first sight and an unchanged agent report nothing")
        await registrar.switchIfChanged(target("claude"))
        XCTAssertEqual(calls.all, [["announce", "name", "switch", "P", "P\u{1}tab:a", "claude"]])
        await registrar.switchIfChanged(target("claude"))
        XCTAssertEqual(calls.all.count, 1, "the same agent again reports nothing")
        await registrar.switchIfChanged(target("codex"))
        XCTAssertEqual(calls.all.count, 2, "switching back reports again")
    }

    func testTabsAreTrackedIndependently() async {
        let registrar = ChatTabNameRegistrar(reader: ChatTabNameReader(capture: { _, _, _ in
            ChatTabNameReader.CaptureResult(ok: true, output: "{}") }))
        let a = target("codex")
        let b = OpenChatTabName(project: "P", preferenceKey: "P\u{1}tab:b", agent: "codex", commandemPath: "/bin/commandem")
        _ = await registrar.agentChanged(a)
        _ = await registrar.agentChanged(b)
        let changedA = await registrar.agentChanged(target("claude"))
        let sameB = await registrar.agentChanged(b)
        XCTAssertTrue(changedA)
        XCTAssertFalse(sameB)
    }

    // A switch inside the debounce window must still be reported: the first
    // sighting is recorded up front, and only the final agent is compared.
    func testSwitchInsideTheDebounceWindowIsStillReported() async {
        let calls = Calls()
        let registrar = ChatTabNameRegistrar(reader: ChatTabNameReader(capture: { _, args, _ in
            calls.add(args)
            return ChatTabNameReader.CaptureResult(ok: true, output: "{}")
        }))
        await registrar.observe([target("codex")])
        await registrar.observe([target("claude")])   // the next task's observe changes nothing
        await registrar.switchIfChanged(target("claude"))
        XCTAssertEqual(calls.all.count, 1)
        XCTAssertEqual(calls.all.first?.last, "claude")
    }

    func testRapidSwitchesBackToTheStartReportNothing() async {
        let calls = Calls()
        let registrar = ChatTabNameRegistrar(reader: ChatTabNameReader(capture: { _, args, _ in
            calls.add(args)
            return ChatTabNameReader.CaptureResult(ok: true, output: "{}")
        }))
        await registrar.observe([target("codex")])
        await registrar.switchIfChanged(target("codex"))
        XCTAssertTrue(calls.all.isEmpty)
    }
}
