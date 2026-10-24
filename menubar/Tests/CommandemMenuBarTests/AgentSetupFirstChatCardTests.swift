import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Actual standalone card controls; no chat pane, provider or startup tasks.
@MainActor
final class AgentSetupFirstChatCardTests: XCTestCase {
    // R5 observed SwiftUI.AccessibilityNode public selectors without formal
    // NSAccessibilityProtocol conformance. Keep the same bounded native census.
    private func selectorText(_ node: NSObject, _ name: String) -> String? {
        let selector = NSSelectorFromString(name)
        guard node.responds(to: selector) else { return nil }
        return node.perform(selector)?.takeUnretainedValue() as? String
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
            guard values.count <= 512 else { throw invalid("child array exceeded its bound") }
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
        // Do not cast whole provider arrays to [NSObject]: an existing native
        // fixture trapped there. Index raw NSArray values within the same cap.
        for attribute in [NSAccessibility.Attribute.children, .contents] {
            if let raw = node.accessibilityAttributeValue(attribute) as? NSArray {
                guard raw.count <= 512 else { throw invalid("raw child array exceeded its bound") }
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

    private func nodes(_ root: NSView) throws -> [NSObject] {
        var pending: [NSObject] = [root], seen = Set<ObjectIdentifier>(), result: [NSObject] = []
        while !pending.isEmpty, seen.count < 512 {
            let node = pending.removeFirst()
            guard seen.insert(ObjectIdentifier(node)).inserted else { continue }
            result.append(node)
            pending += try children(of: node)
        }
        guard pending.isEmpty else { throw invalid("bounded accessibility traversal exceeded") }
        return result
    }

    private func invalid(_ detail: String) -> NSError {
        NSError(domain: "AgentSetupCardInstrument", code: 1,
            userInfo: [NSLocalizedDescriptionKey: "INVALID_INSTRUMENT: " + detail])
    }

    private func nativeIdentifier(_ node: NSObject) -> String? {
        selectorText(node, "accessibilityIdentifier")
            ?? (node.accessibilityAttributeValue(.identifier) as? String)
    }

    // Failure-only, owned-card metadata. Never log native text or arbitrary IDs.
    private func emitPublicationFailure(_ all: [NSObject], identifier: String,
                                        expectedRole: NSAccessibility.Role, attempts: Int, host: NSView) {
        let fixedIDs: Set<String> = ["agent.setup.first-chat", "agent.setup.first-chat.title",
            "agent.setup.first-chat.description", "agent.setup.first-chat.open", "agent.setup.first-chat.later"]
        let sameID = all.filter { nativeIdentifier($0) == identifier }
        let targeted = all.filter { nativeIdentifier($0).map(fixedIDs.contains) ?? false }
        let samples = targeted + Array(all.filter { !(nativeIdentifier($0).map(fixedIDs.contains) ?? false) }.prefix(16))
        let rows: [[String: Any]] = samples.prefix(48).map { node in
            let actualID = nativeIdentifier(node)
            let rect = (try? screenFrame(node, in: host))
            return [
                "class": String(NSStringFromClass(type(of: node)).prefix(120)),
                "identifier": actualID.flatMap { fixedIDs.contains($0) ? $0 : nil } ?? "<other-or-none>",
                "role": role(node).map { String($0.rawValue.prefix(64)) } ?? "<none>",
                "formal_protocol": (node as? any NSAccessibilityProtocol) != nil,
                "enabled": enabled(node),
                "text_lengths": ["accessibilityValue", "accessibilityLabel", "accessibilityTitle"].map {
                    selectorText(node, $0)?.count ?? -1
                },
                "raw_text_lengths": [NSAccessibility.Attribute.value, .description, .title].map {
                    (node.accessibilityAttributeValue($0) as? String)?.count ?? -1
                },
                "screen_frame": rect.map { [$0.minX, $0.minY, $0.width, $0.height] as Any } ?? NSNull()
            ]
        }
        let record: [String: Any] = [
            "requested_identifier": fixedIDs.contains(identifier) ? identifier : "<other>",
            "requested_role": expectedRole.rawValue,
            "attempts": attempts, "visited": all.count,
            "same_identifier_count": sameID.count,
            "same_identifier_and_role_count": sameID.filter { role($0) == expectedRole }.count,
            "same_identifier_roles": sameID.map { role($0)?.rawValue ?? "<none>" },
            "rows": rows, "rows_omitted": max(0, all.count - rows.count)
        ]
        if let data = try? JSONSerialization.data(withJSONObject: record, options: [.sortedKeys]) {
            print("CARD_AX_PUBLICATION_FAILURE " + String(decoding: data, as: UTF8.self))
        }
    }

    private func identified(_ identifier: String, role: NSAccessibility.Role,
                            in host: NSView) throws -> NSObject {
        let clock = ContinuousClock()
        let deadline = clock.now.advanced(by: .seconds(2))
        var attempts = 0
        while true {
            host.layoutSubtreeIfNeeded()
            let all = try nodes(host)
            attempts += 1
            let sameID = all.filter { nativeIdentifier($0) == identifier }
            let matches = sameID.filter { self.role($0) == role }
            if matches.count == 1, let node = matches.first { return node }
            guard clock.now < deadline else {
                emitPublicationFailure(all, identifier: identifier, expectedRole: role, attempts: attempts, host: host)
                throw invalid("card AX publication deadline: " + identifier
                    + " identifierCount=\(sameID.count) matchingRoleCount=\(matches.count)")
            }
            RunLoop.main.run(until: Date().addingTimeInterval(0.01))
        }
    }

    private func enabled(_ node: NSObject) -> Bool {
        if let ax = node as? any NSAccessibilityProtocol { return ax.isAccessibilityEnabled() }
        let ax: AnyObject = node
        if let enabled: Bool = ax.isAccessibilityEnabled?() { return enabled }
        if let number = node.accessibilityAttributeValue(.enabled) as? NSNumber,
           number.doubleValue == 0 || number.doubleValue == 1 { return number.boolValue }
        return false
    }

    private func press(_ identifier: String, in host: NSView) throws {
        let node = try identified(identifier, role: .button, in: host)
        guard enabled(node), host.window != nil else { throw invalid("card button is disabled or detached") }
        let frame = try screenFrame(node, in: host)
        let hostFrame = try screenFrame(host, in: host)
        guard hostFrame.insetBy(dx: -1, dy: -1).contains(frame) else {
            throw invalid("card button is outside its owned fixture")
        }
        if let button = node as? NSButton { button.performClick(nil) }
        else if let ax = node as? any NSAccessibilityProtocol { _ = ax.accessibilityPerformPress() }
        else {
            let ax: AnyObject = node
            guard node.responds(to: NSSelectorFromString("accessibilityPerformPress")) else {
                throw invalid("card button has no press action")
            }
            _ = ax.accessibilityPerformPress?()
        }
        host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.01))
    }

    private func screenFrame(_ node: NSObject, in host: NSView) throws -> NSRect {
        let rect: NSRect
        if let view = node as? NSView, let window = host.window {
            rect = window.convertToScreen(view.convert(view.bounds, to: nil))
        } else if let ax = node as? any NSAccessibilityProtocol { rect = ax.accessibilityFrame() }
        else {
            let ax: AnyObject = node
            guard let frame: NSRect = ax.accessibilityFrame?() else {
                throw invalid("control has no native frame")
            }
            rect = frame
        }
        guard [rect.minX, rect.minY, rect.width, rect.height].allSatisfy({ $0.isFinite }),
              rect.width > 0, rect.height > 0 else { throw invalid("control frame is empty or nonfinite") }
        return rect
    }

    private func actualText(_ node: NSObject) throws -> String {
        let ax = node as? any NSAccessibilityProtocol
        let value = ax?.accessibilityValue() as? String
            ?? selectorText(node, "accessibilityValue")
            ?? (node.accessibilityAttributeValue(.value) as? String)
        let label = ax?.accessibilityLabel() ?? selectorText(node, "accessibilityLabel")
            ?? (node.accessibilityAttributeValue(.description) as? String)
        let title = ax?.accessibilityTitle() ?? selectorText(node, "accessibilityTitle")
            ?? (node.accessibilityAttributeValue(.title) as? String)
        guard let text = [value, label, title].compactMap({ $0 }).first(where: { !$0.isEmpty }) else {
            throw invalid("native text value unavailable")
        }
        return text
    }

    private func withCard(width: CGFloat, onSetup: @escaping () -> Void = {},
                          onLater: @escaping () -> Void = {},
                          check: (NSHostingView<AnyView>) throws -> Void) throws {
        _ = NSApplication.shared
        let host = NSHostingView(rootView: AnyView(AgentSetupFirstChatCard(provider: "codex",
            onSetup: onSetup, onLater: onLater).environment(\.accessibilityEnabled, true)))
        // Publish no intrinsic/minimum size into the owned test window. The
        // prior fixture expanded to 1327pt and never qualified the offered 180pt.
        host.sizingOptions = []
        let offered = NSSize(width: width, height: 180)
        host.frame = NSRect(x: 0, y: 0, width: width, height: 180)
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: width, height: 180),
            styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentMinSize = offered
        window.contentMaxSize = offered
        window.contentView = host
        window.setContentSize(offered)
        defer {
            window.contentView = nil
            window.orderOut(nil)
            window.close()
        }
        host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.01))
        host.layoutSubtreeIfNeeded()
        guard host.frame.size == offered, host.bounds.size == offered,
              window.contentLayoutRect.size == offered else {
            print("CARD_HOST_ADMISSION_FAILURE offered=\(offered) frame=\(host.frame.size) "
                + "bounds=\(host.bounds.size) windowContent=\(window.contentLayoutRect.size)")
            throw invalid("actual host dimensions differ from offered width/height")
        }
        try check(host)
    }

    func testMountIsInertAndEachActualButtonDeliversItsOwnCallbackOnce() throws {
        var opens = 0, laters = 0
        try withCard(width: 900, onSetup: { opens += 1 }, onLater: { laters += 1 }) { host in
            XCTAssertEqual(opens, 0)
            XCTAssertEqual(laters, 0)
            try press("agent.setup.first-chat.open", in: host)
            XCTAssertEqual(opens, 1)
            XCTAssertEqual(laters, 0)
            try press("agent.setup.first-chat.later", in: host)
            XCTAssertEqual(opens, 1)
            XCTAssertEqual(laters, 1)
        }
    }

    func testNarrowCardKeepsFullNativeLabelsAboveReachableActions() throws {
        for width: CGFloat in [360, 900] {
            try withCard(width: width) { host in
                let title = try identified("agent.setup.first-chat.title", role: .staticText, in: host)
                let description = try identified("agent.setup.first-chat.description", role: .staticText, in: host)
                let open = try identified("agent.setup.first-chat.open", role: .button, in: host)
                let later = try identified("agent.setup.first-chat.later", role: .button, in: host)
                let titleFrame = try screenFrame(title, in: host)
                let descriptionFrame = try screenFrame(description, in: host)
                let openFrame = try screenFrame(open, in: host)
                let laterFrame = try screenFrame(later, in: host)
                let hostFrame = try screenFrame(host, in: host)
                func contained(_ frames: [NSRect]) -> Bool {
                    frames.allSatisfy { hostFrame.insetBy(dx: -1, dy: -1).contains($0) }
                }
                XCTAssertTrue(contained([titleFrame, descriptionFrame, openFrame, laterFrame]),
                              "All actual label and action bounds must fit the offered card host")
                XCTAssertFalse(openFrame.intersects(laterFrame))
                XCTAssertFalse(contained([openFrame.offsetBy(dx: hostFrame.width, dy: 0)]),
                               "The same geometry predicate must reject a clipped control")
                // The Text uses .callout and medium weight on its title. Read
                // actual native text and bound its full wrapped layout against
                // its measured frame, rather than checking only its AX string.
                let bodyFont = NSFont.preferredFont(forTextStyle: .callout)
                for (node, frame, font) in [(title, titleFrame, NSFont.systemFont(ofSize: bodyFont.pointSize, weight: .medium)),
                                            (description, descriptionFrame, bodyFont)] {
                    let text = try actualText(node)
                    let required = (text as NSString).boundingRect(
                        with: NSSize(width: frame.width, height: .greatestFiniteMagnitude),
                        options: [.usesLineFragmentOrigin, .usesFontLeading], attributes: [.font: font])
                    XCTAssertGreaterThanOrEqual(frame.height + 2, ceil(required.height),
                                               "The full native label must have enough height to remain readable")
                }
                if width == 360 {
                    XCTAssertLessThanOrEqual(max(openFrame.maxY, laterFrame.maxY), descriptionFrame.minY + 1,
                                             "Narrow actions belong below the text, preserving its usable width")
                } else {
                    XCTAssertGreaterThanOrEqual(openFrame.minX, descriptionFrame.maxX - 1,
                                                "Wide cards can keep actions beside the complete text")
                }
            }
        }
    }
}
