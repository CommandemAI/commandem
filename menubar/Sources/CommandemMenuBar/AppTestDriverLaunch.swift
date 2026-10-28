#if DEBUG
import AppKit
import Darwin
import Foundation
import SwiftUI

/// Explicit, private fixture admission before either normal App construction or
/// NSApplication creation. These paths are fixture-owned, never owner stores.
struct AppTestDriverConfiguration {
    let root: URL
    let output: URL
    let scenario: String

    enum Refusal: String, Error {
        case incompleteRequest = "incomplete_test_driver_request"
        case unsupportedScenario = "unsupported_test_driver_scenario"
        case conflictingHarness = "conflicting_test_harness"
        case unsafeRoot = "unsafe_test_driver_root"
        case unsafeDirectory = "unsafe_test_driver_directory"
        case environmentMismatch = "private_environment_mismatch"
        case invalidMarker = "invalid_test_driver_marker"
    }

    enum Scenario: String {
        case snippetsAdd = "s1-snippets-add-v1"
        case rawSettingsDone = "raw-settings-done-v1"
    }
    static let scenarioID = "s1-snippets-add-v1"
    static let markerBytes = Data("{\"schema_version\":1,\"scenario\":\"s1-snippets-add-v1\"}\n".utf8)

    static let rawScenarioID = "raw-settings-done-v1"
    static let rawMarkerBytes = Data("{\"schema_version\":1,\"scenario\":\"raw-settings-done-v1\"}\n".utf8)

    static func validate(environment env: [String: String], uid: uid_t = getuid()) throws -> Self {
        guard let scenario = env["COMMANDEM_DEBUG_APP_TEST_DRIVER_SCENARIO"],
              let path = env["COMMANDEM_DEBUG_APP_TEST_DRIVER_ROOT"], !path.isEmpty else {
            throw Refusal.incompleteRequest
        }
        guard let selected = Scenario(rawValue: scenario) else { throw Refusal.unsupportedScenario }
        let expectedMarker = selected == .snippetsAdd ? Self.markerBytes : Self.rawMarkerBytes
        let keys = Set(env.keys.filter { $0.hasPrefix("COMMANDEM_DEBUG_APP_TEST_DRIVER_") })
        guard keys == ["COMMANDEM_DEBUG_APP_TEST_DRIVER_SCENARIO", "COMMANDEM_DEBUG_APP_TEST_DRIVER_ROOT"] else {
            throw Refusal.incompleteRequest
        }
        guard !PrivateDemoLaunch.requested(env),
              !["COMMANDEM_SNAPSHOT", "POLARIS_SNAPSHOT", "COMMANDEM_LIVE_SNAPSHOT", "POLARIS_LIVE_SNAPSHOT",
                "COMMANDEM_SOAK", "POLARIS_SOAK"].contains(where: { env[$0] != nil }) else {
            throw Refusal.conflictingHarness
        }
        guard path.hasPrefix("/"), path != "/", PrivateDemoConfiguration.canonicalPath(path) == path else {
            throw Refusal.unsafeRoot
        }
        let root = URL(fileURLWithPath: path, isDirectory: true)
        func directory(_ url: URL) throws {
            var info = stat()
            guard lstat(url.path, &info) == 0, (info.st_mode & S_IFMT) == S_IFDIR,
                  info.st_uid == uid, (info.st_mode & 0o777) == 0o700,
                  PrivateDemoConfiguration.canonicalPath(url.path) == url.path else {
                throw Refusal.unsafeDirectory
            }
        }
        try directory(root)
        for (key, child) in [("HOME", "home"), ("CFFIXED_USER_HOME", "home"),
                             ("COMMANDEM_HOME", "state"), ("COMMANDEM_SUPPORT_DIR", "support")] {
            let url = root.appendingPathComponent(child, isDirectory: true)
            guard env[key] == url.path else { throw Refusal.environmentMismatch }
            try directory(url)
        }
        let temp = root.appendingPathComponent("tmp", isDirectory: true)
        guard env["TMPDIR"] == temp.path + "/", env["COMMANDEM_NO_DOTENV"] == "1" else {
            throw Refusal.environmentMismatch
        }
        try directory(temp)
        let output = root.appendingPathComponent("output", isDirectory: true)
        try directory(output)
        let marker = root.appendingPathComponent(".commandem-app-test-driver.json")
        let fd = open(marker.path, O_RDONLY | O_NOFOLLOW | O_NONBLOCK)
        guard fd >= 0 else { throw Refusal.invalidMarker }
        defer { close(fd) }
        var info = stat()
        guard fstat(fd, &info) == 0, (info.st_mode & S_IFMT) == S_IFREG,
              info.st_uid == uid, (info.st_mode & 0o777) == 0o600,
              info.st_nlink == 1, info.st_size == expectedMarker.count else {
            throw Refusal.invalidMarker
        }
        var bytes = [UInt8](repeating: 0, count: expectedMarker.count + 1)
        let size = read(fd, &bytes, bytes.count)
        guard size == expectedMarker.count, Data(bytes.prefix(size)) == expectedMarker else {
            throw Refusal.invalidMarker
        }
        return Self(root: root, output: output, scenario: scenario)
    }
}

@MainActor
enum AppTestDriverLaunch {
    static func requested(_ env: [String: String]) -> Bool {
        env.keys.contains { $0.hasPrefix("COMMANDEM_DEBUG_APP_TEST_DRIVER_") }
    }

    /// False means the caller continues its unchanged normal/private dispatch.
    /// Invalid requests throw without invoking any App or fixture constructor.
    @discardableResult
    static func dispatchIfRequested(environment: [String: String],
                                    run: (AppTestDriverConfiguration) -> Void) throws -> Bool {
        guard requested(environment) else { return false }
        let config = try AppTestDriverConfiguration.validate(environment: environment)
        run(config)
        return true
    }
}

/// The actual section passes its installed StateObject to this local native
/// attachment witness. A constructor-held/detached copy cannot mount itself.
@MainActor
final class AppTestDriverSnippetAttachment {
    private let onMounted: (PromptSnippetPersistence, NSWindow) -> Void
    private let onUnmounted: (PromptSnippetPersistence, NSWindow) -> Void
    init(mounted: @escaping (PromptSnippetPersistence, NSWindow) -> Void,
         unmounted: @escaping (PromptSnippetPersistence, NSWindow) -> Void) {
        onMounted = mounted
        onUnmounted = unmounted
    }
    func mounted(_ persistence: PromptSnippetPersistence, in window: NSWindow) { onMounted(persistence, window) }
    func unmounted(_ persistence: PromptSnippetPersistence, in window: NSWindow) { onUnmounted(persistence, window) }
}

@MainActor
struct AppTestDriverSnippetMount: NSViewRepresentable {
    let persistence: PromptSnippetPersistence
    let attachment: AppTestDriverSnippetAttachment
    func makeNSView(context: Context) -> MountView { MountView(persistence: persistence, attachment: attachment) }
    func updateNSView(_ nsView: MountView, context: Context) {
        nsView.update(persistence: persistence, attachment: attachment)
    }
    static func dismantleNSView(_ nsView: MountView, coordinator: ()) { nsView.retire() }

    @MainActor
    final class MountView: NSView {
        private var persistence: PromptSnippetPersistence
        private var attachment: AppTestDriverSnippetAttachment
        private weak var attachedWindow: NSWindow?
        init(persistence: PromptSnippetPersistence, attachment: AppTestDriverSnippetAttachment) {
            self.persistence = persistence
            self.attachment = attachment
            super.init(frame: .zero)
        }
        required init?(coder: NSCoder) { fatalError("init(coder:) is unavailable") }
        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            publishAttachment()
        }
        func update(persistence: PromptSnippetPersistence, attachment: AppTestDriverSnippetAttachment) {
            guard self.persistence !== persistence || self.attachment !== attachment else { return }
            retire()
            self.persistence = persistence
            self.attachment = attachment
            publishAttachment()
        }
        private func publishAttachment() {
            guard attachedWindow !== window else { return }
            retire()
            if let window {
                attachedWindow = window
                attachment.mounted(persistence, in: window)
            }
        }
        func retire() {
            if let previous = attachedWindow {
                attachedWindow = nil
                attachment.unmounted(persistence, in: previous)
            }
        }
    }
}
#endif
