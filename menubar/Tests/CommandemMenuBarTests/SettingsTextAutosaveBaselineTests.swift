import AppKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

// Existing APIs only, unchanged production source. The root launcher's
// explicitly admitted private Foundation HOME is used when present
// (COMMANDEM_S1_AUTOSAVE_PRIVATE_ROOT); otherwise admitPrivateStandard falls
// back to an in-process private UserDefaults suite (see its doc comment) so
// an ordinary `swift test` / `make swift-test-full` run still exercises
// these assertions instead of hard-failing on a missing opt-in var.
@MainActor
final class SettingsTextAutosaveBaselineTests: XCTestCase {
    private enum FixtureError: Error { case invalid(String) }

    // Suite names admitPrivateStandard() created as its in-process fallback
    // (the root-launcher path never adds here, since it hands back the real
    // `.standard` domain, which this class must never remove). Swept in
    // tearDown so a fallback run leaves no stray `~/Library/Preferences`
    // files behind.
    private var inProcessFallbackSuiteNames: [String] = []
    override func tearDown() {
        for name in inProcessFallbackSuiteNames {
            ScratchDefaults(suiteName: name)?.removePersistentDomain(forName: name)
        }
        inProcessFallbackSuiteNames.removeAll()
        super.tearDown()
    }

    @MainActor
    private final class Mounted {
        let host: NSHostingView<AnyView>
        let window: NSWindow
        init(_ view: AnyView) {
            _ = NSApplication.shared
            host = NSHostingView(rootView: AnyView(view.environment(\.accessibilityEnabled, true)))
            host.frame = NSRect(x: 0, y: 0, width: 560, height: 480)
            window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 560, height: 480),
                              styleMask: [.titled], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.contentView = host
            window.setIsVisible(true)
            host.layoutSubtreeIfNeeded()
        }
        func close() {
            window.makeFirstResponder(nil)
            window.contentView = nil
            window.orderOut(nil)
            window.close()
        }
        func pump(_ duration: TimeInterval) {
            let end = ProcessInfo.processInfo.systemUptime + duration
            while ProcessInfo.processInfo.systemUptime < end {
                host.layoutSubtreeIfNeeded()
                RunLoop.main.run(until: Date().addingTimeInterval(0.005))
            }
        }
        func wait(_ duration: TimeInterval, until predicate: () -> Bool) -> Bool {
            let end = ProcessInfo.processInfo.systemUptime + duration
            repeat {
                host.layoutSubtreeIfNeeded()
                if predicate() { return true }
                RunLoop.main.run(until: Date().addingTimeInterval(0.005))
            } while ProcessInfo.processInfo.systemUptime < end
            return predicate()
        }
        func views(_ root: NSView? = nil) -> [NSView] {
            let view = root ?? host
            return [view] + view.subviews.flatMap { views($0) }
        }
    }

    // Do not use typed AX children arrays: NSAccessibilityTextLink objects in
    // otherwise healthy SwiftUI trees have trapped typed bridging on this host.
    private func nodes(_ root: NSView) -> [NSObject] {
        var queue: [NSObject] = [root]
        var seen = Set<ObjectIdentifier>()
        var result: [NSObject] = []
        while !queue.isEmpty && result.count < 4096 {
            let object = queue.removeFirst()
            guard seen.insert(ObjectIdentifier(object)).inserted else { continue }
            result.append(object)
            if let view = object as? NSView { queue.append(contentsOf: view.subviews) }
            if NSStringFromClass(type(of: object)).contains("NSAccessibilityTextLink") { continue }
            let raw: Any? = (object as AnyObject).accessibilityChildren?()
            if let children = raw as? NSArray {
                for child in children { if let value = child as? NSObject { queue.append(value) } }
            }
        }
        return result
    }

    private func label(_ object: NSObject) -> String {
        if let button = object as? NSButton, !button.title.isEmpty { return button.title }
        if let accessible = object as? any NSAccessibilityProtocol { return accessible.accessibilityLabel() ?? "" }
        return (object as AnyObject).accessibilityLabel?() ?? ""
    }

    private func role(_ object: NSObject) -> NSAccessibility.Role? {
        if let accessible = object as? any NSAccessibilityProtocol { return accessible.accessibilityRole() }
        return (object as AnyObject).accessibilityRole?()
    }

    @discardableResult
    private func press(_ title: String, in fixture: Mounted) throws -> TimeInterval {
        var target: NSObject?
        guard fixture.wait(1.5, until: {
            target = self.nodes(fixture.host).first { self.label($0) == title && ($0 is NSButton || self.role($0) == .button) }
            return target != nil
        }), let target else { throw FixtureError.invalid("INVALID_FIXTURE: actual named action not published") }
        let dispatchedAt = ProcessInfo.processInfo.systemUptime
        if let button = target as? NSButton {
            guard button.isEnabled else { throw FixtureError.invalid("INVALID_FIXTURE: native action disabled") }
            button.performClick(nil)
            return dispatchedAt
        }
        // This host can perform a real SwiftUI action while returning false.
        // Invoke ONCE; each caller admits delivery by its actual defaults change.
        if let accessible = target as? any NSAccessibilityProtocol {
            let advisory = accessible.accessibilityPerformPress()
            print("S1_ADMISSION one_ax_press=true returned=\(advisory) advisory_only=true")
            return dispatchedAt
        }
        guard target.responds(to: NSSelectorFromString("accessibilityPerformPress")) else {
            throw FixtureError.invalid("INVALID_FIXTURE: named button has no press action")
        }
        let advisory = (target as AnyObject).accessibilityPerformPress?()
        print("S1_ADMISSION one_ax_press=true returned=\(String(describing: advisory)) advisory_only=true")
        return dispatchedAt
    }

    // Root-launcher path unchanged. When no launcher is present, this falls
    // back to an in-process private UserDefaults suite -- the SAME isolation
    // primitive TestPrefsOverride.swift documents as this test suite's
    // standing convention (`UserDefaults(suiteName: "test-\(UUID())")`) -- so
    // every check in this class (none of which needs the literal OS-level
    // `.standard` domain specifically, only A private domain distinct from
    // whatever else is in play) still runs for real instead of skipping.
    // `requireRealStandard` mirrors SettingsTextAutosaveAdapterTests' same
    // helper for the one kind of check that WOULD need the literal domain
    // (none exist in this file today); kept so the two stay structurally
    // comparable.
    private func admitPrivateStandard(requireRealStandard: Bool = false) throws -> UserDefaults {
        let env = ProcessInfo.processInfo.environment
        if let root = env["COMMANDEM_S1_AUTOSAVE_PRIVATE_ROOT"],
           let home = env["HOME"], let fixed = env["CFFIXED_USER_HOME"] {
            let rootURL = URL(fileURLWithPath: root).resolvingSymlinksInPath()
            let expected = rootURL.appendingPathComponent("home", isDirectory: true).path
            let physicalHome = URL(fileURLWithPath: home).resolvingSymlinksInPath().path
            let physicalFixed = URL(fileURLWithPath: fixed).resolvingSymlinksInPath().path
            let foundation = URL(fileURLWithPath: NSHomeDirectory()).resolvingSymlinksInPath().path
            let fileManager = FileManager.default.homeDirectoryForCurrentUser.resolvingSymlinksInPath().path
            guard rootURL.path != "/", physicalHome == expected, physicalFixed == expected,
                  foundation == expected, fileManager == expected else {
                throw FixtureError.invalid("INVALID_FIXTURE: Foundation HOME does not match owned private home")
            }
            var rootInfo = stat()
            var homeInfo = stat()
            guard lstat(rootURL.path, &rootInfo) == 0, lstat(expected, &homeInfo) == 0,
                  (rootInfo.st_mode & mode_t(S_IFMT)) == mode_t(S_IFDIR),
                  (homeInfo.st_mode & mode_t(S_IFMT)) == mode_t(S_IFDIR),
                  rootInfo.st_uid == geteuid(), homeInfo.st_uid == geteuid(),
                  (rootInfo.st_mode & 0o777) == 0o700, (homeInfo.st_mode & 0o777) == 0o700 else {
                throw FixtureError.invalid("INVALID_FIXTURE: private directories are not owned0700")
            }
            let marker = rootURL.appendingPathComponent("S1_PRIVATE_HOME_ADMISSION")
            guard try String(contentsOf: marker, encoding: .utf8).trimmingCharacters(in: .whitespacesAndNewlines) == "synthetic-settings-autosave-only" else {
                throw FixtureError.invalid("INVALID_FIXTURE: private-home ownership marker unavailable")
            }
            let defaults = UserDefaults.standard
            let key = "commandem.s1.privateProbe.\(UUID().uuidString)"
            guard defaults.object(forKey: key) == nil else { throw FixtureError.invalid("INVALID_FIXTURE: probe key unexpectedly exists") }
            defaults.set("synthetic-settings-probe", forKey: key)
            let delivered = defaults.string(forKey: key)
            defaults.removeObject(forKey: key)
            guard delivered == "synthetic-settings-probe", defaults.object(forKey: key) == nil else {
                throw FixtureError.invalid("INVALID_FIXTURE: standard defaults probe did not roundtrip")
            }
            print("S1_ADMISSION private_foundation_home=true standard_probe=true")
            return defaults
        }
        guard !requireRealStandard else {
            throw XCTSkip("S1: distinguishing real UserDefaults.standard from an explicitly supplied store needs the root launcher's relocated Foundation HOME (COMMANDEM_S1_AUTOSAVE_PRIVATE_ROOT); faking that in-process would touch the owner's real UserDefaults.standard or destabilize the whole test worker, so this one check is skipped rather than faked")
        }
        let suiteName = "commandem-s1-inprocess-\(UUID().uuidString)"
        guard let defaults = ScratchDefaults(suiteName: suiteName) else {
            throw FixtureError.invalid("INVALID_FIXTURE: in-process private UserDefaults suite unavailable")
        }
        inProcessFallbackSuiteNames.append(suiteName)
        let key = "commandem.s1.privateProbe.\(UUID().uuidString)"
        guard defaults.object(forKey: key) == nil else { throw FixtureError.invalid("INVALID_FIXTURE: probe key unexpectedly exists") }
        defaults.set("synthetic-settings-probe", forKey: key)
        let delivered = defaults.string(forKey: key)
        defaults.removeObject(forKey: key)
        guard delivered == "synthetic-settings-probe", defaults.object(forKey: key) == nil else {
            throw FixtureError.invalid("INVALID_FIXTURE: standard defaults probe did not roundtrip")
        }
        print("S1_ADMISSION private_foundation_home=false inprocess_fallback_suite=true standard_probe=true")
        return defaults
    }

    private func withContinue(_ check: (Mounted, String, UserDefaults) throws -> Void) throws {
        let defaults = try admitPrivateStandard() // MUST precede CommandemChat().
        let project = "S1Synthetic-\(UUID().uuidString)"
        let projectKey = CommandemChat.continueTextProjectKey(project)
        let globalKey = CommandemChat.continueTextGlobalKey
        let oldProject = defaults.object(forKey: projectKey)
        let oldGlobal = defaults.object(forKey: globalKey)
        defaults.set("Fixture initial", forKey: projectKey)
        defaults.set("Fixture global", forKey: globalKey)
        defer {
            for (key, value) in [(projectKey, oldProject), (globalKey, oldGlobal)] {
                if let value { defaults.set(value, forKey: key) } else { defaults.removeObject(forKey: key) }
            }
        }
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous }
        let chat = CommandemChat()
        // Explicit `defaults:` (identical to ContinueTextEditor's own implicit
        // `.standard` default on the root-launcher path, since `defaults` IS
        // `.standard` there) so the in-process fallback path binds to the
        // isolated suite instead of silently falling through to the real
        // `UserDefaults.standard`.
        let fixture = Mounted(AnyView(ContinueTextEditor(chat: chat, project: project, defaults: defaults)))
        defer { fixture.close() }
        try check(fixture, project, defaults)
    }

    private func continueEditor(_ fixture: Mounted) throws -> NSTextView {
        var editors: [NSTextView] = []
        guard fixture.wait(1.5, until: {
            editors = fixture.views().compactMap { $0 as? NSTextView }.filter { $0.isEditable && !$0.isFieldEditor }
            return editors.count == 1 && editors[0].string == "Fixture initial"
        }), let editor = editors.first else {
            throw FixtureError.invalid("INVALID_FIXTURE: unique loaded native TextEditor missing")
        }
        print("S1_ADMISSION continue_native_editors=\(editors.count) editable=\(editor.isEditable)")
        return editor
    }

    func testContinueNativeTextAutosavesAfterQuiet400ms() throws {
        try withContinue { fixture, project, defaults in
            let editor = try self.continueEditor(fixture)
            guard fixture.window.makeFirstResponder(editor) else { throw FixtureError.invalid("INVALID_FIXTURE: TextEditor refused focus") }
            let text = "  Fixture after quiet  "
            editor.insertText(text, replacementRange: NSRange(location: 0, length: editor.string.utf16.count))
            editor.didChangeText()
            guard editor.string == text else { throw FixtureError.invalid("INVALID_FIXTURE: actual native text insertion not delivered") }
            let deliveredAt = ProcessInfo.processInfo.systemUptime
            print("S1_ADMISSION continue_native_value=true")
            fixture.pump(0.405)
            let key = CommandemChat.continueTextProjectKey(project)
            _ = fixture.wait(1.095, until: { defaults.string(forKey: key) == "Fixture after quiet" })
            guard ProcessInfo.processInfo.systemUptime - deliveredAt >= 0.4 else { throw FixtureError.invalid("INVALID_FIXTURE: quiet interval not delivered") }
            XCTAssertEqual(defaults.string(forKey: key), "Fixture after quiet", "S1_CONTINUE_AUTOSAVE_MISSING: actual TextEditor still waits for Save")
        }
    }

    func testContinueResetRemovesCurrentScopeImmediately() throws {
        try withContinue { fixture, project, defaults in
            _ = try self.continueEditor(fixture)
            try self.press("Reset to automatic", in: fixture)
            guard fixture.wait(0.2, until: { defaults.object(forKey: CommandemChat.continueTextProjectKey(project)) == nil }) else {
                throw FixtureError.invalid("INVALID_FIXTURE: actual Reset action did not reach defaults")
            }
            XCTAssertNil(defaults.object(forKey: CommandemChat.continueTextProjectKey(project)))
            XCTAssertEqual(defaults.string(forKey: CommandemChat.continueTextGlobalKey), "Fixture global", "Reset must not clear other scope")
        }
    }

    private func withProfile(_ check: (Mounted, UserDefaults) throws -> Void) throws {
        _ = try admitPrivateStandard()
        let suiteName = "commandem-s1-profile-test-\(UUID().uuidString)"
        guard let defaults = ScratchDefaults(suiteName: suiteName) else { throw FixtureError.invalid("INVALID_FIXTURE: private profile suite unavailable") }
        defaults.set("Fixture initial", forKey: UserProfilePrefs.nameKey)
        defaults.set("", forKey: UserProfilePrefs.emojiKey)
        defaults.set("#EF4444", forKey: UserProfilePrefs.colorKey)
        defer { defaults.removePersistentDomain(forName: suiteName) }
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous }
        let fixture = Mounted(AnyView(ProfileEditorSheet().defaultAppStorage(defaults)))
        defer { fixture.close() }
        try check(fixture, defaults)
    }

    func testProfileNativeNameCoalescesUntilQuiet400ms() throws {
        try withProfile { fixture, defaults in
            var fields: [NSTextField] = []
            guard fixture.wait(1.5, until: {
                fields = fixture.views().compactMap { $0 as? NSTextField }.filter { $0.isEditable }
                return fields.count == 1 && fields[0].placeholderString == "Your name" && fields[0].stringValue == "Fixture initial"
            }), let field = fields.first, let delegate = field.delegate,
                  delegate.responds(to: NSSelectorFromString("controlTextDidChange:")),
                  fixture.window.makeFirstResponder(field), let editor = field.currentEditor() as? NSTextView else {
                throw FixtureError.invalid("INVALID_FIXTURE: actual native profile TextField/delegate unavailable")
            }
            let started = ProcessInfo.processInfo.systemUptime
            editor.insertText("Fixture next", replacementRange: NSRange(location: 0, length: editor.string.utf16.count))
            field.stringValue = "Fixture next"
            delegate.controlTextDidChange?(Notification(name: NSControl.textDidChangeNotification, object: field))
            guard editor.string == "Fixture next" && field.stringValue == "Fixture next" else {
                throw FixtureError.invalid("INVALID_FIXTURE: native editor/delegate did not receive name")
            }
            fixture.pump(0.02)
            let elapsed = ProcessInfo.processInfo.systemUptime - started
            guard elapsed < 0.4 else { throw FixtureError.invalid("INVALID_TIMING: pre400ms observation arrived too late") }
            print("S1_ADMISSION profile_native_fields=\(fields.count) editor_value=true delegate_delivered=true pre_elapsed=\(elapsed)")
            XCTAssertEqual(defaults.string(forKey: UserProfilePrefs.nameKey), "Fixture initial", "S1_PROFILE_TEXT_WRITES_PER_EDIT: name persisted before400ms quiet")
            fixture.pump(max(0, 0.405 - elapsed))
            _ = fixture.wait(1.095, until: { defaults.string(forKey: UserProfilePrefs.nameKey) == "Fixture next" })
            XCTAssertEqual(defaults.string(forKey: UserProfilePrefs.nameKey), "Fixture next")
        }
    }

    func testProfileDiscreteEmojiIsImmediateAndColorIsPreserved() throws {
        try withProfile { fixture, defaults in
            XCTAssertEqual(UserProfilePrefs.quickEmoji.first(where: { $0.emoji == "🚀" })?.name, "Rocket")
            let started = try self.press("Rocket avatar", in: fixture)
            guard fixture.wait(0.2, until: { defaults.string(forKey: UserProfilePrefs.emojiKey) == "🚀" }) else {
                throw FixtureError.invalid("INVALID_FIXTURE: native discrete emoji action not delivered")
            }
            let elapsed = ProcessInfo.processInfo.systemUptime - started
            guard elapsed < 0.4 else { throw FixtureError.invalid("INVALID_TIMING: discrete observation exceeded400ms") }
            print("S1_ADMISSION native_emoji_action=true elapsed=\(elapsed)")
            XCTAssertEqual(defaults.string(forKey: UserProfilePrefs.emojiKey), "🚀")
            XCTAssertEqual(defaults.string(forKey: UserProfilePrefs.colorKey), "#EF4444")
            XCTAssertEqual(defaults.string(forKey: UserProfilePrefs.nameKey), "Fixture initial")
        }
    }
}
