import Foundation

/// The ONE place the window's run brake lives (design-review 18, slice B1).
/// "Stop all runs" and "Allow runs again" used to be four separately worded
/// buttons (Kill all / Stop all / Kill All) each building `kill --all` by
/// hand. Labels, help text, argument vectors and the executor are defined
/// here once; every screen calls through. VoiceCommand, CommandemIntents and
/// SwarmsModel are not screens and keep their own argument vectors (the
/// brake source scan in ScreenNameGuardTests names that allowlist).
///
/// The CLI verb (`kill --all`, `kill --clear`) is unchanged: this is a label
/// and call-site consolidation, nothing on the wire moves.
enum RunBrake {
    static let stopAllTitle = "Stop all runs"
    static let allowAgainTitle = "Allow runs again"
    static let stopAllHelp = "Stops every run at its next turn boundary and keeps new runs from starting until you allow them again."
    static let allowAgainHelp = "Lets the runner start runs again after Stop all runs."
    static let stopOneHelp = "Stop only this run. Other runs keep going."

    static let stopAllArguments = ["kill", "--all"]
    static let allowAgainArguments = ["kill", "--clear"]

    /// Runs the brake and returns the captured result. Callers own their own
    /// flash message and refresh, because each screen reloads differently.
    @discardableResult
    static func stopAll(model: CommandemModel) async -> CommandemExec.Result {
        await CommandemExec.capture(commandemPath: model.commandemPath, stopAllArguments)
    }

    @discardableResult
    static func allowAgain(model: CommandemModel) async -> CommandemExec.Result {
        await CommandemExec.capture(commandemPath: model.commandemPath, allowAgainArguments)
    }
}
