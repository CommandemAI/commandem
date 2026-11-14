import AppKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar


/// An owned FIFO holds only an explicitly opted-in fake use payload. The
/// watchdog releases a distinct invalid token; it cannot manufacture success.
/// No child is killed. Fixture cleanup releases, unmounts, and joins before close.
private final class WorkspaceSelectionUseGate: @unchecked Sendable {
    let path: String
    private let lock = NSLock()
    private var descriptor: Int32 = -1
    private var released: String?
    private var writeFailed = false
    private var watchdog: DispatchWorkItem?

    init(root: URL) throws {
        path = root.appendingPathComponent("use-gate.fifo").path
        guard Darwin.mkfifo(path, mode_t(0o600)) == 0 else {
            throw NSError(domain: "WorkspaceSelectionGate", code: 1)
        }
        descriptor = Darwin.open(path, O_RDWR | O_NONBLOCK | O_CLOEXEC | O_NOFOLLOW)
        guard descriptor >= 0 else { throw NSError(domain: "WorkspaceSelectionGate", code: 2) }
    }
    func arm(seconds: TimeInterval) {
        let work = DispatchWorkItem { [weak self] in _ = self?.release("timeout") }
        lock.lock(); watchdog = work; lock.unlock()
        DispatchQueue.global().asyncAfter(deadline: .now() + seconds, execute: work)
    }
    @discardableResult func release(_ token: String) -> Bool {
        lock.lock(); defer { lock.unlock() }
        if token == "release", released != nil { return false }
        guard descriptor >= 0 else { writeFailed = true; return false }
        // At most two native row actions are attempted in these controls.
        // Release both possible readers so a broken duplicate guard cannot
        // strand its second real child and turn a semantic failure into a hang.
        let bytes = Array(String(repeating: token + "\n", count: 2).utf8)
        let amount = bytes.withUnsafeBytes { buffer -> Int in
            guard let address = buffer.baseAddress else { return -1 }
            var result: Int
            repeat { result = Darwin.write(descriptor, address, buffer.count) }
            while result < 0 && errno == EINTR
            return result
        }
        guard amount == bytes.count else { writeFailed = true; return false }
        if released == nil { released = token }
        // Keep the safety release armed after normal delivery until checked
        // fixture cleanup. Cleanup also writes two tokens before joining.
        if token != "release" { watchdog?.cancel() }
        return true
    }
    func validRelease() -> Bool {
        lock.lock(); defer { lock.unlock() }
        return released == "release" && !writeFailed
    }
    func closeChecked() -> Bool {
        lock.lock(); defer { lock.unlock() }
        watchdog?.cancel()
        guard descriptor >= 0 else { return false }
        let result = Darwin.close(descriptor)
        descriptor = -1
        return result == 0 && !writeFailed
    }
    deinit {
        watchdog?.cancel()
        if descriptor >= 0 { _ = Darwin.close(descriptor) }
    }
}

/// Existing-API, UNEXECUTED external baseline. Mount the production root once;
/// only cleanup replaces it with EmptyView. No reconstructed action, real CLI,
/// provider or workspace store is used.
@MainActor
final class WorkspaceSelectionBaselineTests: XCTestCase {
    @MainActor
    private final class LedgerState {
        var observedLog = false
        var observedProducer = false
        var priorBytes = Data()
        var observedPIDs = Set<Int32>()
    }
    @MainActor
    private final class LifecycleTrace {
        let model: ObjectIdentifier
        var phase = "mount"
        var width: CGFloat = 400
        private var count = 0
        init(model: CommandemModel) { self.model = ObjectIdentifier(model) }
        func receive(_ event: WorkspacePopoverLifecycleProbe.Event) {
            guard event.model == model else { return }
            guard count < 128 else {
                if count == 128 { print("WORKSPACE_LIFECYCLE overflow=true limit=128") }
                count += 1
                return
            }
            count += 1
            print("WORKSPACE_LIFECYCLE n=\(count) phase=\(phase) width=\(width) kind=\(event.kind) owner=\(event.owner) model=\(event.model) path=\(event.path ?? "nil") loaded_path=\(event.loadedPath ?? "nil") listing=\(event.listing?.uuidString ?? "nil") selection=\(event.selection?.uuidString ?? "nil") cancelled=\(event.taskCancelled) show=\(event.showing) creating=\(event.creating)")
        }
        func mark(_ phase: String, width: CGFloat) {
            self.phase = phase
            self.width = width
            print("WORKSPACE_LIFECYCLE_BOUNDARY phase=\(phase) width=\(width)")
        }
    }
    @MainActor
    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: frameRect.size)
        }
    }
    @MainActor
    private struct Fixture {
        let model: CommandemModel
        let host: NSHostingView<AnyView>
        let window: NSWindow
        let executable: URL
        let emptyExecutable: URL
        let log: URL
        let root: URL
        let ledger: LedgerState
        let useGate: WorkspaceSelectionUseGate?
        let lifecycleTrace: LifecycleTrace?
    }
    private enum InvalidObserver: Error { case admission, deadline, cleanup }
    private enum ReadyPhase: String {
        case initialPayload = "initial_payload"
        case initialPayloadInstalledState = "initial_payload_and_installed_state"
        case selectionPayload = "selection_payload"
        case knownPIDAbsence = "known_pid_absence"
        case trigger = "trigger"
        case openedPopover = "opened_popover"
        case rows = "rows"
        case close = "close"
        case successorPayload = "successor_payload"
    }
    private let startupBound: TimeInterval = 5
    private let actionBound: TimeInterval = 2

    private func nodes(_ root: NSView) throws -> [NSObject] {
        var pending: [NSObject] = [root], result: [NSObject] = [], seen = Set<ObjectIdentifier>()
        while !pending.isEmpty, seen.count < 2000 {
            let object = pending.removeFirst()
            guard seen.insert(ObjectIdentifier(object)).inserted else { continue }
            result.append(object)
            for name in ["accessibilityChildren", "accessibilityContents", "accessibilityChildrenInNavigationOrder"] {
                let selector = NSSelectorFromString(name)
                if object.responds(to: selector),
                   let raw = object.perform(selector)?.takeUnretainedValue() as? NSArray {
                    for index in 0..<raw.count {
                        if let child = raw.object(at: index) as? NSObject { pending.append(child) }
                    }
                }
            }
            if let view = object as? NSView { pending += view.subviews }
        }
        guard pending.isEmpty else {
            XCTFail("INVALID_WORKSPACE_OBSERVER: AX traversal exceeded bound")
            throw InvalidObserver.admission
        }
        return result
    }
    private func text(_ object: NSObject, _ name: String) -> String {
        let selector = NSSelectorFromString(name)
        guard object.responds(to: selector) else { return "" }
        return object.perform(selector)?.takeUnretainedValue() as? String ?? ""
    }
    private func label(_ object: NSObject) -> String {
        let value = text(object, "accessibilityLabel")
        return value.isEmpty ? text(object, "accessibilityTitle") : value
    }
    private func help(_ object: NSObject) -> String { text(object, "accessibilityHelp") }
    private func isButton(_ object: NSObject) -> Bool {
        if let accessible = object as? any NSAccessibilityProtocol { return accessible.accessibilityRole() == .button }
        return (object as AnyObject).accessibilityRole?()?.rawValue == "AXButton"
    }
    private func press(_ object: NSObject) throws {
        let delivered: Bool
        if let accessible = object as? any NSAccessibilityProtocol {
            guard accessible.isAccessibilityEnabled() else {
                XCTFail("INVALID_WORKSPACE_OBSERVER: actual control disabled")
                throw InvalidObserver.admission
            }
            delivered = accessible.accessibilityPerformPress()
        } else { delivered = (object as AnyObject).accessibilityPerformPress?() ?? false }
        guard delivered else {
            XCTFail("INVALID_WORKSPACE_OBSERVER: actual native action refused")
            throw InvalidObserver.admission
        }
    }
    private func trigger(_ f: Fixture) throws -> NSObject {
        let matches = try nodes(f.host).filter {
            isButton($0) && (help($0).hasPrefix("Workspaces (") || help($0).hasPrefix("Workspace: "))
        }
        guard matches.count == 1, let value = matches.first else { throw InvalidObserver.admission }
        return value
    }
    private func ownedWindows(_ window: NSWindow) throws -> [NSWindow] {
        var pending = [window], result: [NSWindow] = [], seen = Set<ObjectIdentifier>()
        while let next = pending.popLast(), result.count < 32 {
            guard seen.insert(ObjectIdentifier(next)).inserted else { continue }
            result.append(next); pending += next.childWindows ?? []
        }
        guard pending.isEmpty else {
            XCTFail("INVALID_WORKSPACE_OBSERVER: owned window traversal exceeded bound")
            throw InvalidObserver.admission
        }
        return result
    }
    private func popover(_ f: Fixture) throws -> NSView? {
        for window in try ownedWindows(f.window).dropFirst() where window.isVisible {
            if let content = window.contentView, try nodes(content).contains(where: { label($0) == "Workspaces" || text($0, "accessibilityValue") == "Workspaces" }) { return content }
        }
        return nil
    }
    /// Admit only observations completed within the original phase deadline:
    /// five seconds for initial mount/list, two for actions/outcomes. A late
    /// positive is rejected; required admission throws and never continues.
    private func observedWithin(_ f: Fixture, seconds: TimeInterval = 2, _ condition: @MainActor () throws -> Bool) throws -> Bool {
        let end = ProcessInfo.processInfo.systemUptime + seconds
        repeat {
            guard ProcessInfo.processInfo.systemUptime < end else { return false }
            f.host.layoutSubtreeIfNeeded()
            let value = try condition()
            let now = ProcessInfo.processInfo.systemUptime
            if value, now <= end { return true }
            if now >= end { return false }
            let interval = min(0.01, end - now)
            RunLoop.main.run(until: Date(timeIntervalSinceNow: interval))
        } while ProcessInfo.processInfo.systemUptime <= end
        return false
    }
    private func ready(_ f: Fixture, seconds: TimeInterval = 2,
        phase: ReadyPhase, capturedContent: NSView? = nil, failure: String? = nil,
        _ condition: @MainActor () throws -> Bool) throws {
        guard try observedWithin(f, seconds: seconds, condition) else {
            XCTFail(failure ?? "INVALID_WORKSPACE_OBSERVER: phase=\(phase.rawValue) readiness exceeded its original strict deadline")
            // This failure-only dump cannot satisfy the expired predicate.
            // The first failed ready() throws, so no open()-level second dump
            // can race the exclusive diagnostic.json write for this fixture.
            try writePopoverDiagnostic(f, phase: phase, capturedContent: capturedContent)
            throw InvalidObserver.deadline
        }
    }
    private func invalidLedger(_ message: String) -> InvalidObserver {
        XCTFail("INVALID_WORKSPACE_OBSERVER: " + message)
        return .admission
    }
    private func events(_ f: Fixture) throws -> [String] {
        let descriptor = Darwin.open(f.log.path, O_RDONLY | O_NOFOLLOW | O_NONBLOCK)
        guard descriptor >= 0 else {
            let failure = errno
            if failure == ENOENT, !f.ledger.observedLog, !f.ledger.observedProducer,
               f.ledger.observedPIDs.isEmpty { return [] }
            throw invalidLedger("fixture ledger open failed or disappeared after observation")
        }
        let handle = FileHandle(fileDescriptor: descriptor, closeOnDealloc: true)
        let bytes: Data
        do {
            bytes = try handle.readToEnd() ?? Data()
            try handle.close()
        } catch {
            throw invalidLedger("fixture ledger read or checked close failed")
        }
        guard let contents = String(data: bytes, encoding: .utf8) else {
            throw invalidLedger("fixture ledger is not valid UTF-8")
        }
        guard bytes.starts(with: f.ledger.priorBytes) else {
            throw invalidLedger("fixture ledger was truncated or prior observations changed")
        }
        f.ledger.observedLog = true
        f.ledger.priorBytes = bytes
        let rows = contents.split(separator: "\n").map(String.init)
        for row in rows {
            if row.hasSuffix("|started") { f.ledger.observedProducer = true }
            let fields = row.split(separator: "|")
            if let first = fields.first, let pid = Int32(first), pid > 1 {
                f.ledger.observedPIDs.insert(pid)
            }
            for field in fields {
                for prefix in ["child=", "wait_child="] where field.hasPrefix(prefix) {
                    if let pid = Int32(field.dropFirst(prefix.count)), pid > 1 {
                        f.ledger.observedPIDs.insert(pid)
                    }
                }
            }
        }
        return rows
    }
    private func pids(_ f: Fixture) throws -> Set<Int32> {
        _ = try events(f)
        return f.ledger.observedPIDs
    }
    private func allObservedChildrenAbsent(_ f: Fixture) throws -> Bool {
        (try pids(f)).allSatisfy { kill($0, 0) == -1 && errno == ESRCH }
    }
    private func hasPayloadStatus(_ f: Fixture, operation: String, identity: String,
        mode: String, code: Int) throws -> Bool {
        let prefix = "|\(operation)|\(identity)|mode=\(mode)|"
        let rows = try events(f).filter { $0.contains(prefix) }
        return rows.contains { $0.contains("|wait_child=") && $0.hasSuffix("|status=\(code)") }
            && rows.contains { $0.hasSuffix("|exit_intent=\(code)") }
    }
    private func requirePayloadStatusAndAbsence(_ f: Fixture, operation: String,
        identity: String, mode: String, code: Int, seconds: TimeInterval = 2,
        installedState: (@MainActor () throws -> Bool)? = nil,
        observe: (@MainActor () -> Void)? = nil) throws {
        let phase: ReadyPhase = operation == "ls"
            ? (installedState == nil ? .initialPayload : .initialPayloadInstalledState)
            : .selectionPayload
        try ready(f, seconds: seconds, phase: phase) {
            observe?()
            guard try hasPayloadStatus(f, operation: operation, identity: identity, mode: mode, code: code) else { return false }
            return try installedState?() ?? true
        }
        guard !(try pids(f)).isEmpty else {
            XCTFail("INVALID_WORKSPACE_OBSERVER: no exact producer PID witness")
            throw InvalidObserver.admission
        }
        try ready(f, phase: .knownPIDAbsence) { try allObservedChildrenAbsent(f) }
    }
    /// Failure-only observation. Never changes the admitted ownership/content
    /// predicate, returns a presented view, presses again, or admits a late hit.
    private func writePopoverDiagnostic(_ f: Fixture, phase: ReadyPhase, capturedContent: NSView? = nil) throws {
        var pendingWindows = [f.window], windows: [NSWindow] = []
        var seenWindows = Set<ObjectIdentifier>()
        while let window = pendingWindows.popLast(), windows.count < 32 {
            guard seenWindows.insert(ObjectIdentifier(window)).inserted else { continue }
            windows.append(window)
            pendingWindows += window.childWindows ?? []
        }
        let windowTraversalTruncated = !pendingWindows.isEmpty
        let ownedIdentities = Set(windows.map { ObjectIdentifier($0) })
        var remainingNodes = 2000
        var windowRecords: [[String: Any]] = []
        // Every recorded string is capped at 1024 UTF-8 bytes. All traversal
        // roots are this fixture's root/child windows; NSApp.windows is unused.
        func limited(_ value: String) -> String {
            String(decoding: value.utf8.prefix(1024), as: UTF8.self)
        }
        for (index, window) in windows.enumerated() {
            var pendingNodes: [NSObject] = window.contentView.map { [$0] } ?? []
            var seenNodes = Set<ObjectIdentifier>()
            var records: [[String: Any]] = []
            while !pendingNodes.isEmpty, remainingNodes > 0 {
                let object = pendingNodes.removeFirst()
                guard seenNodes.insert(ObjectIdentifier(object)).inserted else { continue }
                remainingNodes -= 1
                var role = text(object, "accessibilityRole")
                if let accessible = object as? any NSAccessibilityProtocol {
                    role = String(describing: accessible.accessibilityRole())
                }
                var record: [String: Any] = [
                    "class": limited(NSStringFromClass(type(of: object))),
                    "role": limited(role),
                    "label": limited(text(object, "accessibilityLabel")),
                    "title": limited(text(object, "accessibilityTitle")),
                    "value": limited(text(object, "accessibilityValue")),
                    "help": limited(help(object)),
                    "is_button": isButton(object),
                ]
                if let accessible = object as? any NSAccessibilityProtocol, isButton(object) {
                    record["button_enabled"] = accessible.isAccessibilityEnabled()
                }
                if let field = object as? NSTextField {
                    record["text_field_string"] = limited(field.stringValue)
                }
                if let field = object as? NSTextView {
                    record["text_view_string"] = limited(field.string)
                }
                records.append(record)
                for name in ["accessibilityChildren", "accessibilityContents", "accessibilityChildrenInNavigationOrder"] {
                    let selector = NSSelectorFromString(name)
                    if object.responds(to: selector),
                       let raw = object.perform(selector)?.takeUnretainedValue() as? NSArray {
                        for childIndex in 0..<raw.count {
                            if let child = raw.object(at: childIndex) as? NSObject {
                                pendingNodes.append(child)
                            }
                        }
                    }
                }
                if let view = object as? NSView { pendingNodes += view.subviews }
            }
            let parentIsOwned = window.parent.map { ownedIdentities.contains(ObjectIdentifier($0)) } ?? false
            windowRecords.append([
                "owned_index": index,
                "is_root": window === f.window,
                "class": limited(NSStringFromClass(type(of: window))),
                "visible": window.isVisible,
                "key": window.isKeyWindow,
                "main": window.isMainWindow,
                "frame": NSStringFromRect(window.frame),
                "parent_present": window.parent != nil,
                "parent_in_owned_set": parentIsOwned,
                "child_count": window.childWindows?.count ?? 0,
                "current_content_identity": window.contentView.map { String(describing: ObjectIdentifier($0)) } ?? "none",
                "node_traversal_truncated": !pendingNodes.isEmpty,
                "nodes": records,
            ])
        }
        var capturedRecord: [String: Any] = ["provided": capturedContent != nil]
        if let capturedContent {
            // Read only the retained view's identity and window reference.
            // Never inspect properties/content of a window outside this set.
            let capturedWindow = capturedContent.window
            capturedRecord["identity"] = String(describing: ObjectIdentifier(capturedContent))
            capturedRecord["window_reference_present"] = capturedWindow != nil
            capturedRecord["window_is_owned"] = windows.contains { $0 === capturedWindow }
            capturedRecord["is_current_owned_content"] = windows.contains { $0.contentView === capturedContent }
            capturedRecord["owned_window_indices"] = windows.enumerated().compactMap { index, window in
                window === capturedWindow ? index : nil
            }
            capturedRecord["current_owned_content_indices"] = windows.enumerated().compactMap { index, window in
                window.contentView === capturedContent ? index : nil
            }
        }
        let payload: [String: Any] = [
            "status": "INVALID_OBSERVER_FAILURE_DIAGNOSTIC_ONLY",
            "phase": phase.rawValue,
            "captured_content": capturedRecord,
            "capture_after_readiness_failure": true,
            "admission_predicate_changed": false,
            "window_limit": 32,
            "node_limit_total": 2000,
            "string_utf8_limit": 1024,
            "window_traversal_truncated": windowTraversalTruncated,
            "remaining_node_budget": remainingNodes,
            "windows": windowRecords,
        ]
        let data: Data
        do { data = try JSONSerialization.data(withJSONObject: payload, options: [.prettyPrinted, .sortedKeys]) }
        catch { throw invalidLedger("popover diagnostic encoding failed") }
        let directory = Darwin.open(f.root.path, O_RDONLY | O_DIRECTORY | O_NOFOLLOW)
        guard directory >= 0 else { throw invalidLedger("owned diagnostic directory open failed") }
        var directoryOpen = true
        defer { if directoryOpen { _ = Darwin.close(directory) } }
        let descriptor = Darwin.openat(directory, "diagnostic.json",
            O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW, mode_t(0o600))
        guard descriptor >= 0 else { throw invalidLedger("exclusive owned diagnostic open failed") }
        var fileOpen = true
        defer { if fileOpen { _ = Darwin.close(descriptor) } }
        var metadata = stat()
        guard Darwin.fstat(descriptor, &metadata) == 0,
              metadata.st_mode & mode_t(S_IFMT) == mode_t(S_IFREG),
              metadata.st_mode & mode_t(0o777) == mode_t(0o600),
              metadata.st_uid == geteuid() else {
            throw invalidLedger("owned diagnostic file type, mode or owner invalid")
        }
        let wroteAll = data.withUnsafeBytes { buffer -> Bool in
            guard let address = buffer.baseAddress else { return data.isEmpty }
            var offset = 0
            while offset < buffer.count {
                let amount = Darwin.write(descriptor, address.advanced(by: offset), buffer.count - offset)
                if amount < 0, errno == EINTR { continue }
                guard amount > 0 else { return false }
                offset += amount
            }
            return true
        }
        let fileClose = Darwin.close(descriptor)
        fileOpen = false
        let directoryClose = Darwin.close(directory)
        directoryOpen = false
        guard wroteAll, fileClose == 0, directoryClose == 0 else {
            throw invalidLedger("owned popover diagnostic write or checked close failed")
        }
        print("WORKSPACE_DIAGNOSTIC phase=\(phase.rawValue) owned_windows=\(windows.count) nodes=\(2000 - remainingNodes) file=diagnostic.json admission_unchanged=true")
    }
    private func open(_ f: Fixture) throws -> NSView {
        try ready(f, seconds: startupBound, phase: .trigger,
            failure: "INVALID_WORKSPACE_OBSERVER: initial trigger admission exceeded original startup deadline") {
                (try? trigger(f)) != nil
            }
        try press(trigger(f))
        try ready(f, phase: .openedPopover,
            failure: "INVALID_WORKSPACE_OBSERVER: opened popover admission exceeded original action deadline") {
                try popover(f) != nil
            }
        return try XCTUnwrap(popover(f))
    }
    private func selectAtlas(_ f: Fixture, from content: NSView) throws {
        let matches = try nodes(content).filter { isButton($0) && label($0) == "Atlas  (2)" }
        guard matches.count == 1, let value = matches.first else {
            XCTFail("INVALID_WORKSPACE_OBSERVER: exact Atlas row must be unique")
            throw InvalidObserver.admission
        }
        try press(value)
    }
    private func withFixture(initialPath: Bool, initialEmpty: Bool = false, useExit: Int, holdUse: Bool = false, sidebarHeader: Bool = false,
        _ body: @MainActor (Fixture) throws -> Void) throws {
        _ = NSApplication.shared
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("workspace-selection-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        // Production fire-and-forget dispatch has no test-visible task handle.
        // Even absent observed PIDs cannot rule out a late queued dispatch.
        // Keep every fixture/ledger; outer finite process+group closure is the
        // final authority. Never delete an executable a late child might need.
        defer { print("WORKSPACE_CLEANUP retained_fixture=\(root.lastPathComponent) reason=pending_dispatch_not_observable") }
        guard !root.path.contains("'") else {
            XCTFail("INVALID_WORKSPACE_OBSERVER: fake path quoting admission failed")
            throw InvalidObserver.admission
        }
        let executable = root.appendingPathComponent("fake-commandem-populated")
        let emptyExecutable = root.appendingPathComponent("fake-commandem-empty")
        let log = root.appendingPathComponent("argv.log")
        let useGate: WorkspaceSelectionUseGate?
        if holdUse { useGate = try WorkspaceSelectionUseGate(root: root) }
        else { useGate = nil }
        let gatePayload: String
        if let useGate {
            gatePayload = """
              record gate_waiting
              IFS= read -r gate_token < '\(useGate.path)'
              if [ "$gate_token" != release ]; then record GATE_INVALID; return 97; fi
              record gate_released
            """
        } else { gatePayload = "" }
        for (url, mode, payload) in [
            (executable, "populated", #"{"workspaces":[{"name":"Atlas","projects":["Synthetic A","Synthetic B"]},{"name":"Tide","projects":["Synthetic C"]}],"active":"Tide"}"#),
            (emptyExecutable, "empty", #"{"workspaces":[{"name":"Empty scope","projects":[]}],"active":"Empty scope"}"#),
        ] {
            let script = """
            #!/bin/sh
            log='\(log.path)'
            mode='\(mode)'
            operation=unexpected
            identity=unexpected
            if [ "$#" = 3 ] && [ "$1" = workspace ] && [ "$2" = ls ] && [ "$3" = --json ]; then
              operation=ls; identity=--json
            elif [ "$#" = 3 ] && [ "$1" = workspace ] && [ "$2" = use ] && { [ "$3" = Atlas ] || [ "$3" = --clear ]; }; then
              operation=use; identity="$3"
            fi
            record() { printf '%s|%s|%s|mode=%s|%s\\n' "$$" "$operation" "$identity" "$mode" "$1" >> "$log"; }
            trap 'record "exit_intent=$?"' EXIT
            record started
            if [ "$operation" = unexpected ]; then record UNEXPECTED; exit 97; fi
            payload() {
              if [ "$operation" = ls ]; then printf '%s\\n' '\(payload)'; return 0; fi
              \(gatePayload)
              printf '%s\\n' 'synthetic workspace selection outcome' >&2
              return \(useExit)
            }
            payload &
            child=$!
            record "child=$child"
            wait "$child"
            status=$?
            record "wait_child=$child|status=$status"
            exit "$status"
            """
            try script.write(to: url, atomically: false, encoding: .utf8)
            try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: url.path)
        }
        let suite = "workspace-selection-\(UUID().uuidString)", defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let oldPreferences = TestPrefsOverride.active, oldJournal = InteractionEventJournal.pathOverride
        let keys = ["COMMANDEM_HOME", "POLARIS_HOME", "COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR"]
        let environment = ProcessInfo.processInfo.environment
        for key in keys { setenv(key, root.path, 1) }
        TestPrefsOverride.active = defaults
        InteractionEventJournal.pathOverride = root.appendingPathComponent("interaction_events.jsonl")
        InteractionEventJournal.resetForTesting()
        defer {
            InteractionEventJournal.flushForTesting(); InteractionEventJournal.pathOverride = oldJournal
            InteractionEventJournal.resetForTesting(); TestPrefsOverride.active = oldPreferences
            for key in keys { if let value = environment[key] { setenv(key, value, 1) } else { unsetenv(key) } }
            defaults.removePersistentDomain(forName: suite)
        }
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
            synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        model.commandemPath = initialPath ? (initialEmpty ? emptyExecutable.path : executable.path) : nil
        let lifecycleTrace = sidebarHeader ? LifecycleTrace(model: model) : nil
        let priorLifecycleSink = WorkspacePopoverLifecycleProbe.sink
        if let lifecycleTrace { WorkspacePopoverLifecycleProbe.sink = { lifecycleTrace.receive($0) } }
        defer { WorkspacePopoverLifecycleProbe.sink = priorLifecycleSink }
        let fixtureRoot: AnyView = sidebarHeader
            ? AnyView(HeaderRoot(model: model))
            : AnyView(WorkspacePopoverButton(model: model).frame(width: 300, height: 44))
        let host = NSHostingView<AnyView>(rootView: AnyView(fixtureRoot.defaultAppStorage(defaults)
            .environment(\.accessibilityEnabled, true)))
        host.frame = NSRect(x: 0, y: 0, width: sidebarHeader ? 400 : 300, height: 44)
        let window = OffscreenWindow(contentRect: NSRect(x: -10000, y: -10000, width: sidebarHeader ? 400 : 320, height: 80),
            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.animationBehavior = .none; window.contentView = host
        window.orderFront(nil); host.layoutSubtreeIfNeeded()
        let fixture = Fixture(model: model, host: host, window: window, executable: executable,
            emptyExecutable: emptyExecutable, log: log, root: root, ledger: LedgerState(), useGate: useGate,
            lifecycleTrace: lifecycleTrace)
        var windowsClosed = false
        @MainActor func closeWindows(until end: TimeInterval) {
            // Unmount only this fixture's typed host before closing its owned
            // windows. Let cancellation/layout run inside the original cleanup
            // budget; observed child absence below receives only its remainder.
            lifecycleTrace?.mark("cleanup_unmount", width: host.bounds.width)
            host.rootView = AnyView(EmptyView())
            host.layoutSubtreeIfNeeded()
            let remaining = end - ProcessInfo.processInfo.systemUptime
            if remaining > 0 {
                RunLoop.main.run(until: Date(timeIntervalSinceNow: min(0.01, remaining)))
            }
            if let children = try? ownedWindows(window) {
                for child in children.dropFirst().reversed() {
                    child.isReleasedWhenClosed = false; child.orderOut(nil); child.close()
                }
            }
            window.contentView = nil; window.orderOut(nil); window.close(); windowsClosed = true
        }
        defer { if !windowsClosed { closeWindows(until: ProcessInfo.processInfo.systemUptime + actionBound) } }
        var bodyError: Error?
        do { try body(fixture) } catch { bodyError = error }
        // Release before unmount/join even when the test body throws. A timeout
        // or cleanup release is never accepted by the fake as a successful use.
        if let useGate { _ = useGate.release("cleanup") }
        let closeDeadline = ProcessInfo.processInfo.systemUptime + actionBound
        closeWindows(until: closeDeadline) // unmount before restoring private environment
        let absent = try observedWithin(fixture,
            seconds: max(0, closeDeadline - ProcessInfo.processInfo.systemUptime)) {
                try allObservedChildrenAbsent(fixture)
            }
        for row in try events(fixture) { print("WORKSPACE_LEDGER " + row) }
        let unknown = try events(fixture).contains { $0.contains("UNEXPECTED") }
        XCTAssertFalse(unknown, "INVALID_WORKSPACE_OBSERVER: fake received unexpected command")
        guard !unknown else { throw InvalidObserver.admission }
        let started = fixture.ledger.observedProducer
        print("WORKSPACE_CLEANUP observed_absent=\(absent) start_witness=\(started) pending_dispatch_claim=not_observable parent_group_grade=required fixture_retained=true")
        guard absent else {
            XCTFail("INVALID_WORKSPACE_CLEANUP: observed fixture child remains live; files retained")
            throw InvalidObserver.cleanup
        }
        if let useGate {
            let gateClosed = useGate.closeChecked()
            let invalidGate = try events(fixture).contains { $0.contains("GATE_INVALID") }
            XCTAssertTrue(gateClosed, "INVALID_WORKSPACE_OBSERVER: gate checked close/write failed")
            XCTAssertFalse(invalidGate, "INVALID_WORKSPACE_OBSERVER: timeout/cleanup gate release is not a delivered treatment")
            guard gateClosed, !invalidGate else { throw InvalidObserver.cleanup }
        }
        if let bodyError { throw bodyError }
    }


    // Additional matching controls. Original four assertion lines are retained;
    // the healthy observer now uses the remainder of its original deadline.
    private func admitTideRows(_ f: Fixture) throws -> NSView {
        try requirePayloadStatusAndAbsence(f, operation: "ls", identity: "--json", mode: "populated", code: 0,
            seconds: startupBound, installedState: {
                guard let value = try? self.trigger(f) else { return false }
                return self.help(value) == "Workspace: Tide. Click to switch."
            })
        let content = try open(f)
        try ready(f, phase: .rows, capturedContent: content) {
            try nodes(content).contains { self.isButton($0) && self.label($0) == "Atlas  (2)" }
        }
        return content
    }
    private func exactRow(_ f: Fixture, named name: String) throws -> NSObject {
        let content = try XCTUnwrap(popover(f))
        let matches = try nodes(content).filter { isButton($0) && label($0) == name }
        guard matches.count == 1, let match = matches.first else {
            throw invalidLedger("matching control requires a unique actual visible row")
        }
        return match
    }
    // SwiftUI AX nodes may implement informal Objective-C selectors without
    // declaring NSAccessibilityProtocol conformance. Require the real getter;
    // unsupported access emits owned-window diagnostics and aborts admission.
    private func requiredEnabled(_ f: Fixture, object: NSObject) throws -> Bool {
        guard let enabled = (object as AnyObject).isAccessibilityEnabled?() else {
            print("WORKSPACE_AX_SUPPORT operation=enabled supported=false")
            try writePopoverDiagnostic(f, phase: .rows)
            throw invalidLedger("actual node informal AX enabled getter unavailable")
        }
        return enabled
    }
    private func useStarts(_ f: Fixture) throws -> Int {
        try events(f).filter { $0.contains("|use|Atlas|mode=populated|") && $0.hasSuffix("|started") }.count
    }
    private func operationPIDs(_ f: Fixture, operation: String, identity: String, mode: String) throws -> Set<Int32> {
        let prefix = "|\(operation)|\(identity)|mode=\(mode)|"
        var result = Set<Int32>()
        for row in try events(f) where row.contains(prefix) {
            let fields = row.split(separator: "|")
            if let field = fields.first, let pid = Int32(field), pid > 1 { result.insert(pid) }
            for field in fields {
                for key in ["child=", "wait_child="] where field.hasPrefix(key) {
                    if let pid = Int32(field.dropFirst(key.count)), pid > 1 { result.insert(pid) }
                }
            }
        }
        return result
    }
    private func awaitHeldUse(_ f: Fixture) throws {
        try ready(f, phase: .selectionPayload) {
            try events(f).contains { $0.contains("|use|Atlas|mode=populated|") && $0.hasSuffix("|gate_waiting") }
        }
        XCTAssertEqual(try useStarts(f), 1, "exact real use argv must be delivered once before gate release")
        XCTAssertNotEqual(f.model.toast, "Workspace: Atlas", "pending child must not claim success")
    }
    private func releaseHeldUse(_ f: Fixture) throws {
        let gate = try XCTUnwrap(f.useGate)
        guard gate.release("release"), gate.validRelease() else {
            throw invalidLedger("test did not release the pending payload before its safety watchdog")
        }
    }

    /// Production header + actual popover. The fixture changes only the proposal width;
    /// neither the root nor the button is reconstructed by the test.
    private struct HeaderRoot: View {
        let model: CommandemModel
        @State private var selection = 0
        var body: some View {
            SidebarFilterHeader(selection: $selection, options: [
                SidebarFilterOption(value: 0, label: "All", id: "fixture.all"),
                SidebarFilterOption(value: 1, label: "Needs you", id: "fixture.attention"),
                SidebarFilterOption(value: 2, label: "Active (128)", id: "fixture.active", shortLabel: "Active 128"),
            ]) {
                WorkspacePopoverButton(model: model).sidebarIconHit()
                Menu { Button("Browse files") {} } label: { Image(systemName: "slider.horizontal.3") }
                    .menuStyle(.borderlessButton).fixedSize().sidebarIconHit()
            }
            .buttonStyle(.borderless).font(.body)
        }
    }

    private func resizeHeader(_ f: Fixture, to width: CGFloat) {
        f.lifecycleTrace?.mark("resize_begin", width: width)
        f.window.setContentSize(NSSize(width: width, height: 80))
        f.host.setFrameSize(NSSize(width: width, height: 80))
        f.host.layoutSubtreeIfNeeded()
        // Deliver the real host's pending layout/state callbacks before observing it.
        // This is a fixed fixture settle inside the original two-second action bound.
        RunLoop.main.run(until: Date(timeIntervalSinceNow: 0.05))
        f.host.layoutSubtreeIfNeeded()
        f.lifecycleTrace?.mark("resize_settled", width: f.host.bounds.width)
    }

    func testSidebarResizeKeepsActualWorkspacePopoverAndCreateForm() throws {
        try withFixture(initialPath: true, useExit: 0, sidebarHeader: true) { f in
            let content = try admitTideRows(f)
            let originalWindow = try XCTUnwrap(content.window)
            f.lifecycleTrace?.mark("create_form", width: f.host.bounds.width)
            try press(exactRow(f, named: "New workspace…"))
            try ready(f, phase: .rows) {
                guard let current = try self.popover(f) else { return false }
                return try self.nodes(current).contains { self.isButton($0) && self.label($0) == "Create & activate" }
            }
            let listingStarts = try events(f).filter { $0.contains("|ls|--json|mode=populated|") && $0.hasSuffix("|started") }.count
            XCTAssertEqual(listingStarts, 1, "one actual mounted listing before resize")
            for width in [CGFloat(258), 280, 320, 400] {
                resizeHeader(f, to: width)
                let current = try XCTUnwrap(popover(f), "an already-open actual popover must survive fitting-tier changes at \(width) pt")
                XCTAssertTrue(current.window === originalWindow, "same native popover owner at \(width) pt")
                XCTAssertTrue(try nodes(current).contains { self.isButton($0) && self.label($0) == "Create & activate" },
                    "inline create state survives at \(width) pt")
                XCTAssertFalse(try nodes(current).contains { self.isButton($0) && self.label($0) == "New workspace…" })
            }
            XCTAssertEqual(try events(f).filter { $0.contains("|ls|--json|mode=populated|") && $0.hasSuffix("|started") }.count,
                           listingStarts, "fitting tiers must not remount/reload the workspace owner")
        }
    }

    func testSidebarResizeKeepsActualPendingWorkspaceSelection() throws {
        try withFixture(initialPath: true, useExit: 0, holdUse: true, sidebarHeader: true) { f in
            let content = try admitTideRows(f)
            try XCTUnwrap(f.useGate).arm(seconds: startupBound)
            try selectAtlas(f, from: content)
            try awaitHeldUse(f)
            resizeHeader(f, to: 258)
            // A lost popover is the product assertion. Do not throw before the
            // owned fake receives its valid release and reports its real exit.
            var pendingEnabled: Bool?
            var observerError: Error?
            do {
                if let current = try popover(f) {
                    let rows = try nodes(current).filter { isButton($0) && label($0) == "Atlas  (2)" }
                    XCTAssertEqual(rows.count, 1, "the actual pending Atlas row stays unique across tier change")
                    if rows.count == 1, let row = rows.first {
                        pendingEnabled = try requiredEnabled(f, object: row)
                    }
                } else {
                    XCTFail("the actual pending workspace popover was lost across the 400-to-258 fitting tier")
                }
            } catch { observerError = error }
            let outcomeDeadline = ProcessInfo.processInfo.systemUptime + actionBound
            try releaseHeldUse(f)
            var payloadCompleted = false
            var publicationObserved = false
            // Preserve the original two-second payload/publication phase, but
            // distinguish a healthy producer from a missing product publication.
            // A semantic publication failure must not abort the producer proof.
            _ = try observedWithin(f, seconds: max(0, outcomeDeadline - ProcessInfo.processInfo.systemUptime)) {
                let completed = try hasPayloadStatus(f, operation: "use", identity: "Atlas", mode: "populated", code: 0)
                if ProcessInfo.processInfo.systemUptime <= outcomeDeadline {
                    payloadCompleted = payloadCompleted || completed
                    publicationObserved = publicationObserved || f.model.toast == "Workspace: Atlas"
                }
                return payloadCompleted && publicationObserved
            }
            guard payloadCompleted, !(try pids(f)).isEmpty else {
                throw invalidLedger("actual released use did not complete with code zero inside the original action bound")
            }
            // Same separately bounded PID-absence phase as the original helper.
            try ready(f, phase: .knownPIDAbsence) { try allObservedChildrenAbsent(f) }
            if let observerError { throw observerError }
            if let pendingEnabled {
                XCTAssertFalse(pendingEnabled, "real pending selection stays disabled across tier change")
            }
            XCTAssertTrue(publicationObserved, "the original request publishes within the original action bound after resize")
            XCTAssertEqual(f.model.toast, "Workspace: Atlas", "the original request publishes once after resize")
            XCTAssertEqual(try useStarts(f), 1)
            let triggers = try nodes(f.host).filter {
                isButton($0) && (help($0).hasPrefix("Workspaces (") || help($0).hasPrefix("Workspace: "))
            }
            XCTAssertEqual(triggers.count, 1, "the actual workspace trigger remains uniquely mounted after resize")
            if triggers.count == 1, let trigger = triggers.first {
                XCTAssertEqual(help(trigger), "Workspace: Atlas. Click to switch.")
            }
        }
    }

    func testPendingSelectionDisablesActualRowsAndDeliversOnlyOneUse() throws {
        try withFixture(initialPath: true, useExit: 0, holdUse: true) { f in
            let content = try admitTideRows(f)
            try XCTUnwrap(f.useGate).arm(seconds: startupBound)
            try selectAtlas(f, from: content)
            try awaitHeldUse(f)
            XCTAssertEqual(try help(trigger(f)), "Workspace: Tide. Click to switch.")
            let row = try exactRow(f, named: "Atlas  (2)")
            let enabled = try requiredEnabled(f, object: row)
            XCTAssertFalse(enabled, "pending row must expose actual disabled state")
            let createEntry = try exactRow(f, named: "New workspace…")
            let createEnabled = try requiredEnabled(f, object: createEntry)
            XCTAssertFalse(createEnabled, "pending selection must disable actual create entry")
            // Exercise the same native action without requiring a disabled
            // control to accept the press. Its returned Bool is diagnostic only.
            // Missing optional support is observer-invalid, never a false Bool.
            guard let delivered = (row as AnyObject).accessibilityPerformPress?() else {
                print("WORKSPACE_AX_SUPPORT operation=press supported=false")
                try writePopoverDiagnostic(f, phase: .rows)
                throw invalidLedger("actual row informal AX press method unavailable")
            }
            print("WORKSPACE_PENDING_DUPLICATE attempted=true accepted=\(delivered) exposed_enabled_before_attempt=\(enabled)")
            try releaseHeldUse(f)
            try requirePayloadStatusAndAbsence(f, operation: "use", identity: "Atlas", mode: "populated", code: 0,
                installedState: { f.model.toast == "Workspace: Atlas" })
            XCTAssertEqual(f.model.toast, "Workspace: Atlas")
            XCTAssertEqual(try useStarts(f), 1, "disabled duplicate action must not deliver a second real use")
            XCTAssertEqual(try help(trigger(f)), "Workspace: Atlas. Click to switch.")
        }
    }
    func testPendingOldPathUseCannotPublishIntoInstalledSuccessorListing() throws {
        try withFixture(initialPath: true, useExit: 0, holdUse: true) { f in
            let content = try admitTideRows(f)
            try XCTUnwrap(f.useGate).arm(seconds: startupBound)
            try selectAtlas(f, from: content)
            try awaitHeldUse(f)
            f.model.commandemPath = f.emptyExecutable.path
            try ready(f, phase: .successorPayload) {
                guard try self.hasPayloadStatus(f, operation: "ls", identity: "--json", mode: "empty", code: 0),
                      let value = try? self.trigger(f) else { return false }
                return self.help(value) == "Workspace: Empty scope. Click to switch."
            }
            let successorPIDs = try operationPIDs(f, operation: "ls", identity: "--json", mode: "empty")
            guard !successorPIDs.isEmpty else { throw invalidLedger("no exact successor PID witness") }
            try ready(f, phase: .knownPIDAbsence) {
                successorPIDs.allSatisfy { kill($0, 0) == -1 && errno == ESRCH }
            }
            XCTAssertNotEqual(f.model.toast, "Workspace: Atlas")
            try releaseHeldUse(f)
            var staleSuccess = false
            var staleActive = false
            var delivered = false
            var absent = false
            // Absence of publication is observed for the entire fixed two-
            // second outcome window; producer exit alone cannot end it early.
            _ = try observedWithin(f, seconds: actionBound) {
                if f.model.toast == "Workspace: Atlas" { staleSuccess = true }
                if let value = try? self.trigger(f), self.help(value).hasPrefix("Workspace: Atlas") { staleActive = true }
                if try self.hasPayloadStatus(f, operation: "use", identity: "Atlas", mode: "populated", code: 0) {
                    delivered = true
                    absent = try self.allObservedChildrenAbsent(f)
                }
                return false
            }
            guard delivered, absent else { throw invalidLedger("released old-path payload did not finish and join inside its original outcome window") }
            XCTAssertFalse(staleSuccess, "canceled old-path capture may finish but cannot publish success within the original outcome window")
            XCTAssertFalse(staleActive, "canceled old-path capture cannot temporarily claim active Atlas")
            XCTAssertEqual(try help(trigger(f)), "Workspace: Empty scope. Click to switch.")
            let current = try XCTUnwrap(popover(f))
            XCTAssertTrue(try nodes(current).contains { self.label($0) == "Empty scope  (0)" })
            XCTAssertFalse(try nodes(current).contains { self.label($0) == "Atlas  (2)" })
            XCTAssertEqual(try useStarts(f), 1)
        }
    }
    func testFailedSelectionShowsFixedFeedbackAndPreservesConfirmedTide() throws {
        try withFixture(initialPath: true, useExit: 23) { f in
            let content = try admitTideRows(f)
            try selectAtlas(f, from: content)
            try requirePayloadStatusAndAbsence(f, operation: "use", identity: "Atlas", mode: "populated", code: 23,
                installedState: { f.model.toast == "Couldn't switch workspace. Try again." })
            XCTAssertEqual(f.model.toast, "Couldn't switch workspace. Try again.",
                "nonzero actual payload must show fixed feedback, without raw stderr")
            XCTAssertEqual(try help(trigger(f)), "Workspace: Tide. Click to switch.")
        }
    }
    func testConfiguredBeforeMountLoadsRowsAndSuccessfulSelectionIsDelivered() throws {
        try withFixture(initialPath: true, useExit: 0) { f in
            try requirePayloadStatusAndAbsence(f, operation: "ls", identity: "--json", mode: "populated", code: 0,
                seconds: startupBound, installedState: {
                    guard let value = try? self.trigger(f) else { return false }
                    return self.help(value) == "Workspace: Tide. Click to switch."
                })
            print("WORKSPACE_INITIAL_STATE active=Tide exact_trigger_help_observed=true")
            let content = try open(f)
            try ready(f, phase: .rows, capturedContent: content) { try nodes(content).contains { label($0) == "Atlas  (2)" } && nodes(content).contains { label($0) == "Tide  (1)" } }
            try selectAtlas(f, from: content)
            let pressedAt = ProcessInfo.processInfo.systemUptime
            var successObservedBeforeExpiry = f.model.toast == "Workspace: Atlas"
            print("WORKSPACE_SELECTION immediate_success=\(successObservedBeforeExpiry)")
            try requirePayloadStatusAndAbsence(f, operation: "use", identity: "Atlas", mode: "populated", code: 0) {
                if ProcessInfo.processInfo.systemUptime - pressedAt <= self.actionBound,
                   f.model.toast == "Workspace: Atlas" { successObservedBeforeExpiry = true }
            }
            // Child exit is not MainActor result publication. Use only the
            // remainder of the already-started original two-second window.
            let remaining = actionBound - (ProcessInfo.processInfo.systemUptime - pressedAt)
            if !successObservedBeforeExpiry, remaining > 0 {
                successObservedBeforeExpiry = try observedWithin(f, seconds: remaining) {
                    let success = f.model.toast == "Workspace: Atlas"
                    return success && ProcessInfo.processInfo.systemUptime - pressedAt <= self.actionBound
                }
            }
            XCTAssertTrue(successObservedBeforeExpiry,
                "HEALTHY_SELECTION: success must be observed immediately or during the original2second action window, not after toast expiry")
            XCTAssertTrue(try help(trigger(f)).hasPrefix("Workspace: Atlas"))
        }
    }
    func testCompletedZeroProjectWorkspaceThenPathChangeReloadsActualMountedState() throws {
        try withFixture(initialPath: true, initialEmpty: true, useExit: 0) { f in
            try requirePayloadStatusAndAbsence(f, operation: "ls", identity: "--json", mode: "empty", code: 0, seconds: startupBound)
            let first = try open(f)
            try ready(f, phase: .rows, capturedContent: first) { try nodes(first).contains { label($0) == "Empty scope  (0)" } }
            let initialEmptyScopeInstalled = try help(trigger(f)).hasPrefix("Workspace: Empty scope")
            XCTAssertTrue(initialEmptyScopeInstalled,
                "installed State, not child exit alone, must witness the completed first load")
            guard initialEmptyScopeInstalled else { throw InvalidObserver.admission }
            try press(trigger(f))
            try ready(f, phase: .close) { try popover(f) == nil }
            f.model.commandemPath = f.executable.path
            let second = try open(f)
            try ready(f, phase: .successorPayload, failure: "WORKSPACE_LOADING: completed first load did not reload after exact CLI path changed") {
                try hasPayloadStatus(f, operation: "ls", identity: "--json", mode: "populated", code: 0)
            }
            try ready(f, phase: .rows, capturedContent: second) { try nodes(second).contains { label($0) == "Atlas  (2)" } && nodes(second).contains { label($0) == "Tide  (1)" } }
        }
    }
    func testNilToConfiguredArmRemainsInconclusiveWithoutFirstTaskCompletionWitness() throws {
        try withFixture(initialPath: false, useExit: 0) { f in
            let first = try open(f)
            let initialAtlas = try nodes(first).contains { label($0) == "Atlas  (2)" }
            XCTAssertFalse(initialAtlas)
            guard !initialAtlas else { throw InvalidObserver.admission }
            let initialEvents = try events(f)
            XCTAssertTrue(initialEvents.isEmpty, "nil path must not launch the fake; fresh isolated outer process excludes a real CLI")
            guard initialEvents.isEmpty else { throw InvalidObserver.admission }
            try press(trigger(f))
            try ready(f, phase: .close) { try popover(f) == nil }
            f.model.commandemPath = f.executable.path
            let second = try open(f)
            let arrived = try observedWithin(f) {
                try hasPayloadStatus(f, operation: "ls", identity: "--json", mode: "populated", code: 0)
            }
            let atlas = try nodes(second).contains { label($0) == "Atlas  (2)" }
            print("WORKSPACE_NIL_ARM verdict=INCONCLUSIVE producer_status_arrived=\(arrived) atlas_row=\(atlas) first_nil_task_completion=unobservable")
            throw XCTSkip("INCONCLUSIVE: existing API cannot directly witness first nil-path task completion; do not count as healthy or product RED")
        }
    }
    func testFailedSelectionDoesNotClaimSuccessAtObservedBoundaryOrRetainFalseActiveState() throws {
        try withFixture(initialPath: true, useExit: 23) { f in
            try requirePayloadStatusAndAbsence(f, operation: "ls", identity: "--json", mode: "populated", code: 0,
                seconds: startupBound, installedState: {
                    guard let value = try? self.trigger(f) else { return false }
                    return self.help(value) == "Workspace: Tide. Click to switch."
                })
            print("WORKSPACE_INITIAL_STATE active=Tide exact_trigger_help_observed=true")
            let content = try open(f)
            try ready(f, phase: .rows, capturedContent: content) { try nodes(content).contains { label($0) == "Atlas  (2)" } }
            try selectAtlas(f, from: content)
            // Capture before any wait: a later2.6s toast expiry cannot erase it.
            let immediateToast = f.model.toast
            let immediateHelp = try help(trigger(f))
            print("WORKSPACE_SELECTION immediate_success=\(immediateToast == "Workspace: Atlas") immediate_active=\(immediateHelp.hasPrefix("Workspace: Atlas"))")
            try requirePayloadStatusAndAbsence(f, operation: "use", identity: "Atlas", mode: "populated", code: 23)
            XCTAssertNotEqual(immediateToast, "Workspace: Atlas", "WORKSPACE_TRUTH: failed payload must not have claimed success before its outcome")
            XCTAssertFalse(immediateHelp.hasPrefix("Workspace: Atlas"), "WORKSPACE_TRUTH: failed payload must not have claimed active Atlas")
            XCTAssertFalse(try help(trigger(f)).hasPrefix("Workspace: Atlas"), "WORKSPACE_TRUTH: failure must not leave active Atlas")
        }
    }
    // Matching-only additions: insert inside WorkspaceSelectionBaselineTests.
    // Requires the separately reviewed exact fake argv branch for use --clear.

    func testClearSuccessfulSelectionReportsAllProjectsAfterExactCommandSuccess() throws {
        try withFixture(initialPath: true, useExit: 0) { f in
            try self.requirePayloadStatusAndAbsence(f, operation: "ls", identity: "--json", mode: "populated", code: 0,
                seconds: self.startupBound, installedState: {
                    guard let value = try? self.trigger(f) else { return false }
                    return self.help(value) == "Workspace: Tide. Click to switch."
                })
            let content = try self.open(f)
            let matches = try self.nodes(content).filter {
                self.isButton($0) && self.label($0) == "All projects"
            }
            guard matches.count == 1, let action = matches.first else {
                XCTFail("INVALID_WORKSPACE_OBSERVER: exact All projects row must be unique")
                throw InvalidObserver.admission
            }
            let actionDeadline = ProcessInfo.processInfo.systemUptime + self.actionBound
            var outcomeObserved = false
            try self.press(action)
            try self.requirePayloadStatusAndAbsence(f, operation: "use", identity: "--clear", mode: "populated", code: 0,
                seconds: max(0, actionDeadline - ProcessInfo.processInfo.systemUptime), observe: {
                    guard let value = try? self.trigger(f) else { return }
                    let matches = f.model.toast == "All projects"
                        && self.help(value) == "Workspaces (scope the sidebar to a project set)"
                    if matches, ProcessInfo.processInfo.systemUptime <= actionDeadline { outcomeObserved = true }
                })
            // PID bookkeeping is not a MainActor feedback witness. Observe only
            // the remainder of the same action deadline; reject late positives.
            if !outcomeObserved {
                outcomeObserved = try self.observedWithin(f,
                    seconds: max(0, actionDeadline - ProcessInfo.processInfo.systemUptime)) {
                        let currentHelp = try self.help(self.trigger(f))
                        return f.model.toast == "All projects"
                            && currentHelp == "Workspaces (scope the sidebar to a project set)"
                            && ProcessInfo.processInfo.systemUptime <= actionDeadline
                    }
            }
            XCTAssertTrue(outcomeObserved, "WORKSPACE_CLEAR_SUCCESS: exact successful clear did not report All projects within the original action bound")
            XCTAssertEqual(try self.help(self.trigger(f)), "Workspaces (scope the sidebar to a project set)")
        }
    }

    func testClearFailedSelectionReportsFailureAndRetainsInstalledTide() throws {
        try withFixture(initialPath: true, useExit: 23) { f in
            try self.requirePayloadStatusAndAbsence(f, operation: "ls", identity: "--json", mode: "populated", code: 0,
                seconds: self.startupBound, installedState: {
                    guard let value = try? self.trigger(f) else { return false }
                    return self.help(value) == "Workspace: Tide. Click to switch."
                })
            let content = try self.open(f)
            let matches = try self.nodes(content).filter {
                self.isButton($0) && self.label($0) == "All projects"
            }
            guard matches.count == 1, let action = matches.first else {
                XCTFail("INVALID_WORKSPACE_OBSERVER: exact All projects row must be unique")
                throw InvalidObserver.admission
            }
            let actionDeadline = ProcessInfo.processInfo.systemUptime + self.actionBound
            var outcomeObserved = false
            try self.press(action)
            try self.requirePayloadStatusAndAbsence(f, operation: "use", identity: "--clear", mode: "populated", code: 23,
                seconds: max(0, actionDeadline - ProcessInfo.processInfo.systemUptime), observe: {
                    guard let value = try? self.trigger(f) else { return }
                    let matches = f.model.toast == "Couldn't switch workspace. Try again."
                        && self.help(value) == "Workspace: Tide. Click to switch."
                    if matches, ProcessInfo.processInfo.systemUptime <= actionDeadline { outcomeObserved = true }
                })
            // PID bookkeeping is not a MainActor feedback witness. Observe only
            // the remainder of the same action deadline; reject late positives.
            if !outcomeObserved {
                outcomeObserved = try self.observedWithin(f,
                    seconds: max(0, actionDeadline - ProcessInfo.processInfo.systemUptime)) {
                        let currentHelp = try self.help(self.trigger(f))
                        return f.model.toast == "Couldn't switch workspace. Try again."
                            && currentHelp == "Workspace: Tide. Click to switch."
                            && ProcessInfo.processInfo.systemUptime <= actionDeadline
                    }
            }
            XCTAssertTrue(outcomeObserved, "WORKSPACE_CLEAR_FAILURE: exact failed clear did not report failure and retain Tide within the original action bound")
            XCTAssertEqual(try self.help(self.trigger(f)), "Workspace: Tide. Click to switch.")
        }
    }
}
