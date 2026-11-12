import AppKit
import Darwin
import Foundation
import Observation
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Native glue controls only: synthetic ChatEvent input and an owned /bin/cat
/// stdin sink. No provider, CLI, real approval, answer file, or owner window.
@MainActor
final class MCPConfirmationIntegrationTests: XCTestCase {
    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: frameRect.size)
        }
    }
    private final class Sink: @unchecked Sendable {
        private let lock = NSLock()
        private var bytes = Data()
        private var notified = false
        private var extraNotified = false
        let received: XCTestExpectation
        let extra: XCTestExpectation?
        let count: Int
        init(_ received: XCTestExpectation, count: Int = 1, extra: XCTestExpectation? = nil) {
            self.received = received; self.count = count; self.extra = extra
        }
        func append(_ data: Data) {
            let notifications = lock.withLock { () -> (Bool, Bool) in
                bytes.append(data.prefix(max(0, 65_537 - bytes.count)))
                let lines = bytes.filter { $0 == 0x0A }.count
                let first = !notified && lines >= count
                let more = !extraNotified && lines > count
                if first { notified = true }; if more { extraNotified = true }
                return (first, more)
            }
            if notifications.0 { received.fulfill() }
            if notifications.1 { extra?.fulfill() }
        }
        var data: Data { lock.withLock { bytes } }
        func objects() throws -> [[String: Any]] {
            guard data.count <= 65_536 else { throw CocoaError(.fileReadTooLarge) }
            return try data.split(separator: 0x0A).map {
                try XCTUnwrap(JSONSerialization.jsonObject(with: Data($0)) as? [String: Any])
            }
        }
    }
    @MainActor private final class Fixture {
        let chat = CommandemChat()
        let input = Pipe(), events = Pipe(), capture = Pipe()
        let process = Process()
        let exited = DispatchSemaphore(value: 0)
        let sink: Sink
        init(_ sink: Sink) throws {
            self.sink = sink
            process.executableURL = URL(fileURLWithPath: "/bin/cat")
            process.standardInput = input; process.standardOutput = capture
            process.standardError = FileHandle.nullDevice
            process.terminationHandler = { [exited] _ in exited.signal() }
            capture.fileHandleForReading.readabilityHandler = { [sink] handle in
                // The owned two-arm calibration showed read(upToCount:) waiting
                // for EOF on this live pipe. Like the real chat reader, consume
                // the bytes available now rather than waiting for a full buffer.
                var buffer = [UInt8](repeating: 0, count: 4096)
                let count = Darwin.read(handle.fileDescriptor, &buffer, buffer.count)
                if count > 0 { sink.append(Data(buffer.prefix(count))) }
                else if count == 0 || errno != EINTR { handle.readabilityHandler = nil }
            }
            try process.run()
            chat.adoptTransportProcess(process, inPipe: input, outPipe: events,
                project: "mcp-native-fixture", agent: "codex",
                transportDir: FileManager.default.temporaryDirectory.appendingPathComponent("mcp-no-dial-" + UUID().uuidString).path,
                transportGeneration: 1, commandemPath: nil)
            // adopt installs the real writer; event bytes below use the ordinary
            // handle/decode path. ChatProcessLedger uses its per-XCTest private file.
        }
        func close() {
            capture.fileHandleForReading.readabilityHandler = nil
            try? events.fileHandleForWriting.close()
            chat.stop()
            XCTAssertEqual(exited.wait(timeout: .now() + 2), .success, "Owned stdin sink must exit")
            try? capture.fileHandleForReading.close()
            try? capture.fileHandleForWriting.close()
            try? input.fileHandleForWriting.close()
        }
    }
    private func request(mode: String = "form", unsupported: String? = nil) -> MCPRequest {
        .init(serverName: "fixture-server", mode: mode, message: "Synthetic MCP request",
              url: mode == "url" ? "https://example.invalid/continue" : nil,
              fields: mode == "url" ? [] : [.init(name: "answer", type: "string", required: true)],
              unsupportedReason: unsupported)
    }
    private func event(_ r: MCPRequest, id: String = "fixture-confirm", historical: Bool = false) throws -> Data {
        let typed = try JSONSerialization.jsonObject(with: JSONEncoder().encode(r))
        return try JSONSerialization.data(withJSONObject: ["event": "confirm", "confirm_id": id,
            "tool": "MCP input", "tool_input": "", "elicitation": typed, "historical": historical])
    }
    private func resolved(_ id: String, historical: Bool = false) throws -> Data {
        try JSONSerialization.data(withJSONObject: ["event": "confirm_resolved", "confirm_id": id, "historical": historical])
    }

    func testRealDecoderAndHandlerKeepTypedMCPAndIgnoreHistoricalPrompts() throws {
        let r = request()
        let wire = try event(r)
        XCTAssertEqual(try JSONDecoder().decode(ChatEvent.self, from: wire).elicitation, r)
        let chat = CommandemChat(); defer { chat.stop() }
        chat.handle(try event(r, id: "past", historical: true))
        XCTAssertNil(chat.pendingConfirm)
        chat.handle(wire)
        XCTAssertEqual(chat.pendingConfirm?.elicitation, r)
        XCTAssertTrue(chat.messages.isEmpty, "Server form contents are not transcript rows")
        chat.handle(try resolved("other"))
        chat.handle(try resolved("fixture-confirm", historical: true))
        XCTAssertEqual(chat.pendingConfirm?.id, "fixture-confirm")
        chat.handle(try resolved("fixture-confirm"))
        XCTAssertNil(chat.pendingConfirm)
        let malformed = Data(#"{"event":"confirm","confirm_id":"bad","elicitation":{"server_name":"fixture","mode":"form","message":"Fixture","fields":"wrong"}}"#.utf8)
        XCTAssertThrowsError(try JSONDecoder().decode(ChatEvent.self, from: malformed))
        chat.handle(malformed)
        XCTAssertNil(chat.pendingConfirm, "Malformed typed input must never become a generic grant")
    }

    func testRealStdinCarriesPrimitiveContentOnceAndWaitsForResolution() async throws {
        let received = expectation(description: "actual decision line")
        let extra = expectation(description: "no duplicate decision"); extra.isInverted = true
        let sink = Sink(received, extra: extra), fixture = try Fixture(sink)
        defer { fixture.close() }
        var form = request()
        form.fields.append(.init(name: "flag", type: "boolean"))
        fixture.chat.handle(try event(form))
        fixture.chat.decideMCP("fixture-confirm", action: .allow,
                               content: ["answer": .string("synthetic"), "flag": .bool(false)])
        XCTAssertEqual(fixture.chat.pendingConfirm?.id, "fixture-confirm")
        XCTAssertEqual(fixture.chat.mcpSubmittingID, "fixture-confirm")
        fixture.chat.decideMCP("fixture-confirm", action: .deny, content: nil)
        await fulfillment(of: [received], timeout: 2)
        await fulfillment(of: [extra], timeout: 0.15)
        let line = try XCTUnwrap(sink.objects().first)
        XCTAssertEqual(Set(line.keys), ["confirm_id", "decision", "elicitation_content"])
        XCTAssertEqual(line["decision"] as? String, "allow")
        let content = try XCTUnwrap(line["elicitation_content"] as? [String: Any])
        XCTAssertEqual(content["answer"] as? String, "synthetic")
        XCTAssertEqual(content["flag"] as? Bool, false)
        XCTAssertNil(line["scope"]); XCTAssertNil(line["pattern"])
        XCTAssertTrue(fixture.chat.messages.isEmpty)
        fixture.chat.handle(try resolved("other"))
        XCTAssertNotNil(fixture.chat.pendingConfirm)
        fixture.chat.handle(try resolved("fixture-confirm"))
        XCTAssertNil(fixture.chat.pendingConfirm); XCTAssertNil(fixture.chat.mcpSubmittingID)
    }

    func testStaleGenericAndUnsupportedAllowCannotWinOverExplicitCancel() async throws {
        let received = expectation(description: "only explicit current cancel")
        let sink = Sink(received), fixture = try Fixture(sink); defer { fixture.close() }
        fixture.chat.handle(try event(request(), id: "old"))
        fixture.chat.handle(try event(request(unsupported: "Verification unavailable."), id: "current"))
        fixture.chat.decideMCP("old", action: .allow, content: ["answer": .string("stale")])
        fixture.chat.decide("current", allow: true, scope: "global", pattern: "*")
        fixture.chat.decideMCP("current", action: .allow, content: ["answer": .string("unsupported")])
        XCTAssertEqual(fixture.chat.pendingConfirm?.id, "current")
        XCTAssertNil(fixture.chat.mcpSubmittingID)
        fixture.chat.decideMCP("current", action: .cancel, content: ["answer": .string("must be discarded")])
        await fulfillment(of: [received], timeout: 2)
        let line = try XCTUnwrap(sink.objects().first)
        XCTAssertEqual(line["confirm_id"] as? String, "current")
        XCTAssertEqual(line["decision"] as? String, "cancel")
        XCTAssertTrue(line["elicitation_content"] is NSNull)
        XCTAssertNil(line["scope"]); XCTAssertNil(line["pattern"])
    }

    func testURLAllowForcesNullContentEvenForAnInternalCaller() async throws {
        let received = expectation(description: "URL acknowledgement")
        let sink = Sink(received), fixture = try Fixture(sink); defer { fixture.close() }
        fixture.chat.handle(try event(request(mode: "url")))
        fixture.chat.decideMCP("fixture-confirm", action: .allow, content: ["answer": .string("must not leave")])
        await fulfillment(of: [received], timeout: 2)
        let line = try XCTUnwrap(sink.objects().first)
        XCTAssertEqual(line["decision"] as? String, "allow")
        XCTAssertTrue(line["elicitation_content"] is NSNull)
        XCTAssertNotNil(fixture.chat.pendingConfirm)
    }

    func testWriteErrorKeepsPendingRequestAndReleasesModelSubmissionLatch() async throws {
        let unused = expectation(description: "closed stdin never carries an answer"); unused.isInverted = true
        let sink = Sink(unused), fixture = try Fixture(sink); defer { fixture.close() }
        fixture.chat.handle(try event(request()))
        try fixture.input.fileHandleForWriting.close()
        fixture.chat.decideMCP("fixture-confirm", action: .allow, content: ["answer": .string("synthetic")])
        let changed = expectation(description: "write failure releases latch")
        withObservationTracking { _ = fixture.chat.mcpSubmittingID } onChange: { changed.fulfill() }
        await fulfillment(of: [changed, unused], timeout: 2)
        XCTAssertNil(fixture.chat.mcpSubmittingID)
        XCTAssertNotNil(fixture.chat.pendingConfirm)
        XCTAssertEqual(fixture.chat.lastError, "MCP response could not be delivered. The request remains pending.")
        XCTAssertTrue(sink.data.isEmpty)
    }

    func testActualGateLeafMountsTypedActionsWithoutStandingGrantControls() throws {
        let chat = CommandemChat(); defer { chat.stop() }
        chat.handle(try event(request(unsupported: "Verification unavailable.")))
        _ = NSApplication.shared
        let host = NSHostingView(rootView: ChatGateLeaf(chat: chat).environment(\.accessibilityEnabled, true).background(Color(nsColor: .windowBackgroundColor)))
        host.frame = NSRect(x: 0, y: 0, width: 600, height: 600)
        let window = OffscreenWindow(contentRect: .init(x: -10000, y: -10000, width: 600, height: 600),
                              styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.contentView = host
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        host.appearance = NSAppearance(named: .aqua)
        host.layoutSubtreeIfNeeded()
        let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
        host.cacheDisplay(in: host.bounds, to: bitmap)
        var pending: [NSObject] = [host], seen = Set<ObjectIdentifier>(), labels: [String] = [], edges = 1
        let deadline = ProcessInfo.processInfo.systemUptime + 1
        while let node = pending.popLast() {
            guard ProcessInfo.processInfo.systemUptime <= deadline else { return XCTFail("Owned AX deadline") }
            guard seen.insert(ObjectIdentifier(node)).inserted else { continue }
            guard seen.count <= 512 else { return XCTFail("Owned AX node budget") }
            if let view = node as? NSView, view.window !== window { return XCTFail("Foreign native view") }
            for getter in ["accessibilityLabel", "accessibilityTitle", "accessibilityValue"] {
                let selector = NSSelectorFromString(getter)
                if node.responds(to: selector), let text = node.perform(selector)?.takeUnretainedValue() as? String {
                    labels.append(String(text.prefix(1024)))
                }
            }
            for getter in ["accessibilityChildren", "accessibilityContents", "accessibilityChildrenInNavigationOrder"] {
                let selector = NSSelectorFromString(getter)
                if node.responds(to: selector), let children = node.perform(selector)?.takeUnretainedValue() as? NSArray {
                    guard children.count <= 4096 - edges else { return XCTFail("Owned AX edge budget") }
                    edges += children.count
                    for index in 0..<children.count { if let child = children.object(at: index) as? NSObject { pending.append(child) } }
                }
            }
            if let view = node as? NSView {
                guard view.subviews.count <= 4096 - edges else { return XCTFail("Owned AX subview budget") }
                edges += view.subviews.count; pending += view.subviews
            }
        }
        XCTAssertTrue(pending.isEmpty)
        let text = labels.joined(separator: "\n")
        for action in ["Accept", "Decline", "Cancel"] { XCTAssertTrue(text.contains(action), action) }
        XCTAssertFalse(text.contains("Always")); XCTAssertFalse(text.contains("Manage permissions"))
        XCTAssertFalse(window.isVisible); XCTAssertFalse(window.isKeyWindow); XCTAssertFalse(window.isMainWindow)
        XCTAssertFalse(window.canBecomeKey); XCTAssertFalse(window.canBecomeMain)
        XCTAssertEqual(window.frame.origin, NSPoint(x: -10000, y: -10000))
        XCTAssertNotNil(chat.pendingConfirm); XCTAssertNil(chat.mcpSubmittingID)
        if let directory = ProcessInfo.processInfo.environment["COMMANDEM_MCP_CONFIRMATION_RENDER_DIR"] {
            let root = URL(fileURLWithPath: directory); var info = stat()
            guard directory.hasPrefix("/"), root.standardizedFileURL.path == directory,
                  root.resolvingSymlinksInPath().path == directory, lstat(directory, &info) == 0,
                  info.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR), info.st_uid == getuid(),
                  info.st_mode & 0o077 == 0 else { throw CocoaError(.fileWriteNoPermission) }
            let png = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
            try png.write(to: root.appendingPathComponent("mcp-confirmation-live-gate-light.png"), options: .withoutOverwriting)
        }
    }
}
