import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Baseline-compatible normal-pane controls: only existing production APIs.
/// Injects synthetic NDJSON after observing nil-binary startup; no CLI/provider,
/// registry registration, desktop capture, global input or owner focus.
@MainActor
final class ChatPrivacyIssueBannerTests: XCTestCase {
    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: .init(x: -10000, y: -10000), size: frameRect.size)
        }
    }

    @MainActor private final class Fixture {
        let project = "privacy-banner-fixture-" + UUID().uuidString
        let suite = "privacy-banner-prefs-" + UUID().uuidString
        let root: URL
        let defaults: UserDefaults
        let previousDefaults: UserDefaults?
        let previousEnvironment: [String: String?]
        let model: CommandemModel
        let chat: CommandemChat
        let host: NSHostingView<AnyView>
        let window: OffscreenWindow
        static let draft = "Synthetic unsent privacy fixture draft"

        init(provider: String = "codex") throws {
            if let expected = ProcessInfo.processInfo.environment["COMMANDEM_PRIVACY_EXPECT_HOME"],
               NSHomeDirectory() != expected {
                throw NSError(domain: "PrivacyFixture", code: 1,
                              userInfo: [NSLocalizedDescriptionKey: "Private Foundation home was not delivered"])
            }
            root = FileManager.default.temporaryDirectory.appendingPathComponent("privacy-banner-" + UUID().uuidString)
            try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                   attributes: [.posixPermissions: 0o700])
            previousEnvironment = Dictionary(uniqueKeysWithValues:
                ["COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR"].map { ($0, ProcessInfo.processInfo.environment[$0]) })
            for key in previousEnvironment.keys { setenv(key, root.path, 1) }
            defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
            previousDefaults = TestPrefsOverride.active
            TestPrefsOverride.active = defaults
            ChatDraftPrefs.setDraft(Self.draft, for: project)
            model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
                                       synchronizeManifestPreferences: false)
            model.commandemPath = nil
            chat = CommandemChat()
            _ = NSApplication.shared
            host = NSHostingView(rootView: AnyView(ChatPaneView(project: project, model: model, chat: chat,
                mode: .constant("default"), chatModel: .constant("default"), chatEffort: .constant("default"),
                chatAgent: .constant(provider), chatWorkbench: .constant(false), pick: .constant(.fresh),
                reloadNonce: .constant(0), findRequest: .constant(0))
                .defaultAppStorage(defaults).environment(\.accessibilityEnabled, true)))
            host.frame = NSRect(x: 0, y: 0, width: 1100, height: 850)
            window = OffscreenWindow(contentRect: .init(x: -10000, y: -10000, width: 1100, height: 850),
                                     styleMask: [.borderless], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.contentView = host
            window.setIsVisible(true)
            host.layoutSubtreeIfNeeded()
        }

        func close() {
            // Deliver onDisappear while this fixture's prefs/state are still
            // installed, and drain its hosting update before native teardown.
            host.rootView = AnyView(EmptyView())
            host.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.01))
            window.orderOut(nil)
            window.contentView = nil
            window.close()
            chat.stop()
            RunLoop.main.run(until: Date().addingTimeInterval(0.01))
            TestPrefsOverride.active = previousDefaults
            defaults.removePersistentDomain(forName: suite)
            for (key, value) in previousEnvironment {
                if let value { setenv(key, value, 1) } else { unsetenv(key) }
            }
            try? FileManager.default.removeItem(at: root)
        }
    }

    private func objects(_ host: NSView) -> [NSObject] {
        var queue: [Any] = [host], seen = Set<ObjectIdentifier>(), result: [NSObject] = []
        // The one-notice row opens the original privacy/error leaf lazily in
        // an attached popover. Stay inside this fixture's window hierarchy;
        // never enumerate NSApp.windows or another chat's controls.
        var windows = host.window?.childWindows ?? []
        var seenWindows = Set<ObjectIdentifier>()
        while !windows.isEmpty {
            let window = windows.removeFirst()
            guard seenWindows.insert(ObjectIdentifier(window)).inserted else { continue }
            if let content = window.contentView { queue.append(content) }
            windows += window.childWindows ?? []
        }
        while !queue.isEmpty, seen.count < 2000 {
            guard let object = queue.removeFirst() as? NSObject,
                  seen.insert(ObjectIdentifier(object)).inserted else { continue }
            result.append(object)
            if let accessible = object as? any NSAccessibilityProtocol {
                queue += accessible.accessibilityChildren() ?? []
                queue += accessible.accessibilityContents() ?? []
            } else if (object as AnyObject).accessibilityRole != nil {
                queue += (object as AnyObject).accessibilityChildren?() ?? []
            }
            // AppKit may include text links in this array despite the SDK's
            // narrower element type. Traverse the actual objects.
            let navigationOrder = NSSelectorFromString("accessibilityChildrenInNavigationOrder")
            if object.responds(to: navigationOrder),
               let children = object.perform(navigationOrder)?.takeUnretainedValue() as? NSArray {
                queue += children.map { $0 }
            }
            queue += object.accessibilityAttributeValue(.children) as? [Any] ?? []
            if let view = object as? NSView { queue += view.subviews }
        }
        return result
    }

    private func hasText(_ text: String, in host: NSView) -> Bool {
        objects(host).contains { object in
            if let textView = object as? NSTextView, textView.string == text { return true }
            return labels(object).contains(text)
        }
    }

    private func labels(_ object: NSObject) -> [String] {
        var fields: [String?]
        if let ax = object as? any NSAccessibilityProtocol {
            fields = [ax.accessibilityLabel(), ax.accessibilityTitle(), ax.accessibilityValue() as? String]
        } else {
            let dynamic: AnyObject = object
            // Same object-valued selector bridge as ChatInterruptedNoticeTests:
            // AppKit imports incompatible accessibilityValue return types, and
            // SwiftUI virtual AX elements need the modern getter, not legacy
            // accessibilityAttributeValue(.value).
            let selector = NSSelectorFromString("accessibilityValue")
            let value = object.responds(to: selector)
                ? object.perform(selector)?.takeUnretainedValue() : nil
            fields = [dynamic.accessibilityLabel?(), dynamic.accessibilityTitle?(),
                      value as? String, (value as? NSAttributedString)?.string]
        }
        if let field = object as? NSTextField { fields.append(field.stringValue) }
        return fields.compactMap { $0 }
    }

    private func buttons(_ title: String, in host: NSView) -> [NSObject] {
        objects(host).filter { object in
            if let ax = object as? any NSAccessibilityProtocol {
                return ax.accessibilityRole() == .button && labels(object).contains(title)
            }
            let dynamic: AnyObject = object
            return dynamic.accessibilityRole?() == .button && labels(object).contains(title)
        }
    }

    private func renderTurn(_ host: NSView) {
        host.layoutSubtreeIfNeeded()
        // A main-actor Task.yield does not promise a native run-loop/display
        // turn. The semantic condition, rather than this interval, grades it.
        RunLoop.main.run(until: Date().addingTimeInterval(0.01))
        host.layoutSubtreeIfNeeded()
    }

    private func diagnose(_ fixture: Fixture) {
        print("PRIVACY_UI_INSTRUMENT errorPresent=\(fixture.chat.lastError != nil) reconnect=\(fixture.chat.reconnectStatus != nil) quota=\(fixture.chat.quotaHold != nil)")
        // Only this fixture's nonkey, synthetic host. No system AX traversal.
        let observed = objects(fixture.host)
        print("PRIVACY_UI_INSTRUMENT objectCount=\(observed.count) enumerationCap=2000")
        for (index, object) in observed.prefix(300).enumerated() {
            let role: String
            if let ax = object as? any NSAccessibilityProtocol {
                role = ax.accessibilityRole()?.rawValue ?? "nil"
            } else {
                role = (object as AnyObject).accessibilityRole?()?.rawValue ?? "nil"
            }
            let frame = (object as? NSView).map { NSStringFromRect($0.frame) } ?? "virtual"
            let fields = labels(object).map { String($0.prefix(100)) }
            let description = object.accessibilityAttributeValue(NSAccessibility.Attribute(rawValue: "AXDescription")) as? String ?? ""
            print("PRIVACY_UI_INSTRUMENT node=\(index) class=\(NSStringFromClass(type(of: object))) role=\(role) frame=\(frame) description=\(String(description.prefix(100))) text=\(fields)")
        }
    }

    /// Bounded semantic wait, never a delay interpreted as successful delivery.
    private func require(_ label: String, fixture: Fixture,
                         openingDetails headline: String? = nil,
                         _ condition: () -> Bool) -> Bool {
        let deadline = Date().addingTimeInterval(4)
        var reviewed = headline == nil
        while Date() < deadline {
            renderTurn(fixture.host)
            // Review navigation and the original detail predicate share this
            // one existing deadline. Missing Review can never admit a detail.
            if !reviewed, let headline,
               hasText(headline, in: fixture.host),
               buttons("Review", in: fixture.host).count == 1 {
                guard press("Review", fixture: fixture) else { return false }
                reviewed = true
            }
            if reviewed && condition() { return true }
        }
        diagnose(fixture)
        XCTFail("INVALID_INSTRUMENT: missing witness: " + label)
        return false
    }

    private func ready(_ fixture: Fixture) -> Bool {
        guard require("normal pane nil-binary startup", fixture: fixture, { fixture.chat.everStarted }) else { return false }
        XCTAssertFalse(fixture.chat.isRunning)
        return require("native composer draft", fixture: fixture) {
            self.hasText(Fixture.draft, in: fixture.host)
        }
    }

    func testLegacyErrorKeepsNormalReconnectSurface() throws {
        let fixture = try Fixture()
        defer { fixture.close() }
        guard ready(fixture) else { return }
        fixture.chat.handle(Data(#"{"event":"error","message":"Synthetic legacy chat failure"}"#.utf8))
        guard require("legacy normal error row", fixture: fixture, {
            self.buttons("Retry", in: fixture.host).count == 1 &&
                self.hasText("Synthetic legacy chat failure", in: fixture.host)
        }) else { return }
        print("PRIVACY_UI_INSTRUMENT LEGACY_RENDER_WITNESS_PASS")
        XCTAssertTrue(buttons("Privacy settings", in: fixture.host).isEmpty)
        XCTAssertTrue(hasText(Fixture.draft, in: fixture.host))
        XCTAssertFalse(fixture.chat.isRunning)
    }

    func testLaunchAndDisconnectErrorsKeepRawDetailCollapsed() throws {
        for (provider, raw, title, cause) in [
            ("acp:copilot", "copilot ACP disconnected during initialize: EOF (env: node: No such file or directory)",
             "Copilot couldn't start", "Node.js wasn't found on Commandem's search path."),
            ("codex", "Codex disconnected before turn completion: EOF",
             "Codex disconnected", "The agent closed the connection before the reply finished."),
        ] {
            let fixture = try Fixture(provider: provider)
            defer { fixture.close() }
            guard ready(fixture) else { return }
            fixture.chat.handle(try JSONSerialization.data(withJSONObject: ["event": "error", "message": raw]))
            guard require("launch failure detail", fixture: fixture, {
                self.buttons("Reconnect", in: fixture.host).count == 1
            }) else { return }
            XCTAssertTrue(hasText(title, in: fixture.host), "The headline identifies what happened")
            XCTAssertTrue(hasText(cause, in: fixture.host), "The cause uses plain language")
            XCTAssertTrue(hasText("Details", in: fixture.host), "The diagnostic is available on request")
            XCTAssertFalse(hasText("Chat error: " + raw, in: fixture.host))
            XCTAssertFalse(hasText(raw, in: fixture.host))
        }
    }

    func testPrivacyErrorUsesContextualSurfaceInsteadOfReconnect() throws {
        let fixture = try Fixture()
        defer { fixture.close() }
        guard ready(fixture) else { return }
        fixture.chat.handle(Data(#"{"event":"error","message":"SYNTHETIC_PRIVATE_DIAGNOSTIC","privacy":{"kind":"blocked","phase":"startup","audit_failed":false}}"#.utf8))
        // Witness existing error handling reached a terminal state. The surface
        // assertions below are the semantic RED on the unchanged source.
        XCTAssertFalse(fixture.chat.busy)
        guard require("delivered error is rendered", fixture: fixture,
                      openingDetails: "Privacy needs your attention", {
            self.hasText("Privacy blocked this request", in: fixture.host) ||
                self.hasText("Chat error: SYNTHETIC_PRIVATE_DIAGNOSTIC", in: fixture.host)
        }) else { return }
        print("PRIVACY_UI_INSTRUMENT ERROR_RENDER_WITNESS_PASS")
        XCTAssertTrue(hasText("Privacy blocked this request", in: fixture.host), "PRIVACY_CONTEXT_CONTRACT")
        XCTAssertEqual(buttons("Privacy settings", in: fixture.host).count, 1, "PRIVACY_SETTINGS_CONTRACT")
        XCTAssertEqual(buttons("Dismiss", in: fixture.host).count, 1, "PRIVACY_DISMISS_CONTRACT")
        XCTAssertTrue(buttons("Retry", in: fixture.host).isEmpty && buttons("Reconnect", in: fixture.host).isEmpty, "PRIVACY_NO_RECONNECT_CONTRACT")
        XCTAssertFalse(hasText("Chat error: SYNTHETIC_PRIVATE_DIAGNOSTIC", in: fixture.host), "PRIVACY_SAFE_COPY_CONTRACT")
        XCTAssertTrue(hasText(Fixture.draft, in: fixture.host))
        XCTAssertEqual(ChatDraftPrefs.draft(for: fixture.project), Fixture.draft)
        XCTAssertFalse(fixture.chat.isRunning)
    }

    private func press(_ title: String, fixture: Fixture) -> Bool {
        let matches = buttons(title, in: fixture.host)
        XCTAssertEqual(matches.count, 1, "mounted privacy action must be unique")
        guard matches.count == 1, let target = matches.first else { return false }
        let delivered: Bool
        if let ax = target as? any NSAccessibilityProtocol {
            XCTAssertTrue(ax.isAccessibilityEnabled())
            delivered = ax.accessibilityPerformPress()
        } else {
            delivered = (target as AnyObject).accessibilityPerformPress?() == true
        }
        XCTAssertTrue(delivered, "in-process mounted privacy action must be delivered")
        renderTurn(fixture.host)
        return delivered
    }

    func testMountedPrivacyActionsOpenSecurityAndDismissWithoutChangingDraft() throws {
        let fixture = try Fixture()
        defer { fixture.close() }
        guard ready(fixture) else { return }
        fixture.chat.handle(Data(#"{"event":"error","message":"SYNTHETIC_PRIVATE_DIAGNOSTIC","privacy":{"kind":"blocked","phase":"startup","audit_failed":false}}"#.utf8))
        guard require("privacy banner before actions", fixture: fixture,
                      openingDetails: "Privacy needs your attention", {
            self.hasText("Privacy blocked this request", in: fixture.host)
        }) else { return }
        let occurrence = try XCTUnwrap(fixture.chat.privacyIssue)
        XCTAssertNil(fixture.model.pendingWindowCommand)
        guard press("Privacy settings", fixture: fixture) else { return }
        XCTAssertEqual(fixture.model.pendingWindowCommand, "settings")
        XCTAssertEqual(fixture.defaults.string(forKey: "commandem.settingsTab"), SettingsSection.security.rawValue)
        XCTAssertEqual(fixture.chat.privacyIssue?.id, occurrence.id)
        XCTAssertTrue(hasText(Fixture.draft, in: fixture.host))
        XCTAssertFalse(fixture.chat.isRunning)
        guard press("Dismiss", fixture: fixture) else { return }
        guard require("dismissed exact occurrence", fixture: fixture, {
            fixture.chat.privacyIssue == nil && !self.hasText("Privacy blocked this request", in: fixture.host)
        }) else { return }
        XCTAssertTrue(hasText(Fixture.draft, in: fixture.host))
        XCTAssertEqual(ChatDraftPrefs.draft(for: fixture.project), Fixture.draft)
        XCTAssertTrue(buttons("Retry", in: fixture.host).isEmpty && buttons("Reconnect", in: fixture.host).isEmpty)
        XCTAssertFalse(fixture.chat.isRunning)
    }

    func testMountedImageAndAuditWarningsHaveHealthyOpposites() throws {
        let fixture = try Fixture()
        defer { fixture.close() }
        guard ready(fixture) else { return }
        let id = UUID()
        let warning = "Images were not re-attached. Add them again before sending."
        let audit = "The privacy audit could not complete."
        func mount(images: Bool, auditFailed: Bool) {
            fixture.host.rootView = AnyView(ChatPrivacyIssueBanner(issue: .init(id: id,
                kind: .checkFailed, phase: .turn, auditFailed: auditFailed,
                imagesNotReattached: images), onSettings: {}, onDismiss: {})
                .equatable().environment(\.accessibilityEnabled, true))
        }
        mount(images: true, auditFailed: true)
        guard require("fixed image and audit warnings", fixture: fixture, {
            self.hasText("Privacy check could not complete", in: fixture.host) &&
                self.hasText(warning, in: fixture.host) && self.hasText(audit, in: fixture.host)
        }) else { return }
        XCTAssertEqual(buttons("Privacy settings", in: fixture.host).count, 1)
        XCTAssertEqual(buttons("Dismiss", in: fixture.host).count, 1)
        XCTAssertTrue(buttons("Retry", in: fixture.host).isEmpty && buttons("Reconnect", in: fixture.host).isEmpty)
        mount(images: false, auditFailed: false)
        guard require("healthy warning opposites on same host", fixture: fixture, {
            self.hasText("Privacy check could not complete", in: fixture.host) &&
                !self.hasText(warning, in: fixture.host) && !self.hasText(audit, in: fixture.host)
        }) else { return }
        XCTAssertEqual(buttons("Privacy settings", in: fixture.host).count, 1)
        XCTAssertEqual(buttons("Dismiss", in: fixture.host).count, 1)
    }

    func testMountedTurnRefusalAppendsOriginalTextToEditableComposerAndPersistsIt() throws {
        let fixture = try Fixture()
        defer { fixture.close() }
        guard ready(fixture) else { return }
        func editableComposer(_ expected: String) -> Bool {
            objects(fixture.host).contains { object in
                guard let text = object as? NSTextView else { return false }
                return text.isEditable && text.string == expected &&
                    !text.isHiddenOrHasHiddenAncestor && !text.visibleRect.isEmpty
            }
        }
        guard require("existing visible editable composer", fixture: fixture, {
            editableComposer(Fixture.draft)
        }) else { return }
        let refusedText = "Synthetic refused original plain request"
        let refused = CommandemChat.ChatMessage(role: "user", text: "Synthetic refused display label",
            originalPlainText: refusedText, hadImages: false)
        fixture.chat.messages = [refused]
        fixture.chat.busy = true
        XCTAssertNil(fixture.chat.pendingDraft)
        XCTAssertNil(fixture.chat.processIdentifierForTesting)
        fixture.chat.handle(Data(#"{"event":"error","message":"SYNTHETIC_PRIVATE_DIAGNOSTIC","privacy":{"kind":"blocked","phase":"turn","audit_failed":false}}"#.utf8))
        let expected = Fixture.draft + "\n" + refusedText
        guard require("refused original appended to visible editable composer", fixture: fixture,
                      openingDetails: "Privacy needs your attention", {
            editableComposer(expected) && fixture.chat.pendingDraft == nil &&
                self.hasText("Privacy blocked this request", in: fixture.host)
        }) else { return }
        // The real pane's existing debounce owns persistence. Wait for its
        // exact value rather than interpreting an elapsed delay as success.
        guard require("combined composer draft persisted", fixture: fixture, {
            ChatDraftPrefs.draft(for: fixture.project) == expected
        }) else { return }
        XCTAssertFalse(fixture.chat.busy)
        XCTAssertNil(fixture.chat.pendingDraft)
        XCTAssertNil(fixture.chat.pendingResend)
        XCTAssertNil(fixture.chat.processIdentifierForTesting)
        XCTAssertFalse(fixture.chat.isRunning)
        XCTAssertEqual(fixture.chat.messages.first(where: { $0.id == refused.id })?.text, refused.text)
        XCTAssertTrue(buttons("Retry", in: fixture.host).isEmpty && buttons("Reconnect", in: fixture.host).isEmpty)
    }
    func testMountedBusyPrivacyFailureExplainsOverridePrerequisite() throws {
        let fixture = try Fixture()
        defer { fixture.close() }
        guard ready(fixture) else { return }
        fixture.chat.busy = true
        fixture.chat.handle(Data(#"{"event":"error","message":"SYNTHETIC_PRIVATE_DIAGNOSTIC","privacy":{"kind":"review_required","phase":"steer","audit_failed":false}}"#.utf8))
        guard require("existing busy privacy banner before explanation", fixture: fixture,
                      openingDetails: "Privacy needs your attention", {
            self.hasText("Privacy review is required", in: fixture.host) &&
                self.buttons("Start with project privacy override", in: fixture.host).count == 1
        }) else { return }
        XCTAssertTrue(hasText("Wait for the current reply to finish, or use Stop. Then start with the project privacy override and resend your correction.", in: fixture.host),
                      "PRIVACY_BUSY_RECOVERY_MISSING: a disabled action must visibly name its prerequisite")
        XCTAssertTrue(fixture.chat.busy, "showing recovery must not stop the original reply")
        XCTAssertTrue(hasText(Fixture.draft, in: fixture.host))
        XCTAssertNil(fixture.chat.processIdentifierForTesting)
        XCTAssertNil(fixture.chat.pendingResend)
    }

    func testMountedIdlePrivacyFailureExplainsUnavailableConnection() throws {
        let fixture = try Fixture()
        defer { fixture.close() }
        guard ready(fixture) else { return }
        fixture.chat.handle(Data(#"{"event":"error","message":"SYNTHETIC_PRIVATE_DIAGNOSTIC","privacy":{"kind":"review_required","phase":"startup","audit_failed":false}}"#.utf8))
        guard require("existing idle privacy banner before explanation", fixture: fixture,
                      openingDetails: "Privacy needs your attention", {
            self.hasText("Privacy review is required", in: fixture.host) &&
                self.buttons("Start with project privacy override", in: fixture.host).count == 1
        }) else { return }
        XCTAssertTrue(hasText("The local Commandem connection is unavailable. A project privacy override session cannot start here yet.", in: fixture.host),
                      "PRIVACY_CONNECTION_RECOVERY_MISSING: unavailable connection must not look like a busy reply")
        XCTAssertFalse(hasText("Wait for the current reply to finish, or use Stop. Then start with the project privacy override and resend your correction.", in: fixture.host))
        XCTAssertFalse(fixture.chat.busy)
        XCTAssertTrue(hasText(Fixture.draft, in: fixture.host))
        XCTAssertNil(fixture.chat.processIdentifierForTesting)
        XCTAssertNil(fixture.chat.pendingResend)
    }

}
