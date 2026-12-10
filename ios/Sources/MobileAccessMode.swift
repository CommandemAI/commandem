import Combine
import Foundation
import LocalAuthentication

// The phone's Access mode picker. Mode values are the wire vocabulary in
// contract/vocab.json ("chat_modes"); labels, per-agent availability and the
// Gemini warnings repeat the Mac app's ChatModePrefs and
// ProviderPermissionDisclosure so both screens say the same thing.
//
// Auto is offered exactly where the Mac offers it (owner decision
// 2026-11-24). Like the Mac, it needs no extra confirmation; the optional
// owner check applies to Full only.
enum MobileAccessMode {
    static let plan = "plan"
    static let ask = "default"
    static let acceptEdits = "acceptEdits"
    static let auto = "auto"
    static let full = "bypassPermissions"

    /// Every mode the phone can send, in escalating order (the Mac's
    /// ChatModePrefs.all).
    static let offered = [plan, ask, acceptEdits, auto, full]

    /// The rows the menu shows for an agent, in the Mac's order. A row may be
    /// present but unavailable; see `unavailableReason`.
    static func modes(for agent: String) -> [String] {
        switch agent {
        case "antigravity": return [ask, acceptEdits, plan, full]
        case "gemini", "local": return [plan, ask, acceptEdits, full]
        case "grok", "muse": return [ask, full]
        default: return offered
        }
    }

    static func unavailableReason(for mode: String, agent: String) -> String? {
        guard mode == plan else { return nil }
        if agent == "gemini" {
            return "Plan is unavailable for Gemini because its CLI did not reliably prevent writes and commands. Choose an agent that supports Plan."
        }
        if agent == "copilot" || agent == "acp:copilot" {
            return "Plan is unavailable for Copilot because Commandem cannot verify its read-only mode. Choose an agent that supports Plan."
        }
        return nil
    }

    static func selectable(_ mode: String, agent: String) -> Bool {
        modes(for: agent).contains(mode) && unavailableReason(for: mode, agent: agent) == nil
    }

    /// A stored or inherited mode the agent cannot run falls back to Ask.
    static func effective(_ mode: String, agent: String) -> String {
        selectable(mode, agent: agent) ? mode : ask
    }

    static func label(_ mode: String, agent: String) -> String {
        switch effective(mode, agent: agent) {
        case acceptEdits: return "Accept edits"
        case plan: return "Plan"
        case auto: return "Auto"
        case full: return "Custom auto"
        default: return agent == "antigravity" ? "Default" : "Ask"
        }
    }

    /// The Mac's one-line description, shown under the row where the mode
    /// needs one.
    static func detail(agent: String, mode: String) -> String? {
        guard mode == auto, selectable(mode, agent: agent) else { return nil }
        return "\(agentLabel(agent)) approves safe actions itself"
    }

    private static func agentLabel(_ agent: String) -> String {
        ChatProviderOption.fallbacks.first { $0.id == agent }?.label ?? agent.capitalized
    }

    /// The caption under a menu row and under the composer for the active mode.
    static func warning(agent: String, mode: String) -> String? {
        if agent == "gemini" {
            switch mode {
            case ask:
                return "Gemini can skip your Ask and Deny rules for commands or edits it trusts or runs through helper agents."
            case acceptEdits:
                return "Gemini can skip your Ask and Deny rules for commands it trusts, edits it accepts, or actions run by helper agents."
            case full:
                return "In YOLO, Gemini can run commands and change files without checking your Ask and Deny rules."
            default:
                return nil
            }
        }
        guard mode == full else { return nil }
        let base = "Full means agents on your Mac run without asking."
        switch agent {
        case "claude", "codex", "antigravity":
            return base + " Your Deny and Ask rules still apply."
        default:
            return base
        }
    }

    /// The server accepts live corrections only for a default-mode Claude or
    /// Codex chat (cmd/commandem/web_chat.go); any other mode with the flag
    /// set is refused with 400, so the flag follows the mode.
    static func steeringAllowed(agent: String, mode: String) -> Bool {
        (agent == "claude" || agent == "codex") && effective(mode, agent: agent) == ask
    }
}

/// Saves the Access mode per chat (project, agent and session). A chat that
/// has no session id yet is not saved: its mode lives in the open view until
/// the server names the session, so Full never becomes a default for new chats.
struct MobileAccessModeStore {
    static let keyPrefix = "commandem.mobile.chatMode."
    let defaults: UserDefaults

    init(defaults: UserDefaults = .standard) { self.defaults = defaults }

    static func key(project: String, agent: String, sessionID: String) -> String {
        keyPrefix + [project, agent, sessionID].joined(separator: "\u{1F}")
    }

    func mode(project: String, agent: String, sessionID: String) -> String {
        guard !sessionID.isEmpty,
              let stored = defaults.string(forKey: Self.key(project: project, agent: agent, sessionID: sessionID))
        else { return MobileAccessMode.ask }
        return MobileAccessMode.effective(stored, agent: agent)
    }

    func save(_ mode: String, project: String, agent: String, sessionID: String) {
        guard !sessionID.isEmpty, MobileAccessMode.selectable(mode, agent: agent) else { return }
        defaults.set(mode, forKey: Self.key(project: project, agent: agent, sessionID: sessionID))
    }
}

enum MobileOwnerAuthResult: Equatable {
    case success, failed, canceled
}

/// The device-owner check, behind a protocol so tests can fake each outcome.
protocol MobileOwnerAuthenticating {
    func authenticate(reason: String) async -> MobileOwnerAuthResult
}

/// Face ID, Touch ID or the device passcode.
struct DeviceOwnerAuthenticator: MobileOwnerAuthenticating {
    func authenticate(reason: String) async -> MobileOwnerAuthResult {
        let context = LAContext()
        var policyError: NSError?
        guard context.canEvaluatePolicy(.deviceOwnerAuthentication, error: &policyError) else {
            // No passcode set, or the policy is unavailable: nothing proves
            // the owner, so the check fails closed.
            return .failed
        }
        do {
            return try await context.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: reason)
                ? .success : .failed
        } catch let error as LAError {
            switch error.code {
            case .userCancel, .appCancel, .systemCancel: return .canceled
            default: return .failed
            }
        } catch {
            return .failed
        }
    }
}

/// The Security preference "Require Face ID for Custom auto and remembered
/// approvals". Off unless the owner turns it on (owner decision 2026-11-24).
enum MobileSecurityPrefs {
    static let requireOwnerCheckKey = "commandem.mobile.requireOwnerCheck"

    enum CheckKind: Equatable { case faceID, touchID, opticID, passcode }

    static func checkName(_ kind: CheckKind) -> String {
        switch kind {
        case .faceID: return "Face ID"
        case .touchID: return "Touch ID"
        case .opticID: return "Optic ID"
        case .passcode: return "passcode"
        }
    }

    static func toggleTitle(_ kind: CheckKind) -> String {
        "Require \(checkName(kind)) for Custom auto and remembered approvals"
    }

    static let toggleFooter = "When on, one check unlocks this app session. It locks again after 10 minutes in the background, when the phone locks, or when the app restarts."

    /// What this device can check with. Read once when Settings opens, never
    /// on a render path.
    static func deviceCheckKind() -> CheckKind {
        let context = LAContext()
        var error: NSError?
        guard context.canEvaluatePolicy(.deviceOwnerAuthenticationWithBiometrics, error: &error) else {
            return .passcode
        }
        switch context.biometryType {
        case .faceID: return .faceID
        case .touchID: return .touchID
        case .opticID: return .opticID
        default: return .passcode
        }
    }
}

/// The owner check for guarded actions: switching a chat to Full and sending
/// a remembered approval. It applies only while the Security preference is
/// on. Then one successful check opens an unlock window for the app session,
/// and guarded actions need no new prompt until the app has been in the
/// background for more than `backgroundTimeout`, the device locks, the owner
/// taps Lock now, or the app restarts (the window is held in memory only).
@MainActor
final class MobileOwnerUnlock: ObservableObject {
    static let backgroundTimeout: TimeInterval = 10 * 60
    static let shared = MobileOwnerUnlock(authenticator: DeviceOwnerAuthenticator())
    static let unlockedLabel = "Unlocked for this session"
    static let lockNowLabel = "Lock now"
    static let turnOffReason = "Confirm it is you to turn off this check."
    static let turnOffFailedNotice = "Could not confirm it is you. The check stays on."

    @Published private(set) var unlocked = false
    @Published private(set) var required: Bool
    private let authenticator: MobileOwnerAuthenticating
    private let defaults: UserDefaults
    private let timeout: TimeInterval
    private let now: () -> Date
    private var backgroundedAt: Date?

    init(authenticator: MobileOwnerAuthenticating,
         defaults: UserDefaults = .standard,
         timeout: TimeInterval = MobileOwnerUnlock.backgroundTimeout,
         now: @escaping () -> Date = Date.init) {
        self.authenticator = authenticator
        self.defaults = defaults
        self.timeout = timeout
        self.now = now
        self.required = defaults.bool(forKey: MobileSecurityPrefs.requireOwnerCheckKey)
    }

    /// Whether to show the "Unlocked for this session" indicator.
    var showsUnlocked: Bool { required && unlocked }

    /// Gate for a guarded action. With the preference off this succeeds
    /// without a prompt. With it on, it prompts unless the window is open,
    /// and only a successful check opens the window.
    func authorize(reason: String) async -> MobileOwnerAuthResult {
        guard required else { return .success }
        expireIfBackgroundedTooLong()
        if unlocked { return .success }
        let result = await authenticator.authenticate(reason: reason)
        if result == .success { unlocked = true }
        return result
    }

    /// Turning the check on needs no prompt. Turning it off always needs a
    /// fresh successful check, even inside an open window, so someone holding
    /// an unlocked phone cannot quietly disable it.
    @discardableResult
    func setRequired(_ on: Bool) async -> MobileOwnerAuthResult {
        guard on != required else { return .success }
        if !on {
            let result = await authenticator.authenticate(reason: Self.turnOffReason)
            guard result == .success else { return result }
        }
        required = on
        defaults.set(on, forKey: MobileSecurityPrefs.requireOwnerCheckKey)
        unlocked = false
        backgroundedAt = nil
        return .success
    }

    func didEnterBackground() {
        if backgroundedAt == nil { backgroundedAt = now() }
    }

    func didBecomeActive() {
        expireIfBackgroundedTooLong()
        backgroundedAt = nil
    }

    func deviceDidLock() { lockNow() }

    func lockNow() {
        unlocked = false
        backgroundedAt = nil
    }

    private func expireIfBackgroundedTooLong() {
        guard let since = backgroundedAt, now().timeIntervalSince(since) > timeout else { return }
        unlocked = false
    }
}

/// Decides one pick from the Access menu. Nothing but `.applied` changes the
/// chat's mode.
enum MobileAccessModeSwitch {
    enum Outcome: Equatable {
        case applied(String)
        case unavailable(String)
        case authenticationFailed
        case authenticationCanceled
    }

    static let fullReason = "Confirm it is you before agents on your Mac run without asking."
    static let failedNotice = "Could not confirm it is you. Access mode was not changed."

    @MainActor
    static func request(to mode: String, agent: String, unlock: MobileOwnerUnlock) async -> Outcome {
        guard MobileAccessMode.selectable(mode, agent: agent) else {
            return .unavailable(MobileAccessMode.unavailableReason(for: mode, agent: agent)
                                ?? "This agent does not support that Access mode.")
        }
        guard mode == MobileAccessMode.full else { return .applied(mode) }
        switch await unlock.authorize(reason: fullReason) {
        case .success: return .applied(mode)
        case .failed: return .authenticationFailed
        case .canceled: return .authenticationCanceled
        }
    }
}

/// Decides whether an approval answer may leave the phone. Deny and allow
/// once never prompt. A remembered scope (session, project or global) goes
/// through the owner check first; when that fails nothing is sent and the
/// card stays open.
enum MobileApprovalScopeGate {
    enum Outcome: Equatable {
        case send(scope: String)
        case blocked(MobileOwnerAuthResult)
    }

    static let rememberReason = "Confirm it is you before this approval is remembered."
    static let blockedNotice = "Could not confirm it is you. Nothing was sent. Choose Once, or try again."

    @MainActor
    static func resolve(decision: String, scope: String, unlock: MobileOwnerUnlock) async -> Outcome {
        guard decision == "allow", !scope.isEmpty else { return .send(scope: scope) }
        let result = await unlock.authorize(reason: rememberReason)
        return result == .success ? .send(scope: scope) : .blocked(result)
    }
}
