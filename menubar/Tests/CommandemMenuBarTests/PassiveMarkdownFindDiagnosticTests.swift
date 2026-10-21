import AppKit
import XCTest
@testable import CommandemMenuBar

/// Keeps callback delivery separate from AX discovery of the local field.
@MainActor
final class PassiveMarkdownFindDiagnosticTests: PassiveMarkdownRouteFixture {
    func testMountedFindCallbackAndNativeFieldObservation() throws {
        let mounted = try mount(retainedProjectPresent: true)
        XCTAssertTrue(witness(in: mounted.window) { $0.text.contains(mounted.retainedSentinel) })
        let document = try XCTUnwrap(observe(mounted.window).textViews.first {
            $0.accessibilityIdentifier() == "markdown.document"
        } as? PaneTextDocument.DocumentTextView)
        let original = try XCTUnwrap(document.localFind, "Find callback must be installed on the actual text view")
        var calls = 0
        document.localFind = { calls += 1; original() }
        let item = NSMenuItem(title: "Find", action: nil, keyEquivalent: "")
        item.tag = Int(NSFindPanelAction.showFindPanel.rawValue)
        document.performFindPanelAction(item)
        XCTAssertEqual(calls, 1, "selector must reach the installed callback exactly once")
        func hasPlaceholder() -> Bool {
            var stack = mounted.window.contentView.map { [$0] } ?? []
            while let view = stack.popLast() {
                if let field = view as? NSTextField, field.placeholderString == "Find in document" { return true }
                stack.append(contentsOf: view.subviews)
            }
            return false
        }
        let found = witnessLayout(in: mounted.window) {
            hasPlaceholder() || observe(mounted.window).identifiers.contains("markdown.find.query")
        }
        let idFound = observe(mounted.window).identifiers.contains("markdown.find.query")
        print("markdown_find_diagnostic callback_calls=\(calls) native_placeholder=\(hasPlaceholder()) ax_query_id=\(idFound) document_still_mounted=\(document.window === mounted.window)")
        XCTAssertTrue(found, "local Find must produce a native field or its accessibility identity")
        XCTAssertFalse(document.enclosingScrollView?.isFindBarVisible ?? false)
    }
    func testLocalCommandFRejectsOtherWindowsFocusAndModifiers() throws {
        let mounted = try mount(retainedProjectPresent: true)
        XCTAssertTrue(witness(in: mounted.window) { $0.text.contains(mounted.retainedSentinel) })
        let document = try XCTUnwrap(observe(mounted.window).textViews.first {
            $0.accessibilityIdentifier() == "markdown.document"
        } as? PaneTextDocument.DocumentTextView)
        var calls = 0
        document.localFind = { calls += 1 }
        XCTAssertTrue(mounted.window.makeFirstResponder(document))
        XCTAssertTrue(mounted.window.firstResponder === document)
        func event(_ modifiers: NSEvent.ModifierFlags, windowNumber: Int) throws -> NSEvent {
            try XCTUnwrap(NSEvent.keyEvent(with: .keyDown, location: .zero,
                modifierFlags: modifiers, timestamp: ProcessInfo.processInfo.systemUptime,
                windowNumber: windowNumber, context: nil, characters: "f",
                charactersIgnoringModifiers: "f", isARepeat: false, keyCode: 3))
        }
        let wrongWindow = try event(.command, windowNumber: 0)
        XCTAssertNotEqual(wrongWindow.windowNumber, mounted.window.windowNumber)
        XCTAssertFalse(document.performKeyEquivalent(with: wrongWindow))
        XCTAssertEqual(calls, 0)
        let otherModifiers: [NSEvent.ModifierFlags] = [.control, .option, [.command, .shift], [.command, .option]]
        for modifiers in otherModifiers {
            _ = document.performKeyEquivalent(with: try event(modifiers, windowNumber: mounted.window.windowNumber))
            XCTAssertEqual(calls, 0, "other native shortcuts must not call this document's local Find")
        }
        XCTAssertTrue(mounted.window.makeFirstResponder(nil))
        XCTAssertFalse(mounted.window.firstResponder === document)
        XCTAssertFalse(document.performKeyEquivalent(with: try event(.command, windowNumber: mounted.window.windowNumber)))
        XCTAssertEqual(calls, 0)
        XCTAssertTrue(mounted.window.makeFirstResponder(document))
        XCTAssertTrue(document.performKeyEquivalent(with: try event(.command, windowNumber: mounted.window.windowNumber)))
        XCTAssertEqual(calls, 1)
        XCTAssertFalse(document.enclosingScrollView?.isFindBarVisible ?? false)
    }

}
