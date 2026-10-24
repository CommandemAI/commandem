import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

// Candidate-only hosted controls of the actual small status leaf. These use
// supplied writers and a clock, not preferences, a model or a command-line tool.
// Synchronous NSWindow lifetime avoids the target's async-XCTest deinit issue.
@MainActor
final class SettingsAutosaveStatusTests: XCTestCase {
    private enum FixtureError: Error { case invalid(String) }
    private enum ScriptedFailure: LocalizedError {
        case refused
        var errorDescription: String? { "Scripted store refusal" }
    }

    @MainActor
    private final class Clock: SettingsAutosaveScheduling {
        func schedule(after delay: TimeInterval, _ action: @escaping @MainActor () -> Void) -> SettingsAutosaveCancellation {
            // Text remains staged until this test explicitly flushes. Cadence
            // belongs to the separately supplied integer-clock controller tests.
            SettingsAutosaveCancellation { }
        }
    }

    @MainActor
    private final class Gate {
        private var continuation: CheckedContinuation<Void, Never>?
        private var released = false
        private(set) var entered = false
        func wait() async {
            guard !released else { return }
            await withCheckedContinuation { continuation in
                self.continuation = continuation
                entered = true
            }
        }
        func release() {
            released = true
            let owned = continuation
            continuation = nil
            owned?.resume()
        }
    }

    @MainActor
    private final class Mounted {
        let host: NSHostingView<AnyView>
        let window: NSWindow
        init<Value>(_ controller: SettingsAutosaveController<Value>) where Value: Equatable {
            _ = NSApplication.shared
            host = NSHostingView(rootView: AnyView(
                SettingsAutosaveStatus(controller: controller)
                    .padding(16)
                    .frame(width: 420, height: 160, alignment: .topLeading)
                    .environment(\.accessibilityEnabled, true)))
            host.frame = NSRect(x: 0, y: 0, width: 420, height: 160)
            window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 420, height: 160),
                              styleMask: [.titled], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.animationBehavior = .none
            window.contentView = host
            window.setIsVisible(true)
            host.layoutSubtreeIfNeeded()
        }
        func close() {
            window.makeFirstResponder(nil)
            window.contentView = nil
            window.orderOut(nil)
            window.close()
        }
        func wait(_ predicate: () throws -> Bool) rethrows -> Bool {
            let deadline = ProcessInfo.processInfo.systemUptime + 3
            repeat {
                host.layoutSubtreeIfNeeded()
                if try predicate() { return true }
                RunLoop.main.run(until: Date().addingTimeInterval(0.005))
            } while ProcessInfo.processInfo.systemUptime < deadline
            return try predicate()
        }
    }

    private func nodes(in root: NSView) throws -> [NSObject] {
        var pending: [NSObject] = [root]
        var seen = Set<ObjectIdentifier>()
        var result: [NSObject] = []
        while !pending.isEmpty && result.count < 4096 {
            let object = pending.removeFirst()
            guard seen.insert(ObjectIdentifier(object)).inserted else { continue }
            result.append(object)
            if let view = object as? NSView { pending.append(contentsOf: view.subviews) }
            // Never bridge AX children into a typed Swift array. Linked text
            // nodes have concretely trapped that conversion in this target.
            if NSStringFromClass(type(of: object)).contains("NSAccessibilityTextLink") { continue }
            let raw: Any? = (object as AnyObject).accessibilityChildren?()
            if let children = raw as? NSArray {
                for child in children {
                    if let value = child as? NSObject { pending.append(value) }
                }
            }
        }
        guard pending.isEmpty else { throw FixtureError.invalid("INVALID_FIXTURE: bounded status AX traversal exceeded") }
        return result
    }

    private func text(in root: NSView) throws -> Set<String> {
        var result = Set<String>()
        for object in try nodes(in: root) {
            if let field = object as? NSTextField { result.insert(field.stringValue) }
            if let field = object as? NSTextView { result.insert(field.string) }
            if let button = object as? NSButton { result.insert(button.title) }
            if let accessible = object as? any NSAccessibilityProtocol {
                for value in [accessible.accessibilityLabel(), accessible.accessibilityTitle(),
                              accessible.accessibilityValue() as? String].compactMap({ $0 }) {
                    result.insert(value)
                }
            } else {
                let dynamic: AnyObject = object
                for value in [dynamic.accessibilityLabel?(), dynamic.accessibilityTitle?()].compactMap({ $0 }) {
                    result.insert(value)
                }
                let selector = NSSelectorFromString("accessibilityValue")
                if object.responds(to: selector),
                   let value = object.perform(selector)?.takeUnretainedValue() as? String {
                    result.insert(value)
                }
            }
        }
        return result
    }

    private func pressRetryOnce(in fixture: Mounted) throws {
        let buttons = try nodes(in: fixture.host).filter { object in
            if let button = object as? NSButton { return button.title == "Retry" }
            if let accessible = object as? any NSAccessibilityProtocol {
                return accessible.accessibilityRole() == .button && accessible.accessibilityLabel() == "Retry"
            }
            let dynamic: AnyObject = object
            return dynamic.accessibilityRole?() == .button && dynamic.accessibilityLabel?() == "Retry"
        }
        // SwiftUI may expose the native button and a corresponding AX wrapper;
        // prefer the actual NSButton, otherwise one named AX action. Dispatch
        // exactly once, and prove delivery by writer/state/rendered-text change.
        guard let target = buttons.first(where: { $0 is NSButton }) ?? buttons.first else {
            throw FixtureError.invalid("INVALID_FIXTURE: actual Retry button not published")
        }
        if let button = target as? NSButton {
            guard button.isEnabled else { throw FixtureError.invalid("INVALID_FIXTURE: Retry disabled") }
            button.performClick(nil)
        } else if let accessible = target as? any NSAccessibilityProtocol {
            let advisory = accessible.accessibilityPerformPress()
            print("S1_STATUS_ADMISSION retry_dispatches=1 ax_return=\(advisory) advisory_only=true")
        } else {
            guard target.responds(to: NSSelectorFromString("accessibilityPerformPress")) else {
                throw FixtureError.invalid("INVALID_FIXTURE: Retry action unavailable")
            }
            let advisory = (target as AnyObject).accessibilityPerformPress?()
            print("S1_STATUS_ADMISSION retry_dispatches=1 ax_return=\(String(describing: advisory)) advisory_only=true")
        }
    }

    func testActualStatusRendersEditingSavingAndAcceptedSaved() throws {
        let gate = Gate()
        var attempts = 0
        var accepted: [String] = []
        let controller = SettingsAutosaveController(initialValue: "Initial", scheduler: Clock(), writer: { value in
            attempts += 1
            await gate.wait()
            accepted.append(value)
        })
        let fixture = Mounted(controller)
        defer { gate.release(); fixture.close() }
        XCTAssertFalse(try text(in: fixture.host).contains("Saved"), "untouched hydration should remain quiet")
        controller.edit("Latest draft", kind: .text)
        XCTAssertTrue(try fixture.wait { try self.text(in: fixture.host).contains("Not saved yet") })
        XCTAssertEqual(controller.phase, .editing)
        XCTAssertEqual(attempts, 0)
        controller.flush()
        XCTAssertTrue(try fixture.wait {
            let values = try self.text(in: fixture.host)
            return gate.entered && controller.phase == .saving && values.contains("Saving…")
        })
        XCTAssertEqual(attempts, 1)
        XCTAssertTrue(accepted.isEmpty)
        gate.release()
        XCTAssertTrue(try fixture.wait {
            let values = try self.text(in: fixture.host)
            return controller.phase == .saved && values.contains("Saved")
        })
        XCTAssertEqual(attempts, 1)
        XCTAssertEqual(accepted, ["Latest draft"])
        XCTAssertEqual(controller.draft, "Latest draft")
        XCTAssertEqual(controller.persisted, "Latest draft")
        XCTAssertNil(controller.errorMessage)
    }

    func testActualFailedStatusRetainsDraftAndOneRetryAcceptsIt() throws {
        var attempts = 0
        var accepted: [String] = []
        let controller = SettingsAutosaveController(initialValue: "Initial", scheduler: Clock(), writer: { value in
            attempts += 1
            if attempts == 1 { throw ScriptedFailure.refused }
            accepted.append(value)
        })
        let fixture = Mounted(controller)
        defer { fixture.close() }
        controller.edit("Retained draft", kind: .text)
        controller.flush()
        XCTAssertTrue(try fixture.wait {
            let values = try self.text(in: fixture.host)
            return controller.phase == .failed && values.contains("Not saved. Scripted store refusal") && values.contains("Retry")
        })
        XCTAssertEqual(attempts, 1)
        XCTAssertTrue(accepted.isEmpty)
        XCTAssertEqual(controller.draft, "Retained draft")
        XCTAssertEqual(controller.persisted, "Initial")
        XCTAssertNotNil(controller.errorMessage)
        try pressRetryOnce(in: fixture)
        XCTAssertTrue(try fixture.wait {
            let values = try self.text(in: fixture.host)
            return attempts == 2 && controller.phase == .saved && values.contains("Saved")
        })
        XCTAssertEqual(attempts, 2, "one delivered Retry must make exactly one new attempt")
        XCTAssertEqual(accepted, ["Retained draft"])
        XCTAssertEqual(controller.draft, "Retained draft")
        XCTAssertEqual(controller.persisted, "Retained draft")
        XCTAssertNil(controller.errorMessage)
        XCTAssertFalse(try text(in: fixture.host).contains("Not saved. Scripted store refusal"))
    }
}
