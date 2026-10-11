import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class DiffPaneFindTests: ProjectPaneFindFixture {
    private func hunk(_ path: String, body: String = "+visible") -> CommandemDiff.Hunk {
        .init(filePath: path, fileHeader: "diff --git a/\(path) b/\(path)\n--- a/\(path)\n+++ b/\(path)",
              header: "@@ -1 +1 @@", body: body)
    }
    private func section(_ path: String, body: String = "visible") -> String {
        hunk(path, body: "-old\n+" + body).patch
    }

    func testPathFilteringIntersectsLensWithoutSearchingContents() {
        let original = section("Sources/Alpha.swift", body: "hidden-token") + section("Tests/AlphaTests.swift")
        let files = [CommandemDiff.DiffFile(id: "u:alpha", path: "Sources/Alpha.swift", staged: false, status: "M"),
                     CommandemDiff.DiffFile(id: "s:test", path: "Tests/AlphaTests.swift", staged: true, status: "M")]
        let filtered = DiffPaneFind.project(display: original, untracked: ["Alpha draft.txt", "beta.txt"],
            files: files, query: "ALPHA", lens: ["Sources/Alpha.swift"])
        XCTAssertTrue(filtered.diff.contains("Sources/Alpha.swift"))
        XCTAssertFalse(filtered.diff.contains("Tests/AlphaTests.swift"))
        XCTAssertEqual(filtered.files.map(\.id), ["u:alpha"])
        XCTAssertTrue(filtered.untracked.isEmpty, "a query never escapes the active intent lens")
        let hidden = DiffPaneFind.project(display: original, untracked: [], files: files,
            query: "hidden-token", lens: [])
        XCTAssertFalse(hidden.hasContent, "file Find searches path identities, not diff bodies")
        let restored = DiffPaneFind.project(display: original, untracked: ["beta.txt"], files: files,
            query: "", lens: [])
        XCTAssertEqual(restored.diff, original)
        XCTAssertEqual(restored.files, files)
        XCTAssertEqual(restored.untracked, ["beta.txt"])
        XCTAssertFalse(restored.filtering)
    }

    func testNoMatchDoesNotClaimCleanAndUntrackedNamesAreFindable() {
        let source = section("changed.swift")
        let missing = DiffPaneFind.project(display: source, untracked: ["New café.txt"], files: [], query: "absent", lens: [])
        XCTAssertTrue(missing.filtering)
        XCTAssertFalse(missing.hasContent)
        XCTAssertFalse(source.isEmpty, "no match is distinct from an unchanged worktree")
        let found = DiffPaneFind.project(display: source, untracked: ["New café.txt", "other"], files: [], query: "CAFÉ", lens: [])
        XCTAssertEqual(found.diff, "")
        XCTAssertEqual(found.untracked, ["New café.txt"])
    }

    func testMatchedBinaryRenameOnlyAndModeOnlyMetadataRendersWithoutActions() {
        let cases = [
            ("binary.dat", "diff --git a/binary.dat b/binary.dat\nindex 1111111..2222222 100644\nBinary files a/binary.dat and b/binary.dat differ"),
            ("renamed.txt", "diff --git a/original.txt b/renamed.txt\nsimilarity index 100%\nrename from original.txt\nrename to renamed.txt"),
            ("script.sh", "diff --git a/script.sh b/script.sh\nold mode 100644\nnew mode 100755")
        ]
        let parser = CommandemDiff()
        for (path, source) in cases {
            XCTAssertTrue(parser.parseHunks(from: source).isEmpty, "control delivered a real no-@@ shape")
            let metadata = DiffPaneFind.nonHunkMetadata(display: source, query: path.uppercased(), lens: [path])
            XCTAssertTrue(metadata.contains(path))
            let selection = DiffPaneFind.select(display: [], raw: [], query: path, lens: [])
            let doc = DiffPaneFind.document(selection: selection, staged: false, untracked: [], metadata: metadata)
            XCTAssertFalse(doc.text.string.isEmpty)
            XCTAssertTrue(doc.text.string.contains(path))
            XCTAssertTrue(doc.text.string.contains("Changes without text hunks"))
            XCTAssertFalse(doc.text.string.contains("[Stage hunk]"))
            XCTAssertFalse(doc.text.string.contains("[Discard]"))
            XCTAssertEqual(DiffPaneFind.nonHunkMetadata(display: source, query: "absent", lens: []), "")
            XCTAssertEqual(DiffPaneFind.nonHunkMetadata(display: source, query: "", lens: ["excluded.txt"]), "")
            XCTAssertEqual(DiffPaneFind.nonHunkMetadata(display: source, query: "", lens: []), source)
        }
    }

    func testMixedMetadataKeepsDisplayOnlySourceAndHonestSharedBudget() {
        let rendered = hunk("text.txt", body: "+masked-value")
        let raw = hunk("text.txt", body: "+private-raw-value")
        let selection = DiffPaneFind.select(display: [rendered], raw: [raw], query: "", lens: [])
        let metadata = "diff --git a/binary.dat b/binary.dat\nBinary files a/binary.dat and b/binary.dat differ"
        let document = DiffPaneFind.document(selection: selection, staged: false, untracked: [], metadata: metadata)
        XCTAssertTrue(document.text.string.contains("masked-value"))
        XCTAssertTrue(document.text.string.contains("Binary files"))
        XCTAssertFalse(document.text.string.contains("private-raw-value"))
        let exhausted = DiffPaneFind.document(selection: selection, staged: false, untracked: [], metadata: metadata, lineBudget: 1)
        XCTAssertTrue(exhausted.truncated)
        XCTAssertTrue(exhausted.text.string.contains("Non-text changes omitted"))
        XCTAssertTrue(selection.patch(at: 0)?.body.contains("private-raw-value") == true)
    }

    func testBothModeFilterRetainsSelectedSectionModeEvidence() {
        let source = "==== STAGED ====\n" + section("staged.txt") + "\n==== UNSTAGED ====\n" + section("worktree.txt")
        let selected = DiffPaneFind.project(display: source, untracked: [], files: [], query: "worktree", lens: [])
        XCTAssertTrue(selected.diff.hasPrefix("==== UNSTAGED ====\n"))
        XCTAssertFalse(selected.diff.contains("==== STAGED ===="))
        XCTAssertFalse(selected.diff.contains("staged.txt"))
        XCTAssertTrue(selected.diff.contains("worktree.txt"))
    }

    func testModeOnlyChangeInvalidatesSameBytePresentationAndCapturedDirection() {
        let source = section("same.txt")
        let worktree = DiffPaneFind.PresentationIdentity(mode: .worktree, loadedMode: .worktree,
            loading: false, display: source, raw: source, query: "", lens: [], untracked: [])
        let staged = DiffPaneFind.PresentationIdentity(mode: .staged, loadedMode: .staged,
            loading: false, display: source, raw: source, query: "", lens: [], untracked: [])
        XCTAssertNotEqual(worktree, staged, "identical patch bytes do not erase mode provenance")
        XCTAssertEqual(worktree.reverse(current: worktree), false)
        XCTAssertEqual(staged.reverse(current: staged), true)
        XCTAssertNil(worktree.reverse(current: staged), "an old Stage link cannot dispatch Unstage")
        XCTAssertNil(staged.reverse(current: worktree))
    }

    func testPendingAndOldReadCompletionCannotAdmitNewDesiredMode() {
        let source = section("same.txt")
        let before = DiffPaneFind.PresentationIdentity(mode: .worktree, loadedMode: .worktree,
            loading: false, display: source, raw: source, query: "", lens: [], untracked: [])
        let pending = DiffPaneFind.PresentationIdentity(mode: .staged, loadedMode: .worktree,
            loading: true, display: source, raw: source, query: "", lens: [], untracked: [])
        let oldCompletion = DiffPaneFind.PresentationIdentity(mode: .staged, loadedMode: .worktree,
            loading: false, display: source, raw: source, query: "", lens: [], untracked: [])
        let loadingSameMode = DiffPaneFind.PresentationIdentity(mode: .worktree, loadedMode: .worktree,
            loading: true, display: source, raw: source, query: "", lens: [], untracked: [])
        XCTAssertNotEqual(before, pending)
        XCTAssertNil(before.reverse(current: pending))
        XCTAssertNil(pending.reverse(current: pending))
        XCTAssertNil(oldCompletion.reverse(current: oldCompletion), "returned Worktree bytes retain Worktree origin")
        XCTAssertNil(loadingSameMode.reverse(current: loadingSameMode))
        let missing = DiffPaneFind.PresentationIdentity(mode: .worktree, loadedMode: nil,
            loading: false, display: source, raw: source, query: "", lens: [], untracked: [])
        XCTAssertNil(missing.reverse(current: missing))
        let both = DiffPaneFind.PresentationIdentity(mode: .both, loadedMode: .both,
            loading: false, display: source, raw: source, query: "", lens: [], untracked: [])
        XCTAssertNil(both.reverse(current: both))
    }

    func testPresentationRejectsChangedSourceFilterAndExactPathSpelling() {
        let source = section("same.txt")
        let before = DiffPaneFind.PresentationIdentity(mode: .worktree, loadedMode: .worktree,
            loading: false, display: source, raw: source, query: "caf\u{e9}", lens: [], untracked: [])
        let query = DiffPaneFind.PresentationIdentity(mode: .worktree, loadedMode: .worktree,
            loading: false, display: source, raw: source, query: "cafe\u{301}", lens: [], untracked: [])
        let raw = DiffPaneFind.PresentationIdentity(mode: .worktree, loadedMode: .worktree,
            loading: false, display: source, raw: source + "+new", query: before.query, lens: [], untracked: [])
        let lens = DiffPaneFind.PresentationIdentity(mode: .worktree, loadedMode: .worktree,
            loading: false, display: source, raw: source, query: before.query, lens: ["same.txt"], untracked: [])
        XCTAssertNotEqual(before, query)
        XCTAssertNil(before.reverse(current: query))
        XCTAssertNil(before.reverse(current: raw))
        XCTAssertNil(before.reverse(current: lens))
    }

    func testSelectedSecondHunkUsesItsOriginalRawPatchAndPendingValue() throws {
        let raw = [hunk("first.txt", body: "+raw-first"), hunk("second.txt", body: "+raw-second")]
        let display = [hunk("first.txt", body: "+masked-first"), hunk("second.txt", body: "+masked-second")]
        let second = DiffPaneFind.select(display: display, raw: raw, query: "SECOND", lens: [])
        XCTAssertEqual(second.display.map(\.filePath), ["second.txt"])
        let pendingDiscard = try XCTUnwrap(second.patch(at: 0))
        XCTAssertEqual(pendingDiscard.patch, raw[1].patch)
        XCTAssertNotEqual(pendingDiscard.patch, raw[0].patch)
        let afterQueryChange = DiffPaneFind.select(display: display, raw: raw, query: "first", lens: [])
        XCTAssertEqual(afterQueryChange.patch(at: 0)?.patch, raw[0].patch)
        XCTAssertEqual(pendingDiscard.patch, raw[1].patch, "pending discard is a value, never a reused display index")
        XCTAssertFalse(second.display[0].body.contains("raw-second"))
    }

    func testHeaderMismatchMissingRawAndReorderedRawRefuseHunkActions() {
        let display = [hunk("a.txt"), hunk("b.txt")]
        let reordered = DiffPaneFind.select(display: display, raw: Array(display.reversed()), query: "a", lens: [])
        XCTAssertFalse(reordered.aligned)
        XCTAssertNil(reordered.patch(at: 0))
        let missing = DiffPaneFind.select(display: display, raw: [display[0]], query: "b", lens: [])
        XCTAssertNil(missing.patch(at: 0))
        let changedHeader = CommandemDiff.Hunk(filePath: "a.txt", fileHeader: "different header",
            header: display[0].header, body: display[0].body)
        let mismatch = DiffPaneFind.select(display: [display[0]], raw: [changedHeader], query: "", lens: [])
        XCTAssertNil(mismatch.patch(at: 0))
    }

    func testCanonicallyEquivalentButDistinctNamesCannotBorrowRawIdentity() {
        let composed = hunk("caf\u{e9}.txt"), decomposed = hunk("cafe\u{301}.txt")
        XCTAssertEqual(composed.filePath, decomposed.filePath, "Swift equality alone normalizes this distinction")
        XCTAssertNotEqual(Array(composed.filePath.utf8), Array(decomposed.filePath.utf8))
        XCTAssertNil(DiffPaneFind.select(display: [composed], raw: [decomposed], query: "", lens: []).patch(at: 0))
        let memo = DiffPaneFind.Memo()
        let first = CommandemDiff.DiffFile(id: "u:" + composed.filePath, path: composed.filePath, staged: false, status: "M")
        let next = CommandemDiff.DiffFile(id: "u:" + decomposed.filePath, path: decomposed.filePath, staged: false, status: "M")
        _ = memo.project(display: "", untracked: [], files: [first], query: "", lens: [])
        let actual = memo.project(display: "", untracked: [], files: [next], query: "", lens: [])
        XCTAssertEqual(actual.files.map { Array($0.path.utf8) }, [Array(next.path.utf8)])
    }

    func testBoundedDocumentLinksSelectOriginalPatchAndNeverDisplayRawBody() throws {
        let raw = [hunk("first.txt", body: "+private-first"), hunk("second.txt", body: "+private-second")]
        let display = [hunk("first.txt", body: "+masked-first"), hunk("second.txt", body: "+masked-second")]
        let selection = DiffPaneFind.select(display: display, raw: raw, query: "second", lens: [])
        let doc = DiffPaneFind.document(selection: selection, staged: false, untracked: ["second-untracked.txt"])
        XCTAssertTrue(doc.text.string.contains("masked-second"))
        XCTAssertTrue(doc.text.string.contains("second-untracked.txt"))
        XCTAssertFalse(doc.text.string.contains("private-"))
        var hits: [(action: String, index: Int)] = []
        doc.text.enumerateAttribute(.link, in: NSRange(location: 0, length: doc.text.length)) { value, _, _ in
            if let url = value as? URL, let hit = DiffDoc.parseLink(url) { hits.append(hit) }
        }
        XCTAssertEqual(hits.map(\.action), ["stage", "discard"])
        for hit in hits { XCTAssertEqual(selection.patch(at: hit.index)?.patch, raw[1].patch) }
        let refused = DiffPaneFind.select(display: display, raw: Array(raw.reversed()), query: "second", lens: [])
        let noActions = DiffPaneFind.document(selection: refused, staged: false, untracked: [])
        XCTAssertFalse(noActions.text.string.contains("[Stage hunk]"))
        XCTAssertTrue(noActions.text.string.contains("Hunk actions unavailable:"))
    }

    func testGlobalHunkLineAndUtf16BudgetsBoundRenderedDocumentOnly() {
        let many = hunk("large.txt", body: (0..<2000).map { "+payload-\($0)" }.joined(separator: "\n"))
        let selection = DiffPaneFind.select(display: [many, hunk("later.txt")], raw: [many, hunk("later.txt")], query: "", lens: [])
        let lineBound = DiffPaneFind.document(selection: selection, staged: false, untracked: [], lineBudget: 5, textCap: 10_000)
        XCTAssertTrue(lineBound.truncated)
        XCTAssertEqual(lineBound.shownHunks, 1)
        XCTAssertEqual(lineBound.text.string.components(separatedBy: "\n").filter { $0.hasPrefix("+payload-") }.count, 4)
        XCTAssertTrue(selection.patch(at: 0)?.patch.contains("+payload-1999") == true)
        let hunkBound = DiffPaneFind.document(selection: selection, staged: false, untracked: [], hunkCap: 1)
        XCTAssertEqual(hunkBound.shownHunks, 1)
        XCTAssertTrue(hunkBound.truncated)
        let empty = DiffPaneFind.HunkSelection(display: [], raw: [], aligned: true)
        let byteBound = DiffPaneFind.document(selection: empty, staged: false,
            untracked: [String(repeating: "🙂", count: 1000)], textCap: 17)
        XCTAssertTrue(byteBound.truncated)
        XCTAssertLessThanOrEqual(byteBound.text.length, 17)
        XCTAssertLessThanOrEqual(byteBound.text.string.utf8.count, 51)
        XCTAssertFalse(byteBound.text.string.contains("\u{FFFD}"))
    }

    func testPorcelainSubmoduleFlagsAdmitOnlyDeclaredPositions() {
        let hashes = String(repeating: "0", count: 40)
        func record(_ sub: String) -> String {
            "1 .M \(sub) 100644 100644 100644 \(hashes) \(hashes) fixture.txt\0"
        }
        for sub in ["N...", "S...", "SC..", "S.M.", "S..U", "SCM.", "SC.U", "S.MU", "SCMU"] {
            XCTAssertEqual(DiffPaneFind.statusFiles(record(sub))?.map(\.path), ["fixture.txt"], "declared submodule flag positions must remain admitted")
        }
        for sub in ["NCMU", "SXYZ", "S.C.", "S.MC"] {
            XCTAssertNil(DiffPaneFind.statusFiles(record(sub)), "unsupported submodule flags cannot become accepted read evidence")
        }
    }

    func testNulPorcelainRenameConsumesSourceAndPreservesLiteralNames() {
        let hashes = String(repeating: "0", count: 40)
        let output = "2 R. N... 100644 100644 100644 \(hashes) \(hashes) R100 café new.txt\0old name.txt\0"
            + "1 .M N... 100644 100644 100644 \(hashes) \(hashes) arrow -> literal\0? line\nbreak.txt\0"
        let files = try! XCTUnwrap(DiffPaneFind.statusFiles(output))
        XCTAssertEqual(files.map(\.path), ["café new.txt", "arrow -> literal", "line\nbreak.txt"])
        XCTAssertEqual(files.map(\.id), ["s:café new.txt", "u:arrow -> literal", "u:line\nbreak.txt"])
        XCTAssertEqual(files.map(\.staged), [true, false, false])
        XCTAssertNil(DiffPaneFind.statusFiles("2 R. N... 100644 100644 100644 \(hashes) \(hashes) R100 destination\0"), "missing rename source refuses the observation")
        XCTAssertNil(DiffPaneFind.statusFiles("1 .M missing-terminator"))
        XCTAssertNil(DiffPaneFind.statusFiles("malformed\0"))
        XCTAssertEqual(DiffPaneFind.statusFiles(""), [])
        XCTAssertNil(DiffPaneFind.statusFiles("2 R. N... 100644 100644 100644 \(hashes) \(hashes) R999 destination\0source\0"))
        XCTAssertNil(DiffPaneFind.statusFiles("1 .M N... invalid 100644 100644 \(hashes) \(hashes) name\0"))
        XCTAssertNil(DiffPaneFind.statusFiles("? repaired\u{FFFD}name\0"))
    }

    func testActualModelStatusReadPreservesFirstUnstagedNameAndNulRename() async throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("diff-status-read-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }
        func git(_ args: [String]) async throws {
            let result = await CommandemExec.captureRaw(binary: "/usr/bin/git", args: args, cwd: root.path)
            XCTAssertTrue(result.ok, "isolated index preparation command failed")
            guard result.ok else { throw CocoaError(.fileWriteUnknown) }
        }
        try await git(["init", "-q"])
        try await git(["config", "status.renames", "true"])
        try await git(["config", "core.quotePath", "true"])
        try Data("old\n".utf8).write(to: root.appendingPathComponent("a-first.txt"))
        try Data("rename-content\n".utf8).write(to: root.appendingPathComponent("z-old.txt"))
        try await git(["add", "--", "a-first.txt", "z-old.txt"])
        // The synthetic fixture is local only. Commit-tree avoids invoking
        // any installed agent/product hook while preparing its initial HEAD.
        let tree = await CommandemExec.captureRaw(binary: "/usr/bin/git", args: ["write-tree"], cwd: root.path)
        XCTAssertTrue(tree.ok)
        let commit = await CommandemExec.captureRaw(binary: "/usr/bin/git",
            args: ["-c", "user.name=Fixture", "-c", "user.email=fixture@users.noreply.github.com",
                   "commit-tree", tree.output, "-m", "isolated find fixture"], cwd: root.path)
        XCTAssertTrue(commit.ok)
        try await git(["update-ref", "HEAD", commit.output])
        try FileManager.default.moveItem(at: root.appendingPathComponent("z-old.txt"),
            to: root.appendingPathComponent("z-café new.txt"))
        try await git(["add", "-A"])
        try Data("new\n".utf8).write(to: root.appendingPathComponent("a-first.txt"))
        let untracked = ["  lead trailing.txt ", "line\nbreak.txt", "arrow -> literal"]
        for path in untracked { try Data("untracked".utf8).write(to: root.appendingPathComponent(path)) }

        let v1 = await CommandemExec.captureRaw(binary: "/usr/bin/git",
            args: ["status", "--porcelain", "--untracked-files=normal"], cwd: root.path)
        XCTAssertTrue(v1.ok)
        XCTAssertTrue(v1.output.hasPrefix("M a-first.txt"), "actual generic capture delivered the v1 leading-column trim")
        let v2 = await CommandemExec.captureRaw(binary: "/usr/bin/git",
            args: ["status", "--porcelain=v2", "--untracked-files=normal", "-z"], cwd: root.path)
        XCTAssertTrue(v2.ok)
        XCTAssertTrue(v2.output.hasPrefix("1 .M "), "actual v2 record protects both status columns")
        XCTAssertTrue(v2.output.contains("z-café new.txt\0z-old.txt\0"), "actual rename destination/source order delivered")

        let model = CommandemDiff()
        await model.loadFileList(workingDir: root.path)
        XCTAssertNil(model.lastError)
        let first = try XCTUnwrap(model.changedFiles.first { $0.path == "a-first.txt" })
        XCTAssertFalse(first.staged)
        XCTAssertEqual(first.status, "M")
        let renamed = try XCTUnwrap(model.changedFiles.first { $0.path == "z-café new.txt" })
        XCTAssertTrue(renamed.staged)
        XCTAssertEqual(renamed.status, "R")
        XCTAssertFalse(model.changedFiles.contains { $0.path == "z-old.txt" })
        XCTAssertEqual(Set(model.changedFiles.filter { $0.status == "?" }.map(\.path)), Set(untracked))
        await model.refresh(workingDir: root.path)
        XCTAssertNil(model.lastError)
        XCTAssertEqual(Set(model.untracked), Set(untracked))
    }

    func testMemoInvalidatesSameLengthSourceAndExactQuery() {
        let memo = DiffPaneFind.Memo()
        XCTAssertTrue(memo.project(display: section("alpha.txt"), untracked: [], files: [], query: "alpha", lens: []).hasContent)
        XCTAssertFalse(memo.project(display: section("bravo.txt"), untracked: [], files: [], query: "alpha", lens: []).hasContent)
        XCTAssertTrue(memo.project(display: section("bravo.txt"), untracked: [], files: [], query: "bravo", lens: []).hasContent)
    }

    func testQuotedOctalsPreserveUtf8AndRejectMalformedNames() {
        XCTAssertEqual(GitDiffPath.decode(#""caf\303\251\t\"notes\".txt""#), "café\t\"notes\".txt")
        XCTAssertNil(GitDiffPath.decode(#""bad\777""#))
        XCTAssertNil(GitDiffPath.decode(#""bad\x""#))
        XCTAssertNil(GitDiffPath.decode(#""bad\303""#))
        XCTAssertEqual(GitDiffPath.decode("literal -> name"), "literal -> name")
    }

    func testAddedHeaderLookingContentCannotRetargetTheSection() {
        let source = section("actual.txt", body: "++ b/pretend.txt\nrename to pretend.txt")
        XCTAssertEqual(DiffLens.sections(source).map(\.path), ["actual.txt"])
        XCTAssertEqual(CommandemDiff().parseHunks(from: source).map(\.filePath), ["actual.txt"])
    }

    func testLiteralSeparatorUsesMetadataAndAmbiguousHeaderRemainsUnknown() {
        let same = "diff --git a/dir b/name.txt b/dir b/name.txt"
        XCTAssertEqual(GitDiffPath.headerPath(same), "dir b/name.txt")
        let uncertain = "diff --git a/old b/name.txt b/new b/name.txt\nBinary files differ"
        XCTAssertNil(GitDiffPath.headerPath(uncertain.components(separatedBy: "\n")[0]))
        let sections = DiffLens.sections(uncertain)
        XCTAssertEqual(sections.count, 1, "unknown sections remain in the denominator")
        XCTAssertEqual(sections.first?.path, "")
        let filtered = DiffPaneFind.project(display: uncertain, untracked: [], files: [], query: "name", lens: [])
        XCTAssertFalse(filtered.hasContent)
        XCTAssertEqual(filtered.unknownSections, 1)
        let source = "diff --git a/old b/name.txt b/new b/name.txt\n--- a/old b/name.txt\n+++ b/new b/name.txt\n@@ -1 +1 @@\n-old\n+new"
        XCTAssertEqual(DiffLens.sections(source).map(\.path), ["new b/name.txt"])
        XCTAssertEqual(CommandemDiff().parseHunks(from: source).first?.filePath, "new b/name.txt")
    }

    func testActualReadOnlyGitQuotedUnicodeHeadersKeepPatchBytes() throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("diff-read-path-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }
        let names = ["café notes.txt", "dir b/name.txt"]
        for (directory, value) in [("old", "old\n"), ("new", "new\n")] {
            let dir = root.appendingPathComponent(directory)
            try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            for name in names {
                let file = dir.appendingPathComponent(name)
                try FileManager.default.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true)
                try Data(value.utf8).write(to: file)
            }
        }
        for name in names {
            let process = Process(), pipe = Pipe()
            process.executableURL = URL(fileURLWithPath: "/usr/bin/git")
            process.arguments = ["-c", "core.quotePath=true", "diff", "--no-index", "--no-color", "old/" + name, "new/" + name]
            process.currentDirectoryURL = root; process.standardOutput = pipe; process.standardError = FileHandle.nullDevice
            try process.run()
            let data = pipe.fileHandleForReading.readDataToEndOfFile(); process.waitUntilExit()
            XCTAssertEqual(process.terminationStatus, 1, "git's expected non-identical result, not command failure")
            let source = try XCTUnwrap(String(data: data, encoding: .utf8))
            let unicodeOctals = [#"caf\303\251 notes.txt"#, #"cafe\314\201 notes.txt"#]
            if name.contains("café") {
                XCTAssertTrue(unicodeOctals.contains(where: source.contains),
                              "actual Git delivers quoted NFC or NFD UTF-8 from the isolated native writer")
            }
            else { XCTAssertTrue(source.contains("a/old/dir b/name.txt b/new/dir b/name.txt"), "actual transport delivered unquoted embedded separator") }
            let hunks = CommandemDiff().parseHunks(from: source)
            let hunk = try XCTUnwrap(hunks.first)
            XCTAssertEqual(hunk.filePath, "new/" + name)
            XCTAssertEqual(DiffLens.sections(source).map(\.path), ["new/" + name])
            XCTAssertEqual(hunk.fileHeader.components(separatedBy: "\n").first, source.components(separatedBy: "\n").first)
            if name.contains("café") {
                let encodedName = try XCTUnwrap(unicodeOctals.first(where: source.contains))
                XCTAssertTrue(hunk.patch.contains("\"b/new/" + encodedName + "\""),
                              "patch headers retain Git's actual encoded bytes")
            }
        }
    }

    func testUnfilteredUnknownBinaryMetadataRemainsVisibleAndFilteredOut() {
        let source = "diff --git a/old b/name.txt b/new b/name.txt\nBinary files differ"
        let projection = DiffPaneFind.project(display: source, untracked: [], files: [], query: "", lens: [])
        XCTAssertEqual(projection.diff, source, "unknown sections remain in the unfiltered source")
        XCTAssertEqual(projection.unknownSections, 1)
        XCTAssertTrue(projection.hasContent)
        let metadata = DiffPaneFind.nonHunkMetadata(display: source, query: "", lens: [])
        XCTAssertEqual(metadata, source, "the document must not silently omit an unfiltered unknown section")
        let document = DiffPaneFind.document(
            selection: DiffPaneFind.select(display: [], raw: [], query: "", lens: []),
            staged: false, untracked: [], metadata: metadata)
        XCTAssertTrue(document.text.string.contains("diff --git a/old b/name.txt b/new b/name.txt"))
        XCTAssertTrue(document.text.string.contains("Binary files differ"))
        XCTAssertTrue(document.text.string.contains(
            "Some loaded diff paths could not be verified. Their unfiltered content is shown without hunk actions."))
        var hasLink = false
        document.text.enumerateAttribute(.link, in: NSRange(location: 0, length: document.text.length)) { value, _, _ in
            if value != nil { hasLink = true }
        }
        XCTAssertFalse(hasLink, "unknown metadata cannot acquire an action link")
        for (query, lens) in [("name", [String]()), ("", ["new b/name.txt"])] {
            let filtered = DiffPaneFind.project(display: source, untracked: [], files: [], query: query, lens: lens)
            XCTAssertTrue(filtered.filtering)
            XCTAssertEqual(filtered.unknownSections, 1)
            XCTAssertFalse(filtered.hasContent, "unknown paths remain excluded from active matching")
            XCTAssertEqual(DiffPaneFind.nonHunkMetadata(display: source, query: query, lens: lens), "")
        }
        XCTAssertEqual(DiffPaneFind.nonHunkMetadata(display: source, query: "", lens: []), source,
                       "clearing restores the supplied redacted section")
    }

    func testUnfilteredUnknownHunkKeepsRedactedDisplayWithoutRawActionIdentity() throws {
        let source = "diff --git a/old b/name.txt b/new b/name.txt\n@@ -1 +1 @@\n-old\n+masked-value"
        let rawSource = source.replacingOccurrences(of: "masked-value", with: "private-raw-canary")
        let parser = CommandemDiff()
        let display = parser.parseHunks(from: source), raw = parser.parseHunks(from: rawSource)
        XCTAssertEqual(display.count, 1, "fixture must deliver a parsed uncertain hunk")
        XCTAssertEqual(try XCTUnwrap(display.first).filePath, "")
        XCTAssertEqual(DiffPaneFind.project(display: source, untracked: [], files: [], query: "", lens: []).unknownSections, 1)
        let selection = DiffPaneFind.select(display: display, raw: raw, query: "", lens: [])
        XCTAssertEqual(selection.display.count, 1, "unknown display is retained while raw admission remains refused")
        XCTAssertFalse(selection.aligned)
        XCTAssertNil(selection.patch(at: 0))
        let document = DiffPaneFind.document(selection: selection, staged: false, untracked: [],
            metadata: DiffPaneFind.nonHunkMetadata(display: source, query: "", lens: []))
        XCTAssertTrue(document.text.string.contains("masked-value"))
        XCTAssertFalse(document.text.string.contains("private-raw-canary"))
        XCTAssertTrue(document.text.string.contains(
            "Some loaded diff paths could not be verified. Their unfiltered content is shown without hunk actions."))
        XCTAssertTrue(document.text.string.contains("Hunk actions unavailable"))
        var hasLink = false
        document.text.enumerateAttribute(.link, in: NSRange(location: 0, length: document.text.length)) { value, _, _ in
            if value != nil { hasLink = true }
        }
        XCTAssertFalse(hasLink)
        for (query, lens) in [("name", [String]()), ("", ["new b/name.txt"])] {
            let filtered = DiffPaneFind.select(display: display, raw: raw, query: query, lens: lens)
            XCTAssertTrue(filtered.display.isEmpty, "active matching does not infer an unknown filename")
            XCTAssertNil(filtered.patch(at: 0))
            XCTAssertFalse(DiffPaneFind.project(display: source, untracked: [], files: [], query: query, lens: lens).hasContent)
        }
        let restored = DiffPaneFind.select(display: display, raw: raw, query: "", lens: [])
        XCTAssertEqual(restored.display.count, 1)
        XCTAssertEqual(restored.display.first?.body, display.first?.body)
        XCTAssertNil(restored.patch(at: 0), "clearing never upgrades uncertain raw identity")
    }

    func testMountedDiffFindEntersRawFocusesAndEscapeCloses() throws {
        for secondary in [false, true] {
            let (window, _) = try mount(tab: .diff, secondary: secondary)
            try click(window)
            XCTAssertNil(FindShortcutController.shared.handle(try commandF(window), in: window)); settle(window)
            let field = try XCTUnwrap(fields(in: window.contentView!).first { $0.placeholderString == "Filter changed file paths…" })
            let editor = try XCTUnwrap(field.currentEditor() as? NSTextView)
            editor.insertText("absent-path", replacementRange: NSRange(location: 0, length: 0)); settle(window)
            XCTAssertEqual(field.stringValue, "absent-path")
            window.makeFirstResponder(window.contentView); settle(window)
            XCTAssertNil(field.currentEditor())
            XCTAssertNil(FindShortcutController.shared.handle(try commandF(window), in: window)); settle(window)
            XCTAssertNotNil(field.currentEditor())
            XCTAssertEqual(field.stringValue, "absent-path")
            try capture(window, name: secondary ? "diff-find-secondary" : "diff-find-primary")
            editor.doCommand(by: #selector(NSResponder.cancelOperation(_:))); settle(window)
            XCTAssertFalse(fields(in: window.contentView!).contains { $0.placeholderString == "Filter changed file paths…" })
        }
    }
}
