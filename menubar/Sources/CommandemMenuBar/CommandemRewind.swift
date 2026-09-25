import Foundation

// CommandemRewind shells `commandem rewind` to branch a chat session rewound to
// just before a given user-message index, returning the NEW session id. It's
// the menubar side of the edit-a-message feature: rewind, then resume the
// new session and re-send the edited text. The original session is untouched.
enum CommandemRewind {
    // `fromEnd` counts user messages backward from the session's END
    // (1 = the last) and `expect` is the original text of that message: the
    // pane holds only a replayed tail of a long session, so a position counted
    // from the start of what it holds is not a position in the file (owner
    // report 2026-09-24: a tail-relative index 5 cut a long session to its
    // first two prompts). The CLI refuses when `expect` does not match.
    static func rewind(commandemPath: String?, project: String,
                       session: String, fromEnd: Int, expect: String) async -> String? {
        let r = await CommandemExec.capture(
            commandemPath: commandemPath,
            ["rewind", "--session", session, "--before", "\(fromEnd)", "--from-end",
             "--expect", expect, "--json", project])
        guard r.ok, let data = r.output.data(using: .utf8) else { return nil }
        struct Resp: Decodable { let session: String }
        return decodeJSON(Resp.self, from: data, context: "rewind")?.session
    }
}
