import Foundation

// CommandemConfig reads a project's Claude config/instruction files for
// the window's Config tab — `commandem config --json` (list) and
// `--show NAME` (contents). Read-only inspector; the Go verb owns
// which files count and path resolution.
enum CommandemConfig {
    struct Entry: Decodable, Identifiable, Hashable {
        let name: String
        let path: String
        let exists: Bool
        let size: Int
        var id: String { name }
    }

    static func list(commandemPath: String?, project: String) async -> [Entry] {
        let r = await CommandemExec.capture(commandemPath: commandemPath,
                                          ["config", "--json", project])
        guard r.ok, let data = r.output.data(using: .utf8),
              let entries = decodeJSON([Entry].self, from: data, context: "config")
        else { return [] }
        return entries
    }

    static func show(commandemPath: String?, project: String,
                     name: String) async -> String {
        // Flags before the positional (stdlib `flag` quirk).
        let r = await CommandemExec.capture(commandemPath: commandemPath,
                                          ["config", "--show", name, project])
        // File contents come from stdout; on failure show the stderr
        // diagnostic instead of a blank pane.
        return r.ok ? r.output : r.combined
    }
}
