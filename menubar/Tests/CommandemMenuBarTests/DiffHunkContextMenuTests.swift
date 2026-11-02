import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Candidate-only UI carrier controls. Injected effects are not Git execution
/// or a ready HunkStagingView/model mount. The canonical production stage
/// function is unchanged; its existing identity helpers are exercised below.
@MainActor
final class DiffHunkContextMenuTests: XCTestCase {
    private typealias Fixture = DiffHunkContextMenuFixture

    private func root(_ document: NSAttributedString, owner: NSObject,
                      built: @escaping () -> Void = {},
                      perform: @escaping (DiffDoc.HunkContextTarget, DiffDoc.HunkContextAction) -> Void) -> AnyView {
        let configuration = PaneTextDocument.ContextMenuConfiguration(
            identity: AnyHashable(ObjectIdentifier(owner)), attribute: DiffDoc.hunkContextAttribute) { value in
                built()
                guard let target = value as? DiffDoc.HunkContextTarget else { return nil }
                return DiffDoc.hunkContextMenu(target, available: true) { action in perform(target, action) }
            }
        return AnyView(PaneTextDocument(text: document, identifier: "diff.hunk.candidate",
                                       contextMenuConfiguration: configuration).frame(width: 640, height: 300))
    }
    private func action(_ id: String, in menu: NSMenu) throws -> NSMenuItem {
        try XCTUnwrap(menu.items.first { $0.identifier?.rawValue == id },
                      "candidate actual native consumer must present the prepared hunk action")
    }
    private func settle(_ host: NSHostingView<AnyView>) {
        host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.1))
    }
    private func identity(staged: Bool, query: String = "second") -> DiffPaneFind.PresentationIdentity {
        .init(mode: staged ? .staged : .worktree, loadedMode: staged ? .staged : .worktree,
              loading: false, display: "synthetic-redacted-source", raw: "synthetic-raw-source",
              query: query, lens: [], untracked: ["second-untracked.txt"])
    }

    func testTypedTargetsKeepFilteredOriginalAndOmitUnadmittedContent() throws {
        for staged in [false, true] {
            let fixture = Fixture.render(staged: staged)
            let range = try Fixture.healthyRendered(fixture)
            let target = try XCTUnwrap(fixture.document.text.attribute(DiffDoc.hunkContextAttribute,
                at: range.location, effectiveRange: nil) as? DiffDoc.HunkContextTarget)
            XCTAssertEqual(target.index, 0)
            XCTAssertEqual(target.staged, staged)
            XCTAssertEqual(fixture.selection.patch(at: target.index)?.patch, fixture.originalRaw[1].patch)
            XCTAssertNotEqual(fixture.selection.patch(at: target.index)?.patch, fixture.originalRaw[0].patch)
            let untracked = (fixture.document.text.string as NSString).range(of: "second-untracked.txt")
            XCTAssertNotEqual(untracked.location, NSNotFound)
            XCTAssertNil(fixture.document.text.attribute(DiffDoc.hunkContextAttribute,
                at: untracked.location, effectiveRange: nil))
            let refused = Fixture.render(staged: staged, aligned: false)
            let refusedRange = try Fixture.healthyRendered(refused)
            XCTAssertNil(refused.document.text.attribute(DiffDoc.hunkContextAttribute,
                at: refusedRange.location, effectiveRange: nil))
        }
    }

    func testActualNativeBodyMenuUsesCapturedDirectionAndRawTargetWithoutConstructionEffect() throws {
        for staged in [false, true] {
            let fixture = Fixture.render(staged: staged)
            let captured = identity(staged: staged)
            var current = captured
            var effects: [(String, Bool)] = []
            var builds = 0
            let owner = NSObject()
            let content = root(fixture.document.text, owner: owner, built: { builds += 1 }) { target, action in
                guard action != .discard else { return }
                guard let reverse = captured.reverse(current: current),
                      let raw = fixture.selection.patch(at: target.index) else { return }
                effects.append((raw.patch, reverse))
            }
            try Fixture.withHost(content) { _, text in
                XCTAssertTrue(effects.isEmpty)
                XCTAssertEqual(builds, 0, "mount/update must not construct the native context menu")
                let menu = try Fixture.menu(text)
                try Fixture.nativeSelectedCopy(text, expectedBody: fixture.document.text.string,
                forbiddenRawPatches: fixture.originalRaw.map { $0.patch })
                try Fixture.healthy(builds > 0, "actual native request must reach the opt-in provider")
                XCTAssertTrue(effects.isEmpty, "real native construction must not select a hunk")
                try FileHandle.standardOutput.write(contentsOf: Data(("DIFF_HUNK_CANDIDATE_BEFORE_ACTION_LOOKUP schema=1 staged=\(staged) providerBuilds=\(builds) healthySameMenu=true effects=0" + "\n").utf8))
                let item = try action(staged ? "diff.hunk.unstage" : "diff.hunk.stage", in: menu)
                XCTAssertEqual(item.title, staged ? "Unstage hunk" : "Stage hunk")
                XCTAssertEqual(menu.items.filter { $0.identifier?.rawValue.hasPrefix("diff.hunk.") == true }.count, staged ? 1 : 2)
                try Fixture.invoke(item)
                XCTAssertEqual(effects.map { $0.0 }, [fixture.originalRaw[1].patch])
                XCTAssertEqual(effects.map { $0.1 }, [staged])
                // Same native carrier/installation, but original owner proof is stale.
                current = identity(staged: staged, query: "first")
                try Fixture.invoke(item)
                XCTAssertEqual(effects.count, 1, "retained target must not consult a replacement current index")
                let before = text.string
                let window = try XCTUnwrap(text.window)
                let padding = NSPoint(x: text.bounds.maxX - 1, y: text.bounds.minY + 1)
                try Fixture.healthy(padding.y < text.textContainerOrigin.y,
                                    "outside opposite must be demonstrably above every container glyph")
                let point = text.convert(padding, to: nil)
                let event = try XCTUnwrap(NSEvent.mouseEvent(with: .rightMouseDown, location: point,
                    modifierFlags: [], timestamp: 0, windowNumber: window.windowNumber, context: nil,
                    eventNumber: 2, clickCount: 1, pressure: 1))
                let outside = try XCTUnwrap(text.menu(for: event), "INSTRUMENT_INVALID: outside native menu required")
                XCTAssertFalse(outside.items.contains { $0.identifier?.rawValue.hasPrefix("diff.hunk.") == true })
                XCTAssertEqual(text.string, before)
                // Native padding selection is deliberately not specified here.
            }
        }
    }

    func testSameBodyOwnerReplacementAndProviderWithdrawalRefuseRetainedMenu() throws {
        let fixture = Fixture.render()
        let first = NSObject(), second = NSObject()
        var oldEffects = 0, newEffects = 0
        try Fixture.withHost(root(fixture.document.text, owner: first) { _, _ in oldEffects += 1 }) { host, text in
            let old = try action("diff.hunk.stage", in: Fixture.menu(text))
            host.rootView = root(fixture.document.text, owner: second) { _, _ in newEffects += 1 }
            settle(host)
            XCTAssertTrue(Fixture.native(in: host) === text)
            let fresh = try action("diff.hunk.stage", in: Fixture.menu(text))
            try Fixture.invoke(old)
            XCTAssertEqual(oldEffects, 0)
            XCTAssertEqual(newEffects, 0, "old selection must not retarget the fresh callback")
            try Fixture.invoke(fresh)
            XCTAssertEqual(newEffects, 1)
            host.rootView = AnyView(PaneTextDocument(text: fixture.document.text,
                identifier: "diff.hunk.withdrawn").frame(width: 640, height: 300))
            settle(host)
            XCTAssertTrue(Fixture.native(in: host) === text)
            try Fixture.invoke(fresh)
            XCTAssertEqual(newEffects, 1)
            let withdrawn = try Fixture.menu(text)
            XCTAssertFalse(withdrawn.items.contains { $0.identifier?.rawValue.hasPrefix("diff.hunk.") == true })
        }
    }

    func testProtocolDismantleRetiresRetainedMenuWhileActualCarrierStillHasWindow() throws {
        let fixture = Fixture.render()
        let owner = NSObject()
        var effects = 0
        try Fixture.withHost(root(fixture.document.text, owner: owner) { _, _ in effects += 1 }) { _, text in
            let item = try action("diff.hunk.stage", in: Fixture.menu(text))
            try Fixture.invoke(item)
            XCTAssertEqual(effects, 1, "healthy opposite must actually reach the injected owner")
            let coordinator = try XCTUnwrap(text.delegate as? PaneTextDocument.Coordinator)
            let scroll = try XCTUnwrap(text.enclosingScrollView)
            // Direct real protocol hook isolates retirement from window detachment.
            PaneTextDocument.dismantleNSView(scroll, coordinator: coordinator)
            XCTAssertNotNil(text.window)
            try Fixture.invoke(item)
            XCTAssertEqual(effects, 1)
            let retired = try Fixture.menu(text)
            XCTAssertFalse(retired.items.contains { $0.identifier?.rawValue.hasPrefix("diff.hunk.") == true })
        }
    }
}
