import AppKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

final class SettingsSnippetPersistenceBaselineTests: XCTestCase {
    @MainActor
    func testActualSnippetTextDoesNotPublishBeforeDebounceWindow() throws {
        let fixture = try Fixture()
        defer { fixture.close() }
        var publishedTitle: NSTextField?
        guard fixture.eventually({ publishedTitle = fixture.titleField(); return publishedTitle != nil }) else {
            XCTFail("INSTRUMENT_INVALID: native Title field unavailable before edit clock")
            return
        }
        let title = try XCTUnwrap(publishedTitle, "INSTRUMENT_INVALID: admitted Title field disappeared")
        let initial = PromptSnippetStore.load()
        guard initial == fixture.seed else { XCTFail("INSTRUMENT_INVALID: synthetic initial rows unavailable"); return }
        let started = ProcessInfo.processInfo.systemUptime
        try fixture.edit(title, text: "Synthetic alpha")
        fixture.pump(seconds: 0.08)
        let afterA = PromptSnippetStore.load()
        try fixture.edit(title, text: "Synthetic beta")
        fixture.pump(seconds: 0.08)
        let afterB = PromptSnippetStore.load()
        let earlyElapsed = ProcessInfo.processInfo.systemUptime - started
        guard earlyElapsed < 0.4 else {
            XCTFail("INSTRUMENT_INVALID: early observation exceeded the preregistered400ms window")
            return
        }
        fixture.window.makeFirstResponder(nil)
        guard fixture.eventually({ PromptSnippetStore.load().first?.title == "Synthetic beta" }) else {
            XCTFail("INSTRUMENT_INVALID: final native edit did not reach actual store")
            return
        }
        let final = PromptSnippetStore.load()
        guard final.count == 2, final[0].id == fixture.seed[0].id,
              final[0].body == fixture.seed[0].body, final[1] == fixture.seed[1] else {
            XCTFail("INSTRUMENT_INVALID: text observer changed another snippet/field")
            return
        }
        print("S1_SNIPPET_EARLY_PUBLICATION first_changed=\(afterA != initial) second_changed=\(afterB != initial) final_binding_delivered=true")
        XCTAssertTrue(afterA == initial, "PERSISTENCE_EARLY_PUBLICATION: actual snippet JSON changed during first in-window edit")
        XCTAssertTrue(afterB == initial, "PERSISTENCE_EARLY_PUBLICATION: actual snippet JSON changed during second in-window edit")
    }

    @MainActor
    func testActualSnippetAddPublishesWithoutSaveAction() throws {
        let fixture = try Fixture()
        defer { fixture.close() }
        // Candidate-only existing action/controller seam. Native Add button
        // visibility belongs to the separate actual component snapshot.
        fixture.persistence.add()
        print("S1_SNIPPET_ADD_CONTROLLER_SEAM invoked_once=true native_button_dispatch=false")
        let published = fixture.eventually({ PromptSnippetStore.load().count == 3 })
        XCTAssertTrue(published, "S1_SNIPPET_ADD_MISSING: delivered controller Add did not publish one row")
        guard published else { return }
        let rows = PromptSnippetStore.load()
        XCTAssertTrue(Array(rows.prefix(2)) == fixture.seed)
        XCTAssertTrue(rows[2].title == "New snippet")
        XCTAssertTrue(rows[2].body.isEmpty)
        XCTAssertFalse(rows[2].id.isEmpty)
        XCTAssertEqual(Set(rows.map(\.id)).count, 3)
    }

    @MainActor
    private final class Fixture {
        let seed: [PromptSnippet]
        let window: NSWindow
        let persistence: PromptSnippetPersistence
        let host: NSHostingView<PromptSnippetsSettingsSection>

        init() throws {
            let initial = [PromptSnippet(id: "synthetic-snippet-one", title: "Synthetic first", body: "Synthetic local fragment"),
                           PromptSnippet(id: "synthetic-snippet-two", title: "Synthetic second", body: "Synthetic second fragment")]
            let env = ProcessInfo.processInfo.environment
            guard let rawRoot = env["COMMANDEM_S1_AUTOSAVE_PRIVATE_ROOT"] else {
                throw XCTSkip("opt-in private S1 native binding sample; root launcher admission required")
            }
            let root = URL(fileURLWithPath: rawRoot, isDirectory: true).resolvingSymlinksInPath().standardizedFileURL
            let expectedHome = root.appendingPathComponent("home", isDirectory: true).path
            func physical(_ value: String?) -> String? {
                guard let value else { return nil }
                return URL(fileURLWithPath: value, isDirectory: true).resolvingSymlinksInPath().standardizedFileURL.path
            }
            guard rawRoot.hasPrefix("/"), physical(env["HOME"]) == expectedHome,
                  physical(env["CFFIXED_USER_HOME"]) == expectedHome,
                  physical(NSHomeDirectory()) == expectedHome else {
                throw NSError(domain: "INSTRUMENT_INVALID_S1_PRIVATE_HOME", code: 1)
            }
            func privateEntry(_ url: URL, kind: mode_t, mode: mode_t) -> Bool {
                var metadata = stat()
                let admitted = url.withUnsafeFileSystemRepresentation { path -> Bool in
                    guard let path else { return false }
                    return lstat(path, &metadata) == 0
                }
                return admitted && metadata.st_uid == geteuid() &&
                    metadata.st_mode & mode_t(S_IFMT) == kind && metadata.st_mode & 0o777 == mode
            }
            guard privateEntry(root, kind: mode_t(S_IFDIR), mode: 0o700),
                  privateEntry(URL(fileURLWithPath: expectedHome), kind: mode_t(S_IFDIR), mode: 0o700) else {
                throw NSError(domain: "INSTRUMENT_INVALID_S1_PRIVATE_DIRECTORY", code: 1)
            }
            let marker = root.appendingPathComponent("S1_PRIVATE_HOME_ADMISSION")
            guard privateEntry(marker, kind: mode_t(S_IFREG), mode: 0o600),
                  try String(contentsOf: marker, encoding: .utf8).trimmingCharacters(in: .whitespacesAndNewlines) == "synthetic-settings-autosave-only" else {
                throw NSError(domain: "INSTRUMENT_INVALID_S1_PRIVATE_MARKER", code: 1)
            }
            guard UserDefaults.standard.object(forKey: PromptSnippetStore.key) == nil else {
                throw NSError(domain: "INSTRUMENT_INVALID_S1_NONEMPTY_PRIVATE_STORE", code: 1)
            }
            PromptSnippetStore.save(initial)
            guard PromptSnippetStore.load() == initial else {
                UserDefaults.standard.removeObject(forKey: PromptSnippetStore.key)
                throw NSError(domain: "INSTRUMENT_INVALID_S1_SEED", code: 1)
            }
            _ = NSApplication.shared
            seed = initial
            let ownedPersistence = PromptSnippetPersistence()
            persistence = ownedPersistence
            host = NSHostingView(rootView: PromptSnippetsSettingsSection(persistence: ownedPersistence))
            window = NSWindow(contentRect: NSRect(x: -20000, y: -20000, width: 680, height: 720),
                              styleMask: [.titled], backing: .buffered, defer: false)
            host.frame = NSRect(x: 0, y: 0, width: 680, height: 720)
            window.isReleasedWhenClosed = false
            window.contentView = host
            window.initialFirstResponder = nil
            window.setIsVisible(true)
            window.makeFirstResponder(nil)
            host.layoutSubtreeIfNeeded()
        }

        func views(_ root: NSView) -> [NSView] { [root] + root.subviews.flatMap(views) }
        func titleField() -> NSTextField? {
            host.layoutSubtreeIfNeeded()
            return views(host).compactMap { $0 as? NSTextField }.first {
                $0.placeholderString == "Title" && $0.stringValue == seed[0].title && !$0.isHiddenOrHasHiddenAncestor
            }
        }
        func edit(_ field: NSTextField, text: String) throws {
            guard window.makeFirstResponder(field), let editor = field.currentEditor() as? NSTextView else {
                throw NSError(domain: "INSTRUMENT_INVALID_S1_FIELD_EDITOR", code: 1)
            }
            editor.insertText(text, replacementRange: NSRange(location: 0, length: editor.string.utf16.count))
            guard editor.string == text else { throw NSError(domain: "INSTRUMENT_INVALID_S1_EDIT_DELIVERY", code: 1) }
        }
        func pump(seconds: TimeInterval) {
            let end = ProcessInfo.processInfo.systemUptime + seconds
            repeat { RunLoop.main.run(until: Date().addingTimeInterval(0.002)) } while ProcessInfo.processInfo.systemUptime < end
            host.layoutSubtreeIfNeeded()
        }
        func eventually(_ predicate: () -> Bool) -> Bool {
            let end = ProcessInfo.processInfo.systemUptime + 5
            repeat {
                if predicate() { return true }
                RunLoop.main.run(until: Date().addingTimeInterval(0.01))
                host.layoutSubtreeIfNeeded()
            } while ProcessInfo.processInfo.systemUptime < end
            return predicate()
        }
        func close() {
            window.makeFirstResponder(nil)
            window.orderOut(nil)
            window.contentView = nil
            window.close()
            UserDefaults.standard.removeObject(forKey: PromptSnippetStore.key)
        }
    }
}
