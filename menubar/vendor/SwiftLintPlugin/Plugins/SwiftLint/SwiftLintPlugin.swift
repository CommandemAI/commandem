import PackagePlugin

/// No-op replacement for the upstream lint prebuild command. The upstream
/// plugin lints the DEPENDENCY's sources, not ours; returning no commands
/// skips the broken-under-empty-environment swiftlint invocation entirely.
@main
struct SwiftLint: BuildToolPlugin {
    func createBuildCommands(context: PluginContext, target: Target) async throws -> [Command] {
        []
    }
}
