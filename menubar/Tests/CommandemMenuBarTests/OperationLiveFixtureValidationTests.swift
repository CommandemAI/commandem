import CryptoKit
import Foundation
import XCTest
@testable import CommandemMenuBar

#if DEBUG
/// Pure explicit-input validation controls. No global environment/prefs/App.
final class OperationLiveFixtureValidationTests: XCTestCase {
    private struct Fixture {
        let root: URL
        var env: [String: String]
        var info: [String: Any]
        let id: String
        func validate() throws -> OperationLiveFixture.Configuration {
            try OperationLiveFixture.Configuration.validate(environment: env, bundleID: id,
                bundlePath: root.appendingPathComponent("OperationLiveFixture.app").path,
                info: info, foundationHome: env["HOME"]!, foundationTemporary: env["TMPDIR"]!)
        }
    }
    private func withFixture(_ body: (Fixture) throws -> Void) throws {
        let nonce = UUID().uuidString.replacingOccurrences(of: "-", with: "").lowercased()
        let root = URL(fileURLWithPath: "/private/tmp/commandem-operation-live-" + nonce)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        defer { try? FileManager.default.removeItem(at: root) }
        func child(_ relative: String) -> URL { root.appendingPathComponent(relative) }
        for relative in ["home", "tmp", "go", "go/projects", "swift-support", "providers", "providers/codex",
                         "providers/claude", "bin", "workspace", "captures", "receipts", "OperationLiveFixture.app",
                         "OperationLiveFixture.app/Contents", "OperationLiveFixture.app/Contents/MacOS"] {
            try FileManager.default.createDirectory(at: child(relative), withIntermediateDirectories: false,
                                                   attributes: [.posixPermissions: 0o700])
        }
        func file(_ relative: String, _ bytes: Data, mode: Int = 0o600) throws {
            try bytes.write(to: child(relative), options: .withoutOverwriting)
            try FileManager.default.setAttributes([.posixPermissions: mode], ofItemAtPath: child(relative).path)
        }
        // Dummy bytes are never executed: these controls exercise refusal/pins.
        let binary = Data("unexecuted validation bytes\n".utf8)
        let pin = SHA256.hash(data: binary).map { String(format: "%02x", $0) }.joined()
        for relative in ["bin/commandem", "bin/commandem-real", "OperationLiveFixture.app/Contents/MacOS/OperationLiveFixture"] {
            try file(relative, binary, mode: 0o700)
        }
        try file("go/agents.runner.stop", Data("stop\n".utf8)); try file("receipts/argv.jsonl", Data())
        let seed = "name = \"CedarFixture\"\nworking_dir = \"\(child("workspace").path)\"\nforge = \"none\"\n\n[op]\nmissions = [\"m-0000000a\", \"m-0000000b\"]\n\n[[mission]]\nid = \"m-0000000a\"\ntitle = \"Preview first fixture Mission\"\nstatus = \"now\"\n\n[[mission]]\nid = \"m-0000000b\"\ntitle = \"Preview second fixture Mission\"\nstatus = \"next\"\n"
        try file("go/projects/CedarFixture.toml", Data(seed.utf8)); try file("workspace/commandem.toml", Data(seed.utf8))
        let info: [String: Any] = ["CFBundleIdentifier": OperationLiveFixture.bundlePrefix + nonce,
            "CFBundleExecutable": "OperationLiveFixture", "CFBundlePackageType": "APPL", "OperationLiveFixtureNonce": nonce]
        try file("OperationLiveFixture.app/Contents/Info.plist",
                 PropertyListSerialization.data(fromPropertyList: info, format: .xml, options: 0))
        var env = ["PATH": "/usr/bin:/bin", "COMMANDEM_NO_DOTENV": "1", "COMMANDEM_SOAK": "1",
            "COMMANDEM_OPERATION_PLAN_ONLY": "1", "COMMANDEM_RENDER_NO_NOTIFY": "1",
            "COMMANDEM_OPERATION_LIVE_ROOT": root.path, "COMMANDEM_OPERATION_LIVE_NONCE": nonce,
            "COMMANDEM_OPERATION_LIVE_CLI_SHA256": pin, "COMMANDEM_OPERATION_LIVE_BACKEND_SHA256": pin,
            "COMMANDEM_OPERATION_LIVE_APP_SHA256": pin]
        for (key, relative) in [("HOME", "home"), ("CFFIXED_USER_HOME", "home"), ("TMPDIR", "tmp"),
                                ("COMMANDEM_HOME", "go"), ("COMMANDEM_SUPPORT_DIR", "swift-support"),
                                ("CODEX_HOME", "providers/codex"), ("CLAUDE_CONFIG_DIR", "providers/claude"),
                                ("COMMANDEM_LIVE_SNAPSHOT", "captures")] { env[key] = child(relative).path }
        try body(Fixture(root: root, env: env, info: info, id: info["CFBundleIdentifier"] as! String))
    }
    func testHealthyExplicitInputsAdmitUnexecutedPrivateFixture() throws {
        try withFixture { fixture in
            let admitted = try fixture.validate()
            XCTAssertEqual(admitted.expectedRefs, ["CedarFixture@m-0000000a", "CedarFixture@m-0000000b"])
            XCTAssertNotEqual(admitted.cli, admitted.backend)
        }
    }
    func testNegativeInputsRefuseThroughSameValidator() throws {
        for control in ["legacy", "home", "pin", "handlers", "provider", "operations", "symlink", "mode"] {
            try withFixture { original in
                var f = original
                switch control {
                case "legacy": f.env["POLARIS_HOME"] = "/unadmitted"
                case "home": f.env["HOME"] = "/unadmitted"
                case "pin": f.env["COMMANDEM_OPERATION_LIVE_CLI_SHA256"] = String(repeating: "0", count: 64)
                case "handlers": f.info["CFBundleURLTypes"] = []
                case "provider": try Data("unexecuted".utf8).write(to: f.root.appendingPathComponent("providers/codex/auth.json"))
                case "operations": try FileManager.default.createDirectory(at: f.root.appendingPathComponent("go/operations"), withIntermediateDirectories: false)
                case "symlink":
                    let cli = f.root.appendingPathComponent("bin/commandem")
                    try FileManager.default.removeItem(at: cli)
                    try FileManager.default.createSymbolicLink(at: cli, withDestinationURL: f.root.appendingPathComponent("bin/commandem-real"))
                default: try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: f.root.path)
                }
                XCTAssertThrowsError(try f.validate(), "negative control \(control) must refuse")
            }
        }
    }
}
#endif
