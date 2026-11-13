import AppKit
import XCTest
@testable import CommandemMenuBar

/// Group A of the 2026-11-13 re-audit: one choke point for every link in the transcript, file references in
/// a note that resolve only inside the project, and a Reply that keeps a draft in progress.
/// Each test was seen red against the pre-fix behaviour (see the commit body for the output).
@MainActor
final class TranscriptLinkRoutingTests: XCTestCase {
    private var savedOpen: ((URL) -> Void)!
    private var external: [URL] = []
    private var scratch: URL!

    override func setUp() {
        super.setUp()
        HarnessLookSwitch.note = .shipped; HarnessLookSwitch.think = .shipped
        savedOpen = TranscriptLinkRouter.openExternal
        external = []
        TranscriptLinkRouter.openExternal = { [weak self] in self?.external.append($0) }
        TranscriptLinkRouter.decisionsForTesting = []
        NoteFileRefs.resetForTesting()
        scratch = FileManager.default.temporaryDirectory
            .appendingPathComponent("commandem-linkroute-\(UUID().uuidString)", isDirectory: true)
        try? FileManager.default.createDirectory(at: scratch, withIntermediateDirectories: true)
    }

    override func tearDown() {
        TranscriptLinkRouter.openExternal = savedOpen
        TranscriptLinkRouter.decisionsForTesting = []
        NoteFileRefs.resetForTesting()
        try? FileManager.default.removeItem(at: scratch)
        super.tearDown()
    }

    private func style() -> TranscriptDoc.Style {
        var s = TranscriptDoc.Style(bodySize: 14, designName: "System", agentName: "Codex")
        s.apply(look: Snapshot.chatLook(for: .conversation, colour: .vivid))
        s.colour = .vivid
        return s
    }

    private func note(_ body: String) -> CommandemChat.ChatMessage {
        let text = ChatAutomaticReason.operatorNote.wirePrefix + "[operator from @coord-lane] " + body
            + "\n\n(To reply to @coord-lane only: commandem announce --to @coord-lane --yes -- Commandem \"<your reply>\"; its current lane address is codex@8a60477f-1111-2222-3333-444455556666)"
        var m = CommandemChat.ChatMessage(role: "user", text: text)
        m.automaticReason = .operatorNote
        return m
    }

    private func links(_ text: NSAttributedString) -> [(shown: String, url: URL)] {
        var out: [(String, URL)] = []
        text.enumerateAttribute(.link, in: NSRange(location: 0, length: text.length)) { v, r, _ in
            if let url = v as? URL { out.append((text.attributedSubstring(from: r).string, url)) }
        }
        return out
    }

    // MARK: A1, one choke point

    /// The newest rows are drawn by the fragment host. A `file://` link, a web link and a `javascript:`
    /// link in a note there are each taken by the router; none is answered with "not mine", which is what
    /// hands a link to NSTextView's default open.
    func testForeignLinksInATailNoteGoThroughTheRouterAndNeverReachTheDefaultOpen() throws {
        let m = note("Read [the plan](file:///etc/hosts) and [the site](https://example.com/page), not [this](javascript:document.title).")
        let fragment = TranscriptFragmentHost.fragment([m], style: style(), expanded: [], expandedRuns: [])
        let drawn = links(fragment).map(\.url.absoluteString)
        // The treatment is delivered: the note the host draws really carries these links.
        XCTAssertTrue(drawn.contains("file:///etc/hosts"), "the fragment carries the file link: \(drawn)")
        XCTAssertTrue(drawn.contains("https://example.com/page"), "the fragment carries the web link: \(drawn)")

        let coordinator = TranscriptFragmentHost.Coordinator()
        var paths: [String] = [], flashes: [String] = []
        coordinator.onOpenPath = { paths.append($0) }
        coordinator.onFlash = { flashes.append($0) }
        let view = NSTextView()
        view.delegate = coordinator
        for raw in ["file:///etc/hosts", "https://example.com/page", "javascript:document.title"] {
            XCTAssertTrue(coordinator.textView(view, clickedOnLink: try XCTUnwrap(URL(string: raw)), at: 0),
                          "\(raw) must be taken by the router; false sends it to the default open")
        }
        XCTAssertEqual(paths, ["/etc/hosts"], "a local file link goes to the pane's file opener")
        XCTAssertEqual(external.map(\.absoluteString), ["https://example.com/page"], "only the web link is handed on")
        XCTAssertEqual(flashes.count, 1, "the refused link says why")
        XCTAssertTrue(flashes.first?.contains("javascript") == true)
        XCTAssertEqual(TranscriptLinkRouter.decisionsForTesting.count, 3, "each click went through activate")
        if case .refused = try XCTUnwrap(TranscriptLinkRouter.decisionsForTesting.last) {} else { XCTFail("javascript: is refused") }
    }

    /// The settled document answers through the same function, so a scheme it does not know is refused
    /// there too (it used to end in `return false`).
    func testTheSettledDocumentUsesTheSameRouter() throws {
        let coordinator = TranscriptDocView.Coordinator()
        var paths: [String] = [], flashes: [String] = []
        coordinator.onOpenPath = { paths.append($0) }
        coordinator.onFlash = { flashes.append($0) }
        let view = NSTextView()
        view.delegate = coordinator
        for raw in ["file:///etc/hosts", "/Users/Shared/notes.md", "https://example.com", "javascript:document.title",
                    "data:text/html,hi", "docs/relative.md", "file://remote.example/share/x.md"] {
            XCTAssertTrue(coordinator.textView(view, clickedOnLink: try XCTUnwrap(URL(string: raw)), at: 0), raw)
        }
        XCTAssertTrue(coordinator.textView(view, clickedOnLink: "https://example.org/string-link", at: 0),
                      "a link stored as a string is routed, not leaked")
        XCTAssertEqual(paths, ["/etc/hosts", "/Users/Shared/notes.md"])
        XCTAssertEqual(external.map(\.absoluteString), ["https://example.com", "https://example.org/string-link"])
        XCTAssertEqual(flashes.count, 4, "javascript, data, a relative reference and a remote file are refused: \(flashes)")
    }

    /// The document's own actions are dispatched before the router sees anything.
    func testDocumentActionsStayAheadOfTheRouter() {
        let coordinator = TranscriptFragmentHost.Coordinator()
        var notes: [String] = [], tables: [Int] = [], refs: [String] = [], composer: [String] = []
        coordinator.onNoteAction = { action, _ in notes.append(action); return true }
        coordinator.onOpenTable = { _, ordinal in tables.append(ordinal) }
        coordinator.onOpenFileRef = { refs.append($0) }
        coordinator.onCopyToComposer = { composer.append($0) }
        let view = NSTextView(), id = UUID()
        XCTAssertTrue(coordinator.textView(view, clickedOnLink: TranscriptDoc.linkURL(action: "notereply", message: id), at: 0))
        XCTAssertTrue(coordinator.textView(view, clickedOnLink: TranscriptDoc.linkURL(action: "table-2", message: id), at: 0))
        let ref = TranscriptDoc.registerCopyPayload("docs/testing.md:4")
        XCTAssertTrue(coordinator.textView(view, clickedOnLink: URL(string: "commandem-chat://fileref/\(ref)")!, at: 0))
        let option = TranscriptDoc.registerCopyPayload("Add tests now")
        XCTAssertTrue(coordinator.textView(view, clickedOnLink: URL(string: "commandem-chat://option/\(option)")!, at: 0))
        XCTAssertTrue(coordinator.textView(view, clickedOnLink: URL(string: "commandem-chat://some-future-kind/1")!, at: 0))
        XCTAssertEqual(notes, ["notereply"]); XCTAssertEqual(tables, [2])
        XCTAssertEqual(refs, ["docs/testing.md:4"]); XCTAssertEqual(composer, ["Add tests now"])
        XCTAssertTrue(TranscriptLinkRouter.decisionsForTesting.isEmpty, "no document action reaches activate")
        XCTAssertTrue(external.isEmpty)
    }

    /// "Show all N in a window" names the run through a derived key, not a flag held across the callback.
    func testTheWindowKeyNamesTheRunWithoutAGlobalFlag() {
        let id = UUID()
        XCTAssertNotEqual(TranscriptDoc.windowKey(id), id)
        XCTAssertEqual(TranscriptDoc.windowKey(TranscriptDoc.windowKey(id)), id)
        XCTAssertNotEqual(TranscriptDoc.windowKey(id), TranscriptDoc.allStepsKey(id))
        var seen: [UUID] = []
        let coordinator = TranscriptDocView.Coordinator()
        coordinator.onToggleRun = { seen.append($0) }
        _ = coordinator.textView(NSTextView(), clickedOnLink: TranscriptDoc.linkURL(action: "toolrunwindow", message: id), at: 0)
        _ = coordinator.textView(NSTextView(), clickedOnLink: TranscriptDoc.linkURL(action: "toolrun", message: id), at: 0)
        XCTAssertEqual(seen, [TranscriptDoc.windowKey(id), id])
        var m = CommandemChat.ChatMessage(role: "assistant", text: "x"); m.id = id
        XCTAssertEqual(TranscriptDoc.runClickTarget(TranscriptDoc.windowKey(id), messages: [m]), id)
        XCTAssertEqual(TranscriptDoc.runClickTarget(id, messages: [m]), id)
        XCTAssertNil(TranscriptDoc.legacyWindowRows(id, messages: [m], newMarker: nil), "a plain click opens no reader")
    }

    // MARK: A2, file references stay inside the project

    func testAFileReferenceResolvesOnlyInsideTheProject() {
        let root = "/Users/me/Code/Project"
        let index = NoteFileRefs.Index(["docs/testing.md", "Sources/App/AppUpdateWatch.swift", "secret.md"])
        // Each rejected shape, by text alone.
        for bad in ["~/secret.md", "~root/secret.md", "/etc/hosts.txt", "/Users/me/Code/Other/secret.md",
                    "/Users/me/Code/Project/../Other/secret.md", "../secret.md", "docs/../../secret.md",
                    "a/b/../../../secret.md", "/Users/me/Code/ProjectX/secret.md"] {
            XCTAssertNil(NoteFileRefs.relativePath(bad, root: root), bad + " leaves the project")
            XCTAssertNil(NoteFileRefs.resolve(bad, root: root, index: index), bad + " must not resolve")
        }
        // Inside, and known to the index.
        XCTAssertEqual(NoteFileRefs.resolve("docs/testing.md", root: root, index: index), "docs/testing.md")
        XCTAssertEqual(NoteFileRefs.resolve("docs/../docs/./testing.md:12", root: root, index: index), "docs/testing.md")
        XCTAssertEqual(NoteFileRefs.resolve("/Users/me/Code/Project/docs/testing.md", root: root, index: index), "docs/testing.md")
        XCTAssertEqual(NoteFileRefs.resolve("AppUpdateWatch.swift:140", root: root, index: index), "Sources/App/AppUpdateWatch.swift")
        XCTAssertEqual(NoteFileRefs.resolve("App/AppUpdateWatch.swift", root: root, index: index), "Sources/App/AppUpdateWatch.swift")
        // Inside by text, but not an existing project file.
        XCTAssertNil(NoteFileRefs.resolve("Missing.swift", root: root, index: index))
        XCTAssertNil(NoteFileRefs.resolve("other/testing.md", root: root, index: index), "a named folder must match")
        XCTAssertNil(NoteFileRefs.resolve("/Users/me/Code/Project/Missing.swift", root: root, index: index))
        XCTAssertNil(NoteFileRefs.resolve("docs/testing.md", root: "relative/root", index: index), "no usable root, no link")
    }

    func testAReferenceThatDoesNotResolveIsPlainCodeTextNotALink() {
        let root = scratch.path
        NoteFileRefs.store(.init(["docs/testing.md", "Sources/AppUpdateWatch.swift"]), root: root)
        let m = note("See docs/testing.md and AppUpdateWatch.swift:140, not ~/secret.md, /etc/hosts.txt, ../up.md or Missing.swift.")
        let text = TranscriptDoc.buildWithRanges([m], style: style().inProject(root), newMarker: nil,
            policy: .init(canRetry: false, expanded: [m.id], expandedTools: [])).text
        let refs = links(text).filter { $0.url.host == "fileref" }.map(\.shown)
        XCTAssertEqual(refs, ["docs/testing.md", "AppUpdateWatch.swift:140"], "only in-project files are links")
        XCTAssertFalse(links(text).contains { $0.shown.contains("hosts.txt") }, "an absolute path is never a link")
        for plain in ["~/secret.md", "../up.md", "Missing.swift"] {
            let r = (text.string as NSString).range(of: plain)
            XCTAssertNotEqual(r.location, NSNotFound, plain)
            guard r.location != NSNotFound else { continue }
            let at = r.location + r.length - 2
            XCTAssertNil(text.attribute(.link, at: at, effectiveRange: nil), plain + " is not a link")
            XCTAssertTrue((text.attribute(.font, at: at, effectiveRange: nil) as? NSFont)?.isFixedPitch == true,
                          plain + " still reads as code")
        }
        // No project (a fixture, another surface): nothing links.
        let bare = TranscriptDoc.buildWithRanges([m], style: style(), newMarker: nil,
            policy: .init(canRetry: false, expanded: [m.id], expandedTools: [])).text
        XCTAssertTrue(links(bare).filter { $0.url.host == "fileref" }.isEmpty)
    }

    func testOpeningAReferenceResolvesSymlinksAndRefusesWhatLeavesTheProject() throws {
        let fm = FileManager.default
        let project = scratch.appendingPathComponent("project", isDirectory: true)
        let outside = scratch.appendingPathComponent("outside", isDirectory: true)
        try fm.createDirectory(at: project.appendingPathComponent("docs"), withIntermediateDirectories: true)
        try fm.createDirectory(at: outside, withIntermediateDirectories: true)
        try "inside".write(to: project.appendingPathComponent("docs/a.md"), atomically: true, encoding: .utf8)
        try "secret".write(to: outside.appendingPathComponent("secret.md"), atomically: true, encoding: .utf8)
        try fm.createSymbolicLink(at: project.appendingPathComponent("escape.md"),
                                  withDestinationURL: outside.appendingPathComponent("secret.md"))
        try fm.createSymbolicLink(at: project.appendingPathComponent("alias.md"),
                                  withDestinationURL: project.appendingPathComponent("docs/a.md"))
        let root = project.path
        let index = NoteFileRefs.Index(["docs/a.md", "escape.md", "alias.md", "gone.md"])
        let real = project.appendingPathComponent("docs/a.md").resolvingSymlinksInPath().path

        XCTAssertEqual(NoteFileRefs.openTarget("docs/a.md:3", root: root, index: index), .file(real))
        XCTAssertEqual(NoteFileRefs.openTarget("alias.md", root: root, index: index), .file(real),
                       "a symlink that stays inside opens its target")
        func refused(_ ref: String, known: Bool = true, _ why: String) {
            if case .file(let path) = NoteFileRefs.openTarget(ref, root: root, index: known ? index : nil) {
                XCTFail("\(ref) opened \(path): \(why)")
            }
        }
        refused("escape.md", "a symlink whose target leaves the project")
        refused(outside.appendingPathComponent("secret.md").path, "an absolute path outside the project")
        refused("~/secret.md", "a home path")
        refused("../outside/secret.md", "a parent escape")
        refused("docs/../../outside/secret.md", "a nested parent escape")
        refused("gone.md", "an indexed file that no longer exists")
        refused("docs", "a folder")
        refused("docs/a.md", known: false, "no index yet")
    }

    func testTheIndexHoldsProjectFilesAndLeavesOutEscapingSymlinks() throws {
        let fm = FileManager.default
        let project = scratch.appendingPathComponent("repo", isDirectory: true)
        try fm.createDirectory(at: project.appendingPathComponent("src"), withIntermediateDirectories: true)
        try "a".write(to: project.appendingPathComponent("src/a.swift"), atomically: true, encoding: .utf8)
        try "ignored".write(to: project.appendingPathComponent("build.log"), atomically: true, encoding: .utf8)
        try "*.log\n".write(to: project.appendingPathComponent(".gitignore"), atomically: true, encoding: .utf8)
        try "s".write(to: scratch.appendingPathComponent("secret.md"), atomically: true, encoding: .utf8)
        try fm.createSymbolicLink(at: project.appendingPathComponent("escape.md"),
                                  withDestinationURL: scratch.appendingPathComponent("secret.md"))
        let initRepo = Process()
        initRepo.executableURL = URL(fileURLWithPath: "/usr/bin/git")
        initRepo.arguments = ["-C", project.path, "init", "-q"]
        initRepo.standardOutput = FileHandle.nullDevice; initRepo.standardError = FileHandle.nullDevice
        try initRepo.run(); initRepo.waitUntilExit()
        try XCTSkipUnless(initRepo.terminationStatus == 0, "git is not available")
        let index = try XCTUnwrap(NoteFileRefs.buildIndex(root: project.path))
        XCTAssertTrue(index.paths.contains("src/a.swift"), "an untracked, unignored file is known: \(index.paths)")
        XCTAssertFalse(index.paths.contains("build.log"), "an ignored file is not")
        XCTAssertFalse(index.paths.contains("escape.md"), "a symlink that leaves the project is never indexed")
        XCTAssertNil(NoteFileRefs.buildIndex(root: scratch.appendingPathComponent("outside-any-repo-\(UUID().uuidString)").path),
                     "a folder that is not a work tree has no index")
    }

    /// A landed index changes the epoch, which rides the style and re-keys the note fragments.
    func testALandedIndexRekeysTheNotes() {
        let root = scratch.path
        let m = note("See docs/testing.md.")
        let before = NoteFileRefs.epoch
        let keyBefore = TranscriptDoc.fragmentKey(m, style: style().inProject(root))
        NoteFileRefs.store(.init(["docs/testing.md"]), root: root)
        XCTAssertNotEqual(NoteFileRefs.epoch, before)
        XCTAssertNotEqual(TranscriptDoc.fragmentKey(m, style: style().inProject(root)), keyBefore)
        let again = NoteFileRefs.epoch
        NoteFileRefs.store(.init(["docs/testing.md"]), root: root)
        XCTAssertEqual(NoteFileRefs.epoch, again, "an unchanged index does not rebuild anything")
    }

    // MARK: A3, Reply keeps a draft

    func testReplyOnANoteKeepsADraftInProgress() {
        XCTAssertEqual(ComposerPrefill.prefixed("Reply to @a: ", draft: ""), "Reply to @a: ")
        XCTAssertEqual(ComposerPrefill.prefixed("Reply to @a: ", draft: "half a thought"), "Reply to @a: half a thought")
        XCTAssertEqual(ComposerPrefill.prefixed("Reply to @a: ", draft: "Reply to @a: half"), "Reply to @a: half",
                       "a second click does not stack the prefix")
        var loaded: [String] = [], prefixed: [String] = []
        var draft = "half a thought I was typing"
        var actions = ChatRowActions(copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { loaded.append($0); draft = $0 }, resend: { _ in }, retry: {}, toggleTool: { _ in },
            openFile: { _ in })
        actions.prefixComposer = { prefixed.append($0); draft = ComposerPrefill.prefixed($0, draft: draft) }
        XCTAssertTrue(OperatorNoteCard.perform("notereply", message: note("Handoff: yours."), actions: actions))
        XCTAssertTrue(loaded.isEmpty, "Reply must not go through the load that replaces the draft")
        XCTAssertEqual(prefixed.count, 1)
        XCTAssertTrue(draft.hasSuffix("half a thought I was typing"), "the draft survives: \(draft)")
        XCTAssertTrue(draft.hasPrefix("Reply to @coord-lane"), "the reply prefix leads: \(draft)")
    }
}
