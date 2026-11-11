import Foundation

/// Operator notes from another lane arrive with delivery plumbing appended
/// for the AGENT: the exact `commandem announce --to ...` reply command, a
/// "Sender label ... is not a chat address" note, and the lane-instructions
/// path (AnnounceWatch.composed, NamedAnnounceWatch.composed). The agent needs
/// that text, so it stays in the message. A human reading the transcript does
/// not, so the transcript folds it behind one dimmed "Reply route" line.
/// Only a TRAILING run of those exact plumbing paragraphs is split off; the
/// same words mid-message are conversation and stay put.
enum ReplyRoute {
    private static let prefixes = ["(To reply to ", "(Sender label ", "Lane instructions: "]

    static func split(_ text: String) -> (body: String, route: String?) {
        var cut: String.Index?
        for prefix in prefixes {
            if let r = text.range(of: "\n\n" + prefix), cut == nil || r.lowerBound < cut! {
                cut = r.lowerBound
            }
        }
        guard let cut else { return (text, nil) }
        let tail = String(text[cut...]).trimmingCharacters(in: .whitespacesAndNewlines)
        let paragraphs = tail.components(separatedBy: "\n\n")
        guard paragraphs.allSatisfy({ p in prefixes.contains { p.hasPrefix($0) } }) else { return (text, nil) }
        let body = String(text[..<cut]).trimmingCharacters(in: .whitespacesAndNewlines)
        return (body, tail)
    }
}
