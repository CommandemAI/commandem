import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// The per-account Codex service tier control. It holds no tier logic: these
/// tests pin the CLI arguments it sends and how it reads the verb's answer.
@MainActor
final class CodexServiceTierControlTests: XCTestCase {
    private var saved: ((String?, [String]) async -> CommandemExec.Result)!

    override func setUp() {
        super.setUp()
        saved = AgentAccountProfiles.runner
    }

    override func tearDown() {
        AgentAccountProfiles.runner = saved
        super.tearDown()
    }

    private func result(_ ok: Bool, _ output: String = "", stderr: String = "") -> CommandemExec.Result {
        CommandemExec.Result(ok: ok, output: output, stderr: stderr, exitCode: ok ? 0 : 1)
    }

    func testArgumentsAreTheAccountTierVerb() {
        XCTAssertEqual(CodexServiceTier.readArguments(account: "work"),
                       ["account", "--agent", "codex", "--json", "tier", "work"])
        XCTAssertEqual(CodexServiceTier.priority.writeArguments(account: "work"),
                       ["account", "--agent", "codex", "tier", "work", "--tier", "priority"])
        XCTAssertEqual(CodexServiceTier.standard.writeArguments(account: "work").suffix(2), ["--tier", "default"])
        XCTAssertEqual(CodexServiceTier.followGlobal.writeArguments(account: "work").suffix(2), ["--tier", "clear"])
    }

    func testParseReadsTheVerbsThreeAnswersAndRejectsOthers() {
        XCTAssertEqual(CodexServiceTier.parse(#"{"agent":"codex","account":"w","tier":"priority"}"#), .priority)
        XCTAssertEqual(CodexServiceTier.parse(#"{"tier":"default"}"#), .standard)
        XCTAssertEqual(CodexServiceTier.parse(#"{"tier":"unset"}"#), .followGlobal)
        XCTAssertNil(CodexServiceTier.parse(#"{"tier":"turbo"}"#))
        XCTAssertNil(CodexServiceTier.parse("not json"))
    }

    func testFetchAndStoreGoThroughTheRunnerOnly() async {
        var calls: [[String]] = []
        AgentAccountProfiles.runner = { _, args in
            calls.append(args)
            return args.contains("--tier") ? self.result(true) : self.result(true, #"{"tier":"priority"}"#)
        }
        let (tier, why) = await CodexServiceTier.fetch(account: "work", commandemPath: "/x/commandem")
        XCTAssertEqual(tier, .priority)
        XCTAssertEqual(why, "")
        let failure = await CodexServiceTier.standard.store(account: "work", commandemPath: "/x/commandem")
        XCTAssertNil(failure)
        XCTAssertEqual(calls.count, 2)
        XCTAssertEqual(calls[1].suffix(2), ["--tier", "default"])
    }

    func testFailuresSayWhy() async {
        AgentAccountProfiles.runner = { _, _ in self.result(false, stderr: "commandem: refused inside an unattended run") }
        let (tier, why) = await CodexServiceTier.fetch(account: "work", commandemPath: nil)
        XCTAssertNil(tier)
        XCTAssertTrue(why.contains("refused inside an unattended run"), why)
        let store = await CodexServiceTier.priority.store(account: "work", commandemPath: nil)
        XCTAssertEqual(store, "commandem: refused inside an unattended run")
    }

    /// The real enabled rule: disabled while loading, saving or without a CLI,
    /// enabled once the CLI has answered. A disabled snapshot is the loading state.
    func testPickerIsEnabledOnlyAfterTheCLIAnswered() {
        let on = CodexServiceTierControl.isEnabled
        XCTAssertFalse(on(nil, false, true), "loading")
        XCTAssertFalse(on(.priority, true, true), "saving")
        XCTAssertFalse(on(.priority, false, false), "no CLI")
        XCTAssertTrue(on(.priority, false, true), "loaded")
        XCTAssertTrue(on(.followGlobal, false, true), "loaded, no override")
    }

    /// The fixture renders offscreen with no CLI call and no window.
    func testFixtureRendersWithoutRunningTheCLI() {
        AgentAccountProfiles.runner = { _, _ in XCTFail("a fixture must not run the CLI"); return self.result(false) }
        let view = ProviderAccountView(accountFixtureProvider: "codex", accounts: ["default", "work"],
                                       selected: "work", codexTier: .loaded(.priority))
        let host = NSHostingView(rootView: view)
        host.frame = NSRect(x: 0, y: 0, width: 600, height: 860)
        host.layoutSubtreeIfNeeded()
        XCTAssertGreaterThan(host.fittingSize.height, 100)
    }
}
