import Foundation

/// Compatibility presentation for the source-pinned legacy Codex summary.
/// This is not a permission, source-attestation or history-sanitization rule.
enum ChatLegacyFullAutoNotice {
    static let maximumRecordBytes = 256
    private static let prefix = Array("Full autonomy auto-approved ".utf8)
    private static let notableLabels: Set<String> = [
        "git push", "git reset", "git rebase", "git filter-repo", "git filter-branch",
        "git remote", "git tag", "gh", "claude", "codex", "gemini", "curl", "wget",
        "rsync", "scp", "sftp", "ssh", "nc", "ncat", "telnet", "npm publish",
        "pnpm publish", "yarn publish", "twine", "cargo publish", "gem push",
        "aws", "gcloud", "az"
    ]

    static func isCanonicalLegacyFullAutoSummary(provider: String?, text: String) -> Bool {
        guard provider == "codex" else { return false }
        // Bound inspected input before any full-string count/conversion/split.
        let bytes = Array(text.utf8.prefix(maximumRecordBytes + 1))
        guard bytes.count <= maximumRecordBytes, bytes.allSatisfy({ $0 < 0x80 }),
              bytes.starts(with: prefix) else { return false }
        var cursor = prefix.count
        guard cursor < bytes.count, (49...57).contains(bytes[cursor]) else { return false }
        var count = 0
        while cursor < bytes.count, (48...57).contains(bytes[cursor]) {
            let (scaled, productOverflow) = count.multipliedReportingOverflow(by: 10)
            let (next, sumOverflow) = scaled.addingReportingOverflow(Int(bytes[cursor] - 48))
            guard !productOverflow, !sumOverflow else { return false }
            count = next
            cursor += 1
        }
        let noun = Array((count == 1 ? " command" : " commands").utf8)
        guard cursor + noun.count <= bytes.count,
              bytes[cursor..<(cursor + noun.count)].elementsEqual(noun) else { return false }
        cursor += noun.count
        if cursor + 1 == bytes.count { return bytes[cursor] == 46 }
        let including = Array(", including ".utf8)
        guard cursor + including.count < bytes.count,
              bytes[cursor..<(cursor + including.count)].elementsEqual(including),
              bytes.last == 46 else { return false }
        cursor += including.count
        let tail = String(decoding: bytes[cursor..<(bytes.count - 1)], as: UTF8.self)
        let labels = tail.components(separatedBy: ", ")
        return (1...5).contains(labels.count) && labels.count <= count
            && Set(labels).count == labels.count
            && labels.allSatisfy { notableLabels.contains($0) }
    }
}
