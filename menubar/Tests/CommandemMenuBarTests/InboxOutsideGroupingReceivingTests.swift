import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class InboxOutsideGroupingReceivingTests: XCTestCase {
    private enum Admission: Error { case nativeFieldMissing }
    private let expectedDocument = """
    Outside this sidebar scope
    Bravo: Choose the next task
    Bravo: Review the reservation change

    Project not in your list
    Gone: A saved item names a missing project
    Orphan-workbench: Review the workbench change
    """

    private func withModel(_ body: (CommandemModel, NeedsYouProjectProjection) async throws -> Void) async throws {
        let suite = "inbox-outside-grouping-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previousDefaults = TestPrefsOverride.active
        let previousProjects = TranscriptDoc.knownProjectNames
        TestPrefsOverride.active = defaults
        defer {
            TranscriptDoc.knownProjectNames = previousProjects
            TestPrefsOverride.active = previousDefaults
            defaults.removePersistentDomain(forName: suite)
        }
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
                                   synchronizeManifestPreferences: false)
        let projects: [[String: Any]] = [
            ["name": "Alpha", "working_dir": "/fixture/Alpha"],
            ["name": "Bravo", "working_dir": "/fixture/Bravo"],
            ["name": "Orphan-workbench", "working_dir": "/fixture/worktrees/Orphan-workbench", "tags": ["agent-worktree"]],
        ]
        let data = try JSONSerialization.data(withJSONObject: ["event": "snapshot", "stale": false, "projects": projects])
        CommandemStream(model: model, diagnosticsSink: { _ in }).handle(line: data)
        model.needsYouStore.source = .next([
            .init(id: "group:a", source: "fixture", kind: "attention", project: "Alpha", reason: "Check the local fixture"),
            .init(id: "group:b1", source: "fixture", kind: "attention", project: "Bravo", reason: "Choose the next task"),
            .init(id: "group:b2", source: "fixture", kind: "attention", project: "Bravo", reason: "Review the reservation change"),
            .init(id: "group:gone", source: "fixture", kind: "attention", project: "Gone", reason: "A saved item names a missing project"),
            .init(id: "group:orphan", source: "fixture", kind: "attention", project: "Orphan-workbench", reason: "Review the workbench change"),
        ], failed: [], muted: 0, otherWorkspaces: 0)
        let projection = model.needsYouProjectProjection(visibleProjects: model.projects.filter { $0.name == "Alpha" })
        guard model.projects.count == 3, model.needsYouBadgeCount == 5, projection.rawItemCount == 5,
              projection.inboxOnlyItems.map(\.absence) == [.outsideScope, .outsideScope, .projectUnavailable, .workbenchBaseUnavailable] else {
            return XCTFail("INSTRUMENT_INVALID: actual stream/raw-five source must deliver all three absence cases")
        }
        try await body(model, projection)
    }

    func testActualDisclosureGroupsScopeAndUnavailableItemsWithoutRepeatedExplanations() async throws {
        try await withModel { model, projection in
            let before = model.needsYou
            let disclosure = NeedsYouInboxOnlyDisclosure(items: projection.inboxOnlyItems)
            let groups = disclosure.groups
            XCTAssertEqual(groups.map(\.heading), ["Outside this sidebar scope", "Project not in your list"])
            XCTAssertEqual(groups.map { $0.items.map(\.id) }, [["group:b1", "group:b2"], ["group:gone", "group:orphan"]])
            XCTAssertEqual(disclosure.document.string, self.expectedDocument,
                           "actual renderer document groups once, with project/reason and no repeated per-row parentheticals")
            XCTAssertEqual(groups.flatMap(\.items), projection.inboxOnlyItems)
            XCTAssertEqual(model.needsYou, before)
            XCTAssertEqual(model.needsYouBadgeCount, 5)
            XCTAssertTrue(projection.inboxOnlyItems.allSatisfy { $0.line.contains(" (") },
                          "full original absence explanations remain available for detail/tooltip consumers")
        }
    }

    private func fields(_ root: NSView) -> [NSTextField] {
        var result: [NSTextField] = []
        func visit(_ view: NSView) {
            if let field = view as? NSTextField,
               field.identifier?.rawValue == "inbox.outside-projects.items" { result.append(field) }
            for child in view.subviews { visit(child) }
        }
        visit(root)
        return result
    }

    func testActualInboxUsesOneGroupedNativeFieldAndKeepsTheEmptyOpposite() async throws {
        _ = NSApplication.shared
        try await withModel { model, projection in
            let before = model.needsYou
            for dark in [false, true] {
                let host = NSHostingView(rootView: AnyView(
                    InboxView(model: model, preview: [], embedded: true, refreshOnMount: true,
                              inboxOnlyItems: projection.inboxOnlyItems)
                        .frame(width: 620, height: 460)
                        .environment(\.colorScheme, dark ? .dark : .light)))
                host.frame = NSRect(x: 0, y: 0, width: 620, height: 460)
                let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 620, height: 460),
                                      styleMask: .borderless, backing: .buffered, defer: false)
                window.isReleasedWhenClosed = false; window.animationBehavior = .none
                window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
                host.appearance = window.appearance; window.contentView = host; window.orderFront(nil)
                defer { host.rootView = AnyView(EmptyView()); window.orderOut(nil); window.contentView = nil; window.close() }
                let deadline = ContinuousClock.now.advanced(by: .seconds(3))
                var received: [NSTextField] = []
                while ContinuousClock.now < deadline {
                    host.layoutSubtreeIfNeeded(); window.displayIfNeeded()
                    received = self.fields(host).filter { $0.window === window && !$0.isHiddenOrHasHiddenAncestor && $0.frame.width > 0 && $0.frame.height > 0 }
                    if !received.isEmpty { break }
                    try await Task.sleep(for: .milliseconds(10))
                }
                guard !received.isEmpty else {
                    XCTFail("INSTRUMENT_INVALID: actual native disclosure did not mount old OR new grouped content")
                    throw Admission.nativeFieldMissing
                }
                XCTAssertEqual(received.count, 1, "grouped content remains one bounded native document")
                let field = try XCTUnwrap(received.first)
                XCTAssertEqual(field.stringValue, self.expectedDocument)
                XCTAssertEqual(field.toolTip, projection.inboxOnlyItems.map(\.line).joined(separator: "\n"))
                XCTAssertEqual(field.maximumNumberOfLines, 8, "both subheadings plus four outside rows fit within an explicit cap")
                XCTAssertLessThanOrEqual(field.frame.height, 128, "grouping must not introduce an unbounded native leaf")
                XCTAssertFalse(field.isEditable); XCTAssertTrue(field.isSelectable)
            }
            XCTAssertEqual(model.needsYou, before)
            XCTAssertEqual(model.needsYouBadgeCount, 5)
            model.needsYouStore.source = .next([], failed: [], muted: 0, otherWorkspaces: 0)
            let emptyProjection = model.needsYouProjectProjection(visibleProjects: model.projects)
            guard model.needsYou.isKnown, model.needsYouBadgeCount == 0, emptyProjection.inboxOnlyItems.isEmpty else {
                return XCTFail("INSTRUMENT_INVALID: true-empty opposite source must be delivered")
            }
            let empty = NeedsYouInboxOnlyDisclosure(items: emptyProjection.inboxOnlyItems)
            XCTAssertTrue(empty.groups.isEmpty); XCTAssertEqual(empty.document.string, "")
            let inbox = InboxView(model: model, preview: [], embedded: true, inboxOnlyItems: emptyProjection.inboxOnlyItems)
            XCTAssertEqual(inbox.emptyStatePresentation.title, "Review inbox is clear")
            XCTAssertEqual(inbox.emptyStatePresentation.symbol, "checkmark.circle")
        }
    }
}
