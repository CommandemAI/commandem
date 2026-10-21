import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Synthetic local executable only. No installed CLI, profiles or providers.
@MainActor
struct PrivacyPreviewFixture {
    enum Kind: Equatable { case allow, block, failure, invalid, unknownDecision }
    enum FixtureError: Error { case invalidArguments }
    struct Observation { let title: String; let tint: NSColor?; let accessibilityLabel: String? }

    static func fetch(_ kind: Kind) async throws -> PrivacyPreflight? {
        let control = ProcessInfo.processInfo.environment["COMMANDEM_PRIVACY_PREVIEW_CONTROL"]
        let delivered: Kind
        if kind == .allow && control == "healthy-opposite" { delivered = .block }
        else if kind == .block && control == "block-opposite" { delivered = .allow }
        else { delivered = kind }
        let root = URL(fileURLWithPath: NSTemporaryDirectory(), isDirectory: true)
            .appendingPathComponent("privacy-preview-" + UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        defer { try? FileManager.default.removeItem(at: root) }
        let executable = root.appendingPathComponent("fixture-cli")
        let witness = root.appendingPathComponent("argv")
        let body: String
        let code: Int
        switch delivered {
        case .allow, .block, .unknownDecision:
            let verdict: String
            if delivered == .unknownDecision { verdict = "future_decision" }
            else { verdict = delivered == .allow ? "allow" : "block" }
            body = #"{"policy":{"classification":"internal"},"account":"fixture","posture":{"status":"unknown"},"decision":{"decision":"\#(verdict)","reason":"Synthetic local policy"}}"#
            code = delivered == .block ? 3 : 0
        case .failure: body = "SYNTHETIC_STDOUT_CANARY"; code = 7
        case .invalid: body = #"{"unexpected":"SYNTHETIC_RESPONSE_CANARY"}"#; code = 0
        }
        func quote(_ text: String) -> String { "'" + text.replacingOccurrences(of: "'", with: "'\"'\"'") + "'" }
        let script = "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + quote(witness.path)
            + "\nprintf '%s' " + quote(body)
            + "\nprintf '%s' 'SYNTHETIC_STDERR_CANARY' >&2\nexit \(code)\n"
        try Data(script.utf8).write(to: executable)
        // Only the newly created regular executable, never a runtime symlink.
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)
        let result = await PrivacyPreflight.fetch(commandemPath: executable.path,
            project: "preview-fixture", agent: "codex", account: "fixture", privacyMode: .standard)
        let args = try String(contentsOf: witness, encoding: .utf8).split(separator: "\n").map(String.init)
        let expected = ["privacy", "evaluate", "preview-fixture", "--agent", "codex",
                        "--account", "fixture", "--mode", "standard", "--json"]
        XCTAssertEqual(args, expected, "INVALID_FIXTURE_DELIVERY: exact read-only argv required")
        guard args == expected else { throw FixtureError.invalidArguments }
        return result
    }

    static func observe<V: View>(_ view: V, imageName: String? = nil) throws -> Observation {
        _ = NSApplication.shared
        let host = NSHostingView(rootView: view)
        host.frame = NSRect(x: 0, y: 0, width: 520, height: 70)
        let window = NSWindow(contentRect: host.frame, styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        defer { window.contentView = nil; window.close() }
        host.layoutSubtreeIfNeeded()
        func buttons(_ view: NSView) -> [NSButton] {
            (view as? NSButton).map { [$0] } ?? view.subviews.flatMap(buttons)
        }
        let button = try XCTUnwrap(buttons(host).first, "INVALID_UI_FIXTURE: native menu button must mount")
        if let imageName,
           let directory = ProcessInfo.processInfo.environment["COMMANDEM_PRIVACY_PREVIEW_CAPTURE_DIR"] {
            guard directory.hasPrefix("/"), !directory.utf8.contains(0),
                  !directory.split(separator: "/").contains(where: { $0 == "." || $0 == ".." }) else {
                XCTFail("INVALID_CAPTURE_DIRECTORY"); return Observation(title: button.title, tint: button.contentTintColor, accessibilityLabel: button.accessibilityLabel())
            }
            let output = URL(fileURLWithPath: directory, isDirectory: true)
            try FileManager.default.createDirectory(at: output, withIntermediateDirectories: true,
                                                   attributes: [.posixPermissions: 0o700])
            let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
            host.cacheDisplay(in: host.bounds, to: bitmap)
            let data = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
            let destination = output.appendingPathComponent(imageName + ".png")
            XCTAssertFalse(FileManager.default.fileExists(atPath: destination.path), "fresh private capture directory required")
            guard !FileManager.default.fileExists(atPath: destination.path) else { return Observation(title: button.title, tint: button.contentTintColor, accessibilityLabel: button.accessibilityLabel()) }
            try data.write(to: destination, options: .atomic)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: destination.path)
            XCTAssertGreaterThan(bitmap.pixelsWide, 0)
            XCTAssertGreaterThan(bitmap.pixelsHigh, 0)
        }
        return Observation(title: button.title, tint: button.contentTintColor, accessibilityLabel: button.accessibilityLabel())
    }

    /// Current production fallback expression, for the pre-treatment projection
    /// controls only. This is not a full ChatPane navigation acceptance claim.
    static func observeBaseline(_ status: PrivacyPreflight?) throws -> Observation {
        try observe(DeferredMenu(title: status?.toolbarLabel(for: .standard) ?? PrivacyMode.standard.label,
            symbolName: "lock.shield", accessibilityLabel: "Privacy preflight",
            tint: status?.allows(.standard) == false ? NSColor.systemOrange : ComposerChip.foreground) { [] }
            .fixedSize().composerChip())
    }
}
