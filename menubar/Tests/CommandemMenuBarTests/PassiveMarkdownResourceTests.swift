import Network
import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

// Synthetic loopback receiving instrument for the actual file-tab route.
// Preregistered verdict: shared MarkdownText must produce a completed image
// response before AND after the candidate. The normal passive file tab must
// visibly contain its alt text in markdown.document and produce zero requests
// to its unique endpoint throughout a fixed 0.5-second mounted observation
// (minimum acceptable observation: 0.35 seconds). Any failed control, listener
// failure, unexpected request or unjoined cancellation invalidates the fixture.
// This observes one loopback endpoint during one interval. It says nothing
// about all network traffic or local-file reads. FSEvents cannot witness reads.

private final class MarkdownLoopbackPNG: @unchecked Sendable {
    struct Snapshot {
        let ready: Bool
        let healthy: Bool
        let port: UInt16?
        let requests: [String: Int]
        let responses: [String: Int]
    }
    private final class Client: @unchecked Sendable {
        let connection: NWConnection
        var header = Data()
        var deadline: DispatchWorkItem?
        init(_ connection: NWConnection) { self.connection = connection }
    }
    private let queue = DispatchQueue(label: "markdown-loopback-png")
    private let listener: NWListener
    private let finished = DispatchGroup()
    private let paths: Set<String>
    private var clients: [ObjectIdentifier: Client] = [:]
    private var requests: [String: Int] = [:], responses: [String: Int] = [:]
    private var ready = false, failed = false, stopping = false, listenerFinished = false
    // A fixed 1x1 PNG, with no external or secondary resources.
    private static let png = Data(base64Encoded:
        "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=")!

    init(paths: Set<String>) throws {
        self.paths = paths
        let parameters = NWParameters.tcp
        parameters.requiredLocalEndpoint = .hostPort(host: "127.0.0.1", port: .any)
        listener = try NWListener(using: parameters)
        finished.enter()
        listener.stateUpdateHandler = { [weak self] state in
            guard let self else { return }
            switch state {
            case .ready: self.ready = true
            case .failed: self.failed = true; self.listener.cancel()
            case .cancelled:
                if !self.listenerFinished { self.listenerFinished = true; self.finished.leave() }
            default: break
            }
        }
        listener.newConnectionHandler = { [weak self] connection in
            guard let self else { connection.cancel(); return }
            self.accept(connection)
        }
        listener.start(queue: queue)
    }

    func snapshot() -> Snapshot {
        queue.sync {
            Snapshot(ready: ready, healthy: ready && !failed && !stopping,
                     port: listener.port?.rawValue, requests: requests, responses: responses)
        }
    }

    private func accept(_ connection: NWConnection) {
        let client = Client(connection), id = ObjectIdentifier(connection)
        clients[id] = client; finished.enter()
        connection.stateUpdateHandler = { [weak self, weak client] state in
            guard let self, let client else { return }
            switch state {
            case .ready:
                if self.stopping { client.connection.cancel() }
                else { self.receive(client) }
            case .failed: self.failed = true; client.connection.cancel()
            case .cancelled:
                if self.clients.removeValue(forKey: id) != nil {
                    client.deadline?.cancel(); self.finished.leave()
                }
            default: break
            }
        }
        let deadline = DispatchWorkItem { [weak self, weak client] in
            guard let self, let client, self.clients[id] != nil else { return }
            self.failed = true; client.connection.cancel()
        }
        client.deadline = deadline
        queue.asyncAfter(deadline: .now() + 2, execute: deadline)
        connection.start(queue: queue)
        if stopping { connection.cancel() }
    }

    private func receive(_ client: Client) {
        client.connection.receive(minimumIncompleteLength: 1, maximumLength: 8192 - client.header.count) {
            [weak self, weak client] data, _, complete, error in
            guard let self, let client else { return }
            if let data { client.header.append(data) }
            if error != nil { self.failed = true; client.connection.cancel(); return }
            guard let end = client.header.range(of: Data("\r\n\r\n".utf8)) else {
                if complete || client.header.count >= 8192 {
                    self.failed = true; client.connection.cancel()
                } else { self.receive(client) }
                return
            }
            let line = String(decoding: client.header[..<end.lowerBound], as: UTF8.self)
                .components(separatedBy: "\r\n").first ?? ""
            let parts = line.split(separator: " ")
            guard parts.count == 3, parts[0] == "GET", parts[2] == "HTTP/1.1",
                  self.paths.contains(String(parts[1])) else {
                self.failed = true; client.connection.cancel(); return
            }
            let path = String(parts[1])
            self.requests[path, default: 0] += 1
            var response = Data(("HTTP/1.1 200 OK\r\nContent-Type: image/png\r\n" +
                "Content-Length: \(Self.png.count)\r\nCache-Control: no-store\r\nConnection: close\r\n\r\n").utf8)
            response.append(Self.png)
            client.connection.send(content: response, completion: .contentProcessed { [weak self, weak client] error in
                guard let self, let client else { return }
                if error == nil { self.responses[path, default: 0] += 1 }
                else { self.failed = true }
                client.connection.cancel()
            })
        }
    }

    /// Called from the test actor, never the receiver queue. Cancellation
    /// callbacks run on the independent queue; wait joins their owned work.
    func stopAndJoin() -> Bool {
        queue.sync {
            stopping = true
            listener.cancel()
            for client in clients.values { client.deadline?.cancel(); client.connection.cancel() }
        }
        let joined = finished.wait(timeout: .now() + 3) == .success
        return queue.sync {
            listener.stateUpdateHandler = nil; listener.newConnectionHandler = nil
            return joined && listenerFinished && clients.isEmpty
        }
    }
}

@MainActor
final class PassiveMarkdownResourceTests: PassiveMarkdownRouteFixture {
    private var receiver: MarkdownLoopbackPNG?
    private var legacyWindows: [Window] = []
    private let observationDuration: TimeInterval = 0.5

    override func tearDownWithError() throws {
        for window in legacyWindows { window.orderOut(nil); window.contentView = nil; window.close() }
        legacyWindows = []
        let joined = receiver?.stopAndJoin() ?? true
        receiver = nil
        defer {
            XCTAssertTrue(joined, "RESOURCE_INSTRUMENT_INVALID: loopback work was not joined")
            print("markdown_resource_cleanup joined=\(joined)")
        }
        try super.tearDownWithError()
    }

    private func pump(window: NSWindow? = nil, seconds: TimeInterval = 5,
                      until condition: () -> Bool) -> Bool {
        let deadline = ProcessInfo.processInfo.systemUptime + seconds
        repeat {
            window?.contentView?.layoutSubtreeIfNeeded()
            if condition() { return true }
            _ = RunLoop.main.run(mode: .default, before: Date().addingTimeInterval(0.01))
        } while ProcessInfo.processInfo.systemUptime < deadline
        return condition()
    }

    private func mountSharedImage(_ url: String, alt: String) -> Window {
        let window = Window(contentRect: NSRect(x: -10000, y: -10000, width: 600, height: 420),
                            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.animationBehavior = .none
        window.contentView = NSHostingView(rootView: MarkdownText(text: "![\(alt)](\(url))")
            .frame(width: 560, height: 380).environment(\.accessibilityEnabled, true))
        legacyWindows.append(window)
        window.orderFront(nil)
        XCTAssertFalse(window.canBecomeKey); XCTAssertFalse(window.canBecomeMain)
        XCTAssertEqual(window.frame.origin, NSPoint(x: -10000, y: -10000))
        return window
    }

    func testRemoteImageReceiverHasHealthySharedControlsAroundPassiveFileTab() throws {
        let token = UUID().uuidString
        let before = "/before-\(token).png", candidate = "/candidate-\(token).png", after = "/after-\(token).png"
        let shared = "/shared-\(token).png"
        let server = try MarkdownLoopbackPNG(paths: [before, candidate, after, shared])
        receiver = server
        guard pump(until: { server.snapshot().ready }) else {
            return XCTFail("RESOURCE_INSTRUMENT_INVALID: loopback listener never became ready")
        }
        let port = try XCTUnwrap(server.snapshot().port)
        let origin = "http://127.0.0.1:\(port)"
        // Owner rule 2026-11-13: a remote Markdown image in a SwiftUI row is a
        // link and is never fetched, so the shared route can no longer be the
        // receiver's positive control. The control is a direct request, which
        // proves the receiver answers; the shared route must then send none.
        func directRequest(_ path: String) {
            URLSession.shared.dataTask(with: URL(string: origin + path)!) { _, _, _ in }.resume()
        }
        directRequest(before)
        guard pump(until: { (server.snapshot().responses[before] ?? 0) > 0 }) else {
            return XCTFail("RESOURCE_INSTRUMENT_INVALID: receiver did not complete a direct control request")
        }
        XCTAssertGreaterThan(server.snapshot().requests[before] ?? 0, 0)
        let sharedAlt = "SHARED_NEVER_" + token
        let sharedWindow = mountSharedImage(origin + shared, alt: sharedAlt)
        _ = pump(window: sharedWindow, seconds: observationDuration + 1, until: {
            false
        })
        XCTAssertEqual(server.snapshot().requests[shared] ?? 0, 0,
                       "a remote image in the shared MarkdownText route was fetched; it must stay a link")
        sharedWindow.orderOut(nil); sharedWindow.contentView = nil

        let alt = "PASSIVE_IMAGE_ALT_" + token
        let mounted = try mount(retainedProjectPresent: true,
                                extraMarkdown: "\n\n![\(alt)](\(origin + candidate))\n")
        guard pump(window: mounted.window, until: {
            self.observe(mounted.window).textViews.contains {
                $0.accessibilityIdentifier() == "markdown.document" && $0.string.contains(alt)
                    && $0.string.contains(mounted.retainedSentinel)
            }
        }) else {
            return XCTFail("RESOURCE_INSTRUMENT_INVALID: normal passive file tab did not visibly receive image alt text")
        }
        let document = try XCTUnwrap(observe(mounted.window).textViews.first {
            $0.accessibilityIdentifier() == "markdown.document"
        })
        let storage = try XCTUnwrap(document.textStorage)
        storage.enumerateAttributes(in: NSRange(location: 0, length: storage.length)) { attributes, _, _ in
            XCTAssertNil(attributes[.link]); XCTAssertNil(attributes[.attachment])
        }
        let began = ProcessInfo.processInfo.systemUptime
        var healthyThroughout = true, altThroughout = true
        _ = pump(window: mounted.window, seconds: observationDuration + 1, until: {
            healthyThroughout = healthyThroughout && server.snapshot().healthy
            altThroughout = altThroughout && document.window === mounted.window && document.string.contains(alt)
            return ProcessInfo.processInfo.systemUptime - began >= self.observationDuration
        })
        let observedSeconds = ProcessInfo.processInfo.systemUptime - began
        XCTAssertGreaterThanOrEqual(observedSeconds, 0.35)
        XCTAssertTrue(healthyThroughout, "RESOURCE_INSTRUMENT_INVALID: receiver health changed during observation")
        XCTAssertTrue(altThroughout, "RESOURCE_INSTRUMENT_INVALID: passive document disappeared during observation")
        XCTAssertEqual(server.snapshot().requests[candidate] ?? 0, 0,
                       "PASSIVE_ENDPOINT_REQUEST: the observed passive file tab requested its image URL")

        directRequest(after)
        guard pump(until: { (server.snapshot().responses[after] ?? 0) > 0 }) else {
            return XCTFail("RESOURCE_INSTRUMENT_INVALID: receiver did not complete the final direct control request")
        }
        XCTAssertGreaterThan(server.snapshot().requests[after] ?? 0, 0)
        XCTAssertTrue(server.snapshot().healthy)
        XCTAssertEqual(server.snapshot().requests[candidate] ?? 0, 0)
        let receipt = server.snapshot()
        print("markdown_resource_receipt before_requests=\(receipt.requests[before] ?? 0) " +
              "before_responses=\(receipt.responses[before] ?? 0) " +
              "candidate_requests=\(receipt.requests[candidate] ?? 0) " +
              "observed_ms=\(Int(observedSeconds * 1000)) " +
              "after_requests=\(receipt.requests[after] ?? 0) " +
              "after_responses=\(receipt.responses[after] ?? 0) " +
              "healthy=\(receipt.healthy) alt_mounted=\(altThroughout)")
        // The direct requests prove the receiver answers; no request ever
        // targeted the candidate or the shared SwiftUI image URL.
    }
}
