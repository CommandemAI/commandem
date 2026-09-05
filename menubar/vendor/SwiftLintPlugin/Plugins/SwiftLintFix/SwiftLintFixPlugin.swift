import PackagePlugin

/// No-op stand-in for the upstream fix command plugin (never invoked by our
/// build; present so the stub exports the same product set as upstream).
@main
struct SwiftLintFix: CommandPlugin {
    func performCommand(context: PluginContext, arguments: [String]) async throws {}
}
