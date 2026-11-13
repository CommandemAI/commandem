import AppKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Host-only acceptance criteria, written before the owner-start treatment:
/// - the existing generic mounted start launches only the private fake CLI;
/// - the current collapsed privacy notice opens its original detail through
///   the real Review action, then exposes the explicit owner action;
/// - that real AX action launches once with both versioned authorization flags;
/// - a later ordinary reconnect never copies that one-shot authority;
/// - neither start writes a queued request; every owned fake child is closed.
/// Composer/automatic origin assertions are subsequent candidate observations:
/// their untreated RED is not claimed independently of the missing owner action.
/// These tests do not establish provider admission, settings eligibility or
/// installed-app pixels. The coordinator runs the native RED/GREEN on the host.
@MainActor
final class ChatPrivacyOwnerStartHostTests: XCTestCase {
    @MainActor private final class Driver {
        var pane: ChatPaneView?
    }

    @MainActor private final class Fixture {
        let project = "privacy-owner-host-" + UUID().uuidString
        let root: URL
        let executable: URL
        let journal: URL
        let namespace: String
        let suite = "commandem-privacy-owner-host-" + UUID().uuidString
        let defaults: UserDefaults
        let priorDefaults: UserDefaults?
        let priorJournal: URL?
        let environment: [String: String?]
        let driver = Driver()
        let model: CommandemModel
        let state: ProjectViewState
        let chat: CommandemChat
        let host: NSHostingView<AnyView>
        let window: NSWindow

        init() throws {
            if let expected = ProcessInfo.processInfo.environment["COMMANDEM_PRIVACY_EXPECT_HOME"],
               NSHomeDirectory() != expected {
                throw NSError(domain: "PrivacyOwnerHost", code: 1,
                              userInfo: [NSLocalizedDescriptionKey: "Private Foundation HOME was not delivered"])
            }
            root = FileManager.default.temporaryDirectory
                .appendingPathComponent(project, isDirectory: true)
            executable = root.appendingPathComponent("fake-commandem")
            journal = root.appendingPathComponent("interaction.jsonl")
            namespace = ChatRegistry.chatTabKey(
                paneKey: ChatRegistry.storageKey(for: project, secondary: true), tab: 1)
            try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                    attributes: [.posixPermissions: 0o700])
            func quoted(_ text: String) -> String {
                "'" + text.replacingOccurrences(of: "'", with: "'\\''") + "'"
            }
            // Only shell builtins run. No vendor, Python, sleep, networking or
            // helper grandchild exists. EOF/TERM closes this owned IPC peer.
            let script = """
            #!/bin/sh
            umask 077
            [ "$1" = chat ] || { printf '%s\\n' '{}'; exit 0; }
            fixture=\(quoted(root.path))
            id=$$
            printf '%s\\n' "$@" > "$fixture/$id.argv"
            trap 'printf "%s\\n" closed > "$fixture/$id.exit"' EXIT
            trap 'exit 0' TERM INT HUP
            provider=claude
            resumed=''
            previous=''
            for arg in "$@"; do
              [ "$previous" = --agent ] && provider="$arg"
              [ "$previous" = --resume ] && resumed="$arg"
              previous="$arg"
            done
            printf '%s\\n' "{\\"event\\":\\"hello\\",\\"provider\\":\\"$provider\\",\\"resumed\\":\\"$resumed\\",\\"incognito\\":false}"
            printf '%s\\n' '{"event":"session","session_id":"privacy-owner-fixture-session"}'
            printf '%s\\n' '{"event":"ready"}'
            while IFS= read -r line; do
              printf '%s\\n' "$line" >> "$fixture/$id.stdin"
              printf '%s\\n' '{"event":"result"}'
            done
            """
            try script.write(to: executable, atomically: true, encoding: .utf8)
            try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)
            defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
            priorDefaults = TestPrefsOverride.active
            priorJournal = InteractionEventJournal.pathOverride
            environment = Dictionary(uniqueKeysWithValues:
                ["COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR"].map { key in
                    (key, getenv(key).map { String(cString: $0) })
                })
            TestPrefsOverride.active = defaults
            for key in environment.keys { setenv(key, root.path, 1) }
            defaults.set(false, forKey: ChatTransportPrefs.enabledKey)
            ChatAutoContinuePrefs.setDefaultOn(false)
            ChatAutoContinuePrefs.setArmed(false, for: project)
            defaults.set("off", forKey: ChatAutoContinuePrefs.restartModeKey)
            ChatAgentPrefs.setAgent("codex", for: namespace)
            AgentAccountPrefs.set("default", agent: "codex", for: project, preferenceKey: namespace)
            ChatPickPrefs.setPick(.fresh, for: namespace, agent: "codex")
            PrivacyModePrefs.set(.standard, project: project, paneKey: namespace)
            InteractionEventJournal.pathOverride = journal
            InteractionEventJournal.resetForTesting()
            model = CommandemModel()
            model.commandemPath = executable.path
            state = ChatRegistry.shared.viewState(project: project, key: namespace)
            state.chatAgent = "codex"
            state.chatPick = .fresh
            chat = ChatRegistry.shared.chat(project: project, key: namespace, agent: "codex")
            let driver = driver
            let admission = MatrixSuggestionHostFixture(directory: root, executable: executable) {
                driver.pane = $0
            }
            _ = NSApplication.shared
            host = NSHostingView(rootView: AnyView(ChatTabHost(
                project: project, model: model, paneChat: chat, chatState: state,
                chatRegistry: ChatRegistry.shared, namespace: namespace,
                openRoadmapRef: nil, onOpenCrossSearchResult: nil)
                .environment(\.matrixSuggestionHostFixture, admission)
                .environment(\.accessibilityEnabled, true)
                .defaultAppStorage(defaults)))
            host.frame = NSRect(x: 0, y: 0, width: 1100, height: 800)
            window = NSWindow(contentRect: host.frame, styleMask: [.borderless],
                              backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
            window.contentView = host
            window.setIsVisible(true)
            host.layoutSubtreeIfNeeded()
        }

        func launches() -> [(pid: Int32, args: [String])] {
            let files = (try? FileManager.default.contentsOfDirectory(
                at: root, includingPropertiesForKeys: nil)) ?? []
            return files.filter { $0.pathExtension == "argv" }.compactMap { file in
                guard let pid = Int32(file.deletingPathExtension().lastPathComponent),
                      let text = try? String(contentsOf: file, encoding: .utf8) else { return nil }
                return (pid, text.split(separator: "\n").map(String.init))
            }
        }

        func stdinLines() -> [String] {
            let files = (try? FileManager.default.contentsOfDirectory(
                at: root, includingPropertiesForKeys: nil)) ?? []
            return files.filter { $0.pathExtension == "stdin" }.flatMap { file in
                ((try? String(contentsOf: file, encoding: .utf8)) ?? "")
                    .split(separator: "\n").map(String.init)
            }
        }

        func close() async {
            window.orderOut(nil)
            window.contentView = nil
            driver.pane = nil
            for entry in ChatRegistry.shared.allChats() where entry.project == project {
                entry.chat.pendingResend = nil
                entry.chat.stop()
            }
            ChatRegistry.shared.closeChatTab(namespace: namespace)
            window.close()
            // stop() owns the exact Process handles; do not pkill by name or
            // signal a PID recovered later from a potentially stale log.
            var closed = false
            for _ in 0..<250 {
                closed = launches().allSatisfy { launch in
                    errno = 0
                    return Darwin.kill(launch.pid, 0) == -1 && errno == ESRCH
                }
                if closed { break }
                try? await Task.sleep(for: .milliseconds(20))
            }
            XCTAssertTrue(closed, "INSTRUMENT_INVALID: an owned fake CLI remains; preserve fixture at \(root.path)")
            InteractionEventJournal.flushForTesting()
            InteractionEventJournal.pathOverride = priorJournal
            InteractionEventJournal.resetForTesting()
            TestPrefsOverride.active = priorDefaults
            defaults.removePersistentDomain(forName: suite)
            for (key, value) in environment {
                if let value { setenv(key, value, 1) } else { unsetenv(key) }
            }
            if closed { try? FileManager.default.removeItem(at: root) }
        }
    }

    private func waitFor(_ label: String, _ condition: @escaping () -> Bool) async throws {
        for _ in 0..<500 {
            if condition() { return }
            try await Task.sleep(for: .milliseconds(20))
        }
        XCTFail("INSTRUMENT_INVALID: timed out waiting for " + label)
        throw NSError(domain: "PrivacyOwnerHost", code: 2)
    }

    private func withFixture(_ body: (Fixture) async throws -> Void) async throws {
        let fixture = try Fixture()
        do { try await body(fixture) }
        catch { await fixture.close(); throw error }
        await fixture.close()
    }

    private func control(_ identifier: String, in root: NSView) -> NSObject? {
        var queue: [Any] = [root]
        var seen = Set<ObjectIdentifier>()
        while !queue.isEmpty {
            guard let object = queue.removeFirst() as? NSObject,
                  seen.insert(ObjectIdentifier(object)).inserted else { continue }
            if let accessible = object as? any NSAccessibilityProtocol {
                if accessible.accessibilityIdentifier() == identifier { return object }
                queue += accessible.accessibilityChildren() ?? []
                queue += accessible.accessibilityChildrenInNavigationOrder() ?? []
            } else if (object as AnyObject).accessibilityRole != nil {
                let dynamic: AnyObject = object
                if dynamic.accessibilityIdentifier?() == identifier { return object }
                queue += dynamic.accessibilityChildren?() ?? []
            }
            if let view = object as? NSView { queue += view.subviews }
        }
        return nil
    }

    private func press(_ target: NSObject) -> Bool {
        if let accessible = target as? any NSAccessibilityProtocol {
            return accessible.accessibilityPerformPress()
        }
        return (target as AnyObject).accessibilityPerformPress?() == true
    }

    private func buttons(named title: String, in root: NSView,
                         requiredHeadline: String? = nil) -> [NSObject] {
        var queue: [Any] = [root]
        var seen = Set<ObjectIdentifier>()
        var result: [NSObject] = []
        var foundHeadline = requiredHeadline == nil
        while !queue.isEmpty {
            guard let object = queue.removeFirst() as? NSObject,
                  seen.insert(ObjectIdentifier(object)).inserted else { continue }
            if let accessible = object as? any NSAccessibilityProtocol {
                let labels = [accessible.accessibilityLabel(), accessible.accessibilityTitle()]
                // The owned-host failure diagnostic found this headline only
                // in AX value. Review/Send button matching below stays unchanged.
                if let requiredHeadline,
                   labels.contains(requiredHeadline) || (accessible.accessibilityValue() as? String) == requiredHeadline {
                    foundHeadline = true
                }
                if accessible.accessibilityRole() == .button, labels.contains(title) {
                    result.append(object)
                }
                queue += accessible.accessibilityChildren() ?? []
                queue += accessible.accessibilityChildrenInNavigationOrder() ?? []
            } else if (object as AnyObject).accessibilityRole != nil {
                let dynamic: AnyObject = object
                let labels = [dynamic.accessibilityLabel?(), dynamic.accessibilityTitle?()]
                if let requiredHeadline {
                    // Use the same modern value getter as the mounted banner fixture.
                    let selector = NSSelectorFromString("accessibilityValue")
                    let value = object.responds(to: selector)
                        ? object.perform(selector)?.takeUnretainedValue() as? String : nil
                    if labels.contains(requiredHeadline) || value == requiredHeadline { foundHeadline = true }
                }
                if dynamic.accessibilityRole?() == .button, labels.contains(title) {
                    result.append(object)
                }
                queue += dynamic.accessibilityChildren?() ?? []
            }
            if let view = object as? NSView { queue += view.subviews }
        }
        return foundHeadline ? result : []
    }

    private func sendButtons(in root: NSView) -> [NSObject] {
        buttons(named: "Send message", in: root)
    }

    /// SwiftUI presents the original privacy detail in a popover. Search only
    /// this fixture's window and its explicit child windows, never NSApp.windows
    /// or an unrelated owner window, when the detail is outside the host tree.
    private func noticeControl(_ identifier: String, in fixture: Fixture) -> NSObject? {
        var windows = [fixture.window]
        var seen = Set<ObjectIdentifier>()
        while !windows.isEmpty {
            let window = windows.removeFirst()
            guard seen.insert(ObjectIdentifier(window)).inserted else { continue }
            if let content = window.contentView,
               let target = control(identifier, in: content) { return target }
            windows += window.childWindows ?? []
        }
        return nil
    }

    private func enabled(_ target: NSObject) -> Bool {
        if let accessible = target as? any NSAccessibilityProtocol {
            return accessible.isAccessibilityEnabled()
        }
        return (target as AnyObject).isAccessibilityEnabled?() == true
    }

    private func payloads(_ fixture: Fixture) -> [[String: Any]] {
        fixture.stdinLines().compactMap {
            guard let data = $0.data(using: .utf8) else { return nil }
            return (try? JSONSerialization.jsonObject(with: data)) as? [String: Any]
        }
    }

    private func assertIdentity(_ args: [String], project: String) {
        XCTAssertEqual(args.first, "chat")
        XCTAssertEqual(args.last, project, "retain exact project identity")
        let provider = args.firstIndex(of: "--agent")
        XCTAssertNotNil(provider)
        if let provider, provider + 1 < args.count { XCTAssertEqual(args[provider + 1], "codex") }
        XCTAssertFalse(args.contains("--transport-attach"), "owner capture must not use an attach client")
        XCTAssertFalse(args.contains { $0.hasPrefix("--transport=unix") })
        // The fixture selects the default Profile; omission is its existing
        // canonical CLI encoding, not permission to change to another Profile.
        if let account = args.firstIndex(of: "--account"), account + 1 < args.count {
            XCTAssertEqual(args[account + 1], "default")
        }
    }

    private func assertNoAuthority(_ args: [String]) {
        XCTAssertFalse(args.contains { $0.hasPrefix("--authorize-project-privacy") })
        XCTAssertFalse(args.contains { $0.hasPrefix("--privacy-override-client") })
    }

    func testMountedGenericStartKeepsBaselineWithoutPrivacyAuthority() async throws {
        try await withFixture { fixture in
            try await self.waitFor("mounted generic proxy ready") {
                fixture.driver.pane != nil && fixture.chat.connected && !fixture.chat.loading
                    && fixture.launches().count == 1
            }
            let launch = try XCTUnwrap(fixture.launches().first)
            self.assertIdentity(launch.args, project: fixture.project)
            self.assertNoAuthority(launch.args)
            XCTAssertEqual(fixture.chat.processIdentifierForTesting, launch.pid)
            XCTAssertTrue(fixture.stdinLines().isEmpty, "opening a chat must not silently send content")
        }
    }

    func testMountedOwnerActionCapturesOnceAndGenericReconnectNeverRecaptures() async throws {
        try await withFixture { fixture in
            try await self.waitFor("initial mounted generic proxy ready") {
                fixture.driver.pane != nil && fixture.chat.connected && !fixture.chat.loading
                    && fixture.launches().count == 1
            }
            let first = try XCTUnwrap(fixture.launches().first)
            self.assertNoAuthority(first.args)
            fixture.chat.pendingDraft = "synthetic retained editable draft"
            try await self.waitFor("existing pendingDraft tee reaches mounted composer") {
                fixture.driver.pane?.draft == "synthetic retained editable draft"
                    && fixture.chat.pendingDraft == nil
            }
            fixture.chat.pendingResend = "synthetic retained pending resend"
            fixture.chat.pendingImages = ["synthetic retained pending image"]
            fixture.chat.handle(Data(#"{"event":"error","privacy":{"kind":"review_required","phase":"startup","audit_failed":false}}"#.utf8))
            // Notices are now collapsed by default; the original Settings and
            // owner-start controls are lazy details, not children of the row.
            // Deliver the same explicit Review action the owner sees before
            // inspecting those original controls. Waiting longer cannot reveal
            // detail that has never been opened.
            var reviewAttempts = 0
            var reviewDelivered = false
            // Review admission, its one actual press, and detail visibility
            // share the ORIGINAL single wait budget (500 x 20ms).
            try await self.waitFor("existing privacy Settings control rendered through Review") {
                if reviewAttempts == 0 {
                    let reviews = self.buttons(named: "Review", in: fixture.host,
                                               requiredHeadline: "Privacy needs your attention")
                    guard fixture.chat.privacyIssue != nil, reviews.count == 1,
                          self.enabled(reviews[0]) else { return false }
                    reviewAttempts += 1
                    reviewDelivered = self.press(reviews[0])
                }
                return reviewDelivered && self.noticeControl("chat.privacy.settings", in: fixture) != nil
            }
            XCTAssertEqual(reviewAttempts, 1, "INSTRUMENT_INVALID: privacy Review must be pressed exactly once")
            XCTAssertTrue(reviewDelivered, "INSTRUMENT_INVALID: mounted notice Review press was not delivered")
            XCTAssertNotNil(self.noticeControl("chat.privacy.banner", in: fixture),
                            "Review must expose the original privacy detail")
            // Review must expose the SAME privacy detail and explicit owner
            // action; no direct callback or implementation-only API replaces it.
            let button = try XCTUnwrap(self.noticeControl("chat.privacy.startOwnerSession", in: fixture),
                                      "OWNER_START_BUTTON_MISSING: the delivered privacy banner has no explicit owner-start action")
            XCTAssertTrue(self.press(button), "INSTRUMENT_INVALID: mounted owner press was not delivered")
            try await self.waitFor("owner action launches one compatible stdio proxy") {
                fixture.launches().count == 2 && fixture.chat.connected && !fixture.chat.loading
                    && fixture.chat.processIdentifierForTesting != first.pid
            }
            let owner = try XCTUnwrap(fixture.launches().first { $0.pid != first.pid })
            self.assertIdentity(owner.args, project: fixture.project)
            XCTAssertEqual(owner.args.filter { $0 == "--authorize-project-privacy" }.count, 1)
            let clients = owner.args.enumerated().compactMap { index, arg -> String? in
                if arg.hasPrefix("--privacy-override-client=") {
                    return String(arg.dropFirst("--privacy-override-client=".count))
                }
                if arg == "--privacy-override-client", index + 1 < owner.args.count {
                    return owner.args[index + 1]
                }
                return nil
            }
            XCTAssertEqual(clients, ["chat-v1"], "exactly one compatible disclosure contract")
            XCTAssertEqual(fixture.driver.pane?.draft, "synthetic retained editable draft")
            XCTAssertEqual(fixture.chat.pendingResend, "synthetic retained pending resend")
            XCTAssertEqual(fixture.chat.pendingImages, ["synthetic retained pending image"])
            XCTAssertTrue(fixture.stdinLines().isEmpty, "authorization start never resends the retained draft")

            // This is fixture cleanup between observations, not a production
            // discard path. The preceding assertions proved exact retention;
            // do not let these unrelated saved items enter the later reconnect.
            fixture.chat.pendingResend = nil
            fixture.chat.pendingImages = []
            let ownerText = "synthetic owner composer message"
            let composer = try XCTUnwrap(fixture.driver.pane)
            composer.draft = ownerText
            try await self.waitFor("mounted draft and enabled Send message control") {
                let buttons = self.sendButtons(in: fixture.host)
                return fixture.driver.pane?.draft == ownerText && buttons.count == 1
                    && self.enabled(buttons[0]) && !fixture.chat.busy
            }
            let sends = self.sendButtons(in: fixture.host)
            XCTAssertEqual(sends.count, 1, "INSTRUMENT_INVALID: composer Send action is ambiguous")
            let send = try XCTUnwrap(sends.first)
            XCTAssertTrue(self.press(send), "INSTRUMENT_INVALID: actual composer press was not delivered")
            try await self.waitFor("real composer request received by the owned peer") {
                self.payloads(fixture).contains { $0["text"] as? String == ownerText }
                    && !fixture.chat.busy
            }
            let user = try XCTUnwrap(fixture.chat.messages.last {
                $0.role == "user" && $0.text == ownerText
            }, "INSTRUMENT_INVALID: composer request lacks its actual user bubble")
            let ownerPayloads = self.payloads(fixture).filter { $0["text"] as? String == ownerText }
            XCTAssertEqual(ownerPayloads.count, 1, "composer press must send once")
            let ownerPayload = try XCTUnwrap(ownerPayloads.first)
            XCTAssertEqual(ownerPayload["privacy_origin"] as? String, "owner")
            XCTAssertEqual(ownerPayload["privacy_message_id"] as? String, user.id.uuidString)

            let genericText = "synthetic generic automatic message"
            let priorIDs = Set(fixture.chat.messages.map(\.id))
            fixture.chat.send(genericText, auto: true) // Existing generic API, never the new owner API.
            let generic = try XCTUnwrap(fixture.chat.messages.first {
                $0.role == "user" && !priorIDs.contains($0.id)
            }, "INSTRUMENT_INVALID: generic send did not create its actual user bubble")
            try await self.waitFor("generic request received by the same owned peer") {
                self.payloads(fixture).contains { $0["text"] as? String == genericText }
                    && !fixture.chat.busy
            }
            let genericPayloads = self.payloads(fixture).filter { $0["text"] as? String == genericText }
            XCTAssertEqual(genericPayloads.count, 1)
            let genericPayload = try XCTUnwrap(genericPayloads.first)
            XCTAssertEqual(genericPayload["privacy_origin"] as? String, "automatic")
            XCTAssertEqual(genericPayload["privacy_message_id"] as? String, generic.id.uuidString)
            XCTAssertEqual(fixture.stdinLines().count, self.payloads(fixture).count,
                           "INSTRUMENT_INVALID: an incomplete or malformed IPC frame was recorded")
            XCTAssertEqual(fixture.stdinLines().count, 2, "no extra automatic sends")
            XCTAssertEqual(fixture.chat.processIdentifierForTesting, owner.pid)
            XCTAssertEqual(fixture.launches().count, 2, "composer must not restart into a new authorization")

            fixture.chat.stop()
            let pane = try XCTUnwrap(fixture.driver.pane)
            pane.reconnectChat() // Existing generic path, not the new owner action.
            try await self.waitFor("later generic reconnect ready") {
                fixture.launches().count == 3 && fixture.chat.connected && !fixture.chat.loading
                    && fixture.chat.processIdentifierForTesting != owner.pid
            }
            let later = try XCTUnwrap(fixture.launches().first { $0.pid != first.pid && $0.pid != owner.pid })
            self.assertIdentity(later.args, project: fixture.project)
            self.assertNoAuthority(later.args)
            XCTAssertEqual(fixture.state.chatAgent, "codex")
            XCTAssertEqual(fixture.stdinLines().count, 2, "generic reconnect cannot replay earlier input")
        }
    }
}
