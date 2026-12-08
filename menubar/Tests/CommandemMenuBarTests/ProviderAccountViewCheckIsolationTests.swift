import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Real dialog controls, synchronous XCTest window lifetime, fake status only.
/// R7 is a bounded healthy isolation baseline; its stale-display hypothesis was refuted.
/// No publication guard is part of its instrument.
@MainActor
final class ProviderAccountViewCheckIsolationTests: XCTestCase {
    private let canary = "STALE_A_CANARY"
    private final class OwnedWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: frameRect.size)
        }
    }

    @MainActor private final class Pending {
        var calls: [(String?, [String])] = []
        var didReturn = false
        private var retired = false
        private var continuation: CheckedContinuation<CommandemExec.Result, Never>?
        var arrived: Bool { continuation != nil }
        func response(_ path: String?, _ arguments: [String]) async -> CommandemExec.Result {
            calls.append((path, arguments))
            guard !retired else { return .init(ok: false, output: "", stderr: "", exitCode: -1) }
            let result = await withCheckedContinuation { continuation = $0 }
            didReturn = true
            return result
        }
        func finish(_ result: CommandemExec.Result) {
            let waiting = continuation
            continuation = nil
            waiting?.resume(returning: result)
        }
        func retire() {
            retired = true
            finish(.init(ok: false, output: "", stderr: "", exitCode: -1))
        }
    }

    private func invalid(_ detail: String) -> NSError {
        NSError(domain: "ProviderAccountCheckInstrument", code: 1,
                userInfo: [NSLocalizedDescriptionKey: "INVALID_INSTRUMENT: " + detail])
    }

    private func wait(_ description: String, host: NSView, until predicate: () throws -> Bool) throws {
        let deadline = ProcessInfo.processInfo.systemUptime + 2
        repeat {
            host.layoutSubtreeIfNeeded()
            if (try? predicate()) == true { return }
            RunLoop.main.run(until: Date().addingTimeInterval(0.01))
        } while ProcessInfo.processInfo.systemUptime < deadline
        failureDiagnostic(stage: description, host: host)
        throw invalid(description + " did not arrive within two seconds")
    }

    /// Failure-only observer calibration. Unknown UI strings are reduced to
    /// lengths; only fixed fixture tokens/identifiers enter the private log.
    /// The wider traversal does not participate in admission or any action.
    private func failureDiagnostic(stage: String, host: NSView) {
        let allowedIDs: Set<String> = ["provider.account.selected", "provider.account.status",
            "provider.account.check-connection", "provider.account.profile.default"]
        func identifier(_ value: String?) -> String {
            guard let value, !value.isEmpty else { return "" }
            return allowedIDs.contains(value) ? value : "other-id(\(value.utf8.count) bytes)"
        }
        func fixtureTokens(_ value: String?) -> String {
            guard let value, !value.isEmpty else { return "" }
            let tokens = ["Selected", "work.A", "default", "Check connection", "Signed in", "STALE_A_CANARY"]
                .filter { value.contains($0) }
            return tokens.isEmpty ? "other-text(\(value.utf8.count) bytes)" : tokens.joined(separator: "|")
        }
        var pending: [NSObject] = [host], seen = Set<ObjectIdentifier>(), rows = 0
        print("PROVIDER_CHECK_AX_DIAGNOSTIC_BEGIN stage=\(stage)")
        while !pending.isEmpty, seen.count < 320, rows < 96 {
            let node = pending.removeFirst()
            guard seen.insert(ObjectIdentifier(node)).inserted else { continue }
            let ax = node as? any NSAccessibilityProtocol
            if let children = try? children(of: node) { pending += children }
            else { print("PROVIDER_CHECK_AX_DIAGNOSTIC_CHILDREN_UNREADABLE") }
            let row: [String: String] = [
                "class": String(NSStringFromClass(type(of: node)).prefix(120)),
                "protocol": ax == nil ? "false" : "true",
                "role": role(node)?.rawValue ?? "",
                "selector_id": identifier(selectorText(node, "accessibilityIdentifier")),
                "attribute_id": identifier(node.accessibilityAttributeValue(.identifier) as? String),
                "label": fixtureTokens(ax?.accessibilityLabel() ?? selectorText(node, "accessibilityLabel")),
                "title": fixtureTokens(ax?.accessibilityTitle() ?? selectorText(node, "accessibilityTitle")),
                "value": fixtureTokens(value(node)),
                "native_text": fixtureTokens((node as? NSTextView)?.string ?? (node as? NSTextField)?.stringValue),
            ]
            if let data = try? JSONSerialization.data(withJSONObject: row, options: [.sortedKeys]) {
                print("PROVIDER_CHECK_AX_DIAGNOSTIC " + String(decoding: data, as: UTF8.self))
                rows += 1
            }
        }
        print("PROVIDER_CHECK_AX_DIAGNOSTIC_END nodes=\(seen.count) rows=\(rows) truncated=\(!pending.isEmpty)")
    }

    // SwiftUI.AccessibilityNode exposes these public ObjC selectors without
    // declaring NSAccessibilityProtocol. R5 observed that exact runtime shape.
    private func selectorText(_ node: NSObject, _ name: String) -> String? {
        let selector = NSSelectorFromString(name)
        guard node.responds(to: selector) else { return nil }
        return node.perform(selector)?.takeUnretainedValue() as? String
    }

    private func value(_ node: NSObject) -> String? {
        (node as? any NSAccessibilityProtocol)?.accessibilityValue() as? String
            ?? selectorText(node, "accessibilityValue")
            ?? (node.accessibilityAttributeValue(.value) as? String)
    }

    private func role(_ node: NSObject) -> NSAccessibility.Role? {
        if let ax = node as? any NSAccessibilityProtocol { return ax.accessibilityRole() }
        let ax: AnyObject = node
        if let role: NSAccessibility.Role = ax.accessibilityRole?() { return role }
        return (node.accessibilityAttributeValue(.role) as? String).map { NSAccessibility.Role(rawValue: $0) }
    }

    private func children(of node: NSObject) throws -> [NSObject] {
        var children: [NSObject] = []
        func append(_ values: [Any]?) throws {
            guard let values else { return }
            guard values.count <= 2048 else { throw invalid("child array exceeded its bound") }
            for value in values {
                guard let child = value as? NSObject else { throw invalid("non-object accessibility child") }
                children.append(child)
            }
        }
        if let ax = node as? any NSAccessibilityProtocol {
            try append(ax.accessibilityChildren())
            try append(ax.accessibilityContents())
        } else {
            let ax: AnyObject = node
            try append(ax.accessibilityChildren?())
            try append(ax.accessibilityContents?())
        }
        // Index legacy provider arrays within the bound; a complete NSArray to
        // [NSObject] cast previously trapped in an established native fixture.
        for attribute in [NSAccessibility.Attribute.children, .contents] {
            if let raw = node.accessibilityAttributeValue(attribute) as? NSArray {
                guard raw.count <= 2048 else { throw invalid("raw child array exceeded its bound") }
                for index in 0..<raw.count {
                    guard let child = raw.object(at: index) as? NSObject else {
                        throw invalid("non-object raw accessibility child")
                    }
                    children.append(child)
                }
            }
        }
        if let view = node as? NSView { children += view.subviews }
        return children
    }

    private func nodes(_ host: NSView) throws -> [NSObject] {
        var pending: [NSObject] = [host], seen = Set<ObjectIdentifier>(), result: [NSObject] = []
        while !pending.isEmpty, seen.count < 2048 {
            let node = pending.removeFirst()
            guard seen.insert(ObjectIdentifier(node)).inserted else { continue }
            result.append(node)
            pending += try children(of: node)
        }
        guard pending.isEmpty else { throw invalid("dialog traversal exceeded its bound") }
        return result
    }

    private func identified(_ identifier: String, button: Bool = false, in host: NSView) throws -> NSObject {
        let matches = try nodes(host).filter { node in
            let actual = selectorText(node, "accessibilityIdentifier")
                ?? (node.accessibilityAttributeValue(.identifier) as? String)
            return actual == identifier && (!button || role(node) == .button)
        }
        guard matches.count == 1, let node = matches.first else {
            throw invalid("expected exactly one native " + identifier)
        }
        return node
    }

    private func enabled(_ node: NSObject) -> Bool {
        if let ax = node as? any NSAccessibilityProtocol { return ax.isAccessibilityEnabled() }
        let ax: AnyObject = node
        if let enabled: Bool = ax.isAccessibilityEnabled?() { return enabled }
        if let number = node.accessibilityAttributeValue(.enabled) as? NSNumber,
           number.doubleValue == 0 || number.doubleValue == 1 { return number.boolValue }
        return false
    }

    private func actualText(_ identifier: String, in host: NSView) throws -> String {
        let node = try identified(identifier, in: host)
        let text = [value(node), selectorText(node, "accessibilityLabel"), selectorText(node, "accessibilityTitle")]
            .compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " ")
        guard !text.isEmpty else { throw invalid("native text is empty") }
        return text
    }

    private func statusText(in host: NSView, diagnoseFailure: Bool = true) throws -> String {
        // Selectable SwiftUI Text can expose an NSTextView without forwarding
        // its identifier. Read its actual native text, not private view State.
        let all = try nodes(host)
        var values = all.compactMap { ($0 as? NSTextView)?.string }
        // R6 observed selectable status in this native renderer, without the
        // SwiftUI status identifier. Its public AX value is the displayed text.
        values += all.compactMap { node -> String? in
            guard NSStringFromClass(type(of: node)) == "SwiftUI.AppKitTextInteractionView",
                  role(node) == .staticText else { return nil }
            return value(node)
        }
        if let identified = try? actualText("provider.account.status", in: host) {
            values.append(identified)
        }
        let relevant = values.filter {
            $0.contains("Selected default.") || $0.contains("Signed in") || $0.contains(canary)
        }
        guard !relevant.isEmpty else {
            if diagnoseFailure { failureDiagnostic(stage: "actual selectable status text unavailable", host: host) }
            throw invalid("actual selectable status text unavailable")
        }
        return relevant.joined(separator: " ")
    }

    private func press(_ identifier: String, in host: NSView) throws {
        let node = try identified(identifier, button: true, in: host)
        guard enabled(node), let window = host.window else { throw invalid("control is disabled or detached") }
        let rect: NSRect
        if let view = node as? NSView {
            rect = window.convertToScreen(view.convert(view.bounds, to: nil))
        } else if let ax = node as? any NSAccessibilityProtocol { rect = ax.accessibilityFrame() }
        else {
            let ax: AnyObject = node
            guard let frame: NSRect = ax.accessibilityFrame?() else { throw invalid("control has no frame") }
            rect = frame
        }
        let root = window.convertToScreen(host.convert(host.bounds, to: nil))
        guard [rect.minX, rect.minY, rect.width, rect.height].allSatisfy({ $0.isFinite }),
              rect.width > 0, rect.height > 0, root.insetBy(dx: -1, dy: -1).contains(rect) else {
            throw invalid("control is outside the owned fixture or has invalid geometry")
        }
        if let button = node as? NSButton { button.performClick(nil) }
        else if let ax = node as? any NSAccessibilityProtocol { _ = ax.accessibilityPerformPress() }
        else {
            let ax: AnyObject = node
            guard node.responds(to: NSSelectorFromString("accessibilityPerformPress")) else {
                throw invalid("native press unavailable")
            }
            _ = ax.accessibilityPerformPress?()
        }
    }

    private func withPendingCheck(_ check: (NSHostingView<AnyView>, Pending) throws -> Void) throws {
        _ = NSApplication.shared
        let suite = "provider-account-check-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite) }
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                              attributes: [.posixPermissions: 0o700])
        defer { try? FileManager.default.removeItem(at: root) }
        let absentCLI = root.appendingPathComponent("absent-commandem").path
        guard !FileManager.default.fileExists(atPath: absentCLI) else { throw invalid("synthetic CLI unexpectedly exists") }
        let before = defaults.persistentDomain(forName: suite) ?? [:]
        let pending = Pending()
        // The controls scroll since 03f5c3c64, and this walk cannot see ids inside
        // a hosting scroll view. Isolation, not scrolling, is under test here.
        ProviderAccountView.scrollsContent = false
        defer { ProviderAccountView.scrollsContent = true }
        let view = ProviderAccountView(provider: "claude", account: "work.A", commandemPath: absentCLI,
            checkRunner: { path, arguments in await pending.response(path, arguments) })
        // Publish the real SwiftUI AX providers in this in-process fixture.
        // This rendering environment does not override any control's enabled state.
        let host = NSHostingView(rootView: AnyView(view.defaultAppStorage(defaults)
            .environment(\.accessibilityEnabled, true)))
        host.frame = NSRect(x: 0, y: 0, width: 900, height: 2200)
        let window = OwnedWindow(contentRect: NSRect(x: -10000, y: -10000, width: 900, height: 2200),
                                 styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.animationBehavior = .none
        window.contentView = host
        defer {
            pending.retire()
            host.rootView = AnyView(EmptyView())
            RunLoop.main.run(until: Date().addingTimeInterval(0.03))
            window.contentView = nil
            window.orderOut(nil)
            window.close()
        }
        try wait("actual work.A selection", host: host) {
            try actualText("provider.account.selected", in: host).contains("Selected: work.A.")
        }
        guard !window.isKeyWindow, !window.isMainWindow, pending.calls.isEmpty else {
            throw invalid("initial dialog was not isolated and inert")
        }
        try press("provider.account.check-connection", in: host)
        try wait("held actual check", host: host) { pending.arrived }
        guard pending.calls.count == 1, pending.calls[0].0 == absentCLI,
              pending.calls[0].1 == ["model", "--agent", "claude", "--check-account", "--account", "work.A"] else {
            throw invalid("actual A check did not reach the injected runner with exact argv")
        }
        print("PROVIDER_CHECK_ADMITTED provider=claude profile=work.A runner_calls=1 owned_hidden_window=true")
        try check(host, pending)
        XCTAssertEqual(pending.calls.count, 1)
        XCTAssertEqual((defaults.persistentDomain(forName: suite) ?? [:]) as NSDictionary, before as NSDictionary)
        XCTAssertFalse(FileManager.default.fileExists(atPath: absentCLI))
    }

    private func release(_ pending: Pending, host: NSView) throws {
        pending.finish(.init(ok: true, output: "{\"logged_in\":true,\"method\":\"\(canary)\"}", stderr: "", exitCode: 0))
        try wait("actual check completion", host: host) {
            guard pending.didReturn else { return false }
            return enabled(try identified("provider.account.check-connection", button: true, in: host))
        }
        host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.03))
    }

    func testLateACheckMustNotPublishIntoSelectedDefaultProfile() throws {
        try withPendingCheck { host, pending in
            try press("provider.account.profile.default", in: host)
            try wait("actual default Profile selection", host: host) {
                try actualText("provider.account.selected", in: host).contains("Selected: default.")
                    && statusText(in: host, diagnoseFailure: false).contains("Selected default.")
            }
            try release(pending, host: host)
            XCTAssertTrue(try actualText("provider.account.selected", in: host).contains("Selected: default."))
            XCTAssertFalse(try statusText(in: host).contains(canary),
                           "STALE_PROFILE_CHECK_PUBLISHED_ON_B: A result must not certify selected default Profile")
        }
    }

    func testCurrentACheckPublishesItsOwnResult() throws {
        try withPendingCheck { host, pending in
            try release(pending, host: host)
            XCTAssertTrue(try actualText("provider.account.selected", in: host).contains("Selected: work.A."))
            XCTAssertTrue(try statusText(in: host).contains(canary),
                          "Healthy opposite must observe the delivered current-A result")
        }
    }
}
