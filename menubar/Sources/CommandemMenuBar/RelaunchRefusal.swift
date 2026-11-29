import CommandemRelaunch
import Foundation

/// Who asked for a relaunch, so a later diagnosis can tell the owner's button from an update or a script.
enum RelaunchRequester: String, Sendable {
    case button
    case autoUpdate = "auto-update"
    case cli
    case url
    case unknown
}

/// Why a relaunch cannot start. `reason` is the plain sentence the owner reads; `code` goes to the log.
struct RelaunchFailure: Equatable, Sendable {
    let code: String
    let reason: String
}

/// The checks the relaunch helper needs, made BEFORE any chat is stopped, so a refused relaunch leaves every
/// chat running (chats-unreadable diagnosis: chats were stopped first and nothing restarted them on refusal).
enum RelaunchPreflight {
    static func evaluate(bundlePath: String, installedBuildDate: Date?, helperPreparable: Bool) -> RelaunchFailure? {
        guard bundlePath.hasSuffix(".app") else {
            return .init(code: "not_an_app_bundle",
                         reason: "Commandem is not running from an installed Commandem.app, so it cannot relaunch itself.")
        }
        guard installedBuildDate != nil else {
            return .init(code: "installed_bundle_unreadable",
                         reason: "The installed Commandem.app could not be read. It may be in the middle of an install. Try again in a moment.")
        }
        guard helperPreparable else {
            return .init(code: "helper_unavailable", reason: "The relaunch helper could not be prepared.")
        }
        return nil
    }

    @MainActor static func production() -> RelaunchFailure? {
        evaluate(bundlePath: Bundle.main.bundleURL.path, installedBuildDate: CommandemRelaunch.installedBuildDate(),
                 helperPreparable: CommandemRelaunch.helperIsPreparable())
    }
}
