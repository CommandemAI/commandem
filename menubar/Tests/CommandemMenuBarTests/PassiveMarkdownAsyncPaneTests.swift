import AppKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Mounted synthetic receiving controls; execution is recorded in the evidence packet. Reader delivery is continuation-
/// witnessed; negative publication checks cover the explicit render barriers,
/// not all future scheduling. No filesystem reader or provider is invoked.
@MainActor
final class PassiveMarkdownAsyncPaneTests: XCTestCase {
    @MainActor final class Driver: ObservableObject { @Published var root: String? }
    @MainActor final class Gate {
        struct Call { let root: String; let path: String }
        var calls: [Call] = []
        var returned = Set<Int>()
        private var closed = false
        private var pending: [Int: CheckedContinuation<PassiveMarkdownFile.Result, Error>] = [:]
        func read(_ root: String, _ path: String) async throws -> PassiveMarkdownFile.Result {
            let id = calls.count
            calls.append(Call(root: root, path: path))
            defer { returned.insert(id) }
            guard !closed else { throw CancellationError() }
            return try await withCheckedThrowingContinuation { pending[id] = $0 }
        }
        func release(_ id: Int, _ text: String) throws {
            let continuation = try XCTUnwrap(pending.removeValue(forKey: id), "reader release was not delivered")
            continuation.resume(returning: .init(text: text, readTruncated: false))
        }
        func cancelAll() {
            closed = true
            let owned = pending; pending.removeAll()
            for continuation in owned.values { continuation.resume(throwing: CancellationError()) }
        }
    }
    struct FixtureView: View {
        @ObservedObject var driver: Driver
        let gate: Gate
        var body: some View {
            PassiveMarkdownPane(project: "synthetic-retained", relativePath: "note.md",
                resolveRoot: { driver.root }, read: { root, path in
                    try await gate.read(root, path)
                }, onClose: {})
        }
    }
    final class Window: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: frameRect.size)
        }
    }
    private var directory: URL!
    private var suite: String!
    private var defaults: UserDefaults!
    private var priorDefaults: UserDefaults?
    private var environment: [String: String?] = [:]
    private var window: Window!
    private var driver: Driver!
    private var gate: Gate!
    private var rootA: String { directory.appendingPathComponent("a").path }
    private var rootB: String { directory.appendingPathComponent("b").path }

    override func setUp() async throws {
        if let expected = ProcessInfo.processInfo.environment["COMMANDEM_MARKDOWN_EXPECT_HOME"] {
            XCTAssertEqual(NSHomeDirectory(), expected)
            guard NSHomeDirectory() == expected else { throw CancellationError() }
        }
        guard let canonical = realpath(FileManager.default.temporaryDirectory.path, nil) else {
            throw CocoaError(.fileReadUnknown)
        }
        defer { free(canonical) }
        directory = URL(fileURLWithPath: String(cString: canonical), isDirectory: true)
            .appendingPathComponent("passive-markdown-async-" + UUID().uuidString, isDirectory: true)
        for path in [directory.path, rootA, rootB] {
            try FileManager.default.createDirectory(atPath: path, withIntermediateDirectories: true,
                                                    attributes: [.posixPermissions: 0o700])
        }
        suite = "commandem-passive-markdown-async-" + UUID().uuidString
        defaults = ScratchDefaults(suiteName: suite)!
        priorDefaults = TestPrefsOverride.active
        for key in ["COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR"] {
            environment.updateValue(getenv(key).map { String(cString: $0) }, forKey: key)
            setenv(key, directory.path, 1)
        }
        TestPrefsOverride.active = defaults
        _ = NSApplication.shared
        driver = Driver(); driver.root = rootA; gate = Gate()
        window = Window(contentRect: NSRect(x: -10000, y: -10000, width: 800, height: 500),
                        styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.animationBehavior = .none
        window.contentView = NSHostingView(rootView: FixtureView(driver: driver, gate: gate)
            .defaultAppStorage(defaults).environment(\.accessibilityEnabled, true))
        window.orderFront(nil)
        XCTAssertFalse(window.canBecomeKey); XCTAssertFalse(window.canBecomeMain)
    }
    override func tearDown() async throws {
        defer {
            TestPrefsOverride.active = priorDefaults
            if let suite { defaults?.removePersistentDomain(forName: suite) }
            for (key, value) in environment {
                if let value { setenv(key, value, 1) } else { unsetenv(key) }
            }
        }
        window?.orderOut(nil); window?.contentView = nil; window?.close()
        gate?.cancelAll()
        if let gate { try await until("all owned readers returned") { gate.returned.count == gate.calls.count } }
        if let directory { try FileManager.default.removeItem(at: directory) }
        window = nil; driver = nil; gate = nil
    }

    func testActualSuspendedABARejectsOldAWhileSecondARemainsPending() async throws {
        try await entered(1, rootA)
        driver.root = rootB; try await entered(2, rootB)
        driver.root = rootA; try await entered(3, rootA)
        try gate.release(0, "OLD_A_MUST_NOT_PUBLISH")
        try await until("old A reader returned") { self.gate.returned.contains(0) }
        await renderBarrier()
        XCTAssertTrue(documents().isEmpty, "old A must not mount under second A while its reader is pending")
        try gate.release(1, "OLD_B_MUST_NOT_PUBLISH")
        try await until("old B reader returned") { self.gate.returned.contains(1) }
        await renderBarrier()
        XCTAssertTrue(documents().isEmpty)
        try gate.release(2, "NEW_A_ACCEPTED")
        try await until("second A native document") { self.text().contains("NEW_A_ACCEPTED") }
        XCTAssertFalse(text().contains("OLD_A_MUST_NOT_PUBLISH"))
        XCTAssertFalse(text().contains("OLD_B_MUST_NOT_PUBLISH"))
        XCTAssertEqual(gate.calls.map(\.path), ["note.md", "note.md", "note.md"])
    }
    func testMissingRootAndRepointHideReadyDocumentBeforeNextReadCompletes() async throws {
        try await entered(1, rootA); try gate.release(0, "READY_A")
        try await until("initial A native document") { self.text().contains("READY_A") }
        driver.root = nil
        await renderBarrier()
        try await until("missing-root document hidden") { self.documents().isEmpty }
        XCTAssertEqual(gate.calls.count, 1, "missing root must not invoke a reader")
        driver.root = rootB; try await entered(2, rootB)
        XCTAssertTrue(documents().isEmpty, "old ready A must be hidden before B returns")
        try gate.release(1, "READY_B")
        try await until("repointed B native document") { self.text().contains("READY_B") }
        XCTAssertFalse(text().contains("READY_A"))
    }

    private func entered(_ count: Int, _ root: String) async throws {
        try await until("reader \(count) received") { self.gate.calls.count >= count }
        XCTAssertEqual(gate.calls.count, count)
        XCTAssertEqual(gate.calls[count - 1].root, root)
        XCTAssertEqual(gate.calls[count - 1].path, "note.md")
    }
    private func until(_ label: String, _ predicate: () -> Bool) async throws {
        let deadline = ContinuousClock.now.advanced(by: .seconds(5))
        while !predicate() {
            guard ContinuousClock.now < deadline else {
                XCTFail("TREATMENT_OR_NATIVE_WITNESS_MISSING: " + label)
                throw CancellationError()
            }
            window?.contentView?.layoutSubtreeIfNeeded()
            await Task.yield()
        }
    }
    private func renderBarrier() async {
        // Explicit main-queue barriers plus native layout; no elapsed delay is
        // treated as receipt. This is a finite observation, not a consumer ack.
        for _ in 0..<2 {
            await withCheckedContinuation { continuation in
                DispatchQueue.main.async { continuation.resume() }
            }
            window?.contentView?.layoutSubtreeIfNeeded()
        }
    }
    private func documents() -> [NSTextView] {
        var result: [NSTextView] = [], stack = window?.contentView.map { [$0] } ?? []
        while let view = stack.popLast() {
            if let text = view as? NSTextView, text.accessibilityIdentifier() == "markdown.document" {
                result.append(text)
            }
            stack.append(contentsOf: view.subviews)
        }
        return result
    }
    private func text() -> String { documents().map(\.string).joined(separator: "\n") }
}
