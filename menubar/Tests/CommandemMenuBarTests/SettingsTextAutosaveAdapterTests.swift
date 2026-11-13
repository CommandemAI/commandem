import AppKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

// Candidate matching controls, not an unchanged-source RED claim. The root
// launcher's explicitly admitted private Foundation HOME is used when
// present (COMMANDEM_S1_AUTOSAVE_PRIVATE_ROOT); otherwise admitPrivateStandard
// falls back to an in-process private UserDefaults suite (see its doc
// comment) so an ordinary `swift test` / `make swift-test-full` run still
// exercises these assertions instead of hard-failing on a missing opt-in var.
@MainActor
final class SettingsTextAutosaveAdapterTests: XCTestCase {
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

    // Root-launcher path unchanged (unaffected by whether the caller needs
    // the literal `.standard` domain or just an isolated one). When no
    // launcher is present, this falls back to an in-process private
    // UserDefaults suite -- the SAME isolation primitive TestPrefsOverride.swift
    // documents as this test suite's standing convention
    // (`UserDefaults(suiteName: "test-\(UUID())")`) -- so every check that only
    // needs "a private domain distinct from whatever else is in play" still
    // runs for real instead of skipping. `requireRealStandard` is for the one
    // narrow exception: a check that specifically verifies production never
    // silently falls back to the literal OS-level `UserDefaults.standard`
    // domain (vs. an explicitly supplied AppStorage/TestPrefsOverride store).
    // That distinction is only safe to observe against a private, relocated
    // Foundation HOME (what the root launcher sets up) -- faking it in-process
    // would mean either touching the owner's real UserDefaults.standard
    // (refused outright) or swapping this whole worker process's HOME mid-run,
    // which could silently corrupt every OTHER test sharing the process. That
    // one check skips, honestly, rather than fake either.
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





    @discardableResult
    private func typeContinue(_ value: String, in fixture: Mounted, editor: NSTextView) throws -> TimeInterval {
        guard fixture.window.makeFirstResponder(editor) else { throw FixtureError.invalid("INVALID_FIXTURE: native text focus unavailable") }
        let dispatchedAt = ProcessInfo.processInfo.systemUptime
        editor.insertText(value, replacementRange: NSRange(location: 0, length: editor.string.utf16.count))
        editor.didChangeText()
        guard editor.string == value else { throw FixtureError.invalid("INVALID_FIXTURE: native continuation text not delivered") }
        return dispatchedAt
    }

    private func changeScope(_ index: Int, in fixture: Mounted) throws -> NSTextView {
        let controls = fixture.views().compactMap { $0 as? NSSegmentedControl }
        guard controls.count == 1, let control = controls.first, control.segmentCount == 2,
              control.label(forSegment: 0) == "This chat", control.label(forSegment: 1) == "All chats",
              let action = control.action, let target = control.target else {
            throw FixtureError.invalid("INVALID_FIXTURE: actual native scope control unavailable")
        }
        control.selectedSegment = index
        _ = NSApp.sendAction(action, to: target, from: control) // Exactly one targeted action.
        var editors: [NSTextView] = []
        let expected = index == 1 ? "Fixture global" : "Chat scoped"
        guard fixture.wait(1.5, until: {
            editors = fixture.views().compactMap { $0 as? NSTextView }.filter { $0.isEditable && !$0.isFieldEditor }
            return editors.count == 1 && editors[0].string == expected
        }), let editor = editors.first else { throw FixtureError.invalid("INVALID_FIXTURE: scope action did not reach native editor") }
        return editor
    }

    private func profileField(_ fixture: Mounted) throws -> NSTextField {
        var fields: [NSTextField] = []
        guard fixture.wait(1.5, until: {
            fields = fixture.views().compactMap { $0 as? NSTextField }.filter { $0.isEditable }
            return fields.count == 1 && fields[0].placeholderString == "Your name" && fields[0].stringValue == "Fixture initial"
        }), let field = fields.first else { throw FixtureError.invalid("INVALID_FIXTURE: sole private profile field unavailable") }
        return field
    }

    private func typeProfile(_ value: String, in fixture: Mounted, field: NSTextField, settleFocusBeforeTyping: Bool = false) throws -> TimeInterval {
        guard let delegate = field.delegate, delegate.responds(to: NSSelectorFromString("controlTextDidChange:")),
              fixture.window.makeFirstResponder(field), let editor = field.currentEditor() as? NSTextView else {
            throw FixtureError.invalid("INVALID_FIXTURE: native profile editor/delegate unavailable")
        }
        // The admitted native focus must publish to SwiftUI before a blur
        // control can test its true-to-false transition. This precedes typing
        // and does not extend the400ms edit-to-observation deadline.
        if settleFocusBeforeTyping { fixture.pump(0.03) }
        let dispatchedAt = ProcessInfo.processInfo.systemUptime
        editor.insertText(value, replacementRange: NSRange(location: 0, length: editor.string.utf16.count))
        field.stringValue = value
        delegate.controlTextDidChange?(Notification(name: NSControl.textDidChangeNotification, object: field))
        guard editor.string == value && field.stringValue == value else { throw FixtureError.invalid("INVALID_FIXTURE: native profile name not delivered") }
        return dispatchedAt
    }

    func testContinueScopeSwitchPreservesBothTouchedDrafts() throws {
        try withContinue { fixture, project, defaults in
            let editor = try self.continueEditor(fixture)
            try self.typeContinue("Chat scoped", in: fixture, editor: editor)
            let global = try self.changeScope(1, in: fixture)
            try self.typeContinue("Global scoped", in: fixture, editor: global)
            fixture.window.makeFirstResponder(nil)
            let chatKey = CommandemChat.continueTextProjectKey(project)
            _ = fixture.wait(1.5, until: { defaults.string(forKey: chatKey) == "Chat scoped" && defaults.string(forKey: CommandemChat.continueTextGlobalKey) == "Global scoped" })
            XCTAssertEqual(defaults.string(forKey: chatKey), "Chat scoped")
            XCTAssertEqual(defaults.string(forKey: CommandemChat.continueTextGlobalKey), "Global scoped")
        }
    }

    func testContinueResetBeforeDebounceCannotResurrectText() throws {
        try withContinue { fixture, project, defaults in
            let editor = try self.continueEditor(fixture)
            try self.typeContinue("Must not return", in: fixture, editor: editor)
            try self.press("Reset to automatic", in: fixture)
            let key = CommandemChat.continueTextProjectKey(project)
            _ = fixture.wait(0.2, until: { defaults.object(forKey: key) == nil })
            XCTAssertNil(defaults.object(forKey: key), "admitted Reset action did not remove the current key")
            fixture.pump(0.55)
            XCTAssertNil(defaults.object(forKey: key), "reset text resurrected after the cancelled debounce")
            XCTAssertEqual(defaults.string(forKey: CommandemChat.continueTextGlobalKey), "Fixture global")
        }
    }

    func testContinueUnmountFlushesBeforeQuietDeadline() throws {
        try withContinue { fixture, project, defaults in
            let editor = try self.continueEditor(fixture)
            let started = try self.typeContinue("Close scoped", in: fixture, editor: editor)
            let key = CommandemChat.continueTextProjectKey(project)
            guard ProcessInfo.processInfo.systemUptime - started < 0.4 else { throw FixtureError.invalid("INVALID_TIMING: edit dispatch consumed quiet deadline") }
            XCTAssertEqual(defaults.string(forKey: key), "Fixture initial", "text persisted before the unmount flush trigger")
            fixture.host.rootView = AnyView(Text("Synthetic editor unmounted"))
            fixture.host.layoutSubtreeIfNeeded()
            _ = fixture.wait(0.2, until: { defaults.string(forKey: key) == "Close scoped" })
            guard ProcessInfo.processInfo.systemUptime - started < 0.4 else { throw FixtureError.invalid("INVALID_TIMING: unmount observation exceeded400ms") }
            XCTAssertEqual(defaults.string(forKey: key), "Close scoped", "unmount did not flush before ordinary debounce")
        }
    }

    func testProfileBlurFlushUsesPrivateAppStorageBinding() throws {
        // This test's whole point is proving the name adapter did NOT fall
        // back to the literal UserDefaults.standard domain, so `standard`
        // here must be the real thing -- not an in-process surrogate that
        // would never be touched by that regression either way.
        let standard = try admitPrivateStandard(requireRealStandard: true)
        let old = standard.object(forKey: UserProfilePrefs.nameKey)
        standard.set("Private standard sentinel", forKey: UserProfilePrefs.nameKey)
        defer { if let old { standard.set(old, forKey: UserProfilePrefs.nameKey) } else { standard.removeObject(forKey: UserProfilePrefs.nameKey) } }
        try withProfile { fixture, defaults in
            let field = try self.profileField(fixture)
            let started = try self.typeProfile("Blurred profile", in: fixture, field: field, settleFocusBeforeTyping: true)
            guard ProcessInfo.processInfo.systemUptime - started < 0.4 else { throw FixtureError.invalid("INVALID_TIMING: edit dispatch consumed quiet deadline") }
            XCTAssertEqual(defaults.string(forKey: UserProfilePrefs.nameKey), "Fixture initial", "text persisted before the blur flush trigger")
            fixture.window.makeFirstResponder(nil)
            _ = fixture.wait(0.2, until: { defaults.string(forKey: UserProfilePrefs.nameKey) == "Blurred profile" })
            guard ProcessInfo.processInfo.systemUptime - started < 0.4 else { throw FixtureError.invalid("INVALID_TIMING: blur observation exceeded400ms") }
            XCTAssertEqual(defaults.string(forKey: UserProfilePrefs.nameKey), "Blurred profile")
            XCTAssertEqual(standard.string(forKey: UserProfilePrefs.nameKey), "Private standard sentinel", "name adapter ignored supplied AppStorage suite")
            XCTAssertEqual(defaults.string(forKey: UserProfilePrefs.colorKey), "#EF4444")
        }
    }

    func testProfileDoneFlushesBeforeQuietDeadline() throws {
        try withProfile { fixture, defaults in
            let field = try self.profileField(fixture)
            let started = try self.typeProfile("Done profile", in: fixture, field: field)
            guard ProcessInfo.processInfo.systemUptime - started < 0.4 else { throw FixtureError.invalid("INVALID_TIMING: edit dispatch consumed quiet deadline") }
            XCTAssertEqual(defaults.string(forKey: UserProfilePrefs.nameKey), "Fixture initial", "text persisted before the Done flush trigger")
            try self.press("Done", in: fixture)
            _ = fixture.wait(0.2, until: { defaults.string(forKey: UserProfilePrefs.nameKey) == "Done profile" })
            guard ProcessInfo.processInfo.systemUptime - started < 0.4 else { throw FixtureError.invalid("INVALID_TIMING: Done observation exceeded400ms") }
            XCTAssertEqual(defaults.string(forKey: UserProfilePrefs.nameKey), "Done profile")
        }
    }


    func testContinueWriterResetDoesNotReplayAnAcceptedOtherScope() throws {
        _ = try admitPrivateStandard()
        let suite = "commandem-s1-continue-writer-\(UUID().uuidString)"
        guard let defaults = ScratchDefaults(suiteName: suite) else { throw FixtureError.invalid("INVALID_FIXTURE: private writer suite unavailable") }
        defer { defaults.removePersistentDomain(forName: suite) }
        let project = "S1SyntheticWriter"
        let chatKey = CommandemChat.continueTextProjectKey(project)
        let globalKey = CommandemChat.continueTextGlobalKey
        let writer = ContinueTextScopeWriter(project: project, defaults: defaults)
        writer.write([.chat: "Chat accepted"])
        XCTAssertEqual(defaults.string(forKey: chatKey), "Chat accepted")
        defaults.set("External chat", forKey: chatKey)
        defaults.set("External global", forKey: globalKey)
        writer.write([.chat: "Chat accepted", .all: ""], resetting: .all)
        XCTAssertEqual(defaults.string(forKey: chatKey), "External chat", "reset of another scope replayed an already accepted raw value")
        XCTAssertNil(defaults.object(forKey: globalKey))
        // A later ordinary global save must also avoid replaying the old chat.
        writer.write([.chat: "Chat accepted", .all: "Global next"])
        XCTAssertEqual(defaults.string(forKey: chatKey), "External chat")
        XCTAssertEqual(defaults.string(forKey: globalKey), "Global next")
    }

    func testContinueWriterResetAlsoAcceptsActuallyPendingOtherScope() throws {
        _ = try admitPrivateStandard()
        let suite = "commandem-s1-continue-writer-\(UUID().uuidString)"
        guard let defaults = ScratchDefaults(suiteName: suite) else { throw FixtureError.invalid("INVALID_FIXTURE: private writer suite unavailable") }
        defer { defaults.removePersistentDomain(forName: suite) }
        let project = "S1SyntheticWriter"
        let chatKey = CommandemChat.continueTextProjectKey(project)
        let globalKey = CommandemChat.continueTextGlobalKey
        defaults.set("Initial global", forKey: globalKey)
        let writer = ContinueTextScopeWriter(project: project, defaults: defaults)
        writer.write([.chat: "  Pending chat  ", .all: ""], resetting: .all)
        XCTAssertEqual(defaults.string(forKey: chatKey), "Pending chat")
        XCTAssertNil(defaults.object(forKey: globalKey))
        defaults.set("External global", forKey: globalKey)
        writer.write([.chat: "  Pending chat  ", .all: ""], resetting: .all)
        XCTAssertNil(defaults.object(forKey: globalKey), "equal-valued Reset must still force deletion intent")
    }


    func testContinueTargetReplacementKeepsOldFlushInItsOriginalPrivateStore() throws {
        _ = try admitPrivateStandard() // Must precede CommandemChat construction.
        for changeProject in [false, true] {
            let suiteA = "commandem-s1-target-a-\(UUID().uuidString)"
            let suiteB = "commandem-s1-target-b-\(UUID().uuidString)"
            guard let defaultsA = ScratchDefaults(suiteName: suiteA),
                  let defaultsB = ScratchDefaults(suiteName: suiteB) else {
                throw FixtureError.invalid("INVALID_FIXTURE: target private suites unavailable")
            }
            let projectA = "S1SyntheticTargetA"
            let projectB = changeProject ? "S1SyntheticTargetB" : projectA
            let keyA = CommandemChat.continueTextProjectKey(projectA)
            let keyB = CommandemChat.continueTextProjectKey(projectB)
            defaultsA.set("Fixture initial", forKey: keyA)
            defaultsB.set("Fixture B", forKey: keyB)
            let chat = CommandemChat()
            let fixture = Mounted(AnyView(ContinueTextEditor(chat: chat, project: projectA, defaults: defaultsA)))
            defer {
                fixture.close()
                defaultsA.removePersistentDomain(forName: suiteA)
                defaultsB.removePersistentDomain(forName: suiteB)
            }
            let editorA = try self.continueEditor(fixture)
            let dispatchedAt = try self.typeContinue("Pending target A", in: fixture, editor: editorA)
            guard ProcessInfo.processInfo.systemUptime - dispatchedAt < 0.4 else {
                throw FixtureError.invalid("INVALID_TIMING: target-A edit consumed quiet deadline")
            }
            XCTAssertEqual(defaultsA.string(forKey: keyA), "Fixture initial", "target-A edit was already published before replacement")
            fixture.host.rootView = AnyView(ContinueTextEditor(chat: chat, project: projectB, defaults: defaultsB))
            var editorB: NSTextView?
            let loadedB = fixture.wait(1.5, until: {
                let editors = fixture.views().compactMap { $0 as? NSTextView }.filter { $0.isEditable && !$0.isFieldEditor }
                guard editors.count == 1, editors[0].string == "Fixture B" else { return false }
                editorB = editors[0]
                return true
            })
            XCTAssertTrue(loadedB, "replacement owner did not load its new target")
            guard let editorB else { return }
            _ = fixture.wait(1.5, until: { defaultsA.string(forKey: keyA) == "Pending target A" })
            XCTAssertEqual(defaultsA.string(forKey: keyA), "Pending target A", "old disappearance flush lost its original store")
            XCTAssertEqual(defaultsB.string(forKey: keyB), "Fixture B", "old pending write crossed into the new store")
            try self.typeContinue("Edited target B", in: fixture, editor: editorB)
            fixture.window.makeFirstResponder(nil)
            _ = fixture.wait(1.5, until: { defaultsB.string(forKey: keyB) == "Edited target B" })
            XCTAssertEqual(defaultsB.string(forKey: keyB), "Edited target B")
            XCTAssertEqual(defaultsA.string(forKey: keyA), "Pending target A", "new edit crossed into the old store")
        }
    }


    @MainActor
    private final class ProfileFocusObservation: NSObject {
        private(set) var began = 0
        private(set) var ended = 0
        @objc func didBegin(_ notification: Notification) { began += 1 }
        @objc func didEnd(_ notification: Notification) { ended += 1 }
    }

    // Diagnostic only: completion means both arms were observed, not that blur
    // correctness or the focus-publication hypothesis passed. The original
    // failing matching method above is retained byte-for-byte.
    func testObserveProfileBlurNativeLifecycleImmediateVersusSettledFocus() throws {
        var rows: [[String: Any]] = []
        for settled in [false, true] {
            try withProfile { fixture, defaults in
                let field = try self.profileField(fixture)
                let trace = ProfileFocusObservation()
                let center = NotificationCenter.default
                center.addObserver(trace, selector: #selector(ProfileFocusObservation.didBegin(_:)),
                    name: NSControl.textDidBeginEditingNotification, object: field)
                center.addObserver(trace, selector: #selector(ProfileFocusObservation.didEnd(_:)),
                    name: NSControl.textDidEndEditingNotification, object: field)
                defer { center.removeObserver(trace) }
                func identity(_ object: AnyObject?) -> String {
                    guard let object else { return "nil" }
                    return String(describing: ObjectIdentifier(object))
                }
                let initialResponder = identity(fixture.window.firstResponder)
                let initialEditor = field.currentEditor()
                let initialEditorIdentity = identity(initialEditor)
                let initiallyEditing = initialEditor != nil && initialEditor === fixture.window.firstResponder
                let focusAccepted = fixture.window.makeFirstResponder(field)
                guard focusAccepted, let editor = field.currentEditor() as? NSTextView,
                      let delegate = field.delegate,
                      delegate.responds(to: NSSelectorFromString("controlTextDidChange:")) else {
                    throw FixtureError.invalid("INVALID_FIXTURE: observed profile native focus/editor unavailable")
                }
                // Only the second arm allows the existing focus gain to reach
                // SwiftUI before typing. No key window, orderFront or HID.
                if settled { fixture.pump(0.03) }
                let beforeResponder = identity(fixture.window.firstResponder)
                let beforeEditor = identity(field.currentEditor())
                let beganBeforeEdit = trace.began
                let started = ProcessInfo.processInfo.systemUptime
                let value = settled ? "Settled observed profile" : "Immediate observed profile"
                editor.insertText(value, replacementRange: NSRange(location: 0, length: editor.string.utf16.count))
                field.stringValue = value
                delegate.controlTextDidChange?(Notification(name: NSControl.textDidChangeNotification, object: field))
                guard editor.string == value, field.stringValue == value else {
                    throw FixtureError.invalid("INVALID_FIXTURE: observed native profile edit was not delivered")
                }
                guard ProcessInfo.processInfo.systemUptime - started < 0.4 else {
                    throw FixtureError.invalid("INVALID_TIMING: observed edit consumed400ms before blur")
                }
                let oldStoreBeforeBlur = defaults.string(forKey: UserProfilePrefs.nameKey) == "Fixture initial"
                let blurAccepted = fixture.window.makeFirstResponder(nil)
                let afterBlurResponder = identity(fixture.window.firstResponder)
                let afterBlurEditor = identity(field.currentEditor())
                let published = fixture.wait(0.2, until: { defaults.string(forKey: UserProfilePrefs.nameKey) == value })
                let elapsed = ProcessInfo.processInfo.systemUptime - started
                guard elapsed < 0.4 else {
                    throw FixtureError.invalid("INVALID_TIMING: observed blur window exceeded400ms")
                }
                let focusAdmitted = trace.began > 0 || (initiallyEditing && initialEditor === editor)
                let lifecycleAdmitted = focusAccepted && blurAccepted && focusAdmitted
                    && trace.ended > 0 && field.currentEditor() == nil
                    && fixture.window.firstResponder !== editor
                rows.append([
                    "arm": settled ? "focus_settled_before_typing" : "immediate",
                    "visible": fixture.window.isVisible, "key_window": fixture.window.isKeyWindow,
                    "initial_responder": initialResponder, "initial_editor": initialEditorIdentity,
                    "initially_editing_exact_field": initiallyEditing,
                    "focus_admission": trace.began > 0 ? "new_begin_observed" : (focusAdmitted ? "existing_exact_editor_owned" : "not_admitted"),
                    "focus_accepted": focusAccepted, "blur_accepted": blurAccepted,
                    "responder_before_edit": beforeResponder, "editor_before_edit": beforeEditor,
                    "responder_after_blur": afterBlurResponder, "editor_after_blur": afterBlurEditor,
                    "begin_before_edit": beganBeforeEdit, "begin_total": trace.began, "end_total": trace.ended,
                    "native_lifecycle_admitted": lifecycleAdmitted,
                    "old_store_before_blur": oldStoreBeforeBlur,
                    "published_within_existing_window": published, "edit_to_observation_seconds": elapsed
                ])
                // Drain the already-existing ordinary debounce before releasing
                // this private suite. This is teardown, not a wider blur window.
                fixture.pump(0.45)
                rows[rows.count - 1]["published_after_ordinary_debounce_teardown"] = defaults.string(forKey: UserProfilePrefs.nameKey) == value
            }
        }
        let data = try JSONSerialization.data(withJSONObject: ["schema": 1, "diagnostic_only": true, "rows": rows], options: [.sortedKeys])
        print("S1_PROFILE_BLUR_OBSERVATION " + String(decoding: data, as: UTF8.self))
        XCTAssertEqual(rows.count, 2)
        guard rows.allSatisfy({ ($0["native_lifecycle_admitted"] as? Bool) == true }) else {
            throw FixtureError.invalid("INVALID_INSTRUMENT: native focus/blur lifecycle not admitted; retain categorical rows")
        }
    }

}
