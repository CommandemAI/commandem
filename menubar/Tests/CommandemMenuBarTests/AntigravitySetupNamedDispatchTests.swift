import XCTest
@testable import CommandemMenuBar

/// The real controller dispatch with a fake runner: a named profile's model
/// check must reach the runner with --account NAME; default is unchanged; a
/// profile the registry no longer lists is refused before any subprocess.
@MainActor
final class AntigravitySetupNamedDispatchTests: XCTestCase {
    private var root: URL!
    private var shimPath = ""

    private func writeShim(accounts: [String]) throws {
        let list = accounts.map { "{\"name\":\"\($0)\",\"managed\":\($0 != "default")}" }.joined(separator: ",")
        try """
        #!/bin/sh
        printf '%s\\n' '{"accounts":[\(list)]}'
        """.write(toFile: shimPath, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: shimPath)
    }

    override func setUpWithError() throws {
        root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        shimPath = root.appendingPathComponent("commandem").path
    }
    override func tearDown() {
        ChatProviderModels.markAntigravityCatalogUnavailable()
        AntigravityCatalogState.shared.forget(account: "synthetic-paid")
        try? FileManager.default.removeItem(at: root)
    }

    private func wire(_ models: [String]) -> String {
        let object: [String: Any] = ["agent": "antigravity", "catalog_status": "available", "models": models,
            "model_labels": Dictionary(uniqueKeysWithValues: models.map { ($0, $0 + " label") }),
            "catalog_text": models.joined(separator: "\n")]
        return String(decoding: try! JSONSerialization.data(withJSONObject: object), as: UTF8.self)
    }

    private func controller(_ profile: String, calls: @escaping (([String]) -> Void), reply: String) -> AgentSetupController {
        AgentSetupController(
            identity: .init(provider: "antigravity", profile: profile, commandemPath: "/synthetic/commandem",
                            scopeKey: "named-dispatch", generation: 1, ownerID: "named-dispatch"),
            runner: { _, arguments, _ in calls(arguments); return .init(stdout: reply, exitCode: 0) })
    }

    func testNamedProfileReachesTheRunnerWithItsAccountAndDefaultIsUntouched() async throws {
        try writeShim(accounts: ["default", "synthetic-paid"])
        let loaded = await AgentAccountProfiles.refreshVerified("antigravity", commandemPath: shimPath); XCTAssertTrue(loaded)
        XCTAssertTrue(ChatProviderModels.acceptAntigravityCatalog(Data(wire(["default-only"]).utf8)))
        var seen: [[String]] = []
        await controller("synthetic-paid", calls: { seen.append($0) }, reply: wire(["named-only"])).checkCatalog()
        XCTAssertEqual(seen, [["model", "--agent", "antigravity", "--json", "--account", "synthetic-paid"]])
        XCTAssertEqual(ChatProviderModels.antigravityCatalog.models(for: "synthetic-paid"), ["named-only"])
        XCTAssertEqual(ChatProviderModels.antigravityCatalog.models, ["default-only"])
    }

    func testDefaultDispatchHasNoAccountFlag() async {
        var seen: [[String]] = []
        await controller("default", calls: { seen.append($0) }, reply: wire(["d"])).checkCatalog()
        XCTAssertEqual(seen, [["model", "--agent", "antigravity", "--json"]])
    }

    func testUnknownOrForgottenProfileIsRefusedBeforeTheRunner() async throws {
        try writeShim(accounts: ["default"])
        let loaded = await AgentAccountProfiles.refreshVerified("antigravity", commandemPath: shimPath); XCTAssertTrue(loaded)
        var seen: [[String]] = []
        let ghost = controller("synthetic-paid", calls: { seen.append($0) }, reply: wire(["x"]))
        await ghost.checkCatalog()
        XCTAssertTrue(seen.isEmpty, "a profile the registry does not list never reaches the runner")
        XCTAssertEqual(ChatProviderModels.antigravityCatalog.models(for: "synthetic-paid"), [])
        // Malformed names stay refused as before.
        await controller("bad name", calls: { seen.append($0) }, reply: wire(["x"])).checkCatalog()
        XCTAssertTrue(seen.isEmpty)
    }
}
