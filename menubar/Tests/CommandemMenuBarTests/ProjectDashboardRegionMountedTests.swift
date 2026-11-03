import AppKit
import Combine
import Darwin
import Foundation
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Four opt-in synthetic controls for the mounted dashboard Region.
/// Receiving results and closure receipts below are LOGICAL injected facts.
/// No executable is launched, no process/descriptor closure claim is made.
@MainActor
final class ProjectDashboardRegionMountedTests: XCTestCase {
    private typealias Doc = ProjectDashboardDocument
    private typealias Controller = ProjectDashboardLoading.Controller
    private struct Invalid: Error { let code: String }
    private final class Window: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
    }
    private func require(_ condition: Bool, _ code: String) throws {
        guard condition else { throw Invalid(code: code) }
    }
    private func until(_ code: String, _ predicate: () throws -> Bool) async throws {
        let deadline = Date().addingTimeInterval(2)
        repeat {
            if try predicate() { return }
            try await Task.sleep(nanoseconds: 10_000_000)
        } while Date() < deadline
        throw Invalid(code: code)
    }
    /// Must be bound before process startup, never setenv/HOME mutation here.
    private func admittedRoot() throws {
        let env = ProcessInfo.processInfo.environment
        guard let raw = env["COMMANDEM_DASHBOARD_REGION_MOUNTED_ROOT"] else {
            throw XCTSkip("Opt-in Region fixture requires a root-bound private process")
        }
        let root = URL(fileURLWithPath: raw, isDirectory: true)
        for path in [raw, raw + "/home", raw + "/support", raw + "/tmp"] {
            var s = stat()
            try require(path.hasPrefix("/") && Darwin.lstat(path, &s) == 0
                && s.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR) && s.st_uid == geteuid()
                && s.st_mode & 0o7777 == 0o700
                && URL(fileURLWithPath: path).resolvingSymlinksInPath().path == path,
                "physical-private-owned-directory-required")
        }
        let home = root.appendingPathComponent("home").path
        let support = root.appendingPathComponent("support").path
        try require(env["HOME"] == home && env["CFFIXED_USER_HOME"] == home && NSHomeDirectory() == home,
                    "private-foundation-home-required")
        try require(env["COMMANDEM_HOME"] == support && env["COMMANDEM_SUPPORT_DIR"] == support,
                    "private-support-required")
        for key in ["POLARIS_HOME", "POLARIS_SUPPORT_DIR"] {
            try require(env[key] == nil || env[key] == support, "foreign-legacy-support-refused")
        }
        try require(env["TMPDIR"] == raw + "/tmp/" && env["COMMANDEM_TRACE_RENDERS"] == "0"
            && env["POLARIS_PERF"] == nil && env["COMMANDEM_TRACE_CHANGES"] != "1"
            && env["POLARIS_TRACE_CHANGES"] != "1", "private-nontracing-context-required")
        try require(!FileManager.default.fileExists(atPath: home + "/.commandem-perf-on"),
                    "private-perf-marker-absent")
        try require(TestPrefsOverride.active == nil, "foreign-preference-owner-refused")
    }

    /// No detached task/continuation/process. Each injected receive returns in
    /// <=8 seconds (cooperative scheduler), or on cancellation/explicit stop.
    @MainActor
    private final class Script {
        struct Call { let executable: String; let project: String }
        private(set) var calls: [Call] = []
        private(set) var active = 0
        private(set) var maximumActive = 0
        private(set) var returns = 0
        private(set) var timedOut = 0
        private var replies: [Int: ProjectNewsTransport.Result] = [:]
        private var completed = Set<Int>() // Bounded by the explicit eight-call instrument cap.
        private var stopped = false
        func receive(_ executable: String, _ project: String) async -> ProjectNewsTransport.Result {
            guard !stopped, calls.count < 8 else { return .refused(.invalidRequest) }
            let index = calls.count
            calls.append(.init(executable: executable, project: project))
            active += 1; maximumActive = max(maximumActive, active)
            defer { active -= 1; returns += 1; completed.insert(index) }
            let deadline = Date().addingTimeInterval(8)
            while !stopped && !Task.isCancelled && Date() < deadline {
                if let value = replies.removeValue(forKey: index) { return value }
                do { try await Task.sleep(nanoseconds: 5_000_000) }
                catch { return .refused(.cancelled) }
            }
            if stopped || Task.isCancelled { return .refused(.cancelled) }
            timedOut += 1
            return .refused(.deadline)
        }
        func answer(_ index: Int, _ data: Data) {
            guard index >= 0, index < calls.count, !completed.contains(index), replies[index] == nil, !stopped else {
                XCTFail("INSTRUMENT_INVALID: reply before call/duplicate/stopped"); return
            }
            replies[index] = .init(output: data, exitCode: 0, failure: nil,
                                  launched: false, childTerminated: false, descriptorsClosed: true)
        }
        func stop() { stopped = true; replies.removeAll() }
        var unconsumedReplies: Int { replies.count }
    }
    @MainActor
    private final class RegionState: ObservableObject {
        @Published var project: String
        let controller: Controller
        private(set) var callbacks: [String] = []
        init(project: String, controller: Controller) { self.project = project; self.controller = controller }
        func missions() { callbacks.append(project + ":missions") }
        func news() { callbacks.append(project + ":news") }
    }
    private struct RegionRoot: View {
        @ObservedObject var state: RegionState
        var body: some View {
            ProjectDashboardRegion(project: state.project, controller: state.controller, findPaneKey: nil,
                onOpenMissions: { state.missions() }, onOpenNews: { state.news() })
        }
    }
    @MainActor
    private final class FindState: ObservableObject {
        @Published var input: Doc.Input
        @Published var request: Doc.FindRequest?
        init() {
            input = Self.input("one", prepend: false); request = nil
        }
        static func input(_ publication: String, prepend: Bool) -> Doc.Input {
            let row = Doc.Block(id: .init("synthetic-stable-row"), text: "🙂 alpha alpha alpha", role: .body)
            let prefix = Doc.Block(id: .init("synthetic-prefix"), text: "Inserted prefix", role: .secondary)
            return .init(project: .init("synthetic-find-project"), publication: .init(publication),
                sections: [.init(section: .tracker, blocks: prepend ? [prefix, row] : [row])])
        }
    }
    private struct FindRoot: View {
        @ObservedObject var state: FindState
        var body: some View {
            Doc(input: state.input, style: .init(key: .init("synthetic-style"),
                body: .systemFont(ofSize: 12), heading: .boldSystemFont(ofSize: 13),
                primary: .labelColor, secondary: .secondaryLabelColor, warning: .systemOrange, link: .linkColor),
                onAction: { _ in XCTFail("Find cannot dispatch navigation") }, findRequest: state.request)
        }
    }
    @MainActor
    private final class Fixture {
        let suiteName: String
        let defaults: UserDefaults
        let script: Script
        let controller: Controller
        var host: NSHostingView<AnyView>?
        var window: Window?
        weak var hostWitness: NSHostingView<AnyView>?
        weak var windowWitness: Window?
        init() throws {
            let name = "dashboard-region-mounted-" + UUID().uuidString
            let defaults = try XCTUnwrap(UserDefaults(suiteName: name))
            let script = Script()
            suiteName = name; self.defaults = defaults; self.script = script
            controller = Controller(loader: ProjectDashboardLoading.loader(
                configuration: .init(admission: .init()),
                receiving: { executable, project, _ in await script.receive(executable, project) }))
            TestPrefsOverride.active = defaults
        }
        func mount<V: View>(_ root: V) throws {
            guard window == nil, host == nil else { throw Invalid(code: "one-owned-mount-only") }
            _ = NSApplication.shared
            let next = Window(contentRect: NSRect(x: -10000, y: -10000, width: 840, height: 640),
                              styleMask: [.titled], backing: .buffered, defer: false)
            next.isReleasedWhenClosed = false; next.animationBehavior = .none
            let view = NSHostingView(rootView: AnyView(root.defaultAppStorage(defaults)
                .environment(\.accessibilityEnabled, true)))
            view.frame = NSRect(x: 0, y: 0, width: 840, height: 640)
            window = next; host = view; windowWitness = next; hostWitness = view
            next.contentView = view
            view.layoutSubtreeIfNeeded()
        }
        func documents() throws -> [Doc.TextView] {
            guard let host, let window else { throw Invalid(code: "missing-owned-mount") }
            var queue: [NSView] = [host], result: [Doc.TextView] = [], count = 0
            while let view = queue.popLast() {
                count += 1
                guard count <= 512, view.window === window else { throw Invalid(code: "foreign-or-oversize-native-tree") }
                if let text = view as? Doc.TextView { result.append(text) }
                queue.append(contentsOf: view.subviews)
            }
            return result
        }
        func hasStatus(_ expected: String) throws -> Bool {
            guard let host, let window else { throw Invalid(code: "missing-owned-mount") }
            var queue: [NSObject] = [host], seen: Set<ObjectIdentifier> = []
            while let node = queue.popLast() {
                guard seen.count < 1024 else { throw Invalid(code: "ax-tree-budget") }
                guard seen.insert(ObjectIdentifier(node)).inserted else { continue }
                if let view = node as? NSView {
                    guard view.window === window else { throw Invalid(code: "foreign-native-tree") }
                    queue.append(contentsOf: view.subviews)
                }
                for name in ["accessibilityValue", "accessibilityLabel", "accessibilityTitle"] {
                    let selector = NSSelectorFromString(name)
                    if node.responds(to: selector), let value = node.perform(selector)?.takeUnretainedValue() as? String,
                       value.contains(expected) { return true }
                }
                if let ax = node as? any NSAccessibilityProtocol {
                    let children = ax.accessibilityChildren() ?? []
                    guard children.count <= 64 else { throw Invalid(code: "ax-child-budget") }
                    queue.append(contentsOf: children.compactMap { $0 as? NSObject })
                }
            }
            return false
        }
        func detach() throws {
            guard let window, let host, window.contentView === host,
                  !window.isVisible, !window.isKeyWindow, !window.isMainWindow else {
                throw Invalid(code: "exact-owned-unordered-window-required")
            }
            host.rootView = AnyView(EmptyView())
            window.contentView = nil; window.close()
            self.host = nil; self.window = nil
        }
    }
    private func fixture() throws -> Fixture {
        try admittedRoot() // Before defaults, NSApp, mount, model or receiving construction.
        let f = try Fixture()
        addTeardownBlock { @MainActor in
            XCTAssertEqual(f.script.unconsumedReplies, 0, "INSTRUMENT_INVALID: unused injected reply")
            f.controller.deactivate(); f.script.stop()
            if f.window != nil { try f.detach() }
            try await self.until("owned-mount-or-injected-read-did-not-retire") {
                f.hostWitness == nil && f.windowWitness == nil && f.script.active == 0
                    && f.controller.currentTask == nil && f.controller.inFlightRequest == nil
            }
            XCTAssertEqual(f.script.timedOut, 0, "INSTRUMENT_INVALID: receiving deadline fired")
            XCTAssertEqual(f.script.unconsumedReplies, 0)
            XCTAssertEqual(f.controller.counts.loaderCalls, f.controller.counts.returnedLoads)
            try self.require(TestPrefsOverride.active === f.defaults, "foreign-preference-owner-refused")
            TestPrefsOverride.active = nil
            f.defaults.removePersistentDomain(forName: f.suiteName)
            // Keep root/evidence. No broad filesystem, NSApp or foreign-window cleanup.
        }
        return f
    }
    private func context(_ project: String) -> Controller.Context {
        .init(project: project, executable: "/synthetic-never-launched/dashboard", mountID: UUID())
    }
    private func response(_ project: String, marker: String) throws -> Data {
        func section(_ status: String, _ reason: String, _ rows: [[String: Any]] = []) -> [String: Any] {
            ["status": status, "as_of": NSNull(), "reason": reason, "rows": rows, "has_more": false]
        }
        let object: [String: Any] = [
            "schema_version": 1, "project": ["name": project, "working_dir": "/synthetic/project"],
            "observed_at": "2026-11-02T12:00:00Z", "tracker": section("available", marker),
            "account_slots": ["status": "unavailable", "reason": "Synthetic unknown slots", "used": NSNull(), "limit": NSNull()],
            "missions": section("available", "Synthetic saved manifest", [["id": "m-synthetic", "title": "Synthetic mission", "status": "now", "done": 1, "total": 3]]),
            "news": section("unavailable", "Synthetic News unavailable"),
            "needs_you": section("unavailable", "Synthetic Inbox unavailable"),
            "usage": section("unavailable", "Synthetic usage unavailable"),
            "health": ["status": "unavailable", "as_of": NSNull(), "reason": "Synthetic health unavailable", "project": NSNull()],
            "sources": [:], "limits": ["Synthetic saved observations; liveness unverified"]
        ]
        return try JSONSerialization.data(withJSONObject: object, options: [.sortedKeys])
    }
    private func answer(_ f: Fixture, _ index: Int, project: String, marker: String) async throws {
        try await until("injected-receiving-call-not-delivered") { f.script.calls.count == index + 1 }
        try require(f.script.calls[index].project.utf8.elementsEqual(project.utf8)
            && f.script.calls[index].executable == "/synthetic-never-launched/dashboard", "wrong-injected-request")
        let data = try response(project, marker: marker)
        _ = try ProjectDashboardSnapshot.decode(data, expectedProject: project) // Healthy typed treatment before publication.
        f.script.answer(index, data)
        try await until("injected-completion-not-joined") {
            f.script.returns == index + 1 && f.controller.counts.returnedLoads == index + 1
        }
    }
    private func document(_ f: Fixture, contains marker: String) async throws -> Doc.TextView {
        try await until("matched-native-document-not-delivered") {
            f.host?.layoutSubtreeIfNeeded()
            let values = try f.documents()
            return values.count == 1 && values[0].string.contains(marker)
        }
        return try XCTUnwrap(f.documents().first)
    }
    private struct Link { let value: URL; let index: Int }
    private func link(_ title: String, in view: Doc.TextView) throws -> Link {
        let range = (view.string as NSString).range(of: title)
        try require(range.location != NSNotFound, "native-action-title-absent")
        return .init(value: try XCTUnwrap(view.textStorage?.attribute(.link, at: range.location, effectiveRange: nil) as? URL),
                     index: range.location)
    }
    private func deliver(_ link: Link, in view: Doc.TextView) throws {
        let delegate = try XCTUnwrap(view.delegate)
        XCTAssertEqual(delegate.textView?(view, clickedOnLink: link.value, at: link.index), true,
                       "Actual delegate must consume link without default URL handling")
    }

    func testMatchedVisibleRegionPublishesTypedFactsAndCoalescesOneLogicalRead() async throws {
        let f = try fixture(), project = "synthetic-region-A"
        let state = RegionState(project: project, controller: f.controller)
        try f.mount(RegionRoot(state: state))
        f.controller.configure(context(project)); f.controller.setVisible(true)
        try await until("first-injected-call-not-delivered") { f.script.calls.count == 1 }
        let first = try XCTUnwrap(f.controller.inFlightRequest)
        for _ in 0..<12 { f.controller.refresh() }
        XCTAssertEqual(f.script.calls.count, 1); XCTAssertTrue(f.controller.hasPendingRefresh)
        XCTAssertEqual(f.controller.inFlightRequest?.id, first.id)
        try await answer(f, 0, project: project, marker: "synthetic-first-facts")
        let text = try await document(f, contains: "synthetic-first-facts")
        for title in ["Needs you", "Agent tracker", "Now / Next", "Project news", "Health"] {
            XCTAssertTrue(text.string.contains(title))
        }
        XCTAssertTrue(text.string.contains("Unknown")); XCTAssertTrue(text.string.contains("Reported progress: 1/3"))
        try await answer(f, 1, project: project, marker: "synthetic-second-facts")
        _ = try await document(f, contains: "synthetic-second-facts")
        XCTAssertEqual(f.script.calls.count, 2); XCTAssertEqual(f.script.maximumActive, 1)
        XCTAssertEqual(f.controller.counts.scheduledRequests, 2)
        XCTAssertEqual(f.controller.counts.loaderCalls, 2); XCTAssertEqual(f.controller.counts.returnedLoads, 2)
        XCTAssertEqual(f.controller.counts.valuePublications, 2)
        XCTAssertNil(f.controller.inFlightRequest); XCTAssertNil(f.controller.currentTask)
        XCTAssertEqual(state.callbacks, [])
        // Deliver a real third injected receive before testing cancellation.
        f.controller.refresh()
        try await until("cancel-treatment-not-delivered") { f.script.calls.count == 3 && f.script.active == 1 }
        let cancelled = try XCTUnwrap(f.controller.inFlightRequest)
        f.controller.setVisible(false)
        XCTAssertTrue(f.controller.currentTask?.isCancelled == true)
        XCTAssertEqual(f.controller.inFlightRequest?.id, cancelled.id, "Cancellation alone does not synchronously close the slot")
        try await until("cancelled-injected-read-not-joined") {
            f.script.active == 0 && f.controller.currentTask == nil && f.controller.inFlightRequest == nil
        }
        XCTAssertEqual(f.script.returns, 3); XCTAssertEqual(f.controller.counts.returnedLoads, 3)
        XCTAssertEqual(f.controller.counts.cancellationRequests, 1)
        XCTAssertEqual(f.controller.counts.staleCompletions, 1)
        XCTAssertEqual(f.controller.counts.valuePublications, 2)
    }

    func testForeignRequestedProjectRefusesStillCachedControllerFactsThenMatchedRecovers() async throws {
        let f = try fixture(), project = "synthetic-region-A"
        let state = RegionState(project: project, controller: f.controller)
        try f.mount(RegionRoot(state: state))
        f.controller.configure(context(project)); f.controller.setVisible(true)
        try await answer(f, 0, project: project, marker: "synthetic-owned-A-facts")
        _ = try await document(f, contains: "synthetic-owned-A-facts")
        try await until("healthy-A-saved-status-calibration-not-rendered") {
            try f.hasStatus("Saved observations; liveness is not verified")
        }
        state.project = "synthetic-region-B" // Controller deliberately retains its A cache/context.
        try await until("foreign-project-refusal-not-rendered") {
            f.host?.layoutSubtreeIfNeeded()
            return try f.documents().isEmpty && f.hasStatus("Overview unavailable for this project")
        }
        XCTAssertEqual(f.controller.value?.project.name, project)
        XCTAssertEqual(f.script.calls.count, 1); XCTAssertEqual(f.controller.counts.valuePublications, 1)
        XCTAssertEqual(state.callbacks, [])
        state.project = project
        _ = try await document(f, contains: "synthetic-owned-A-facts")
        XCTAssertEqual(f.script.calls.count, 1, "Matched recovery reuses supplied cache without a render-triggered read")
    }

    func testActualNativeNavigationDelegatesDeliverCurrentAndRefuseOldPublicationAndProject() async throws {
        let f = try fixture(), a = "synthetic-region-A", b = "synthetic-region-B"
        let state = RegionState(project: a, controller: f.controller)
        try f.mount(RegionRoot(state: state))
        f.controller.configure(context(a)); f.controller.setVisible(true)
        try await answer(f, 0, project: a, marker: "synthetic-action-one")
        let first = try await document(f, contains: "synthetic-action-one")
        let oldMissions = try link("Open Missions", in: first), oldNews = try link("Open News", in: first)
        try deliver(oldMissions, in: first); try deliver(oldNews, in: first)
        XCTAssertEqual(state.callbacks, [a + ":missions", a + ":news"])
        f.controller.refresh()
        try await answer(f, 1, project: a, marker: "synthetic-action-two")
        let second = try await document(f, contains: "synthetic-action-two")
        let currentMissions = try link("Open Missions", in: second), currentNews = try link("Open News", in: second)
        XCTAssertEqual(oldMissions.index, currentMissions.index); XCTAssertEqual(oldNews.index, currentNews.index)
        XCTAssertNotEqual(oldMissions.value, currentMissions.value); XCTAssertNotEqual(oldNews.value, currentNews.value)
        try deliver(oldMissions, in: second); try deliver(oldNews, in: second)
        XCTAssertEqual(state.callbacks.count, 2, "Captured old attributed links cannot retarget a new publication")
        try deliver(link("Open News", in: second), in: second)
        XCTAssertEqual(state.callbacks, [a + ":missions", a + ":news", a + ":news"])
        let retiredLink = try link("Open Missions", in: second)
        state.project = b; f.controller.configure(context(b))
        try await answer(f, 2, project: b, marker: "synthetic-action-B")
        let current = try await document(f, contains: "synthetic-action-B")
        let currentTarget = try link("Open Missions", in: current)
        XCTAssertNotEqual(retiredLink.value, currentTarget.value)
        try deliver(.init(value: retiredLink.value, index: currentTarget.index), in: current)
        XCTAssertEqual(state.callbacks.count, 3, "Old project URL cannot retarget current project's destination")
        try deliver(link("Open Missions", in: current), in: current)
        XCTAssertEqual(state.callbacks, [a + ":missions", a + ":news", a + ":news", b + ":missions"])
        XCTAssertEqual(f.script.maximumActive, 1); XCTAssertEqual(f.script.calls.count, 3)
        // Delegate entrypoint only: this does not claim physical mouse/keyboard/AX activation.
    }

    func testActualRepresentableBindingForwardsFindOnceAndRefreshPreservesSelection() async throws {
        let f = try fixture(), state = FindState(), issuer = UUID()
        try f.mount(FindRoot(state: state))
        let text = try await document(f, contains: "🙂 alpha alpha alpha")
        let coordinator = try XCTUnwrap(text.delegate as? Doc.Coordinator)
        let first = Doc.FindRequest(id: UUID(), issuer: issuer, revision: 1,
            project: .init("synthetic-find-project"), query: "alpha", step: 0)
        state.request = first // Goes through real NSHostingView -> updateNSView, not coordinator.update.
        try await until("find-binding-first-command-not-delivered") { coordinator.findHighWater == 1 }
        let hits = PaneDocumentFind.ranges(in: text.string, query: "alpha")
        XCTAssertEqual(hits.count, 3); XCTAssertEqual(text.selectedRange(), hits[0])
        let next = Doc.FindRequest(id: UUID(), issuer: issuer, revision: 2,
            project: .init("synthetic-find-project"), query: "alpha", step: 1)
        state.request = next
        try await until("find-binding-next-command-not-delivered") { coordinator.findHighWater == 2 }
        XCTAssertEqual(text.selectedRange(), hits[1])
        state.input = FindState.input("two", prepend: true)
        try await until("find-refresh-not-delivered") { text.string.contains("Inserted prefix") }
        let refreshed = PaneDocumentFind.ranges(in: text.string, query: "alpha")
        XCTAssertEqual(text.selectedRange(), refreshed[1])
        XCTAssertEqual(coordinator.findHighWater, 2); XCTAssertEqual(coordinator.lastFindRequestID, next.id)
        state.request = first
        state.input = FindState.input("three", prepend: true) // Force another actual bridge update with old command.
        try await until("find-replay-update-not-delivered") { coordinator.rendered != nil && coordinator.findHighWater == 2
            && coordinator.publication == Doc.Key("three") }
        XCTAssertEqual(text.selectedRange(), refreshed[1]); XCTAssertEqual(coordinator.lastFindRequestID, next.id)
        XCTAssertEqual(f.script.calls.count, 0)
        // This tests representable forwarding, not Region field editing/Enter/PrevNext or focus/keyboard delivery.
    }
}
