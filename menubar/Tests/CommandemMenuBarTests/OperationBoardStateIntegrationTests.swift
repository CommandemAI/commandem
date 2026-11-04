import AppKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Programmatic installed-State Board integration; not a native row-gesture test.
/// NSWindow lifetime is synchronous; no Preview/Save/real CLI invocation.
#if DEBUG
@MainActor
final class OperationBoardStateIntegrationTests: XCTestCase {
    private struct Invalid: Error, CustomStringConvertible {
        let detail: String
        var description: String { "INSTRUMENT_INVALID_BOARD_ADMISSION: \(detail)" }
    }
    private final class OwnedWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(x: -10000, y: -10000, width: frameRect.width, height: frameRect.height)
        }
    }
    // Inspector identity witness only: native priority/size are not observed.
    private struct InspectorDates: Equatable {
        let start: String
        let end: String
    }
    private struct MissionPlanning {
        let priority: String
        let size: String
        let start: String
        let end: String
        var dates: InspectorDates { InspectorDates(start: start, end: end) }
    }
    private let a = MissionPlanning(priority: "P5", size: "XL", start: "2026-11-01", end: "2026-11-02")
    private let d = MissionPlanning(priority: "P2", size: "M", start: "2026-12-03", end: "2026-12-04")
    private struct Fixture {
        let host: NSHostingView<AnyView>
        let window: OwnedWindow
        let model: CommandemModel
        let log: URL
        let probe: OperationBoardSelectionProbe
        let expectedInspector: InspectorDates
        let editorBefore: Int
    }

    private func settle(_ fixture: Fixture, for duration: TimeInterval = 0.01) {
        fixture.host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(duration))
        fixture.host.layoutSubtreeIfNeeded()
    }
    private func wait(_ fixture: Fixture, _ predicate: () throws -> Bool) throws {
        let deadline = ProcessInfo.processInfo.systemUptime + 2
        var last: Error?
        repeat {
            settle(fixture)
            do { if try predicate() { return } } catch { last = error }
        } while ProcessInfo.processInfo.systemUptime < deadline
        throw Invalid(detail: "native witness did not arrive: \(last.map { String(describing: $0) } ?? "predicate false")")
    }
    private func nativeViews(_ root: NSView) throws -> [NSView] {
        var pending = [root], found: [NSView] = []
        while !pending.isEmpty, found.count < 4096 {
            let view = pending.removeFirst()
            found.append(view)
            pending += view.subviews
        }
        guard pending.isEmpty else { throw Invalid(detail: "native view bound") }
        return found
    }
    private func nodes(_ fixture: Fixture) throws -> [NSObject] {
        var pending: [NSObject] = [fixture.host], found: [NSObject] = []
        var seen = Set<ObjectIdentifier>()
        while !pending.isEmpty, seen.count < 4096 {
            let node = pending.removeFirst()
            guard seen.insert(ObjectIdentifier(node)).inserted else { continue }
            found.append(node)
            if NSStringFromClass(type(of: node)).contains("NSAccessibilityTextLink") { continue }
            let children: NSArray?
            if let ax = node as? any NSAccessibilityProtocol { children = ax.accessibilityChildren() as NSArray? }
            else { children = (node as AnyObject).accessibilityChildren?() as NSArray? }
            if let children {
                guard children.count <= 4096 else { throw Invalid(detail: "AX child array bound") }
                for child in children {
                    guard let child = child as? NSObject else { throw Invalid(detail: "nonobject AX child") }
                    pending.append(child)
                }
            }
            if let view = node as? NSView { pending += view.subviews }
        }
        guard pending.isEmpty else { throw Invalid(detail: "AX traversal bound") }
        return found
    }
    // Only known object-returning selectors are used. This pattern remains
    // unqualified on the mounted Board; missing getters are INVALID.
    private func text(_ node: NSObject, _ name: String) -> String {
        let selector = NSSelectorFromString(name)
        guard node.responds(to: selector) else { return "" }
        let value = node.perform(selector)?.takeUnretainedValue()
        return (value as? String) ?? (value as? NSAttributedString)?.string ?? ""
    }
    private func role(_ node: NSObject) -> NSAccessibility.Role? {
        if let ax = node as? any NSAccessibilityProtocol { return ax.accessibilityRole() }
        return (node as AnyObject).accessibilityRole?()
    }
    private func enabled(_ node: NSObject) throws -> Bool {
        if let ax = node as? any NSAccessibilityProtocol { return ax.isAccessibilityEnabled() }
        guard let value = (node as AnyObject).isAccessibilityEnabled?() else {
            throw Invalid(detail: "missing native enabled getter")
        }
        return value
    }
    private func identified(_ id: String, _ fixture: Fixture) throws -> NSObject {
        let matches = try nodes(fixture).filter { text($0, "accessibilityIdentifier") == id }
        guard matches.count == 1, let match = matches.first else {
            throw Invalid(detail: "expected one \(id); found \(matches.count)")
        }
        return match
    }
    private func press(_ node: NSObject, _ fixture: Fixture) throws {
        guard try enabled(node), node.responds(to: NSSelectorFromString("accessibilityPerformPress")) else {
            throw Invalid(detail: "native press unavailable or disabled")
        }
        _ = try frame(node, fixture)
        if let button = node as? NSButton { button.performClick(nil) }
        else if let ax = node as? any NSAccessibilityProtocol { _ = ax.accessibilityPerformPress() }
        else { _ = (node as AnyObject).accessibilityPerformPress?() }
        settle(fixture)
    }
    private func frame(_ node: NSObject, _ fixture: Fixture) throws -> NSRect {
        let raw: NSRect?
        if let view = node as? NSView { raw = fixture.window.convertToScreen(view.convert(view.bounds, to: nil)) }
        else if let ax = node as? any NSAccessibilityProtocol { raw = ax.accessibilityFrame() }
        else { raw = (node as AnyObject).accessibilityFrame?() }
        guard let raw, [raw.minX, raw.minY, raw.width, raw.height].allSatisfy({ $0.isFinite }),
              raw.width > 0, raw.height > 0 else { throw Invalid(detail: "invalid native frame") }
        let root = fixture.window.convertToScreen(fixture.host.convert(fixture.host.bounds, to: nil))
        guard root.insetBy(dx: -1, dy: -1).contains(raw) else { throw Invalid(detail: "native frame outside actual root") }
        return raw
    }
    private func overlaps(_ lhs: NSRect, _ rhs: NSRect) -> Bool {
        let intersection = lhs.intersection(rhs)
        return !intersection.isNull && intersection.width > 0.5 && intersection.height > 0.5
    }
    private func summary(_ fixture: Fixture) throws -> String {
        let node = try identified("operation.selection-summary", fixture)
        let values = ["accessibilityLabel", "accessibilityTitle", "accessibilityValue"].map { text(node, $0) }
        guard let value = values.first(where: { $0.contains("Mission") && $0.contains("selected") }) else {
            throw Invalid(detail: "missing actual footer summary text")
        }
        return value
    }
    private func noCalls(_ fixture: Fixture) throws {
        let count = try Data(contentsOf: fixture.log).count
        guard count == 0 else { throw Invalid(detail: "unexpected fake CLI invocation; marker bytes=\(count)") }
    }
    private func inspectorPopup(_ popup: NSPopUpButton, named name: String) -> Bool {
        text(popup, "accessibilityLabel") == name || text(popup, "accessibilityTitle") == name
    }

    private func inspector(_ fixture: Fixture) throws -> InspectorDates {
        let fields = try nativeViews(fixture.host).compactMap { $0 as? NSTextField }
        let start = fields.filter { $0.placeholderString == "Start YYYY-MM-DD" }
        let end = fields.filter { $0.placeholderString == "End YYYY-MM-DD" }
        guard start.count == 1, end.count == 1 else {
            throw Invalid(detail: "actual inspector Start/End getters missing or ambiguous")
        }
        for view in [start[0], end[0]] { _ = try frame(view, fixture) }
        return InspectorDates(start: start[0].stringValue, end: end[0].stringValue)
    }
    private func geometry(_ fixture: Fixture) throws {
        let names = ["operation.selection-summary", "operation.clear-selection", "operation.preview"]
        let frames = try names.map { try frame(identified($0, fixture), fixture) }
        for (index, value) in frames.enumerated() {
            for other in frames.dropFirst(index + 1) {
                XCTAssertFalse(overlaps(value, other), "ACTUAL_FOOTER_GEOMETRY_OVERLAP")
            }
        }
    }
    /// Failure-only native inspector census. No AX expansion, layout pass,
    /// predicate replacement, callback, state setter or action delivery.
    private func diagnoseInspectorAdmissionFailure(_ fixture: Fixture, original: Error) {
        guard let output = ProcessInfo.processInfo.environment["COMMANDEM_OPERATION_BOARD_DIAGNOSTIC_DIR"] else { return }
        do {
            guard output.hasPrefix("/"), !output.unicodeScalars.contains(where: { CharacterSet.controlCharacters.contains($0) }),
                  let canonical = output.withCString({ realpath($0, nil) }) else {
                throw Invalid(detail: "diagnostic root must be absolute and canonical")
            }
            let resolved = String(cString: canonical)
            free(canonical)
            guard resolved == output else { throw Invalid(detail: "diagnostic root aliases another path") }
            let directoryFD = output.withCString { Darwin.open($0, O_RDONLY | O_DIRECTORY | O_NOFOLLOW) }
            guard directoryFD >= 0 else { throw Invalid(detail: "diagnostic root open refused") }
            defer { Darwin.close(directoryFD) }
            var directoryInfo = stat()
            guard fstat(directoryFD, &directoryInfo) == 0,
                  (directoryInfo.st_mode & mode_t(S_IFMT)) == mode_t(S_IFDIR),
                  directoryInfo.st_uid == getuid(),
                  (directoryInfo.st_mode & mode_t(0o777)) == mode_t(0o700) else {
                throw Invalid(detail: "diagnostic root must be owned mode0700 directory")
            }
            // Use precisely the existing bounded NSView traversal. These
            // values all come from this synthetic fixture host, not NSApp.
            let views = try nativeViews(fixture.host)
            let popups = views.compactMap { $0 as? NSPopUpButton }
            let fields = views.compactMap { $0 as? NSTextField }
            let priorityTitles = ["Unranked"] + (0...5).map { "P\($0)" }
            let sizeTitles = ["No size", "XS", "S", "M", "L", "XL"]
            let matched: [String: Int] = [
                "priority_popups": popups.filter { inspectorPopup($0, named: "Priority") }.count,
                "size_popups": popups.filter { inspectorPopup($0, named: "Size") }.count,
                "native_priority_menu_popups": popups.filter { $0.itemArray.map(\.title) == priorityTitles }.count,
                "native_size_menu_popups": popups.filter { $0.itemArray.map(\.title) == sizeTitles }.count,
                "start_fields": fields.filter { $0.placeholderString == "Start YYYY-MM-DD" }.count,
                "end_fields": fields.filter { $0.placeholderString == "End YYYY-MM-DD" }.count,
            ]
            func clipped(_ value: String) -> String { String(value.prefix(128)) }
            func accessibilityObservation(_ popup: NSPopUpButton, _ name: String) -> [String: Any] {
                let selector = NSSelectorFromString(name)
                let responds = popup.responds(to: selector)
                let value: Any? = responds ? popup.perform(selector)?.takeUnretainedValue() : nil
                let actualText = (value as? String) ?? (value as? NSAttributedString)?.string ?? ""
                return ["responds": responds,
                    "type": clipped(value.map { String(reflecting: type(of: $0)) } ?? "nil"),
                    "text": clipped(actualText)]
            }
            var classes: [String: Int] = [:]
            for view in views { classes[NSStringFromClass(type(of: view)), default: 0] += 1 }
            let classRows: [[String: Any]] = classes.keys.sorted().prefix(256).map { name in
                ["class_prefix": clipped(name), "class_utf8_bytes": name.utf8.count, "count": classes[name] ?? 0]
            }
            let popupRows: [[String: Any]] = popups.prefix(32).enumerated().map { index, popup in
                let titles = popup.itemArray.map(\.title)
                return ["index": index, "class": clipped(NSStringFromClass(type(of: popup))),
                    "item_titles": titles.prefix(32).map(clipped), "item_count": titles.count,
                    "omitted_items": max(0, titles.count - 32),
                    "selected_index": popup.indexOfSelectedItem,
                    "selected_title": popup.titleOfSelectedItem.map { clipped($0) as Any } ?? NSNull(),
                    "accessibility_label": accessibilityObservation(popup, "accessibilityLabel"),
                    "accessibility_title": accessibilityObservation(popup, "accessibilityTitle"),
                    "accessibility_value": accessibilityObservation(popup, "accessibilityValue")]
            }
            let fieldRows: [[String: Any]] = fields.prefix(128).enumerated().map { index, field in
                ["index": index, "class": clipped(NSStringFromClass(type(of: field))),
                    "placeholder": field.placeholderString.map { clipped($0) as Any } ?? NSNull(),
                    "value": clipped(field.stringValue)]
            }
            let value: [String: Any] = [
                "schema": "commandem.board-inspector-failure-diagnostic/1",
                "status": "INSTRUMENT_INVALID_RETAINED",
                "trigger": "existing admit wait threw; original error is rethrown unchanged",
                "original_error": clipped(String(describing: original)),
                "scope": "actual NSView descendants of synthetic fixture host only; no AX traversal or substitute observer",
                "inspector_witness": "native Start/End pair only; priority/size unobserved",
                "expected_inspector": ["start": fixture.expectedInspector.start, "end": fixture.expectedInspector.end],
                "expected_priority_vocabulary": priorityTitles, "expected_size_vocabulary": sizeTitles,
                "expected_match_counts": matched,
                "counts": ["native_views": views.count, "native_classes": classes.count,
                    "popups": popups.count, "text_fields": fields.count],
                "omitted": ["native_classes": max(0, classes.count - 256),
                    "popups": max(0, popups.count - 32), "text_fields": max(0, fields.count - 128)],
                "bounds": ["existing_native_view_limit": 4096, "class_limit": 256,
                    "popup_limit": 32, "popup_item_limit": 32, "text_field_limit": 128,
                    "string_character_limit": 128, "encoded_byte_limit": 1_048_576],
                "native_view_classes": classRows, "popups": popupRows, "text_fields": fieldRows,
            ]
            let encoded = try JSONSerialization.data(withJSONObject: value, options: [.sortedKeys])
            guard encoded.count <= 1_048_576 else { throw Invalid(detail: "diagnostic encoded byte bound") }
            let leaf = "board-inspector-failure-" + UUID().uuidString + ".json"
            let fd = leaf.withCString { openat(directoryFD, $0, O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW, mode_t(0o600)) }
            guard fd >= 0 else { throw Invalid(detail: "diagnostic exclusive nofollow create refused") }
            var fileInfo = stat()
            guard fstat(fd, &fileInfo) == 0,
                  (fileInfo.st_mode & mode_t(S_IFMT)) == mode_t(S_IFREG),
                  fileInfo.st_uid == getuid(), fileInfo.st_nlink == 1 else {
                Darwin.close(fd)
                throw Invalid(detail: "diagnostic output descriptor invalid")
            }
            guard fchmod(fd, mode_t(0o600)) == 0 else {
                Darwin.close(fd)
                throw Invalid(detail: "diagnostic mode0600 refused")
            }
            let handle = FileHandle(fileDescriptor: fd, closeOnDealloc: false)
            defer { try? handle.close() }
            try handle.write(contentsOf: encoded)
            print("INSTRUMENT_BOARD_INSPECTOR_DIAGNOSTIC: \(output)/\(leaf)")
        } catch {
            // Diagnostic failure never replaces the original admission error.
            print("INSTRUMENT_BOARD_INSPECTOR_DIAGNOSTIC_UNAVAILABLE")
        }
    }

    private func admit(_ fixture: Fixture) throws {
        do {
            try wait(fixture) {
                let choices = ["Table", "Board", "Timeline", "Dependencies"]
                let modes = try self.nativeViews(fixture.host).compactMap { $0 as? NSSegmentedControl }.filter { control in
                    control.segmentCount == choices.count
                        // Slot 1 is the persisted "Board" mode, displayed as "Kanban"
                        // once the names change lands: accept exactly those two.
                        && choices.indices.allSatisfy { index in
                            let label = control.label(forSegment: index)
                            return index == 1 ? (label == "Board" || label == "Kanban") : label == choices[index]
                        }
                }
                guard fixture.probe.isInstalled,
                      modes.count == 1, modes[0].selectedSegment == 1,
                      RenderWatch.evaluationCount(for: "PlanPlanningEditor") > fixture.editorBefore else { return false }
                return try self.inspector(fixture) == fixture.expectedInspector
                    && self.summary(fixture).hasPrefix("0 Missions selected")
            }
        } catch {
            diagnoseInspectorAdmissionFailure(fixture, original: error)
            throw error
        }
        XCTAssertFalse(try enabled(identified("operation.preview", fixture)), "EMPTY_SELECTION_PREVIEW_DISABLED")
        try noCalls(fixture)
        try geometry(fixture)
    }

    private func withBoard(duplicate: Bool, first expected: MissionPlanning? = nil,
                           _ check: (Fixture) throws -> Void) throws {
        _ = NSApplication.shared
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("board-admission-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        defer { try? FileManager.default.removeItem(at: root) }
        let log = root.appendingPathComponent("calls.log")
        try Data().write(to: log, options: .withoutOverwriting)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: log.path)
        let spy = root.appendingPathComponent("commandem-spy")
        let script = "#!/bin/sh\nset -eu\nprintf x >> \"${0%/*}/calls.log\"\nexit 91\n"
        try Data(script.utf8).write(to: spy, options: .withoutOverwriting)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: spy.path)
        let suite = "board-admission-" + UUID().uuidString
        guard let defaults = UserDefaults(suiteName: suite) else { throw Invalid(detail: "private defaults unavailable") }
        defaults.set("Board", forKey: "commandem.plan.view")
        defaults.set("all", forKey: "commandem.plan.scope")
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite) }
        let selected = expected ?? a
        func card(project: String, id: String, index: Int, title: String, status: String,
                  planning: MissionPlanning) throws -> CommandemRoadmapBoard.Mission {
            let projectRoot = root.appendingPathComponent(project)
            if !FileManager.default.fileExists(atPath: projectRoot.path) {
                try FileManager.default.createDirectory(at: projectRoot, withIntermediateDirectories: false,
                                                       attributes: [.posixPermissions: 0o700])
            }
            let value: [String: Any] = ["project": project, "working_dir": projectRoot.path, "id": id,
                "index": index, "title": title, "status": status, "priority": Int(planning.priority.dropFirst())!,
                "estimate": planning.size, "planned_start": planning.start, "planned_end": planning.end,
                "depends_on": [], "dependency_issues": []]
            return try JSONDecoder().decode(CommandemRoadmapBoard.Mission.self,
                                           from: JSONSerialization.data(withJSONObject: value))
        }
        let b = MissionPlanning(priority: "P0", size: "XS", start: "2026-11-07", end: "2026-11-08")
        let c = MissionPlanning(priority: "P1", size: "S", start: "2026-11-09", end: "2026-11-10")
        let cards = try [card(project: "SentinelFixture", id: "m-00000001", index: 1,
                              title: "Inspect sentinel planning", status: "later", planning: selected),
                         card(project: "TargetFixture", id: "m-00000002", index: 2,
                              title: "Choose bounded target", status: "now", planning: b),
                         card(project: duplicate ? "TargetFixture" : "OtherFixture",
                              id: duplicate ? "m-00000002" : "m-00000003", index: 3,
                              title: duplicate ? "Choose bounded target" : "Choose another target", status: "next",
                              planning: duplicate ? b : c)]
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
                                   synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        model.commandemPath = spy.path
        guard model.projects.isEmpty else { throw Invalid(detail: "fixture unexpectedly contains projects") }
        let missingGate = CommandemGate.Entry(path: "", readiness: "missing", contract: nil, issues: [], written: false)
        var gates: [String: CommandemGate.Entry] = [:]
        for card in cards { gates[card.id] = missingGate }
        let before = RenderWatch.evaluationCount(for: "PlanPlanningEditor")
        let probe = OperationBoardSelectionProbe()
        let host = NSHostingView(rootView: AnyView(
            RoadmapBoardView(model: model, previewCards: cards, previewPlanMode: "Board", previewGateEntries: gates,
                             previewOperationSelectionProbe: probe)
                .defaultAppStorage(defaults).environment(\.accessibilityEnabled, true)))
        host.frame = NSRect(x: 0, y: 0, width: 1480, height: 900)
        let window = OwnedWindow(contentRect: NSRect(x: -10000, y: -10000, width: 1480, height: 900),
                                 styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.animationBehavior = .none
        window.contentView = host
        window.orderFront(nil)
        let fixture = Fixture(host: host, window: window, model: model, log: log, probe: probe,
                              expectedInspector: selected.dates, editorBefore: before)
        defer {
            host.rootView = AnyView(EmptyView())
            settle(fixture)
            XCTAssertFalse(probe.isInstalled, "DISAPPEARED_BOARD_MUST_UNWIRE_PROGRAMMATIC_PROBE")
            window.makeFirstResponder(nil)
            window.orderOut(nil)
            window.contentView = nil
            window.close()
            settle(fixture)
        }
        try admit(fixture)
        let baseline = try inspector(fixture)
        XCTAssertEqual(baseline, fixture.expectedInspector, "BEFORE_TREATMENT_NATIVE_DATE_BASELINE")
        print("BOARD_INSPECTOR_DATE_BASELINE start=\(baseline.start) end=\(baseline.end)")
        try check(fixture)
        try noCalls(fixture)
    }

    func testProgrammaticDuplicateBoardSelectionCannotEnableOperationPreview() throws {
        try withBoard(duplicate: true) { fixture in
            guard fixture.probe.select(rowAt: 1, selected: true) else {
                throw Invalid(detail: "installed programmatic Board callback unavailable")
            }
            self.settle(fixture, for: 0.10)
            let actualSummary = try self.summary(fixture)
            guard actualSummary.hasPrefix("0 Missions selected") || actualSummary.hasPrefix("1 Mission selected") else {
                throw Invalid(detail: "unexpected native footer after programmatic duplicate selection")
            }
            print("BOARD_PROGRAMMATIC_DUPLICATE_DELIVERY summary=\(actualSummary) previewEnabled=\(try self.enabled(self.identified("operation.preview", fixture)))")
            XCTAssertFalse(try self.enabled(self.identified("operation.preview", fixture)),
                           "PROGRAMMATIC_DUPLICATE_BOARD_REF_ADMITTED")
            XCTAssertEqual(try self.inspector(fixture), fixture.expectedInspector, "PROGRAMMATIC_SELECTION_CHANGED_INSPECTOR_DATES")
            try self.geometry(fixture)
            try self.noCalls(fixture)
        }
    }
    func testProgrammaticUniqueBoardSelectionAndNativeClearPreserveInspectorDates() throws {
        try withBoard(duplicate: false) { fixture in
            for (number, row) in [1, 2].enumerated() {
                guard fixture.probe.select(rowAt: row, selected: true) else {
                    throw Invalid(detail: "installed programmatic Board callback unavailable")
                }
                try self.wait(fixture) { try self.summary(fixture).hasPrefix("\(number + 1) Mission") }
                XCTAssertTrue(try self.enabled(self.identified("operation.preview", fixture)), "PROGRAMMATIC_UNIQUE_SELECTION_SHOULD_ENABLE_PREVIEW")
                XCTAssertEqual(try self.inspector(fixture), fixture.expectedInspector, "PROGRAMMATIC_SELECTION_CHANGED_INSPECTOR_DATES")
                print("BOARD_PROGRAMMATIC_UNIQUE_DELIVERY row=\(row) summary=\(try self.summary(fixture))")
                try self.geometry(fixture)
                try self.noCalls(fixture)
            }
            try self.press(self.identified("operation.clear-selection", fixture), fixture)
            try self.wait(fixture) {
                try self.summary(fixture).hasPrefix("0 Missions selected")
                    && !self.enabled(self.identified("operation.preview", fixture))
            }
            XCTAssertEqual(try self.inspector(fixture), fixture.expectedInspector, "NATIVE_CLEAR_CHANGED_INSPECTOR_DATES")
            try self.geometry(fixture)
            try self.noCalls(fixture)
        }
    }
    func testProgrammaticBoardSelectionObserverDistinguishesAnotherFirstCardDates() throws {
        try withBoard(duplicate: false, first: d) { fixture in
            guard fixture.probe.select(rowAt: 1, selected: true) else {
                throw Invalid(detail: "installed programmatic Board callback unavailable")
            }
            try self.wait(fixture) { try self.summary(fixture).hasPrefix("1 Mission selected") }
            XCTAssertTrue(try self.enabled(self.identified("operation.preview", fixture)))
            let actual = try self.inspector(fixture)
            XCTAssertEqual(actual, self.d.dates)
            XCTAssertNotEqual(actual, self.a.dates, "INSPECTOR_DATE_OBSERVER_MUST_DISCRIMINATE_REAL_NATIVE_VALUES")
            try self.geometry(fixture)
            try self.noCalls(fixture)
        }
    }
}
#endif
