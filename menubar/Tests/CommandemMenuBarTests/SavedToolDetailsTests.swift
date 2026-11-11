import AppKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class SavedToolDetailsTests: XCTestCase {
    private func message(_ index: Int, kind: String = "tool_output", body: String = "Owned synthetic output") -> CommandemChat.ChatMessage {
        var row = CommandemChat.ChatMessage(role: "history_activity", text: body, historical: true)
        row.historyActivityKind = kind; row.historyPartial = true
        row.sourceID = "owned-source-\(index)"; row.recordRevision = "owned-revision-\(index)"
        row.toolName = "owned_tool"
        if kind == "tool_call" { row.toolInput = body }
        return row
    }
    func testPageNavigationRetainsEverySourceIdentityAndClearsExcerpt() throws {
        let rows = (0..<400).map { message($0, kind: $0.isMultiple(of: 3) ? "thinking" : "tool_output", body: String(repeating: "Owned synthetic body ", count: 20)) }
        let fragment = try XCTUnwrap(SavedToolDetails.Fragment(messages: rows))
        XCTAssertEqual(fragment.allSourceIDs, rows.map(\.id))
        XCTAssertEqual(fragment.sourceRecordIDs, rows.map(\.sourceID))
        var state = SavedToolDetails.State(fragment: fragment)
        XCTAssertEqual(state.pageCount, 10); XCTAssertEqual(state.pageLabel, "Page 1 of 10")
        state.toggleExcerpt(fragment.records[80].id)
        XCTAssertNil(state.expandedID, "An off-page record cannot open an excerpt")
        var observed: [UUID] = []
        for page in 0..<10 {
            XCTAssertEqual(state.pageIndex, page); XCTAssertEqual(state.visibleRecords.count, 40)
            observed += state.visibleRecords.map(\.id)
            let first = try XCTUnwrap(state.visibleRecords.first)
            state.toggleExcerpt(first.id)
            XCTAssertEqual(state.expandedID, first.id)
            if page < 9 { state.movePage(1); XCTAssertNil(state.expandedID) }
        }
        XCTAssertEqual(observed, rows.map(\.id)); XCTAssertEqual(Set(observed).count, 400)
        state.movePage(1); XCTAssertEqual(state.pageIndex, 9)
        state.movePage(-100); XCTAssertEqual(state.pageIndex, 9)
        for _ in 0..<9 { state.movePage(-1) }
        state.movePage(-1); XCTAssertEqual(state.pageIndex, 0)
        XCTAssertEqual(state.visibleRecords.map(\.id), Array(rows.prefix(40)).map(\.id))
    }
    func testRefusesUnqualifiedDuplicateAndOverBudgetSnapshots() throws {
        let good = message(0)
        XCTAssertNotNil(SavedToolDetails.Fragment(messages: [good]))
        XCTAssertNil(SavedToolDetails.Fragment(messages: []))
        XCTAssertNil(SavedToolDetails.Fragment(messages: (0..<401).map { message($0) }))
        XCTAssertNil(SavedToolDetails.Fragment(messages: [good, good]))
        var duplicate = message(1); duplicate.sourceID = good.sourceID
        XCTAssertNil(SavedToolDetails.Fragment(messages: [good, duplicate]))
        var invalid = good; invalid.historical = false
        XCTAssertNil(SavedToolDetails.Fragment(messages: [invalid]))
        let conversation = CommandemChat.ChatMessage(role: "assistant", text: "Real conversation", historical: true)
        XCTAssertNil(SavedToolDetails.Fragment(messages: [conversation]))
        invalid = good; invalid.sourceID = ""
        XCTAssertNil(SavedToolDetails.Fragment(messages: [invalid]))
        invalid = good; invalid.historyActivityKind = "unknown"
        XCTAssertNil(SavedToolDetails.Fragment(messages: [invalid]))
        XCTAssertNil(SavedToolDetails.Fragment(messages: [message(0, body: String(repeating: "x", count: SavedToolDetails.retainedByteLimit + 1))]))
    }
    func testOneExcerptAndAllSummariesRemainWithinVisibleBudget() throws {
        let long = String(repeating: "é", count: 9_000)
        let fragment = try XCTUnwrap(SavedToolDetails.Fragment(messages: (0..<40).map { message($0, body: long) }))
        var state = SavedToolDetails.State(fragment: fragment)
        XCTAssertNil(state.expandedID); XCTAssertNil(state.visibleExcerpt)
        for record in state.visibleRecords {
            state.toggleExcerpt(record.id)
            XCTAssertEqual(state.expandedID, record.id)
            XCTAssertLessThanOrEqual(try XCTUnwrap(state.visibleExcerpt).utf8.count, 8_000)
            XCTAssertLessThanOrEqual(state.visibleBodyBytes, SavedToolDetails.visibleBodyByteLimit)
            XCTAssertTrue(record.excerptLimited)
            XCTAssertNotNil(state.visibleExcerpt?.data(using: .utf8))
        }
        let last = try XCTUnwrap(state.visibleRecords.last)
        state.toggleExcerpt(last.id); XCTAssertNil(state.visibleExcerpt)
        state.toggleExcerpt(UUID()); XCTAssertNil(state.expandedID)
    }
    func testEncryptedToolPayloadIsNeverAnExcerpt() throws {
        let token = "gAAAAA" + String(repeating: "Q", count: 180)
        let fragment = try XCTUnwrap(SavedToolDetails.Fragment(messages: [message(0, body: token), message(1, kind: "tool_call", body: token)]))
        var state = SavedToolDetails.State(fragment: fragment)
        for record in fragment.records {
            XCTAssertFalse(record.summary.contains(token)); XCTAssertNil(record.excerpt)
            state.toggleExcerpt(record.id); XCTAssertNil(state.visibleExcerpt)
        }
    }
    func testSnapshotCannotFollowLaterSourceMutation() throws {
        var row = message(0, body: "Owned original synthetic body")
        row.messageBodyTruncated = true; row.historyReportedError = true
        let fragment = try XCTUnwrap(SavedToolDetails.Fragment(messages: [row]))
        row.text = "LATER SOURCE VALUE"; row.sourceID = "changed"
        XCTAssertEqual(fragment.sourceRecordIDs, ["owned-source-0"])
        XCTAssertFalse(fragment.records[0].summary.contains("LATER SOURCE VALUE"))
        XCTAssertTrue(fragment.records[0].sourceLimited); XCTAssertTrue(fragment.records[0].sourceReportsError)
        XCTAssertEqual(SavedToolDetails.State(fragment: fragment).pageLabel, "Page 1 of 1")
    }

    func testInitialRecordSelectsItsPageWithoutLosingTheRestOfThePart() throws {
        let rows = (0..<240).map { message($0, kind: $0.isMultiple(of: 2) ? "tool_call" : "thinking") }
        let fragment = try XCTUnwrap(SavedToolDetails.Fragment(messages: rows, initialRecordID: rows[201].id))
        let state = SavedToolDetails.State(fragment: fragment)
        XCTAssertEqual(state.pageIndex, 5); XCTAssertEqual(state.pageLabel, "Page 6 of 6")
        XCTAssertTrue(state.visibleRecords.contains { $0.id == rows[201].id })
        XCTAssertNil(state.expandedID, "Opening the relevant page never automatically dumps its body")
        XCTAssertEqual(fragment.allSourceIDs, rows.map(\.id))
        XCTAssertNil(SavedToolDetails.Fragment(messages: rows, initialRecordID: UUID()))
    }
    func testTextKitDocumentHasOnlyCurrentSnapshotExcerptLinksAndWholeTextBudget() throws {
        var rows = (0..<81).map { message($0, body: String(repeating: "é", count: 9_000)) }
        for index in rows.indices { rows[index].historyReportedError = true; rows[index].messageBodyTruncated = true }
        let fragment = try XCTUnwrap(SavedToolDetails.Fragment(messages: rows))
        var state = SavedToolDetails.State(fragment: fragment)
        let before = SavedToolDetails.document(state)
        XCTAssertEqual(before.string, state.documentText)
        var links: [URL] = []
        before.enumerateAttribute(.link, in: NSRange(location: 0, length: before.length)) { value, _, _ in
            if let url = value as? URL { links.append(url) }
        }
        XCTAssertEqual(links, state.visibleRecords.map { SavedToolDetails.excerptURL($0.id) })
        for record in state.visibleRecords {
            state.handleLink(SavedToolDetails.excerptURL(record.id))
            XCTAssertEqual(state.expandedID, record.id)
            XCTAssertLessThanOrEqual(state.visibleBodyBytes, 12_000)
            XCTAssertEqual(SavedToolDetails.document(state).string, state.documentText)
            let painted = state.documentText.utf8.count + state.chromeStrings.reduce(0) { $0 + $1.utf8.count }
            XCTAssertEqual(painted + SavedToolDetails.helpReserveBytes, state.visibleBodyBytes)
        }
        let old = try XCTUnwrap(links.first)
        state.movePage(1); XCTAssertNil(state.expandedID)
        state.handleLink(old); XCTAssertNil(state.expandedID, "A retained old-page link cannot open another page's source")
        state.handleLink(try XCTUnwrap(URL(string: "https://example.invalid/"))); XCTAssertNil(state.expandedID)
    }

    private struct Invalid: Error { let reason: String }
    private final class OwnedWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -12000, y: -12000), size: frameRect.size)
        }
    }
    private func posture(_ window: NSWindow) throws {
        let screens = NSScreen.screens.map(\.frame)
        let frame = window.frame
        guard !screens.isEmpty, screens[0].intersects(screens[0]),
              frame.origin.x.isFinite, frame.origin.y.isFinite, frame.width == 640, frame.height == 620,
              !screens.contains(where: { $0.intersects(frame) }),
              !window.isKeyWindow, !window.isMainWindow, !window.canBecomeKey, !window.canBecomeMain,
              window.attachedSheet == nil, (window.childWindows ?? []).isEmpty else {
            throw Invalid(reason: "Owned offscreen/nonkey/nonmain posture failed")
        }
    }
    private func render(_ view: AnyView, dark: Bool, expectedDocument: String? = nil) async throws -> (png: Data, pixels: Data) {
        _ = NSApplication.shared
        var mounted = false
        let host = NSHostingView(rootView: AnyView(view
            .frame(width: 640, height: 620).background(Color(nsColor: .windowBackgroundColor))
            .environment(\.colorScheme, dark ? .dark : .light).onAppear { mounted = true }))
        host.frame = NSRect(x: 0, y: 0, width: 640, height: 620)
        let window = OwnedWindow(contentRect: NSRect(x: -12000, y: -12000, width: 640, height: 620),
                                 styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        window.contentView = host
        try posture(window) // Guard actual geometry before making it visible.
        window.setIsVisible(true); try posture(window)
        let deadline = ProcessInfo.processInfo.systemUptime + 2
        var previous: Data?
        repeat {
            try posture(window); host.layoutSubtreeIfNeeded()
            let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
            host.cacheDisplay(in: host.bounds, to: bitmap)
            try posture(window)
            let pixels = Data(bytes: try XCTUnwrap(bitmap.bitmapData), count: bitmap.bytesPerRow * bitmap.pixelsHigh)
            var documentReady = expectedDocument == nil
            if let expectedDocument {
                // Native owned subviews only: confirm the installed TextKit
                // document, with no AX/global-window search or user input.
                var pending: [NSView] = [host], seen = Set<ObjectIdentifier>()
                var documents: [NSTextView] = [], scrolls = 0, edges = 0
                while let view = pending.popLast() {
                    guard seen.insert(ObjectIdentifier(view)).inserted else { continue }
                    guard seen.count <= 512, edges + view.subviews.count <= 1024,
                          view.window === window else { throw Invalid(reason: "Owned native render subtree bound") }
                    if let text = view as? NSTextView { documents.append(text) }
                    if view is NSScrollView { scrolls += 1 }
                    edges += view.subviews.count; pending += view.subviews
                }
                documentReady = documents.count == 1 && scrolls == 1 && documents[0].string == expectedDocument
                try posture(window)
            }
            if mounted, documentReady, pixels == previous {
                return (try XCTUnwrap(bitmap.representation(using: .png, properties: [:])), pixels)
            }
            previous = pixels
            await Task.yield()
        } while ProcessInfo.processInfo.systemUptime < deadline
        throw Invalid(reason: "Owned render did not mount and settle within2seconds")
    }
    private func writeExclusive(_ bytes: Data, to path: URL) throws {
        let descriptor = Darwin.open(path.path, O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW, mode_t(0o600))
        guard descriptor >= 0 else { throw Invalid(reason: "Refused existing or unsafe render output") }
        let handle = FileHandle(fileDescriptor: descriptor, closeOnDealloc: true)
        do { try handle.write(contentsOf: bytes); try handle.close() }
        catch { try? handle.close(); throw error }
    }
    func testOwnedOffscreenLightAndDarkRender() async throws {
        let environment: [String: String] = ProcessInfo.processInfo.environment
        guard let value = environment["COMMANDEM_SAVED_TOOL_DETAILS_RENDER_DIR"] else {
            throw XCTSkip("Explicit owned offscreen details render output only")
        }
        guard !value.isEmpty, value.hasPrefix("/") else { throw Invalid(reason: "Malformed render opt-in") }
        let output = URL(fileURLWithPath: value).resolvingSymlinksInPath()
        let temporary = URL(fileURLWithPath: NSTemporaryDirectory()).resolvingSymlinksInPath().path
        let scratch = URL(fileURLWithPath: "/tmp").resolvingSymlinksInPath().path
        let info = try FileManager.default.attributesOfItem(atPath: output.path)
        guard info[.type] as? FileAttributeType == .typeDirectory,
              (info[.ownerAccountID] as? NSNumber)?.uint32Value == getuid(),
              (info[.posixPermissions] as? NSNumber)?.intValue == 0o700,
              output.path.hasPrefix(temporary + "/") || output.path.hasPrefix(scratch + "/"),
              try FileManager.default.contentsOfDirectory(atPath: output.path).isEmpty else {
            throw Invalid(reason: "Render output must be fresh owned0700scratch")
        }
        let fragment = try XCTUnwrap(SavedToolDetails.Fragment(messages: (0..<81).map { message($0) }))
        for (name, dark) in [("light", false), ("dark", true)] {
            let flat = try await render(AnyView(Color(nsColor: .windowBackgroundColor)), dark: dark)
            let frame = try await render(AnyView(SavedToolDetailsView(fragment: fragment)), dark: dark,
                expectedDocument: SavedToolDetails.State(fragment: fragment).documentText)
            XCTAssertNotEqual(frame.pixels, flat.pixels, "Details must contain painted content beyond a flat background")
            try writeExclusive(frame.png, to: output.appendingPathComponent("saved-tool-details-" + name + ".png"))
            try writeExclusive(flat.png, to: output.appendingPathComponent("saved-tool-details-" + name + "-flat.png"))
        }
    }
}
