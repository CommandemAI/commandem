import AppKit
import CodeEditTextView
import Combine
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class SettingsRawEditorFocusPrototypeTests: XCTestCase {
    @MainActor
    private final class Draft: ObservableObject {
        @Published var text = "lang = \"en\"\n"
        var ends = 0
    }
    private struct Content: View {
        @ObservedObject var draft: Draft
        let tracked: Bool
        var body: some View {
            CommandemSourceEditor(text: $draft.text, languageHint: "toml",
                                  onEditingEnded: tracked ? { draft.ends += 1 } : nil)
        }
    }
    private final class OwnedFocusButton: NSButton {
        override var acceptsFirstResponder: Bool { true }
    }
    @MainActor
    private final class Fixture {
        let draft: Draft
        let window: NSWindow
        let host: NSHostingView<AnyView>
        let button: OwnedFocusButton
        let defaults: UserDefaults
        let suite: String
        init(tracked: Bool) throws {
            let env = ProcessInfo.processInfo.environment
            guard let rawRoot = env["COMMANDEM_S3B_SETTINGS_PRIVATE_ROOT"] else {
                throw XCTSkip("explicit private S3b focus prototype opt-in required")
            }
            let root = URL(fileURLWithPath: rawRoot).resolvingSymlinksInPath().standardizedFileURL
            let home = root.appendingPathComponent("home").resolvingSymlinksInPath().standardizedFileURL
            guard URL(fileURLWithPath: NSHomeDirectory()).resolvingSymlinksInPath().standardizedFileURL == home,
                  env["HOME"].map({ URL(fileURLWithPath: $0).resolvingSymlinksInPath().standardizedFileURL }) == home,
                  env["CFFIXED_USER_HOME"].map({ URL(fileURLWithPath: $0).resolvingSymlinksInPath().standardizedFileURL }) == home,
                  try String(contentsOf: root.appendingPathComponent("S3B_PRIVATE_HOME_ADMISSION"), encoding: .utf8)
                    == "synthetic-raw-settings-only\n" else {
                throw XCTSkip("private Foundation home/marker not admitted")
            }
            let draft = Draft()
            self.draft = draft
            let suite = "commandem-raw-editor-focus-" + UUID().uuidString
            self.suite = suite
            let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
            self.defaults = defaults
            _ = NSApplication.shared
            let host = NSHostingView(rootView: AnyView(Content(draft: draft, tracked: tracked).defaultAppStorage(defaults)))
            self.host = host
            let button = OwnedFocusButton(title: "Owned focus target", target: nil, action: nil)
            self.button = button
            let container = NSView(frame: NSRect(x: 0, y: 0, width: 720, height: 620))
            host.frame = NSRect(x: 0, y: 50, width: 720, height: 570)
            button.frame = NSRect(x: 20, y: 10, width: 200, height: 30)
            container.addSubview(host)
            container.addSubview(button)
            let window = NSWindow(contentRect: NSRect(x: -20000, y: -20000, width: 720, height: 620),
                                  styleMask: [.titled], backing: .buffered, defer: false)
            self.window = window
            window.isReleasedWhenClosed = false
            window.contentView = container
            window.setIsVisible(true)
        }
        func nativeEditor() -> CodeEditTextView.TextView? {
            var pending: [NSView] = [host]
            var candidates: [CodeEditTextView.TextView] = []
            var count = 0
            while !pending.isEmpty, count < 512 {
                let view = pending.removeFirst(); count += 1
                if let editor = view as? CodeEditTextView.TextView { candidates.append(editor) }
                pending.append(contentsOf: view.subviews)
            }
            guard pending.isEmpty, candidates.count == 1 else { return nil }
            return candidates[0]
        }
        func wait(_ predicate: () -> Bool, seconds: TimeInterval) -> Bool {
            let end = ProcessInfo.processInfo.systemUptime + seconds
            repeat {
                host.layoutSubtreeIfNeeded()
                if predicate() { return true }
                RunLoop.main.run(until: Date().addingTimeInterval(0.005))
            } while ProcessInfo.processInfo.systemUptime < end
            return predicate()
        }
        func admitNativeFocus() throws -> CodeEditTextView.TextView {
            guard wait({ self.nativeEditor()?.string == self.draft.text }, seconds: 3),
                  let editor = nativeEditor(), window.makeFirstResponder(editor),
                  wait({ self.window.firstResponder === editor }, seconds: 0.2) else {
                throw NSError(domain: "INSTRUMENT_INVALID_NATIVE_FOCUS", code: 1)
            }
            // Admit propagation without inventing a longer blur timeout.
            _ = wait({ false }, seconds: 0.2)
            XCTAssertEqual(draft.ends, 0)
            return editor
        }
        func close() {
            window.makeFirstResponder(nil)
            window.orderOut(nil)
            window.contentView = nil
            window.close()
            defaults.removePersistentDomain(forName: suite)
        }
    }

    func testRealNativeFocusToOwnedButtonDeliversOneBlurWithin200ms() throws {
        let f = try Fixture(tracked: true); defer { f.close() }
        _ = try f.admitNativeFocus()
        guard f.window.makeFirstResponder(f.button), f.window.firstResponder === f.button else {
            throw NSError(domain: "INSTRUMENT_INVALID_OWNED_BUTTON_FOCUS", code: 1)
        }
        XCTAssertTrue(f.wait({ f.draft.ends == 1 }, seconds: 0.2),
                      "BLUR_PROTOTYPE_UNPROVEN: native CodeEdit focus did not deliver callback")
        XCTAssertEqual(f.draft.ends, 1)
    }

    func testActualTypingKeepsNativeIdentityAndDoesNotEndEditing() throws {
        let f = try Fixture(tracked: true); defer { f.close() }
        let editor = try f.admitNativeFocus()
        let next = "lang = \"fr\"\n"
        editor.insertText(next, replacementRange: NSRange(location: 0, length: editor.string.utf16.count))
        XCTAssertTrue(f.wait({ editor.string == next && f.draft.text == next }, seconds: 0.2))
        XCTAssertTrue(f.nativeEditor() === editor)
        XCTAssertTrue(f.window.firstResponder === editor)
        XCTAssertEqual(f.draft.ends, 0)
    }

    func testDefaultNilCallbackPreservesNativeInputAndIdentity() throws {
        let f = try Fixture(tracked: false); defer { f.close() }
        let editor = try f.admitNativeFocus()
        let next = "lang = \"fr\"\n"
        editor.insertText(next, replacementRange: NSRange(location: 0, length: editor.string.utf16.count))
        XCTAssertTrue(f.wait({ editor.string == next && f.draft.text == next }, seconds: 0.2))
        XCTAssertTrue(f.nativeEditor() === editor)
        guard f.window.makeFirstResponder(f.button), f.window.firstResponder === f.button else {
            throw NSError(domain: "INSTRUMENT_INVALID_OWNED_BUTTON_FOCUS", code: 1)
        }
        _ = f.wait({ false }, seconds: 0.2)
        XCTAssertEqual(f.draft.ends, 0)
        XCTAssertTrue(f.nativeEditor() === editor)
    }
}
