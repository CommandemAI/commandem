import AppKit
import CodeEditTextView
import SwiftUI
import XCTest
@testable import CommandemMenuBar

// Opening a file "at a line" (a clicked file link or check finding) must land
// the caret on that line for ANY file, including a plain-text fallback file
// (an extension with no grammar). The jump goes through the editor's state
// binding and does not depend on the language.
@MainActor
final class EditorJumpToLineTests: XCTestCase {
    private struct Host: View {
        @State var text: String
        let url: URL
        @State var jump: Int?
        var body: some View {
            CommandemSourceEditor(text: $text, fileURL: url, jumpLine: $jump)
        }
    }

    private func mount(_ file: String, jump: Int?) throws -> (NSWindow, NSHostingView<AnyView>, UserDefaults, String) {
        let text = (1...120).map { "line \($0)" }.joined(separator: "\n")
        let suite = "editor-jump-test-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        _ = NSApplication.shared
        let root = Host(text: text, url: URL(fileURLWithPath: "/tmp/commandem-jump-fixture/\(file)"), jump: jump)
        let host = NSHostingView(rootView: AnyView(root.defaultAppStorage(defaults).frame(width: 600, height: 300)))
        host.frame = NSRect(x: 0, y: 0, width: 600, height: 300)
        let window = NSWindow(contentRect: NSRect(x: -20000, y: -20000, width: 600, height: 300),
                              styleMask: [.titled], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        window.setIsVisible(true)
        return (window, host, defaults, suite)
    }

    private func editor(in host: NSView) -> CodeEditTextView.TextView? {
        var pending: [NSView] = [host], count = 0
        while !pending.isEmpty, count < 1024 {
            let view = pending.removeFirst(); count += 1
            if let t = view as? CodeEditTextView.TextView { return t }
            pending.append(contentsOf: view.subviews)
        }
        return nil
    }

    private func wait(_ host: NSView, _ predicate: () -> Bool) -> Bool {
        let end = ProcessInfo.processInfo.systemUptime + 4
        repeat {
            host.layoutSubtreeIfNeeded()
            if predicate() { return true }
            RunLoop.main.run(until: Date().addingTimeInterval(0.01))
        } while ProcessInfo.processInfo.systemUptime < end
        return predicate()
    }

    private func caretOffset(_ e: CodeEditTextView.TextView) -> Int? {
        e.selectionManager.textSelections.first?.range.location
    }

    /// UTF-16 offset of the start of 1-based `line` in the fixture text.
    private func offset(ofLine line: Int) -> Int {
        (1..<line).reduce(0) { $0 + "line \($1)\n".utf16.count }
    }

    func testPlainFallbackFileLandsOnTheRequestedLine() throws {
        let (window, host, defaults, suite) = try mount("notes.xyz", jump: 100)  // unknown extension: plain text
        defer { window.orderOut(nil); window.contentView = nil; defaults.removePersistentDomain(forName: suite) }
        XCTAssertTrue(wait(host) { editor(in: host).flatMap(caretOffset) == offset(ofLine: 100) },
                      "caret did not land on line 100 of a plain-text file")
        // And the caret line is inside the visible rect (line 100 of 120 is far below the first screen).
        let e = try XCTUnwrap(editor(in: host))
        let scroll = try XCTUnwrap(e.enclosingScrollView)
        let caret = try XCTUnwrap(e.layoutManager.rectForOffset(offset(ofLine: 100)))
        XCTAssertTrue(wait(host) { scroll.contentView.bounds.contains(CGPoint(x: caret.minX, y: caret.midY)) },
                      "line 100 not in the visible rect (clip \(scroll.contentView.bounds), caret \(caret))")
    }

    func testHighlightedLanguageLandsOnTheRequestedLine() throws {
        let (window, host, defaults, suite) = try mount("data.json", jump: 100)
        defer { window.orderOut(nil); window.contentView = nil; defaults.removePersistentDomain(forName: suite) }
        XCTAssertTrue(wait(host) { editor(in: host).flatMap(caretOffset) == offset(ofLine: 100) })
    }

    func testWithoutAJumpTheCaretStaysAtTheTop() throws {
        // Control: the assertions above can fail.
        let (window, host, defaults, suite) = try mount("notes.xyz", jump: nil)
        defer { window.orderOut(nil); window.contentView = nil; defaults.removePersistentDomain(forName: suite) }
        XCTAssertTrue(wait(host) { editor(in: host) != nil })
        _ = wait(host) { false }  // let any (unwanted) jump happen
        XCTAssertNotEqual(editor(in: host).flatMap(caretOffset), offset(ofLine: 100))
    }

    func testAThemeChangeAfterTheUserScrollsAwayDoesNotJumpBack() throws {
        let (window, host, defaults, suite) = try mount("notes.xyz", jump: 100)
        defer { window.orderOut(nil); window.contentView = nil; defaults.removePersistentDomain(forName: suite) }
        XCTAssertTrue(wait(host) { editor(in: host) != nil }, "editor never mounted")
        let e = try XCTUnwrap(editor(in: host))
        let scroll = try XCTUnwrap(e.enclosingScrollView)
        XCTAssertTrue(wait(host) { scroll.contentView.bounds.origin.y > 500 })
        _ = wait(host) { false }  // let the settle passes finish
        // The user scrolls to the top.
        scroll.contentView.scroll(to: .zero)
        scroll.reflectScrolledClipView(scroll.contentView)
        // An outside update: a theme/accent change re-renders the editor.
        defaults.set("teal", forKey: ThemePrefs.accentKey)
        defaults.set("dark", forKey: ThemePrefs.modeKey)
        _ = wait(host) { false }
        XCTAssertEqual(scroll.contentView.bounds.origin.y, 0, accuracy: 1,
                       "a refresh re-applied an old jump request")
    }

    func testTheViewDoesNotFlickerBackAfterReachingTheTarget() throws {
        let (window, host, defaults, suite) = try mount("notes.xyz", jump: 100)
        defer { window.orderOut(nil); window.contentView = nil; defaults.removePersistentDomain(forName: suite) }
        XCTAssertTrue(wait(host) { editor(in: host) != nil }, "editor never mounted")
        let e = try XCTUnwrap(editor(in: host))
        let scroll = try XCTUnwrap(e.enclosingScrollView)
        XCTAssertTrue(wait(host) { scroll.contentView.bounds.origin.y > 500 })
        // From the first moment at the target, for two seconds (through the settle passes and the
        // binding consumption), the offset must never fall back toward the top.
        var lowest = scroll.contentView.bounds.origin.y
        let end = ProcessInfo.processInfo.systemUptime + 2
        while ProcessInfo.processInfo.systemUptime < end {
            host.layoutSubtreeIfNeeded()
            lowest = min(lowest, scroll.contentView.bounds.origin.y)
            RunLoop.main.run(until: Date().addingTimeInterval(0.002))
        }
        XCTAssertGreaterThan(lowest, 500, "the view snapped back toward the top (lowest offset \(lowest))")
    }
}
