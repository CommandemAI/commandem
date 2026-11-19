import XCTest
@testable import CommandemMenuBar

/// Labelled eval corpus for `InferredSectionTitles` (the complexity_eval
/// pattern: a heuristic ships only with a corpus and accuracy floors).
/// Synthetic messages only. Scored per LINE: `titles` lists the lines a
/// careful reader would call section titles; everything else is a negative
/// line, including the tempting colon lines inside the negative messages.
final class InferredSectionTitlesTests: XCTestCase {
    struct Case { let name: String; let text: String; let titles: [String] }

    static let filler = "The change touches several files across the project and each file follows the same simple pattern. The first part reads the input and validates it before anything else happens. The second part transforms the values and writes them into a small cache that other parts can read later. The last part reports what it did so that a person can follow the trail afterwards. None of this changes the public behaviour, and the existing tests continue to describe the contract. The team can review the pieces one at a time because each piece stands alone and carries its own small test. Reviewers can run the same checks locally, compare the output with the previous run, and confirm that nothing else moved while they were looking at it."

    static let positives: [Case] = [
        .init(name: "codex-1", text: "**Summary**\n\nI moved the parser into its own package.\n\n**Changes**\n\n- Split the file\n- Updated imports\n\n**Verification**\n\n- Ran the focused tests", titles: ["Summary", "Changes", "Verification"]),
        .init(name: "codex-2", text: "**What changed**\n- Renamed the helper\n- Removed the dead flag\n\n**What I checked**\n- Build passes\n- Tests pass", titles: ["What changed", "What I checked"]),
        .init(name: "codex-3", text: "**Findings**\n\nThe cache never expires, which explains the growth.\n\n**Next steps**\n\n1. Add an expiry\n2. Add a test", titles: ["Findings", "Next steps"]),
        .init(name: "codex-4", text: "**Result**\n\nThe build is green on the branch.\n\n**Files touched**\n\n- a.go\n- b.go\n\n**Risks**\n\nThe migration is not reversible.", titles: ["Result", "Files touched", "Risks"]),
        .init(name: "codex-5", text: "**Root cause**\n\nThe lock is held across the network call.\n\n**Fix**\n\nRelease the lock before sending.", titles: ["Root cause", "Fix"]),
        .init(name: "codex-6", text: "Implemented the detector.\n\n**Behavior**\n\n- Reads the lead paragraph\n- Ignores streaming rows\n\n**Tests**\n\n- Added a corpus", titles: ["Behavior", "Tests"]),
        .init(name: "codex-7", text: "**Current state**\n\nThe branch is ahead of main by two commits.\n\n**Not verified**\n\n- The live window\n- The soak run", titles: ["Current state", "Not verified"]),
        .init(name: "codex-8", text: "**Status**\n\nDone.\n\n**Notes for review**\n\nThe diff is small and mechanical.", titles: ["Status", "Notes for review"]),
        .init(name: "codex-9", text: "**Plan**\n- Write the test\n- Make it pass\n\n**Open questions**\n- None", titles: ["Plan", "Open questions"]),
        .init(name: "codex-10", text: "**Problem**\n\nSaving a draft drops the cursor position.\n\n**Cause**\n\nThe text is replaced on every rebuild.\n\n**Result**\n\nThe cursor now stays in place.", titles: ["Problem", "Cause", "Result"]),
        .init(name: "codex-11", text: "Done in two steps.\n\n**What I ran**\n\n- go build\n- go vet\n\n**What passed**\n\n- All of it", titles: ["What I ran", "What passed"]),
        .init(name: "codex-12", text: "**Review**\n\nThe change is correct and small.\n\n**Follow-ups**\n\n- Document the flag", titles: ["Review", "Follow-ups"]),
        .init(name: "codex-13", text: "**Setup**\n\nInstall the tool first.\n\n**Usage**\n\nRun it from the repo root.\n\n**Output**\n\nA JSON file in the temp directory.", titles: ["Setup", "Usage", "Output"]),
        .init(name: "codex-14", text: "**Decision needed**\n\nThe two layouts both work and differ only in spacing.\n\n**Recommendation**\n\nKeep the compact one.", titles: ["Decision needed", "Recommendation"]),
        .init(name: "claude-bold-1", text: "**Summary**\n\nThe crash came from a nil map write.\n\n**Fix**\n\nInitialise the map in the constructor.\n\n**Verification**\n\nThe regression test fails before and passes after.", titles: ["Summary", "Fix", "Verification"]),
        .init(name: "claude-bold-2", text: "**What I found:**\n\nTwo files share the same cache key.\n\n**What I changed:**\n\nThe key now includes the account.", titles: ["What I found", "What I changed"]),
        .init(name: "claude-bold-3", text: "**Plan**\n\n1. Reproduce\n2. Fix\n3. Test\n\n**Risks**\n\n- A rename touches many files", titles: ["Plan", "Risks"]),
        .init(name: "claude-bold-4", text: "**Context**\n\nThe owner asked for uniform chat formatting.\n\n**Approach**\n\nRewrite at build time.\n\n**Evidence**\n\nA labelled corpus with floors.", titles: ["Context", "Approach", "Evidence"]),
        .init(name: "claude-bold-5", text: "**Result**\n- Green\n\n**Caveats**\n- Not run live", titles: ["Result", "Caveats"]),
        .init(name: "gemini-1", text: "**Analysis**\n\nLatency is dominated by disk reads.\n\n**Recommendation**\n\nAdd a read cache.\n\n**Next Steps**\n\n* Prototype the cache\n* Measure again", titles: ["Analysis", "Recommendation", "Next Steps"]),
        .init(name: "gemini-2", text: "**Overview**\n\nThe module has three parts.\n\n**Details**\n\nEach part owns one file.", titles: ["Overview", "Details"]),
        .init(name: "gemini-3", text: "**Key Findings**\n\n* Memory use is stable\n* No leaks were found\n\n**Conclusion**\n\nThe service is healthy.", titles: ["Key Findings", "Conclusion"]),
        .init(name: "gemini-4", text: "**Goal**\n\nShip the release notes.\n\n**Steps Taken**\n\n* Drafted the notes\n* Checked the links\n\n**Outcome**\n\nReady for review.", titles: ["Goal", "Steps Taken", "Outcome"]),
        .init(name: "gemini-5", text: "**Background**\n\nThe feature flag was added last week.\n\n**Proposal**\n\nRemove the flag and keep the new path.", titles: ["Background", "Proposal"]),
        .init(name: "agy-1", text: "**Task Summary**\n\nUpdated the schema and regenerated the fixtures.\n\n**Changes Made**\n\n- Added a column\n- Regenerated fixtures", titles: ["Task Summary", "Changes Made"]),
        .init(name: "agy-2", text: "**Walkthrough**\n\nOpen the file and find the loader.\n\n**Validation**\n\nRun the focused tests.", titles: ["Walkthrough", "Validation"]),
        .init(name: "agy-3", text: "**Implementation**\n\nThe loader now streams the file.\n\n**Testing**\n\nA new case covers an empty file.\n\n**Notes**\n\nNo behavior change for small files.", titles: ["Implementation", "Testing", "Notes"]),
        .init(name: "agy-4", text: "**Issue**\n\nThe button is clipped on small widths.\n\n**Resolution**\n\nAllow the label to wrap.", titles: ["Issue", "Resolution"]),
        .init(name: "agy-5", text: "**Observations**\n\n- The header is fine\n- The footer overlaps\n\n**Proposed fix**\n\nAdd bottom padding.", titles: ["Observations", "Proposed fix"]),
        .init(name: "mixed-1", text: "**Summary**\n\nShort answer: yes.\n\n**Details**\n\nThe flag is read once at launch.", titles: ["Summary", "Details"]),
        .init(name: "mixed-2", text: "**Overview**\n\nThree options exist.\n\n**Option A**\n\nKeep the file.\n\n**Option B**\n\nSplit the file.", titles: ["Overview", "Option A", "Option B"]),
        .init(name: "mixed-3", text: "**Observed behavior**\n\nThe list jumps when the keyboard opens.\n\n**Expected behavior**\n\nThe list stays put.\n\n**Reproduction**\n\n1. Open the sheet\n2. Focus the field", titles: ["Observed behavior", "Expected behavior", "Reproduction"]),
        .init(name: "mixed-4", text: "**Before**\n\nThe loop retried forever.\n\n**After**\n\nThe loop stops after three tries.", titles: ["Before", "After"]),
        .init(name: "mixed-5", text: "**Pros**\n\n- Simple\n- Fast\n\n**Cons**\n\n- Less flexible", titles: ["Pros", "Cons"]),
        .init(name: "mixed-6", text: "**Architecture**\n\nOne service and one queue.\n\n**Data flow**\n\nRequests enter the queue and are drained in order.\n\n**Failure handling**\n\nA dead letter queue holds failures.", titles: ["Architecture", "Data flow", "Failure handling"]),
        .init(name: "mixed-7", text: "Step 1\n\nRead the config.\n\n**Step 2**\n\nWrite the cache.\n\n**Step 3**\n\nVerify the output.", titles: ["Step 2", "Step 3"]),
        .init(name: "mixed-8", text: "**Bug**\n\nA race between close and flush.\n\n**Fix**\n\nTake the lock first.\n\n**Test**\n\nA stress case with 200 iterations.", titles: ["Bug", "Fix", "Test"]),
        .init(name: "mixed-9", text: "**Install**\n\nCopy the binary.\n\n**Configure**\n\nSet the token in the environment.\n\n**Run**\n\nStart the service.", titles: ["Install", "Configure", "Run"]),
        .init(name: "mixed-10", text: "TL;DR:\n\nSafe to merge.\n\n**Details**\n\nThe diff touches one file.", titles: ["Details"]),
        .init(name: "long-single-1", text: "**Summary**\n\n" + InferredSectionTitlesTests.filler + "", titles: ["Summary"]),
        .init(name: "long-single-2", text: "**Findings**\n\n" + InferredSectionTitlesTests.filler + "", titles: ["Findings"]),
        .init(name: "long-single-3", text: "**Details**\n\n" + InferredSectionTitlesTests.filler + "\n\nThat is all.", titles: ["Details"]),
        .init(name: "direct-1", text: "**Cause**\nThe lock is held across the network call.\n\n**Fix**\nRelease the lock before sending.", titles: ["Cause", "Fix"]),
        .init(name: "direct-2", text: "**Context**\nThe flag is read once at launch.\n\n**Change**\nRead it on every request.\n\n**Test**\nAdded a case.", titles: ["Context", "Change", "Test"]),
        .init(name: "direct-3", text: "**Overview**\nThree parts.\n\n**Details**\n- One\n- Two", titles: ["Overview", "Details"]),
        .init(name: "pack-1", text: "**Cause**\nThe handler never closed the stream.\n**Fix**\nClose it in a defer.\n**Tests**\nAdded a leak check.", titles: ["Cause", "Fix", "Tests"]),
        .init(name: "pack-2", text: "**Problem**\nThe import is slow.\n**Cause**\nIt reads one row at a time.\n**Fix**\nBatch the reads.\n**Result**\nFour times faster.", titles: ["Problem", "Cause", "Fix", "Result"]),
        .init(name: "pack-3", text: "**Goal**\nShip the report.\n**Approach**\n- Draft it\n- Review it\n**Outcome**\nShipped on time.", titles: ["Goal", "Approach", "Outcome"]),
        .init(name: "num-1", text: "**Step 1: Install the tool**\nRun the installer.\n\n**Step 2: Configure it**\nSet the token.\n\n**Step 3: Run it**\nStart the service.", titles: ["Step 1: Install the tool", "Step 2: Configure it", "Step 3: Run it"]),
        .init(name: "num-2", text: "**Part 1: The setup**\n\nOne paragraph here.\n\n**Part 2: The result**\n\nAnother paragraph here.", titles: ["Part 1: The setup", "Part 2: The result"]),
        .init(name: "num-3", text: "**Phase 1: Plan**\nDraft the outline.\n\n**Phase 2: Build**\nWrite the code.", titles: ["Phase 1: Plan", "Phase 2: Build"]),
        .init(name: "paren-1", text: "**Findings (high confidence)**\nThe loop leaks.\n\n**Findings (low confidence)**\nThe cache may leak too.", titles: ["Findings (high confidence)", "Findings (low confidence)"]),
        .init(name: "paren-2", text: "**Cons (for the proposal)**\n\n- Costly\n\n**Pros (for the proposal)**\n\n- Simple", titles: ["Cons (for the proposal)", "Pros (for the proposal)"]),
        .init(name: "real-mixed-1", text: "**Required steps**\n\n1. One\n2. Two\n\nA simple approach is:\n\n- Write the test\n\n**Important limits**\n\n- Cost\n- Time", titles: ["Required steps", "Important limits"]),
    ]

    static let negatives: [Case] = [
        .init(name: "kv-1", text: "Status: passed\nBranch: main\nCommit: abc123\n\nEverything is in order.", titles: []),
        .init(name: "kv-2", text: "Version: 1.4.2\nBuild: 88\nPlatform: macOS", titles: []),
        .init(name: "kv-3", text: "Owner: platform team\nPriority: high\n\nThe ticket is assigned.", titles: []),
        .init(name: "note-1", text: "Note:\n\nThe cache is stale.", titles: []),
        .init(name: "note-2", text: "Note: the cache is stale.", titles: []),
        .init(name: "next-1", text: "Done. Next:\n\nRun the tests.", titles: []),
        .init(name: "next-2", text: "Next:\n\nI will update the roadmap.", titles: []),
        .init(name: "list-colon-1", text: "I did the following:\n\n- Setup:\n  - Install the tool\n  - Configure it\n- Teardown:\n  - Remove the files", titles: []),
        .init(name: "list-colon-2", text: "Plan overview.\n\n1. Backend:\n   - Add the endpoint\n2. Frontend:\n   - Add the form", titles: []),
        .init(name: "question-1", text: "Which of these do you want:\n\n- Fast\n- Safe", titles: []),
        .init(name: "question-2", text: "Should I continue with the rollout:\n\n- Yes\n- No", titles: []),
        .init(name: "question-3", text: "Can you tell me what you see on the screen:\n\n- Nothing\n- An error", titles: []),
        .init(name: "question-4", text: "What do you want me to do next:\n\n1. Test\n2. Ship", titles: []),
        .init(name: "intent-1", text: "Here is what changed:\n\n- The header\n- The footer", titles: []),
        .init(name: "intent-2", text: "Here are the files:\n\n- a.go\n- b.go", titles: []),
        .init(name: "intent-3", text: "I changed three things:\n\n- One\n- Two\n- Three", titles: []),
        .init(name: "intent-4", text: "Let's look at the options:\n\n- A\n- B", titles: []),
        .init(name: "intent-5", text: "These are the remaining items:\n\n- Docs\n- Roadmap", titles: []),
        .init(name: "short-1", text: "Done.", titles: []),
        .init(name: "short-2", text: "Yes, that works.\n\nSummary:\n\nOne file changed.", titles: []),
        .init(name: "short-3", text: "Result:\n\nGreen.", titles: []),
        .init(name: "short-4", text: "Ready when you are.\n\n**Done**\n\nAll set.", titles: []),
        .init(name: "lowercase-1", text: "summary:\n\nOne file changed.\n\nresult:\n\nGreen.", titles: []),
        .init(name: "sentence-1", text: "The build finished without errors.\n\nIt took about a minute, as expected.", titles: []),
        .init(name: "sentence-2", text: "I looked at the logs, and the failure is intermittent:\n\n- Three timeouts\n- One restart", titles: []),
        .init(name: "sentence-3", text: "This is the only change you need to make before shipping:\n\nBump the version.", titles: []),
        .init(name: "code-1", text: "Run this:\n\n```\nSummary:\n\nthis is inside a fence\n\nResult:\n\nstill inside\n```\n\nThen restart.", titles: []),
        .init(name: "code-2", text: "Output:\n```\nStatus:\n\nTitle:\n\nbody\n```", titles: []),
        .init(name: "code-3", text: "The config looks like this.\n\n```yaml\nservers:\n\nlimits:\n\n  max: 3\n```\n\nThat is all.", titles: []),
        .init(name: "url-1", text: "See https://example.com/docs:\n\nIt explains the flag.", titles: []),
        .init(name: "url-2", text: "Links:\n\n- https://example.com/a\n- https://example.com/b", titles: []),
        .init(name: "ends-1", text: "I finished the work.\n\nSummary:", titles: []),
        .init(name: "ends-2", text: "I finished the work.\n\n**Summary**", titles: []),
        .init(name: "inline-code-1", text: "The key is `Summary`:\n\nIt is read once.\n\nThe other is `Result`:\n\nIt is cached.", titles: []),
        .init(name: "punct-1", text: "Done, tested, and shipped.\n\nHowever: the flag stays.\n\nBut, wait; one more thing:\n\nThe docs.", titles: []),
        .init(name: "punct-2", text: "Summary of the work.\n\nWhat changed; what did not:\n\n- A\n- B\n\nDetails, in order:\n\n- C", titles: []),
        .init(name: "long-title-1", text: "The very long section heading that rambles on well past the sixty character limit:\n\nBody text.\n\nAnother section heading that is also much too long to be a title:\n\nMore body.", titles: []),
        .init(name: "bold-sentence-1", text: "**This is a whole bold sentence that states a fact.**\n\nThen some prose.\n\n**Another bold sentence ends here!**\n\nMore prose.", titles: []),
        .init(name: "bold-inline-1", text: "The **summary** is short.\n\nThe **result** is green.", titles: []),
        .init(name: "indent-1", text: "Steps:\n\n- Install\n  Summary:\n  Result:\n- Run", titles: []),
        .init(name: "quote-1", text: "> Summary:\n\n> Result:\n\nQuoted text above.", titles: []),
        .init(name: "table-1", text: "| Field | Value |\n|---|---|\n| Status: | ok |\n\nThat is the table.", titles: []),
        .init(name: "single-label-1", text: "Reminder:\n\nThe release is on Friday.", titles: []),
        .init(name: "single-label-2", text: "Heads up:\n\nThe API key rotates tonight.", titles: []),
        .init(name: "single-label-3", text: "Warning:\n\nThis deletes the cache.", titles: []),
        .init(name: "single-label-4", text: "**Important**\n\nThe build number changed.", titles: []),
        .init(name: "pronoun-1", text: "What I did:\n\nNothing yet.\n\nWhat you can do:\n\nWait.", titles: []),
        .init(name: "pronoun-2", text: "My view:\n\nIt is fine.\n\nYour call:\n\nShip or hold.", titles: []),
        .init(name: "number-1", text: "1. Summary\n\nFirst point.\n\n2. Result\n\nSecond point.", titles: []),
        .init(name: "direct-neg-1", text: "Note:\nThe cache is stale.", titles: []),
        .init(name: "direct-neg-2", text: "Quick answer.\n\nReminder:\nThe release is on Friday.", titles: []),
        .init(name: "direct-neg-3", text: "Status: green\nOwner: platform\nNote:\nNothing else to report.", titles: []),
        .init(name: "pack-neg-1", text: "Note:\nThe cache is cold.\nWarning:\nThis wipes the cache.", titles: []),
        .init(name: "pack-neg-2", text: "Cause:\nA race.\n**Fix**\nA lock.\nTests:\nThree cases.", titles: []),
        .init(name: "num-neg-1", text: "Step 1: Install the tool\nRun it.", titles: []),
        .init(name: "num-neg-2", text: "I did Step 1: the install. Then Step 2: the config.\n\nStep 3: not yet, waiting on review.", titles: []),
        .init(name: "fence-tilde-1", text: "Example output:\n```\n~~~\nSummary:\n\nlooks like a title\n\nResult:\n\nso does this\n~~~\n```\n\nThat is the end.", titles: []),
        .init(name: "long-note-1", text: "Note:\n\n" + InferredSectionTitlesTests.filler + "", titles: []),
        .init(name: "long-note-2", text: "**Important**\n\n" + InferredSectionTitlesTests.filler + "", titles: []),
        .init(name: "real-lead-is", text: "A simple approach is:\n\n- Write the test\n- Fix it\n\nThe two risks are:\n\n- Time\n- Cost", titles: []),
        .init(name: "real-lead-modal", text: "Our next steps should be:\n\n- Draft it\n- Review it\n\nThe options become:\n\n- A\n- B", titles: []),
        .init(name: "real-lead-imperative", text: "Take each module in turn and check its imports:\n\n- Loader\n\nRun the focused tests against every module:\n\n- Writer", titles: []),
        .init(name: "real-lead-long", text: "Existing controls that already cover this path in the suite:\n\n- Loader\n\nRemaining gaps in the reviewed path today:\n\n- Writer", titles: []),
        .init(name: "plain-prep", text: "For experiments:\n\n- Alpha\n- Beta\n\nFor additional practice material:\n\n- Gamma", titles: []),
        .init(name: "plain-subject-verb", text: "The notes confirm:\n\n- Alpha\n\nA few points matter:\n\n- Beta", titles: []),
        .init(name: "plain-curly", text: "I’d keep our setup centered on:\n\n- Alpha\n\nHere’s what I’d change:\n\n- Beta", titles: []),
        .init(name: "plain-form-removed", text: "Summary:\n\nOne file changed.\n\nResult:\n\nGreen.\n\nRisks:\n\nNone.", titles: []),
        .init(name: "plain-numbered-removed", text: "Step 1: Install the tool\n\nRun it.\n\nStep 2: Configure it\n\nSet it.", titles: []),
    ]

    static let corpus: [Case] = positives + negatives

    // MARK: scoring (per line)

    private func score(_ detect: (String) -> [String]) -> (precision: Double, recall: Double, misses: [String]) {
        var tp = 0, fp = 0, fn = 0
        var misses: [String] = []
        for c in Self.corpus {
            let got = Set(detect(c.text)), want = Set(c.titles)
            for g in got { if want.contains(g) { tp += 1 } else { fp += 1; misses.append("FP \(c.name): \(g)") } }
            for w in want where !got.contains(w) { fn += 1; misses.append("FN \(c.name): \(w)") }
        }
        let p = tp + fp == 0 ? 1.0 : Double(tp) / Double(tp + fp)
        let r = tp + fn == 0 ? 1.0 : Double(tp) / Double(tp + fn)
        return (p, r, misses)
    }

    private func real(_ text: String) -> [String] {
        InferredSectionTitles.titleLines(text, role: "assistant").map { $0.1 }
    }

    func testCorpusSizeAndBalance() {
        XCTAssertGreaterThanOrEqual(Self.corpus.count, 80)
        XCTAssertGreaterThanOrEqual(Self.positives.count, 40)
        XCTAssertGreaterThanOrEqual(Self.negatives.count, 40)
        XCTAssertEqual(Set(Self.corpus.map(\.name)).count, Self.corpus.count)
    }

    func testPrecisionAndRecallFloors() {
        let s = score(real)
        print("INFERRED-TITLES corpus=\(Self.corpus.count) precision=\(s.precision) recall=\(s.recall) misses=\(s.misses)")
        XCTAssertGreaterThanOrEqual(s.precision, 0.95, "precision; \(s.misses)")
        XCTAssertGreaterThanOrEqual(s.recall, 0.85, "recall; \(s.misses)")
    }

    /// The instrument can fail: any line ending in a colon must miss the floor.
    func testNaiveAnyColonLineDetectorFailsTheFloor() {
        let naive = score { text in
            text.components(separatedBy: "\n").compactMap { line in
                let t = line.trimmingCharacters(in: .whitespaces)
                return t.hasSuffix(":") ? String(t.dropLast()) : nil
            }
        }
        print("NAIVE-TITLES precision=\(naive.precision) recall=\(naive.recall)")
        XCTAssertLessThan(naive.precision, 0.95)
    }

    func testDirectProseTitlesNeedTwoCandidates() {
        for c in Self.corpus where c.name.hasPrefix("direct") || c.name.hasPrefix("plain-") || c.name.hasPrefix("real-") || c.name.hasPrefix("pack") || c.name.hasPrefix("num") || c.name.hasPrefix("paren") || c.name.hasPrefix("fence") || c.name.hasPrefix("long-note") {
            XCTAssertEqual(real(c.text), c.titles, c.name)
        }
    }

    func testRewriteProducesHeadingsAndLeavesOtherRolesAlone() {
        let t = "**Summary**\n\nOne file.\n\n**Result**\n\nGreen."
        XCTAssertEqual(InferredSectionTitles.rewrite(t, role: "assistant"), "## Summary\n\nOne file.\n\n## Result\n\nGreen.")
        XCTAssertEqual(InferredSectionTitles.rewrite(t, role: "user"), t)
        let md = "## Already\n\nbody\n\n## Also\n\nbody"
        XCTAssertEqual(InferredSectionTitles.rewrite(md, role: "assistant"), md)
    }

    func testRewrittenTitlesParseAsHeadings() {
        let t = InferredSectionTitles.rewrite("**Summary**\n\nOne file.\n\n**Result**\n\nGreen.", role: "assistant")
        let heads = MarkdownText.parseBlocksUncapped(from: t).compactMap { b -> String? in
            if case .heading(_, let s) = b { return s }; return nil }
        XCTAssertEqual(heads, ["Summary", "Result"])
    }
}
