import AppKit
import Darwin
import XCTest
@testable import CommandemMenuBar

/// Existing API only. The real refresh entry point invokes one exact owned
/// fake Commandem. No agy/provider/auth file, sign-in, or network is used.
@MainActor
final class AntigravityAccountCatalogExistingAPIReceivingTests: XCTestCase {
    private enum Invalid: Error { case fixture(String) }
    private struct Call: Decodable { let argv: [String]; let private_environment: Bool }
    private final class Fixture {
        let root: URL
        let home: URL
        let support: URL
        let binary: URL
        let log: URL
        init() throws {
            root = FileManager.default.temporaryDirectory.appendingPathComponent("agy-account-catalog-" + UUID().uuidString)
            home = root.appendingPathComponent("home"); support = root.appendingPathComponent("support")
            binary = root.appendingPathComponent("commandem"); log = root.appendingPathComponent("calls.jsonl")
            for directory in [root, home, support] {
                try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false,
                    attributes: [.posixPermissions: 0o700])
            }
            let script = root.appendingPathComponent("fake-commandem.py")
            let python = #"""
            import json, os, sys
            argv = sys.argv[1:]
            root = os.path.dirname(os.path.realpath(__file__))
            private = (os.environ.get("HOME") == root + "/home"
                       and os.environ.get("COMMANDEM_SUPPORT_DIR") == root + "/support"
                       and all(k in {"HOME", "COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR", "PATH", "TMPDIR", "LC_CTYPE"} for k in os.environ))
            with open(root + "/calls.jsonl", "a", encoding="utf-8") as f:
                f.write(json.dumps({"argv": argv, "private_environment": private}) + "\n")
            if not private: sys.exit(78)
            if argv == ["clis", "--catalog", "--json"]:
                print(json.dumps({"schema_version": 1, "catalog": [{"id": "antigravity", "label": "Antigravity", "models": {"static": [], "discover_cmd": ["model", "--agent", "antigravity", "--json"], "effort_levels": []}}]}))
            elif argv[:4] == ["model", "--agent", "antigravity", "--json"]:
                tail = argv[4:]
                if tail not in ([], ["--account", "default"], ["--account", "work-agy"]): sys.exit(79)
                named = tail == ["--account", "work-agy"]
                model = "fixture-agy-named-model" if named else "fixture-agy-default-model"
                print(json.dumps({"agent": "antigravity", "models": [model], "model_labels": {model: "Named fixture" if named else "Default fixture"}, "catalog_status": "available", "catalog_text": model}))
            else:
                # Never run a provider, login, model turn, shell or install.
                sys.exit(79)
            """#
            try python.write(to: script, atomically: true, encoding: .utf8)
            func quote(_ value: String) -> String { "'" + value.replacingOccurrences(of: "'", with: "'\\''") + "'" }
            // The implementation receives an empty environment plus private
            // roots, even if the XCTest caller has provider variables set.
            let launcher = "#!/bin/sh\nexec /usr/bin/env -i HOME=" + quote(home.path)
                + " COMMANDEM_HOME=" + quote(support.path) + " COMMANDEM_SUPPORT_DIR=" + quote(support.path)
                + " TMPDIR=" + quote(root.path) + " PATH=/usr/bin:/bin /usr/bin/python3 -I "
                + quote(script.path) + " \"$@\"\n"
            try launcher.write(to: binary, atomically: true, encoding: .utf8)
            try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: binary.path)
        }
        func calls() throws -> [Call] {
            let data = try Data(contentsOf: log)
            return try data.split(separator: 10).map { try JSONDecoder().decode(Call.self, from: Data($0)) }
        }
        func close() { try? FileManager.default.removeItem(at: root) }
    }

    func testNamedRefreshRoutesItsAccountAndNeverBorrowsTheDefaultCatalog() async throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        let f = try Fixture(); defer { f.close() }
        defer { ChatProviderModels.markAntigravityCatalogUnavailable() }

        // Opposite control: this exact fake produces a different named model
        // when it receives the documented account argument, via the real runner.
        let direct = await CommandemExec.capture(commandemPath: f.binary.path,
            ["model", "--agent", "antigravity", "--json", "--account", "work-agy"], timeout: 2)
        guard direct.ok, direct.output.contains("fixture-agy-named-model"),
              !direct.output.contains("fixture-agy-default-model") else {
            throw Invalid.fixture("AGY_CATALOG_INSTRUMENT_INVALID: named opposite not delivered")
        }
        await ChatProviderModels.refreshCatalogue(agent: "antigravity", account: "default",
            commandemPath: f.binary.path, force: true)
        guard ChatProviderModels.baseModels(for: "antigravity", account: "default")
                == ["default", "fixture-agy-default-model"] else {
            throw Invalid.fixture("AGY_CATALOG_INSTRUMENT_INVALID: healthy actual default refresh not delivered")
        }
        let baseline = try f.calls()
        guard baseline.count == 3, baseline.allSatisfy(\.private_environment),
              baseline[1].argv == ["clis", "--catalog", "--json"],
              baseline[2].argv.prefix(4) == ["model", "--agent", "antigravity", "--json"] else {
            throw Invalid.fixture("AGY_CATALOG_INSTRUMENT_INVALID: owned route/environment mismatch")
        }
        XCTAssertEqual(ChatProviderModels.baseModels(for: "antigravity", account: "work-agy"), ["default"],
            "AGY_CATALOG_UNFETCHED_ACCOUNT_MUST_NOT_BORROW_DEFAULT")

        await ChatProviderModels.refreshCatalogue(agent: "antigravity", account: "work-agy",
            commandemPath: f.binary.path, force: true)
        let calls = try f.calls()
        guard calls.count == 5, calls.allSatisfy(\.private_environment),
              calls[3].argv == ["clis", "--catalog", "--json"] else {
            throw Invalid.fixture("AGY_CATALOG_INSTRUMENT_INVALID: named refresh did not reach owned discovery")
        }
        XCTAssertEqual(calls[4].argv,
            ["model", "--agent", "antigravity", "--json", "--account", "work-agy"],
            "AGY_CATALOG_NAMED_REFRESH_MUST_ROUTE_SELECTED_ACCOUNT")
        XCTAssertEqual(ChatProviderModels.baseModels(for: "antigravity", account: "work-agy"),
            ["default", "fixture-agy-named-model"], "AGY_CATALOG_NAMED_RESULT_MUST_BE_ACCOUNT_BOUND")
        XCTAssertEqual(ChatProviderModels.baseModels(for: "antigravity", account: "default"),
            ["default", "fixture-agy-default-model"], "Named refresh cannot replace default account's catalog")
        XCTAssertFalse(calls.contains { $0.argv.contains("--sign-in") || $0.argv.contains("login") })
    }
}
