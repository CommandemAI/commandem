import AppKit
import CryptoKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Synthetic cacheDisplay captures, not compositor or live-owner acceptance.
/// All async controller work finishes before creating the owned NSWindow.
@MainActor
final class OperationPlanSnapshotTests: XCTestCase {
    private enum Scene: String { case previewDeferred = "preview-deferred", saved = "saved-fresh-id", unknown = "unknown-save", failure = "go-error-cause" }
    private enum Invalid: Error { case admission(String) }
    private final class OwnedWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: frameRect.size)
        }
    }
    @MainActor private final class FakeRunner {
        private var replies: [CommandemExec.Result]
        private(set) var calls: [[String]] = []
        init(_ replies: [CommandemExec.Result]) { self.replies = replies }
        func run(_ path: String, _ args: [String], _ timeout: TimeInterval) async -> CommandemExec.Result {
            calls.append(args)
            guard path == "/synthetic/bin/commandem", timeout == 30, !replies.isEmpty else {
                XCTFail("INSTRUMENT_INVALID_OPERATION_CAPTURE_INVOCATION")
                return .init(ok: false, output: "", stderr: "Unexpected synthetic invocation", exitCode: 91)
            }
            return replies.removeFirst()
        }
    }
    private struct Prepared {
        let controller: CommandemOperationPlan
        let fake: FakeRunner
        let wires: [String]
    }
    private var alpha: OperationPlanSelection.Item {
        .init(project: "BirchFixture", root: "/synthetic/birch", missionID: "m-0000000a", title: "Inspect cobalt routing")
    }
    private var beta: OperationPlanSelection.Item {
        .init(project: "LarchFixture", root: "/synthetic/larch", missionID: "m-0000000b", title: "Review amber results")
    }
    private let previewID = "op-1761230000-0123456789ab"
    private let savedID = "op-1761230001-abcdef012345"

    /// Mirrors real Go planner keys, including uppercase Candidate/Warning keys.
    private func wire(staged: Bool, id: String) throws -> String {
        let lane: [String: Any] = ["id": "s0-l1", "project": alpha.project, "mission_ref": alpha.ref,
            "title": alpha.title, "task": "Inspect this synthetic routing function", "state": "planned",
            "agent": "claude", "model": "sonnet", "account": "fixture-profile",
            "max_turns": 8, "max_budget_usd": 0.5, "est_cost_usd": 0.25]
        let routes: [[String: Any]] = [alpha, beta].map { ["mission_ref": $0.ref,
            "configured_agent": "claude", "configured_model": "sonnet", "configured_account": "fixture-profile",
            "resolution": "resolved_at_dispatch", "editable": true] }
        let value: [String: Any] = ["plan": ["staged": staged,
            "operation": ["schema_version": 5, "route_version": 0, "id": id,
                "status": "draft", "spent_usd": 0, "auto_integrate": false,
                "caps": ["max_turns": 8, "max_budget_usd": 0.5, "fanout": 1],
                "stages": [["index": 0, "status": "pending", "lanes": [lane]]]],
            "sizing": ["runs_per_week": 1, "assumed_cost_per_lane_usd": 0.25, "operation_budget_usd": 0.5,
                "budgets": [["account": "fixture-profile", "provider": "claude", "max_runs": 1,
                    "max_cost_usd": 0.5, "headroom_percent": 40, "source": "synthetic fixture"]]],
            "routing": routes,
            "warnings": [["MissionRef": beta.ref, "Kind": "quota_deferred", "Detail": "Synthetic run cap admits only the first lane."]],
            "excluded": [], "deferred": [["Project": beta.project, "MissionRef": beta.ref, "Title": beta.title]]]]
        return String(decoding: try JSONSerialization.data(withJSONObject: value, options: [.sortedKeys]), as: UTF8.self)
    }
    private func good(_ wire: String) -> CommandemExec.Result { .init(ok: true, output: wire, stderr: "", exitCode: 0) }

    private func prepare(_ scene: Scene) throws -> Prepared {
        let preview = try wire(staged: false, id: previewID)
        var wires = [preview]
        let replies: [CommandemExec.Result]
        switch scene {
        case .previewDeferred: replies = [good(preview)]
        case .saved:
            let saved = try wire(staged: true, id: savedID)
            wires.append(saved); replies = [good(preview), good(saved)]
        case .unknown:
            replies = [good(preview), .init(ok: false, output: "", stderr: "commandem: synthetic write result unavailable", exitCode: -1)]
        case .failure:
            wires = []
            replies = [.init(ok: false, output: "", stderr: "commandem: selected Mission is not opted in. Review [op].missions and preview again.", exitCode: 1)]
        }
        let fake = FakeRunner(replies)
        let controller = CommandemOperationPlan(runner: { path, args, timeout in await fake.run(path, args, timeout) })
        controller.configure(.init(items: [alpha, beta], commandemPath: "/synthetic/bin/commandem", scope: "all", theater: ""))
        var finished = false
        let task = Task { @MainActor in
            await controller.preview()
            if scene == .saved || scene == .unknown { await controller.save() }
            finished = true
        }
        let deadline = ProcessInfo.processInfo.systemUptime + 3
        while !finished && ProcessInfo.processInfo.systemUptime < deadline {
            RunLoop.main.run(until: Date().addingTimeInterval(0.01))
        }
        guard finished else { task.cancel(); throw Invalid.admission("synthetic controller work failed to finish before window creation") }
        let expected: CommandemOperationPlan.Phase
        switch scene { case .previewDeferred: expected = .preview; case .saved: expected = .saved; case .unknown: expected = .unknown; case .failure: expected = .failure }
        guard controller.phase == expected, !controller.isBusy else {
            throw Invalid.admission("synthetic controller did not reach the requested scene")
        }
        XCTAssertEqual(fake.calls.count, scene == .saved || scene == .unknown ? 2 : 1)
        XCTAssertTrue(fake.calls.allSatisfy { !$0.contains("--execute") && !$0.contains("start") && !$0.contains("adjust") })
        if scene == .saved || scene == .unknown { XCTAssertTrue(fake.calls[1].contains("--stage")) }
        return Prepared(controller: controller, fake: fake, wires: wires)
    }

    private func text(_ node: NSObject, _ name: String) -> String {
        let selector = NSSelectorFromString(name)
        guard node.responds(to: selector) else { return "" }
        return node.perform(selector)?.takeUnretainedValue() as? String ?? ""
    }
    private func nodes(_ root: NSView) throws -> [NSObject] {
        var pending: [NSObject] = [root], seen = Set<ObjectIdentifier>(), result: [NSObject] = []
        while !pending.isEmpty, seen.count < 4096 {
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
        guard pending.isEmpty else { throw Invalid.admission("AX traversal exceeded bound") }
        return result
    }
    private func identified(_ id: String, in host: NSView) throws -> NSObject {
        try XCTUnwrap(nodes(host).first { text($0, "accessibilityIdentifier") == id }, "INSTRUMENT_INVALID_OPERATION_CAPTURE_AX: \(id)")
    }
    /// Selectable SwiftUI Text may omit its AX identifier. Only use an
    /// actual native text view when one exists; otherwise pixel review owns
    /// its geometry. Never manufacture a frame from the controller string.
    private func selectableView(matching expected: String, in all: [NSObject]) throws -> NSTextView? {
        let matches = all.compactMap { $0 as? NSTextView }.filter {
            $0.accessibilityIdentifier() != "operation.plan.document" && $0.string == expected
        }
        guard matches.count <= 1 else { throw Invalid.admission("ambiguous native selectable text") }
        return matches.first
    }
    private func enabled(_ node: NSObject) -> Bool {
        if let ax = node as? any NSAccessibilityProtocol { return ax.isAccessibilityEnabled() }
        return (node as AnyObject).isAccessibilityEnabled?() ?? false
    }
    private func frame(_ node: NSObject, window: NSWindow) throws -> NSRect {
        let value: NSRect?
        if let view = node as? NSView { value = window.convertToScreen(view.convert(view.bounds, to: nil)) }
        else if let ax = node as? any NSAccessibilityProtocol { value = ax.accessibilityFrame() }
        else { value = (node as AnyObject).accessibilityFrame?() }
        let rect = try XCTUnwrap(value, "INSTRUMENT_INVALID_OPERATION_CAPTURE_FRAME")
        guard [rect.minX, rect.minY, rect.width, rect.height].allSatisfy({ $0.isFinite }), rect.width > 0, rect.height > 0 else {
            throw Invalid.admission("nonfinite or empty native frame")
        }
        return rect
    }
    private func overlaps(_ left: NSRect, _ right: NSRect) -> Bool {
        let intersection = left.intersection(right)
        return !intersection.isNull && intersection.width > 0.5 && intersection.height > 0.5
    }
    private func hash(_ data: Data) -> String { SHA256.hash(data: data).map { String(format: "%02x", $0) }.joined() }
    private func rectJSON(_ rect: NSRect) -> [String: Double] {
        ["x": Double(rect.origin.x), "y": Double(rect.origin.y), "width": Double(rect.width), "height": Double(rect.height)]
    }

    private func captureRoot() throws -> (URL, Bool) {
        if let path = ProcessInfo.processInfo.environment["COMMANDEM_OPERATION_PLAN_CAPTURE_DIR"] {
            let root = URL(fileURLWithPath: path, isDirectory: true)
            let values = try root.resourceValues(forKeys: [.isDirectoryKey, .isSymbolicLinkKey])
            let attributes = try FileManager.default.attributesOfItem(atPath: path)
            guard path.hasPrefix("/"), values.isDirectory == true, values.isSymbolicLink != true,
                  (attributes[.posixPermissions] as? NSNumber)?.intValue == 0o700 else {
                throw Invalid.admission("capture parent must be an existing private 0700 non-symlink directory")
            }
            return (root, true)
        }
        return (FileManager.default.temporaryDirectory, false)
    }

    private func capture(_ scene: Scene) throws {
        let prepared = try prepare(scene) // no window exists during Task/RunLoop completion
        _ = NSApplication.shared
        let (parent, retained) = try captureRoot()
        let directory = parent.appendingPathComponent("operation-plan-\(scene.rawValue)-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        defer { if !retained { try? FileManager.default.removeItem(at: directory) } }
        let suite = "commandem-operation-plan-capture-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite) }
        for (width, theme) in [(CGFloat(560), "dark"), (CGFloat(760), "light")] {
            let height: CGFloat = width == 560 ? 900 : 800
            let host = NSHostingView(rootView: AnyView(OperationPlanSheet(controller: prepared.controller, onClose: {})
                .defaultAppStorage(defaults).environment(\.accessibilityEnabled, true)
                .environment(\.colorScheme, theme == "dark" ? .dark : .light)
                .frame(width: width, height: height)
                .background(Color(nsColor: .windowBackgroundColor))))
            host.frame = NSRect(x: 0, y: 0, width: width, height: height)
            let window = OwnedWindow(contentRect: NSRect(x: -10000, y: -10000, width: width, height: height),
                                     styleMask: .borderless, backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.animationBehavior = .none
            window.appearance = NSAppearance(named: theme == "dark" ? .darkAqua : .aqua)
            window.contentView = host
            window.orderFront(nil)
            defer {
                host.rootView = AnyView(EmptyView())
                host.layoutSubtreeIfNeeded()
                window.makeFirstResponder(nil); window.orderOut(nil); window.contentView = nil; window.close()
                RunLoop.main.run(until: Date().addingTimeInterval(0.01))
            }
            let deadline = ProcessInfo.processInfo.systemUptime + 2
            var admitted = false
            repeat {
                host.layoutSubtreeIfNeeded()
                if (try? identified("operation.plan.save", in: host)) != nil { admitted = true; break }
                RunLoop.main.run(until: Date().addingTimeInterval(0.01))
            } while ProcessInfo.processInfo.systemUptime < deadline
            guard admitted else { throw Invalid.admission("native footer did not mount") }
            let rootFrame = window.convertToScreen(host.convert(host.bounds, to: nil))
            let ids = ["operation.plan.close", "operation.plan.refresh", "operation.plan.save"]
            let controls = try ids.map { try identified($0, in: host) }
            let frames = try controls.map { try frame($0, window: window) }
            for rect in frames { XCTAssertTrue(rootFrame.insetBy(dx: -1, dy: -1).contains(rect), "FOOTER_CONTAINMENT") }
            for i in frames.indices { for j in frames.indices where j > i { XCTAssertFalse(overlaps(frames[i], frames[j]), "FOOTER_OVERLAP") } }
            XCTAssertTrue(enabled(controls[0]), "Done must remain reachable")
            XCTAssertTrue(enabled(controls[1]), "Explicit read-only refresh must remain reachable")
            XCTAssertEqual(enabled(controls[2]), scene == .previewDeferred, "Save requires the successful current preview only")
            let status = try identified("operation.plan.status", in: host)
            let actualStatus = [text(status, "accessibilityLabel"), text(status, "accessibilityTitle"), text(status, "accessibilityValue")].joined(separator: " ")
            let expectedStatus: String
            switch scene {
            case .previewDeferred: expectedStatus = "Preview only"
            case .saved: expectedStatus = "Draft saved"
            case .unknown: expectedStatus = "save result is unknown"
            case .failure: expectedStatus = "preview is unavailable"
            }
            XCTAssertTrue(actualStatus.contains(expectedStatus), "ACTUAL_STATUS_MUST_MATCH_SCENE")
            let statusFrame = try frame(status, window: window)
            XCTAssertTrue(rootFrame.insetBy(dx: -1, dy: -1).contains(statusFrame), "STATUS_CONTAINMENT")
            var actualDocument = ""
            let all = try nodes(host)
            if let document = all.compactMap({ $0 as? NSTextView }).first(where: { $0.accessibilityIdentifier() == "operation.plan.document" }) {
                actualDocument = document.string
                XCTAssertEqual(actualDocument, prepared.controller.response?.document.string)
                let viewport = try XCTUnwrap(document.enclosingScrollView)
                let documentFrame = try frame(viewport, window: window)
                XCTAssertTrue(rootFrame.insetBy(dx: -1, dy: -1).contains(documentFrame), "DOCUMENT_CONTAINMENT")
                XCTAssertFalse(overlaps(statusFrame, documentFrame), "STATUS_DOCUMENT_OVERLAP")
                for rect in frames { XCTAssertFalse(overlaps(rect, documentFrame), "FOOTER_DOCUMENT_OVERLAP") }
                if scene == .previewDeferred {
                    XCTAssertTrue(actualDocument.contains("Deferred Missions"))
                    XCTAssertTrue(actualDocument.contains(beta.ref))
                    let range = (actualDocument as NSString).range(of: "Deferred Missions")
                    if range.location != NSNotFound { document.scrollRangeToVisible(range) }
                }
            } else {
                XCTAssertNil(prepared.controller.response, "A returned document must mount its actual native view")
            }
            if scene == .saved {
                XCTAssertEqual(prepared.controller.response?.operationID, savedID)
                XCTAssertFalse(actualDocument.contains(previewID), "SAVED_ID_MUST_BE_FRESH")
            }
            var issueObservation: [String: Any] = ["required": false]
            var commandObservation: [String: Any] = ["required": false]
            if scene == .unknown || scene == .failure {
                let modelIssue = try XCTUnwrap(prepared.controller.message, "The occurrence must retain its issue document")
                XCTAssertFalse(modelIssue.isEmpty)
                if scene == .failure {
                    XCTAssertTrue(modelIssue.contains("selected Mission is not opted in"), "GO_REFUSAL_CAUSE_MUST_SURVIVE_DOCUMENT_MODEL")
                    XCTAssertTrue(modelIssue.contains("[op].missions"), "GO_RECOVERY_LOCATION_MUST_SURVIVE_DOCUMENT_MODEL")
                    XCTAssertTrue(modelIssue.contains("No Save draft was requested"))
                } else {
                    XCTAssertTrue(modelIssue.contains("result is unknown"), "UNKNOWN_SAVE_MUST_NOT_BECOME_SUCCESS")
                    XCTAssertTrue(modelIssue.contains("synthetic write result unavailable"), "UNKNOWN_SAVE_CAUSE_MUST_SURVIVE_DOCUMENT_MODEL")
                    XCTAssertNil(prepared.controller.response, "Unknown Save cannot expose a confirmed draft")
                }
                issueObservation = ["required": true, "model_text": modelIssue,
                    "frame_status": "unavailable_selectable_native_view; actual PNG review required"]
                if let issue = try selectableView(matching: modelIssue, in: all) {
                    XCTAssertEqual(issue.string, modelIssue, "SELECTABLE_NATIVE_ISSUE_MUST_MATCH_DOCUMENT_MODEL")
                    let issueFrame = try frame(issue, window: window)
                    XCTAssertTrue(rootFrame.insetBy(dx: -1, dy: -1).contains(issueFrame), "ISSUE_CONTAINMENT")
                    XCTAssertFalse(overlaps(statusFrame, issueFrame), "STATUS_ISSUE_OVERLAP")
                    for rect in frames { XCTAssertFalse(overlaps(rect, issueFrame), "FOOTER_ISSUE_OVERLAP") }
                    issueObservation["native_text"] = issue.string
                    issueObservation["frame_status"] = "measured_native_selectable_view"
                    issueObservation["frame"] = rectJSON(issueFrame)
                }
            }
            if scene == .unknown || scene == .saved {
                let expectedCommand: String
                if scene == .saved {
                    let actualID = try XCTUnwrap(prepared.controller.response?.operationID)
                    XCTAssertEqual(actualID, savedID, "INSPECTION_ID_MUST_BE_FRESH_SAVED_ID")
                    expectedCommand = "commandem op show \(actualID) --json"
                } else { expectedCommand = "commandem op ls --json" }
                commandObservation = ["required": true, "expected_text": expectedCommand,
                    "frame_status": "unavailable_selectable_native_view; actual PNG review required"]
                if let command = try selectableView(matching: expectedCommand, in: all) {
                    XCTAssertEqual(command.string, expectedCommand, "SELECTABLE_NATIVE_COMMAND_MUST_MATCH_RESULT")
                    let commandFrame = try frame(command, window: window)
                    XCTAssertTrue(rootFrame.insetBy(dx: -1, dy: -1).contains(commandFrame), "INSPECTION_COMMAND_CONTAINMENT")
                    commandObservation["native_text"] = command.string
                    commandObservation["frame_status"] = "measured_native_selectable_view"
                    commandObservation["frame"] = rectJSON(commandFrame)
                }
            }
            window.makeFirstResponder(nil)
            host.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.03))
            let rep = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
            cacheDisplayCorrectly(host, in: host.bounds, to: rep, window: window)
            let png = try XCTUnwrap(rep.representation(using: .png, properties: [:]))
            XCTAssertGreaterThan(png.count, 4000, "capture must contain nontrivial native pixels")
            XCTAssertGreaterThanOrEqual(rep.pixelsWide, Int(width))
            XCTAssertGreaterThanOrEqual(rep.pixelsHigh, Int(height))
            let stem = "\(scene.rawValue)-\(Int(width))-\(theme)"
            try png.write(to: directory.appendingPathComponent(stem + ".png"), options: .withoutOverwriting)
            let metadata: [String: Any] = ["case": scene.rawValue, "theme": theme,
                "requested_points": ["width": Double(width), "height": Double(height)],
                "actual_bitmap": ["width": rep.pixelsWide, "height": rep.pixelsHigh],
                "root_frame": rectJSON(rootFrame),
                "opaque_sample_fraction": WindowSelfCapture.opaqueSampleFraction(rep),
                "opacity_claim": "Measurement only, never proof of text/footer/composited completeness",
                "issue_observation": issueObservation, "inspection_observation": commandObservation,
                "selectable_native_strings": all.compactMap { $0 as? NSTextView }
                    .filter { $0.accessibilityIdentifier() != "operation.plan.document" }.map { String($0.string.prefix(2048)) },
                "observed_status_fragments": [text(status, "accessibilityLabel"), text(status, "accessibilityTitle"), text(status, "accessibilityValue")],
                "native_document_sha256": hash(Data(actualDocument.utf8)), "native_document_utf8_bytes": actualDocument.utf8.count,
                "png_sha256": hash(png), "footer_frames": zip(ids, frames).map { ["id": $0.0, "frame": rectJSON($0.1)] as [String: Any] },
                "source_wire": prepared.wires.map { ["sha256": hash(Data($0.utf8)), "utf8_bytes": $0.utf8.count] as [String: Any] },
                "actual_runner_arguments": prepared.fake.calls,
                "claim": "Synthetic offscreen cacheDisplay only; not compositor, owner state or live availability acceptance"]
            try JSONSerialization.data(withJSONObject: metadata, options: [.prettyPrinted, .sortedKeys])
                .write(to: directory.appendingPathComponent(stem + ".json"), options: .withoutOverwriting)
        }
        print("operation-plan-captures \(directory.path)")
    }

    func testPreviewDeferredDocumentAtNarrowAndWideSizes() throws { try capture(.previewDeferred) }
    func testSavedDraftUsesFreshIDAtNarrowAndWideSizes() throws { try capture(.saved) }
    func testUnknownSaveShowsInspectionWithoutRetryAtNarrowAndWideSizes() throws { try capture(.unknown) }
    func testGoErrorCauseStaysVisibleAtNarrowAndWideSizes() throws { try capture(.failure) }
}
