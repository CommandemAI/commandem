import AppKit
import Darwin
import Foundation
import Observation
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ProjectDashboardHostScopeMountedTests: XCTestCase {
    private struct Invalid: Error { let code: String }
    private struct Record: Decodable {
        let pid: Int32
        let kind: String
        let phase: String
        let argv: [String]
    }
    private final class Window: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
    }
    private func require(_ condition: Bool, _ code: String) throws {
        guard condition else { throw Invalid(code: code) }
    }
    /// No environment mutation. Root binds a dedicated private native process.
    private func admittedRoot() throws -> URL {
        let env = ProcessInfo.processInfo.environment
        guard let raw = env["COMMANDEM_DASHBOARD_HOST_SCOPE_ROOT"] else {
            throw XCTSkip("Opt-in host-scope mounted fixture needs a root-bound private process")
        }
        let root = URL(fileURLWithPath: raw, isDirectory: true)
        var info = stat()
        try require(raw.hasPrefix("/") && Darwin.lstat(raw, &info) == 0
                    && info.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR)
                    && info.st_uid == geteuid() && info.st_mode & 0o7777 == 0o700,
                    "owned-root-shape")
        try require(root.resolvingSymlinksInPath().path == raw, "physical-owned-root")
        let home = root.appendingPathComponent("home").path
        let support = root.appendingPathComponent("support").path
        try require(env["HOME"] == home && env["CFFIXED_USER_HOME"] == home && NSHomeDirectory() == home,
                    "private-foundation-home-required")
        try require(env["COMMANDEM_HOME"] == support && env["COMMANDEM_SUPPORT_DIR"] == support,
                    "private-support-required")
        for key in ["POLARIS_HOME", "POLARIS_SUPPORT_DIR"] {
            try require(env[key] == nil || env[key] == support, "foreign-legacy-support-refused")
        }
        try require(env["TMPDIR"] == root.appendingPathComponent("tmp").path + "/", "private-temp-required")
        try require(env["COMMANDEM_TRACE_RENDERS"] == "0" && env["POLARIS_PERF"] == nil,
                    "private-nontracing-context-required")
        try require(!FileManager.default.fileExists(atPath: home + "/.commandem-perf-on"), "private-perf-marker-absent")
        for child in ["home", "support", "tmp"] {
            let directory = root.appendingPathComponent(child)
            var attributes = stat()
            try require(Darwin.lstat(directory.path, &attributes) == 0
                        && attributes.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR)
                        && attributes.st_uid == geteuid() && attributes.st_mode & 0o7777 == 0o700
                        && directory.resolvingSymlinksInPath().path == directory.path, "private-child-shape")
        }
        try require(env["COMMANDEM_TRACE_CHANGES"] != "1" && env["POLARIS_TRACE_CHANGES"] != "1",
                    "global-defaults-tracing-refused")
        try require(TestPrefsOverride.active == nil, "foreign-preference-owner-refused")
        try require(env["COMMANDEM_NEWS_LIFECYCLE_DIAGNOSTIC"] == "1" && ProjectNewsLifecycleTrace.isEnabled,
                    "existing-content-free-probe-trace-required")
        return root
    }

    private func quote(_ value: String) -> String { "'" + value.replacingOccurrences(of: "'", with: "'\\''") + "'" }
    private func json(_ value: Any) throws -> String {
        String(decoding: try JSONSerialization.data(withJSONObject: value, options: [.sortedKeys, .fragmentsAllowed]), as: UTF8.self)
    }
    private func body(project: String, directory: String, marker: String) throws -> Data {
        let empty: (String) -> [String: Any] = { reason in
            ["status": "unavailable", "as_of": NSNull(), "reason": reason, "rows": [], "has_more": false]
        }
        return try JSONSerialization.data(withJSONObject: [
            "schema_version": 1, "project": ["name": project, "working_dir": directory],
            "observed_at": "2026-11-02T12:00:00Z", "tracker": empty(marker),
            "account_slots": ["status": "unavailable", "reason": "Synthetic capacity unknown", "used": NSNull(), "limit": NSNull()],
            "missions": empty("Synthetic saved intent unavailable"), "news": empty("Synthetic News unavailable"),
            "needs_you": empty("Synthetic Inbox unavailable"), "usage": empty("Synthetic usage unavailable"),
            "health": ["status": "unavailable", "as_of": NSNull(), "reason": "Synthetic saved health unknown", "project": NSNull()],
            "sources": ["snapshot": ["status": "unavailable", "as_of": NSNull(), "reason": "Synthetic source only"]],
            "limits": ["Synthetic host control; no live process or dispatch authority"]
        ] as [String: Any], options: [.sortedKeys])
    }
    @MainActor @Observable
    fileprivate final class Props {
        var projectBytes: Data
        var revision = 0
        var project: String { String(decoding: projectBytes, as: UTF8.self) }
        init(_ project: String) { projectBytes = Data(project.utf8) }
    }
    @MainActor
    private final class Commits {
        struct Key: Equatable { let project: Data; let revision: Int; let update: Date? }
        var keys: [Key] = [] // Nonpublishing instrument, never changes native model state.
    }
    @MainActor
    private struct CommitProbe: NSViewRepresentable {
        let key: Commits.Key
        let receipt: Commits
        func makeNSView(context: Context) -> NSView { NSView(frame: .zero) }
        func updateNSView(_ view: NSView, context: Context) {
            if receipt.keys.last != key { receipt.keys.append(key) }
        }
    }
    @MainActor
    private struct Host: View {
        @Bindable var props: Props
        let model: CommandemModel
        let store: ResizableSectionsStore
        let commits: Commits
        var body: some View {
            VStack(spacing: 0) {
                // No .id(project), root replacement or direct controller access.
                RoadmapView(project: props.project, model: model,
                    dashboardVisibilityPolicy: .orderedWindow, sectionsStore: store)
                CommitProbe(key: .init(project: props.projectBytes, revision: props.revision, update: model.lastUpdated),
                            receipt: commits).frame(width: 0, height: 0)
            }
        }
    }
    private enum FixtureSpelling {
        case canonicalUnicode
        case distinctASCII
    }
    @MainActor
    private final class Fixture {
        let root: URL
        let a: String
        let b: String
        let first = "synthetic-host-A-first"
        let late = "synthetic-host-A-held"
        let currentB = "synthetic-host-B-current"
        let defaultsName: String
        let defaults: UserDefaults
        let model: CommandemModel
        let props: Props
        let commits = Commits()
        let container: NSView
        let window: Window
        private var ownedHost: NSHostingView<AnyView>?
        var host: NSHostingView<AnyView> {
            guard let ownedHost else { preconditionFailure("Owned fixture host is only available before teardown") }
            return ownedHost
        }
        let logs: URL
        let projectDirectory: URL
        let modeA: URL
        let modeB: URL
        let gateA: Int32
        let gateB: Int32
        let gateAPath: URL
        let gateBPath: URL
        let previousKnown: Set<String>
        private var births: [Int32: String] = [:]
        private var probeObject: String?
        private weak var observedProbe: ProjectNewsVisibilityNSView?
        private(set) var deliveries: [Bool] = []
        private struct RootInvalidation {
            let owner: String
            let epoch: String
            let visible: Bool
            let overview: Bool
            let preview: Bool
        }
        private var rootControllerObject: String?
        private var rootInvalidations: [RootInvalidation] = []

        /// Parse only the bounded, fixed grammar emitted by the actual DEBUG root callback.
        private func retainRootInvalidation(_ line: String) throws {
            guard line.utf8.count <= 512 else { throw Invalid(code: "root-callback-record-budget") }
            let fields = line.split(separator: " ", omittingEmptySubsequences: false).map(String.init)
            guard fields.count == 9, fields[0] == "news_lifecycle" else {
                throw Invalid(code: "root-callback-record-shape")
            }
            func value(_ index: Int, _ key: String) throws -> String {
                let prefix = key + "="
                guard fields[index].hasPrefix(prefix), fields[index].count > prefix.count else {
                    throw Invalid(code: "root-callback-record-key")
                }
                return String(fields[index].dropFirst(prefix.count))
            }
            let sequence = try value(1, "seq")
            guard let number = Int(sequence), (1...256).contains(number), String(number) == sequence,
                  try value(2, "event") == "dashboard.invalidate.observe" else {
                throw Invalid(code: "root-callback-record-event")
            }
            let owner = try value(3, "object"), modelToken = try value(4, "model")
            guard let ownerNumber = Int(owner), String(ownerNumber) == owner,
                  modelToken == String(ObjectIdentifier(model).hashValue) else {
                throw Invalid(code: "foreign-root-callback-owner")
            }
            let epoch = try value(5, "epoch")
            guard epoch == "none" || (!epoch.isEmpty && epoch.utf8.count <= 16
                && epoch.utf8.allSatisfy({ (48...57).contains($0) || (97...102).contains($0) })) else {
                throw Invalid(code: "root-callback-record-epoch")
            }
            func flag(_ index: Int, _ key: String) throws -> Bool {
                let raw = try value(index, key)
                guard raw == "true" || raw == "false" else { throw Invalid(code: "root-callback-record-flag") }
                return raw == "true"
            }
            let receipt = RootInvalidation(owner: owner, epoch: epoch,
                visible: try flag(6, "visible"), overview: try flag(7, "overview"),
                preview: try flag(8, "preview"))
            guard rootInvalidations.count < 16,
                  rootControllerObject == nil || rootControllerObject == owner else {
                throw Invalid(code: "root-callback-owner-or-budget")
            }
            rootControllerObject = owner
            rootInvalidations.append(receipt)
        }

        init(parent: ProjectDashboardHostScopeMountedTests, admitted: URL, spelling: FixtureSpelling = .canonicalUnicode) throws {
            let fm = FileManager.default
            root = admitted.appendingPathComponent("host-scope-" + UUID().uuidString)
            try fm.createDirectory(at: root, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
            logs = root.appendingPathComponent("records")
            projectDirectory = root.appendingPathComponent("project")
            for dir in [logs, projectDirectory] {
                try fm.createDirectory(at: dir, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
            }
            let suffix = UUID().uuidString
            switch spelling {
            case .canonicalUnicode:
            a = "caf\u{00e9}-" + suffix; b = "cafe\u{0301}-" + suffix
            case .distinctASCII:
                a = "synthetic-host-ascii-A-" + suffix; b = "synthetic-host-ascii-B-" + suffix
            }
            modeA = root.appendingPathComponent("modeA"); modeB = root.appendingPathComponent("modeB")
            gateAPath = root.appendingPathComponent("gateA"); gateBPath = root.appendingPathComponent("gateB")
            guard mkfifo(gateAPath.path, 0o600) == 0, mkfifo(gateBPath.path, 0o600) == 0 else { throw Invalid(code: "fifo-create") }
            gateA = Darwin.open(gateAPath.path, O_RDWR | O_NONBLOCK)
            gateB = Darwin.open(gateBPath.path, O_RDWR | O_NONBLOCK)
            guard gateA >= 0, gateB >= 0 else { throw Invalid(code: "fifo-open") }
            try Data("first\n".utf8).write(to: modeA); try Data("B\n".utf8).write(to: modeB)
            for mode in [modeA, modeB] { try fm.setAttributes([.posixPermissions: 0o600], ofItemAtPath: mode.path) }
            let executable = root.appendingPathComponent("owned-fake-commandem")
            var script = "#!/bin/sh\numask 077\nset -C\n"
            for (project, mode, gate, phases) in [
                (a, modeA, gateAPath, [("first", first), ("late", late), ("refresh1", "synthetic-host-refresh1"), ("refresh2", "synthetic-host-refresh2")]),
                (b, modeB, gateBPath, [("B", currentB)])
            ] {
                let args = ["projects", "dashboard", project, "--json"]
                let match = args.enumerated().map { "[ \"$\($0.offset + 1)\" = \(parent.quote($0.element)) ]" }.joined(separator: " && ")
                script += "if [ \"$#\" -eq 4 ] && \(match); then\nIFS= read -r phase < \(parent.quote(mode.path))\ncase \"$phase\" in\n"
                for (phase, marker) in phases {
                    let record = "{\"pid\":%s,\"kind\":\"dashboard\",\"phase\":" + (try parent.json(phase)) + ",\"argv\":" + (try parent.json(args)) + "}\n"
                    let data = try parent.body(project: project, directory: projectDirectory.path, marker: marker)
                    _ = try ProjectDashboardSnapshot.decode(data, expectedProject: project, expectedWorkingDirectory: projectDirectory.path)
                    script += parent.quote(phase) + ")\nprintf \(parent.quote(record)) \"$$\" > \(parent.quote(logs.path))/\"$$-$phase-dashboard.json\" || exit 94\nprintf 'ready\\n' > \(parent.quote(logs.path))/\"$$-$phase-dashboard.ready\" || exit 94\n"
                    script += "IFS= read -r -t 8 release < \(parent.quote(gate.path)) || exit 91\nprintf '%s' \(parent.quote(String(decoding: data, as: UTF8.self)))\nexit 0;;\n"
                }
                script += "esac\nexit 93\nfi\n"
                let news: [String: Any] = ["project": project, "snapshot_id": "host-synthetic-empty", "observed_from": "2026-11-02T12:00:00Z", "observed_at": "2026-11-02T12:00:00Z", "refresh_ms": 15000, "coverage": "recent_retained_snapshot", "older": "not_supported", "limit": ProjectNewsSessions.newsRowLimit, "git_commit_limit": 10, "count": 0, "stale_runs_dropped": 0, "events": []]
                let routes: [(String, [String], String, String, Int)] = [
                    ("roadmap", ["roadmap", project, "--json"], "", "no commandem.toml\n", 1),
                    ("news", ["activity", project, "--news-json", "--limit", String(ProjectNewsSessions.newsRowLimit)], try parent.json(news), "", 0),
                    ("comments", ["comment", "thread", project, "--counts", "--json"], "{\"local_comment_counts\":[]}", "", 0),
                    ("health", ["health", project, "--json"], "{\"projects\":[]}", "", 0)
                ]
                for (kind, argv, out, err, code) in routes {
                    let terms = argv.enumerated().map { "[ \"$\($0.offset + 1)\" = \(parent.quote($0.element)) ]" }.joined(separator: " && ")
                    let record = "{\"pid\":%s,\"kind\":" + (try parent.json(kind)) + ",\"phase\":\"legacy\",\"argv\":" + (try parent.json(argv)) + "}\n"
                    script += "if [ \"$#\" -eq \(argv.count) ] && \(terms); then\nprintf \(parent.quote(record)) \"$$\" > \(parent.quote(logs.path))/\"$$-\(kind).json\" || exit 94\nprintf 'ready\\n' > \(parent.quote(logs.path))/\"$$-\(kind).ready\" || exit 94\nprintf '%s' \(parent.quote(out))\nprintf '%s' \(parent.quote(err)) >&2\nexit \(code)\nfi\n"
                }
            }
            script += "printf '{\"pid\":%s,\"kind\":\"unexpected\",\"phase\":\"unexpected\",\"argv\":[]}\\n' \"$$\" > \(parent.quote(logs.path))/\"$$-unexpected.json\" || exit 94\nprintf 'ready\\n' > \(parent.quote(logs.path))/\"$$-unexpected.ready\" || exit 94\nexit 93\n"
            try Data(script.utf8).write(to: executable, options: [.withoutOverwriting])
            try fm.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)
            defaultsName = "dashboard-host-scope-" + UUID().uuidString
            defaults = try XCTUnwrap(UserDefaults(suiteName: defaultsName))
            defaults.set("overview", forKey: RoadmapTabPrefs.defaultTabKey)
            defaults.set("{}", forKey: RoadmapTabPrefs.perProjectKey)
            previousKnown = TranscriptDoc.knownProjectNames
            TestPrefsOverride.active = defaults
            model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults), synchronizeManifestPreferences: false,
                manifestMirrorSync: { _ in XCTFail("INSTRUMENT_INVALID: manifest mirror writer") })
            model.commandemPath = executable.path
            model.projects = [try JSONDecoder().decode(CommandemProject.self, from: JSONSerialization.data(withJSONObject: ["name": a, "working_dir": projectDirectory.path]))]
            props = Props(a)
            let store = ResizableSectionsStore(defaults: defaults, read: { nil }, write: { _ in XCTFail("INSTRUMENT_INVALID: layout persistence") })
            _ = NSApplication.shared
            window = Window(contentRect: NSRect(x: -10000, y: -10000, width: 960, height: 760), styleMask: [.titled], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false; window.animationBehavior = .none
            container = NSView(frame: NSRect(x: 0, y: 0, width: 960, height: 760))
            ownedHost = NSHostingView(rootView: AnyView(Host(props: props, model: model, store: store, commits: commits)
                .defaultAppStorage(defaults).environment(\.accessibilityEnabled, true)))
            host.frame = container.bounds; host.autoresizingMask = [.width, .height]
            container.addSubview(host); window.contentView = container
            _ = ProjectNewsLifecycleTrace.drain()
            // Owned offscreen window only. Never key/main/front or owner input.
            window.setIsVisible(true)
        }
        func rows() throws -> [Record] {
            let urls = try FileManager.default.contentsOfDirectory(at: logs, includingPropertiesForKeys: nil)
            guard urls.count <= 128 else { throw Invalid(code: "invocation-budget") }
            var result: [Record] = []
            for url in urls where url.pathExtension == "json" {
                let ready = url.deletingPathExtension().appendingPathExtension("ready")
                guard FileManager.default.fileExists(atPath: ready.path) else { continue }
                for item in [url, ready] {
                    var st = stat()
                    guard Darwin.lstat(item.path, &st) == 0,
                          st.st_mode & mode_t(S_IFMT) == mode_t(S_IFREG),
                          st.st_uid == geteuid(), st.st_mode & 0o7777 == 0o600,
                          st.st_size <= 4096 else { throw Invalid(code: "record-shape") }
                }
                guard try Data(contentsOf: ready) == Data("ready\n".utf8) else { throw Invalid(code: "record-not-complete") }
                result.append(try JSONDecoder().decode(Record.self, from: Data(contentsOf: url)))
            }
            guard result.count <= 64 else { throw Invalid(code: "invocation-budget") }
            return result
        }
        func dashboards() throws -> [Record] { try rows().filter { $0.kind == "dashboard" } }
        func native() throws -> [NSView] {
            var result: [NSView] = [], queue = [host as NSView]
            while let view = queue.popLast() {
                guard result.count < 512, view.window === window else { throw Invalid(code: "owned-native-tree") }
                result.append(view); queue.append(contentsOf: view.subviews)
            }
            return result
        }
        func document(_ marker: String) throws -> Bool {
            try native().compactMap { $0 as? NSTextView }.contains { $0.accessibilityIdentifier() == "project.dashboard.document" && $0.string.contains(marker) }
        }
        func text(_ needle: String) throws -> Bool {
            var queue: [NSObject] = [host], seen: Set<ObjectIdentifier> = []
            while let node = queue.popLast() {
                guard seen.count < 1024 else { throw Invalid(code: "ax-budget") }
                guard seen.insert(ObjectIdentifier(node)).inserted else { continue }
                if let v = node as? NSView {
                    guard v.window === window else { throw Invalid(code: "foreign-view") }
                    if let t = v as? NSTextView, t.string.contains(needle) { return true }
                    if let t = v as? NSTextField, t.stringValue.contains(needle) { return true }
                    queue.append(contentsOf: v.subviews)
                }
                for name in ["accessibilityValue", "accessibilityLabel", "accessibilityTitle"] {
                    let selector = NSSelectorFromString(name)
                    if node.responds(to: selector), let value = node.perform(selector)?.takeUnretainedValue() as? String, value.contains(needle) { return true }
                }
                if node is any NSAccessibilityProtocol {
                    // Keep Objective-C children untyped until individual NSObject filtering.
                    // A navigation child may be NSAccessibilityScrollerPart.
                    var arrays: [NSArray] = []
                    for name in ["accessibilityChildren", "accessibilityChildrenInNavigationOrder"] {
                        let selector = NSSelectorFromString(name)
                        guard node.responds(to: selector) else { throw Invalid(code: "ax-child-selector") }
                        let raw = node.perform(selector)?.takeUnretainedValue()
                        guard raw == nil || raw is NSArray else { throw Invalid(code: "ax-child-array-shape") }
                        arrays.append((raw as? NSArray) ?? NSArray())
                    }
                    // Preserve the original combined raw-child count, including non-NSObject values.
                    guard arrays[0].count <= 128, arrays[1].count <= 128 - arrays[0].count else {
                        throw Invalid(code: "ax-child-budget")
                    }
                    for children in arrays {
                        for child in children {
                            if let child = child as? NSObject { queue.append(child) }
                        }
                    }
                }
            }
            return false
        }
        func collectVisibility() throws {
            let probes = try native().compactMap { $0 as? ProjectNewsVisibilityNSView }
            guard probes.count == 1 else { throw Invalid(code: "root-probe-not-unique") }
            let token = String(ObjectIdentifier(probes[0]).hashValue)
            if let probeObject, probeObject != token { throw Invalid(code: "root-probe-replaced") }
            probeObject = token
            observedProbe = probes[0]
            let receipt = ProjectNewsLifecycleTrace.drain()
            guard !receipt.overflow else { throw Invalid(code: "trace-overflow") }
            for line in receipt.lines where line.contains("event=dashboard.invalidate.observe ") {
                try retainRootInvalidation(line)
            }
            for line in receipt.lines where line.contains("event=probe.deliver ") {
                guard line.contains("object=" + token + " "), deliveries.count < 64 else { throw Invalid(code: "foreign-probe-delivery") }
                if line.hasSuffix("visible=true") { deliveries.append(true) }
                else if line.hasSuffix("visible=false") { deliveries.append(false) }
                else { throw Invalid(code: "bad-visibility-receipt") }
            }
        }
        func until(_ code: String, _ condition: () throws -> Bool) async throws {
            let deadline = Date().addingTimeInterval(6)
            repeat {
                host.layoutSubtreeIfNeeded()
                try collectVisibility()
                if try condition() { return }
                try await Task.sleep(nanoseconds: 10_000_000)
            } while Date() < deadline
            XCTFail("UNRESOLVED_OR_FAIL: " + code)
            throw Invalid(code: code)
        }
        func held(_ phase: String) async throws -> Record {
            try await until("actual-gated-dashboard-argv-not-delivered-" + phase) { try dashboards().contains { $0.phase == phase } }
            let record = try XCTUnwrap(try dashboards().first { $0.phase == phase })
            let birth = try XCTUnwrap(Self.birth(record.pid), "Owned FIFO must still hold exact dashboard child")
            births[record.pid] = birth
            return record
        }
        func release(_ b: Bool = false) {
            var bytes = Array("release\n".utf8)
            let fd = b ? gateB : gateA
            XCTAssertEqual(Darwin.write(fd, &bytes, bytes.count), bytes.count)
        }
        func phase(_ phase: String) throws { try Data((phase + "\n").utf8).write(to: modeA) }
        func tick() -> Commits.Key {
            props.revision += 1
            model.lastUpdated = Date(timeIntervalSince1970: 1_800_000_000 + Double(props.revision))
            return .init(project: props.projectBytes, revision: props.revision, update: model.lastUpdated)
        }
        func observe(_ key: Commits.Key) async throws { try await until("observable-native-commit-not-delivered") { commits.keys.contains(key) } }
        func observeRootInvalidation(_ key: Commits.Key, visible: Bool) async throws {
            guard let update = key.update else { throw Invalid(code: "root-callback-expected-epoch") }
            let expectedEpoch = String(update.timeIntervalSince1970.bitPattern, radix: 16)
            try await until("actual-root-invalidation-callback-not-delivered") {
                let matches = self.rootInvalidations.filter { $0.epoch == expectedEpoch }
                guard matches.count <= 1 else { throw Invalid(code: "duplicate-root-callback-epoch") }
                guard let receipt = matches.first else { return false }
                guard receipt.owner == self.rootControllerObject, receipt.visible == visible,
                      receipt.overview, !receipt.preview else {
                    throw Invalid(code: "root-callback-scope-or-state")
                }
                // The same MainActor callback has no suspension after recording, so it
                // has returned through its original guard before this observer can run.
                return true
            }
        }
        func visible(_ wanted: Bool, after index: Int) async throws {
            try await until("actual-root-probe-visibility-not-delivered") { deliveries.dropFirst(index).contains(wanted) }
        }
        func oldChildGone(_ record: Record) -> Bool {
            guard let birth = births[record.pid] else { return false }
            return Self.oldPIDAbsentOrReused(record.pid, recordedBirth: birth)
        }
        func cleanup() async throws {
            window.orderOut(nil); host.rootView = AnyView(EmptyView()); window.contentView = nil; window.close()
            // Release only the fixture-owned native hierarchy; never call probe dismantle directly.
            host.removeFromSuperview()
            ownedHost = nil
            release(); release(true)
            let end = Date().addingTimeInterval(3)
            var done = false
            repeat {
                let records = try rows()
                let recordFiles = try FileManager.default.contentsOfDirectory(at: logs, includingPropertiesForKeys: nil)
                done = observedProbe == nil && recordFiles.count == records.count * 2 && records.allSatisfy { row in
                    Self.oldPIDAbsentOrReused(row.pid, recordedBirth: births[row.pid])
                }
                if done { break }
                try await Task.sleep(nanoseconds: 10_000_000)
            } while Date() < end
            guard done, TestPrefsOverride.active === defaults else {
                XCTFail("INSTRUMENT_INVALID: child closure/probe retirement/private preference ownership unresolved; retain evidence and override until owned process exit")
                return
            }
            _ = Darwin.close(gateA); _ = Darwin.close(gateB)
            TestPrefsOverride.active = nil
            defaults.removePersistentDomain(forName: defaultsName)
            TranscriptDoc.knownProjectNames = previousKnown
            let report: [String: Any] = ["dashboard_receipts": try dashboards().count, "recorded_owned_direct_children_absent": true,
                "probe_deliveries": deliveries, "observed_root_probe_retired": true, "private_suite_retired": true]
            let data = try JSONSerialization.data(withJSONObject: report, options: [.sortedKeys])
            try data.write(to: root.appendingPathComponent("cleanup.json"), options: [.withoutOverwriting])
            // Retain only this owned evidence directory for root collection.
        }
        private static func oldPIDAbsentOrReused(_ pid: Int32, recordedBirth: String?) -> Bool {
            guard pid > 1 else { return false }
            errno = 0
            let probe = Darwin.kill(pid, 0)
            let probeErrno = errno
            if probe == -1 { return probeErrno == ESRCH }
            guard probe == 0, let recordedBirth, let currentBirth = Self.birth(pid) else { return false }
            return currentBirth != recordedBirth
        }
        static func birth(_ pid: Int32) -> String? {
            var info = kinfo_proc(), length = MemoryLayout<kinfo_proc>.size
            var mib: [Int32] = [CTL_KERN, KERN_PROC, KERN_PROC_PID, pid]
            let status = mib.withUnsafeMutableBufferPointer { sysctl($0.baseAddress, UInt32($0.count), &info, &length, nil, 0) }
            guard status == 0, length == MemoryLayout<kinfo_proc>.size else { return nil }
            let start = info.kp_proc.p_un.__p_starttime
            return "\(start.tv_sec).\(start.tv_usec)"
        }
    }
    private func fixture(spelling: FixtureSpelling = .canonicalUnicode) throws -> Fixture {
        let root = try admittedRoot() // Before suite/model/NSApp/files/process construction.
        let f = try Fixture(parent: self, admitted: root, spelling: spelling)
        addTeardownBlock { @MainActor in try await f.cleanup() }
        return f
    }

    func testExactProjectBytesRetireOldCacheAndCancelHeldARequest() async throws {
        let f = try fixture()
        XCTAssertEqual(f.a, f.b, "Swift canonical-equivalence opposed calibration")
        XCTAssertNotEqual(Data(f.a.utf8), Data(f.b.utf8), "Exact byte treatment differs")
        try await exerciseProjectRetirement(f)
    }

    /// Separate ASCII receiving-route control; it does not replace the Unicode failure or byte fence.
    func testASCIIRealRouteRetiresOldCacheAndCancelsHeldARequest() async throws {
        let f = try fixture(spelling: .distinctASCII)
        XCTAssertTrue(f.a.utf8.allSatisfy { $0 < 128 } && f.b.utf8.allSatisfy { $0 < 128 })
        XCTAssertNotEqual(f.a, f.b, "ASCII projects are distinct, not canonical-equivalent")
        XCTAssertNotEqual(Data(f.a.utf8), Data(f.b.utf8), "Separate exact-byte contexts still required")
        try await exerciseProjectRetirement(f)
    }

    private func exerciseProjectRetirement(_ f: Fixture) async throws {
        let first = try await f.held("first")
        XCTAssertEqual(first.argv, ["projects", "dashboard", f.a, "--json"])
        XCTAssertTrue(Data(first.argv[2].utf8) == Data(f.a.utf8))
        f.release()
        try await f.until("first-A-native-marker-not-published") { try f.document(f.first) }
        try f.phase("late"); _ = f.tick()
        let old = try await f.held("late")
        let nativeOwner = ObjectIdentifier(f.host)
        f.model.projects = [try JSONDecoder().decode(CommandemProject.self, from: JSONSerialization.data(withJSONObject: ["name": f.b, "working_dir": f.projectDirectory.path]))]
        f.props.projectBytes = Data(f.b.utf8)
        let commit = f.tick()
        try await f.observe(commit)
        let current = try await f.held("B")
        XCTAssertEqual(ObjectIdentifier(f.host), nativeOwner)
        XCTAssertEqual(current.argv.count, 4)
        XCTAssertEqual(current.argv, ["projects", "dashboard", f.b, "--json"])
        XCTAssertTrue(Data(current.argv[2].utf8) == Data(f.b.utf8), "Actual fixed dashboard argv carries B bytes")
        XCTAssertTrue(f.oldChildGone(old), "Default Capture cancellation retired exact held A child before B admission")
        try await f.until("old-A-cache-not-retired-after-B-request") { try !f.document(f.first) && !f.document(f.late) }
        // Releasing the old FIFO now cannot resurrect the killed old child.
        // This is cancellation/cache retirement, NOT a delivered late closed-success proof.
        f.release(); f.release(true)
        try await f.until("current-B-native-marker-not-published") { try f.document(f.currentB) }
        XCTAssertFalse(try f.document(f.first)); XCTAssertFalse(try f.document(f.late))
        let calls = try f.dashboards()
        XCTAssertEqual(calls.count, 3)
        XCTAssertEqual(calls.map(\.phase).sorted(), ["B", "first", "late"])
        XCTAssertFalse(try f.rows().contains { $0.kind == "unexpected" })
    }

    func testDeliveredWindowAndAncestorHideGateRefreshUntilVisible() async throws {
        let f = try fixture()
        try await exerciseVisibilityCallbacks(f)
    }

    /// Separate ASCII visibility/stream control; Unicode default behavior remains independently recorded.
    func testASCIIRealRouteDeliveredWindowAndAncestorHideGateRefreshUntilVisible() async throws {
        let f = try fixture(spelling: .distinctASCII)
        XCTAssertTrue(f.a.utf8.allSatisfy { $0 < 128 } && f.b.utf8.allSatisfy { $0 < 128 })
        XCTAssertNotEqual(f.a, f.b, "ASCII visibility control uses distinct project identities")
        try await exerciseVisibilityCallbacks(f)
    }

    private func exerciseVisibilityCallbacks(_ f: Fixture) async throws {
        _ = try await f.held("first"); f.release()
        try await f.until("visible-control-marker-not-published") { try f.document(f.first) }
        for (index, ancestor) in [false, true].enumerated() {
            let before = try f.dashboards().count
            let hideReceipt = f.deliveries.count
            if ancestor { f.container.isHidden = true } else { f.window.orderOut(nil) }
            try await f.visible(false, after: hideReceipt)
            try await f.until("root-hidden-state-not-rendered") { try f.text("Overview unavailable for this project") }
            let hiddenCommit = f.tick()
            try await f.observe(hiddenCommit) // Delivered native prop/model transaction, not a sleep interval.
            try await f.observeRootInvalidation(hiddenCommit, visible: false)
            XCTAssertEqual(try f.dashboards().count, before)
            let showReceipt = f.deliveries.count
            if ancestor { f.container.isHidden = false } else { f.window.setIsVisible(true) }
            try await f.visible(true, after: showReceipt)
            try await f.until("visible-cache-or-forbidden-hidden-refresh-unresolved") {
                try f.text("Saved observations; liveness is not verified") || f.dashboards().count > before
            }
            XCTAssertEqual(try f.dashboards().count, before, "Hidden stream invalidation must not queue an automatic Dashboard refresh")
            let phase = "refresh\(index + 1)"
            try f.phase(phase)
            let visibleCommit = f.tick()
            try await f.observe(visibleCommit)
            try await f.observeRootInvalidation(visibleCommit, visible: true)
            let call = try await f.held(phase)
            XCTAssertTrue(Data(call.argv[2].utf8) == Data(f.a.utf8))
            f.release()
            try await f.until("visible-refresh-opposite-not-published") { try f.document("synthetic-host-" + phase) }
            XCTAssertEqual(try f.dashboards().count, before + 1)
        }
        XCTAssertFalse(f.window.isKeyWindow); XCTAssertFalse(f.window.isMainWindow)
        XCTAssertFalse(try f.rows().contains { $0.kind == "unexpected" })
    }
}
