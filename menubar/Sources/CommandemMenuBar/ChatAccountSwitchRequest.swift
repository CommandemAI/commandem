import Foundation

/// `commandem chat switch-account <lane> <account>` (Mission m-1b9e9163): move
/// one live lane to another account. The proxy restarts on that account and
/// resumes the same session (Go arms the restart-with-brief from 13ae6f717 when
/// the session is carried across accounts), without relaunching the app.
enum ChatAccountSwitchRequest {
    enum Decision: Equatable { case switchAccount, refuseBusy, refuseSame, refuseNotRunning }

    static func decide(running: Bool, busy: Bool, force: Bool, current: String, target: String) -> Decision {
        guard running else { return .refuseNotRunning }
        let now = current.isEmpty ? "default" : current
        if now.caseInsensitiveCompare(target) == .orderedSame { return .refuseSame }
        return busy && !force ? .refuseBusy : .switchAccount
    }

    private static func because(_ reason: String) -> String {
        reason.isEmpty ? "" : " (reason: \(reason))"
    }

    static func disclosure(from: String, to: String, reason: String, resumed: Bool) -> String {
        // Name what was carried: the live conversation moves with the switch
        // (copied, or summarized when too large); the Go carry notice gives the size.
        let session = resumed
            ? " The conversation from account \(from) was carried to \(to) and resumed there; the original stays under \(from)."
            : " It had no session yet, so it starts fresh."
        return "Switched this chat from account \(from) to \(to) on request\(because(reason)).\(session)"
    }

    static func refusal(target: String, reason: String, decision: Decision) -> String {
        let asked = "A switch to account \(target) was requested\(because(reason))"
        switch decision {
        case .refuseBusy:
            return asked + " but a turn is running, so it was not applied. Send it again with --force to interrupt the turn."
        case .refuseSame:
            return asked + " but this chat is already on that account."
        default:
            return asked + " but this chat is not running, so it was not applied."
        }
    }
}
