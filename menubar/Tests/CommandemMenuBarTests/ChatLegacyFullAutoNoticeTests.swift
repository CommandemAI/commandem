import XCTest
@testable import CommandemMenuBar

// Matching-only new API tests. Compilation is not an old-source semantic RED.
final class ChatLegacyFullAutoNoticeTests: XCTestCase {
    private func accepts(_ text: String, provider: String? = "codex") -> Bool {
        ChatLegacyFullAutoNotice.isCanonicalLegacyFullAutoSummary(provider: provider, text: text)
    }

    func testCanonicalSingularPluralAndLargestPositiveInt() {
        XCTAssertTrue(accepts("Full autonomy auto-approved 1 command."))
        XCTAssertTrue(accepts("Full autonomy auto-approved 68 commands."))
        XCTAssertTrue(accepts("Full autonomy auto-approved \(Int.max) commands."))
    }

    func testEverySourcePinnedNotableLabelAndFiveDistinctLabels() {
        let labels = ["git push", "git reset", "git rebase", "git filter-repo", "git filter-branch",
            "git remote", "git tag", "gh", "claude", "codex", "gemini", "curl", "wget",
            "rsync", "scp", "sftp", "ssh", "nc", "ncat", "telnet", "npm publish",
            "pnpm publish", "yarn publish", "twine", "cargo publish", "gem push", "aws", "gcloud", "az"]
        XCTAssertEqual(labels.count, 29)
        for label in labels {
            XCTAssertTrue(accepts("Full autonomy auto-approved 1 command, including \(label)."), label)
        }
        XCTAssertTrue(accepts("Full autonomy auto-approved 5 commands, including curl, git push, aws, npm publish, ssh."))
        XCTAssertTrue(accepts("Full autonomy auto-approved 99 commands, including ssh, curl."))
        XCTAssertTrue(accepts("Full autonomy auto-approved \(Int.max) commands, including git filter-branch, git filter-repo, cargo publish, pnpm publish, yarn publish."))
    }

    func testNoncanonicalOrOverflowingCountsStayVisible() {
        for count in ["0", "-1", "+1", "01", "00", "1.0", "1e3", "١", "１", "\(Int.max)0"] {
            XCTAssertFalse(accepts("Full autonomy auto-approved \(count) commands."), count)
            XCTAssertFalse(accepts("Full autonomy auto-approved \(count) command."), count)
        }
    }

    func testExactNounPunctuationWhitespaceAndWholeRecord() {
        for text in [
            "Full autonomy auto-approved 1 commands.",
            "Full autonomy auto-approved 2 command.",
            "Full autonomy auto-approved 2 commands",
            "Full autonomy auto-approved 2 commands..",
            "Full autonomy auto-approved 2 commands. ",
            " Full autonomy auto-approved 2 commands.",
            "Full autonomy auto-approved  2 commands.",
            "Full autonomy auto-approved\t2 commands.",
            "full autonomy auto-approved 2 commands.",
            "Full autonomy auto-approved 2 commands.\n",
            "Full autonomy auto-approved 2 commands. Privacy denied the next request.",
            "Quoted: Full autonomy auto-approved 2 commands.",
            "\"Full autonomy auto-approved 2 commands.\""
        ] { XCTAssertFalse(accepts(text), text) }
    }

    func testMalformedUnknownDuplicateAndTooManyNotablesStayVisible() {
        for text in [
            "Full autonomy auto-approved 1 command, including curl, wget.",
            "Full autonomy auto-approved 2 commands, including curl, curl.",
            "Full autonomy auto-approved 6 commands, including curl, wget, ssh, aws, gh, az.",
            "Full autonomy auto-approved 2 commands, including WebFetch.",
            "Full autonomy auto-approved 2 commands, including future-tool.",
            "Full autonomy auto-approved 2 commands, including curl,wget.",
            "Full autonomy auto-approved 2 commands, including curl,  wget.",
            "Full autonomy auto-approved 2 commands, including curl, .",
            "Full autonomy auto-approved 2 commands, including .",
            "Full autonomy auto-approved 2 commands, including curl. denied",
            "Full autonomy auto-approved 2 commands, including curl, wget.."
        ] { XCTAssertFalse(accepts(text), text) }
    }

    func testUnknownAndOtherProvidersStayVisible() {
        for provider in [nil, "", "claude", "gemini", "antigravity", "Codex", " codex", "codex "] as [String?] {
            XCTAssertFalse(accepts("Full autonomy auto-approved 2 commands.", provider: provider))
        }
    }

    func testOversizedOrNonASCIIRecordsStayVisible() {
        XCTAssertEqual(ChatLegacyFullAutoNotice.maximumRecordBytes, 256)
        XCTAssertFalse(accepts("Full autonomy auto-approved 2 commands." + String(repeating: "x", count: 100_000)))
        XCTAssertFalse(accepts(String(repeating: "x", count: 256)))
        XCTAssertFalse(accepts(String(repeating: "x", count: 257)))
        XCTAssertFalse(accepts("Full autonomy auto-approved 2 commands, including cürl."))
        XCTAssertFalse(accepts("Full autonomy auto-approved 2 commands.\u{00A0}"))
        // Runtime/allocation performance is not measured by this source test.
    }
}
