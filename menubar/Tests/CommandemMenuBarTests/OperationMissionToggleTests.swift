import AppKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Only the actual standalone production checkbox is mounted. The board's
/// installed State, inspector, transport and Save lifecycle are not reconstructed.
@MainActor
final class OperationMissionToggleTests: XCTestCase {
    private final class Owner: ObservableObject {
        @Published var selected = false
        var callbackValues: [Bool] = []
        var inspectorIdentity = "unchanged-inspector"
        var binding: Binding<Bool> {
            Binding(get: { self.selected }, set: {
                self.callbackValues.append($0)
                self.selected = $0
            })
        }
    }

    private struct MountedToggle: View {
        @ObservedObject var owner: Owner
        let mission: CommandemRoadmapBoard.Mission
        var body: some View {
            let binding = owner.binding
            OperationMissionToggle(card: mission, selected: binding.wrappedValue,
                                   onSelect: { binding.wrappedValue = $0 })
                .padding(12)
        }
    }

    private final class OwnedWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: frameRect.size)
        }
    }

    private enum Invalid: Error { case nativeCheckboxUnavailable }

    @MainActor
    private struct Fixture {
        let owner: Owner
        let host: NSHostingView<AnyView>
        let window: OwnedWindow
        let expectedIdentifier: String
        func settle() {
            host.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.01))
            host.layoutSubtreeIfNeeded()
        }
        func nodes() throws -> [NSObject] {
            var pending: [NSObject] = [host], seen = Set<ObjectIdentifier>(), result: [NSObject] = []
            while !pending.isEmpty, seen.count < 256 {
                let node = pending.removeFirst()
                guard seen.insert(ObjectIdentifier(node)).inserted else { continue }
                result.append(node)
                if NSStringFromClass(type(of: node)).contains("NSAccessibilityTextLink") { continue }
                let children: NSArray?
                if let ax = node as? any NSAccessibilityProtocol { children = ax.accessibilityChildren() as NSArray? }
                else { children = (node as AnyObject).accessibilityChildren?() as NSArray? }
                if let children { for child in children { if let child = child as? NSObject { pending.append(child) } } }
                if let view = node as? NSView { pending.append(contentsOf: view.subviews) }
            }
            guard pending.isEmpty else { throw Invalid.nativeCheckboxUnavailable }
            return result
        }
        func identifier(_ node: NSObject) -> String {
            let selector = NSSelectorFromString("accessibilityIdentifier")
            guard node.responds(to: selector) else { return "" }
            return node.perform(selector)?.takeUnretainedValue() as? String ?? ""
        }
        func role(_ node: NSObject) -> NSAccessibility.Role? {
            if let ax = node as? any NSAccessibilityProtocol { return ax.accessibilityRole() }
            return (node as AnyObject).accessibilityRole?()
        }
        func checkbox() throws -> NSObject {
            let matches = try nodes().filter { identifier($0) == expectedIdentifier && role($0) == .checkBox }
            guard matches.count == 1, let node = matches.first,
                  node.responds(to: NSSelectorFromString("accessibilityPerformPress")) else {
                throw Invalid.nativeCheckboxUnavailable
            }
            let frame: NSRect?
            if let view = node as? NSView { frame = window.convertToScreen(view.convert(view.bounds, to: nil)) }
            else if let ax = node as? any NSAccessibilityProtocol { frame = ax.accessibilityFrame() }
            else { frame = (node as AnyObject).accessibilityFrame?() }
            guard let frame, [frame.minX, frame.minY, frame.width, frame.height].allSatisfy({ $0.isFinite }),
                  frame.width > 0, frame.height > 0 else { throw Invalid.nativeCheckboxUnavailable }
            return node
        }
        func enabled() throws -> Bool {
            let node = try checkbox()
            if let ax = node as? any NSAccessibilityProtocol { return ax.isAccessibilityEnabled() }
            guard let enabled = (node as AnyObject).isAccessibilityEnabled?() else { throw Invalid.nativeCheckboxUnavailable }
            return enabled
        }
        func value() throws -> Bool {
            let node = try checkbox()
            let raw: Any?
            if let ax = node as? any NSAccessibilityProtocol { raw = ax.accessibilityValue() }
            else { raw = (node as AnyObject).accessibilityValue?() }
            if let number = raw as? NSNumber, number.doubleValue == 0 || number.doubleValue == 1 { return number.doubleValue == 1 }
            if let text = raw as? String, text == "0" || text == "1" { return text == "1" }
            throw Invalid.nativeCheckboxUnavailable
        }
        func until(_ predicate: () throws -> Bool) throws -> Bool {
            let deadline = Date().addingTimeInterval(0.5)
            repeat {
                settle()
                if try predicate() { return true }
            } while Date() < deadline
            return false
        }
        func click() throws {
            // Actual standalone SwiftUI checkbox action. The return Bool is
            // not a delivery witness; only the external callback/state is.
            let node = try checkbox()
            if let ax = node as? any NSAccessibilityProtocol { _ = ax.accessibilityPerformPress() }
            else { _ = (node as AnyObject).accessibilityPerformPress?() }
            settle()
        }
    }

    private static var wroteFailureDiagnostic = false
    private func diagnoseAdmissionFailure(_ fixture: Fixture) {
        guard !Self.wroteFailureDiagnostic,
              let path = ProcessInfo.processInfo.environment["COMMANDEM_OPERATION_WIDGET_DIAGNOSTIC_DIR"] else { return }
        Self.wroteFailureDiagnostic = true
        do {
            let root = URL(fileURLWithPath: path, isDirectory: true)
            let values = try root.resourceValues(forKeys: [.isDirectoryKey, .isSymbolicLinkKey])
            let attributes = try FileManager.default.attributesOfItem(atPath: path)
            guard path.hasPrefix("/"), values.isDirectory == true, values.isSymbolicLink != true,
                  (attributes[.posixPermissions] as? NSNumber)?.intValue == 0o700 else { return }
            let rows = (try fixture.nodes()).map { node -> [String: Any] in
                var row: [String: Any] = ["class": NSStringFromClass(type(of: node)),
                                           "identifier": fixture.identifier(node), "role": fixture.role(node)?.rawValue ?? ""]
                if let view = node as? NSView {
                    row["native_width"] = Double(view.bounds.width)
                    row["native_height"] = Double(view.bounds.height)
                }
                let frame: NSRect?
                if let view = node as? NSView { frame = fixture.window.convertToScreen(view.convert(view.bounds, to: nil)) }
                else if let ax = node as? any NSAccessibilityProtocol { frame = ax.accessibilityFrame() }
                else { frame = (node as AnyObject).accessibilityFrame?() }
                if let frame {
                    let values = [Double(frame.minX), Double(frame.minY), Double(frame.width), Double(frame.height)]
                    if values.allSatisfy({ $0.isFinite }) { row["screen_frame"] = values }
                }
                if let ax = node as? any NSAccessibilityProtocol {
                    row["enabled"] = ax.isAccessibilityEnabled()
                    if let number = ax.accessibilityValue() as? NSNumber { row["value"] = number }
                    else if let text = ax.accessibilityValue() as? String { row["value"] = String(text.prefix(64)) }
                } else {
                    if let enabled = (node as AnyObject).isAccessibilityEnabled?() { row["enabled"] = enabled }
                    let value: Any? = (node as AnyObject).accessibilityValue?()
                    if let number = value as? NSNumber { row["value"] = number }
                    else if let text = value as? String { row["value"] = String(text.prefix(64)) }
                }
                return row
            }
            let data = try JSONSerialization.data(withJSONObject: ["expected_identifier": fixture.expectedIdentifier, "nodes": rows], options: [.sortedKeys])
            let output = root.appendingPathComponent("operation-toggle-admission-" + UUID().uuidString + ".json")
            let fd = open(output.path, O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW, mode_t(0o600))
            guard fd >= 0 else { return }
            let handle = FileHandle(fileDescriptor: fd, closeOnDealloc: false)
            do { try handle.write(contentsOf: data); try handle.close() }
            catch { try? handle.close(); return }
            print("INSTRUMENT_OPERATION_TOGGLE_DIAGNOSTIC: \(output.path)")
        } catch { return }
    }

    private func withToggle(stableID: String? = "m-0123abcd", _ check: (Fixture) throws -> Void) throws {
        _ = NSApplication.shared
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("operation-toggle-" + UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        defer { try? FileManager.default.removeItem(at: root) }
        let mode = try FileManager.default.attributesOfItem(atPath: root.path)[.posixPermissions] as? NSNumber
        XCTAssertEqual(mode?.intValue, 0o700, "Only this new owned fixture directory is used")
        let suite = "operation-toggle-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suite)
        }
        var json: [String: Any] = ["project": "ToggleFixture", "working_dir": root.path,
                                  "index": 7, "title": "Choose bounded work", "status": "now",
                                  "depends_on": [], "dependency_issues": []]
        if let stableID { json["id"] = stableID }
        let mission = try JSONDecoder().decode(CommandemRoadmapBoard.Mission.self,
                                              from: JSONSerialization.data(withJSONObject: json))
        let owner = Owner()
        let host = NSHostingView(rootView: AnyView(
            MountedToggle(owner: owner, mission: mission).defaultAppStorage(defaults)
                .environment(\.accessibilityEnabled, true)))
        host.frame = NSRect(x: 0, y: 0, width: 180, height: 64)
        let window = OwnedWindow(contentRect: NSRect(x: -10000, y: -10000, width: 180, height: 64),
                                 styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.animationBehavior = .none
        window.contentView = host
        window.orderFront(nil)
        let expectedIdentifier = OperationPlanSelection.item(for: mission).map { "operation.select.\($0.ref)" }
            ?? "operation.unavailable.\(mission.id)"
        let fixture = Fixture(owner: owner, host: host, window: window, expectedIdentifier: expectedIdentifier)
        defer {
            host.rootView = AnyView(EmptyView())
            fixture.settle()
            window.makeFirstResponder(nil)
            window.orderOut(nil)
            window.contentView = nil
            window.close()
            fixture.settle()
        }
        guard try fixture.until({
            guard (try? fixture.checkbox()) != nil, (try? fixture.enabled()) != nil,
                  (try? fixture.value()) != nil else { return false }
            return true
        }) else {
            diagnoseAdmissionFailure(fixture)
            throw Invalid.nativeCheckboxUnavailable
        }
        XCTAssertTrue(owner.callbackValues.isEmpty, "Mounting must not select work")
        try check(fixture)
    }

    func testActualCheckboxWritesExternalBindingOnceWithoutChangingInspector() throws {
        try withToggle { fixture in
            XCTAssertTrue(try fixture.enabled())
            XCTAssertFalse(try fixture.value())
            try fixture.click()
            XCTAssertTrue(try fixture.until { fixture.owner.callbackValues.count == 1 })
            XCTAssertEqual(fixture.owner.callbackValues, [true])
            XCTAssertTrue(fixture.owner.binding.wrappedValue)
            XCTAssertTrue(try fixture.value())
            XCTAssertEqual(fixture.owner.inspectorIdentity, "unchanged-inspector")
        }
    }

    func testMissingStableIdentityDisablesActualCheckboxWithoutCallback() throws {
        try withToggle(stableID: nil) { fixture in
            XCTAssertFalse(try fixture.enabled())
            try fixture.click()
            XCTAssertTrue(fixture.owner.callbackValues.isEmpty)
            XCTAssertFalse(fixture.owner.binding.wrappedValue)
            XCTAssertFalse(try fixture.value())
            XCTAssertEqual(fixture.owner.inspectorIdentity, "unchanged-inspector")
        }
    }

    func testExternalClearAndRepeatedClicksObserveTheCurrentBinding() throws {
        try withToggle { fixture in
            try fixture.click()
            XCTAssertTrue(try fixture.until { fixture.owner.selected })
            XCTAssertEqual(fixture.owner.callbackValues, [true])
            fixture.owner.selected = false // the external Clear selection path
            XCTAssertTrue(try fixture.until { try !fixture.value() })
            XCTAssertEqual(fixture.owner.callbackValues, [true], "External clear is not a native click")
            try fixture.click()
            XCTAssertTrue(try fixture.until { fixture.owner.callbackValues.count == 2 })
            try fixture.click()
            XCTAssertTrue(try fixture.until { fixture.owner.callbackValues.count == 3 })
            XCTAssertEqual(fixture.owner.callbackValues, [true, true, false])
            XCTAssertFalse(fixture.owner.binding.wrappedValue)
            fixture.owner.selected = true
            XCTAssertTrue(try fixture.until { try fixture.value() })
            try fixture.click()
            XCTAssertTrue(try fixture.until { fixture.owner.callbackValues.count == 4 })
            XCTAssertEqual(fixture.owner.callbackValues, [true, true, false, false])
            XCTAssertFalse(fixture.owner.binding.wrappedValue)
            XCTAssertEqual(fixture.owner.inspectorIdentity, "unchanged-inspector")
        }
    }
}
