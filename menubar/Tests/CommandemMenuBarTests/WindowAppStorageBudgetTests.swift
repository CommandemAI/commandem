import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// The main window must own no direct @AppStorage properties.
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
/// Mission 276 replaced the interim count budget with WindowPreferences, which
/// compares values before publishing. Direct wrappers here would restore the
/// global invalidation class, so the stable budget is zero.
final class WindowAppStorageBudgetTests: XCTestCase {

    /// Counted from the source rather than by reflection: @AppStorage is a
    /// property WRAPPER, so a Mirror over an instance would need the view
    /// constructed (it needs a live model) and would still report the wrapper's
    /// storage type rather than a stable name. The declaration count is the
    /// thing being budgeted anyway.
    func testWindowViewAppStorageCountStaysWithinBudget() throws {
        let src = try Self.windowSource()
        let count = src.split(separator: "\n").filter {
            $0.trimmingCharacters(in: .whitespaces).hasPrefix("@AppStorage")
        }.count
        XCTAssertEqual(count, 0,
            "CommandemWindowView regained \(count) direct @AppStorage declaration(s). "
            + "Route persisted window state through WindowPreferences so an unrelated "
            + "defaults write cannot invalidate the app's most expensive body.")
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
