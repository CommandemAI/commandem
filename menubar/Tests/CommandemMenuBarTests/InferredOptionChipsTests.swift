import XCTest
@testable import CommandemMenuBar

/// Labelled eval corpus for `InferredOptionChips.infer` (the complexity_eval
/// pattern: a heuristic ships only with a corpus and accuracy floors). All
/// messages are synthetic. `want` is the label a careful reader would give:
/// does the message end by asking the owner to choose or report, with the
/// list being the choices.
final class InferredOptionChipsTests: XCTestCase {
    struct Case { let name: String; let text: String; let want: Bool }

    static let corpus: [Case] = positives + negatives

    // MARK: positives (Claude-, Codex-, Gemini-, Antigravity-style)
    static let positives: [Case] = [
        // The exact owner example (Codex style, (owner request) bullets).
        .init(name: "owner-example", text: "Which of these matches what you see on the phone?\n\n\u{2022} Phone Wi-Fi is off; Mac pane is open\n\u{2022} I can't do that right now\n\u{2022} The pane disappeared", want: true),
        .init(name: "codex-1", text: "I can take this two ways. Which do you want?\n\n\u{2022} Patch the parser in place\n\u{2022} Replace the parser with the shared one", want: true),
        .init(name: "codex-2", text: "The build is green. Pick the next step:\n\n\u{2022} Land the branch\n\u{2022} Run the soak test first\n\u{2022} Open a draft for review", want: true),
        .init(name: "codex-3", text: "I found two candidate fixes and have not changed anything yet. Let me know which to apply.\n\n\u{2022} Raise the timeout to 30s\n\u{2022} Retry once on failure", want: true),
        .init(name: "codex-4", text: "How should I proceed?\n\n\u{2022} Keep the old flag\n\u{2022} Remove the old flag\n\u{2022} Deprecate it for one release", want: true),
        .init(name: "codex-5", text: "Tell me what happened when you tapped it:\n\n\u{2022} Nothing happened\n\u{2022} It opened the wrong screen\n\u{2022} The app closed", want: true),
        .init(name: "codex-6", text: "Do you want me to continue?\n\n\u{2022} Yes, continue with the migration\n\u{2022} No, stop here", want: true),
        .init(name: "codex-7", text: "Two options for the cache:\n\n\u{2022} In-memory with a 5 minute expiry\n\u{2022} On disk with no expiry\n\nWhich one should I use?\n\n\u{2022} In-memory\n\u{2022} On disk", want: true),
        .init(name: "claude-dash-1", text: "I can fix this now or write it up first. Which do you prefer?\n\n- Fix it now\n- Write it up first", want: true),
        .init(name: "claude-dash-2", text: "There are three reasonable places for the helper. Which should I pick?\n\n- internal/util\n- internal/store\n- a new package", want: true),
        .init(name: "claude-dash-3", text: "Should I update the roadmap as part of this change?\n\n- Yes, in this commit\n- Yes, in a follow-up\n- No", want: true),
        .init(name: "claude-bold", text: "Which direction do you want?\n\n- **Simple**: one file, no config\n- **Flexible**: a config file with defaults", want: true),
        .init(name: "claude-star", text: "Choose one of these to continue:\n\n* Add the test first\n* Fix the bug first", want: true),
        .init(name: "claude-code-span", text: "Which name do you prefer?\n\n- `fetchAll`\n- `loadEverything`\n- `pull`", want: true),
        .init(name: "claude-confirm", text: "Please confirm which environment to deploy to:\n\n- staging\n- production", want: true),
        .init(name: "claude-numbered-1", text: "Pick one and I will start:\n\n1. Refactor the loader\n2. Add caching\n3. Write docs", want: true),
        .init(name: "claude-numbered-2", text: "What would you like to do next?\n\n1. Review the diff\n2. Run the full test suite\n3. Merge to main\n4. Stop here", want: true),
        .init(name: "claude-numbered-paren", text: "Which of these do you want?\n\n1) Rename the verb\n2) Keep the verb and add an alias", want: true),
        .init(name: "claude-let-me-know", text: "Both approaches work and I have no strong preference, so let me know which you want.\n\n- Approach A: smaller diff\n- Approach B: cleaner types", want: true),
        .init(name: "claude-prose-then-list", text: "I checked the logs and the failure is intermittent. There are two ways to handle it and the trade-off is speed against certainty.\n\nWhat do you want to do?\n\n- Retry up to three times\n- Fail fast and report", want: true),
        .init(name: "gemini-1", text: "I am ready to proceed. How would you like to continue?\n\n* Generate the report\n* Edit the template\n* Cancel", want: true),
        .init(name: "gemini-2", text: "I have two possible interpretations of your request. Which one did you mean?\n\n* Rotate the key\n* Revoke the key", want: true),
        .init(name: "gemini-3", text: "Should I go ahead with the cleanup? Choose an option:\n\n* Delete the temporary files\n* Archive the temporary files\n* Leave them", want: true),
        .init(name: "gemini-4", text: "To move forward, I need one decision from you:\n\n* Use the existing schema\n* Add a new column\n\nPlease choose which you prefer.\n\n* Existing schema\n* New column", want: true),
        .init(name: "gemini-5", text: "Which scope should the change cover?\n\n* Only the iOS app\n* Only the Mac app\n* Both apps", want: true),
        .init(name: "agy-1", text: "I analysed the options. Which would you like me to implement?\n\n- Option 1: lazy loading\n- Option 2: pre-fetching\n- Option 3: do nothing", want: true),
        .init(name: "agy-2", text: "Do you want me to open the file or print the summary here?\n\n- Open the file\n- Print the summary", want: true),
        .init(name: "agy-3", text: "Ready when you are. What should I do next?\n\n\u{2022} Start the implementation\n\u{2022} Draft a plan first\n\u{2022} Ask the reviewer", want: true),
        .init(name: "agy-4", text: "Tell me which result you got:\n\n1. The page loaded\n2. A blank page\n3. An error message", want: true),
        .init(name: "report-1", text: "Can you tell me what you are seeing now?\n\n- The window is blank\n- The window shows old content\n- The window is fine", want: true),
        .init(name: "report-2", text: "Which of these describes the problem?\n\n- It is slow to open\n- It crashes on open\n- It opens but shows nothing", want: true),
        .init(name: "six-items", text: "Which area should I look at first?\n\n- Chat\n- Plan\n- Bridge\n- Review\n- Settings\n- Log", want: true),
        .init(name: "trailing-blank", text: "Which do you want?\n\n- First choice\n- Second choice\n\n\n", want: true),
        // Ruling 2026-11-16 additions (synthetic, written for each rule).
        .init(name: "rule-cue-report-back", text: "Report back with what the console prints after the restart:\n\n- Nothing\n- A timeout line\n- A stack trace", want: true),
        .init(name: "rule-cue-up-to-you", text: "Either layout is fine with me, so it is up to you:\n\n- Two columns\n- A single column", want: true),
        .init(name: "rule-cue-your-call", text: "That is your call on the retention period:\n\n- 7 days\n- 30 days\n- 90 days", want: true),
        .init(name: "rule-cue-tell-me-which", text: "Tell me which mirror you used:\n\n- The EU mirror\n- The US mirror", want: true),
        .init(name: "rule-colon-with-cue", text: "Choose the log level to ship:\n\n- info\n- warn\n- error", want: true),
        .init(name: "rule-code-short-item", text: "Which message appeared in the terminal?\n\n- `Linked 14 targets`\n- `error: unresolved symbol foo`\n- `warning: stale index`", want: true),
        .init(name: "rule-intent-then-question", text: "Here are the two designs I sketched. Which do you want built?\n\n- The queue\n- The scheduler", want: true),
        // Ruling 2026-11-17 additions.
        .init(name: "r2-imperative-beats-intent-1", text: "The two parsers disagree on trailing commas. Pick one and I'll carry on:\n\n- Accept trailing commas\n- Reject trailing commas", want: true),
        .init(name: "r2-imperative-beats-intent-2", text: "Choose one and I'll start the migration:\n\n1. Online, with a short lock\n2. Offline, in the maintenance window", want: true),
        .init(name: "r2-select-cue-1", text: "Both layouts render. Select one of these:\n\n- Compact\n- Spacious", want: true),
        .init(name: "r2-select-cue-2", text: "Select the screen you ended up on:\n\n- Settings\n- The inbox\n- A blank sheet", want: true),
        .init(name: "r2-whole-code-item", text: "Which flags did you pass?\n\n- `--force-with-lease --no-verify --quiet`\n- `--dry-run`", want: true),
        .init(name: "r2-error-strings", text: "Tell me which message you see:\n\n- `Connection refused: localhost:5432`\n- `FATAL: role \"app\" does not exist`", want: true),
        .init(name: "r3-ask-last-sentence", text: "Two layouts fit the screen. Which do you prefer?\n\n- Wide\n- Narrow", want: true),
        .init(name: "r3-prefer-ask", text: "Tell me what you prefer for the empty state:\n\n- An illustration\n- Plain text", want: true),
    ]

    // MARK: negatives
    static let negatives: [Case] = [
        .init(name: "status-1", text: "Done. Here is where things stand:\n\n- The parser change is merged\n- Tests pass locally\n- The roadmap is updated", want: false),
        .init(name: "status-2", text: "Build finished.\n\n\u{2022} 214 tests passed\n\u{2022} 0 failed\n\u{2022} 3 skipped", want: false),
        .init(name: "status-3", text: "Summary of the session:\n\n- Fixed the crash on launch\n- Added a regression test\n- Updated the docs", want: false),
        .init(name: "changelist-1", text: "Changes made:\n\n- Renamed the helper\n- Moved the tests\n- Removed the dead flag", want: false),
        .init(name: "changelist-2", text: "I updated the following:\n\n\u{2022} Added a timeout to the client\n\u{2022} Logged the failure reason\n\u{2022} Cleaned up the imports", want: false),
        .init(name: "changelist-3", text: "What changed in this commit:\n\n* New verb with an end to end case\n* Help text regenerated\n* Index updated", want: false),
        .init(name: "findings-1", text: "Audit findings:\n\n- The cache never expires\n- The lock is held across the network call\n- Errors are swallowed in the retry loop", want: false),
        .init(name: "findings-2", text: "I reviewed the diff and found these issues:\n\n1. A missing nil check\n2. An off by one in the loop\n3. A stale comment", want: false),
        .init(name: "findings-3", text: "Here is what I found in the logs:\n\n\u{2022} Three timeouts between noon and one\n\u{2022} One restart at 12:40\n\u{2022} No errors afterwards", want: false),
        .init(name: "files-1", text: "Files touched:\n\n- internal/store/write.go\n- internal/store/write_test.go\n- docs/contract-resilience.md", want: false),
        .init(name: "files-2", text: "The relevant files are:\n\n\u{2022} menubar/Sources/App.swift\n\u{2022} menubar/Sources/Views.swift", want: false),
        .init(name: "files-3", text: "Created:\n\n* a.go\n* a_test.go\n* b.go", want: false),
        .init(name: "steps-1", text: "To reproduce this:\n\n1. Open the app\n2. Switch to the Plan tab\n3. Drag a row to the top", want: false),
        .init(name: "steps-2", text: "Run these steps to install:\n\n1. Build the binary\n2. Copy it to the bin directory\n3. Relaunch the app", want: false),
        .init(name: "steps-3", text: "Next steps:\n\n- Merge the branch\n- Install from main\n- Restart the app", want: false),
        .init(name: "steps-4", text: "Here is the plan I will follow:\n\n1. Write the failing test\n2. Make it pass\n3. Update the roadmap", want: false),
        .init(name: "list-then-prose-1", text: "Things I checked:\n\n- The config\n- The cache\n\nNone of them explain the delay, so I am looking at the network layer next.", want: false),
        .init(name: "list-then-prose-2", text: "- First point\n- Second point\n\nThat is the whole picture. Nothing else needs your attention.", want: false),
        .init(name: "list-then-question", text: "Notes so far:\n\n- The parser is fine\n- The writer is slow\n\nDoes that match what you expected?", want: false),
        .init(name: "no-list-question", text: "Which of these do you want, the quick fix or the proper one? I would pick the proper one.", want: false),
        .init(name: "plain-prose", text: "The change is in and the tests pass. Nothing further is needed from you.", want: false),
        .init(name: "single-item", text: "The only remaining task:\n\n- Update the roadmap", want: false),
        .init(name: "seven-items", text: "The modules involved:\n\n- a\n- b\n- c\n- d\n- e\n- f\n- g", want: false),
        .init(name: "long-items", text: "What went wrong:\n\n- The retry loop reads the response body twice, which exhausts the reader on the second pass and silently returns an empty payload\n- The cache key ignores the account, so two accounts share one entry", want: false),
        .init(name: "nested", text: "Plan overview:\n\n- Backend\n  - Add the endpoint\n  - Add the test\n- Frontend", want: false),
        .init(name: "links-only", text: "Sources I used:\n\n- [Spec](https://example.com/spec)\n- [Notes](https://example.com/notes)", want: false),
        .init(name: "bare-urls", text: "Useful links:\n\n- https://example.com/one\n- https://example.com/two", want: false),
        .init(name: "code-heavy", text: "Commands I ran:\n\n- `go build ./... && go vet ./... && go test -p 4 ./internal/store`\n- `make ci-local`", want: false),
        .init(name: "tests-list", text: "Tests added:\n\n- TestWriteAtomicRefusesNewerSchema\n- TestCorruptFileIsQuarantined\n- TestAppendLineIsAtomic", want: false),
        .init(name: "risks", text: "Risks I see:\n\n- The migration is not reversible\n- The cache may serve stale data", want: false),
        .init(name: "colon-no-cue", text: "Remaining work:\n\n- Docs\n- Roadmap entry", want: false),
        .init(name: "not-verified", text: "Not verified:\n\n- The iOS build\n- The soak test\n- The live window", want: false),
        .init(name: "agent-report-gemini", text: "I have completed the analysis. Key observations:\n\n* Latency is dominated by disk reads\n* Memory use is stable\n* No leaks were detected", want: false),
        .init(name: "agent-report-codex", text: "Implemented the change and ran the focused tests.\n\n\u{2022} Added the detector\n\u{2022} Wired it into the document builder\n\u{2022} Added a snapshot case", want: false),
        .init(name: "agent-report-agy", text: "The task is complete. I made these edits:\n\n- Updated the schema\n- Regenerated the fixtures", want: false),
        .init(name: "numbered-results", text: "Results:\n\n1. Baseline: 120 ms\n2. With cache: 40 ms\n3. With cache and batching: 25 ms", want: false),
        .init(name: "cue-in-body-list-is-report", text: "I looked at which files changed in the last release.\n\n- cmd/commandem/main.go\n- internal/store/write.go", want: false),
        .init(name: "wrapped-item", text: "Which do you want?\n\n- A long first choice that\n  wraps onto a second line\n- Second", want: false),
        .init(name: "rule-colon-you-no-cue", text: "To try this on your machine:\n\n- Pull the branch\n- Run the app\n- Open the sidebar", want: false),
        .init(name: "rule-intent-with-cue-1", text: "I considered a few options and rejected these:\n\n- A global lock\n- A retry queue\n- A second cache", want: false),
        .init(name: "rule-intent-with-cue-2", text: "I'll pick the safest path, so here is what I will do:\n\n- Add the guard\n- Add the test", want: false),
        .init(name: "rule-intent-ill", text: "You can choose later. For now I'm going to:\n\n- Draft the notes\n- Tag the build", want: false),
        .init(name: "rule-intent-i-changed", text: "Pick the diff view you like to inspect it. I changed three things:\n\n- The header\n- The footer\n- The margins", want: false),
        .init(name: "rule-cue-two-paragraphs-up", text: "Let me know which you prefer.\n\nThe notes below are only the current state of the branch.\n\n- Parser merged\n- Writer pending", want: false),
        .init(name: "rule-code-long-item", text: "Which one did you run?\n\n- `go test -p 4 ./internal/store ./internal/chatarchive ./cmd/commandem ./internal/brief ./internal/policy`\n- `make ci-local`", want: false),
        .init(name: "r2-summary-beats-earlier-cue", text: "Tell me if I missed anything. The summary of this work:\n\n- Moved the loader\n- Split the tests", want: false),
        .init(name: "r2-intent-beats-earlier-cue", text: "You can pick the colours later. I'll now do the following:\n\n- Wire the setting\n- Add the test", want: false),
        .init(name: "r2-findings-after-cue", text: "Please choose how to proceed once you read this. Findings so far:\n\n- The cache is cold\n- The index is stale", want: false),
        .init(name: "r3-options-statement", text: "The build options now live in two files:\n\n- config/build.yaml\n- config/release.yaml", want: false),
        .init(name: "r3-why-question-1", text: "Why did the sync fail?\n\n- The token had expired\n- The server returned a 502", want: false),
        .init(name: "r3-why-question-2", text: "What went wrong with the upload?\n\n- A timeout on the first chunk\n- A retry that reused the old id", want: false),
        .init(name: "r3-where-question", text: "Where does the config get read?\n\n- At launch\n- On every request", want: false),
        .init(name: "r3-select-statement", text: "The select list was reordered:\n\n- Recent first\n- Alphabetical after", want: false),
        .init(name: "r3-prefer-statement", text: "These settings prefer the local cache:\n\n- Profile\n- Theme", want: false),
        .init(name: "r3-cue-earlier-sentence", text: "Pick whichever you like later. The files below changed:\n\n- a.go\n- b.go", want: false),
    ]

    // MARK: scoring

    private func score(_ detect: (String) -> Bool) -> (precision: Double, recall: Double, misses: [String]) {
        var tp = 0, fp = 0, fn = 0
        var misses: [String] = []
        for c in Self.corpus {
            let got = detect(c.text)
            if got && c.want { tp += 1 }
            else if got && !c.want { fp += 1; misses.append("FP \(c.name)") }
            else if !got && c.want { fn += 1; misses.append("FN \(c.name)") }
        }
        let p = tp + fp == 0 ? 1.0 : Double(tp) / Double(tp + fp)
        let r = tp + fn == 0 ? 1.0 : Double(tp) / Double(tp + fn)
        return (p, r, misses)
    }

    func testCorpusIsLargeAndBalanced() {
        XCTAssertGreaterThanOrEqual(Self.corpus.count, 60)
        let pos = Self.positives.count
        XCTAssertTrue(pos >= 28 && pos <= Self.corpus.count - 28, "positives \(pos) of \(Self.corpus.count)")
        XCTAssertTrue(Self.positives.contains { $0.name == "owner-example" })
        XCTAssertEqual(Set(Self.corpus.map(\.name)).count, Self.corpus.count, "duplicate case names")
    }

    func testPrecisionAndRecallFloors() {
        let s = score { InferredOptionChips.infer($0, role: "assistant") != nil }
        print("INFERRED-CHIPS corpus=\(Self.corpus.count) precision=\(s.precision) recall=\(s.recall) misses=\(s.misses)")
        XCTAssertGreaterThanOrEqual(s.precision, 0.95, "precision; \(s.misses)")
        XCTAssertGreaterThanOrEqual(s.recall, 0.85, "recall; \(s.misses)")
    }

    /// The instrument can fail: a naive "any trailing list" detector must
    /// land below the precision floor on this corpus.
    func testNaiveTrailingListDetectorFailsTheFloor() {
        let naive = score { text in
            var lines = text.components(separatedBy: "\n")
            while let l = lines.last, l.trimmingCharacters(in: .whitespaces).isEmpty { lines.removeLast() }
            return lines.last.flatMap(InferredOptionChips.itemText) != nil
        }
        XCTAssertLessThan(naive.precision, 0.95)
    }

    /// Each case added for a ruling must be right on its own; the floors alone
    /// could hide a rule that regresses a single case.
    func testEveryRulingCaseIsClassifiedCorrectly() {
        for c in Self.corpus where c.name.hasPrefix("rule-") || c.name.hasPrefix("r2-") || c.name.hasPrefix("r3-") {
            XCTAssertEqual(InferredOptionChips.infer(c.text, role: "assistant") != nil, c.want, c.name)
        }
    }

    func testOnlyAssistantAndFenceWins() {
        XCTAssertNil(InferredOptionChips.infer("Which?\n\n- a\n- b", role: "user"))
        XCTAssertNil(InferredOptionChips.infer("Which?\n\n```options\nA\nB\n```\n\n- c\n- d", role: "assistant"))
        let fenced = "Which?\n\n```options\nA\nB\n```"
        XCTAssertEqual(InferredOptionChips.rewrite(fenced, role: "assistant"), fenced)
    }

    func testRewriteReplacesListWithFenceWithoutDuplicating() {
        let out = InferredOptionChips.rewrite("Which do you want?\n\n- **Fast**\n- Safe\n", role: "assistant")
        XCTAssertEqual(out, "Which do you want?\n\n```options\nFast\nSafe\n```\n")
        XCTAssertFalse(out.contains("- "))
    }
}
