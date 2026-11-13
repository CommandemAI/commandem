import AppKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

// Synthetic component captures only. Full Settings/live-window acceptance is
// coordinator-owned. Never read owner preferences or capture an owner window.
@MainActor
final class SettingsAutosaveCaptureTests: XCTestCase {
    private func privateSuite() throws -> (String, UserDefaults) {
        let environment = ProcessInfo.processInfo.environment
        guard let root = environment["COMMANDEM_S1_AUTOSAVE_PRIVATE_ROOT"],
              environment["COMMANDEM_S1_CAPTURE_DIR"] != nil else {
            throw XCTSkip("opt-in synthetic preference captures")
        }
        let physical = URL(fileURLWithPath: root).resolvingSymlinksInPath()
        let home = physical.appendingPathComponent("home").path
        guard URL(fileURLWithPath: environment["HOME"] ?? "/").resolvingSymlinksInPath().path == home,
              URL(fileURLWithPath: environment["CFFIXED_USER_HOME"] ?? "/").resolvingSymlinksInPath().path == home,
              URL(fileURLWithPath: NSHomeDirectory()).resolvingSymlinksInPath().path == home,
              try String(contentsOf: physical.appendingPathComponent("S1_PRIVATE_HOME_ADMISSION"), encoding: .utf8)
                .trimmingCharacters(in: .whitespacesAndNewlines) == "synthetic-settings-autosave-only" else {
            throw NSError(domain: "INVALID_S1_CAPTURE_HOME", code: 1)
        }
        let name = "commandem-s1-capture-" + UUID().uuidString
        return (name, try XCTUnwrap(ScratchDefaults(suiteName: name)))
    }

    private func capture<V: View>(_ view: V, name: String, size: NSSize, dark: Bool) throws {
        guard let raw = ProcessInfo.processInfo.environment["COMMANDEM_S1_CAPTURE_DIR"],
              let root = ProcessInfo.processInfo.environment["COMMANDEM_S1_AUTOSAVE_PRIVATE_ROOT"] else {
            throw XCTSkip("opt-in synthetic preference captures")
        }
        let destination = URL(fileURLWithPath: raw).resolvingSymlinksInPath()
        let expected = URL(fileURLWithPath: root).resolvingSymlinksInPath().appendingPathComponent("images")
        guard destination.path == expected.path else { throw NSError(domain: "INVALID_S1_CAPTURE_PATH", code: 1) }
        _ = NSApplication.shared
        let background = dark ? Color(red: 0.12, green: 0.13, blue: 0.15) : Color.white
        let content = AnyView(ZStack { background; view.padding(20) }
            .frame(width: size.width, height: size.height)
            .preferredColorScheme(dark ? .dark : .light))
        let host = NSHostingView(rootView: content)
        host.frame = NSRect(origin: .zero, size: size)
        let window = NSWindow(contentRect: NSRect(x: -20000, y: -20000, width: size.width, height: size.height),
                              styleMask: [.titled], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.isOpaque = true
        window.contentView = host
        window.setIsVisible(true)
        defer { window.contentView = nil; window.orderOut(nil); window.close() }
        let settleUntil = ProcessInfo.processInfo.systemUptime + 0.35
        repeat {
            host.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.005))
        } while ProcessInfo.processInfo.systemUptime < settleUntil
        let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
        host.cacheDisplay(in: host.bounds, to: bitmap)
        let data = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
        XCTAssertGreaterThan(bitmap.pixelsWide, 0)
        XCTAssertGreaterThan(bitmap.pixelsHigh, 0)
        try data.write(to: destination.appendingPathComponent(name + ".png"), options: .withoutOverwriting)
    }

    func testCaptureProfileNameEditor() throws {
        let (name, defaults) = try privateSuite()
        defer { defaults.removePersistentDomain(forName: name) }
        defaults.set("Synthetic profile", forKey: UserProfilePrefs.nameKey)
        defaults.set("⭐️", forKey: UserProfilePrefs.emojiKey)
        defaults.set("#3B82F6", forKey: UserProfilePrefs.colorKey)
        try capture(ProfileEditorSheet().defaultAppStorage(defaults), name: "s1-profile-light",
                    size: NSSize(width: 480, height: 420), dark: false)
    }

    func testCaptureContinuationMessageEditor() throws {
        let (name, defaults) = try privateSuite()
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: name) }
        let project = "Synthetic project"
        defaults.set("Finish the current step, verify it, then report the result.",
                     forKey: CommandemChat.continueTextProjectKey(project))
        let chat = CommandemChat()
        try capture(ContinueTextEditor(chat: chat, project: project, defaults: defaults),
                    name: "s1-continuation-dark", size: NSSize(width: 600, height: 460), dark: true)
    }

    func testCaptureActualAppearanceTextControls() throws {
        let (name, defaults) = try privateSuite()
        defer { defaults.removePersistentDomain(forName: name) }
        defaults.set("Working\nChecking", forKey: CustomMessages.thinkingWordsKey)
        defaults.set("Ready", forKey: CustomMessages.replyingLabelKey)
        let persistence = SettingsAppearanceTextPersistence(defaults: defaults)
        let controls = VStack(alignment: .leading, spacing: 16) {
            Text("Conversation appearance").font(.title2)
            SettingsThinkingIconControl(controller: persistence.icon)
            Divider()
            SettingsThinkingWordsControl(controller: persistence.thinkingWords)
            SettingsReplyingLabelControl(controller: persistence.replyingLabel)
            SettingsRowTemplateControl(controller: persistence.rowTemplate)
        }
        try capture(controls, name: "s1-appearance-light", size: NSSize(width: 640, height: 680), dark: false)
    }
    func testCaptureActualSnippetEditor() throws {
        let (name, defaults) = try privateSuite()
        defer { defaults.removePersistentDomain(forName: name) }
        var rows = [PromptSnippet(id: "synthetic-capture-one", title: "Review the change", body: "Review this change and identify remaining risks."),
                    PromptSnippet(id: "synthetic-capture-two", title: "Verify the result", body: "Run the focused checks and report their result.")]
        let persistence = PromptSnippetPersistence(load: { rows }, save: { rows = $0 })
        try capture(PromptSnippetsSettingsSection(persistence: persistence),
                    name: "s1-snippets-light", size: NSSize(width: 640, height: 520), dark: false)
    }

}
