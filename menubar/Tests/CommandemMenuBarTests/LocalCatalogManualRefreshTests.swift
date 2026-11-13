import AppKit
import Combine
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// This fixture executes only a private passive-catalog CLI shim. It never
/// contacts a model server, starts inference or writes agent/model preferences.
@MainActor
final class LocalCatalogManualRefreshTests: XCTestCase {
    private final class FixtureWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: frameRect.size)
        }
    }

    // ISOLATION: AgentModelPreferences.key (and the other global keys
    // `preferences()` below inspects) have no injectable `defaults`
    // parameter. Every test method constructs exactly one Fixture and closes
    // it, so the override is armed/disarmed here once rather than at each
    // of the ~11 call sites -- redirected into a per-fixture isolated suite
    // instead of racing other `swift test` processes on the real, shared
    // UserDefaults.standard domain.
    @MainActor private final class Fixture {
        let root: URL
        let shim: URL
        let catalog: URL
        let invocations: URL
        let gate: URL
        let hold: URL
        let ready: URL
        let savedCatalog = ChatProviderModels.localCatalog
        let suiteName = "commandem-local-catalog-manual-refresh-test-\(UUID().uuidString)"
        let isolatedDefaults: UserDefaults

        init() throws {
            isolatedDefaults = ScratchDefaults(suiteName: suiteName)!
            TestPrefsOverride.active = isolatedDefaults
            root = FileManager.default.temporaryDirectory
                .appendingPathComponent("local-manual-refresh-" + UUID().uuidString)
            shim = root.appendingPathComponent("fixture-cli")
            catalog = root.appendingPathComponent("catalog.json")
            invocations = root.appendingPathComponent("invocations")
            gate = root.appendingPathComponent("gate")
            hold = root.appendingPathComponent("hold")
            ready = root.appendingPathComponent("ready")
            try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true,
                                                     attributes: [.posixPermissions: 0o700])
            var initialized = false
            defer { if !initialized { try? FileManager.default.removeItem(at: root) } }
            guard mkfifo(gate.path, 0o600) == 0 else { throw NSError(domain: "fixture", code: 1) }
            let quote: (String) -> String = { "'" + $0.replacingOccurrences(of: "'", with: "'\\''") + "'" }
            try """
            #!/bin/sh
            if [ "$1" = provider ] && [ "$2" = ls ] && [ "$3" = --json ]; then printf '%s\\n' '{"profiles":[]}'; exit 0; fi
            if [ "$#" -ne 4 ] || [ "$1" != model ] || [ "$2" != --agent ] || [ "$3" != local ] || [ "$4" != --json ]; then exit 41; fi
            printf '%s\\n' 'model --agent local --json' >> \(quote(invocations.path)) || exit 42
            if [ -f \(quote(hold.path)) ]; then
                exec 3<> \(quote(gate.path)) || exit 43
                printf '%s\\n' 'ready' > \(quote(ready.path)) || exit 44
                IFS= read -r -t 8 released <&3 || exit 45
                exec 3>&-
            fi
            exec /bin/cat \(quote(catalog.path))
            """.write(to: shim, atomically: true, encoding: .utf8)
            try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: shim.path)
            isolatedDefaults.set(AgentModelPreferences.encode(.init()), forKey: AgentModelPreferences.key)
            initialized = true
        }

        func write(_ models: [String], state: String = "ready") throws {
            let data = try JSONSerialization.data(withJSONObject: [
                "agent": "local", "state": state, "models": models, "evidence": []
            ])
            try data.write(to: catalog, options: .atomic)
        }

        func discovered() async {
            await ChatProviderModels.refreshLocal(commandemPath: shim.path, force: true)
        }

        func invocationCount() throws -> Int {
            let text = try String(contentsOf: invocations, encoding: .utf8)
            return text.split(separator: "\n").count
        }

        func release() {
            let fd = Darwin.open(gate.path, O_WRONLY | O_NONBLOCK)
            if fd >= 0 {
                _ = "go\n".withCString { Darwin.write(fd, $0, 3) }
                Darwin.close(fd)
            }
        }

        func close() {
            release()
            ChatProviderModels.installLocalCatalogFixture(savedCatalog)
            TestPrefsOverride.active = nil
            isolatedDefaults.removePersistentDomain(forName: suiteName)
            try? FileManager.default.removeItem(at: root)
        }
    }

    @MainActor private final class MountedPicker {
        let host: NSHostingView<ChatProviderPicker>
        let window: FixtureWindow

        init(commandemPath: String? = nil, agent: String = "local") {
            host = NSHostingView(rootView: ChatProviderPicker(
                agent: .constant(agent), model: .constant("default"), commandemPath: commandemPath))
            window = FixtureWindow(contentRect: NSRect(x: -10000, y: -10000, width: 650, height: 70),
                                   styleMask: [.borderless], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.contentView = host
            window.orderFrontRegardless()
            host.layoutSubtreeIfNeeded()
        }

        func menu() throws -> NSMenu {
            func descendants(_ view: NSView) -> [NSView] {
                [view] + view.subviews.flatMap(descendants)
            }
            let button = try XCTUnwrap(descendants(host).compactMap { $0 as? NSButton }
                .first { $0.accessibilityLabel()?.hasPrefix("Model:") == true })
            let coordinator = try XCTUnwrap(button.target as? DeferredMenu.Coordinator)
            return coordinator.makePrimaryMenu()
        }

        func items() throws -> [NSMenuItem] { try menu().items }

        func close() {
            window.orderOut(nil)
            window.contentView = nil
            window.close()
        }
    }

    func testCurrentPickerOffersExplicitRefreshAfterActualCatalogA() async throws {
        let fixture = try Fixture()
        defer { fixture.close() }
        try fixture.write(["fixture-local-a"])
        await fixture.discovered()
        XCTAssertEqual(ChatProviderModels.localModels, ["fixture-local-a"], "actual passive CLI delivery")
        let mounted = MountedPicker()
        defer { mounted.close() }
        let initial = try mounted.items().map(\.title)
        XCTAssertTrue(initial.contains("fixture-local-a"), "healthy initial A")
        XCTAssertFalse(initial.contains("fixture-local-b"))
        try fixture.write(["fixture-local-b"])
        let afterServerChange = try mounted.items().map(\.title)
        XCTAssertTrue(afterServerChange.contains("fixture-local-a"))
        XCTAssertFalse(afterServerChange.contains("fixture-local-b"), "constructing the native menu must not perform I/O")
        XCTAssertEqual(try fixture.invocationCount(), 1)
        print("LOCAL_MANUAL_BASELINE delivered=A sameMounted=true passiveCalls=1 refreshPresent=\(afterServerChange.contains("Refresh models"))")
        XCTAssertTrue(afterServerChange.contains("Refresh models"),
                      "Local discovery needs a read-only refresh action without switching providers or saving settings")
    }

    func testSupportedDirectRefreshAndReconstructionShowsActualCatalogB() async throws {
        let fixture = try Fixture()
        defer { fixture.close() }
        try fixture.write(["fixture-local-a"])
        await fixture.discovered()
        XCTAssertEqual(ChatProviderModels.localModels, ["fixture-local-a"])
        try fixture.write(["fixture-local-b"])
        await fixture.discovered()
        XCTAssertEqual(ChatProviderModels.localModels, ["fixture-local-b"], "healthy supported discovery opposite")
        let mounted = MountedPicker()
        defer { mounted.close() }
        let items = try mounted.items().map(\.title)
        XCTAssertTrue(items.contains("fixture-local-b"))
        XCTAssertFalse(items.contains("fixture-local-a"))
        XCTAssertEqual(try fixture.invocationCount(), 2)
        print("LOCAL_MANUAL_OPPOSITE delivered=A-then-B newMounted=true passiveCalls=2")
    }

    @MainActor private final class MountedSettings {
        let host: NSHostingView<LocalCatalogRefreshControl>
        let window: FixtureWindow
        init(commandemPath: String?) {
            host = NSHostingView(rootView: LocalCatalogRefreshControl(commandemPath: commandemPath))
            window = FixtureWindow(contentRect: NSRect(x: -10000, y: -10000, width: 300, height: 70),
                                   styleMask: [.borderless], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.contentView = host
            window.orderFrontRegardless()
            host.layoutSubtreeIfNeeded()
        }
        func button() throws -> NSButton {
            func descendants(_ view: NSView) -> [NSView] { [view] + view.subviews.flatMap(descendants) }
            return try XCTUnwrap(descendants(host).compactMap { $0 as? NSButton }
                .first { $0.title == "Refresh models" }, "INVALID: production Settings button provider not observed")
        }
        func close() { window.orderOut(nil); window.contentView = nil; window.close() }
    }

    private func preferences() -> [String: String] {
        let defaults = TestPrefsOverride.defaults
        return [AgentModelPreferences.key, ChatAgentPrefs.defaultKey,
                ChatModelPrefs.defaultKey + ".local"].reduce(into: [:]) {
            $0[$1] = String(describing: defaults.object(forKey: $1))
        }
    }

    private func invokeRefresh(_ mounted: MountedPicker) throws -> Task<Void, Never> {
        let menu = try mounted.menu()
        let index = try XCTUnwrap(menu.items.firstIndex { $0.title == "Refresh models" })
        XCTAssertTrue(menu.items[index].isEnabled)
        menu.performActionForItem(at: index)
        return try XCTUnwrap(LocalCatalogRefreshAction.shared.currentTask,
                             "native menu action must own a joinable refresh task")
    }

    func testManualNativeMenuDeliversChangedCatalogWithoutProviderSwitch() async throws {
        let fixture = try Fixture()
        defer { fixture.close() }
        try fixture.write(["fixture-local-a"])
        await fixture.discovered()
        let mounted = MountedPicker(commandemPath: fixture.shim.path)
        defer { mounted.close() }
        XCTAssertTrue(try mounted.items().map(\.title).contains("fixture-local-a"))
        let before = preferences()
        try fixture.write(["fixture-local-b"])
        let task = try invokeRefresh(mounted)
        await task.value
        XCTAssertEqual(ChatProviderModels.localModels, ["fixture-local-b"])
        let current = try mounted.items().map(\.title)
        XCTAssertTrue(current.contains("fixture-local-b"))
        XCTAssertFalse(current.contains("fixture-local-a"))
        XCTAssertEqual(mounted.host.rootView.agent, "local")
        XCTAssertEqual(mounted.host.rootView.model, "default")
        XCTAssertEqual(try fixture.invocationCount(), 2)
        XCTAssertEqual(preferences(), before, "refresh must not save agent/model defaults")
        XCTAssertNil(LocalCatalogRefreshAction.shared.currentTask)
        XCTAssertFalse(LocalCatalogRefreshAction.shared.isRefreshing)
        print("LOCAL_MANUAL_MATCH delivered=A-then-B sameMounted=true joined=true passiveCalls=2")
    }

    func testManualNativeMenuClearsEmptyAndUnavailableCatalogs() async throws {
        let fixture = try Fixture()
        defer { fixture.close() }
        for state in ["no_models", "unreachable"] {
            try fixture.write(["fixture-local-a"])
            await fixture.discovered()
            let mounted = MountedPicker(commandemPath: fixture.shim.path)
            defer { mounted.close() }
            XCTAssertTrue(try mounted.items().map(\.title).contains("fixture-local-a"))
            try fixture.write([], state: state)
            let task = try invokeRefresh(mounted)
            await task.value
            XCTAssertEqual(ChatProviderModels.localModels, [])
            XCTAssertEqual(ChatProviderModels.localCatalog.state, state)
            XCTAssertFalse(try mounted.items().map(\.title).contains("fixture-local-a"))
        }
        XCTAssertEqual(try fixture.invocationCount(), 4)
    }

    func testManualSingleFlightAndNilCLIOrdinaryProviderOpposites() async throws {
        let fixture = try Fixture()
        defer { fixture.close() }
        try fixture.write(["fixture-local-a"])
        await fixture.discovered()
        let unavailable = MountedPicker()
        defer { unavailable.close() }
        let disabled = try XCTUnwrap(unavailable.items().first { $0.title == "Refresh models" })
        XCTAssertFalse(disabled.isEnabled)
        XCTAssertNil(LocalCatalogRefreshAction.shared.refresh(commandemPath: nil))
        let ordinary = MountedPicker(agent: "claude")
        defer { ordinary.close() }
        XCTAssertFalse(try ordinary.items().map(\.title).contains("Refresh models"))
        let mounted = MountedPicker(commandemPath: fixture.shim.path)
        defer { mounted.close() }
        try fixture.write(["fixture-local-b"])
        try Data().write(to: fixture.hold)
        let first = try invokeRefresh(mounted)
        var delivered = false
        var second: Task<Void, Never>?
        var observationError: Error?
        do {
            let deadline = Date().addingTimeInterval(6)
            while !FileManager.default.fileExists(atPath: fixture.ready.path), Date() < deadline {
                try await Task.sleep(nanoseconds: 20_000_000)
            }
            delivered = FileManager.default.fileExists(atPath: fixture.ready.path)
            XCTAssertTrue(delivered, "INVALID: fake catalog child must reach its finite barrier")
            XCTAssertTrue(LocalCatalogRefreshAction.shared.isRefreshing)
            XCTAssertFalse(try XCTUnwrap(mounted.items().first { $0.title == "Refresh models" }).isEnabled)
            second = LocalCatalogRefreshAction.shared.refresh(commandemPath: fixture.shim.path)
            XCTAssertNotNil(second)
            XCTAssertEqual(try fixture.invocationCount(), 2, "repeated manual request must not start another child")
        } catch { observationError = error }
        fixture.release()
        await first.value
        await second?.value
        if let observationError { throw observationError }
        XCTAssertEqual(ChatProviderModels.localModels, ["fixture-local-b"])
        XCTAssertNil(LocalCatalogRefreshAction.shared.currentTask)
        XCTAssertFalse(LocalCatalogRefreshAction.shared.isRefreshing)
        XCTAssertEqual(try fixture.invocationCount(), 2)
        print("LOCAL_MANUAL_SINGLE_FLIGHT barrierDelivered=\(delivered) children=1 joined=true")
    }


    func testSettingsNativeButtonDeliversActualPassiveRefresh() async throws {
        let fixture = try Fixture()
        var cleanupSafe = true
        defer {
            if cleanupSafe { fixture.close() }
            else { fixture.release(); print("LOCAL_SETTINGS_INVALID ownedRootPreserved=true taskOwnership=unknown") }
        }
        try fixture.write(["fixture-local-a"])
        await fixture.discovered()
        XCTAssertEqual(ChatProviderModels.localModels, ["fixture-local-a"])
        XCTAssertEqual(try fixture.invocationCount(), 1)
        let mounted = SettingsProviderDiagnosticHost(commandemPath: fixture.shim.path)
        defer { mounted.close() }
        let idle = try await mounted.settledProvider()
        idle.report("settings-action-idle")
        XCTAssertEqual(idle.unique?.enabled, true)
        let target = try mounted.retainedTarget(idle)
        let before = preferences()
        try fixture.write(["fixture-local-b"])
        let attempt = try mounted.attemptPress(target)
        cleanupSafe = false
        guard let task = attempt.task else {
            XCTFail("INVALID: public Settings press did not expose the actual joinable task; no delivery verdict")
            return
        }
        await task.value
        cleanupSafe = true
        XCTAssertTrue(attempt.invoked)
        XCTAssertEqual(attempt.returned, true, "typed in-process API must report delivery")
        XCTAssertEqual(ChatProviderModels.localModels, ["fixture-local-b"])
        XCTAssertEqual(try fixture.invocationCount(), 2)
        XCTAssertEqual(preferences(), before)
        XCTAssertNil(LocalCatalogRefreshAction.shared.currentTask)
        XCTAssertFalse(LocalCatalogRefreshAction.shared.isRefreshing)
        print("LOCAL_SETTINGS_ACTION delivered=A-then-B sameNode=true publicPress=true adapter=\(attempt.adapter) joined=true passiveCalls=2")
    }

    func testSettingsLeafRecoversAfterExternalAutomaticDiscovery() async throws {
        let fixture = try Fixture()
        defer { fixture.close() }
        try fixture.write(["fixture-local-a"])
        await fixture.discovered()
        XCTAssertEqual(ChatProviderModels.localModels, ["fixture-local-a"])
        XCTAssertEqual(try fixture.invocationCount(), 1)
        let before = preferences()
        try fixture.write(["fixture-local-b"])
        try Data().write(to: fixture.hold)
        let automatic = Task { @MainActor in
            await ChatProviderModels.refreshLocal(commandemPath: fixture.shim.path, force: true)
        }
        var mounted: SettingsProviderDiagnosticHost?
        defer { mounted?.close() }
        var delivered = false
        var initial: SettingsProviderSnapshot?
        var initialBusy = false
        var observationError: Error?
        do {
            let deliveryDeadline = Date().addingTimeInterval(6)
            while !FileManager.default.fileExists(atPath: fixture.ready.path), Date() < deliveryDeadline {
                try await Task.sleep(nanoseconds: 20_000_000)
            }
            delivered = FileManager.default.fileExists(atPath: fixture.ready.path)
            if delivered {
                let host = SettingsProviderDiagnosticHost(commandemPath: fixture.shim.path)
                mounted = host
                initial = try await host.settledProvider()
                initialBusy = ChatProviderModels.isRefreshingLocalCatalog
            }
        } catch { observationError = error }
        // Join before ANY throw/assert/return/teardown after automatic start.
        fixture.release()
        await automatic.value
        if let observationError { throw observationError }
        guard delivered, let mounted, let initial, let initialEnabled = initial.unique?.enabled else {
            XCTFail("INVALID: delivered automatic barrier and unique production provider required")
            return
        }
        initial.report("legacy-settings-auto-held")
        XCTAssertTrue(initialBusy)
        XCTAssertFalse(initialEnabled, "busy automatic discovery must disable new Settings button")
        XCTAssertEqual(ChatProviderModels.localModels, ["fixture-local-b"])
        XCTAssertFalse(ChatProviderModels.isRefreshingLocalCatalog)
        XCTAssertEqual(try fixture.invocationCount(), 2)
        let deadline = Date().addingTimeInterval(2)
        var completed = mounted.observeProvider()
        while completed.unique?.enabled != true && Date() < deadline {
            try await Task.sleep(nanoseconds: 20_000_000)
            completed = mounted.observeProvider()
        }
        let rebuilt = SettingsProviderDiagnosticHost(commandemPath: fixture.shim.path)
        defer { rebuilt.close() }
        let healthy = try await rebuilt.settledProvider()
        guard let recovered = completed.unique?.enabled,
              completed.hostIdentity == initial.hostIdentity,
              healthy.unique?.enabled == true else {
            XCTFail("INVALID: original same-host provider and enabled rebuilt healthy opposite required")
            return
        }
        XCTAssertEqual(preferences(), before)
        print("LOCAL_SETTINGS_AUTO delivered=\(delivered) initiallyDisabled=\(!initialEnabled) sameMountedRecovered=\(recovered) rebuiltEnabled=\(healthy.unique?.enabled == true) passiveCalls=2 presses=0")
        XCTAssertTrue(recovered, "existing Settings button must recover when external automatic discovery finishes")
    }


    private struct SettingsProviderRecord: Encodable {
        let node: Int
        let className: String
        let role: String?
        let identifier: String?
        let title: String?
        let label: String?
        let enabled: Bool?
        let frame: [Double]?
        let adapter: String
    }

    @MainActor private struct SettingsProviderSnapshot {
        let records: [SettingsProviderRecord]
        // Strong identities are private test state, never encoded as metadata.
        let objectsByNode: [Int: NSObject]
        let exactMatches: [SettingsProviderRecord]
        let truncated: Bool
        let hostIdentity: String
        var unique: SettingsProviderRecord? {
            !truncated && exactMatches.count == 1 ? exactMatches[0] : nil
        }
        var retainedUnique: (SettingsProviderRecord, NSObject)? {
            guard let record = unique, let object = objectsByNode[record.node] else { return nil }
            return (record, object)
        }
        func report(_ phase: String) {
            let encoder = JSONEncoder()
            encoder.outputFormatting = [.sortedKeys]
            let payload: [String: String] = ["phase": phase, "host": hostIdentity,
                "exactMatches": String(exactMatches.count), "truncated": String(truncated)]
            if let header = try? encoder.encode(payload) {
                print("LOCAL_SETTINGS_PROVIDER " + String(decoding: header, as: UTF8.self))
            }
            for record in records {
                if let line = try? encoder.encode(record) {
                    print("LOCAL_SETTINGS_PROVIDER_NODE " + String(decoding: line, as: UTF8.self))
                }
            }
        }
    }

    private enum SettingsPressAdmissionError: Error, Equatable {
        case unavailableProvider, changedHostOrNode, unknownEnabled, disabled
        case existingManualTask, selectorDisallowed, typedActionUnavailable
    }

    @MainActor private struct SettingsPressTarget {
        let hostIdentity: ObjectIdentifier
        let object: NSObject
    }

    @MainActor private struct SettingsPressAttempt {
        let adapter: String
        let invoked: Bool
        let returned: Bool?
        let task: Task<Void, Never>?
    }

    @MainActor private final class SettingsProviderDiagnosticHost {
        let host: NSHostingView<AnyView>
        let window: FixtureWindow
        init(commandemPath: String?) {
            // Test rendering environment only. It exposes the actual production
            // leaf's in-process providers; it NEVER overrides isEnabled. Same
            // precedent as ProjectPaneFindFixture and DesktopRightClick fixtures.
            let view = LocalCatalogRefreshControl(commandemPath: commandemPath)
                .environment(\.accessibilityEnabled, true)
            host = NSHostingView(rootView: AnyView(view))
            host.frame = NSRect(x: 0, y: 0, width: 300, height: 70)
            window = FixtureWindow(contentRect: NSRect(x: -10000, y: -10000, width: 300, height: 70),
                                   styleMask: [.borderless], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.contentView = host
            window.orderFrontRegardless()
            host.layoutSubtreeIfNeeded()
        }

        // No XCTest assertions in observation/polling. Local public AppKit
        // interfaces only: no AXUIElement, TCC/HID, focus, mouse or key events.
        func observeProvider() -> SettingsProviderSnapshot {
            host.layoutSubtreeIfNeeded()
            var pending: [(NSObject, Int)] = [(host, 0)]
            var cursor = 0, seen = Set<ObjectIdentifier>()
            var records: [SettingsProviderRecord] = []
            var objectsByNode: [Int: NSObject] = [:]
            var truncated = false
            func bounded(_ value: String?) -> String? { value.map { String($0.prefix(160)) } }
            func frame(_ value: NSRect?) -> [Double]? {
                guard let value else { return nil }
                let fields = [Double(value.origin.x), Double(value.origin.y), Double(value.size.width), Double(value.size.height)]
                return fields.allSatisfy(\.isFinite) ? fields : nil
            }
            while cursor < pending.count {
                if seen.count >= 256 { truncated = true; break }
                let (object, depth) = pending[cursor]
                cursor += 1
                guard seen.insert(ObjectIdentifier(object)).inserted else { continue }
                var role: String?, identifier: String?, title: String?, label: String?, enabled: Bool?, rect: NSRect?
                var children: [NSObject] = []
                var adapter = "legacy-public-informal"
                func appendChildren(_ values: [Any]?) {
                    guard let values else { return }
                    if values.count > 64 { truncated = true }
                    for value in values.prefix(64) {
                        if let child = value as? NSObject { children.append(child) } else { truncated = true }
                    }
                }
                if let accessible = object as? any NSAccessibilityProtocol {
                    adapter = "modern-full-protocol"
                    role = accessible.accessibilityRole()?.rawValue
                    identifier = accessible.accessibilityIdentifier()
                    title = accessible.accessibilityTitle()
                    label = accessible.accessibilityLabel()
                    enabled = accessible.isAccessibilityEnabled()
                    rect = accessible.accessibilityFrame()
                    appendChildren(accessible.accessibilityChildren())
                    appendChildren(accessible.accessibilityContents())
                } else if (object as AnyObject).accessibilityRole != nil {
                    adapter = "modern-dynamic-public-methods"
                    let accessible: AnyObject = object
                    let publicRole: NSAccessibility.Role? = accessible.accessibilityRole?()
                    role = publicRole?.rawValue
                    identifier = accessible.accessibilityIdentifier?()
                    title = accessible.accessibilityTitle?()
                    label = accessible.accessibilityLabel?()
                    enabled = accessible.isAccessibilityEnabled?()
                    rect = accessible.accessibilityFrame?()
                    appendChildren(accessible.accessibilityChildren?())
                    appendChildren(accessible.accessibilityContents?())
                } else {
                    role = object.accessibilityAttributeValue(.role) as? String
                    identifier = object.accessibilityAttributeValue(.identifier) as? String
                    title = object.accessibilityAttributeValue(.title) as? String
                    label = object.accessibilityAttributeValue(.description) as? String
                    if let number = object.accessibilityAttributeValue(.enabled) as? NSNumber,
                       number.doubleValue == 0 || number.doubleValue == 1 { enabled = number.boolValue }
                }
                // The legacy result stays raw NSArray and is indexed within a
                // cap; never cast a complete provider array to [NSObject] or
                // [NSAccessibilityElement] (a prior diagnostic trapped there).
                for attribute in [NSAccessibility.Attribute.children, .contents] {
                    if let raw = object.accessibilityAttributeValue(attribute) as? NSArray {
                        if raw.count > 64 { truncated = true }
                        for index in 0..<min(raw.count, 64) {
                            if let child = raw.object(at: index) as? NSObject { children.append(child) } else { truncated = true }
                        }
                    }
                }
                if let view = object as? NSView {
                    if view.subviews.count > 64 { truncated = true }
                    children.append(contentsOf: view.subviews.prefix(64).map { $0 as NSObject })
                    if rect == nil { rect = view.frame } // Diagnostic native frame only, not OS frame proof.
                }
                objectsByNode[records.count] = object
                records.append(SettingsProviderRecord(node: records.count,
                    className: String(reflecting: type(of: object)), role: bounded(role),
                    identifier: bounded(identifier), title: bounded(title), label: bounded(label),
                    enabled: enabled, frame: frame(rect), adapter: adapter))
                if depth >= 16 {
                    if !children.isEmpty { truncated = true }
                    continue
                }
                for child in children {
                    if pending.count >= 1024 { truncated = true; break }
                    pending.append((child, depth + 1))
                }
            }
            // Admission is a SAME-NODE conjunction. Label/title lookalikes are
            // logged but never substitute for exact ID + button role + uniqueness.
            let exact = records.filter {
                $0.identifier == "local.models.refresh" && $0.role == NSAccessibility.Role.button.rawValue
            }
            return SettingsProviderSnapshot(records: records, objectsByNode: objectsByNode, exactMatches: exact,
                truncated: truncated, hostIdentity: String(describing: ObjectIdentifier(host)))
        }

        func settledProvider(seconds: TimeInterval = 1) async throws -> SettingsProviderSnapshot {
            let deadline = Date().addingTimeInterval(seconds)
            var snapshot = observeProvider()
            while snapshot.unique == nil && Date() < deadline {
                try await Task.sleep(nanoseconds: 20_000_000)
                snapshot = observeProvider()
            }
            return snapshot
        }
        func retainedTarget(_ snapshot: SettingsProviderSnapshot) throws -> SettingsPressTarget {
            guard snapshot.hostIdentity == String(describing: ObjectIdentifier(host)),
                  let (_, object) = snapshot.retainedUnique else {
                throw SettingsPressAdmissionError.unavailableProvider
            }
            return SettingsPressTarget(hostIdentity: ObjectIdentifier(host), object: object)
        }

        // SAME exact provider on one unchanged host. Only typed public methods;
        // never NSButton/title fallback, NSObject.perform, legacy Void, or AXUIElement.
        // No await between fresh admission and action/ownership capture.
        func attemptPress(_ target: SettingsPressTarget,
                          omitInvocation: Bool = false) throws -> SettingsPressAttempt {
            let snapshot = observeProvider()
            guard target.hostIdentity == ObjectIdentifier(host),
                  let (record, object) = snapshot.retainedUnique,
                  object === target.object else { throw SettingsPressAdmissionError.changedHostOrNode }
            guard let enabled = record.enabled else { throw SettingsPressAdmissionError.unknownEnabled }
            guard enabled else { throw SettingsPressAdmissionError.disabled }
            guard LocalCatalogRefreshAction.shared.currentTask == nil else {
                throw SettingsPressAdmissionError.existingManualTask
            }
            let selector = NSSelectorFromString("accessibilityPerformPress")
            let returned: Bool
            let adapter: String
            if let accessible = object as? any NSAccessibilityProtocol {
                guard accessible.isAccessibilitySelectorAllowed(selector) else {
                    throw SettingsPressAdmissionError.selectorDisallowed
                }
                adapter = "modern-full-protocol"
                if omitInvocation {
                    return SettingsPressAttempt(adapter: adapter, invoked: false, returned: nil, task: nil)
                }
                returned = accessible.accessibilityPerformPress()
            } else {
                let accessible: AnyObject = object
                guard accessible.isAccessibilitySelectorAllowed?(selector) == true else {
                    throw SettingsPressAdmissionError.selectorDisallowed
                }
                guard let press = accessible.accessibilityPerformPress else {
                    throw SettingsPressAdmissionError.typedActionUnavailable
                }
                adapter = "modern-dynamic-public-methods"
                if omitInvocation {
                    return SettingsPressAttempt(adapter: adapter, invoked: false, returned: nil, task: nil)
                }
                returned = press()
            }
            // Even a false-returning API might act: capture ownership before
            // any caller assertion/throw. The caller must join this actual task.
            return SettingsPressAttempt(adapter: adapter, invoked: true, returned: returned,
                                        task: LocalCatalogRefreshAction.shared.currentTask)
        }
        func close() { window.orderOut(nil); window.contentView = nil; window.close() }
    }

    // Stage1: READ ONLY provider inventory; no press and no automatic-busy
    // verdict. The original failing NSButton-based method is left unchanged.
    func testSettingsProviderInventoryIdleAndNilCLIOpposites() async throws {
        let fixture = try Fixture()
        defer { fixture.close() }
        try fixture.write(["fixture-local-a"])
        await fixture.discovered()
        let deliveredA = ChatProviderModels.localModels == ["fixture-local-a"]
        print("LOCAL_SETTINGS_PROVIDER_INPUT deliveredA=\(deliveredA) passiveCalls=\(try fixture.invocationCount())")
        guard deliveredA else { XCTFail("INVALID: initial catalog A delivery absent"); return }
        let before = preferences()
        let idle = SettingsProviderDiagnosticHost(commandemPath: fixture.shim.path)
        defer { idle.close() }
        let idleSnapshot = try await idle.settledProvider()
        idleSnapshot.report("idle-cli")
        let nilCLI = SettingsProviderDiagnosticHost(commandemPath: nil)
        defer { nilCLI.close() }
        let nilSnapshot = try await nilCLI.settledProvider()
        nilSnapshot.report("nil-cli")
        guard let idleEnabled = idleSnapshot.unique?.enabled,
              let nilEnabled = nilSnapshot.unique?.enabled else {
            XCTFail("INVALID: exact same-node ID+button role unique complete provider not observed for idle and nil CLI")
            return
        }
        XCTAssertTrue(idleEnabled, "idle regular CLI must expose enabled refresh")
        XCTAssertFalse(nilEnabled, "nil CLI must expose disabled refresh")
        XCTAssertEqual(try fixture.invocationCount(), 1, "provider inventory must not trigger discovery")
        XCTAssertEqual(preferences(), before, "provider inventory must not save preferences")
        XCTAssertNil(LocalCatalogRefreshAction.shared.currentTask, "provider inventory must not press the refresh action")
        print("LOCAL_SETTINGS_PROVIDER_CALIBRATION deliveredA=\(deliveredA) idleEnabled=\(idleEnabled) nilEnabled=\(nilEnabled) presses=0 passiveCalls=\(try fixture.invocationCount())")
    }


    // Stage2: qualified in-process provider, held -> joined automatic B on one
    // unchanged host. No press, rootView assignment or product notification.
    func testSettingsQualifiedProviderRecoversAfterJoinedAutomaticDiscovery() async throws {
        let fixture = try Fixture()
        defer { fixture.close() }
        try fixture.write(["fixture-local-a"])
        await fixture.discovered()
        let deliveredA = ChatProviderModels.localModels == ["fixture-local-a"]
        print("LOCAL_SETTINGS_STAGE2_INPUT deliveredA=\(deliveredA) passiveCalls=\(try fixture.invocationCount())")
        guard deliveredA else { XCTFail("INVALID: initial catalog A delivery absent"); return }
        let before = preferences()
        try fixture.write(["fixture-local-b"])
        try Data().write(to: fixture.hold)
        let automatic = Task { @MainActor in
            await ChatProviderModels.refreshLocal(commandemPath: fixture.shim.path, force: true)
        }
        var mounted: SettingsProviderDiagnosticHost?
        defer { mounted?.close() }
        var initial: SettingsProviderSnapshot?
        var delivered = false
        var observedBusy: Bool?
        var observationError: Error?
        do {
            let deadline = Date().addingTimeInterval(6)
            while !FileManager.default.fileExists(atPath: fixture.ready.path), Date() < deadline {
                try await Task.sleep(nanoseconds: 20_000_000)
            }
            delivered = FileManager.default.fileExists(atPath: fixture.ready.path)
            // Mount ONLY after this real child reaches its owned held barrier.
            // Otherwise an idle mount could confound the intended initial state.
            if delivered {
                let host = SettingsProviderDiagnosticHost(commandemPath: fixture.shim.path)
                mounted = host
                initial = try await host.settledProvider()
                observedBusy = ChatProviderModels.isRefreshingLocalCatalog
            }
        } catch { observationError = error }
        // No assertion, throw, early return or fixture/window teardown between
        // task creation and releasing+joining the real automatic request.
        fixture.release()
        await automatic.value
        if let observationError { throw observationError }
        initial?.report("stage2-held-initial")
        guard delivered else { XCTFail("INVALID: automatic child barrier not delivered"); return }
        guard let mounted, let initial, let initialEnabled = initial.unique?.enabled else {
            XCTFail("INVALID: initial exact unique same-node button provider unavailable")
            return
        }
        guard observedBusy == true, !initialEnabled else {
            XCTFail("INVALID for completed recovery contrast: held automatic busy/disabled state not observed")
            return
        }
        let deliveredB = ChatProviderModels.localModels == ["fixture-local-b"]
        let completedNotBusy = !ChatProviderModels.isRefreshingLocalCatalog
        let passiveCalls = try fixture.invocationCount()
        print("LOCAL_SETTINGS_STAGE2_JOIN barrier=\(delivered) observedBusy=\(observedBusy == true) deliveredB=\(deliveredB) completedNotBusy=\(completedNotBusy) passiveCalls=\(passiveCalls)")
        guard deliveredB, completedNotBusy, passiveCalls == 2 else {
            XCTFail("INVALID: joined automatic B completion not delivered exactly once")
            return
        }
        let deadline = Date().addingTimeInterval(2)
        var completed = mounted.observeProvider()
        while completed.unique?.enabled != true && Date() < deadline {
            try await Task.sleep(nanoseconds: 20_000_000)
            completed = mounted.observeProvider()
        }
        completed.report("stage2-same-host-completed")
        let rebuilt = SettingsProviderDiagnosticHost(commandemPath: fixture.shim.path)
        defer { rebuilt.close() }
        let healthy = try await rebuilt.settledProvider()
        healthy.report("stage2-rebuilt-completed")
        guard let freshEnabled = healthy.unique?.enabled, freshEnabled else {
            XCTFail("INVALID: rebuilt completed-state healthy provider not observed enabled")
            return
        }
        guard let recovered = completed.unique?.enabled,
              completed.hostIdentity == initial.hostIdentity else {
            XCTFail("INVALID: same-host completed provider unavailable or host identity changed")
            return
        }
        guard preferences() == before else {
            XCTFail("INVALID: observation/automatic refresh changed relevant preferences")
            return
        }
        print("LOCAL_SETTINGS_STAGE2_FINAL deliveredA=\(deliveredA) deliveredB=\(deliveredB) initiallyDisabled=\(!initialEnabled) sameMountedHost=true sameMountedRecovered=\(recovered) rebuiltEnabled=\(freshEnabled) presses=0 passiveCalls=\(passiveCalls)")
        // The ONLY semantic opposite is the qualified old host still disabled
        // after joined completion, while a fresh completed host is enabled.
        XCTAssertTrue(recovered, "same mounted Settings leaf must recover when joined automatic discovery finishes")
    }


    // Instrument calibration first on CURRENT production, before notifier repair.
    // Omission is an explicit real-provider delivery discriminator, never a skip.
    func testSettingsPublicProviderPressCalibrationAndDisabledOpposites() async throws {
        let fixture = try Fixture()
        var cleanupSafe = true
        defer {
            if cleanupSafe { fixture.close() }
            else { fixture.release(); print("LOCAL_SETTINGS_INVALID ownedRootPreserved=true taskOwnership=unknown") }
        }
        try fixture.write(["fixture-local-a"])
        await fixture.discovered()
        guard ChatProviderModels.localModels == ["fixture-local-a"],
              try fixture.invocationCount() == 1 else {
            XCTFail("INVALID: calibration A and one actual passive query required")
            return
        }
        let before = preferences()
        let mounted = SettingsProviderDiagnosticHost(commandemPath: fixture.shim.path)
        defer { mounted.close() }
        let idle = try await mounted.settledProvider()
        idle.report("press-calibration-idle")
        guard idle.unique?.enabled == true else {
            XCTFail("INVALID: calibration exact enabled provider required")
            return
        }
        let target = try mounted.retainedTarget(idle)
        try fixture.write(["fixture-local-b"])
        let omission = ProcessInfo.processInfo.environment["COMMANDEM_LOCAL_PRESS_OMIT_INVOCATION"] == "1"
        let attempt = try mounted.attemptPress(target, omitInvocation: omission)
        if omission {
            XCTAssertFalse(attempt.invoked)
            XCTAssertNil(attempt.task)
            XCTAssertNil(LocalCatalogRefreshAction.shared.currentTask)
            XCTAssertEqual(preferences(), before)
            print("LOCAL_SETTINGS_PRESS_OMISSION deliveredA=true providerQualified=true invocationOmitted=true passiveCalls=\(try fixture.invocationCount())")
            // Exactly these delivery expectations must go RED, not compile or
            // provider discovery. Healthy A/count1 remains visible above.
            XCTAssertEqual(ChatProviderModels.localModels, ["fixture-local-b"], "OMISSION_RED: no public press must fail actual B delivery")
            XCTAssertEqual(try fixture.invocationCount(), 2, "OMISSION_RED: no public press must fail expected second query")
            return
        }
        cleanupSafe = false
        guard let task = attempt.task else {
            XCTFail("INVALID: calibration actual public press lacks joinable owner task")
            return
        }
        await task.value
        cleanupSafe = true
        guard attempt.invoked, attempt.returned == true,
              ChatProviderModels.localModels == ["fixture-local-b"],
              try fixture.invocationCount() == 2,
              LocalCatalogRefreshAction.shared.currentTask == nil else {
            XCTFail("INVALID: typed press must join and actually deliver B with exactly two queries")
            return
        }
        XCTAssertFalse(LocalCatalogRefreshAction.shared.isRefreshing)
        XCTAssertEqual(preferences(), before)
        print("LOCAL_SETTINGS_PRESS_CALIBRATION deliveredA=true deliveredB=true sameNode=true apiReturned=true adapter=\(attempt.adapter) joined=true passiveCalls=2")

        let nilCLI = SettingsProviderDiagnosticHost(commandemPath: nil)
        defer { nilCLI.close() }
        let nilSnapshot = try await nilCLI.settledProvider()
        guard nilSnapshot.unique?.enabled == false else {
            XCTFail("INVALID: nil CLI exact disabled provider required")
            return
        }
        let nilTarget = try nilCLI.retainedTarget(nilSnapshot)
        var nilRefused = false
        var nilAttempt: SettingsPressAttempt?
        do { nilAttempt = try nilCLI.attemptPress(nilTarget) }
        catch SettingsPressAdmissionError.disabled { nilRefused = true }
        catch { throw error }
        // Unexpected opposite delivery still owns cleanup before failing.
        if let nilAttempt, nilAttempt.invoked {
            cleanupSafe = false
            guard let task = nilAttempt.task else {
                XCTFail("INVALID: unexpected nil-CLI press lacks joinable ownership")
                return
            }
            await task.value
            cleanupSafe = true
        }
        XCTAssertTrue(nilRefused, "guarded adapter must refuse disabled nil CLI BEFORE API invocation")
        XCTAssertNil(LocalCatalogRefreshAction.shared.currentTask)
        XCTAssertEqual(try fixture.invocationCount(), 2)

        try fixture.write(["fixture-local-c"])
        try Data().write(to: fixture.hold)
        let automatic = Task { @MainActor in
            await ChatProviderModels.refreshLocal(commandemPath: fixture.shim.path, force: true)
        }
        var busyHost: SettingsProviderDiagnosticHost?
        defer { busyHost?.close() }
        var delivered = false, busyRefused = false, busyObserved = false
        var heldCalls: Int?
        var unexpectedBusyAttempt: SettingsPressAttempt?
        var observationError: Error?
        do {
            let deadline = Date().addingTimeInterval(6)
            while !FileManager.default.fileExists(atPath: fixture.ready.path), Date() < deadline {
                try await Task.sleep(nanoseconds: 20_000_000)
            }
            delivered = FileManager.default.fileExists(atPath: fixture.ready.path)
            if delivered {
                let host = SettingsProviderDiagnosticHost(commandemPath: fixture.shim.path)
                busyHost = host
                let snapshot = try await host.settledProvider()
                busyObserved = ChatProviderModels.isRefreshingLocalCatalog && snapshot.unique?.enabled == false
                let busyTarget = try host.retainedTarget(snapshot)
                do {
                    unexpectedBusyAttempt = try host.attemptPress(busyTarget)
                    if unexpectedBusyAttempt?.invoked == true { cleanupSafe = false }
                } catch SettingsPressAdmissionError.disabled { busyRefused = true }
                heldCalls = try fixture.invocationCount()
            }
        } catch { observationError = error }
        fixture.release()
        await automatic.value
        if let unexpectedBusyAttempt, unexpectedBusyAttempt.invoked {
            guard let task = unexpectedBusyAttempt.task else {
                XCTFail("INVALID: unexpected busy press lacks joinable ownership")
                return
            }
            await task.value
            cleanupSafe = true
        }
        if let observationError { throw observationError }
        XCTAssertTrue(delivered, "INVALID: busy opposite must reach actual owned FIFO barrier")
        XCTAssertTrue(busyObserved, "INVALID: actual busy and same-node disabled state required")
        XCTAssertTrue(busyRefused, "guarded adapter must refuse disabled busy provider BEFORE API invocation")
        XCTAssertEqual(heldCalls, 3, "only the already-started automatic request may exist")
        XCTAssertEqual(try fixture.invocationCount(), 3)
        XCTAssertEqual(ChatProviderModels.localModels, ["fixture-local-c"])
        XCTAssertNil(LocalCatalogRefreshAction.shared.currentTask)
        XCTAssertFalse(ChatProviderModels.isRefreshingLocalCatalog)
        XCTAssertEqual(preferences(), before)
        print("LOCAL_SETTINGS_PRESS_OPPOSITES nilRefused=\(nilRefused) busyRefused=\(busyRefused) busyBarrier=\(delivered) automaticJoined=true extraManualQueries=0 passiveCalls=3")
    }



    // Post-treatment coverage, not an additional pre-treatment RED: Stage2
    // already established the bounded leaf recovery failure. No press here.
    func testSettingsObservedAutomaticLifecyclePublishesStartAndJoinedSuccessOrMalformedFailure() async throws {
        for outcome in ["success", "malformed"] {
            let fixture = try Fixture()
            defer { fixture.close() }
            try fixture.write(["fixture-local-a"])
            await fixture.discovered()
            guard ChatProviderModels.localModels == ["fixture-local-a"],
                  try fixture.invocationCount() == 1 else {
                XCTFail("INVALID: lifecycle initial A was not delivered once")
                return
            }
            let before = preferences()
            var transitions: [Bool] = []
            let subscription = LocalCatalogRefreshState.shared.$isRefreshing
                .dropFirst().sink { transitions.append($0) }
            defer { subscription.cancel() }
            // These requests are rejected before creating a fixture child.
            await ChatProviderModels.refreshLocal(commandemPath: nil, force: true)
            await ChatProviderModels.refreshLocal(commandemPath: fixture.shim.path, force: false)
            guard transitions.isEmpty, try fixture.invocationCount() == 1 else {
                XCTFail("INVALID: nil/cooldown opposite created a query or state publication")
                return
            }
            let mounted = SettingsProviderDiagnosticHost(commandemPath: fixture.shim.path)
            defer { mounted.close() }
            let idle = try await mounted.settledProvider()
            guard idle.unique?.enabled == true else {
                idle.report("lifecycle-" + outcome + "-idle-invalid")
                XCTFail("INVALID: idle same-node production provider unavailable or disabled")
                return
            }
            if outcome == "success" {
                try fixture.write(["fixture-local-b"])
            } else {
                try Data("not-json".utf8).write(to: fixture.catalog, options: .atomic)
            }
            try Data().write(to: fixture.hold)
            let automatic = Task { @MainActor in
                await ChatProviderModels.refreshLocal(commandemPath: fixture.shim.path, force: true)
            }
            var delivered = false
            var held: SettingsProviderSnapshot?
            var observedBusy: Bool?
            var heldTransitions: [Bool] = []
            var heldCalls: Int?
            var observationError: Error?
            do {
                let deadline = Date().addingTimeInterval(6)
                while !FileManager.default.fileExists(atPath: fixture.ready.path), Date() < deadline {
                    try await Task.sleep(nanoseconds: 20_000_000)
                }
                delivered = FileManager.default.fileExists(atPath: fixture.ready.path)
                if delivered {
                    let renderDeadline = Date().addingTimeInterval(2)
                    var snapshot = mounted.observeProvider()
                    while snapshot.unique?.enabled != false && Date() < renderDeadline {
                        try await Task.sleep(nanoseconds: 20_000_000)
                        snapshot = mounted.observeProvider()
                    }
                    held = snapshot
                    observedBusy = ChatProviderModels.isRefreshingLocalCatalog
                    // Same owner is in flight, so this must not start a child.
                    await ChatProviderModels.refreshLocal(commandemPath: fixture.shim.path, force: true)
                    heldTransitions = transitions
                    heldCalls = try fixture.invocationCount()
                }
            } catch { observationError = error }
            fixture.release()
            await automatic.value
            if let observationError { throw observationError }
            held?.report("lifecycle-" + outcome + "-held")
            guard delivered, observedBusy == true,
                  held?.unique?.enabled == false,
                  held?.hostIdentity == idle.hostIdentity,
                  heldTransitions == [true], heldCalls == 2 else {
                XCTFail("INVALID: lifecycle held delivery, same-host disabled start or rejection control absent")
                return
            }
            let deadline = Date().addingTimeInterval(2)
            var completed = mounted.observeProvider()
            while completed.unique?.enabled != true && Date() < deadline {
                try await Task.sleep(nanoseconds: 20_000_000)
                completed = mounted.observeProvider()
            }
            completed.report("lifecycle-" + outcome + "-joined")
            let nilCLI = SettingsProviderDiagnosticHost(commandemPath: nil)
            defer { nilCLI.close() }
            let nilSnapshot = try await nilCLI.settledProvider()
            let expected = outcome == "success" ? ["fixture-local-b"] : ["fixture-local-a"]
            let calls = try fixture.invocationCount()
            XCTAssertEqual(ChatProviderModels.localModels, expected,
                           "success delivers B; malformed failure must preserve A")
            XCTAssertFalse(ChatProviderModels.isRefreshingLocalCatalog)
            XCTAssertEqual(transitions, [true, false], "only accepted start and joined completion publish")
            XCTAssertEqual(calls, 2)
            XCTAssertEqual(completed.hostIdentity, idle.hostIdentity)
            XCTAssertEqual(completed.unique?.enabled, true, "same idle-mounted production leaf must recover")
            XCTAssertEqual(nilSnapshot.unique?.enabled, false, "nil CLI stays disabled")
            XCTAssertEqual(preferences(), before)
            XCTAssertNil(LocalCatalogRefreshAction.shared.currentTask)
            print("LOCAL_SETTINGS_LIFECYCLE outcome=\(outcome) deliveredA=true barrier=\(delivered) sameHost=\(completed.hostIdentity == idle.hostIdentity) heldDisabled=\(held?.unique?.enabled == false) joinedEnabled=\(completed.unique?.enabled == true) events=\(transitions) passiveCalls=\(calls) presses=0")
        }
    }

}
