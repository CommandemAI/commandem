import AppKit
import Darwin
import Foundation
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Checks a known project without a manifest through the Overview host and
/// dashboard receiving seam; absent APIs do not establish a semantic failure.
@MainActor
final class ProjectDashboardMissingManifestMountedTests: XCTestCase {
    private struct Invalid: Error { let code: String }
    private struct Record: Decodable {
        let pid: Int32
        let kind: String
        let argv: [String]
        let intendedExit: Int32
    }
    private final class Window: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
    }
    private func require(_ condition: Bool, _ code: String) throws {
        guard condition else { throw Invalid(code: code) }
    }
    /// Content-free metadata for the already lstat-qualified private root only.
    /// These text transforms classify a refusal; they NEVER admit a root.
    private func ownedRootURLFacts(_ raw: String, _ root: URL, _ initial: stat) -> String {
        let urlPath = root.path
        let resolved = root.resolvingSymlinksInPath().path
        func exact(_ a: String, _ b: String) -> Bool { a.utf8.elementsEqual(b.utf8) }
        func trimOneSlash(_ value: String) -> String {
            value.utf8.count > 1 && value.hasSuffix("/") ? String(value.dropLast()) : value
        }
        func stripPrivatePrefix(_ value: String) -> String {
            value.hasPrefix("/private/") ? String(value.dropFirst(8)) : value
        }
        func shape(_ value: stat) -> Bool {
            value.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR)
                && value.st_uid == geteuid() && value.st_mode & 0o7777 == 0o700
        }
        func identity(_ a: stat, _ b: stat) -> Bool { a.st_dev == b.st_dev && a.st_ino == b.st_ino }
        var rawNow = stat(), resolvedNow = stat()
        let rawStatOK = Darwin.lstat(raw, &rawNow) == 0
        let resolvedStatOK = Darwin.lstat(resolved, &resolvedNow) == 0
        let facts: [String: Any] = [
            "kind": "owned-root-url-shape-v1",
            "rawUTF8Bytes": raw.utf8.count, "urlPathUTF8Bytes": urlPath.utf8.count,
            "resolvedUTF8Bytes": resolved.utf8.count, "urlHasDirectoryPath": root.hasDirectoryPath,
            "rawHasTrailingSlash": raw.hasSuffix("/"), "resolvedHasTrailingSlash": resolved.hasSuffix("/"),
            "rawEqualsURLPathUTF8": exact(raw, urlPath), "rawEqualsResolvedUTF8": exact(raw, resolved),
            "swiftResolvedEqualsRaw": resolved == raw,
            "rawPrivatePrefix": raw.hasPrefix("/private/"), "resolvedPrivatePrefix": resolved.hasPrefix("/private/"),
            "trailingSlashOnlyDifference": !exact(raw, resolved) && exact(trimOneSlash(raw), trimOneSlash(resolved)),
            "privatePrefixOnlyDifference": !exact(raw, resolved) && exact(stripPrivatePrefix(raw), stripPrivatePrefix(resolved)),
            "equalAfterBothDiagnosticTransforms": exact(trimOneSlash(stripPrivatePrefix(raw)), trimOneSlash(stripPrivatePrefix(resolved))),
            "initialOwnedDirectory0700": shape(initial),
            "rawStatOK": rawStatOK, "resolvedStatOK": resolvedStatOK,
            "rawNowOwnedDirectory0700": rawStatOK && shape(rawNow),
            "resolvedNowOwnedDirectory0700": resolvedStatOK && shape(resolvedNow),
            "rawNowMatchesInitialIdentity": rawStatOK && identity(initial, rawNow),
            "resolvedNowMatchesInitialIdentity": resolvedStatOK && identity(initial, resolvedNow),
            "rawAndResolvedSameIdentity": rawStatOK && resolvedStatOK && identity(rawNow, resolvedNow)
        ]
        guard let encoded = try? JSONSerialization.data(withJSONObject: facts, options: [.sortedKeys]) else {
            return " owned-root-metadata-encode-failed"
        }
        return " " + String(decoding: encoded, as: UTF8.self)
    }
    /// No environment mutation. Root binds a dedicated private native process.
    private func admittedRoot() throws -> URL {
        let env = ProcessInfo.processInfo.environment
        guard let raw = env["COMMANDEM_DASHBOARD_MISSING_MANIFEST_ROOT"] else {
            throw XCTSkip("Opt-in missing-manifest mounted fixture needs a root-bound private process")
        }
        let root = URL(fileURLWithPath: raw, isDirectory: true)
        var info = stat()
        try require(raw.hasPrefix("/") && Darwin.lstat(raw, &info) == 0
                    && info.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR)
                    && info.st_uid == geteuid() && info.st_mode & 0o7777 == 0o700,
                    "owned-root-shape")
        try require(root.resolvingSymlinksInPath().path == raw, "physical-owned-root" + ownedRootURLFacts(raw, root, info))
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
        return root
    }
    private func quote(_ value: String) -> String { "'" + value.replacingOccurrences(of: "'", with: "'\\''") + "'" }
    private func json(_ object: Any) throws -> String {
        String(decoding: try JSONSerialization.data(withJSONObject: object, options: [.sortedKeys]), as: UTF8.self)
    }
    private func section(status: String, reason: String) -> [String: Any] {
        ["status": status, "as_of": NSNull(), "reason": reason, "rows": [], "has_more": false]
    }
    private func dashboard(project: String, directory: URL, marker: String) throws -> Data {
        let body: [String: Any] = [
            "schema_version": 1, "project": ["name": project, "working_dir": directory.path],
            "observed_at": "2026-11-02T12:00:00Z",
            "tracker": section(status: "unavailable", reason: marker),
            "account_slots": ["status": "unavailable", "reason": "Synthetic slots unknown", "used": NSNull(), "limit": NSNull()],
            "missions": section(status: "missing", reason: "Synthetic known project has no commandem.toml"),
            "news": section(status: "unavailable", reason: "Synthetic News source unavailable"),
            "needs_you": section(status: "unavailable", reason: "Synthetic Inbox source unavailable"),
            "health": ["status": "unavailable", "as_of": NSNull(), "reason": "Synthetic saved health unavailable", "project": NSNull()],
            "usage": section(status: "unavailable", reason: "Synthetic usage unavailable"),
            "sources": ["manifest": ["status": "missing", "as_of": NSNull(), "reason": "Synthetic manifest missing"]],
            "limits": ["Synthetic saved observations only; no liveness or dispatch authority"]
        ]
        return try JSONSerialization.data(withJSONObject: body, options: [.sortedKeys])
    }
    private func fakeCLI(at executable: URL, records: URL, project: String, response: Data) throws {
        let news: [String: Any] = ["project": project, "snapshot_id": "synthetic-empty-news",
            "observed_from": "2026-11-02T12:00:00Z", "observed_at": "2026-11-02T12:00:00Z",
            "refresh_ms": 15000, "coverage": "recent_retained_snapshot", "older": "not_supported",
            "limit": ProjectNewsSessions.newsRowLimit, "git_commit_limit": 10,
            "count": 0, "stale_runs_dropped": 0, "events": []]
        let routes: [(String, [String], String, String, Int32)] = [
            ("roadmap-missing", ["roadmap", project, "--json"], "", "no commandem.toml\n", 1),
            ("dashboard", ["projects", "dashboard", project, "--json"], String(decoding: response, as: UTF8.self), "", 0),
            ("news", ["activity", project, "--news-json", "--limit", String(ProjectNewsSessions.newsRowLimit)], try json(news), "", 0),
            ("comments", ["comment", "thread", project, "--counts", "--json"], "{\"local_comment_counts\":[]}", "", 0),
            ("health", ["health", project, "--json"], "{\"projects\":[]}", "", 0)
        ]
        var script = "#!/bin/sh\nset -C\n"
        // Only shell builtins; no child pipeline/background job or real CLI fallback.
        for (kind, args, stdout, stderr, status) in routes {
            let terms = args.enumerated().map { "[ \"$\($0.offset + 1)\" = \(quote($0.element)) ]" }
            script += "if [ \"$#\" -eq \(args.count) ] && " + terms.joined(separator: " && ") + "; then\n"
            let record = "{\"pid\":%s,\"kind\":" + String((try json([kind])).dropFirst().dropLast())
                + ",\"argv\":" + (try json(args)) + ",\"intendedExit\":\(status)}\n"
            script += "printf \(quote(record)) \"$$\" > \(quote(records.path))/\"$$\".json || exit 94\n"
            script += "printf '%s' \(quote(stdout))\nprintf '%s' \(quote(stderr)) >&2\nexit \(status)\nfi\n"
        }
        script += "printf '{\"pid\":%s,\"kind\":\"unexpected\",\"argv\":[],\"intendedExit\":93}\\n' \"$$\" > "
            + quote(records.path) + "/\"$$\".json\nexit 93\n"
        try Data(script.utf8).write(to: executable, options: [.withoutOverwriting])
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)
    }
    private func records(_ directory: URL) throws -> [String: Record] {
        let urls = try FileManager.default.contentsOfDirectory(at: directory, includingPropertiesForKeys: nil)
        try require(urls.count <= 64, "invocation-budget")
        return try Dictionary(uniqueKeysWithValues: urls.map { url in
            var s = stat()
            try require(url.pathExtension == "json" && Darwin.lstat(url.path, &s) == 0
                        && s.st_mode & mode_t(S_IFMT) == mode_t(S_IFREG) && s.st_size <= 4096, "record-shape")
            return (url.lastPathComponent, try JSONDecoder().decode(Record.self, from: Data(contentsOf: url)))
        })
    }
    private func descendants(_ root: NSView) throws -> [NSView] {
        var result: [NSView] = [], queue = [root]
        while let view = queue.popLast() {
            try require(result.count < 512, "native-tree-budget")
            result.append(view); queue.append(contentsOf: view.subviews)
        }
        return result
    }
    /// Only reads fixed synthetic text; never dumps an owner/native tree.
    private func hasOwnedText(_ needle: String, root: NSView, window: NSWindow) throws -> Bool {
        var queue: [NSObject] = [root], seen: Set<ObjectIdentifier> = []
        while !queue.isEmpty {
            try require(seen.count < 1024, "ax-tree-budget")
            let node = queue.removeFirst()
            guard seen.insert(ObjectIdentifier(node)).inserted else { continue }
            if let view = node as? NSView {
                try require(view.window === window, "foreign-native-tree")
                if let text = view as? NSTextView, text.string.contains(needle) { return true }
                if let text = view as? NSTextField, text.stringValue.contains(needle) { return true }
                queue.append(contentsOf: view.subviews)
            }
            for selector in ["accessibilityValue", "accessibilityLabel", "accessibilityTitle"] {
                let s = NSSelectorFromString(selector)
                if node.responds(to: s), let text = node.perform(s)?.takeUnretainedValue() as? String,
                   text.contains(needle) { return true }
            }
            if node is any NSAccessibilityProtocol {
                // Read the Objective-C arrays without a typed Swift element bridge:
                // AppKit may return NSAccessibilityScrollerPart for navigation children.
                for name in ["accessibilityChildren", "accessibilityChildrenInNavigationOrder"] {
                    let selector = NSSelectorFromString(name)
                    try require(node.responds(to: selector), "ax-child-selector")
                    let raw = node.perform(selector)?.takeUnretainedValue()
                    try require(raw == nil || raw is NSArray, "ax-child-array-shape")
                    let children = raw as? NSArray
                    try require((children?.count ?? 0) <= 64, "ax-child-budget")
                    if let children {
                        for child in children {
                            if let child = child as? NSObject { queue.append(child) }
                        }
                    }
                }
            }
        }
        return false
    }

    func testKnownProjectWithoutManifestStillPublishesTruthfulOverview() async throws {
        let admission = try admittedRoot() // Refuse before defaults/NSApp/files/process construction.
        try require(RoadmapTab(rawValue: "overview") != nil, "minimal-tab-api-not-selected")
        let fm = FileManager.default
        let owned = admission.appendingPathComponent("missing-manifest-" + UUID().uuidString)
        try fm.createDirectory(at: owned, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        let projectDirectory = owned.appendingPathComponent("project")
        let logs = owned.appendingPathComponent("records")
        for directory in [projectDirectory, logs] {
            try fm.createDirectory(at: directory, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        }
        let project = "synthetic-no-manifest-" + UUID().uuidString
        let marker = "synthetic-dashboard-delivery-" + UUID().uuidString
        let response = try dashboard(project: project, directory: projectDirectory, marker: marker)
        let decoded = try ProjectDashboardSnapshot.decode(response, expectedProject: project,
                                                          expectedWorkingDirectory: projectDirectory.path)
        try require(decoded.missions.status.rawValue == "missing" && decoded.missions.rows.isEmpty,
                    "typed-missing-treatment")
        let executable = owned.appendingPathComponent("owned-fake-commandem")
        try fakeCLI(at: executable, records: logs, project: project, response: response)
        let defaultsName = "dashboard-missing-manifest-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: defaultsName))
        var window: Window?, host: NSHostingView<AnyView>?
        weak var hostWitness: NSHostingView<AnyView>?
        weak var windowWitness: Window?
        let oldKnownProjects = TranscriptDoc.knownProjectNames
        var armed = false
        // Retain owned evidence files, never delete while a receiving child may exist.
        addTeardownBlock { @MainActor in
            if let window {
                if window.contentView === host, !window.isVisible, !window.isKeyWindow, !window.isMainWindow {
                    host?.rootView = AnyView(EmptyView())
                    window.contentView = nil; window.close()
                } else {
                    XCTFail("INSTRUMENT_INVALID: owned window changed; foreign cleanup refused; keep private preference owner until process exit")
                    return
                }
            }
            host = nil; window = nil
            let end = Date().addingTimeInterval(3)
            var stableSince = Date(), lastCount = -1, closed = false
            while Date() < end {
                let rows = try self.records(logs)
                let allAbsent = rows.values.allSatisfy { $0.pid > 1 && Darwin.kill($0.pid, 0) == -1 && errno == ESRCH }
                if rows.count != lastCount { stableSince = Date(); lastCount = rows.count }
                if allAbsent && hostWitness == nil && windowWitness == nil && Date().timeIntervalSince(stableSince) >= 0.3 { closed = true; break }
                try await Task.sleep(nanoseconds: 20_000_000)
            }
            guard closed else {
                XCTFail("INSTRUMENT_INVALID: owned child closure/quiet period unqualified; retain private preferences/evidence until process exit")
                return
            }
            if armed {
                guard TestPrefsOverride.active === defaults else {
                    XCTFail("INSTRUMENT_INVALID: foreign preference owner; no override mutation")
                    return
                }
                TestPrefsOverride.active = nil
            }
            defaults.removePersistentDomain(forName: defaultsName)
            if TranscriptDoc.knownProjectNames == Set([project]) { TranscriptDoc.knownProjectNames = oldKnownProjects }
        }
        // Healthy receiving control uses the REAL selected dashboard boundary.
        // Its logs are excluded from later mounted-route treatment counts.
        let control = await ProjectNewsTransport.readProjectDashboard(executable: executable.path, project: project)
        try require(control.ok && control.closed && control.exitCode == 0, "healthy-receiver-control")
        let received = try ProjectDashboardSnapshot.decode(control.output, expectedProject: project,
                                                           expectedWorkingDirectory: projectDirectory.path)
        try require(received.tracker.reason == marker, "healthy-typed-callback")
        let controlRecords = try records(logs)
        try require(controlRecords.values.filter { $0.kind == "dashboard" }.count == 1, "exact-control-argv")
        defaults.set("overview", forKey: RoadmapTabPrefs.defaultTabKey)
        defaults.set("{}", forKey: RoadmapTabPrefs.perProjectKey)
        TestPrefsOverride.active = defaults; armed = true
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
            synchronizeManifestPreferences: false,
            manifestMirrorSync: { _ in XCTFail("INSTRUMENT_INVALID: manifest mirror writer") })
        model.commandemPath = executable.path
        model.projects = [try JSONDecoder().decode(CommandemProject.self,
            from: JSONSerialization.data(withJSONObject: ["name": project, "working_dir": projectDirectory.path]))]
        let store = ResizableSectionsStore(defaults: defaults, read: { nil },
            write: { _ in XCTFail("INSTRUMENT_INVALID: layout persistence during observation") })
        _ = NSApplication.shared
        let ownedWindow = Window(contentRect: NSRect(x: -10000, y: -10000, width: 960, height: 720),
                                 styleMask: [.titled], backing: .buffered, defer: false)
        ownedWindow.isReleasedWhenClosed = false; ownedWindow.animationBehavior = .none
        let ownedHost = NSHostingView(rootView: AnyView(
            RoadmapView(project: project, model: model,
                        dashboardVisibilityPolicy: .attachedForTesting, sectionsStore: store)
                .defaultAppStorage(defaults).environment(\.accessibilityEnabled, true)))
        window = ownedWindow; host = ownedHost
        windowWitness = ownedWindow; hostWitness = ownedHost
        ownedWindow.contentView = ownedHost
        let deadline = Date().addingTimeInterval(8)
        var document: NSTextView?
        while Date() < deadline {
            ownedHost.layoutSubtreeIfNeeded()
            document = try descendants(ownedHost).compactMap { $0 as? NSTextView }.first {
                $0.accessibilityIdentifier() == "project.dashboard.document" && $0.string.contains(marker)
            }
            if document != nil { break }
            try await Task.sleep(nanoseconds: 20_000_000)
        }
        let mountedRecords = try records(logs).filter { controlRecords[$0.key] == nil }.map(\.value)
        try require(!fm.fileExists(atPath: projectDirectory.appendingPathComponent("commandem.toml").path)
                    && !fm.fileExists(atPath: projectDirectory.appendingPathComponent("polaris.toml").path), "manifest-absence-retained")
        try require(mountedRecords.contains { $0.kind == "roadmap-missing" && $0.argv == ["roadmap", project, "--json"]
            && $0.intendedExit == 1 }, "actual-roadmap-missing-treatment-not-delivered")
        try require(!mountedRecords.contains { $0.kind == "unexpected" }, "unexpected-product-command")
        guard let document else {
            let oldEmpty = try hasOwnedText("No commandem.toml yet", root: ownedHost, window: ownedWindow)
            if oldEmpty {
                XCTFail("SEMANTIC_RED: actual missing-manifest state hides Overview after delivered roadmap failure; healthy dashboard receiver control passed")
            } else {
                XCTFail("INSTRUMENT_UNRESOLVED: no published dashboard marker or calibrated legacy missing-manifest text; do not convict noManifest guard")
            }
            return
        }
        try require(mountedRecords.contains { $0.kind == "dashboard" && $0.argv == ["projects", "dashboard", project, "--json"] },
                    "mounted-dashboard-route-not-delivered")
        for heading in ["Needs you", "Agent tracker", "Now / Next", "Project news", "Health"] {
            XCTAssertTrue(document.string.contains(heading), "Missing actual Overview document heading")
        }
        XCTAssertTrue(document.string.contains("Nothing has been saved for this yet"))
        XCTAssertTrue(document.string.contains("Synthetic known project has no commandem.toml"))
        XCTAssertTrue(document.string.contains("Unknown"), "Unavailable facts must remain unknown")
        XCTAssertFalse(try hasOwnedText("No commandem.toml yet", root: ownedHost, window: ownedWindow),
                       "Legacy full-pane missing state must not replace Overview")
        XCTAssertFalse(ownedWindow.isVisible); XCTAssertFalse(ownedWindow.isKeyWindow)
    }
}
