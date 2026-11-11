import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class OpenChatTabNameTests: XCTestCase {
    private actor Probe {
        var calls: [[String]] = []
        func capture(_ args: [String]) -> ChatTabNameReader.CaptureResult {
            calls.append(args)
            if args.prefix(3) == ["announce", "name", "ensure"] {
                return .init(ok: true, output: "{\"schema_version\":1,\"binding\":{\"name\":\"harbor-codex\",\"project\":\"Harbor\",\"preference_key\":\"Harbor\"}}")
            }
            return .init(ok: true, output: "{\"schema_version\":1,\"bindings\":[]}")
        }
        func recorded() -> [[String]] { calls }
    }
    func testUnnamedTabUsesAllocatorWithoutChatStartup() async {
        let probe = Probe()
        let reader = ChatTabNameReader(capture: { _, args, _ in await probe.capture(args) })
        let registrar = ChatTabNameRegistrar(reader: reader)
        let target = OpenChatTabName(project: "Harbor", preferenceKey: "Harbor", agent: "codex", commandemPath: "/fixture")
        let result = await registrar.ensure(target)
        XCTAssertEqual(result, .available(["harbor-codex"]))
        let calls = await probe.recorded()
        XCTAssertEqual(calls, [["announce", "name", "ensure", "Harbor", "codex", "Harbor", "--json"]])
    }
    func testOpenStripRegistersIdleTabsOnMount() async throws {
        _ = NSApplication.shared
        let registered = expectation(description: "open idle tab registered")
        let target = OpenChatTabName(project: "Harbor", preferenceKey: "Harbor", agent: "codex", commandemPath: "/fixture")
        let view = ChatTabStrip(items: [.init(id: 0, title: "Codex", agent: "codex", busy: false)],
            selected: 0, onSelect: { _ in }, onClose: { _ in }, onAdd: {},
            openTabNames: [target], registerTabName: { actual in
                XCTAssertEqual(actual.identity, target.identity)
                registered.fulfill()
                return .available(["harbor-codex"])
            })
        let host = NSHostingView(rootView: view)
        let window = NSWindow(contentRect: .init(x: -10000, y: -10000, width: 640, height: 40),
            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        defer { window.contentView = nil; window.close() }
        host.layoutSubtreeIfNeeded()
        await fulfillment(of: [registered], timeout: 2)
        XCTAssertFalse(window.isVisible)
        XCTAssertFalse(window.isKeyWindow)
    }

    func testRegistrationIncludesRestoredAndMovedTabsButNotFiles() {
        let items: [ChatTabStrip.Item] = [
            .init(id: 0, title: "Codex", agent: "codex", busy: false),
            .init(id: 4, title: "Claude", agent: "claude", busy: false),
            .init(id: 7, title: "file", agent: "codex", busy: false, filePath: "README.md")]
        let targets = OpenChatTabName.targets(items: items, project: "Harbor", commandemPath: "/fixture",
            namespace: { $0 == 0 ? "Harbor" : "Harbor\u{1}secondary\u{1}tab:2" })
        XCTAssertEqual(targets.map(\.preferenceKey), ["Harbor", "Harbor\u{1}secondary\u{1}tab:2"])
        XCTAssertEqual(targets.map(\.agent), ["codex", "claude"])
        XCTAssertTrue(OpenChatTabName.targets(items: items, project: "Harbor", commandemPath: nil,
            namespace: { _ in "Harbor" }).isEmpty)
    }

    func testRegistrationOwnsAndRetiresOnlyItsMountedTabs() async throws {
        _ = NSApplication.shared
        let mounts = OpenChatTabMounts()
        let registered = expectation(description: "mount precedes name allocation")
        let target = OpenChatTabName(project: "Harbor", preferenceKey: "Harbor\u{1}secondary\u{1}tab:2",
                                    agent: "codex", commandemPath: "/fixture")
        let view = OpenChatTabNameRegistration(targets: [target], register: { actual in
            XCTAssertTrue(mounts.isMounted(project: actual.project, preferenceKey: actual.preferenceKey))
            registered.fulfill()
            return .available(["harbor-codex"])
        }, mountStore: mounts, describeMount: { actual in
            .init(project: actual.project, preferenceKey: actual.preferenceKey, agent: actual.agent,
                  chatStarted: false, ephemeral: false, fileTab: false)
        })
        let host = NSHostingView(rootView: AnyView(view))
        let window = NSWindow(contentRect: .init(x: -10000, y: -10000, width: 80, height: 40),
                              styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        defer { window.contentView = nil; window.close() }
        host.layoutSubtreeIfNeeded()
        await fulfillment(of: [registered], timeout: 2)
        XCTAssertEqual(mounts.reportedIdleTabs.map(\.preferenceKey), [target.preferenceKey])
        host.rootView = AnyView(EmptyView())
        for _ in 0..<100 {
            if mounts.reportedIdleTabs.isEmpty { break }
            try await Task.sleep(for: .milliseconds(10))
        }
        XCTAssertTrue(mounts.reportedIdleTabs.isEmpty)
        XCTAssertFalse(window.isVisible)
        XCTAssertFalse(window.isKeyWindow)
        XCTAssertLessThan(window.frame.maxX, 0)
    }

    func testMountHeartbeatContinuesWhileNameAllocationIsWaiting() async throws {
        _ = NSApplication.shared
        let mounts = OpenChatTabMounts()
        let allocating = expectation(description: "name allocation is awaiting its result")
        var release: CheckedContinuation<Void, Never>?
        var started = false
        let target = OpenChatTabName(project: "Harbor", preferenceKey: "Harbor", agent: "codex", commandemPath: "/fixture")
        let view = OpenChatTabNameRegistration(targets: [target], register: { _ in
            allocating.fulfill()
            await withCheckedContinuation { release = $0 }
            return .available(["harbor-codex"])
        }, mountStore: mounts, describeMount: { actual in
            .init(project: actual.project, preferenceKey: actual.preferenceKey, agent: actual.agent,
                  chatStarted: started, ephemeral: false, fileTab: false)
        }, heartbeatInterval: .milliseconds(50))
        let host = NSHostingView(rootView: view)
        let window = NSWindow(contentRect: .init(x: -10000, y: -10000, width: 80, height: 40),
                              styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        defer { release?.resume(); window.contentView = nil; window.close() }
        host.layoutSubtreeIfNeeded()
        await fulfillment(of: [allocating], timeout: 2)
        XCTAssertEqual(mounts.reportedIdleTabs.count, 1, "initial mount must reach the model before allocation waits")
        started = true
        for _ in 0..<100 {
            if mounts.reportedIdleTabs.isEmpty { break }
            try await Task.sleep(for: .milliseconds(10))
        }
        XCTAssertTrue(mounts.reportedIdleTabs.isEmpty,
                      "status heartbeat must not wait for the name command to return")
        XCTAssertTrue(mounts.isMounted(project: target.project, preferenceKey: target.preferenceKey),
                      "the healthy mount must remain present; this is a state refresh, not teardown")
        XCTAssertNotNil(release, "the heartbeat must refresh while allocation is still suspended")
        XCTAssertFalse(window.isVisible)
        XCTAssertFalse(window.isKeyWindow)
        XCTAssertLessThan(window.frame.maxX, 0)
    }
    func testAllocatorRejectsWrongTargetAndFailureWithoutDisplayingOrRenamingIt() async {
        let target = OpenChatTabName(project: "Harbor", preferenceKey: "Harbor", agent: "codex", commandemPath: "/fixture")
        for reply in [ChatTabNameReader.CaptureResult(ok: false, output: ""),
            .init(ok: true, output: "{\"schema_version\":1,\"binding\":{\"name\":\"other\",\"project\":\"Other\",\"preference_key\":\"Other\"}}"),
            .init(ok: true, output: "{\"schema_version\":1,\"binding\":{\"name\":\"Bad Name\",\"project\":\"Harbor\",\"preference_key\":\"Harbor\"}}") ] {
            let reader = ChatTabNameReader(capture: { _, _, _ in reply })
            let result = await ChatTabNameRegistrar(reader: reader).ensure(target)
            XCTAssertEqual(result, .unavailable)
        }
    }
}
