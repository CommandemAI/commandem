import XCTest
@testable import CommandemMenuBar

/// 2026-11-27: the agent account lists were read once at launch, so an account
/// added afterwards never reached the account menus and the owner could not
/// switch to it. Activation (and the add flow) now re-read the lists.
@MainActor
final class AgentAccountRefreshTests: XCTestCase {
    final class Fake: @unchecked Sendable {
        private let lock = NSLock()
        private var _lists: [String: [String]] = [:]
        private var _calls: [[String]] = []
        var calls: [[String]] { lock.withLock { _calls } }
        func set(_ provider: String, _ names: [String]) { lock.withLock { _lists[provider] = names } }
        func run(_ args: [String]) -> CommandemExec.Result {
            lock.lock(); defer { lock.unlock() }
            _calls.append(args)
            guard let i = args.firstIndex(of: "--agent"), i + 1 < args.count else { return fail() }
            let provider = args[i + 1]
            if args.contains("add"), let name = args.last {
                _lists[provider, default: ["default"]].append(name)
                return .init(ok: true, output: "{}", stderr: "", exitCode: 0)
            }
            let names = _lists[provider] ?? ["default"]
            let rows = names.map { #"{"name":"\#($0)","managed":\#($0 != "default")}"# }.joined(separator: ",")
            return .init(ok: true, output: #"{"accounts":[\#(rows)]}"#, stderr: "", exitCode: 0)
        }
        private func fail() -> CommandemExec.Result { .init(ok: false, output: "", stderr: "bad", exitCode: 2) }
    }

    private var savedRunner: (@MainActor (String?, [String]) async -> CommandemExec.Result)?

    override func setUp() async throws {
        savedRunner = AgentAccountProfiles.runner
        AgentAccountProfiles.installForTesting([:])
    }

    override func tearDown() async throws {
        if let savedRunner { AgentAccountProfiles.runner = savedRunner }
        AgentAccountProfiles.installForTesting([:])
    }

    private func names(_ provider: String) -> [String] { AgentAccountProfiles.accounts(for: provider).map(\.name) }

    func testAnAccountAddedAfterLaunchAppearsAfterAnActivationRefresh() async {
        let fake = Fake()
        fake.set("claude", ["default", "work"])
        AgentAccountProfiles.runner = { _, args in fake.run(args) }
        _ = await AgentAccountProfiles.refreshAll(commandemPath: "/x", now: Date(timeIntervalSince1970: 1_000))
        XCTAssertEqual(names("claude"), ["default", "work"], "the launch read")

        fake.set("claude", ["default", "work", "second"])   // added after launch, outside the app
        XCTAssertEqual(names("claude"), ["default", "work"], "nothing re-reads on its own")
        var posted: [String] = []
        let token = NotificationCenter.default.addObserver(forName: AgentAccountProfiles.didChange, object: nil, queue: .main) {
            posted.append(($0.object as? String) ?? "")
        }
        defer { NotificationCenter.default.removeObserver(token) }
        let changed = await AgentAccountProfiles.refreshAll(commandemPath: "/x", now: Date(timeIntervalSince1970: 2_000))
        XCTAssertEqual(names("claude"), ["default", "work", "second"], "the activation refresh picks the new account up")
        XCTAssertEqual(changed, ["claude"])
        XCTAssertEqual(posted, ["claude"], "open panes are told which provider changed")
    }

    func testAnUnchangedListIsQuiet() async {
        let fake = Fake()
        AgentAccountProfiles.runner = { _, args in fake.run(args) }
        _ = await AgentAccountProfiles.refreshAll(commandemPath: "/x", now: Date(timeIntervalSince1970: 1_000))
        var posted = 0
        let token = NotificationCenter.default.addObserver(forName: AgentAccountProfiles.didChange, object: nil, queue: .main) { _ in posted += 1 }
        defer { NotificationCenter.default.removeObserver(token) }
        let changed = await AgentAccountProfiles.refreshAll(commandemPath: "/x", now: Date(timeIntervalSince1970: 2_000))
        XCTAssertTrue(changed.isEmpty)
        XCTAssertEqual(posted, 0)
    }

    func testActivationRefreshIsCoalescedWithinTheMinimumInterval() async {
        let fake = Fake()
        AgentAccountProfiles.runner = { _, args in fake.run(args) }
        _ = await AgentAccountProfiles.refreshAll(commandemPath: "/x", now: Date(timeIntervalSince1970: 1_000))
        let first = fake.calls.count
        XCTAssertEqual(first, AgentAccountProfiles.supportedProviders.count, "one list call per provider")
        _ = await AgentAccountProfiles.refreshAll(commandemPath: "/x", now: Date(timeIntervalSince1970: 1_001))
        XCTAssertEqual(fake.calls.count, first, "a second activation within the interval asks nothing")
        _ = await AgentAccountProfiles.refreshAll(commandemPath: "/x", now: Date(timeIntervalSince1970: 1_005))
        XCTAssertEqual(fake.calls.count, first * 2)
    }

    func testTheAppsOwnAddFlowRefreshesRightAway() async {
        let fake = Fake()
        AgentAccountProfiles.runner = { _, args in fake.run(args) }
        _ = await AgentAccountProfiles.refreshAll(commandemPath: "/x", now: Date(timeIntervalSince1970: 1_000))
        let error = await AgentAccountProfiles.add("fresh", provider: "claude", commandemPath: "/x")
        XCTAssertNil(error)
        XCTAssertTrue(names("claude").contains("fresh"), "the add flow refreshes the cache itself")
    }

    func testAFailedReadKeepsTheKnownAccounts() async {
        let fake = Fake()
        fake.set("claude", ["default", "work"])
        AgentAccountProfiles.runner = { _, args in fake.run(args) }
        _ = await AgentAccountProfiles.refreshAll(commandemPath: "/x", now: Date(timeIntervalSince1970: 1_000))
        AgentAccountProfiles.runner = { _, _ in .init(ok: false, output: "", stderr: "offline", exitCode: 1) }
        let changed = await AgentAccountProfiles.refreshAll(commandemPath: "/x", now: Date(timeIntervalSince1970: 2_000))
        XCTAssertTrue(changed.isEmpty)
        XCTAssertEqual(names("claude"), ["default", "work"], "an activation with the CLI unreachable never empties the menu")
    }

    /// The hook must stay in the existing didBecomeActive observer and off any
    /// view body: it only schedules a task.
    func testTheActivationObserverCallsTheRefresh() throws {
        let source = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar/CommandemApp.swift")
        let text = try String(contentsOf: source, encoding: .utf8)
        let observer = try XCTUnwrap(text.range(of: "NSApplication.didBecomeActiveNotification"))
        let after = String(text[observer.upperBound...].prefix(400))
        XCTAssertTrue(after.contains("refreshAgentAccountsOnActivation(model)"), after)
    }
}
