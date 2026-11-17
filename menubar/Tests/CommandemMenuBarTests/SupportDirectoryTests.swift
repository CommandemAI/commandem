import XCTest
@testable import CommandemMenuBar

final class SupportDirectoryTests: XCTestCase {
    private struct RootCases: Decodable {
        let schema_version: Int
        let cases: [RootCase]
    }

    private struct RootCase: Decodable {
        let name: String
        let environment: [String: String]
        let expected: String
    }

    private let base = URL(fileURLWithPath: "/fixture/Application Support", isDirectory: true)

    private func resolve(_ env: [String: String]) -> URL {
        CommandemSupportDir.resolve(environment: env, applicationSupport: base)
    }

    @MainActor
    func testSupportRootPrecedenceMatchesSharedGoContract() throws {
        let repository = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
        let table = try JSONDecoder().decode(RootCases.self, from: Data(contentsOf:
            repository.appendingPathComponent("contract/support-root-cases.json")))
        XCTAssertEqual(table.schema_version, 1)
        XCTAssertFalse(table.cases.isEmpty)
        let root = "/fixture/support-root-table"
        let home = root + "/home"
        let applicationSupport = URL(fileURLWithPath: home + "/Library/Application Support", isDirectory: true)
        let defaultRoot = applicationSupport.appendingPathComponent("commandem").path
        func expand(_ value: String) -> String {
            value.replacingOccurrences(of: "$ROOT", with: root)
                .replacingOccurrences(of: "$DEFAULT", with: defaultRoot)
        }
        for row in table.cases {
            var environment = ["HOME": home]
            for (key, value) in row.environment { environment[key] = expand(value) }
            let expected = expand(row.expected)
            XCTAssertEqual(CommandemSupportDir.resolve(environment: environment,
                applicationSupport: applicationSupport).path, expected, row.name + ": app resolver")
            XCTAssertEqual(PrivacyRecoveryReceiver.goSupportRoot(environment: environment, home: home),
                expected, row.name + ": recovery authority")
        }
    }

    func testNarrowSupportOverrideWinsOverBothHomeAliases() {
        XCTAssertEqual(resolve(["COMMANDEM_SUPPORT_DIR": "/fixture/narrow", "POLARIS_SUPPORT_DIR": "/fixture/legacy",
                                "COMMANDEM_HOME": "/fixture/home", "POLARIS_HOME": "/fixture/old-home"]).path, "/fixture/narrow")
        XCTAssertEqual(resolve(["POLARIS_SUPPORT_DIR": "/fixture/legacy", "COMMANDEM_HOME": "/fixture/home"]).path, "/fixture/legacy")
    }

    @MainActor
    func testSupportRootsRetainPrivatePrefixesWithoutFilesystemResolution() {
        for root in ["/private/tmp", "/private/var"] {
            let environment = ["COMMANDEM_SUPPORT_DIR": root + "/a/../."]
            XCTAssertEqual(resolve(environment).path, root)
            XCTAssertEqual(PrivacyRecoveryReceiver.goSupportRoot(environment: environment), root)
            XCTAssertEqual(PrivacyRecoveryReceiver.goSupportRoot(environment: ["HOME": root]),
                           root + "/Library/Application Support/commandem")
        }
    }

    func testBlankCanonicalValuesFallThroughLikeGoHomeOverride() {
        XCTAssertEqual(resolve(["COMMANDEM_HOME": " \n\t", "POLARIS_HOME": "/fixture/legacy-home/"]).path, "/fixture/legacy-home")
        XCTAssertEqual(resolve(["COMMANDEM_SUPPORT_DIR": " \n", "POLARIS_SUPPORT_DIR": "/fixture/legacy-support"]).path, "/fixture/legacy-support")
        XCTAssertEqual(resolve(["COMMANDEM_SUPPORT_DIR": "", "POLARIS_SUPPORT_DIR": " ", "COMMANDEM_HOME": "/fixture/home"]).path, "/fixture/home")
    }

    func testCanonicalHomeWinsAndWhitespaceIsRemoved() {
        XCTAssertEqual(resolve(["COMMANDEM_HOME": "\n /fixture/home/ \t", "POLARIS_HOME": "/fixture/old-home"]).path, "/fixture/home")
        XCTAssertEqual(resolve(["COMMANDEM_SUPPORT_DIR": "\n /fixture/support \t"]).path, "/fixture/support")
    }

    func testHomeIsNotTildeExpandedButSupportOverrideIs() {
        XCTAssertEqual(resolve(["COMMANDEM_HOME": "~/fixture"]).path, URL(fileURLWithPath: "~/fixture", isDirectory: true).path)
        XCTAssertEqual(resolve(["COMMANDEM_SUPPORT_DIR": "~/fixture"]).path,
                       URL(fileURLWithPath: NSHomeDirectory()).appendingPathComponent("fixture").path)
    }

    func testAbsentAndBlankOverridesUseOneLowercaseDefault() {
        let expected = base.appendingPathComponent("commandem").path
        XCTAssertEqual(resolve([:]).path, expected)
        XCTAssertEqual(resolve(["COMMANDEM_HOME": "\n", "POLARIS_HOME": "\t", "COMMANDEM_SUPPORT_DIR": ""]).path, expected)
    }

    func testRootOnlyHomeMatchesGoDefaultRatherThanLegacyOrRoot() {
        XCTAssertEqual(resolve(["COMMANDEM_HOME": "/", "POLARIS_HOME": "/fixture/legacy"]).path,
                       base.appendingPathComponent("commandem").path)
        XCTAssertEqual(resolve(["COMMANDEM_SUPPORT_DIR": "/"]).path, "/", "The Swift-only narrow override has its own contract.")
    }

    @MainActor
    func testStateConsumersShareTheResolvedDirectoryWithoutWriting() {
        let support = CommandemSupportDir.resolved
        XCTAssertEqual(ThemeStore.supportDir, support)
        XCTAssertEqual(InstanceGuard.supportDir, support)
        XCTAssertEqual(KillSentinel.path, support.appendingPathComponent("agents.runner.stop").path)
        XCTAssertEqual(PlanScenarioStore.defaultURL(), support.appendingPathComponent("plan-scenario.json"))
        XCTAssertEqual(IntentStatusCache.url(), support.appendingPathComponent("intent-status-summary.json"))
    }

    func testExplicitIntentTestHomeRemainsIsolated() {
        let home = URL(fileURLWithPath: "/fixture/test-home", isDirectory: true)
        XCTAssertEqual(IntentStatusCache.url(home: home).path,
                       "/fixture/test-home/Library/Application Support/commandem/intent-status-summary.json")
    }
}
