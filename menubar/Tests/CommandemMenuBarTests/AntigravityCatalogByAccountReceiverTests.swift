import XCTest
@testable import CommandemMenuBar

/// RED receiver: a fake CLI whose answer depends on --account. Only API that
/// existed before the fix is used, so these fail on the old code for the
/// right reason (one shared list) rather than for a missing symbol.
@MainActor
final class AntigravityCatalogByAccountReceiverTests: XCTestCase {
    private var root: URL!
    private var shim = ""

    override func setUpWithError() throws {
        root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        let path = root.appendingPathComponent("commandem")
        let decl = #"{"schema_version":1,"catalog":[{"id":"antigravity","label":"x","models":{"static":[],"effort_levels":[],"discover_cmd":["model","--agent","antigravity","--json"]}}]}"#
        func wire(_ m: [String]) -> String {
            let list = m.map { "\"\($0)\"" }.joined(separator: ",")
            let labels = m.map { "\"\($0)\":\"\($0) label\"" }.joined(separator: ",")
            return #"{"agent":"antigravity","catalog_status":"available","models":[\#(list)],"model_labels":{\#(labels)},"catalog_text":"t"}"#
        }
        try """
        #!/bin/sh
        case "$*" in
          "clis --catalog --json") printf '%s\\n' '\(decl)' ;;
          "account --agent antigravity --json list") printf '%s\\n' '{"accounts":[{"name":"default","managed":false},{"name":"agy-paid","managed":true}]}' ;;
          *"--account agy-paid"*) printf '%s\\n' '\(wire(["agy-a", "agy-b", "agy-c"]))' ;;
          *) printf '%s\\n' '\(wire(["agy-a", "agy-b"]))' ;;
        esac
        """.write(to: path, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: path.path)
        shim = path.path
    }
    override func tearDown() {
        // The catalogue is a process-wide singleton: leave nothing for the next test.
        ChatProviderModels.markAntigravityCatalogUnavailable()
        AntigravityCatalogState.shared.forget(account: "agy-paid")
        try? FileManager.default.removeItem(at: root)
    }

    private func models(_ account: String) -> [String] {
        ChatProviderModels.baseModels(for: "antigravity", account: account)
    }

    func testChatMenuPathKeepsDefaultAndNamedCatalogsApart() async {
        ChatProviderModels.markAntigravityCatalogUnavailable()
        AntigravityCatalogState.shared.forget(account: "agy-paid")
        defer {
            ChatProviderModels.markAntigravityCatalogUnavailable()
            AntigravityCatalogState.shared.forget(account: "agy-paid")
        }
        await ChatProviderModels.refreshCatalogue(agent: "antigravity", account: "default", commandemPath: shim, force: true)
        XCTAssertEqual(models("default"), ["default", "agy-a", "agy-b"])
        await ChatProviderModels.refreshCatalogue(agent: "antigravity", account: "agy-paid", commandemPath: shim, force: true)
        XCTAssertEqual(models("agy-paid"), ["default", "agy-a", "agy-b", "agy-c"], "named profile shows its own list")
        XCTAssertEqual(models("default"), ["default", "agy-a", "agy-b"], "named response must not reach default")
    }

    func testDefaultRefreshDoesNotOverwriteANamedCatalog() async {
        ChatProviderModels.markAntigravityCatalogUnavailable()
        AntigravityCatalogState.shared.forget(account: "agy-paid")
        defer {
            ChatProviderModels.markAntigravityCatalogUnavailable()
            AntigravityCatalogState.shared.forget(account: "agy-paid")
        }
        await ChatProviderModels.refreshCatalogue(agent: "antigravity", account: "agy-paid", commandemPath: shim, force: true)
        await ChatProviderModels.refreshCatalogue(agent: "antigravity", account: "default", commandemPath: shim, force: true)
        XCTAssertEqual(models("agy-paid"), ["default", "agy-a", "agy-b", "agy-c"], "default response must not overwrite named")
        XCTAssertEqual(models("default"), ["default", "agy-a", "agy-b"])
    }

    func testSettingsAcceptancePathIsAttributedToItsProfile() async {
        ChatProviderModels.markAntigravityCatalogUnavailable()
        AntigravityCatalogState.shared.forget(account: "agy-paid")
        defer {
            ChatProviderModels.markAntigravityCatalogUnavailable()
            AntigravityCatalogState.shared.forget(account: "agy-paid")
        }
        await ChatProviderModels.refreshCatalogue(agent: "antigravity", account: "default", commandemPath: shim, force: true)
        let loaded = await AgentAccountProfiles.refreshVerified("antigravity", commandemPath: shim); XCTAssertTrue(loaded)
        let controller = AgentSetupController(
            identity: .init(provider: "antigravity", profile: "agy-paid", commandemPath: shim,
                            scopeKey: "recv", generation: 1, ownerID: "recv"),
            runner: { path, arguments, _ in
                let out = await CommandemExec.capture(commandemPath: path, arguments)
                return .init(stdout: out.output, exitCode: out.exitCode)
            })
        await controller.checkCatalog()
        XCTAssertEqual(models("agy-paid"), ["default", "agy-a", "agy-b", "agy-c"])
        XCTAssertEqual(models("default"), ["default", "agy-a", "agy-b"], "a named profile's Settings check must not replace default")
    }
}
