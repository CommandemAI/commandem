import XCTest
@testable import Commandem

/// A scripted owner check: returns the queued results in order and counts
/// how many times the app actually prompted.
private final class FakeOwnerAuthenticator: MobileOwnerAuthenticating, @unchecked Sendable {
    var results: [MobileOwnerAuthResult]
    private(set) var prompts: [String] = []

    init(_ results: [MobileOwnerAuthResult]) { self.results = results }

    func authenticate(reason: String) async -> MobileOwnerAuthResult {
        prompts.append(reason)
        return results.isEmpty ? .failed : results.removeFirst()
    }
}

private final class FakeClock {
    var date = Date(timeIntervalSince1970: 1_800_000_000)
}

@MainActor
final class MobileAccessModeTests: XCTestCase {
    private var suiteName = ""
    private var defaults: UserDefaults!

    override func setUp() {
        super.setUp()
        suiteName = "commandem.tests.access.\(UUID().uuidString)"
        defaults = UserDefaults(suiteName: suiteName)
    }

    override func tearDown() {
        defaults.removePersistentDomain(forName: suiteName)
        super.tearDown()
    }

    /// An unlock gate with the Security preference already ON.
    private func gate(_ results: [MobileOwnerAuthResult], clock: FakeClock = FakeClock(),
                      required: Bool = true) -> (MobileOwnerUnlock, FakeOwnerAuthenticator) {
        defaults.set(required, forKey: MobileSecurityPrefs.requireOwnerCheckKey)
        let auth = FakeOwnerAuthenticator(results)
        return (MobileOwnerUnlock(authenticator: auth, defaults: defaults, now: { clock.date }), auth)
    }

    // MARK: modes, labels, availability

    func testOfferedModesAreWireVocabulary() throws {
        let url = IOSSourceTree.root.deletingLastPathComponent().appendingPathComponent("contract/vocab.json")
        let object = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
        let vocab = Set(try XCTUnwrap(object["chat_modes"] as? [String]))
        XCTAssertEqual(MobileAccessMode.offered, ["plan", "default", "acceptEdits", "auto", "bypassPermissions"])
        for agent in ["claude", "codex", "gemini", "antigravity", "local", "grok", "acp:copilot"] {
            XCTAssertTrue(Set(MobileAccessMode.modes(for: agent)).isSubset(of: vocab), agent)
        }
    }

    func testLabelsRepeatTheMacWords() {
        XCTAssertEqual(MobileAccessMode.offered.map { MobileAccessMode.label($0, agent: "claude") },
                       ["Plan", "Ask", "Accept edits", "Auto", "Custom auto"])
        XCTAssertEqual(MobileAccessMode.label("default", agent: "antigravity"), "Default")
        XCTAssertEqual(MobileAccessMode.modes(for: "antigravity"), ["default", "acceptEdits", "plan", "bypassPermissions"])
        XCTAssertEqual(MobileAccessMode.modes(for: "grok"), ["default", "bypassPermissions"])
    }

    func testPlanIsUnavailableForGeminiAndCopilotWithAReason() {
        XCTAssertEqual(MobileAccessMode.unavailableReason(for: "plan", agent: "gemini"),
                       "Plan is unavailable for Gemini because its CLI did not reliably prevent writes and commands. Choose an agent that supports Plan.")
        XCTAssertNotNil(MobileAccessMode.unavailableReason(for: "plan", agent: "acp:copilot"))
        XCTAssertNil(MobileAccessMode.unavailableReason(for: "plan", agent: "claude"))
        XCTAssertFalse(MobileAccessMode.selectable("plan", agent: "gemini"))
        XCTAssertTrue(MobileAccessMode.selectable("plan", agent: "codex"))
        XCTAssertEqual(MobileAccessMode.effective("plan", agent: "gemini"), "default")
        XCTAssertEqual(MobileAccessMode.effective("acceptEdits", agent: "grok"), "default")
    }

    // Owner decision 2026-11-24: Auto is offered exactly where the Mac's
    // ChatModePrefs offers it, with the same label, description and position.
    func testAutoIsOfferedWhereTheMacOffersIt() async {
        for agent in ["claude", "codex"] {
            XCTAssertEqual(MobileAccessMode.modes(for: agent),
                           ["plan", "default", "acceptEdits", "auto", "bypassPermissions"], agent)
            XCTAssertTrue(MobileAccessMode.selectable("auto", agent: agent))
            XCTAssertEqual(MobileAccessMode.effective("auto", agent: agent), "auto",
                           "a stored auto must not fall back to Ask")
            XCTAssertEqual(MobileAccessMode.label("auto", agent: agent), "Auto")
        }
        XCTAssertEqual(MobileAccessMode.detail(agent: "claude", mode: "auto"), "Claude approves safe actions itself")
        XCTAssertEqual(MobileAccessMode.detail(agent: "codex", mode: "auto"), "Codex approves safe actions itself")
        XCTAssertNil(MobileAccessMode.detail(agent: "claude", mode: "default"))
        for agent in ["gemini", "local", "antigravity", "grok"] {
            XCTAssertFalse(MobileAccessMode.selectable("auto", agent: agent), agent)
            XCTAssertEqual(MobileAccessMode.effective("auto", agent: agent), "default", agent)
        }
        // The owner check applies to Full only: Auto never prompts.
        let (unlock, auth) = gate([])
        let outcome = await MobileAccessModeSwitch.request(to: "auto", agent: "claude", unlock: unlock)
        XCTAssertEqual(outcome, .applied("auto"))
        XCTAssertEqual(auth.prompts.count, 0)
        let store = MobileAccessModeStore(defaults: defaults)
        store.save("auto", project: "p", agent: "codex", sessionID: "s1")
        XCTAssertEqual(store.mode(project: "p", agent: "codex", sessionID: "s1"), "auto")
        let body = CommandemAPI.chatRequestBody(
            project: "p", resume: "s1", message: "hi", mode: MobileAccessMode.effective("auto", agent: "codex"),
            agent: "codex", model: "default", effort: "default", idempotencyKey: "k", approve: true,
            steering: MobileAccessMode.steeringAllowed(agent: "codex", mode: "auto"))
        XCTAssertEqual(body["mode"] as? String, "auto")
        XCTAssertNil(body["steering"])
    }

    func testAnUnavailableModeCannotBeSelected() async {
        let (unlock, auth) = gate([.success])
        let outcome = await MobileAccessModeSwitch.request(to: "plan", agent: "gemini", unlock: unlock)
        guard case .unavailable(let reason) = outcome else { return XCTFail("got \(outcome)") }
        XCTAssertTrue(reason.hasPrefix("Plan is unavailable for Gemini"))
        let stray = await MobileAccessModeSwitch.request(to: "acceptEdits", agent: "grok", unlock: unlock)
        guard case .unavailable = stray else { return XCTFail("got \(stray)") }
        XCTAssertEqual(auth.prompts.count, 0)
    }

    func testWarningsPerAgent() {
        XCTAssertEqual(MobileAccessMode.warning(agent: "gemini", mode: "default"),
                       "Gemini can skip your Ask and Deny rules for commands or edits it trusts or runs through helper agents.")
        XCTAssertEqual(MobileAccessMode.warning(agent: "gemini", mode: "bypassPermissions"),
                       "In YOLO, Gemini can run commands and change files without checking your Ask and Deny rules.")
        for agent in ["claude", "codex", "antigravity"] {
            XCTAssertEqual(MobileAccessMode.warning(agent: agent, mode: "bypassPermissions"),
                           "Full means agents on your Mac run without asking. Your Deny and Ask rules still apply.")
            XCTAssertNil(MobileAccessMode.warning(agent: agent, mode: "default"))
        }
        XCTAssertEqual(MobileAccessMode.warning(agent: "local", mode: "bypassPermissions"),
                       "Full means agents on your Mac run without asking.")
    }

    // MARK: the request

    func testRequestBodyCarriesTheChosenMode() {
        for mode in MobileAccessMode.offered {
            let body = CommandemAPI.chatRequestBody(
                project: "p", resume: "s", message: "hi", mode: mode, agent: "claude",
                model: "default", effort: "default", idempotencyKey: "k", approve: true,
                steering: MobileAccessMode.steeringAllowed(agent: "claude", mode: mode))
            XCTAssertEqual(body["mode"] as? String, mode)
            // The server refuses steering outside default mode with 400.
            XCTAssertEqual(body["steering"] as? Bool, mode == "default" ? true : nil, mode)
        }
        XCTAssertFalse(MobileAccessMode.steeringAllowed(agent: "gemini", mode: "default"))
    }

    func testChatViewSendsTheChatsModeOnEveryTurn() throws {
        let chat = try XCTUnwrap(IOSSourceTree.swiftSources().first { $0.name == "ChatView.swift" }).text
        let call = try XCTUnwrap(chat.range(of: "api.chatStream("))
        let args = chat[call.upperBound...].prefix(500)
        XCTAssertTrue(args.contains("mode: MobileAccessMode.effective(accessMode, agent: provider)"),
                      "the chat turn must send the chat's Access mode")
        XCTAssertTrue(args.contains("MobileAccessMode.steeringAllowed("))
    }

    // Sources/Info.plist is generated from project.yml (and gitignored), so
    // the spec is the file that must carry the Face ID purpose string.
    func testProjectSpecExplainsFaceID() throws {
        let url = IOSSourceTree.root.appendingPathComponent("project.yml")
        let spec = try String(contentsOf: url, encoding: .utf8)
        let line = try XCTUnwrap(spec.split(separator: "\n").first { $0.contains("NSFaceIDUsageDescription:") })
        let text = line.split(separator: ":", maxSplits: 1).last.map { $0.trimmingCharacters(in: .whitespaces) } ?? ""
        XCTAssertTrue(text.contains("Face ID"), "the purpose string must say why Face ID is used")
        XCTAssertFalse(text.contains("\u{2014}"))
    }

    // MARK: persistence

    func testModePersistsPerChat() {
        let store = MobileAccessModeStore(defaults: defaults)
        store.save("acceptEdits", project: "p", agent: "claude", sessionID: "s1")
        XCTAssertEqual(MobileAccessModeStore(defaults: defaults).mode(project: "p", agent: "claude", sessionID: "s1"), "acceptEdits")
        XCTAssertEqual(store.mode(project: "p", agent: "claude", sessionID: "s2"), "default")
        XCTAssertEqual(store.mode(project: "other", agent: "claude", sessionID: "s1"), "default")
        XCTAssertEqual(store.mode(project: "p", agent: "codex", sessionID: "s1"), "default")
    }

    func testANewChatAndAnUnavailableModeAreNotSaved() {
        let store = MobileAccessModeStore(defaults: defaults)
        store.save("bypassPermissions", project: "p", agent: "claude", sessionID: "")
        XCTAssertEqual(store.mode(project: "p", agent: "claude", sessionID: ""), "default")
        store.save("plan", project: "p", agent: "gemini", sessionID: "s1")
        XCTAssertEqual(store.mode(project: "p", agent: "gemini", sessionID: "s1"), "default")
        defaults.set("plan", forKey: MobileAccessModeStore.key(project: "p", agent: "gemini", sessionID: "s3"))
        XCTAssertEqual(store.mode(project: "p", agent: "gemini", sessionID: "s3"), "default")
    }

    // MARK: Security preference

    func testTheOwnerCheckIsOffByDefault() async {
        let auth = FakeOwnerAuthenticator([])
        let unlock = MobileOwnerUnlock(authenticator: auth, defaults: defaults)
        XCTAssertFalse(unlock.required)
        let full = await MobileAccessModeSwitch.request(to: "bypassPermissions", agent: "claude", unlock: unlock)
        XCTAssertEqual(full, .applied("bypassPermissions"))
        let remembered = await MobileApprovalScopeGate.resolve(decision: "allow", scope: "global", unlock: unlock)
        XCTAssertEqual(remembered, .send(scope: "global"))
        XCTAssertEqual(auth.prompts.count, 0)
        XCTAssertFalse(unlock.showsUnlocked)
    }

    func testTurningTheCheckOnNeedsNoPromptAndIsSaved() async {
        let auth = FakeOwnerAuthenticator([])
        let unlock = MobileOwnerUnlock(authenticator: auth, defaults: defaults)
        let result = await unlock.setRequired(true)
        XCTAssertEqual(result, .success)
        XCTAssertEqual(auth.prompts.count, 0)
        XCTAssertTrue(unlock.required)
        XCTAssertTrue(MobileOwnerUnlock(authenticator: auth, defaults: defaults).required)
        XCTAssertFalse(unlock.unlocked, "turning it on does not open the window")
    }

    func testTurningTheCheckOffNeedsOneSuccessfulCheck() async {
        for refused in [MobileOwnerAuthResult.failed, .canceled] {
            let (unlock, auth) = gate([refused])
            let result = await unlock.setRequired(false)
            XCTAssertEqual(result, refused)
            XCTAssertTrue(unlock.required)
            XCTAssertTrue(defaults.bool(forKey: MobileSecurityPrefs.requireOwnerCheckKey))
            XCTAssertEqual(auth.prompts, [MobileOwnerUnlock.turnOffReason])
        }
        // An open window is not enough: turning it off prompts again.
        let (unlock, auth) = gate([.success, .success])
        _ = await unlock.authorize(reason: "open")
        XCTAssertTrue(unlock.unlocked)
        let result = await unlock.setRequired(false)
        XCTAssertEqual(result, .success)
        XCTAssertEqual(auth.prompts.count, 2)
        XCTAssertFalse(unlock.required)
        XCTAssertFalse(defaults.bool(forKey: MobileSecurityPrefs.requireOwnerCheckKey))
    }

    func testToggleWordingFollowsTheDevice() {
        XCTAssertEqual(MobileSecurityPrefs.toggleTitle(.faceID), "Require Face ID for Custom auto and remembered approvals")
        XCTAssertEqual(MobileSecurityPrefs.toggleTitle(.touchID), "Require Touch ID for Custom auto and remembered approvals")
        XCTAssertEqual(MobileSecurityPrefs.toggleTitle(.passcode), "Require passcode for Custom auto and remembered approvals")
    }

    // MARK: Full behind the check (preference on)

    func testFullIsNotSetWhenTheCheckFailsOrIsCanceled() async {
        let (failing, _) = gate([.failed])
        let failed = await MobileAccessModeSwitch.request(to: "bypassPermissions", agent: "claude", unlock: failing)
        XCTAssertEqual(failed, .authenticationFailed)
        XCTAssertFalse(failing.unlocked, "a failed check must not open the window")

        let (canceling, _) = gate([.canceled])
        let canceled = await MobileAccessModeSwitch.request(to: "bypassPermissions", agent: "codex", unlock: canceling)
        XCTAssertEqual(canceled, .authenticationCanceled)
        XCTAssertFalse(canceling.unlocked)
    }

    func testAFailedCheckDoesNotOpenTheWindow() async {
        let (unlock, auth) = gate([.failed, .success])
        _ = await MobileAccessModeSwitch.request(to: "bypassPermissions", agent: "claude", unlock: unlock)
        let second = await MobileAccessModeSwitch.request(to: "bypassPermissions", agent: "claude", unlock: unlock)
        XCTAssertEqual(second, .applied("bypassPermissions"))
        XCTAssertEqual(auth.prompts.count, 2, "the failed check left the window closed, so the next switch prompted")
    }

    func testOtherModesNeverPrompt() async {
        let (unlock, auth) = gate([])
        for mode in ["plan", "default", "acceptEdits"] {
            let outcome = await MobileAccessModeSwitch.request(to: mode, agent: "claude", unlock: unlock)
            XCTAssertEqual(outcome, .applied(mode))
        }
        XCTAssertEqual(auth.prompts.count, 0)
    }

    func testSecondSwitchInsideTheWindowDoesNotPrompt() async {
        let clock = FakeClock()
        let (unlock, auth) = gate([.success], clock: clock)
        let first = await MobileAccessModeSwitch.request(to: "bypassPermissions", agent: "claude", unlock: unlock)
        XCTAssertTrue(unlock.showsUnlocked)
        // A short trip to the background stays inside the window.
        unlock.didEnterBackground()
        clock.date += MobileOwnerUnlock.backgroundTimeout - 1
        unlock.didBecomeActive()
        let second = await MobileAccessModeSwitch.request(to: "bypassPermissions", agent: "codex", unlock: unlock)
        XCTAssertEqual([first, second], [.applied("bypassPermissions"), .applied("bypassPermissions")])
        XCTAssertEqual(auth.prompts, [MobileAccessModeSwitch.fullReason])
    }

    func testBackgroundTimeoutPromptsAgain() async {
        let clock = FakeClock()
        let (unlock, auth) = gate([.success, .canceled], clock: clock)
        _ = await MobileAccessModeSwitch.request(to: "bypassPermissions", agent: "claude", unlock: unlock)
        unlock.didEnterBackground()
        clock.date += MobileOwnerUnlock.backgroundTimeout + 1
        unlock.didBecomeActive()
        XCTAssertFalse(unlock.unlocked)
        let again = await MobileAccessModeSwitch.request(to: "bypassPermissions", agent: "claude", unlock: unlock)
        XCTAssertEqual(again, .authenticationCanceled)
        XCTAssertEqual(auth.prompts.count, 2)
    }

    func testBackgroundTimeoutHoldsEvenWithoutAForegroundCallback() async {
        let clock = FakeClock()
        let (unlock, auth) = gate([.success, .success], clock: clock)
        _ = await unlock.authorize(reason: "first")
        unlock.didEnterBackground()
        clock.date += MobileOwnerUnlock.backgroundTimeout + 1
        _ = await unlock.authorize(reason: "second")
        XCTAssertEqual(auth.prompts, ["first", "second"])
    }

    func testRelaunchPromptsAgain() async {
        let (unlock, _) = gate([.success])
        _ = await unlock.authorize(reason: "first")
        XCTAssertTrue(unlock.unlocked)
        // A relaunch is a new object over the same saved preferences.
        let auth = FakeOwnerAuthenticator([.success])
        let relaunched = MobileOwnerUnlock(authenticator: auth, defaults: defaults)
        XCTAssertTrue(relaunched.required)
        XCTAssertFalse(relaunched.unlocked)
        _ = await MobileAccessModeSwitch.request(to: "bypassPermissions", agent: "claude", unlock: relaunched)
        XCTAssertEqual(auth.prompts.count, 1)
    }

    func testDeviceLockAndLockNowCloseTheWindow() async {
        let (unlock, auth) = gate([.success, .success, .success])
        _ = await unlock.authorize(reason: "a")
        unlock.deviceDidLock()
        XCTAssertFalse(unlock.unlocked)
        _ = await unlock.authorize(reason: "b")
        unlock.lockNow()
        XCTAssertFalse(unlock.showsUnlocked)
        _ = await unlock.authorize(reason: "c")
        XCTAssertEqual(auth.prompts, ["a", "b", "c"])
    }

    // MARK: remembered approvals (preference on)

    func testARememberedScopeIsNotSentWithoutAnUnlock() async {
        for refused in [MobileOwnerAuthResult.failed, .canceled] {
            for scope in ["session", "project", "global"] {
                let (unlock, _) = gate([refused])
                let outcome = await MobileApprovalScopeGate.resolve(decision: "allow", scope: scope, unlock: unlock)
                XCTAssertEqual(outcome, .blocked(refused), scope)
            }
        }
        let (unlock, auth) = gate([.success])
        let first = await MobileApprovalScopeGate.resolve(decision: "allow", scope: "project", unlock: unlock)
        let second = await MobileApprovalScopeGate.resolve(decision: "allow", scope: "global", unlock: unlock)
        XCTAssertEqual([first, second], [.send(scope: "project"), .send(scope: "global")])
        XCTAssertEqual(auth.prompts, [MobileApprovalScopeGate.rememberReason], "one check covers the session")
    }

    func testAllowOnceAndDenyNeverPrompt() async {
        let (unlock, auth) = gate([])
        let once = await MobileApprovalScopeGate.resolve(decision: "allow", scope: "", unlock: unlock)
        let deny = await MobileApprovalScopeGate.resolve(decision: "deny", scope: "", unlock: unlock)
        XCTAssertEqual([once, deny], [.send(scope: ""), .send(scope: "")])
        XCTAssertEqual(auth.prompts.count, 0)
    }

    func testBothApprovalSurfacesGoThroughTheScopeGate() throws {
        let sources = try IOSSourceTree.swiftSources()
        for name in ["ChatView.swift", "ApprovalsView.swift"] {
            let text = try XCTUnwrap(sources.first { $0.name == name }).text
            XCTAssertTrue(text.contains("MobileApprovalScopeGate.resolve("), "\(name) must gate a remembered scope")
        }
    }

    func testApprovalScopesMatchTheMacChoices() {
        XCTAssertEqual(ApprovalDuration.allCases.map(\.rawValue), ["", "session", "project", "global"])
        XCTAssertEqual(ApprovalDuration.allCases.map(\.label), ["Once", "Conversation", "Project", "All projects"])
    }
}
