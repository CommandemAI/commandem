import Foundation

/// Receiving/decoding policy only. This does not prove physical closure,
/// registry/current-mount authority, or an expected working directory.
@MainActor
enum ProjectDashboardLoading {
    typealias Controller = ProjectDashboardController<ProjectDashboardSnapshot>
    typealias Receive = @Sendable (_ executable: String, _ project: String,
                                  _ configuration: ProjectNewsTransport.Configuration) async -> ProjectNewsTransport.Result

    static func loader(configuration: ProjectNewsTransport.Configuration = .init(),
                       receiving: @escaping Receive = { executable, project, configuration in
                           await ProjectNewsTransport.readProjectDashboard(executable: executable,
                               project: project, configuration: configuration)
                       }) -> Controller.Loader {
        { request in
            let result = await receiving(request.context.executable, request.context.project, configuration)
            // Cancellation or an async return never substitutes for this fact.
            // The production receiving boundary must qualify its own Result.
            guard result.closed else { return .unresolved }
            guard !Task.isCancelled, result.failure != .cancelled else {
                return .closed(.failure(.cancelled))
            }
            guard result.ok else { return .closed(.failure(.loadFailed)) }
            do {
                let value = try ProjectDashboardSnapshot.decode(result.output,
                    expectedProject: request.context.project)
                return .closed(.value(value))
            } catch {
                // Fixed safe code only: never retain/render raw body or error.
                return .closed(.failure(.loadFailed))
            }
        }
    }
}
