import Foundation

// CommandemRewind shells `commandem rewind` to branch a chat session rewound to
// just before a given user-message index, returning the NEW session id. It's
// the menubar side of the edit-a-message feature: rewind, then resume the
// new session and re-send the edited text. The original session is untouched.
enum CommandemRewind {
    static func rewind(commandemPath: String?, project: String,
                       session: String, before: Int) async -> String? {
        let r = await CommandemExec.capture(
            commandemPath: commandemPath,
            ["rewind", "--session", session, "--before", "\(before)", "--json", project])
        guard r.ok, let data = r.output.data(using: .utf8) else { return nil }
        struct Resp: Decodable { let session: String }
        return decodeJSON(Resp.self, from: data, context: "rewind")?.session
    }
}
