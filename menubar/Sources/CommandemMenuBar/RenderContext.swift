import SwiftUI

private enum RenderContextKey: EnvironmentKey {
    static let defaultValue = RenderWatch.Context.unknown
}

extension EnvironmentValues {
    var renderContext: RenderWatch.Context {
        get { self[RenderContextKey.self] }
        set { self[RenderContextKey.self] = newValue }
    }
}

extension RenderWatch.Context {
    func inPane(_ pane: String) -> Self { Self(window: window, pane: pane) }
}

struct RenderContextScope: ViewModifier {
    let context: RenderWatch.Context

    func body(content: Content) -> some View {
        content.environment(\.renderContext, context)
    }
}

/// Each scene instance owns a content-free identity for its lifetime.
struct RenderWindowScope: ViewModifier {
    let role: String
    @State private var instance = UUID().uuidString

    func body(content: Content) -> some View {
        content.environment(\.renderContext, .init(window: "\(role)-\(instance)"))
    }
}
