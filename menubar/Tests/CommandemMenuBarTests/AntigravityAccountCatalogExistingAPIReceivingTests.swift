import AppKit
import Darwin
import XCTest
@testable import CommandemMenuBar

/// Existing API only. The real refresh entry point invokes one exact owned
/// fake Commandem. No agy/provider/auth file, sign-in, or network is used.
@MainActor
final class AntigravityAccountCatalogExistingAPIReceivingTests: XCTestCase {
    private enum Invalid: Error { case fixture(String) }
    private struct Call: Decodable {
        let argv: [String]
        let private_environment: Bool
        let auth_canary_absent: Bool
    }
    private final class Fixture {
        let root: URL
        let home: URL
        let support: URL
        let binary: URL
        let log: URL
        init() throws {
            root = FileManager.default.temporaryDirectory.resolvingSymlinksInPath()
                .appendingPathComponent("agy-account-catalog-" + UUID().uuidString)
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
            home_ok = os.path.realpath(os.environ.get("HOME", "")) == root + "/home"
            support_ok = os.path.realpath(os.environ.get("COMMANDEM_SUPPORT_DIR", "")) == root + "/support"
            # These five extra SDK metadata names were observed in root's
            # exact env-i probe. No provider/auth variable is permitted.
            allowed_keys = {"HOME", "COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR", "PATH", "TMPDIR", "LC_CTYPE",
                            "CPATH", "LIBRARY_PATH", "MANPATH", "SDKROOT", "__CF_USER_TEXT_ENCODING"}
            unexpected_keys = sorted(set(os.environ) - allowed_keys)
            credential_keys = sorted(k for k in os.environ if any(word in k.upper() for word in ("TOKEN", "SECRET", "PASSWORD", "CREDENTIAL", "API_KEY", "AUTH")))
            auth_canary_absent = "GH_TOKEN" not in os.environ
            keys_ok = not unexpected_keys
            private = home_ok and support_ok and keys_ok and not credential_keys and auth_canary_absent
            with open(root + "/calls.jsonl", "a", encoding="utf-8") as f:
                f.write(json.dumps({"argv": argv, "private_environment": private,
                                   "private_home_matches": home_ok, "private_support_matches": support_ok,
                                   "allowed_environment_keys": keys_ok,
                                   "unexpected_environment_keys": unexpected_keys,
                                   "credential_environment_key_names": credential_keys,
                                   "auth_canary_absent": auth_canary_absent}) + "\n")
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
            let launcher = "#!/bin/sh\nexport GH_TOKEN=fixture-canary\nexec /usr/bin/env -i HOME=" + quote(home.path)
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
        func record(_ phase: String, result: CommandemExec.Result? = nil) throws {
            var value: [String: Any] = ["phase": phase, "root": root.path,
                "root_is_canonical": root.standardizedFileURL == root.resolvingSymlinksInPath().standardizedFileURL]
            if let result {
                value["ok"] = result.ok; value["exit_code"] = Int(result.exitCode)
                value["stdout"] = String(result.output.prefix(1024))
                value["stderr"] = String(result.stderr.prefix(1024))
                print("AGY_CATALOG_RESULT phase=\(phase) ok=\(result.ok) exit=\(result.exitCode) stdout=\(String(reflecting: String(result.output.prefix(512)))) stderr=\(String(reflecting: String(result.stderr.prefix(512))))")
            }
            let calls = (try? String(contentsOf: log, encoding: .utf8)) ?? ""
            value["bounded_owned_calls"] = String(calls.prefix(4096))
            let data = try JSONSerialization.data(withJSONObject: value, options: [.prettyPrinted, .sortedKeys])
            let receipt = root.appendingPathComponent(phase + ".json")
            try data.write(to: receipt, options: .withoutOverwriting)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: receipt.path)
            print("AGY_CATALOG_RECEIPT phase=\(phase) path=\(receipt.path) calls=\(String(reflecting: String(calls.prefix(1024))))")
        }
        func close(preserve: Bool) {
            if preserve { print("AGY_CATALOG_RETAINED root=\(root.path)") }
            else { try? FileManager.default.removeItem(at: root) }
        }
    }

    func testNamedRefreshRoutesItsAccountAndNeverBorrowsTheDefaultCatalog() async throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        AntigravityCatalogState.shared.forget(account: "work-agy")
        defer { AntigravityCatalogState.shared.forget(account: "work-agy") }
        let f = try Fixture()
        let failuresBefore = testRun?.totalFailureCount ?? 0
        var completed = false
        defer {
            let failuresAfter = testRun?.totalFailureCount ?? (failuresBefore + 1)
            f.close(preserve: !completed || failuresAfter > failuresBefore)
        }
        defer { ChatProviderModels.markAntigravityCatalogUnavailable() }

        // Opposite control: this exact fake produces a different named model
        // when it receives the documented account argument, via the real runner.
        let direct = await CommandemExec.capture(commandemPath: f.binary.path,
            ["model", "--agent", "antigravity", "--json", "--account", "work-agy"], timeout: 30)
        try f.record("direct-opposite", result: direct)
        guard direct.ok, direct.output.contains("fixture-agy-named-model"),
              !direct.output.contains("fixture-agy-default-model") else {
            throw Invalid.fixture("AGY_CATALOG_INSTRUMENT_INVALID: named opposite not delivered")
        }
        let directCalls = try f.calls()
        guard directCalls.count == 1, directCalls.allSatisfy({ $0.private_environment && $0.auth_canary_absent }) else {
            throw Invalid.fixture("AGY_CATALOG_INSTRUMENT_INVALID: private named opposite retained an auth canary")
        }
        await ChatProviderModels.refreshCatalogue(agent: "antigravity", account: "default",
            commandemPath: f.binary.path, force: true)
        try f.record("after-default-refresh")
        guard ChatProviderModels.baseModels(for: "antigravity", account: "default")
                == ["default", "fixture-agy-default-model"] else {
            throw Invalid.fixture("AGY_CATALOG_INSTRUMENT_INVALID: healthy actual default refresh not delivered")
        }
        let baseline = try f.calls()
        guard baseline.count == 3, baseline.allSatisfy({ $0.private_environment && $0.auth_canary_absent }),
              baseline[1].argv == ["clis", "--catalog", "--json"],
              baseline[2].argv.prefix(4) == ["model", "--agent", "antigravity", "--json"] else {
            throw Invalid.fixture("AGY_CATALOG_INSTRUMENT_INVALID: owned route/environment mismatch")
        }
        XCTAssertEqual(ChatProviderModels.baseModels(for: "antigravity", account: "work-agy"), ["default"],
            "AGY_CATALOG_UNFETCHED_ACCOUNT_MUST_NOT_BORROW_DEFAULT")

        await ChatProviderModels.refreshCatalogue(agent: "antigravity", account: "work-agy",
            commandemPath: f.binary.path, force: true)
        try f.record("after-named-refresh")
        let calls = try f.calls()
        guard calls.count == 5, calls.allSatisfy({ $0.private_environment && $0.auth_canary_absent }),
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
        XCTAssertTrue(calls.allSatisfy(\.auth_canary_absent), "Synthetic wrapper GH_TOKEN must be removed by actual env-i before every fake invocation")
        completed = true
    }

    func testActualExistingAPIReceiverTwiceLeavesNoNamedCatalogueAfterEachReturn() async throws {
        // Direct calls stay on this real XCTest instance/run, so the original
        // assertions and owned-fixture receipts still use XCTest's active run.
        for invocation in 1...2 {
            try await testNamedRefreshRoutesItsAccountAndNeverBorrowsTheDefaultCatalog()
            // Observe AFTER the real method's defer has run. Do not clear here:
            // that would hide the missing cleanup this repetition receives.
            XCTAssertEqual(ChatProviderModels.baseModels(for: "antigravity", account: "work-agy"),
                ["default"], "AGY_NAMED_DEFER_CLEANUP_MISSING_AFTER_RETURN invocation=\(invocation)")
        }
    }

}
