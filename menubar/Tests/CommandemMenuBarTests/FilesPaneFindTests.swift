import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class FilesPaneFindTests: ProjectPaneFindFixture {
    func testMountedFilesHostRoutesCommandFToExistingFilterInEitherPane() throws {
        for secondary in [false, true] {
            let (w, _) = try mount(secondary: secondary)
            let f = try XCTUnwrap(fields(in: w.contentView!).first { $0.placeholderString == "Filter files…" })
            w.makeFirstResponder(w.contentView)
            try click(w)
            XCTAssertNil(FindShortcutController.shared.handle(try commandF(w), in: w))
            settle(w)
            XCTAssertTrue(f.currentEditor() === w.firstResponder)
            XCTAssertNotNil(f.currentEditor())
        }
    }
    func testRepeatedFindPreservesQueryAndForeignTargetDoesNotFocus() throws {
        let (w, key) = try mount()
        let f = try XCTUnwrap(fields(in: w.contentView!).first { $0.placeholderString == "Filter files…" })
        XCTAssertTrue(PaneFindRequest.post(in: w, paneKey: key, tab: .files)); settle(w)
        let editor = try XCTUnwrap(f.currentEditor() as? NSTextView)
        editor.insertText("alpha", replacementRange: NSRange(location: 0, length: 0)); settle(w)
        XCTAssertEqual(f.stringValue, "alpha")
        XCTAssertTrue(PaneFindRequest.post(in: w, paneKey: key, tab: .files)); settle(w)
        XCTAssertEqual(f.stringValue, "alpha")
        editor.doCommand(by: #selector(NSResponder.cancelOperation(_:))); settle(w)
        XCTAssertEqual(f.stringValue, "")
        XCTAssertNil(f.currentEditor())
        w.makeFirstResponder(w.contentView)
        XCTAssertFalse(PaneFindRequest.post(in: w, paneKey: key + "foreign", tab: .files)); settle(w)
        XCTAssertNil(f.currentEditor())
        XCTAssertEqual(f.stringValue, "")
    }

    /// Regression (Mission 742, audit 2026-10-12): routing Cmd+F to the
    /// Files filter unconditionally stole focus even while the inline
    /// CommandemSourceEditor was open for editing, so the editor's own
    /// native Cmd+F (CodeEditSourceEditor's free find binding) never fired.
    /// Pins the old `testFileTabsAndOtherTabsPassThrough` guarantee ("the
    /// Files editor keeps its own Cmd+F") for the editing case specifically,
    /// now that the generic find route always targets `.files`.
    ///
    /// Uses `FilesPaneView`'s test-only `openEditingForTesting:` initializer
    /// (seeds `previewNode`/`editing` directly) rather than driving a real
    /// click through the file tree: the tree is a
    /// `ScrollView { LazyVStack { ForEach(...) } }`, and a full
    /// accessibility-tree dump of a mounted pane turned up nothing at all
    /// below the toolbar -- not even the "Loading files…" / "No files"
    /// placeholder text -- so this harness cannot reliably materialize (or
    /// press) that lazily virtualized content.
    func testEditingFileSourceEditorKeepsItsOwnCmdF() throws {
        let name = "files-editing-find-" + UUID().uuidString
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(name)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }
        try Data("fixture".utf8).write(to: root.appendingPathComponent("alpha.txt"))
        let model = CommandemModel(); model.commandemPath = "/usr/bin/false"
        let paneKey = ChatRegistry.storageKey(for: name, secondary: false)
        ChatRegistry.shared.viewState(for: name, secondary: false).tab = .files
        let node = FileNode(name: "alpha.txt", isDirectory: false, relativePath: "alpha.txt",
                            children: nil, gitStatus: nil)
        let view = FilesPaneView(project: name, workingDir: root.path, model: model,
                                 findPaneKey: paneKey, openEditingForTesting: node)
            .background(PaneMarker(id: FindShortcutController.Pane.project(name, secondary: false).markerID))
        let w = Window(contentRect: NSRect(x: -10000, y: -10000, width: 860, height: 600),
            styleMask: [.titled], backing: .buffered, defer: false)
        w.isReleasedWhenClosed = false; w.animationBehavior = .none
        w.contentView = NSHostingView(rootView: view.environment(\.accessibilityEnabled, true))
        MainWindowRegistry.shared.add(w); w.makeKeyAndOrderFront(nil)
        defer { w.orderOut(nil); w.contentView = nil; w.close() }
        settle(w)

        let filter = try XCTUnwrap(fields(in: w.contentView!).first { $0.placeholderString == "Filter files…" })
        w.makeFirstResponder(w.contentView)
        try click(w)
        XCTAssertNotNil(FindShortcutController.shared.handle(try commandF(w), in: w),
                        "editing: Cmd+F must pass through to the source editor, not steal focus to the filter")
        settle(w)
        XCTAssertFalse(filter.currentEditor() === w.firstResponder,
                       "the filter field must not have been focused while editing")
    }
}
