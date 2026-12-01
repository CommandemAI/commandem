import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class NeedsYouScopedProjectProjectionTests: XCTestCase {
    private func withModel(_ body: (CommandemModel, UserDefaults) async throws -> Void) async throws {
        let suite = "needsyou-scope-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        let previousKnownProjects = TranscriptDoc.knownProjectNames
        TestPrefsOverride.active = defaults
        defer {
            TranscriptDoc.knownProjectNames = previousKnownProjects
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suite)
        }
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
                                   synchronizeManifestPreferences: false)
        let rows: [[String: Any]] = [
            ["name":"Alpha", "working_dir":"/fixture/Alpha"],
            ["name":"Bravo", "working_dir":"/fixture/Bravo"],
            ["name":"Alpha-codex", "working_dir":"/fixture/worktrees/Alpha-codex", "tags":["agent-worktree"]],
            ["name":"QuietPinned", "working_dir":"/fixture/QuietPinned"],
        ]
        let data = try JSONSerialization.data(withJSONObject: ["event":"snapshot", "stale":false, "projects":rows])
        CommandemStream(model: model, diagnosticsSink: { _ in }).handle(line: data)
        guard model.projects.count == 4 else { return XCTFail("INSTRUMENT_INVALID: actual project snapshot was not delivered") }
        model.needsYouStore.source = .next([
            .init(id:"scope:a1", source:"fixture", kind:"attention", project:"Alpha", reason:"Alpha decision"),
            .init(id:"scope:a2", source:"fixture", kind:"stalled", project:"Alpha", reason:"Alpha session"),
            .init(id:"scope:b", source:"fixture", kind:"attention", project:"Bravo", reason:"Bravo decision"),
            .init(id:"scope:w", source:"fixture", kind:"attention", project:"Alpha-codex", reason:"Lane decision"),
            .init(id:"scope:g", source:"fixture", kind:"attention", project:"Gone", reason:"Gone decision"),
        ], failed: [], muted: 0, otherWorkspaces: 0)
        try await body(model, defaults)
    }

    func testScopeUsesOneBaseProjectCountWhileRawInboxAndBadgeStayFive() async throws {
        try await withModel { model, _ in
            let before = model.needsYou
            let scope = model.needsYouProjectProjection(visibleProjects: model.projects.filter { $0.name != "Alpha-codex" })
            XCTAssertEqual(scope.projects.map(\.name), ["Alpha", "Bravo"])
            XCTAssertEqual(scope.projectCount, scope.projects.count)
            XCTAssertEqual(scope.filterLabel, "Waiting on you (2)")
            XCTAssertEqual(scope.sidebarLine, "2 projects need you, 5 items (1 in Inbox only)")
            XCTAssertEqual(scope.inboxOnlyItems.map(\.project), ["Gone"])
            XCTAssertEqual(scope.rawItemCount, model.needsYouBadgeCount)
            XCTAssertEqual(model.needsYouBadgeCount, 5)
            XCTAssertEqual(model.needsYou, before, "projection must never delete or rewrite raw Inbox items")
        }
    }

    func testHiddenProjectItemsAreNamedInboxOnlyInsteadOfInflatingVisibleProjectCount() async throws {
        try await withModel { model, _ in
            let scope = model.needsYouProjectProjection(visibleProjects: model.projects.filter { $0.name == "Alpha" })
            XCTAssertEqual(scope.projects.map(\.name), ["Alpha"])
            XCTAssertEqual(scope.filterLabel, "Waiting on you (1)")
            XCTAssertEqual(scope.sidebarLine, "1 project needs you, 5 items (2 in Inbox only)")
            XCTAssertEqual(scope.inboxOnlyItems.map(\.project), ["Bravo", "Gone"])
            XCTAssertEqual(scope.inboxOnlyText, "Bravo: Bravo decision (Outside the current sidebar scope.)\nGone: Gone decision (Project is not available in the current project list.)")
            XCTAssertEqual(scope.rawItemCount, 5)
        }
    }

    func testUnregisteredOnlyItemsHaveZeroVisibleProjectsAndRemainInInbox() async throws {
        try await withModel { model, _ in
            model.needsYouStore.source = .next([
                .init(id:"gone:1", source:"fixture", kind:"attention", project:"Gone", reason:"First decision"),
                .init(id:"gone:2", source:"fixture", kind:"attention", project:"Gone", reason:"Second decision"),
            ], failed: [], muted: 0, otherWorkspaces: 0)
            let scope = model.needsYouProjectProjection(visibleProjects: model.projects)
            XCTAssertEqual(scope.projects.map(\.name), [])
            XCTAssertEqual(scope.filterLabel, "Waiting on you (0)")
            XCTAssertEqual(scope.sidebarLine, "0 projects here, 2 items in Inbox")
            XCTAssertEqual(scope.inboxOnlyItems.map(\.id), model.needsYou.items.map(\.id))
            XCTAssertEqual(model.needsYouBadgeCount, 2)
        }
    }

    func testSummaryWordingExplainsAllInboxMixedAndAllMappedItems() async throws {
        try await withModel { model, _ in
            let cases: [(names: [String], visible: Set<String>, expected: String, projects: Int, outside: Int)] = [
                (["Gone", "Gone", "Gone", "Gone", "Gone"], ["Alpha", "Bravo", "QuietPinned"],
                 "0 projects here, 5 items in Inbox", 0, 5),
                (["Alpha", "Alpha", "Bravo", "Gone", "Missing"], ["Alpha", "Bravo", "QuietPinned"],
                 "2 projects need you, 5 items (2 in Inbox only)", 2, 2),
                (["Alpha", "Alpha", "Bravo", "QuietPinned", "QuietPinned"], ["Alpha", "Bravo", "QuietPinned"],
                 "3 projects need you, 5 items", 3, 0),
            ]
            for (index, scenario) in cases.enumerated() {
                let items: [NextItemWire] = scenario.names.enumerated().map { offset, name in
                    .init(id: "summary:\(index):\(offset)", source: "fixture", kind: "attention",
                          project: name, reason: "Fixture decision")
                }
                model.needsYouStore.source = .next(items, failed: [], muted: 0, otherWorkspaces: 0)
                let before = model.needsYou
                let scope = model.needsYouProjectProjection(visibleProjects: model.projects.filter { scenario.visible.contains($0.name) })
                XCTAssertEqual(scope.projectCount, scenario.projects, "actual project partition must admit this wording case")
                XCTAssertEqual(scope.inboxOnlyItemCount, scenario.outside)
                XCTAssertEqual(scope.sidebarLine, scenario.expected)
                XCTAssertEqual(model.needsYou, before, "wording must not rewrite raw Inbox truth")
                XCTAssertEqual(model.needsYouBadgeCount, 5)
            }
        }
    }

    func testSummaryWordingUsesSingularItemsAndProjects() async throws {
        try await withModel { model, _ in
            let cases: [(names: [String], expected: String, projects: Int, outside: Int)] = [
                (["Gone"], "0 projects here, 1 item in Inbox", 0, 1),
                (["Alpha"], "1 project needs you, 1 item", 1, 0),
                (["Alpha", "Gone"], "1 project needs you, 2 items (1 in Inbox only)", 1, 1),
                (["Alpha", "Alpha"], "1 project needs you, 2 items", 1, 0),
            ]
            for (index, scenario) in cases.enumerated() {
                let items: [NextItemWire] = scenario.names.enumerated().map { offset, name in
                    .init(id: "summary-singular:\(index):\(offset)", source: "fixture", kind: "attention",
                          project: name, reason: "Fixture decision")
                }
                model.needsYouStore.source = .next(items, failed: [], muted: 0, otherWorkspaces: 0)
                let before = model.needsYou
                let scope = model.needsYouProjectProjection(visibleProjects: model.projects)
                XCTAssertEqual(scope.projectCount, scenario.projects)
                XCTAssertEqual(scope.inboxOnlyItemCount, scenario.outside)
                XCTAssertEqual(scope.sidebarLine, scenario.expected)
                XCTAssertEqual(model.needsYou, before)
                XCTAssertEqual(model.needsYouBadgeCount, scenario.names.count)
            }
        }
    }

    func testWaitingPinIsIncludedAndUnrelatedQuietPinDoesNotJoinTheNeedsProjection() async throws {
        try await withModel { model, defaults in
            defaults.set("Bravo\nQuietPinned", forKey: "commandem.pinnedProjects")
            let scope = model.needsYouProjectProjection(visibleProjects: model.projects)
            XCTAssertEqual(scope.projects.map(\.name), ["Alpha", "Bravo"])
            XCTAssertEqual(scope.projectCount, 2)
            XCTAssertEqual(scope.projects.filter { $0.name == "Bravo" }.count, 1)
            XCTAssertFalse(scope.projects.contains { $0.name == "QuietPinned" })
        }
    }

    func testUnknownDashPrefixedNameDoesNotImpersonateARegisteredWorkbench() async throws {
        try await withModel { model, _ in
            model.needsYouStore.source = .next([
                .init(id: "unknown:1", source: "fixture", kind: "attention", project: "Alpha-unregistered", reason: "Unknown decision"),
            ], failed: [], muted: 0, otherWorkspaces: 0)
            let scope = model.needsYouProjectProjection(visibleProjects: model.projects)
            XCTAssertTrue(scope.projects.isEmpty, "a name prefix alone is not proof of workbench ownership")
            XCTAssertEqual(scope.inboxOnlyItems.map(\.project), ["Alpha-unregistered"])
            XCTAssertEqual(scope.rawItemCount, 1)
        }
    }

    func testExistingExactLaneCacheFoldsKnownLaneWhileAnUnknownMapKeepsItInInbox() async throws {
        try await withModel { model, _ in
            // Normal stream snapshots omit lanes. The only extra evidence is
            // an already-cached exact lane-to-base row, never another probe.
            model.projects = model.projects.filter { $0.name != "Alpha-codex" }
            let known = model.needsYouProjectProjection(visibleProjects: model.projects,
                cachedWorkbenchParents: ["Alpha-codex": "Alpha", "Bravo": "Alpha"])
            XCTAssertEqual(known.projects.map(\.name), ["Alpha", "Bravo"],
                           "a current registered ordinary project wins over a stale extra map entry")
            XCTAssertEqual(known.inboxOnlyItems.map(\.project), ["Gone"])
            let unknown = model.needsYouProjectProjection(visibleProjects: model.projects,
                cachedWorkbenchParents: [:])
            XCTAssertEqual(unknown.projects.map(\.name), ["Alpha", "Bravo"])
            XCTAssertEqual(unknown.inboxOnlyItems.map(\.project), ["Alpha-codex", "Gone"])
            XCTAssertEqual(unknown.inboxOnlyItemCount, 2)
            XCTAssertEqual(model.needsYouBadgeCount, 5)
        }
    }

    func testActualInboxRendersTheUnmatchedProjectNameAndReasonReadOnly() async throws {
        try await withModel { model, _ in
            _ = NSApplication.shared
            let scope = model.needsYouProjectProjection(visibleProjects: model.projects.filter { $0.name != "Alpha-codex" })
            // Before the projection treatment the baseline has no outside rows;
            // still pass the ACTUAL raw unmatched item into the real Inbox so
            // its rendering control discriminates independently of partitioning.
            let gone = try XCTUnwrap(model.needsYou.items.first { $0.project == "Gone" })
            let host = NSHostingView(rootView: AnyView(InboxView(model: model, preview: [], embedded: true,
                refreshOnMount: false, inboxOnlyItems: [NeedsYouInboxOnlyItem(item: gone, absence: .projectUnavailable)]).frame(width: 580, height: 420)))
            let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 580, height: 420),
                styleMask: .borderless, backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false; window.animationBehavior = .none
            host.frame = NSRect(x: 0, y: 0, width: 580, height: 420)
            window.contentView = host; window.orderFront(nil)
            defer { host.rootView = AnyView(EmptyView()); window.orderOut(nil); window.contentView = nil; window.close() }
            host.layoutSubtreeIfNeeded(); window.displayIfNeeded()
            try await Task.sleep(for: .milliseconds(100))
            host.layoutSubtreeIfNeeded(); window.displayIfNeeded()
            @MainActor func fields(_ view: NSView) -> [NSTextField] {
                (view as? NSTextField).map { [$0] } ?? view.subviews.flatMap(fields)
            }
            let field = try XCTUnwrap(fields(host).first {
                $0.identifier?.rawValue == "inbox.outside-projects.items"
            }, "actual Inbox must paint the raw unmatched row, not merely route an Open Inbox button")
            XCTAssertEqual(field.stringValue, "Project not in your list\nGone: Gone decision")
            XCTAssertEqual(field.toolTip, "Gone: Gone decision (Project is not available in the current project list.)")
            XCTAssertGreaterThan(field.frame.width, 0); XCTAssertGreaterThan(field.frame.height, 0)
            XCTAssertFalse(field.isHidden); XCTAssertFalse(field.isEditable)
            XCTAssertEqual(field.maximumNumberOfLines, 8)
            XCTAssertEqual(model.needsYouBadgeCount, 5, "read-only disclosure has no dismissal/count authority")
            XCTAssertEqual(scope.rawItemCount, 5)
        }
    }

    func testActualWindowUsesTheSameProjectionForFilterLineRowsAndInboxPassthrough() throws {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("Sources/CommandemMenuBar")
        let window = try String(contentsOf: root.appendingPathComponent("CommandemWindow.swift"), encoding: .utf8)
        func slice(_ start: String, _ end: String) throws -> String {
            let a = try XCTUnwrap(window.range(of: start))
            let b = try XCTUnwrap(window.range(of: end, range: a.upperBound..<window.endIndex))
            return String(window[a.lowerBound..<b.lowerBound])
        }
        let menu = try slice("@ViewBuilder private var sidebarMenu", "@ViewBuilder private var sidebarNeedsYouLine")
        XCTAssertTrue(menu.contains("let needsProjection = sidebarNeedsYouProjection"))
        XCTAssertTrue(menu.contains("label: needsProjection.filterLabel"))
        XCTAssertTrue(menu.contains("compactLabel: BucketLabel.attention.long"))
        XCTAssertTrue(menu.contains("count: needsProjection.projectCount"))
        XCTAssertTrue(menu.contains("for (base, lanes) in workbenchLaneCache.lanes"))
        XCTAssertTrue(menu.contains("cachedWorkbenchParents: parents"))
        XCTAssertTrue(menu.contains("ambiguous.insert(name)"), "conflicting cached mappings must not guess a parent")
        let line = try slice("@ViewBuilder private var sidebarNeedsYouLine", "private var titlebarLeadingButtons")
        XCTAssertTrue(line.contains("let projection = sidebarNeedsYouProjection"))
        XCTAssertTrue(line.contains("projection.sidebarLine"))
        XCTAssertTrue(line.contains("Button(\"Open Inbox\") { openNeedsYou(.inbox) }"))
        let list = try slice("private var projectSidebarPanel", "// SIDEBAR layout-pass beacon")
        let needs = try XCTUnwrap(list.range(of: "if filter == .attention {"))
        let tags = try XCTUnwrap(list.range(of: "else if sidebarGroup == \"tags\""))
        XCTAssertLessThan(needs.lowerBound, tags.lowerBound)
        let filtered = String(list[needs.upperBound..<tags.lowerBound])
        XCTAssertTrue(filtered.contains("let waiting = waitingSidebarSection"))
        XCTAssertTrue(filtered.contains("ForEach(waiting.projects)"))
        let waiting = try slice("private var waitingSidebarSection", "private var statusSidebarSections")
        XCTAssertTrue(waiting.contains("arrange(sidebarNeedsYouProjection.projects, dropPinned: false)"))
        XCTAssertFalse(filtered.contains("smartGroupNames")); XCTAssertFalse(filtered.contains("pinned.contains"))
        XCTAssertFalse(filtered.contains("workbenchLaneRows"), "expanded child rows must not inflate the base-project list")
        let inbox = try slice("@ViewBuilder private var needsYouSuperPane", "@ViewBuilder private var weekSuperPane")
        XCTAssertTrue(inbox.contains("inboxOnlyItems: sidebarNeedsYouProjection.inboxOnlyItems"))
        let combined = try String(contentsOf: root.appendingPathComponent("NeedsYouView.swift"), encoding: .utf8)
        XCTAssertTrue(combined.contains("inboxOnlyItems: inboxOnlyItems"), "combined Inbox must preserve the actual scoped rows")
    }
    func testUnknownInboxItemCountIsNotPrintedFromAttentionFallbackRows() async throws {
        try await withModel { model, _ in
            let snapshot: [String: Any] = ["event": "snapshot", "stale": false,
                "projects": [["name": "Alpha", "working_dir": "/fixture/Alpha",
                               "bucket": AttentionBucket.attention.rawValue, "suggest": "Review the fixture change"]]]
            let data = try JSONSerialization.data(withJSONObject: snapshot)
            CommandemStream(model: model, diagnosticsSink: { _ in }).handle(line: data)
            model.needsYouStore.source = .loading
            guard model.attentionProjects.map(\.name) == ["Alpha"],
                  !model.needsYou.isKnown, model.needsYou.items.count == 1 else {
                return XCTFail("INSTRUMENT_INVALID: actual loading store must synthesize exactly one attention fallback row")
            }
            let legacyBadge = NeedsYouCount.badge(pendingApprovals: model.pendingApprovals.count,
                                                  reviewTotal: model.effectiveReviewTotal)
            guard legacyBadge == 0 else {
                return XCTFail("INSTRUMENT_INVALID: this fixture must have no known review/approval badge items")
            }
            XCTAssertEqual(model.needsYouBadgeCount, legacyBadge,
                           "do not change the existing unknown-source raw badge fallback")
            let projection = model.needsYouProjectProjection(visibleProjects: model.projects)
            XCTAssertEqual(projection.projects.map(\.name), ["Alpha"],
                           "unknown item count must not erase the existing project navigation fallback")
            XCTAssertEqual(projection.filterLabel, "Waiting on you (1)")
            XCTAssertNil(projection.sidebarLine,
                         "attention fallback is not a known global Inbox item total; wait for the real list before printing its item count")
            XCTAssertEqual(model.needsYou.items.count, 1, "do not delete raw fallback data to hide the mismatch")
        }
    }
    private enum InboxCopyAdmission: Error { case graphBound, stateNotPublished }

    /// Only the owned window's local AX tree: no app activation, global input,
    /// row action, collector or clearing call. Old OR new selected footer IMAGE
    /// admits the state; full copy still requires the separate actual raster proof.
    /// A single bounded read-only receipt at admission timeout. This does not
    /// feed readiness, widen the deadline, expose private @State or press UI.
    private func reportInboxCopyTimeout(host: NSView, window: NSWindow, outsideCount: Int) {
        func clipped(_ value: String?) -> String { String((value ?? "<nil>").prefix(256)) }
        var queue: [AnyObject] = [host], seen = Set<ObjectIdentifier>()
        var receipts: [[String: Any]] = [], progressCount = 0, observedText: [String] = []
        while !queue.isEmpty && seen.count < 2048 {
            let node = queue.removeFirst()
            guard seen.insert(ObjectIdentifier(node)).inserted else { continue }
            let label: String?, title: String?, identifier: String?, role: String, frame: String
            let rawValue: Any?
            if let a = node as? any NSAccessibilityProtocol {
                label = a.accessibilityLabel(); title = a.accessibilityTitle()
                identifier = a.accessibilityIdentifier(); role = a.accessibilityRole()?.rawValue ?? "<nil>"
                frame = NSStringFromRect(a.accessibilityFrame()); rawValue = a.accessibilityValue()
                queue += (a.accessibilityChildren() ?? []).map { $0 as AnyObject }
                queue += (a.accessibilityChildrenInNavigationOrder() ?? []).map { $0 as AnyObject }
            } else {
                label = node.accessibilityLabel?(); title = node.accessibilityTitle?()
                identifier = node.accessibilityIdentifier?(); role = node.accessibilityRole?()?.rawValue ?? "<nil>"
                if let rect: NSRect = node.accessibilityFrame?() { frame = NSStringFromRect(rect) }
                else { frame = "<unavailable>" }
                rawValue = (node as? NSObject)?.accessibilityAttributeValue(.value)
                queue += (node.accessibilityChildren?() ?? []).map { $0 as AnyObject }
                queue += (node.accessibilityChildrenInNavigationOrder?() ?? []).map { $0 as AnyObject }
            }
            let valueText: String
            switch rawValue {
            case let value as String: valueText = clipped(value)
            case let value as NSAttributedString: valueText = clipped(value.string)
            case let value as NSNumber: valueText = value.stringValue
            case nil: valueText = "<nil>"
            default: valueText = "<nontext>"
            }
            let strings = [clipped(label), clipped(title), valueText]
            observedText += strings
            if role == NSAccessibility.Role.progressIndicator.rawValue
                || strings.contains(where: { $0.contains("Gathering what needs you") }) { progressCount += 1 }
            if receipts.count < 64 {
                receipts.append(["class": String(reflecting: type(of: node)), "role": role,
                    "id": clipped(identifier), "label": clipped(label), "title": clipped(title),
                    "value_type": rawValue.map { String(reflecting: type(of: $0)) } ?? "nil",
                    "value_text": valueText, "frame": frame])
            }
        }
        let record: [String: Any] = [
            "outside_count": outsideCount, "preview": "explicit-empty", "refresh_on_mount": true,
            "deadline_seconds": 3, "nodes_seen": seen.count, "nodes_pending": queue.count,
            "receipt_truncated": seen.count > receipts.count, "graph_over_bound": !queue.isEmpty,
            "progress_evidence_count": progressCount,
            "old_clear_in_diagnostic_text": observedText.contains { $0.contains("Review inbox is clear") },
            "new_neutral_in_diagnostic_text": observedText.contains { $0.contains("Items outside your project list are shown above") },
            "loading_evidence_scope": "public AX progress/text only; private State/task delivery unobserved",
            "window": ["number": window.windowNumber, "visible": window.isVisible,
                "key": window.isKeyWindow, "main": window.isMainWindow, "miniaturized": window.isMiniaturized,
                "occlusion_raw": window.occlusionState.rawValue, "frame": NSStringFromRect(window.frame),
                "content_is_host": window.contentView === host, "views_need_display": window.viewsNeedDisplay],
            "host": ["class": String(reflecting: type(of: host)), "frame": NSStringFromRect(host.frame),
                "bounds": NSStringFromRect(host.bounds), "visible_rect": NSStringFromRect(host.visibleRect),
                "hidden": host.isHidden, "hidden_ancestor": host.isHiddenOrHasHiddenAncestor,
                "has_window": host.window != nil, "window_is_owned": host.window === window,
                "needs_layout": host.needsLayout, "needs_display": host.needsDisplay],
            "app": ["active": NSApp.isActive, "hidden": NSApp.isHidden, "running": NSApp.isRunning],
            "nodes": receipts,
        ]
        if let data = try? JSONSerialization.data(withJSONObject: record, options: [.sortedKeys]) {
            FileHandle.standardError.write(Data("INBOX_COPY_TIMEOUT ".utf8) + data + Data("\n".utf8))
        } else {
            FileHandle.standardError.write(Data("INBOX_COPY_TIMEOUT json_encode_failed=true\n".utf8))
        }
    }

    private func mountedInboxEmptyPresentation(model: CommandemModel,
                                              outside: [NeedsYouInboxOnlyItem]) async throws -> (text: String, images: Set<String>) {
        _ = NSApplication.shared
        let host = NSHostingView(rootView: AnyView(
            InboxView(model: model, preview: [], embedded: true, refreshOnMount: true,
                      inboxOnlyItems: outside)
                .frame(width: 620, height: 460)
                .environment(\.accessibilityEnabled, true)
                .accessibilityElement(children: .contain)))
        host.frame = NSRect(x: 0, y: 0, width: 620, height: 460)
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 620, height: 460),
                              styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.animationBehavior = .none
        window.contentView = host; window.orderFront(nil)
        defer { host.rootView = AnyView(EmptyView()); window.orderOut(nil); window.contentView = nil; window.close() }
        @MainActor func actualPresentation() throws -> (text: String, images: Set<String>) {
            var queue: [AnyObject] = [host], seen = Set<ObjectIdentifier>(), strings: [String] = []
            var imageCandidates: [(id: String, frame: NSRect)] = [], headerFrames: [NSRect] = []
            let ownedBounds = window.convertToScreen(host.convert(host.bounds, to: nil))
            while !queue.isEmpty && seen.count < 2048 {
                let node = queue.removeFirst()
                guard seen.insert(ObjectIdentifier(node)).inserted else { continue }
                if let a = node as? any NSAccessibilityProtocol {
                    strings += [a.accessibilityLabel(), a.accessibilityTitle(), a.accessibilityValue() as? String].compactMap { $0 }
                    queue += (a.accessibilityChildren() ?? []).map { $0 as AnyObject }
                    queue += (a.accessibilityChildrenInNavigationOrder() ?? []).map { $0 as AnyObject }
                } else {
                    strings += [node.accessibilityLabel?(), node.accessibilityTitle?()].compactMap { $0 }
                    if let legacy = node as? NSObject,
                       let value = legacy.accessibilityAttributeValue(.value) as? String {
                        strings.append(value)
                    }
                    queue += (node.accessibilityChildren?() ?? []).map { $0 as AnyObject }
                    queue += (node.accessibilityChildrenInNavigationOrder?() ?? []).map { $0 as AnyObject }
                }
                // Public AX descendants only, exact footer symbols, with real
                // nonzero frames inside this owned Inbox. No retained view-tree
                // or source-pinned/harness-state surrogate is consulted.
                let role: NSAccessibility.Role?, identifier: String?, frame: NSRect
                if let a = node as? any NSAccessibilityProtocol {
                    role = a.accessibilityRole(); identifier = a.accessibilityIdentifier(); frame = a.accessibilityFrame()
                } else {
                    role = node.accessibilityRole?(); identifier = node.accessibilityIdentifier?()
                    frame = node.accessibilityFrame?() ?? .zero
                }
                let ownedFrame = host.window === window && !host.isHiddenOrHasHiddenAncestor
                    && [frame.minX, frame.minY, frame.width, frame.height].allSatisfy({ $0.isFinite })
                    && frame.width > 0 && frame.height > 0
                    && ownedBounds.insetBy(dx: -0.5, dy: -0.5).contains(frame)
                if ownedFrame, role == .button, identifier == "arrow.clockwise" {
                    // Existing real embedded toolbar boundary, independently
                    // received in43; never use a header image as footer proof.
                    headerFrames.append(frame)
                }
                if ownedFrame, role == .image, let identifier,
                   ["checkmark.circle", "tray"].contains(identifier) {
                    imageCandidates.append((identifier, frame))
                }
                // SwiftUI static text nodes can implement the formal protocol
                // yet return nil there; use the same native attribute fallback
                // as the existing AgentSetupFirstChatCardTests receiver.
                if let legacy = node as? NSObject {
                    for attribute: NSAccessibility.Attribute in [.value, .description, .title] {
                        let value = legacy.accessibilityAttributeValue(attribute)
                        if let text = value as? String { strings.append(text) }
                        else if let text = value as? NSAttributedString { strings.append(text.string) }
                    }
                }
            }
            guard queue.isEmpty else {
                XCTFail("INSTRUMENT_INVALID: owned Inbox copy AX tree exceeded2048 identities")
                throw InboxCopyAdmission.graphBound
            }
            let imageIdentifiers: Set<String>
            if headerFrames.count == 1, let header = headerFrames.first {
                imageIdentifiers = Set(imageCandidates.filter { $0.frame.maxY <= header.minY + 0.5 }.map(\.id))
            } else { imageIdentifiers = [] }
            return (strings.joined(separator: "\n"), imageIdentifiers)
        }
        let end = ContinuousClock.now.advanced(by: .seconds(3))
        repeat {
            host.layoutSubtreeIfNeeded(); window.displayIfNeeded()
            let presentation = try actualPresentation()
            let displayedDocument = NeedsYouInboxOnlyDisclosure(items: outside).document.string
            // Foundation contains("") is false. A genuinely empty Inbox has
            // no disclosure to find; all nonempty groups must still be received.
            let disclosed = outside.isEmpty || presentation.text.contains(displayedDocument)
            if disclosed && (presentation.images.contains("checkmark.circle") || presentation.images.contains("tray")) {
                return presentation // State/image plus real disclosure; footer words are independently raster-checked.
            }
            try await Task.sleep(for: .milliseconds(10))
        } while ContinuousClock.now < end
        reportInboxCopyTimeout(host: host, window: window, outsideCount: outside.count)
        XCTFail("INSTRUMENT_INVALID: actual preview[] did not settle to an old OR new selected Inbox footer image")
        throw InboxCopyAdmission.stateNotPublished
    }

    func testActualInboxWithOutsidePendingItemsDoesNotClaimAllClear() async throws {
        try await withModel { model, _ in
            let projection = model.needsYouProjectProjection(visibleProjects: model.projects.filter { $0.name != "Alpha-codex" })
            guard projection.inboxOnlyItems.map(\.project) == ["Gone"], model.needsYouBadgeCount == 5 else {
                return XCTFail("INSTRUMENT_INVALID: real scoped projection must retain one unavailable named item and rawbadge5")
            }
            let before = model.needsYou
            let presentation = try await self.mountedInboxEmptyPresentation(model: model, outside: projection.inboxOnlyItems)
            XCTAssertTrue(presentation.text.contains("Project not in your list\nGone: Gone decision"), "the actual named read-only disclosure must be present under its group")
            XCTAssertTrue(presentation.images.contains("tray"), "pending raw Inbox items need the neutral actual footer image")
            XCTAssertFalse(presentation.images.contains("checkmark.circle"), "no all-clear icon over actual pending raw Inbox rows")
            // These symbols do NOT prove wording. The mandatory paired actual
            // raster check retains the old-clear→new-neutral copy requirement.
            XCTAssertEqual(model.needsYou, before, "rendering must not dismiss, review, clear or rewrite raw items")
            XCTAssertEqual(model.needsYouBadgeCount, 5)
        }
    }

    func testActualTrulyEmptyInboxRetainsItsExistingClearPresentation() async throws {
        try await withModel { model, _ in
            model.needsYouStore.source = .next([], failed: [], muted: 0, otherWorkspaces: 0)
            let projection = model.needsYouProjectProjection(visibleProjects: model.projects)
            guard projection.inboxOnlyItems.isEmpty, model.needsYouBadgeCount == 0 else {
                return XCTFail("INSTRUMENT_INVALID: healthy opposite must have no raw or review-preview items")
            }
            let before = model.needsYou
            let presentation = try await self.mountedInboxEmptyPresentation(model: model, outside: projection.inboxOnlyItems)
            XCTAssertTrue(presentation.images.contains("checkmark.circle"), "actual empty[] keeps the existing healthy clear icon")
            XCTAssertFalse(presentation.images.contains("tray"))
            // Full healthy/neutral copy remains a separate raster receiving proof.
            XCTAssertEqual(model.needsYou, before)
            XCTAssertEqual(model.needsYouBadgeCount, 0)
        }
    }

    /// Read the production getter on an ACTUAL InboxView with the same raw
    /// model/projection as its mounted sibling control. No fake policy or setter.
    func testActualInboxPresentationKeepsPendingOutsideItemsNeutral() async throws {
        try await withModel { model, _ in
            let before = model.needsYou
            let projection = model.needsYouProjectProjection(
                visibleProjects: model.projects.filter { $0.name != "Alpha-codex" })
            guard before.isKnown, before.itemCount == 5, model.needsYouBadgeCount == 5,
                  projection.inboxOnlyItems.map(\.project) == ["Gone"] else {
                return XCTFail("INSTRUMENT_INVALID: actual raw-five model and Gone outside projection must be delivered")
            }
            let inbox = InboxView(model: model, preview: [], embedded: true,
                                  refreshOnMount: false, inboxOnlyItems: projection.inboxOnlyItems)
            let presentation = inbox.emptyStatePresentation
            XCTAssertEqual(presentation.symbol, "tray", "pending original workflows must not acquire the healthy-clear checkmark")
            XCTAssertEqual(presentation.title, "Items outside your project list are shown above")
            XCTAssertEqual(presentation.detail, "They remain in their original workflows.")
            XCTAssertFalse(presentation.usesPositiveColor, "pending read-only items are not a success state")
            XCTAssertEqual(model.needsYou, before, "presentation cannot delete, dismiss or rewrite raw work")
            XCTAssertEqual(model.needsYouBadgeCount, 5)
            XCTAssertEqual(projection.inboxOnlyItems.first?.item, before.items.first { $0.project == "Gone" })
        }
    }

    func testActualInboxPresentationKeepsTheGenuinelyEmptyCopy() async throws {
        try await withModel { model, _ in
            model.needsYouStore.source = .next([], failed: [], muted: 0, otherWorkspaces: 0)
            let before = model.needsYou
            let projection = model.needsYouProjectProjection(visibleProjects: model.projects)
            guard before.isKnown, before.itemCount == 0, model.needsYouBadgeCount == 0,
                  projection.inboxOnlyItems.isEmpty else {
                return XCTFail("INSTRUMENT_INVALID: actual known-empty raw model and outside projection required")
            }
            let inbox = InboxView(model: model, preview: [], embedded: true,
                                  refreshOnMount: false, inboxOnlyItems: projection.inboxOnlyItems)
            let presentation = inbox.emptyStatePresentation
            XCTAssertEqual(presentation.symbol, "checkmark.circle")
            XCTAssertEqual(presentation.title, "Review inbox is clear")
            XCTAssertEqual(presentation.detail, "Approvals, agent plans, finished runs, and PRs land here.")
            XCTAssertTrue(presentation.usesPositiveColor)
            XCTAssertEqual(model.needsYou, before, "the healthy opposite cannot create or acknowledge work")
            XCTAssertEqual(model.needsYouBadgeCount, 0)
        }
    }
}
