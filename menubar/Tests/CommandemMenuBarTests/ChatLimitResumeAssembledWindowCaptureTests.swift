import AppKit
import Darwin
import Foundation
import Observation
import SwiftUI
import XCTest
@testable import CommandemMenuBar

// Opt-in owned native-window contents, not the main app/sidebar or a provider.
// Ordinary VoiceInput objects may be constructed/read-only menus evaluated;
// this fixture never invokes dictation, permission, recording or a mic menu.
@MainActor
final class ChatLimitResumeAssembledWindowCaptureTests: XCTestCase {
    private enum Invalid: Error { case admission, state, control, capture, unexpectedRequest }

    private struct Admission {
        let root: URL
        let images: URL
        init() throws {
            let env = ProcessInfo.processInfo.environment
            guard let raw = env["COMMANDEM_LIMIT_RESUME_ASSEMBLED_ROOT"] else {
                throw XCTSkip("opt-in owned limit-resume assembled-window capture")
            }
            root = URL(fileURLWithPath: raw).standardizedFileURL
            func checked(_ url: URL, mode: UInt16) throws {
                guard url.path == url.resolvingSymlinksInPath().path else { throw Invalid.admission }
                let a = try FileManager.default.attributesOfItem(atPath: url.path)
                guard a[.type] as? FileAttributeType == .typeDirectory,
                      (a[.ownerAccountID] as? NSNumber)?.uint32Value == getuid(),
                      (a[.posixPermissions] as? NSNumber)?.uint16Value == mode else { throw Invalid.admission }
            }
            try checked(root, mode: 0o700)
            let home = root.appendingPathComponent("home")
            let support = root.appendingPathComponent("state/commandem")
            images = root.appendingPathComponent("captures")
            for p in [home, support, images] { try checked(p, mode: 0o700) }
            guard env["HOME"] == home.path, env["CFFIXED_USER_HOME"] == home.path,
                  NSHomeDirectory() == home.path,
                  FileManager.default.homeDirectoryForCurrentUser.path == home.path,
                  ["COMMANDEM_HOME", "POLARIS_HOME", "COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR"]
                    .allSatisfy({ env[$0] == support.path }),
                  ["COMMANDEM_CLAUDE_BIN", "COMMANDEM_CODEX_BIN", "COMMANDEM_GEMINI_BIN"]
                    .allSatisfy({ env[$0] == "/usr/bin/false" }),
                  env["COMMANDEM_AGENT_RUN"]?.isEmpty != false,
                  env["COMMANDEM_PLUGIN"]?.isEmpty != false,
                  env["COMMANDEM_ISOLATE_COMPOSER"] == nil,
                  env["POLARIS_ISOLATE_COMPOSER"] == nil else { throw Invalid.admission }
            let marker = root.appendingPathComponent("LIMIT_RESUME_ASSEMBLED_ADMISSION")
            let a = try FileManager.default.attributesOfItem(atPath: marker.path)
            guard a[.type] as? FileAttributeType == .typeRegular,
                  (a[.ownerAccountID] as? NSNumber)?.uint32Value == getuid(),
                  (a[.posixPermissions] as? NSNumber)?.uint16Value == 0o600,
                  marker.path == marker.resolvingSymlinksInPath().path,
                  try String(contentsOf: marker, encoding: .utf8) == "synthetic-owned-pane-settings-capture-only\n"
            else { throw Invalid.admission }
        }
    }

    @MainActor private final class Client {
        var failStage = false
        var stages = 0
        var cancels = 0
        var inFlight = 0
        func perform(_ request: ChatLimitResumeRequest) async throws -> ChatLimitResumeReply {
            inFlight += 1
            defer { inFlight -= 1 }
            let id = request.id ?? ChatLimitResumeID.forEpisode(request.spec.binding.episode)
            let outcome: String
            switch request.action {
            case .stage:
                stages += 1
                if failStage { throw Invalid.state }
                outcome = "pending"
            case .cancel: cancels += 1; outcome = "cancelled"
            case .check, .release:
                XCTFail("INVALID_CAPTURE: future-reset fixture must not check or release")
                throw Invalid.unexpectedRequest
            }
            return ChatLimitResumeReply(schemaVersion: 1,
                result: .init(id: id, name: "synthetic-window", ready: false,
                              reason: "synthetic owned response", outcome: outcome, expiresAt: nil))
        }
    }

    @MainActor private final class ChangeWaiter {
        let condition: () -> Bool
        let arrived: XCTestExpectation
        var done = false
        init(_ condition: @escaping () -> Bool, _ arrived: XCTestExpectation) {
            self.condition = condition; self.arrived = arrived
        }
        func arm() {
            guard !done else { return }
            var ready = false
            withObservationTracking { ready = condition() } onChange: { [weak self] in
                Task { @MainActor [weak self] in self?.arm() }
            }
            if ready { done = true; arrived.fulfill() }
        }
    }

    @MainActor private final class Fixture {
        let admission: Admission
        let root: URL
        let preferences: AppTestDriverOwnedPreferences
        let previousJournal: URL?
        let model: CommandemModel
        let chat: CommandemChat
        let client = Client()
        let project = "Synthetic assembled limit reply"
        let session = "synthetic-session-" + UUID().uuidString.lowercased()
        let reset = Date().addingTimeInterval(3600)
        let host: NSHostingView<AnyView>
        let window: NSWindow
        var captured: [[String: Any]] = []

        init(_ admission: Admission) throws {
            self.admission = admission
            root = admission.root.appendingPathComponent("fixture-" + UUID().uuidString, isDirectory: true)
            try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                    attributes: [.posixPermissions: 0o700])
            preferences = try AppTestDriverOwnedPreferences(root: root)
            try preferences.installHook()
            let defaults = preferences.defaults
            defaults.set(false, forKey: ChatAutoContinuePrefs.defaultOnKey)
            defaults.set(false, forKey: ChatLifecyclePrefs.sendAtResetKey)
            defaults.set(false, forKey: "commandem.chatSuggestions")
            defaults.set(false, forKey: "commandem.chatSmartReplies")
            defaults.set(false, forKey: "commandem.chatModelNudge")
            previousJournal = InteractionEventJournal.pathOverride
            InteractionEventJournal.pathOverride = root.appendingPathComponent("events.jsonl")
            model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
                                   synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
            model.commandemPath = nil
            chat = CommandemChat()
            chat.registryProject = project
            chat.registryPreferenceKey = project
            chat.registryAgent = "claude"
            _ = NSApplication.shared
            host = NSHostingView(rootView: AnyView(EmptyView()))
            host.frame = NSRect(x: 0, y: 0, width: 1100, height: 850)
            window = NSWindow(contentRect: NSRect(x: 80, y: 80, width: 1100, height: 850),
                              styleMask: [.titled, .closable, .resizable], backing: .buffered, defer: false)
            window.title = "Synthetic owned usage-limit UI"
            window.isReleasedWhenClosed = false
            window.isRestorable = false
            window.contentView = host
        }
        func pane() -> ChatPaneView {
            ChatPaneView(project: project, model: model, chat: chat,
                mode: .constant("default"), chatModel: .constant("default"), chatEffort: .constant("default"),
                chatAgent: .constant("claude"), chatWorkbench: .constant(false), pick: .constant(.fresh),
                reloadNonce: .constant(0), findRequest: .constant(0))
        }
        func mountPane() {
            host.rootView = AnyView(pane().defaultAppStorage(preferences.defaults)
                .environment(\.accessibilityEnabled, true))
            window.orderFront(nil) // Never key/front-app/activate; this window only.
        }
        func event(_ value: [String: Any]) throws {
            chat.handle(try JSONSerialization.data(withJSONObject: value))
        }
        func reject(failStage: Bool) throws {
            client.failStage = failStage
            chat.notice = nil
            chat.setLastStartArgsForTesting(commandemPath: "/usr/bin/false", project: project, agent: "claude")
            chat.setSessionIDForTesting(session)
            let client = self.client
            chat.limitResumeClientForTesting = ChatLimitResumeClient { try await client.perform($0) }
            chat.limitResumeRestartForTesting = { _ in
                XCTFail("INVALID_CAPTURE: future-reset fixture must not restart")
                return false
            }
            try event(["event": "hello", "provider": "claude", "account": "default", "resumed": session])
            chat.busy = true
            try event(["event": "ratelimit", "rate_status": "rejected", "rate_type": "five_hour",
                       "resets_at": ISO8601DateFormatter().string(from: reset), "overage": false])
        }
        func mountSettings() throws {
            preferences.defaults.set("chat-defaults", forKey: "commandem.settingsTab")
            let gestures = GestureBindingSettingsModel(supportDirectoryURL: root.appendingPathComponent("gestures"))
            let voices = SpeechVoiceCatalog(provider: { [] })
            host.rootView = AnyView(SettingsWindowView(model: model, gestureBindings: gestures,
                speechVoiceCatalog: voices).defaultAppStorage(preferences.defaults)
                .environment(\.accessibilityEnabled, true))
            window.orderFront(nil)
        }
        func display() async {
            host.layoutSubtreeIfNeeded()
            await withCheckedContinuation { (continuation: CheckedContinuation<Void, Never>) in
                DispatchQueue.main.async { continuation.resume() }
            }
            host.layoutSubtreeIfNeeded(); window.displayIfNeeded()
        }
        func close() async {
            host.rootView = AnyView(EmptyView())
            // Keep the owned hook through SwiftUI onDisappear/task cancellation.
            // Draft flush is synchronous; no Settings edit/writer was admitted.
            await display()
            window.orderOut(nil); window.contentView = nil; window.close()
            await withCheckedContinuation { (continuation: CheckedContinuation<Void, Never>) in
                DispatchQueue.main.async { continuation.resume() }
            }
            chat.cancelLimitResume()
            if let controller = chat.limitResumeController { await controller.cancel() }
            chat.releaseQuotaHold(dispatch: false); chat.autoContinue = false; chat.stop()
            InteractionEventJournal.flushForTesting()
            InteractionEventJournal.pathOverride = previousJournal
            let noOwnedWriterWork = client.inFlight == 0 && model.commandemPath == nil
                && chat.processIdentifierForTesting == nil
            XCTAssertTrue(noOwnedWriterWork, "INVALID_CAPTURE: owned async client/process work remains")
            // No Settings action or draft edit is sent: pristine flushes do not
            // create writers. This is not a general transitive task-join claim.
            guard noOwnedWriterWork else { return } // Retain owned hook/domain on uncertainty.
            XCTAssertTrue(preferences.restoreHookAfterCleanup())
            XCTAssertTrue(preferences.removeOwnedDomainAfterCleanup(
                writersJoined: noOwnedWriterWork, windowsClosed: !window.isVisible))
            XCTAssertNil(chat.processIdentifierForTesting)
        }
    }

    private func wait(_ label: String, _ condition: @escaping () -> Bool) async throws {
        let arrived = expectation(description: label)
        let watcher = ChangeWaiter(condition, arrived)
        watcher.arm()
        await fulfillment(of: [arrived], timeout: 5)
        withExtendedLifetime(watcher) {}
        guard condition() else { throw Invalid.state }
    }
    private func display(_ fixture: Fixture) async {
        await fixture.display()
    }
    private func withFixture(_ body: (Fixture) async throws -> Void) async throws {
        let admission = try Admission() // Before AppKit/preferences constructors.
        let fixture = try Fixture(admission)
        do { try await body(fixture) }
        catch { await fixture.close(); throw error }
        await fixture.close()
    }
    private func objects(_ root: NSView) throws -> [NSObject] {
        var queue: [Any] = [root], seen = Set<ObjectIdentifier>(), result: [NSObject] = []
        while !queue.isEmpty {
            guard seen.count < 2000 else { throw Invalid.control }
            guard let object = queue.removeFirst() as? NSObject,
                  seen.insert(ObjectIdentifier(object)).inserted else { continue }
            result.append(object)
            if let accessible = object as? any NSAccessibilityProtocol {
                queue += accessible.accessibilityChildren() ?? []
                queue += accessible.accessibilityContents() ?? []
                queue += accessible.accessibilityChildrenInNavigationOrder() ?? []
            } else if (object as AnyObject).accessibilityRole != nil {
                queue += (object as AnyObject).accessibilityChildren?() ?? []
            }
            queue += object.accessibilityAttributeValue(.children) as? [Any] ?? []
            if let view = object as? NSView { queue += view.subviews }
        }
        return result
    }
    private func labels(_ object: NSObject) -> [String] {
        var result: [String] = []
        if let accessible = object as? any NSAccessibilityProtocol {
            result += [accessible.accessibilityLabel(), accessible.accessibilityTitle(),
                       accessible.accessibilityValue() as? String].compactMap { $0 }
        } else {
            let dynamic: AnyObject = object
            let selector = NSSelectorFromString("accessibilityValue")
            let value = object.responds(to: selector) ? object.perform(selector)?.takeUnretainedValue() : nil
            result += [dynamic.accessibilityLabel?(), dynamic.accessibilityTitle?(),
                       value as? String, (value as? NSAttributedString)?.string].compactMap { $0 }
        }
        if let field = object as? NSTextField { result.append(field.stringValue) }
        return result
    }
    private func has(_ text: String, in fixture: Fixture) throws -> Bool {
        try objects(fixture.host).contains { labels($0).contains(where: { $0.contains(text) }) }
    }
    private func pendingPredicate(_ fixture: Fixture) throws -> Bool {
        guard fixture.chat.limitResumeController?.pending != nil else { return false }
        return try has("Resume after this usage limit", in: fixture)
    }
    private func require(_ condition: Bool, _ message: String) throws {
        guard condition else { XCTFail(message); throw Invalid.state }
    }
    private func capture(_ name: String, fixture: Fixture) throws {
        try require(TestPrefsOverride.active === fixture.preferences.defaults, "INVALID_CAPTURE: owned hook changed")
        try require(!fixture.window.isKeyWindow, "INVALID_CAPTURE: fixture window became key")
        let support = fixture.root.appendingPathComponent(name, isDirectory: true)
        try FileManager.default.createDirectory(at: support, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        let result = try WindowSelfCapture.captureLatest(window: fixture.window, supportDirectory: support)
        guard result.opaqueFraction >= WindowSelfCapture.completenessFloor else { throw Invalid.capture }
        let destination = fixture.admission.images.appendingPathComponent(name + ".png")
        try Data(contentsOf: result.url).write(to: destination, options: .withoutOverwriting)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: destination.path)
        fixture.captured.append(["file": destination.lastPathComponent,
            "source": result.source == .windowServer ? "windowServer" : "viewHierarchy",
            "opaqueFraction": result.opaqueFraction, "requiresVisualReview": true])
    }
    private func manifest(_ name: String, fixture: Fixture) throws {
        let data = try JSONSerialization.data(withJSONObject: [
            "kind": "owned-native-window-pane-or-settings-contents", "captures": fixture.captured,
            "state_pass": true, "capture_acceptance": false, "visual_review_required": true,
            "mainAppChrome": false, "providerExecution": false, "dictationAction": false,
            "nativePopupOpened": false, "modelCLIPathNil": fixture.model.commandemPath == nil,
            "ownedHookStillInstalled": TestPrefsOverride.active === fixture.preferences.defaults],
            options: [.prettyPrinted, .sortedKeys])
        let url = fixture.admission.images.appendingPathComponent("CAPTURE-" + name + ".json")
        try data.write(to: url, options: .withoutOverwriting)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: url.path)
    }
    private func ready(_ fixture: Fixture) async throws {
        fixture.mountPane()
        try await wait("actual initial nil-CLI start completed") {
            fixture.chat.everStarted && fixture.chat.notice == "Connecting… (resolving the commandem binary)"
        }
        try require(fixture.chat.processIdentifierForTesting == nil && fixture.model.commandemPath == nil,
                    "INVALID_CAPTURE: initial nil-CLI start created process/path")
        try require(ChatAppearancePrefs.isolateComposerBar && !ChatPaneView.isolateComposer,
                    "INVALID_CAPTURE: default composer isolation changed")
    }

    func testActualPaneShowsPendingCardAndRealCancelRestoresPausedHold() async throws {
        try await withFixture { fixture in
            try await ready(fixture)
            try fixture.reject(failStage: false)
            let controller = try XCTUnwrap(fixture.chat.limitResumeController)
            try await wait("actual handler stage pending") { controller.pending?.phase == .pending }
            await display(fixture)
            try require(try pendingPredicate(fixture), "INVALID_CAPTURE: actual pane omitted pending card")
            try capture("assembled-limit-pending", fixture: fixture)
            let controls = try objects(fixture.host).filter { object in
                if let ax = object as? any NSAccessibilityProtocol {
                    return ax.accessibilityRole() == .button && labels(object).contains("Cancel")
                }
                let dynamic: AnyObject = object
                return dynamic.accessibilityRole?() == .button && labels(object).contains("Cancel")
            }
            try require(controls.count == 1, "INVALID_CAPTURE: require one actual Cancel control")
            let control = try XCTUnwrap(controls.first)
            let delivered: Bool
            if let ax = control as? any NSAccessibilityProtocol {
                try require(ax.isAccessibilityEnabled(), "INVALID_CAPTURE: actual Cancel disabled")
                delivered = ax.accessibilityPerformPress()
            } else {
                delivered = (control as AnyObject).accessibilityPerformPress?() == true
            }
            try require(delivered, "INVALID_CAPTURE: actual Cancel press was not delivered")
            try await wait("real Cancel retired intent") { controller.pending == nil }
            await display(fixture)
            try require(controller.pending == nil, "Cancel must retire the pending intent")
            // NEW screenshot contract: independent reviewers inspect the fresh
            // normal pending/cancelled originals for card/Cancel visibility.
            // No post-Cancel AX heading/title/value absence is asserted here.
            try require(fixture.chat.quotaHold != nil, "Cancel leaves the legitimate paused hold")
            try require(fixture.chat.limitResumeHoldDetail == nil, "explicit end must clear old scheduling detail")
            try require(fixture.client.cancels == 1, "INVALID_CAPTURE: actual cancel request count")
            try capture("assembled-limit-cancelled", fixture: fixture)
            try manifest("pending", fixture: fixture)
        }
    }

    func testActualPaneShowsScopedSchedulingFailureAfterRejectedStage() async throws {
        try await withFixture { fixture in
            try await ready(fixture)
            try fixture.reject(failStage: true)
            let controller = try XCTUnwrap(fixture.chat.limitResumeController)
            try await wait("actual failed stage cleaned up") {
                controller.pending == nil && controller.schedulingIssue != nil
            }
            await display(fixture)
            let detail = try XCTUnwrap(fixture.chat.limitResumeHoldDetail)
            try require(try has(detail, in: fixture), "INVALID_CAPTURE: actual hold omitted failure explanation")
            try require(!(try pendingPredicate(fixture)), "INVALID_CAPTURE: failure retained pending card")
            try require(fixture.chat.quotaHold != nil && fixture.client.cancels == 1, "INVALID_CAPTURE: failure cleanup/hold missing")
            try capture("assembled-limit-stage-failed", fixture: fixture)
            try manifest("stage-failed", fixture: fixture)
        }
    }

    private func flattened(_ items: [DeferredMenu.Item]) -> [DeferredMenu.Item] {
        items.flatMap { [$0] + flattened($0.submenu ?? []) }
    }
    private func menuItems(_ fixture: Fixture) -> [DeferredMenu.Item] {
        let command = ComposerCommandMenu(project: fixture.project, chat: fixture.chat,
            state: ComposerChatState(fixture.chat), model: fixture.model,
            chatAgent: .constant("claude"), chatModel: .constant("default"), chatEffort: .constant("default"),
            switchOnFlag: .constant(false), flagFallbackModel: .constant("opus"), pick: .constant(.fresh),
            models: ["default"], efforts: ["default"], attachImage: {}, forkConversation: {}, exportConversation: {})
        return flattened(command.menuItems()) + ComposerControlsCluster.autoContinueItems(chat: fixture.chat, model: fixture.model)
    }
    func testActualSettingsFormAndProductionMenusRespectGlobalOff() async throws {
        try await withFixture { fixture in
            try fixture.mountSettings()
            await display(fixture)
            let title = "Resume after limit (this tab)"
            let on = menuItems(fixture).filter { $0.title == title }
            try require(on.count == 2 && on.allSatisfy { $0.checked && !$0.disabled }, "INVALID_CAPTURE: actual enabled menu builders")
            try capture("assembled-limit-settings-default-on", fixture: fixture)
            // Remount a pristine actual Form; no settings writer or CLI action.
            fixture.host.rootView = AnyView(EmptyView())
            await display(fixture)
            fixture.preferences.defaults.set(false, forKey: ChatLimitResumePrefs.defaultKey)
            try fixture.mountSettings()
            await display(fixture)
            let off = menuItems(fixture).filter { $0.title == title }
            try require(off.count == 2 && off.allSatisfy { !$0.checked && $0.disabled }, "INVALID_CAPTURE: actual global-off menu builders")
            for item in on { try XCTUnwrap(item.action)() } // stale actions still refuse global off
            try require(!ChatLimitResumePrefs.enabled(for: fixture.chat.registryPreferenceKey)
                && fixture.chat.limitResumeController == nil, "INVALID_CAPTURE: global off admitted an intent")
            try capture("assembled-limit-settings-global-off", fixture: fixture)
            fixture.preferences.defaults.set(true, forKey: ChatLimitResumePrefs.defaultKey)
            XCTAssertTrue(ChatLimitResumePrefs.enabled(for: fixture.chat.registryPreferenceKey), "stale menu must not have written a tab opt-out")
            try manifest("settings", fixture: fixture)
        }
    }
}
