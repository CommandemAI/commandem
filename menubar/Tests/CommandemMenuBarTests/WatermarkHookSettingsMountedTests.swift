import AppKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Owned stock SwiftUI/AppKit fixture; no Snapshot route, theme/prefs
/// override, real CLI, owner App, open panel, clipboard or global input.
@MainActor
final class WatermarkHookSettingsMountedTests: XCTestCase {
    private struct Invalid: Error { let message: String }
    private var postureStopped = false
    private weak var mountedRoot: NSWindow?
    private actor Probe {
        struct Call: Codable, Equatable, Sendable { let path: String; let args: [String] }
        var calls: [Call] = []
        var replies: [WatermarkHookSettingsModel.Reply]
        var held: (CheckedContinuation<WatermarkHookSettingsModel.Reply, Never>, WatermarkHookSettingsModel.Reply)?
        var released = false
        init(_ replies: [WatermarkHookSettingsModel.Reply]) { self.replies = replies }
        func capture(_ path: String, _ args: [String], _ timeout: TimeInterval) async -> WatermarkHookSettingsModel.Reply {
            calls.append(.init(path: path, args: args))
            let reply = replies.isEmpty ? WatermarkHookSettingsModel.Reply(ok: false, output: "") : replies.removeFirst()
            if !released, args == ["plugins", "hook", "mode", "fixture-watermarks", "clean", "--app-confirmed", "--json"] {
                return await withCheckedContinuation { held = ($0, reply) }
            }
            return reply
        }
        func journal() -> [Call] { calls }
        func release() {
            released = true // Also admits a late queued capture during cleanup.
            if let pending = held { held = nil; pending.0.resume(returning: pending.1) }
        }
    }
    private func wire(mode: String = "off", state: String = "off", bound: Bool = false) throws -> WatermarkHookSettingsModel.Reply {
        var obj: [String: Any] = ["schema_version": 1, "project_root": "/fixture/workspace-é",
            "mode": mode, "state": state, "reason": NSNull(), "bundle_path": NSNull(),
            "bundle_sha256": NSNull(), "python_path": NSNull(), "supported_agents": ["claude"],
            "coverage_note": "Interactive Claude Write/Edit only; no private or unattended runs"]
        if bound {
            obj["bundle_path"] = "/fixture/reviewed checkout"
            obj["bundle_sha256"] = String(repeating: "a", count: 64)
            obj["python_path"] = "/fixture/python3"
        }
        return .init(ok: true, output: String(decoding: try JSONSerialization.data(withJSONObject: obj), as: UTF8.self))
    }
    private func makeModel(_ probe: Probe) -> WatermarkHookSettingsModel {
        WatermarkHookSettingsModel(project: "fixture-watermarks", commandemPath: "/fixture/commandem",
            capture: { path, args, timeout in await probe.capture(path, args, timeout) })
    }
    private func refuseLiveModes() throws {
        let env = ProcessInfo.processInfo.environment
        for key in ["COMMANDEM_SNAPSHOT", "POLARIS_SNAPSHOT", "COMMANDEM_LIVE_SNAPSHOT",
                    "POLARIS_LIVE_SNAPSHOT", "COMMANDEM_SOAK", "POLARIS_SOAK"] where env[key] != nil {
            throw Invalid(message: "INSTRUMENT_INVALID: live/snapshot mode forbidden: " + key)
        }
    }
    private struct Harness: View {
        let model: WatermarkHookSettingsModel
        @State private var showing = false
        var body: some View {
            Button("Open fixture settings") { showing = true }
                .accessibilityIdentifier("fixture.watermark.open")
                .frame(width: 600, height: 140)
                .sheet(isPresented: $showing) {
                    WatermarkHookSettings(project: "fixture-watermarks", commandemPath: "/fixture/commandem",
                        onClose: { showing = false }, model: model)
                }
        }
    }
    private final class OwnedOffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -12000, y: -12000), size: frameRect.size)
        }
    }
    private func requireOwnedPosture(_ root: NSWindow) throws {
        guard !postureStopped else { throw Invalid(message: "INSTRUMENT_INVALID: historical posture STOP") }
        var accepted = false
        defer { if !accepted { postureStopped = true } }
        let screens = NSScreen.screens.map(\.frame)
        func outside(_ frame: NSRect) -> Bool {
            frame.minX.isFinite && frame.minY.isFinite && frame.width.isFinite && frame.height.isFinite &&
                frame.width > 0 && frame.height > 0 && !screens.contains { $0.intersects(frame) }
        }
        guard !screens.isEmpty, !outside(screens[0]) else {
            throw Invalid(message: "INSTRUMENT_INVALID: display/negative geometry control")
        }
        for window in try ownedWindows(root) {
            guard outside(window.frame), !window.isKeyWindow, !window.isMainWindow else {
                throw Invalid(message: "INSTRUMENT_INVALID: owned parent/sheet posture")
            }
        }
        guard !root.canBecomeKey, !root.canBecomeMain else {
            throw Invalid(message: "INSTRUMENT_INVALID: owned root must refuse key/main")
        }
        accepted = true
    }
    private func requireMountedPosture() throws {
        guard let root = mountedRoot else { throw Invalid(message: "INSTRUMENT_INVALID: no owned root") }
        try requireOwnedPosture(root)
    }
    private func mount(_ view: AnyView, width: CGFloat, height: CGFloat, dark: Bool) throws -> (NSWindow, NSHostingView<AnyView>) {
        _ = NSApplication.shared
        let root = AnyView(view.frame(width: width, height: height)
            .background(Color(nsColor: .windowBackgroundColor))
            .environment(\.colorScheme, dark ? .dark : .light)
            .environment(\.accessibilityEnabled, true))
        let host = NSHostingView(rootView: root)
        host.frame = NSRect(x: 0, y: 0, width: width, height: height)
        let window = OwnedOffscreenWindow(contentRect: NSRect(x: -12000, y: -12000, width: width, height: height),
            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
        window.initialFirstResponder = nil
        do {
            window.contentView = host
            try requireOwnedPosture(window) // Actual geometry BEFORE visibility.
            window.setIsVisible(true)
            try requireOwnedPosture(window)
            window.makeFirstResponder(nil)
            XCTAssertFalse(window.isKeyWindow)
            mountedRoot = window
            return (window, host)
        } catch { close(window); throw error }
    }
    private func close(_ window: NSWindow) {
        if mountedRoot === window { mountedRoot = nil }
        if let sheet = window.attachedSheet { window.endSheet(sheet); sheet.orderOut(nil) }
        for child in window.childWindows ?? [] { child.orderOut(nil) }
        window.orderOut(nil); window.contentView = nil; window.close()
    }
    private func ownedWindows(_ root: NSWindow) throws -> [NSWindow] {
        var pending = [root], result: [NSWindow] = [], seen = Set<ObjectIdentifier>()
        while let window = pending.popLast() {
            guard seen.insert(ObjectIdentifier(window)).inserted else { continue }
            guard seen.count <= 32 else { throw Invalid(message: "INSTRUMENT_INVALID: owned window cap") }
            result.append(window)
            pending += window.childWindows ?? []
            if let sheet = window.attachedSheet { pending.append(sheet) }
        }
        return result
    }
    // The stock calibration proved child traversal misses virtual ScrollView
    // controls that this public, owned-host query can reach. No pointer event,
    // global accessibility lookup, product mutation or navigation claim.
    private func nodes(_ root: NSView) throws -> [NSObject] {
        try requireMountedPosture()
        guard let owner = root.window, let fixture = mountedRoot,
              try ownedWindows(fixture).contains(where: { $0 === owner }) else {
            throw Invalid(message: "INSTRUMENT_INVALID: observer outside owned tree")
        }
        let bounds = root.bounds
        guard bounds.minX.isFinite, bounds.minY.isFinite,
              bounds.width.isFinite, bounds.height.isFinite,
              bounds.width > 0, bounds.height > 0,
              bounds.width <= 800, bounds.height <= 800 else {
            throw Invalid(message: "INSTRUMENT_INVALID: observer viewport")
        }
        let columns = Int(ceil(bounds.width / 12)), rows = Int(ceil(bounds.height / 10))
        guard columns * rows <= 4096 else {
            throw Invalid(message: "INSTRUMENT_INVALID: observer query cap")
        }
        let deadline = ProcessInfo.processInfo.systemUptime + 2
        var pending: [NSObject] = [root], result: [NSObject] = []
        var seen = Set<ObjectIdentifier>(), seeded = Set<ObjectIdentifier>(), edges = 0
        func timeBudget() throws {
            guard ProcessInfo.processInfo.systemUptime <= deadline else {
                throw Invalid(message: "INSTRUMENT_INVALID: observer time bound")
            }
        }
        func append(_ array: NSArray) throws {
            try timeBudget()
            guard array.count <= 16384 - edges else {
                throw Invalid(message: "INSTRUMENT_INVALID: observer edge cap")
            }
            edges += array.count
            for index in 0..<array.count {
                try timeBudget()
                if let child = array.object(at: index) as? NSObject { pending.append(child) }
            }
            guard pending.count <= 16384 else {
                throw Invalid(message: "INSTRUMENT_INVALID: observer pending cap")
            }
        }
        func walk() throws {
            while let node = pending.popLast() {
                try timeBudget()
                guard seen.insert(ObjectIdentifier(node)).inserted else { continue }
                guard seen.count <= 4096 else {
                    throw Invalid(message: "INSTRUMENT_INVALID: AX node cap")
                }
                if let view = node as? NSView, let window = view.window, window !== owner,
                   !(try ownedWindows(fixture)).contains(where: { $0 === window }) {
                    // Content-free witness only. The original refusal and all
                    // observer bounds stay unchanged; no foreign AX/text read.
                    let fixtureWindows = try? ownedWindows(fixture)
                    func identity(_ value: NSWindow) -> String { String(describing: ObjectIdentifier(value)) }
                    let nodeInFixture: Any
                    let ownerInFixture: Any
                    if let fixtureWindows {
                        nodeInFixture = fixtureWindows.contains { $0 === window }
                        ownerInFixture = fixtureWindows.contains { $0 === owner }
                    } else {
                        nodeInFixture = NSNull(); ownerInFixture = NSNull()
                    }
                    let witness: [String: Any] = [
                        "phase": "nodes.walk.window-ownership-guard",
                        "node_class": NSStringFromClass(type(of: view)),
                        "walked_owner_id": identity(owner),
                        "node_window_id": identity(window),
                        "fixture_root_id": identity(fixture),
                        "fixture_inventory_status": fixtureWindows == nil ? "unavailable" : "bounded",
                        "fixture_owned_window_ids": fixtureWindows?.map(identity) ?? [],
                        "node_window_in_fixture": nodeInFixture,
                        "walked_owner_in_fixture": ownerInFixture,
                    ]
                    if let data = try? JSONSerialization.data(withJSONObject: witness, options: [.sortedKeys]) {
                        var line = Data("WATERMARK_OBSERVER_OWNERSHIP ".utf8)
                        line.append(data); line.append(0x0a)
                        FileHandle.standardError.write(line)
                    } else {
                        FileHandle.standardError.write(Data("WATERMARK_OBSERVER_OWNERSHIP_INVALID: serialization failed\n".utf8))
                    }
                    throw Invalid(message: "INSTRUMENT_INVALID: foreign observer view")
                }
                result.append(node)
                for name in ["accessibilityChildren", "accessibilityContents"] {
                    try timeBudget()
                    let selector = NSSelectorFromString(name)
                    if node.responds(to: selector), let array = node.perform(selector)?.takeUnretainedValue() as? NSArray {
                        try append(array)
                    }
                }
                for key in [NSAccessibility.Attribute.children, .contents] {
                    try timeBudget()
                    if let array = node.accessibilityAttributeValue(key) as? NSArray { try append(array) }
                }
                if let view = node as? NSView { try append(view.subviews as NSArray) }
            }
        }
        try walk() // Preserve the original route; add only measured query seeds.
        for row in 0..<rows {
            try requireMountedPosture(); try timeBudget()
            for column in 0..<columns {
                try timeBudget()
                let local = NSPoint(x: min(bounds.maxX - 0.5, bounds.minX + 6 + CGFloat(column) * 12),
                                    y: min(bounds.maxY - 0.5, bounds.minY + 5 + CGFloat(row) * 10))
                let point = NSAccessibility.screenPoint(fromView: root, point: local)
                guard NSAccessibility.screenRect(fromView: root, rect: bounds).contains(point) else {
                    throw Invalid(message: "INSTRUMENT_INVALID: query escaped owned host")
                }
                if let hit = root.accessibilityHitTest(point) as? NSObject,
                   !seen.contains(ObjectIdentifier(hit)), seeded.insert(ObjectIdentifier(hit)).inserted {
                    pending.append(hit)
                    guard pending.count <= 4096 else {
                        throw Invalid(message: "INSTRUMENT_INVALID: query seed cap")
                    }
                }
            }
        }
        try walk(); try requireMountedPosture(); try timeBudget()
        return result
    }
    private func text(_ node: NSObject, _ selectorName: String) -> String? {
        let selector = NSSelectorFromString(selectorName)
        guard node.responds(to: selector) else { return nil }
        let raw = node.perform(selector)?.takeUnretainedValue()
        if let attributed = raw as? NSAttributedString { return attributed.string }
        return raw as? String
    }
    private func allNodes(_ root: NSWindow) throws -> [NSObject] {
        try requireOwnedPosture(root)
        var result: [NSObject] = [], seen = Set<ObjectIdentifier>()
        for window in try ownedWindows(root).filter(\.isVisible) {
            if let view = window.contentView {
                for node in try nodes(view) where seen.insert(ObjectIdentifier(node)).inserted { result.append(node) }
            }
        }
        return result
    }
    private func find(_ root: NSWindow, identifier: String? = nil, title: String? = nil) throws -> NSObject? {
        let observed = try allNodes(root)
        // The frozen field diagnostic found no propagated SwiftUI IDs on the
        // real native fields. Resolve only these two known fixture controls.
        let fieldPlaceholders = [
            "watermark.bundle": "Reviewed checkout directory (absolute path)",
            "watermark.python": "Local Python executable (absolute path)"]
        if let identifier, let placeholder = fieldPlaceholders[identifier] {
            let owners = Set(try ownedWindows(root).filter(\.isVisible).map { ObjectIdentifier($0) })
            let fields = observed.compactMap { $0 as? NSTextField }.filter { field in
                guard let window = field.window else { return false }
                return owners.contains(ObjectIdentifier(window)) && field.isEnabled && field.isEditable &&
                    !field.isHiddenOrHasHiddenAncestor && field.placeholderString == placeholder
            }
            return fields.count == 1 ? fields[0] : nil
        }
        let matches = observed.filter { node in
            if let identifier { return text(node, "accessibilityIdentifier") == identifier }
            return ["accessibilityLabel", "accessibilityTitle", "accessibilityValue"].contains { text(node, $0) == title }
        }
        // The confirmation diagnostic observed the real native button and its
        // cell both claiming press support. Prefer one actual owned control;
        // duplicate controls remain ambiguous rather than selecting a cell.
        let nativeButtons = matches.compactMap { $0 as? NSButton }
        if !nativeButtons.isEmpty { return nativeButtons.count == 1 ? nativeButtons[0] : nil }
        // Virtual SwiftUI actions retain the original unique-target rule.
        let actionable = matches.filter { $0.responds(to: NSSelectorFromString("accessibilityPerformPress")) }
        if actionable.count == 1 { return actionable[0] }
        if matches.count == 1 { return matches[0] }
        return nil
    }
    private func enabled(_ node: NSObject) -> Bool {
        if let control = node as? NSControl { return control.isEnabled }
        if let ax = node as? any NSAccessibilityProtocol { return ax.isAccessibilityEnabled() }
        return (node as AnyObject).isAccessibilityEnabled?() ?? false
    }
    private func press(_ node: NSObject) throws {
        try requireMountedPosture()
        guard enabled(node) else { throw Invalid(message: "INSTRUMENT_INVALID: disabled press") }
        if let button = node as? NSButton { button.performClick(nil) }
        else if let ax = node as? any NSAccessibilityProtocol { _ = ax.accessibilityPerformPress() }
        else {
            guard node.responds(to: NSSelectorFromString("accessibilityPerformPress")) else {
                throw Invalid(message: "INSTRUMENT_INVALID: no native press")
            }
            _ = (node as AnyObject).accessibilityPerformPress?()
        }
    }
    private func setField(_ node: NSObject, to value: String) throws {
        try requireMountedPosture()
        guard let field = node as? NSTextField, field.isEnabled, field.isEditable,
              !field.isHiddenOrHasHiddenAncestor, let window = field.window,
              let fixture = mountedRoot,
              try ownedWindows(fixture).contains(where: { $0 === window }) else {
            throw Invalid(message: "INSTRUMENT_INVALID: editable field outside owned fixture")
        }
        // Window-local field editing only: no activation, key-window request,
        // global event, direct binding write or synthetic field replacement.
        var acquired = false
        defer { if acquired { _ = window.makeFirstResponder(nil) } }
        guard window.makeFirstResponder(field) else {
            throw Invalid(message: "INSTRUMENT_INVALID: owned field refused first responder")
        }
        acquired = true
        guard field.window === window, let editor = field.currentEditor() as? NSTextView,
              editor.isFieldEditor, editor.window === window, window.firstResponder === editor else {
            throw Invalid(message: "INSTRUMENT_INVALID: owned native field editor unavailable")
        }
        try requireMountedPosture()
        editor.insertText(value, replacementRange: NSRange(location: 0, length: editor.string.utf16.count))
        guard editor.string == value else {
            throw Invalid(message: "INSTRUMENT_INVALID: native field editor did not receive replacement text")
        }
        try requireMountedPosture()
        guard window.makeFirstResponder(nil), window.firstResponder !== editor else {
            throw Invalid(message: "INSTRUMENT_INVALID: owned field editor did not release first responder")
        }
        acquired = false
        try requireMountedPosture()
        guard field.window === window, field.stringValue == value else {
            throw Invalid(message: "INSTRUMENT_INVALID: native field did not retain committed replacement text")
        }
    }
    private func until(_ description: String, _ condition: () async throws -> Bool) async throws {
        let deadline = Date().addingTimeInterval(2)
        repeat {
            if try await condition() { return }
            // Cooperative bounded XCTest wait; never sync RunLoop or sleep.
            await Task.yield()
            try await Task.sleep(nanoseconds: 5_000_000)
        } while Date() < deadline
        throw Invalid(message: "INSTRUMENT_INVALID: bounded wait expired: " + description)
    }

    /// Synthetic AX edges exercise the ACTUAL bounded observer. The source
    /// windows remain private, offscreen and unable to become key/main.
    private final class OwnershipChildrenView: NSView {
        var controlledChildren: [Any] = []
        override func accessibilityChildren() -> [Any]? { controlledChildren }
    }
    private func ownershipWindow(_ view: NSView) throws -> NSWindow {
        _ = NSApplication.shared
        view.frame = NSRect(x: 0, y: 0, width: 240, height: 140)
        let window = OwnedOffscreenWindow(contentRect: NSRect(x: -12000, y: -12000, width: 240, height: 140),
            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.initialFirstResponder = nil
        do {
            window.contentView = view
            try requireOwnedPosture(window)
            window.setIsVisible(true)
            try requireOwnedPosture(window)
            window.makeFirstResponder(nil)
            return window
        } catch { close(window); throw error }
    }
    func testActualObserverTraversesAChildWindowOwnedByTheFixture() throws {
        try refuseLiveModes()
        let rootView = OwnershipChildrenView(frame: .zero)
        let childView = NSView(frame: .zero)
        let root = try ownershipWindow(rootView)
        let child: NSWindow
        do { child = try ownershipWindow(childView) }
        catch { close(root); throw error }
        defer {
            rootView.controlledChildren = []
            root.removeChildWindow(child)
            close(child); close(root)
        }
        root.addChildWindow(child, ordered: .above)
        mountedRoot = root
        try requireMountedPosture()
        XCTAssertTrue(try ownedWindows(root).contains { $0 === child }, "the positive edge must target an actual owned child window")
        rootView.controlledChildren = [childView]
        let observed = try nodes(rootView)
        XCTAssertTrue(observed.contains { $0 === childView }, "the actual observer must traverse the owned child view")
        try requireMountedPosture()
    }
    func testActualObserverStillRefusesAWindowOutsideTheFixture() throws {
        try refuseLiveModes()
        let rootView = OwnershipChildrenView(frame: .zero)
        let outsideView = NSView(frame: .zero)
        let root = try ownershipWindow(rootView)
        let outside: NSWindow
        do { outside = try ownershipWindow(outsideView) }
        catch { close(root); throw error }
        defer {
            rootView.controlledChildren = []
            close(outside); close(root)
        }
        mountedRoot = root
        try requireMountedPosture()
        try requireOwnedPosture(outside)
        XCTAssertFalse(try ownedWindows(root).contains { $0 === outside }, "the negative target must not belong to the fixture tree")
        rootView.controlledChildren = [outsideView]
        XCTAssertThrowsError(try nodes(rootView)) { error in
            XCTAssertEqual((error as? Invalid)?.message, "INSTRUMENT_INVALID: foreign observer view")
        }
        try requireMountedPosture()
        try requireOwnedPosture(outside)
    }

    func testActualSheetUnboundControlsAndCleanCancelConfirm() async throws {
        try refuseLiveModes()
        let probe = Probe([try wire(), .init(ok: true, output: ""), try wire(bound: true),
            .init(ok: true, output: ""), try wire(mode: "clean", state: "ready", bound: true)])
        let model = makeModel(probe)
        let (window, _) = try mount(AnyView(Harness(model: model)), width: 600, height: 140, dark: false)
        do {
            try await until("open fixture button") { try self.find(window, identifier: "fixture.watermark.open") != nil }
            try press(XCTUnwrap(find(window, identifier: "fixture.watermark.open")))
            try await until("actual settings sheet and unbound status") { window.attachedSheet != nil && model.status != nil && !model.busy }
            let bind = try XCTUnwrap(find(window, identifier: "watermark.bind"))
            let apply = try XCTUnwrap(find(window, identifier: "watermark.apply"))
            XCTAssertFalse(enabled(bind)); XCTAssertFalse(enabled(apply))
            print("WATERMARK_NATIVE_PHASE unbound_bind_and_apply_disabled")
            let initial = await probe.journal()
            XCTAssertEqual(initial.map(\.args), [["plugins", "hook", "status", "fixture-watermarks", "--json"]])
            try setField(XCTUnwrap(find(window, identifier: "watermark.bundle")), to: "/fixture/reviewed checkout")
            try setField(XCTUnwrap(find(window, identifier: "watermark.python")), to: "/fixture/python3")
            try await until("actual Bind becomes enabled from field edits") { try self.find(window, identifier: "watermark.bind").map(self.enabled) == true }
            try press(XCTUnwrap(find(window, identifier: "watermark.bind")))
            try await until("bind confirms Off and bound pin") { !model.busy && model.status?.hasBinding == true }
            XCTAssertEqual(model.status?.mode, .off)
            XCTAssertEqual(model.desiredMode, .check)
            // Seed the selection through its injected observed model. This
            // method qualifies actual Apply/dialog dispatch, not Picker input.
            model.desiredMode = .clean
            try await until("actual Apply enabled") { try self.find(window, identifier: "watermark.apply").map(self.enabled) == true }
            try press(XCTUnwrap(find(window, identifier: "watermark.apply")))
            try await until("actual clean Cancel") { try self.find(window, title: "Cancel") != nil }
            let beforeCancel = await probe.journal()
            XCTAssertEqual(beforeCancel.count, 3, "opening confirmation cannot write")
            try press(XCTUnwrap(find(window, title: "Cancel")))
            try await until("cancel disarms confirmation") { !model.awaitingCleanConfirmation }
            let afterCancel = await probe.journal()
            XCTAssertEqual(afterCancel, beforeCancel)
            print("WATERMARK_NATIVE_PHASE actual_cancel_no_write")
            try press(XCTUnwrap(find(window, identifier: "watermark.apply")))
            try await until("actual clean confirm") { try self.find(window, title: "Enable Clean") != nil }
            try press(XCTUnwrap(find(window, title: "Enable Clean")))
            XCTAssertTrue(model.busy, "explicit Clean reserves busy before its task starts")
            XCTAssertFalse(model.canApply)
            XCTAssertFalse(model.canBind(bundle: "/fixture/other", python: "/fixture/python3"))
            print("WATERMARK_NATIVE_PHASE actual_confirm_reserved_busy")
            await model.requestApply()
            await model.bind(bundle: "/fixture/other", python: "/fixture/python3")
            try await until("one held actual Clean write") { await probe.journal().count == 4 }
            await probe.release()
            try await until("actual confirmed Clean status") { !model.busy && model.status?.mode == .clean }
            let final = await probe.journal()
            XCTAssertEqual(final.map(\.args), [
                ["plugins", "hook", "status", "fixture-watermarks", "--json"],
                ["plugins", "hook", "bind", "fixture-watermarks", "/fixture/reviewed checkout", "/fixture/python3", "--app-confirmed", "--json"],
                ["plugins", "hook", "status", "fixture-watermarks", "--json"],
                ["plugins", "hook", "mode", "fixture-watermarks", "clean", "--app-confirmed", "--json"],
                ["plugins", "hook", "status", "fixture-watermarks", "--json"]])
            print("WATERMARK_MOUNTED_JOURNAL " + String(decoding: try JSONEncoder().encode(final), as: UTF8.self))
            try press(XCTUnwrap(find(window, title: "Done")))
            try await until("actual Done dismisses settings sheet") { window.attachedSheet == nil }
            print("WATERMARK_NATIVE_PHASE actual_done_dismissed")
            model.invalidate(); await probe.release(); close(window)
        } catch {
            // Preserve the fixture's named failure before XCTest's generic
            // deinit-transition wrapper; this never changes its failed result.
            if let invalid = error as? Invalid {
                print("WATERMARK_MOUNTED_FAILURE " + String(invalid.message.prefix(512)))
            }
            model.invalidate(); await probe.release(); close(window)
            throw error
        }
    }

    private struct Frame { let png: Data; let pixels: Data; let text: String; let passes: Int }
    private func capture(_ host: NSView, expecting expected: String?) async throws -> Frame {
        let deadline = Date().addingTimeInterval(2)
        var prior: Data?
        var passes = 0
        repeat {
            try requireMountedPosture()
            host.layoutSubtreeIfNeeded()
            let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
            host.cacheDisplay(in: host.bounds, to: bitmap)
            let pixels = Data(bytes: try XCTUnwrap(bitmap.bitmapData), count: bitmap.bytesPerRow * bitmap.pixelsHigh)
            let png = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
            let text = try nodes(host).flatMap { node in
                ["accessibilityValue", "accessibilityLabel", "accessibilityTitle"].compactMap { self.text(node, $0) }
            }.joined(separator: "\n")
            passes += 1
            if prior == pixels && (expected.map { text.contains($0) && text.contains("Watermark hook") } ?? true) {
                return Frame(png: png, pixels: pixels, text: text, passes: passes)
            }
            prior = pixels
            await Task.yield()
            try await Task.sleep(nanoseconds: 5_000_000)
        } while Date() < deadline
        throw Invalid(message: "INSTRUMENT_INVALID: AX/pixels failed bounded settle")
    }
    private func outputDirectory() throws -> URL {
        guard let value = ProcessInfo.processInfo.environment["COMMANDEM_WATERMARK_SETTINGS_RENDER_DIR"] else {
            throw XCTSkip("optional owned fixture render output only")
        }
        let directory = URL(fileURLWithPath: value).resolvingSymlinksInPath()
        let scratch = URL(fileURLWithPath: "/tmp", isDirectory: true).resolvingSymlinksInPath().path
        let temporary = URL(fileURLWithPath: NSTemporaryDirectory()).resolvingSymlinksInPath().path
        let info = try FileManager.default.attributesOfItem(atPath: directory.path)
        guard info[.type] as? FileAttributeType == .typeDirectory,
              (info[.ownerAccountID] as? NSNumber)?.uint32Value == getuid(),
              ((info[.posixPermissions] as? NSNumber)?.intValue ?? 0) & 0o077 == 0,
              directory.path.hasPrefix(scratch + "/") || directory.path.hasPrefix(temporary + "/") else {
            throw Invalid(message: "INSTRUMENT_INVALID: output must be owned private scratch directory")
        }
        return directory
    }
    private func save(_ frame: Frame, _ stem: String, in directory: URL) throws {
        for (suffix, bytes) in [(".png", frame.png), ("-ax.txt", Data(frame.text.utf8))] {
            let path = directory.appendingPathComponent(stem + suffix)
            try bytes.write(to: path)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: path.path)
        }
    }
    func testOwnedSettingsViewportRenderMatrix() async throws {
        try refuseLiveModes()
        let directory = try outputDirectory()
        let states: [(String, WatermarkHookSettingsModel.Reply, String)] = [
            ("off", try wire(), "Off"),
            ("check", try wire(mode: "check", state: "ready", bound: true), "Check"),
            ("clean", try wire(mode: "clean", state: "ready", bound: true), "Clean"),
            ("unavailable", .init(ok: false, output: ""), "Configuration status unavailable")]
        var evidence: [[String: Any]] = []
        for dark in [false, true] {
            let appearance = dark ? "dark" : "light"
            let (flatWindow, flatHost) = try mount(AnyView(Color(nsColor: .windowBackgroundColor)), width: 580, height: 680, dark: dark)
            let flat: Frame
            do { flat = try await capture(flatHost, expecting: nil) }
            catch { close(flatWindow); throw error }
            close(flatWindow)
            try save(flat, "watermark-flat-" + appearance, in: directory)
            for (state, reply, expected) in states {
                let probe = Probe([reply]), model = makeModel(probe)
                await model.load() // Injected configuration fixture; no writes.
                let (window, host) = try mount(AnyView(WatermarkHookSettings(project: "fixture-watermarks",
                    commandemPath: "/fixture/commandem", onClose: {}, model: model)), width: 580, height: 680, dark: dark)
                let frame: Frame
                do { frame = try await capture(host, expecting: expected) }
                catch { model.invalidate(); close(window); throw error }
                model.invalidate(); close(window)
                let calls = await probe.journal()
                XCTAssertEqual(calls.map(\.args), [["plugins", "hook", "status", "fixture-watermarks", "--json"]])
                XCTAssertGreaterThan(frame.png.count, 1000)
                XCTAssertNotEqual(frame.pixels, flat.pixels)
                try save(frame, "watermark-" + state + "-" + appearance, in: directory)
                evidence.append(["state": state, "appearance": appearance, "passes": frame.passes,
                    "differs_from_flat": frame.pixels != flat.pixels, "injected_status_calls": calls.count,
                    "scope": "actual settings View viewport580x680; no native-sheet/dialog pixels or provider delivery"])
            }
        }
        let path = directory.appendingPathComponent("watermark-settings-render-evidence.json")
        try JSONSerialization.data(withJSONObject: evidence, options: [.prettyPrinted, .sortedKeys]).write(to: path)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: path.path)
    }
}
