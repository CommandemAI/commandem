import AppKit
import XCTest
@testable import CommandemMenuBar

/// Group A of the 2026-11-13 re-audit: one choke point for every link in the transcript, file references in
/// a note that resolve only inside the project, and a Reply that keeps a draft in progress.
/// Each test was seen red against the pre-fix behaviour (see the commit body for the output).
@MainActor
final class TranscriptLinkRoutingTests: XCTestCase {
    private var savedSystem: LinkOpen.System!
    private var external: [URL] = []
    private var scratch: URL!

    override func setUp() {
        super.setUp()
        HarnessLookSwitch.note = .shipped; HarnessLookSwitch.think = .shipped
        savedSystem = LinkOpen.system
        external = []
        TranscriptLinkRouter.activationCountForTesting = 0
        LinkOpen.system = LinkOpen.System(open: { [weak self] url, _, _, _ in self?.external.append(url) },
            handler: { _ in nil }, ask: { _ in .cancel }, notice: { _ in })
        NoteFileRefs.resetForTesting()
        scratch = FileManager.default.temporaryDirectory
            .appendingPathComponent("commandem-linkroute-\(UUID().uuidString)", isDirectory: true)
        try? FileManager.default.createDirectory(at: scratch, withIntermediateDirectories: true)
    }

    override func tearDown() {
        LinkOpen.system = savedSystem
        TranscriptLinkRouter.activationCountForTesting = 0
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

    func testSquadronReferencesRespectAuthoredLinksAndTheMessageCap() {
        let text = "Lanes: sq-0827e9d4 and sq-short. [sq-01234567](https://example.com/first)\n\n"
            + Array(repeating: "sq-a1b2c3d4", count: 60).joined(separator: " ")
        let out = NSMutableAttributedString()
        TranscriptDoc.appendMarkdown(text, into: out, style: style())
        let l = links(out)
        XCTAssertEqual(l.filter { BridgeDoc.squadronToggle(from: $0.url) != nil }.count, 50,
                       "SQUADRON_REFERENCE_CAP")
        XCTAssertEqual(l.first?.shown, "sq-0827e9d4")
        XCTAssertEqual(l.first { $0.shown == "sq-01234567" }?.url.absoluteString, "https://example.com/first")
        XCTAssertFalse(l.contains { $0.shown == "sq-short" })
    }

    func testSquadronReferenceUsesTheLocalSinkAndDisclosesAnUnknownID() throws {
        let url = try XCTUnwrap(BridgeDoc.squadronURL("sq-0827e9d4"))
        var opened: [String] = []
        var flashes: [String] = []
        let known = TranscriptLinkRouter.Sinks(openSquadron: { opened.append($0); return true },
                                               flash: { flashes.append($0) })
        XCTAssertTrue(TranscriptLinkRouter.clicked(url, sinks: known))
        XCTAssertEqual(opened, ["sq-0827e9d4"], "SQUADRON_REFERENCE_LOCAL_SINK")
        XCTAssertTrue(flashes.isEmpty)

        let unknown = TranscriptLinkRouter.Sinks(openSquadron: { _ in false }, flash: { flashes.append($0) })
        XCTAssertTrue(TranscriptLinkRouter.clicked(url, sinks: unknown))
        XCTAssertEqual(flashes, ["No open squadron with that id"])
        XCTAssertEqual(TranscriptLinkRouter.activationCountForTesting, 0, "SQUADRON_REFERENCE_NO_EXTERNAL_ACTIVATION")
    }

    // MARK: A1, one choke point

    /// Note-authored targets outside the project stay plain before a click can
    /// exist. The remaining web link still uses the shared router.
    func testForeignTargetsInTailNotesArePlainAndWebLinksUseTheRouter() throws {
        let m = note("Read [the plan](file:///etc/hosts) and [the site](https://example.com/page), not [this](javascript:document.title).")
        let fragment = TranscriptFragmentHost.fragment([m], style: style(), expanded: [], expandedRuns: [])
        let drawn = links(fragment).map(\.url.absoluteString)
        XCTAssertFalse(drawn.contains("file:///etc/hosts"), "an outside file in a note is not a clickable target")
        XCTAssertFalse(drawn.contains("javascript:document.title"), "a script target in a note is plain")
        XCTAssertTrue(fragment.string.contains("the plan") && fragment.string.contains("this"), "the authored labels remain visible")
        XCTAssertTrue(drawn.contains("https://example.com/page"), "the fragment carries the web link")

        let coordinator = TranscriptFragmentHost.Coordinator()
        var paths: [String] = [], flashes: [String] = []
        coordinator.onOpenPath = { paths.append($0) }
        coordinator.onFlash = { flashes.append($0) }
        let view = NSTextView()
        view.delegate = coordinator
        let target = try XCTUnwrap(links(fragment).first { $0.url.absoluteString == "https://example.com/page" }?.url)
        XCTAssertTrue(coordinator.textView(view, clickedOnLink: target, at: 0))
        XCTAssertTrue(paths.isEmpty, "no outside-file click exists in the built note")
        XCTAssertEqual(external.map(\.absoluteString), ["https://example.com/page"])
        XCTAssertTrue(flashes.isEmpty)
        XCTAssertEqual(external.count, 1, "the shared Open With effect is delivered exactly once")
        XCTAssertEqual(TranscriptLinkRouter.activationCountForTesting, 1)
    }

    /// Ordinary message links retain their existing open-anywhere routing.
    /// Note-only authoring restrictions never change this shared router contract.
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
        XCTAssertEqual(TranscriptLinkRouter.activationCountForTesting, 0, "no document action reaches activate")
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


    /// Both real delegates consume stale product actions and invalid AppKit values without an OS open.
    func testBothHostsConsumeStaleInternalAndInvalidLinksThroughTheSharedRouter() {
        let document = TranscriptDocView.Coordinator()
        let tail = TranscriptFragmentHost.Coordinator()
        let view = NSTextView()
        let clicks: [(Any) -> Bool] = [
            { document.textView(view, clickedOnLink: $0, at: 0) },
            { tail.textView(view, clickedOnLink: $0, at: 0) }]
        for click in clicks {
            XCTAssertTrue(click("commandem-chat://no-longer-present/99999999"))
            XCTAssertTrue(click(TranscriptDoc.linkURL(action: "stale-action", message: UUID())))
            XCTAssertTrue(click("")); XCTAssertTrue(click(42))
        }
        XCTAssertTrue(external.isEmpty, "nothing internal or invalid reaches the effect seam")
    }

    /// The two real shared delegates explain unclaimed message actions, without
    /// letting AppKit or any Open With side effect handle the stale URL.
    func testBothSharedHostsExplainUnknownAndRejectedActionsWithoutExternalHandoff() throws {
        var effects: [String] = [], explanations: [String] = []
        let prior = LinkOpen.system
        LinkOpen.system = LinkOpen.System(
            open: { _, _, _, _ in effects.append("open") },
            handler: { _ in effects.append("handler"); return nil },
            ask: { _ in effects.append("ask"); return .cancel },
            notice: { explanations.append($0) },
            openFile: { _ in effects.append("openFile"); return false },
            openWith: { _, _, _ in effects.append("openWith") },
            openInEditor: { _, _ in effects.append("openInEditor") },
            confirmLaunch: { _ in effects.append("confirmLaunch"); return false },
            pickApplication: { effects.append("pickApplication"); return nil },
            reveal: { _ in effects.append("reveal") },
            copy: { _ in effects.append("copy"); return false })
        defer { LinkOpen.system = prior }
        let document = TranscriptDocView.Coordinator()
        let tail = TranscriptFragmentHost.Coordinator()
        let view = NSTextView(), id = UUID()
        let clicks: [(String, (Any) -> Bool)] = [
            ("document", { document.textView(view, clickedOnLink: $0, at: 0) }),
            ("tail", { tail.textView(view, clickedOnLink: $0, at: 0) })]
        let reason = "Commandem has no action for this link (commandem-msg)."
        let unknown = try XCTUnwrap(URL(string: "commandem-msg://unknown-"
            + String(repeating: "x", count: 512) + "/" + id.uuidString))
        XCTAssertNotNil(TranscriptDoc.parseLink(unknown), "the real parsed-action branch must be reached")
        TranscriptLinkRouter.activationCountForTesting = 0
        for (host, click) in clicks {
            let values: [Any] = [unknown, unknown.absoluteString]
            for value in values {
                let before = explanations.count
                XCTAssertTrue(click(value), host)
                XCTAssertEqual(Array(explanations.dropFirst(before)), [reason], host)
            }
        }
        XCTAssertEqual(TranscriptLinkRouter.activationCountForTesting, 4, "one actual fallback per unclaimed click")

        var acceptNote = false, noteCalls: [String] = []
        document.onNoteAction = { action, _ in noteCalls.append("document:" + action); return acceptNote }
        tail.onNoteAction = { action, _ in noteCalls.append("tail:" + action); return acceptNote }
        let note = TranscriptDoc.linkURL(action: "notereply", message: id)
        let table = TranscriptDoc.linkURL(action: "table-2", message: id)
        XCTAssertEqual(TranscriptDoc.parseLink(note)?.action, "notereply")
        XCTAssertEqual(TranscriptDoc.parseLink(table)?.action, "table-2")
        for (host, click) in clicks {
            for url in [note, table] {
                let before = explanations.count
                XCTAssertTrue(click(url), host)
                XCTAssertEqual(Array(explanations.dropFirst(before)), [reason], host)
            }
        }
        XCTAssertEqual(noteCalls, ["document:notereply", "tail:notereply"], "the refusing owner was really called")
        XCTAssertEqual(TranscriptLinkRouter.activationCountForTesting, 8)
        XCTAssertTrue(explanations.allSatisfy { $0.count < 220 }, "the authored 512-character action is never echoed")
        XCTAssertTrue(effects.isEmpty, "no system handoff, chooser, clipboard or launch")

        // Healthy owned actions remain ahead of activate: the new refusal must
        // not route accepted note/table actions through the external policy.
        acceptNote = true
        var tables: [String] = []
        document.onOpenTable = { _, n in tables.append("document:\(n)") }
        tail.onOpenTable = { _, n in tables.append("tail:\(n)") }
        let before = explanations.count
        TranscriptLinkRouter.activationCountForTesting = 0
        for (_, click) in clicks {
            XCTAssertTrue(click(note)); XCTAssertTrue(click(table))
        }
        XCTAssertEqual(tables, ["document:2", "tail:2"])
        XCTAssertEqual(noteCalls.count, 4)
        XCTAssertEqual(explanations.count, before, "accepted actions have no refusal")
        XCTAssertEqual(TranscriptLinkRouter.activationCountForTesting, 0, "owned actions still never reach activate")
        XCTAssertTrue(effects.isEmpty)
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
