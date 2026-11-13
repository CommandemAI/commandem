import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class LocalModelRecoveryTests: XCTestCase {
    private func quote(_ value: String) -> String { "'" + value.replacingOccurrences(of: "'", with: "'\\''") + "'" }

    func testTryUsesStdinAndKeepsModelLiteral() async throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("local-try-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }
        let binary = root.appendingPathComponent("fake-cli")
        let args = root.appendingPathComponent("args")
        let input = root.appendingPathComponent("input")
        try """
        #!/bin/sh
        printf '%s\\n' "$@" > \(quote(args.path))
        cat > \(quote(input.path))
        printf '%s\\n' '{"model":"--literal-model","reply":"synthetic reply","latency_secs":0.25}'
        """.write(to: binary, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: binary.path)
        let prompt = "synthetic-stdin-canary\nsecond line"
        let result = await LocalModelTryGrade.tryModel("--literal-model", prompt: prompt, commandemPath: binary.path)
        switch result {
        case .success(let value): XCTAssertEqual(value.reply, "synthetic reply")
        case .failure(let error): XCTFail(error.message)
        }
        XCTAssertEqual(try String(contentsOf: args, encoding: .utf8), "model\n--try\n-\n--json\n--\n--literal-model\n")
        XCTAssertEqual(try String(contentsOf: input, encoding: .utf8), prompt)
    }

    func testFailedCLIUsesErrorChannel() async throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("local-try-error-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }
        let binary = root.appendingPathComponent("fake-cli")
        try "#!/bin/sh\nprintf '%s\\n' 'synthetic refusal' >&2\nexit 7\n".write(to: binary, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: binary.path)
        let result = await LocalModelTryGrade.grade("fixture", commandemPath: binary.path)
        switch result {
        case .success: XCTFail("failed child produced a successful grade")
        case .failure(let error): XCTAssertEqual(error.message, "synthetic refusal")
        }
    }

    func testOptionalCatalogFieldsAndRemoteEstimateRemainSelectable() throws {
        let old = Data(#"{"state":"ready","models":["old"],"evidence":[{"model":"old","tier":"medium","tier_source":"inferred","conformance":"unmeasured","use":"unmeasured"}]}"#.utf8)
        let legacy = try XCTUnwrap(ChatProviderModels.decodeLocalWire(old)?.evidence.first)
        XCTAssertNil(legacy.paramB)
        XCTAssertFalse(legacy.isDefault)
        let wire = Data(#"{"server":"https://server.invalid/v1","state":"ready","models":["fixture:70b-q4_K_M"],"evidence":[{"model":"fixture:70b-q4_K_M","tier":"high","tier_source":"inferred","conformance":"unmeasured","use":"unmeasured","param_b":70,"quant":"q4_k_m","ram_fit":"exceeds","est_weights_gb":43.5}]}"#.utf8)
        let saved = ChatProviderModels.localCatalog
        let overlay = UserDefaults.standard.object(forKey: AgentModelPreferences.key)
        defer {
            ChatProviderModels.installLocalCatalogFixture(saved)
            if let overlay { UserDefaults.standard.set(overlay, forKey: AgentModelPreferences.key) }
            else { UserDefaults.standard.removeObject(forKey: AgentModelPreferences.key) }
        }
        UserDefaults.standard.removeObject(forKey: AgentModelPreferences.key)
        let catalog = try XCTUnwrap(ChatProviderModels.decodeLocalWire(wire))
        ChatProviderModels.installLocalCatalogFixture(catalog)
        XCTAssertEqual(catalog.evidence.first?.sizeCaption, "70B · q4_k_m")
        let host = NSHostingView(rootView: ChatProviderPicker(agent: .constant("local"), model: .constant("default"), commandemPath: nil))
        host.frame = NSRect(x: 0, y: 0, width: 700, height: 90)
        host.layoutSubtreeIfNeeded()
        func descendants(_ view: NSView) -> [NSView] { [view] + view.subviews.flatMap(descendants) }
        let button = try XCTUnwrap(descendants(host).compactMap { $0 as? NSButton }.first { $0.accessibilityLabel()?.hasPrefix("Model:") == true })
        let coordinator = try XCTUnwrap(button.target as? DeferredMenu.Coordinator)
        let item = try XCTUnwrap(coordinator.items().first { $0.title.contains("fixture:70b") })
        XCTAssertFalse(item.disabled, "this client's RAM estimate cannot disable a remote server model")
        XCTAssertNotNil(item.action)
        XCTAssertEqual(item.symbolName, LocalModelBadge.symbolName)
    }

    func testTwoSyntheticRecoveryScreens() throws {
        // Harness code writes preferences only through HarnessPrefs.store;
        // route it to a scratch suite so the real domain is never touched.
        let suite = "LocalModelRecoveryTests.\(UUID().uuidString)"
        let scratch = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        scratch.removePersistentDomain(forName: suite)
        TestPrefsOverride.active = scratch
        defer {
            TestPrefsOverride.active = nil
            scratch.removePersistentDomain(forName: suite)
        }
        let output: URL
        if let directory = ProcessInfo.processInfo.environment["COMMANDEM_LOCAL_MODEL_CAPTURE_DIR"] {
            output = URL(fileURLWithPath: directory)
        } else {
            output = FileManager.default.temporaryDirectory.appendingPathComponent("local-model-screens-" + UUID().uuidString)
        }
        try FileManager.default.createDirectory(at: output, withIntermediateDirectories: true)
        Snapshot.renderLocalModelRecoverySamples(into: output.path)
        for file in ["local-model-actions.png", "local-role-binding.png"] {
            let image = try XCTUnwrap(NSImage(contentsOf: output.appendingPathComponent(file)))
            XCTAssertGreaterThan(image.size.width, 100)
            XCTAssertGreaterThan(image.size.height, 100)
        }
    }
}
