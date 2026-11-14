import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatTabRenameMenuTests: XCTestCase {
    func testRenameIsExplicitAndCaptured() {
        var called = 0
        let actions = ChatTabContextMenu.actions(moveLeft: nil, moveRight: nil, moveToOtherPane: nil,
            renameName: { called += 1 })
        XCTAssertEqual(actions.count, 1)
        XCTAssertEqual(actions.first?.title, "Rename @name…")
        XCTAssertEqual(called, 0)
        actions.first?.perform()
        XCTAssertEqual(called, 1)
        XCTAssertTrue(ChatTabContextMenu.actions(moveLeft: nil, moveRight: nil, moveToOtherPane: nil).isEmpty)
    }

    // Opening a tab menu may refresh its Persona submenu independently of Rename @name. Admit only
    // these exact read-only tuples; every other command remains part of the exact mutation assertion.
    private let catalogReads = [["agents", "Harbor", "--json"], ["agents", "--templates", "--json"]]

    private func recordedCalls(_ url: URL) throws -> [[String]] {
        guard FileManager.default.fileExists(atPath: url.path) else { return [] }
        return try String(contentsOf: url, encoding: .utf8).split(separator: "\n").map {
            try JSONDecoder().decode([String].self, from: Data($0.utf8))
        }
    }

    private func mutationCalls(_ calls: [[String]]) -> [[String]] {
        calls.filter { !catalogReads.contains($0) }
    }

    private func rename(_ names: ChatTabNameLookup, confirm: Bool, old: String? = nil) async throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("tab-rename-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false)
        defer { try? FileManager.default.removeItem(at: root) }
        let calls = root.appendingPathComponent("calls.jsonl")
        let binary = root.appendingPathComponent("fake-commandem")
        let script = """
        #!/usr/bin/python3
        import json, sys
        with open(\(String(reflecting: calls.path)), 'a') as out:
            out.write(json.dumps(sys.argv[1:]) + '\\n')
        args = sys.argv[1:]
        if args == ['agents','Harbor','--json']:
            print(json.dumps([{'definitions':[]}]))
        elif args == ['agents','--templates','--json']:
            print(json.dumps({'templates':[]}))
        elif args == ['announce','name','ensure','Harbor','codex','Harbor','--json']:
            print(json.dumps({'schema_version':1,'binding':{'name':'harbor-codex','project':'Harbor','preference_key':'Harbor'}}))
        elif args == ['announce','name','rename',\(String(reflecting: old ?? "harbor-codex")),'harbor-work']:
            print('renamed')
        else:
            sys.exit(7)
        """
        try script.write(to: binary, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: binary.path)
        let bar = ChatTabBarView()
        let unavailable = names == .unavailable
        let shown = unavailable ? nil : expectation(description: "name editor shown")
        let completed = (confirm || unavailable) ? expectation(description: "rename result") : nil
        bar.apply(items: [.init(id: 0, title: "Codex", agent: "codex", busy: false)], selected: 0,
            paneKey: "Harbor", accent: .systemPurple, style: .glass, dark: false, canStartDrag: false,
            onSelect: { _ in }, onClose: { _ in }, closable: { _ in false }, onMove: nil,
            onMoveToOtherPane: nil, moveAction: { _, _ in nil },
            tabNameLookup: { _ in names },
            tabNameIdentity: { _ in [Data("Harbor".utf8), Data("Harbor".utf8), Data([1]), Data(binary.path.utf8)] },
            nameCopyFeedback: { feedback in
                XCTAssertTrue(unavailable ? feedback.contains("unavailable") : feedback == "Renamed to @harbor-work", feedback)
                if let completed { completed.fulfill() }
                else { XCTFail("Cancel must not produce a rename result") }
            })
        let window = NSWindow(contentRect: .init(x: -10000, y: -10000, width: 640, height: 40),
            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = bar
        defer { window.contentView = nil; window.close() }
        bar.layoutSubtreeIfNeeded()
        bar.nameEditorForTesting = { alert, host, reply in
            XCTAssertTrue(host === window)
            XCTAssertEqual(alert.messageText, old.map { "Rename @" + $0 } ?? "Name this tab")
            let field = alert.accessoryView as? NSTextField
            XCTAssertEqual(field?.stringValue, old ?? "")
            do {
                XCTAssertTrue(try self.mutationCalls(self.recordedCalls(calls)).isEmpty,
                              "opening the editor permits catalog reads but must not mutate names")
            } catch { XCTFail("Rename fixture journal must decode: \(error)") }
            if old == nil, confirm,
               let directory = ProcessInfo.processInfo.environment["TAB_NAME_RENAME_RENDER_DIR"] {
                alert.layout()
                let content = try! XCTUnwrap(alert.window.contentView)
                content.layoutSubtreeIfNeeded()
                let bitmap = try! XCTUnwrap(content.bitmapImageRepForCachingDisplay(in: content.bounds))
                content.cacheDisplay(in: content.bounds, to: bitmap)
                let png = try! XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
                XCTAssertGreaterThan(png.count, 1000)
                XCTAssertFalse(alert.window.isVisible)
                try! png.write(to: URL(fileURLWithPath: directory).appendingPathComponent("name-this-tab.png"))
            }
            field?.stringValue = "harbor-work"
            guard let shown else { return XCTFail("Unavailable directory must not present an editor") }
            shown.fulfill()
            reply(confirm ? .alertFirstButtonReturn : .alertSecondButtonReturn)
        }
        let event = try XCTUnwrap(NSEvent.mouseEvent(with: .rightMouseDown, location: .zero,
            modifierFlags: [], timestamp: 0, windowNumber: 0, context: nil,
            eventNumber: 0, clickCount: 1, pressure: 1))
        let chip = try XCTUnwrap(bar.chipView(for: 0))
        let menu = try XCTUnwrap(chip.menu(for: event))
        let item = try XCTUnwrap(menu.items.first { $0.title == "Rename @name…" })
        let action = try XCTUnwrap(item.action)
        _ = (item.target as? NSObject)?.perform(action, with: item)
        if unavailable { await fulfillment(of: [completed].compactMap { $0 }, timeout: 3) }
        else {
            await fulfillment(of: (confirm ? [shown, completed] : [shown]).compactMap { $0 }, timeout: 8)
        }
        let actual = try recordedCalls(calls)
        // Cold catalogs issue this pair; a warm or already in-flight catalog may issue neither.
        // Neither case may add any other command or duplicate one of these read-only requests.
        for read in catalogReads {
            XCTAssertLessThanOrEqual(actual.filter { $0 == read }.count, 1)
        }
        if confirm && !unavailable {
            let expected = old == nil
                ? [["announce", "name", "ensure", "Harbor", "codex", "Harbor", "--json"],
                   ["announce", "name", "rename", "harbor-codex", "harbor-work"]]
                : [["announce", "name", "rename", old!, "harbor-work"]]
            XCTAssertEqual(mutationCalls(actual), expected,
                           "only the two exact Persona catalog reads may accompany the exact ordered rename argv")
        } else {
            XCTAssertEqual(mutationCalls(actual), [], "Cancel or unavailable names never allocate or rename")
        }
        XCTAssertFalse(window.isVisible)
        XCTAssertFalse(window.isKeyWindow)
    }
    func testOnlyTheExactCatalogReadTuplesAreSeparatedFromRenameMutations() {
        let ensure = ["announce", "name", "ensure", "Harbor", "codex", "Harbor", "--json"]
        let rename = ["announce", "name", "rename", "harbor-codex", "harbor-work"]
        let unknown = ["agents", "Harbor", "--json", "--unexpected"]
        let wrongProject = ["agents", "Elsewhere", "--json"]
        let warm = [ensure, rename]
        let cold = [catalogReads[0], ensure, catalogReads[1], rename]
        XCTAssertEqual(mutationCalls(warm), [ensure, rename])
        XCTAssertEqual(mutationCalls(cold), [ensure, rename])
        XCTAssertEqual(mutationCalls([unknown, wrongProject, ensure, rename]),
                       [unknown, wrongProject, ensure, rename],
                       "unknown or merely similar argv must remain visible and fail the exact rename contract")
        XCTAssertEqual(mutationCalls([catalogReads[0], catalogReads[1]]), [],
                       "a read-only menu refresh cannot be counted as a rename")
    }

    func testUnnamedTabOpensEditorAndSavesChosenName() async throws {
        try await rename(.available([]), confirm: true)
    }
    func testCancelOnUnnamedTabDoesNotAllocateOrRename() async throws {
        try await rename(.available([]), confirm: false)
    }
    func testExistingManualNameRenamesWithoutNewAllocation() async throws {
        try await rename(.available(["manual-name"]), confirm: true, old: "manual-name")
    }
    func testUnavailableDirectoryRefusesWithoutPromptOrMutation() async throws {
        try await rename(.unavailable, confirm: false)
    }
}
