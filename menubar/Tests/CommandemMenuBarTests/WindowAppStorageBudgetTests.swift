import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// A BUDGET on how many @AppStorage properties the window view may hold.
///
/// @AppStorage observes UserDefaults' GLOBAL didChangeNotification, so a write
/// to ANY key invalidates EVERY @AppStorage property in a view. That makes
/// each one in CommandemWindowView -- the app's most expensive body (sidebar
/// List, both pane hosts' key computations, ~6 Pickers, 7 Menus) -- a
/// subscription to every pref write in the entire app.
///
/// 2026-08-19 showed what that costs: a per-chat read bookmark
/// (`commandem.chatLastRead.<p>`) restamped on every streamed message was
/// re-rendering the whole window at ~1.4/s, and coalescing it halved window
/// body evals (367 -> ~184 per 45s soak). That fixed the WRITER; the
/// STRUCTURE is untouched, so the next frequent writer costs the same again
/// and nothing goes red when someone adds one.
///
/// This is the interim guard until the window stops reading defaults directly
/// (a settings holder that publishes per key). It cannot stop a bad writer --
/// only make the exposure's GROWTH visible, which is the half a test can hold.
/// Reducing the count is always fine; raising it is a deliberate decision that
/// should be made in the open, with this comment read first.
final class WindowAppStorageBudgetTests: XCTestCase {

    /// Counted from the source rather than by reflection: @AppStorage is a
    /// property WRAPPER, so a Mirror over an instance would need the view
    /// constructed (it needs a live model) and would still report the wrapper's
    /// storage type rather than a stable name. The declaration count is the
    /// thing being budgeted anyway.
    func testWindowViewAppStorageCountStaysWithinBudget() throws {
        let src = try Self.windowSource()
        let count = src.components(separatedBy: "@AppStorage").count - 1
        // The budget is TODAY'S count, deliberately: this is a ratchet, not a
        // target. It exists to make growth a conversation.
        XCTAssertLessThanOrEqual(count, 25,
            "CommandemWindowView gained an @AppStorage property (now \(count)). Each one "
            + "subscribes the app's most expensive body to EVERY defaults write in the "
            + "app -- see this file's doc and the 2026-08-19 chatLastRead incident. If "
            + "this is intentional, raise the budget in the same commit and say why.")
    }

    /// The paired half: the incident was a WRITE on a per-message path. A test
    /// cannot see future writers, but it can pin that the one we found stays
    /// coalesced -- ChatLastRead.set must not write through on every call.
    func testTheKnownHotWriterIsStillCoalesced() throws {
        let src = try Self.source(named: "ChatPrefs.swift")
        let range = try XCTUnwrap(src.range(of: "enum ChatLastRead"))
        let body = String(src[range.lowerBound...].prefix(2500))
        XCTAssertTrue(body.contains("flushInterval"),
                      "ChatLastRead lost its coalescing -- a streaming chat will re-render "
                      + "the whole window on every message again")
    }

    // MARK: - source access

    private static func windowSource() throws -> String {
        let src = try source(named: "CommandemWindow.swift")
        let start = try XCTUnwrap(src.range(of: "struct CommandemWindowView: View {"))
        // Bounded at the body, so a sibling view later in the file cannot
        // inflate or deflate the count being budgeted.
        let end = try XCTUnwrap(src.range(of: "    var body: some View {",
                                          range: start.upperBound..<src.endIndex))
        return String(src[start.upperBound..<end.lowerBound])
    }

    private static func source(named: String) throws -> String {
        // #filePath is this test file; the sources sit alongside the tests in
        // the package, so walk up to the package root and back down. Keeps the
        // test hermetic (no bundle resources, no absolute paths).
        let here = URL(fileURLWithPath: #filePath)          // .../Tests/CommandemMenuBarTests/X.swift
        let root = here.deletingLastPathComponent()          // CommandemMenuBarTests
            .deletingLastPathComponent()                     // Tests
            .deletingLastPathComponent()                     // menubar
        let f = root.appendingPathComponent("Sources/CommandemMenuBar/\(named)")
        return try String(contentsOf: f, encoding: .utf8)
    }
}
