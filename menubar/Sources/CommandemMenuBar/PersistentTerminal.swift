import SwiftUI

/// Wire presentation only; holder admission, liveness and scope belong to Go.
enum PersistentTerminal {
    static let fleet = "@fleet"
    struct Reference: Decodable, Equatable, Identifiable {
        let id: String
        let project: String
        let workingDirectory: String
        let state: String
        enum CodingKeys: String, CodingKey { case id, project, state, workingDirectory = "working_directory" }
    }
    static func arguments(_ action: String, project: String, id: String? = nil) -> [String] {
        var args = ["open", "--shell-session", action]
        args += project == fleet ? ["--fleet"] : [project]
        if let id { args += ["--session-id", id] }
        if action != "attach" { args += ["--json"] }
        return args
    }
}

struct FleetTerminalPane: View {
    let model: CommandemModel
    var body: some View {
        TerminalTabView(project: PersistentTerminal.fleet,
            workingDir: FileManager.default.homeDirectoryForCurrentUser.path,
            commandemPath: model.commandemPath)
    }
}
