#if DEBUG
import AppKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Existing-API behavioral baseline only. No proposed onCreated/API is used.
/// This witnesses actual child sheet completion/dismissal, not full Window/Home navigation.
@MainActor
final class GuidedCreationCompletionBaselineTests: XCTestCase {
    private final class Parent: ObservableObject { @Published var presented = true }
    private struct Root: View {
        @ObservedObject var parent: Parent
        let model: CommandemModel
        let name: String
        let probe: GuidedCreationFixtureProbe
        var body: some View {
            Color.clear.frame(width: 760, height: 660)
                .sheet(isPresented: $parent.presented) {
                    GuidedNewView(fixtureCreationProbe: probe, model: model,
                        fixtureBlueprints: [GuidedBlueprint(name: "workspace-blank", description: "Empty fixture workspace.")],
                        fixtureStep: .review, fixtureSelection: "workspace-blank", fixtureName: name)
                        .environment(\.accessibilityEnabled, true)
                }
        }
    }
    private struct RetainedOwnedFixture {
        let parent: Parent
        let model: CommandemModel
        let window: NSWindow
        let host: NSView
        let probe: GuidedCreationFixtureProbe
        let root: URL
        let defaults: UserDefaults
    }
    // Only a failed-join INVALID path retains these owned private fixtures.
    // Their installed State must stay alive until the XCTest process exits.
    private static var retainedOwnedFixtures: [RetainedOwnedFixture] = []
    private enum Invalid: Error { case nativeSheet, nativeCreate, action, delivery, bound, probeAdmission }
    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: frameRect.size)
        }
    }
    private var diagnoseFailure: ((String) -> Void)?
    private func wait(_ phase: String, _ predicate: () throws -> Bool) throws {
        let deadline = ProcessInfo.processInfo.systemUptime + 4
        while ProcessInfo.processInfo.systemUptime < deadline {
            do { if try predicate() { return } }
            catch { diagnoseFailure?(phase); throw error }
            RunLoop.main.run(until: Date().addingTimeInterval(0.01))
        }
        diagnoseFailure?(phase)
        throw Invalid.delivery
    }
    private func nodes(_ host: NSView) throws -> [NSObject] {
        var pending: [Any] = [host], seen = Set<ObjectIdentifier>(), found: [NSObject] = []
        while !pending.isEmpty {
            guard let object = pending.removeLast() as? NSObject,
                  seen.insert(ObjectIdentifier(object)).inserted else { continue }
            guard seen.count <= 2000 else { throw Invalid.bound }
            found.append(object)
            if let accessible = object as? any NSAccessibilityProtocol {
                pending += accessible.accessibilityChildren() ?? []
                pending += accessible.accessibilityContents() ?? []
                pending += accessible.accessibilityChildrenInNavigationOrder() ?? []
            } else { pending += (object as AnyObject).accessibilityChildren?() ?? [] }
            if let view = object as? NSView { pending += view.subviews }
        }
        return found
    }
    private func createButton(_ host: NSView) throws -> NSObject? {
        let matches = try nodes(host).filter { object in
            if let b = object as? NSButton { return b.title == "Create project" }
            guard let a = object as? any NSAccessibilityProtocol else { return false }
            return a.accessibilityRole() == .button
                && (a.accessibilityLabel() == "Create project" || a.accessibilityTitle() == "Create project")
        }
        guard matches.count <= 1 else { throw Invalid.nativeCreate }
        return matches.first
    }
    private func enabled(_ object: NSObject) throws -> Bool {
        if let button = object as? NSButton { return button.isEnabled }
        guard let a = object as? any NSAccessibilityProtocol else { throw Invalid.nativeCreate }
        return a.isAccessibilityEnabled()
    }
    private func press(_ object: NSObject) throws {
        guard try enabled(object) else { throw Invalid.nativeCreate }
        if let button = object as? NSButton {
            guard let action = button.action,
                  NSApp.sendAction(action, to: button.target, from: button) else { throw Invalid.action }
        } else {
            guard let a = object as? any NSAccessibilityProtocol else { throw Invalid.action }
            // AX may return false even when it delivers. Receipt/state below
            // are the action witness; this Boolean is not an admission gate.
            _ = a.accessibilityPerformPress()
        }
    }
    private func drain(for seconds: TimeInterval) {
        let deadline = ProcessInfo.processInfo.systemUptime + seconds
        while ProcessInfo.processInfo.systemUptime < deadline {
            RunLoop.main.run(until: Date().addingTimeInterval(0.01))
        }
    }
    private func requireOffscreen(_ window: NSWindow) throws {
        let frame = window.frame
        guard !window.isKeyWindow, !window.isMainWindow, !frame.isEmpty,
              [frame.minX, frame.minY, frame.width, frame.height].allSatisfy({ $0.isFinite }),
              !NSScreen.screens.contains(where: { $0.frame.intersects(frame) }) else { throw Invalid.nativeSheet }
    }

    // Failure-only metadata from this fixture's owned windows and fake ledger.
    // No environment/prefs dump, arbitrary AX text/value, owner window or product action.
    private func diagnosticDirectory(fixtureRoot: URL) throws -> URL {
        let directory: URL
        if let path = ProcessInfo.processInfo.environment["COMMANDEM_GUIDED_DIAGNOSTIC_DIR"] {
            // Explicit overrides retain exactly the original admission rules.
            guard path.hasPrefix("/"), URL(fileURLWithPath: path).standardizedFileURL.path == path,
                  URL(fileURLWithPath: path).resolvingSymlinksInPath().path == path else {
                throw NSError(domain: "INVALID_GUIDED_DIAGNOSTIC_DIRECTORY", code: 1)
            }
            directory = URL(fileURLWithPath: path, isDirectory: true)
        } else {
            // This path is constructed only under the UUID root made below,
            // never supplied by the caller or resolved through owner HOME.
            directory = fixtureRoot.appendingPathComponent("diagnostics", isDirectory: true)
            try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false,
                                                   attributes: [.posixPermissions: 0o700])
        }
        var entry = stat()
        guard Darwin.lstat(directory.path, &entry) == 0, entry.st_uid == getuid(),
              entry.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR),
              entry.st_mode & 0o777 == 0o700 else {
            throw NSError(domain: "INVALID_GUIDED_DIAGNOSTIC_DIRECTORY", code: 2)
        }
        return directory
    }
    private func saveDiagnostic(_ data: Data, at url: URL) throws {
        let fd = Darwin.open(url.path, O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW, mode_t(0o600))
        guard fd >= 0 else { throw NSError(domain: "INVALID_GUIDED_DIAGNOSTIC_WRITE", code: 1) }
        defer { _ = Darwin.close(fd) }
        try data.withUnsafeBytes { bytes in
            var offset = 0
            while offset < bytes.count {
                let written = Darwin.write(fd, bytes.baseAddress!.advanced(by: offset), bytes.count - offset)
                if written < 0 && errno == EINTR { continue }
                guard written > 0 else { throw NSError(domain: "INVALID_GUIDED_DIAGNOSTIC_WRITE", code: 2) }
                offset += written
            }
        }
        guard Darwin.fsync(fd) == 0 else { throw NSError(domain: "INVALID_GUIDED_DIAGNOSTIC_WRITE", code: 3) }
    }
    private func diagnosticFacts(_ window: NSWindow) -> [String: Any] {
        func frame(_ rect: NSRect) -> [Any] {
            [rect.minX, rect.minY, rect.width, rect.height].map { value -> Any in
                value.isFinite ? NSNumber(value: Double(value)) : NSNull()
            }
        }
        var facts: [String: Any] = ["class": NSStringFromClass(type(of: window)),
            "number": window.windowNumber, "visible": window.isVisible, "key": window.isKeyWindow,
            "main": window.isMainWindow, "sheet": window.isSheet, "frame": frame(window.frame),
            "attachedSheetNumber": window.attachedSheet.map { $0.windowNumber } as Any? ?? NSNull()]
        guard let root = window.contentView else { facts["contentView"] = false; return facts }
        var pending: [(NSView, Int)] = [(root, 0)], views: [[String: Any]] = []
        while !pending.isEmpty && views.count < 128 {
            let (view, depth) = pending.removeFirst()
            views.append(["class": NSStringFromClass(type(of: view)), "depth": depth,
                "frame": frame(view.frame), "hidden": view.isHidden,
                "alpha": view.alphaValue.isFinite ? Double(view.alphaValue) : -1,
                "childCount": view.subviews.count])
            if depth < 12 { pending += view.subviews.map { ($0, depth + 1) } }
        }
        facts["views"] = views; facts["viewTraversalTruncated"] = !pending.isEmpty
        do {
            let objects = try nodes(root)
            facts["axNodeCount"] = objects.count
            facts["axClasses"] = Dictionary(grouping: objects, by: { NSStringFromClass(type(of: $0)) }).mapValues(\.count)
            let allowed = Set(["Create project", "Done", "Cancel", "Next", "Refresh", "Open Files", "Open Chat"])
            facts["knownControls"] = objects.compactMap { object -> [String: Any]? in
                let ax = object as? any NSAccessibilityProtocol
                let rawValue = ax?.accessibilityValue()
                let valueText = (rawValue as? String) ?? (rawValue as? NSAttributedString)?.string
                let channels: [(String, String?)] = [("buttonTitle", (object as? NSButton)?.title),
                    ("AXLabel", ax?.accessibilityLabel()), ("AXTitle", ax?.accessibilityTitle()),
                    ("AXValue", valueText)]
                let matchedChannels = Dictionary(uniqueKeysWithValues: channels.compactMap { channel, value -> (String, String)? in
                    guard let value, allowed.contains(value) else { return nil }
                    return (channel, value)
                })
                guard !matchedChannels.isEmpty else { return nil }
                return ["matchedChannels": matchedChannels, "class": NSStringFromClass(type(of: object)),
                    "role": ax?.accessibilityRole()?.rawValue ?? "unavailable",
                    "enabled": (try? enabled(object)).map { $0 as Any } ?? NSNull()]
            }
        } catch { facts["axTraversalErrorType"] = String(describing: type(of: error)) }
        return facts
    }
    private func recordFailure(_ phase: String, directory: URL, parent: Parent,
                               model: CommandemModel, window: NSWindow, ledger: URL, name: String,
                               probe: GuidedCreationFixtureProbe) {
        do {
            let stem = "guided-failure-" + UUID().uuidString
            let raw = (try? Data(contentsOf: ledger)) ?? Data()
            let rows = try? calls(ledger)
            let expectedNew = ["new", "/Users/dev/Workspaces/" + name, "--template", "blank"]
            let knownRows = rows?.allSatisfy { $0 == expectedNew || $0 == ["status", "--json"] } == true
            var facts: [String: Any] = ["schema": "commandem.guided-baseline-failure/1", "phase": phase,
                "parentPresented": parent.presented, "window": diagnosticFacts(window),
                "projectCount": model.projects.count,
                "createdToastMatches": model.toast?.hasPrefix("Created " + name) == true,
                "ledgerExists": FileManager.default.fileExists(atPath: ledger.path),
                "ledgerBytes": raw.count, "ledgerClosedLine": raw.isEmpty || raw.last == 10,
                "ledgerParsed": rows != nil, "ledgerRows": rows?.count as Any? ?? NSNull(),
                "knownSyntheticRowsOnly": knownRows,
                "expectedNewCount": rows?.filter { $0 == expectedNew }.count as Any? ?? NSNull(),
                "statusCount": rows?.filter { $0 == ["status", "--json"] }.count as Any? ?? NSNull()]
            facts["probeInstalled"] = probe.isInstalled
            facts["probeRunning"] = probe.isRunning
            facts["probeStarts"] = probe.startCount
            facts["probeCompletions"] = probe.completionCount
            if let state = probe.snapshot {
                facts["probeState"] = ["creating": state.creating, "finished": state.finished,
                    "canCreate": state.canCreate, "progressKinds": state.progress.map { item -> String in
                        switch item { case .running: return "running"; case .ok: return "ok"
                        case .warn: return "warn"; case .fail: return "fail" }
                    }] as [String: Any]
            }
            if let sheet = window.attachedSheet { facts["attachedSheet"] = diagnosticFacts(sheet) }
            if knownRows {
                let filename = stem + "-fake-ledger.jsonl"
                try saveDiagnostic(raw, at: directory.appendingPathComponent(filename))
                facts["syntheticLedgerFile"] = filename
            }
            try saveDiagnostic(JSONSerialization.data(withJSONObject: facts, options: [.sortedKeys]),
                               at: directory.appendingPathComponent(stem + ".json"))
            FileHandle.standardError.write(Data("GUIDED_BASELINE_INVALID_PHASE phase=\(phase) diagnostic=\(stem).json\n".utf8))
        } catch {
            FileHandle.standardError.write(Data("GUIDED_BASELINE_DIAGNOSTIC_WRITE_FAILED phase=\(phase) type=\(type(of: error))\n".utf8))
        }
    }

    private func withWizard(succeeds: Bool,
        _ body: (Parent, CommandemModel, NSWindow, URL, String, URL, GuidedCreationFixtureProbe) throws -> Void) throws {
        let root = URL(fileURLWithPath: "/private/tmp", isDirectory: true)
            .appendingPathComponent("guided-completion-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        var retainOwnedFixtureUntilProcessExit = false
        var retainFailureDiagnostics = false
        defer {
            if !retainOwnedFixtureUntilProcessExit && !retainFailureDiagnostics {
                try? FileManager.default.removeItem(at: root)
            }
            if retainFailureDiagnostics {
                FileHandle.standardError.write(Data("GUIDED_BASELINE_DIAGNOSTIC_ROOT_RETAINED root=\(root.path)\n".utf8))
            }
        }
        let diagnosticRoot = try diagnosticDirectory(fixtureRoot: root)
        _ = NSApplication.shared
        let name = "created-fixture-" + UUID().uuidString.lowercased()
        let ledger = root.appendingPathComponent("calls.jsonl")
        let cli = root.appendingPathComponent("fake-commandem")
        let release = root.appendingPathComponent("release-failure")
        let releaseLiteral = String(data: try JSONSerialization.data(withJSONObject: release.path,
            options: [.fragmentsAllowed, .withoutEscapingSlashes]), encoding: .utf8)!
        let pathLiteral = String(data: try JSONSerialization.data(withJSONObject: ledger.path,
            options: [.fragmentsAllowed, .withoutEscapingSlashes]), encoding: .utf8)!
        let fake = """
        #!/usr/bin/python3
        import json, os, sys, time
        args = sys.argv[1:]
        fd = os.open(\(pathLiteral), os.O_WRONLY | os.O_CREAT | os.O_APPEND | os.O_NOFOLLOW, 0o600)
        with os.fdopen(fd, 'a') as f:
            f.write(json.dumps(args) + '\\n'); f.flush(); os.fsync(f.fileno())
        if len(args) == 4 and args[0] == 'new' and args[2:] == ['--template', 'blank']:
            if not \(succeeds ? "True" : "False"):
                deadline = time.monotonic() + 8
                while not os.path.exists(\(releaseLiteral)):
                    if time.monotonic() >= deadline:
                        sys.exit(92)
                    time.sleep(0.01)
            print('Synthetic registration complete' if \(succeeds ? "True" : "False") else 'Synthetic registration refusal')
            sys.exit(0 if \(succeeds ? "True" : "False") else 9)
        if args == ['status', '--json']:
            print('{"sources":{"polaris":[]}}')
            sys.exit(0)
        sys.exit(91)
        """
        try Data(fake.utf8).write(to: cli, options: [.withoutOverwriting])
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: cli.path)
        let suite = "guided-completion-defaults-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active; TestPrefsOverride.active = defaults
        defer {
            if !retainOwnedFixtureUntilProcessExit {
                TestPrefsOverride.active = previous
                defaults.removePersistentDomain(forName: suite)
            }
        }
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
            synchronizeManifestPreferences: false, manifestMirrorSync: { _ in XCTFail("INVALID_OWNER_MIRROR") })
        model.commandemPath = cli.path
        let parent = Parent()
        let probe = GuidedCreationFixtureProbe()
        let host = NSHostingView(rootView: Root(parent: parent, model: model, name: name, probe: probe)
            .defaultAppStorage(defaults).environment(\.accessibilityEnabled, true))
        host.frame = NSRect(x: 0, y: 0, width: 760, height: 660)
        let window = OffscreenWindow(contentRect: NSRect(x: -10000, y: -10000, width: 760, height: 660),
            styleMask: [.titled], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.contentView = host; window.setIsVisible(true)
        var ownedSheet: NSWindow?
        diagnoseFailure = { phase in
            retainFailureDiagnostics = true
            self.recordFailure(phase, directory: diagnosticRoot, parent: parent, model: model,
                               window: window, ledger: ledger, name: name, probe: probe)
        }
        defer {
            // Release only this fixture's held fake reply, then join before
            // uninstalling the installed State bridge or unmounting its View.
            if !FileManager.default.fileExists(atPath: release.path) {
                do {
                    try Data("release\n".utf8).write(to: release, options: [.withoutOverwriting])
                    try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: release.path)
                } catch { XCTFail("INVALID_PROBE_CLEANUP_RELEASE") }
            }
            let joinDeadline = ProcessInfo.processInfo.systemUptime + 4
            while probe.isRunning && ProcessInfo.processInfo.systemUptime < joinDeadline {
                RunLoop.main.run(until: Date().addingTimeInterval(0.01))
            }
            let joined = !probe.isRunning
            let uninstalled = joined && probe.uninstall()
            if !joined || !uninstalled {
                retainOwnedFixtureUntilProcessExit = true
                Self.retainedOwnedFixtures.append(.init(parent: parent, model: model,
                    window: window, host: host, probe: probe, root: root, defaults: defaults))
                diagnoseFailure?("cleanup-owned-task-retained")
                diagnoseFailure = nil
                XCTFail(joined ? "INVALID_PROBE_UNINSTALL_FAILED_RETAINED" : "INVALID_PROBE_OWNED_TASK_NOT_JOINED_RETAINED")
                FileHandle.standardError.write(Data("GUIDED_BASELINE_INVALID owned fixture retained until process exit; no unmount/root deletion\n".utf8))
            } else {
                diagnoseFailure = nil
                if let sheet = ownedSheet, window.attachedSheet === sheet {
                    window.endSheet(sheet)
                    sheet.orderOut(nil)
                }
                parent.presented = false
                drain(for: 0.2)
                window.contentView = nil
                window.orderOut(nil)
                window.close()
                drain(for: 0.1)
            }
        }
        try wait("native-sheet") {
            guard let sheet = window.attachedSheet else { return false }
            ownedSheet = sheet
            return sheet.contentView != nil
        }
        let sheetWindow = try XCTUnwrap(ownedSheet, "INVALID_NATIVE_SHEET")
        try requireOffscreen(window); try requireOffscreen(sheetWindow)
        let sheet = try XCTUnwrap(sheetWindow.contentView, "INVALID_NATIVE_SHEET")
        _ = sheet // The real sheet is mounted; no scroll-host AX admission is used.
        try wait("installed-create-eligibility") { probe.isInstalled && probe.snapshot?.canCreate == true }
        guard probe.startOnce(), probe.startCount == 1, !probe.startOnce() else {
            diagnoseFailure?("installed-create-start")
            throw Invalid.probeAdmission
        }
        try body(parent, model, window, ledger, name, release, probe)
        try requireOffscreen(window)
        if window.attachedSheet === sheetWindow { try requireOffscreen(sheetWindow) }
    }
    private func calls(_ ledger: URL) throws -> [[String]] {
        guard FileManager.default.fileExists(atPath: ledger.path) else { return [] }
        return try String(contentsOf: ledger, encoding: .utf8).split(separator: "\n").map {
            try JSONDecoder().decode([String].self, from: Data($0.utf8))
        }
    }
    func testActualFailedCreateKeepsTheWizardAndAllowsRetry() throws {
        try withWizard(succeeds: false) { parent, _, window, ledger, name, release, probe in
            try wait("failed-new-argv-and-creating") {
                try calls(ledger).count == 1 && probe.snapshot?.creating == true && probe.isRunning
            }
            try Data("release\n".utf8).write(to: release, options: [.withoutOverwriting])
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: release.path)
            try wait("failed-pipeline-completed") {
                guard let state = probe.terminalSnapshot else { return false }
                return probe.completionCount == 1 && !probe.isRunning && !state.creating
                    && !state.finished && state.canCreate
                    && state.progress.last == .fail("Synthetic registration refusal")
            }
            XCTAssertEqual(try calls(ledger), [["new", "/Users/dev/Workspaces/" + name, "--template", "blank"]])
            XCTAssertTrue(parent.presented, "Failed creation must retain the actual sheet")
            XCTAssertNotNil(window.attachedSheet)
        }
    }
    func testActualSuccessfulCreateDismissesTheWizardWithoutAnotherClick() throws {
        try withWizard(succeeds: true) { parent, model, window, ledger, name, _, probe in
            try wait("successful-new-status-toast-and-finished") {
                guard let state = probe.terminalSnapshot else { return false }
                return try calls(ledger).count == 2 && model.toast?.hasPrefix("Created " + name) == true
                    && probe.completionCount == 1 && !probe.isRunning && state.finished && !state.creating
                    && state.progress == [.ok]
            }
            XCTAssertEqual(try calls(ledger), [
                ["new", "/Users/dev/Workspaces/" + name, "--template", "blank"], ["status", "--json"]])
            // Allow native dismissal delivery after the recorded hard-step success.
            let deadline = ProcessInfo.processInfo.systemUptime + 1
            while parent.presented && ProcessInfo.processInfo.systemUptime < deadline {
                RunLoop.main.run(until: Date().addingTimeInterval(0.01))
            }
            XCTAssertTrue(!parent.presented && window.attachedSheet == nil,
                "SUCCESSFUL_PROJECT_CREATION_LEFT_WIZARD_OPEN")
        }
    }
}

#endif
