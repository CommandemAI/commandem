import AppKit
import CryptoKit
import Darwin
import Foundation
import SwiftUI

/// Decide before constructing CommandemApp: its stored model/AppStorage
/// properties and normal delegate already touch shared state.
@main
@MainActor
enum CommandemEntry {
    static func main() {
        HarnessPrefsIsolation.enforceAtLaunch()
        do { try SeededDemoWorkspace.admitIfRequested() }
        catch {
            let reason = (error as? SeededDemoWorkspace.Refusal)?.reason ?? "admission failed"
            FileHandle.standardError.write(Data("commandem: seeded demo workspace refused: \(reason)\n".utf8))
            exit(78)
        }
        #if DEBUG
        if SeededDemoWorkspace.context != nil,
           ProcessInfo.processInfo.environment["COMMANDEM_SEEDED_DEMO_CAPTURE"] == "1" {
            // Before constructing the scene: keep this isolated capture's own
            // windows separate. The normal app's tab/window policy is unchanged.
            NSWindow.allowsAutomaticWindowTabbing = false
        }
        #endif
        do { try OperationLiveFixture.admitBeforeNormalApplication() }
        catch {
            let reason = (error as? OperationLiveFixture.Refusal)?.reason ?? "fixture admission failed"
            FileHandle.standardError.write(Data("commandem: Operation live fixture refused: \(reason)\n".utf8))
            exit(78)
        }
        do {
            try PrivateDemoLaunch.dispatch(environment: ProcessInfo.processInfo.environment,
                                          normal: { CommandemApp.main() },
                                          privateDemo: { PrivateDemoApplication.run(config: $0) })
        } catch {
            #if DEBUG
            if let refusal = error as? AppTestDriverConfiguration.Refusal {
                FileHandle.standardError.write(Data("commandem: app test driver refused: \(refusal.rawValue)\n".utf8))
                exit(78)
            }
            #endif
            let reason = (error as? PrivateDemoConfiguration.Refusal)?.reason ?? "private contract could not be validated"
            FileHandle.standardError.write(Data("commandem: private demo refused: \(reason)\n".utf8))
            exit(78)
        }
    }
}

enum PrivateDemoLaunch {
    enum Selection { case normal, privateDemo(PrivateDemoConfiguration) }
    static func requested(_ env: [String: String] = ProcessInfo.processInfo.environment) -> Bool {
        ["COMMANDEM_PRIVATE_DEMO", "COMMANDEM_PRIVATE_DEMO_ROOT", "COMMANDEM_PRIVATE_DEMO_CLI", "COMMANDEM_PRIVATE_DEMO_CLI_SHA256",
         "POLARIS_PRIVATE_DEMO", "POLARIS_PRIVATE_DEMO_ROOT", "POLARIS_PRIVATE_DEMO_CLI", "POLARIS_PRIVATE_DEMO_CLI_SHA256"].contains { env[$0] != nil }
    }
    // Safe even before admission: a malformed request must never enable an
    // owner-home diagnostic or shared preference lookup while being refused.
    static let requestedInProcess = requested()

    static func selection(environment env: [String: String] = ProcessInfo.processInfo.environment) throws -> Selection {
        guard requested(env) else { return .normal }
        return .privateDemo(try PrivateDemoConfiguration.validate(environment: env))
    }

    /// Pure dispatch seam: negative controls prove failed admission invokes
    /// neither normal App construction nor the private window constructor.
    @MainActor
    static func dispatch(environment: [String: String], normal: () -> Void,
                         privateDemo: (PrivateDemoConfiguration) -> Void) throws {
        #if DEBUG
        if try AppTestDriverLaunch.dispatchIfRequested(environment: environment, run: {
            switch AppTestDriverConfiguration.Scenario(rawValue: $0.scenario) {
            case .snippetsAdd: exit(SnippetTestDriverScenario.run(configuration: $0))
            case .rawSettingsDone: exit(RawSettingsAppTestDriverScenario.run(configuration: $0))
            case nil: preconditionFailure("admitted driver scenario must be closed")
            }
        }) { return }
        #endif
        switch try selection(environment: environment) {
        case .normal: normal()
        case .privateDemo(let config): privateDemo(config)
        }
    }
}

struct PrivateDemoConfiguration {
    let root: URL
    let cli: URL
    var workspaces: URL { root.appendingPathComponent("workspaces", isDirectory: true) }
    var support: URL { root.appendingPathComponent("commandem", isDirectory: true) }

    struct Refusal: LocalizedError {
        let reason: String
        var errorDescription: String? { reason }
    }
    private struct Marker: Decodable { let schema_version: Int; let purpose: String }
    static func validate(environment env: [String: String], uid: uid_t = getuid()) throws -> Self {
        func refuse(_ reason: String) throws -> Never { throw Refusal(reason: reason) }
        guard env["COMMANDEM_PRIVATE_DEMO"] == "1",
              env["POLARIS_PRIVATE_DEMO"] == nil, env["POLARIS_PRIVATE_DEMO_ROOT"] == nil,
              env["POLARIS_PRIVATE_DEMO_CLI"] == nil, env["POLARIS_PRIVATE_DEMO_CLI_SHA256"] == nil,
              let path = env["COMMANDEM_PRIVATE_DEMO_ROOT"], path.hasPrefix("/"), path != "/" else {
            try refuse("an explicit canonical private-mode contract is required")
        }
        let fm = FileManager.default
        let root = URL(fileURLWithPath: path, isDirectory: true)
        guard canonicalPath(path) == path else {
            try refuse("private root must be canonical and contain no symlink")
        }
        func admit(_ url: URL, directory: Bool, permissions: Int? = nil) throws {
            let attrs = try fm.attributesOfItem(atPath: url.path)
            guard attrs[.type] as? FileAttributeType == (directory ? .typeDirectory : .typeRegular),
                  (attrs[.ownerAccountID] as? NSNumber)?.uint32Value == uid else {
                try refuse("private paths must be owned regular files or directories")
            }
            var info = stat()
            guard lstat(url.path, &info) == 0, directory || info.st_nlink == 1 else { try refuse("private files cannot be hard links") }
            if let permissions, (attrs[.posixPermissions] as? NSNumber)?.intValue != permissions {
                try refuse("private path permissions do not match the contract")
            }
            guard canonicalPath(url.path) == url.path else { try refuse("private path is a symlink") }
        }
        try admit(root, directory: true, permissions: 0o700)
        let markerURL = root.appendingPathComponent(".commandem-private-demo.json")
        try admit(markerURL, directory: false, permissions: 0o600)
        let size = (try fm.attributesOfItem(atPath: markerURL.path)[.size] as? NSNumber)?.intValue ?? -1
        guard (1...512).contains(size) else { try refuse("private marker size is invalid") }
        let bytes = try Data(contentsOf: markerURL)
        let keys = (try JSONSerialization.jsonObject(with: bytes) as? [String: Any])?.keys
        let marker = try JSONDecoder().decode(Marker.self, from: bytes)
        let text = String(decoding: bytes, as: UTF8.self)
        let schema = #""schema_version"\s*:\s*1"#
        let purpose = #""purpose"\s*:\s*"p2-private-demo""#
        let pattern = "\\A\\s*\\{\\s*(?:" + schema + "\\s*,\\s*" + purpose + "|" + purpose + "\\s*,\\s*" + schema + ")\\s*\\}\\s*\\z"
        guard Set(keys?.map { $0 } ?? []) == ["schema_version", "purpose"],
              marker.schema_version == 1, marker.purpose == "p2-private-demo",
              text.range(of: pattern, options: .regularExpression) != nil else { try refuse("private marker is invalid or duplicated") }
        // Go's runner uses the narrow support override for its brake. Admit
        // one state root for both bindings so UI and CLI cannot split it.
        for (key, child) in [("COMMANDEM_HOME", "commandem"), ("COMMANDEM_SUPPORT_DIR", "commandem"),
                             ("CODEX_HOME", "codex"), ("CLAUDE_CONFIG_DIR", "claude")] {
            let url = root.appendingPathComponent(child, isDirectory: true)
            guard env[key] == url.path else { try refuse("private directory environment does not match the root") }
            try admit(url, directory: true, permissions: 0o700)
        }
        try admit(root.appendingPathComponent("workspaces"), directory: true, permissions: 0o700)
        for child in ["claude", "codex"] {
            guard try fm.contentsOfDirectory(atPath: root.appendingPathComponent(child).path).isEmpty else {
                try refuse("private provider directories must be empty")
            }
        }
        guard env["COMMANDEM_NO_DOTENV"] == "1" else { try refuse("private mode requires dotenv disabled") }
        for key in ["POLARIS_HOME", "POLARIS_SUPPORT_DIR", "COMMANDEM_SNAPSHOT", "POLARIS_SNAPSHOT",
                    "COMMANDEM_SOAK", "POLARIS_SOAK", "COMMANDEM_LIVE_SNAPSHOT", "POLARIS_LIVE_SNAPSHOT"] {
            guard env[key] == nil else { try refuse("conflicting legacy or harness environment") }
        }
        let stop = root.appendingPathComponent("commandem/agents.runner.stop")
        try admit(stop, directory: false, permissions: 0o600)
        guard try Data(contentsOf: stop) == Data("stop\n".utf8) else { try refuse("runner must remain stopped") }
        let cli = root.appendingPathComponent("bin/commandem")
        guard env["COMMANDEM_PRIVATE_DEMO_CLI"] == cli.path else { try refuse("an exact private CLI is required") }
        try admit(root.appendingPathComponent("bin"), directory: true, permissions: 0o700)
        try admit(cli, directory: false, permissions: 0o700)
        guard fm.isExecutableFile(atPath: cli.path) else { try refuse("private CLI is not executable") }
        guard let pin = env["COMMANDEM_PRIVATE_DEMO_CLI_SHA256"], pin.count == 64,
              pin.allSatisfy({ "0123456789abcdef".contains($0) }), try digest(cli) == pin else {
            try refuse("private CLI does not match the reviewed binary pin")
        }
        // Inspect names/types only; never follow a link into owner state.
        var enumerationFailed = false
        guard let entries = fm.enumerator(at: root, includingPropertiesForKeys: [.isSymbolicLinkKey], options: [], errorHandler: { _, _ in
            enumerationFailed = true
            return false
        }) else {
            try refuse("private directory cannot be inspected")
        }
        var count = 0
        for case let url as URL in entries {
            count += 1
            guard count <= 8192 else { try refuse("private directory exceeds admission limit") }
            let attrs = try fm.attributesOfItem(atPath: url.path)
            guard [.typeDirectory, .typeRegular].contains(attrs[.type] as? FileAttributeType ?? .typeUnknown),
                  (attrs[.ownerAccountID] as? NSNumber)?.uint32Value == uid,
                  canonicalPath(url.path) == url.path else { try refuse("private directory contains an unsafe entry") }
            var info = stat()
            guard lstat(url.path, &info) == 0,
                  (attrs[.type] as? FileAttributeType) == .typeDirectory || info.st_nlink == 1 else { try refuse("private directory contains a hard link") }
        }
        guard !enumerationFailed else { try refuse("private directory inspection was incomplete") }
        return Self(root: root, cli: cli)
    }

    // Foundation may rewrite a physical /private path to its /tmp or /var
    // alias after enumeration. POSIX realpath agrees with the filesystem and
    // the private staging producer; reject every actual alias or symlink.
    static func canonicalPath(_ path: String) -> String? {
        guard let resolved = realpath(path, nil) else { return nil }
        defer { free(resolved) }
        return String(cString: resolved)
    }

    static func digest(_ url: URL) throws -> String {
        let file = try FileHandle(forReadingFrom: url)
        defer { try? file.close() }
        var hash = SHA256(), total = 0
        while let data = try file.read(upToCount: 1_048_576), !data.isEmpty {
            total += data.count
            guard total <= 256 * 1_048_576 else { throw Refusal(reason: "private CLI exceeds admission size") }
            hash.update(data: data)
        }
        return hash.finalize().map { String(format: "%02x", $0) }.joined()
    }
}

/// Only the notification model's explicitly injected store uses this. It is
/// not a UserDefaults subclass, suite, override or replacement for AppKit.
final class PrivateDemoMemoryPreferences: NotificationPreferenceStore {
    private var values: [String: Any] = [:]
    func object(forKey key: String) -> Any? { values[key] }
    func string(forKey key: String) -> String? { values[key] as? String }
    func bool(forKey key: String) -> Bool { values[key] as? Bool ?? false }
    func set(_ value: Any?, forKey key: String) { values[key] = value }
}

@MainActor
private final class PrivateDemoApplication: NSObject, NSApplicationDelegate {
    private let config: PrivateDemoConfiguration
    private var window: NSWindow?
    private var lockFD: Int32 = -1
    private init(config: PrivateDemoConfiguration) { self.config = config }

    static func run(config: PrivateDemoConfiguration) {
        let delegate = PrivateDemoApplication(config: config)
        let app = NSApplication.shared
        app.delegate = delegate
        app.setActivationPolicy(.regular)
        withExtendedLifetime(delegate) { app.run() }
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        let fd = open(config.support.appendingPathComponent("private-demo.ui.lock").path, O_CREAT | O_RDWR | O_NOFOLLOW, 0o600)
        guard fd >= 0, flock(fd, LOCK_EX | LOCK_NB) == 0 else {
            if fd >= 0 { close(fd) }
            FileHandle.standardError.write(Data("commandem: private demo refused: private client already running\n".utf8))
            exit(78)
        }
        lockFD = fd
        let store = PrivateDemoViewStore(config: config)
        let window = NSWindow(contentRect: NSRect(x: 80, y: 80, width: 1100, height: 760),
                              styleMask: [.titled, .closable, .miniaturizable, .resizable], backing: .buffered, defer: false)
        window.title = "Commandem | Private creation and plan mode"
        window.isRestorable = false
        window.isReleasedWhenClosed = false
        window.contentView = NSHostingView(rootView: PrivateDemoView(store: store))
        window.minSize = NSSize(width: 900, height: 600)
        self.window = window
        window.requestFocus(.makeKeyAndOrderFront, because: "show-private-demo")
        NSApp.requestActivation(because: "show-private-demo")
    }
    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { true }
    func applicationWillTerminate(_ notification: Notification) {
        if lockFD >= 0 { close(lockFD); lockFD = -1 }
    }
}
