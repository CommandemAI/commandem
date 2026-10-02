import Foundation

// CommandemDeps reads `commandem doctor --deps --json` -- the external/local
// toolchain preflight (claude/git required; gh/go/gemini/openai/local/apple
// model providers + node/swift/xcodegen app toolchain, optional). Pure
// transport; the Go side owns what counts as configured, this file decodes
// it for the Dependencies settings section.
enum CommandemDeps {
    struct Dep: Decodable, Identifiable {
        let name: String
        let ok: Bool
        let status: String  // "ok", "warn", "skip", "missing"
        let required: Bool
        let detail: String
        var fix: String?

        var id: String { name }
    }

    struct Report: Decodable {
        let deps: [Dep]
    }

    static func fetch(commandemPath: String?) async -> Report? {
        let r = await CommandemExec.capture(commandemPath: commandemPath,
                                          ["doctor", "--deps", "--json"])
        guard let data = r.output.data(using: .utf8) else { return nil }
        return decodeJSON(Report.self, from: data, context: "deps")
    }
}
