import AppKit
import XCTest
@testable import CommandemMenuBar

/// Synthetic presentation/component fixtures only. No App, model, controller,
/// CLI, defaults, provider, clipboard, owner window or real input is involved.
@MainActor
final class ProjectDashboardDocumentTests: XCTestCase {
    private typealias Doc = ProjectDashboardDocument
    private func style() -> Doc.Style {
        Doc.Style(key: .init("synthetic-style-1"), body: .systemFont(ofSize: 13),
                  heading: .boldSystemFont(ofSize: 16), primary: .labelColor,
                  secondary: .secondaryLabelColor, warning: .systemOrange, link: .linkColor)
    }
    private func block(_ id: String, _ text: String, action: Doc.Action? = nil) -> Doc.Block {
        Doc.Block(id: .init(id), text: text, role: .body, action: action)
    }
    private func action(_ id: String = "read", enabled: Bool = true, reason: String? = nil) -> Doc.Action {
        Doc.Action(id: .init(id), title: id, enabled: enabled, unavailableReason: reason)
    }
    private func input(_ publication: String, project: String = "synthetic-project-A",
                       blocks: [Doc.Block]) -> Doc.Input {
        Doc.Input(project: .init(project), publication: .init(publication),
                  sections: [Doc.SectionInput(section: .tracker, blocks: blocks)])
    }
    private final class Window: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
    }
    @MainActor
    private final class Mount {
        let coordinator = Doc.Coordinator()
        let scroll: Doc.ScrollView
        let window: Window
        private(set) var calls: [Doc.Invocation] = []
        private(set) var findCalls = 0
        private(set) var closed = false
        var view: Doc.TextView { scroll.documentView as! Doc.TextView }
        init(width: CGFloat = 360, height: CGFloat = 240) {
            _ = NSApplication.shared
            scroll = Doc.makeNative(coordinator: coordinator)
            window = Window(contentRect: NSRect(x: -10000, y: -10000, width: width, height: height),
                            styleMask: [.titled], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.animationBehavior = .none
            window.contentView = scroll
            scroll.frame = NSRect(x: 0, y: 0, width: width, height: height)
            scroll.layoutSubtreeIfNeeded()
        }
        func update(_ input: Doc.Input, style: Doc.Style) {
            coordinator.update(input, style: style, in: scroll,
                               onAction: { [weak self] in self?.calls.append($0) },
                               onFind: { [weak self] in self?.findCalls += 1 })
            scroll.layoutSubtreeIfNeeded()
        }
        func resize(width: CGFloat) {
            scroll.setFrameSize(NSSize(width: width, height: scroll.frame.height))
            scroll.layoutSubtreeIfNeeded()
            coordinator.resizeIfNeeded(scroll)
        }
        func close() {
            guard !closed else { return }
            closed = true
            coordinator.retire(scroll)
            // Close only this exact captured, never-key/never-main hidden window.
            // A foreign content/window replacement makes the fixture invalid.
            guard window.contentView === scroll, !window.isKeyWindow,
                  !window.isMainWindow, !window.isVisible else {
                XCTFail("INSTRUMENT_INVALID: owned hidden-window identity changed"); return
            }
            window.contentView = nil
            window.close()
            // Mount retains the captured window through close; ARC releases it when
            // this fixture leaves scope. No view.window/NSApp window lookup is used.
        }
    }
    private func firstRoute(_ mount: Mount) throws -> URL {
        try XCTUnwrap(mount.coordinator.rendered?.routes.keys.first)
    }
    private func range(_ text: String, in mount: Mount) throws -> NSRange {
        let range = (mount.view.string as NSString).range(of: text)
        XCTAssertNotEqual(range.location, NSNotFound)
        guard range.location != NSNotFound else { throw NSError(domain: "SyntheticMissingText", code: 1) }
        return range
    }

    func testBoundsOrderUnknownsAndDisabledUnresolvedActions() throws {
        let large = "Model: Unknown; Account: Unknown; Account slots: Unknown; Source: Unknown\n"
            + "Current task not reported\nLast completed task not reported\n"
            + String(repeating: "e\u{301}", count: 100_000)
        let sections = Doc.Section.allCases.reversed().map { section in
            Doc.SectionInput(section: section, blocks: (0..<(section.limit + 2)).map { index in
                let route: Doc.Action? = section == .needsYou && index == 0 ? action()
                    : section == .tracker && index < 2
                    ? action(index == 0 ? "Steer" : "Stop", enabled: false, reason: "Exact target not supplied") : nil
                return block("synthetic-\(section.rawValue)-\(index)", large, action: route)
            })
        }
        let value = Doc.Input(project: .init("synthetic-project"), publication: .init("snapshot-1"), sections: sections)
        let rendered = Doc.render(value, style: style())
        XCTAssertLessThanOrEqual(rendered.text.string.utf8.count, Doc.documentByteLimit)
        XCTAssertEqual(rendered.ranges.count, 25) // needsYou limit 3 to 5: three items, subtitle, overflow line
        XCTAssertEqual(rendered.omittedBlocks, 10)
        XCTAssertEqual(rendered.routes.count, 1, "Healthy explicit read route must survive disabled opponents")
        XCTAssertTrue(rendered.text.string.contains("Steer · Unavailable: Exact target not supplied"))
        XCTAssertTrue(rendered.text.string.contains("Stop · Unavailable: Exact target not supplied"))
        XCTAssertFalse(rendered.routes.values.contains { $0.action == .init("Steer") || $0.action == .init("Stop") })
        for unknown in ["Model: Unknown", "Account: Unknown", "Account slots: Unknown", "Source: Unknown"] {
            XCTAssertTrue(rendered.text.string.contains(unknown))
        }
        let locations = Doc.Section.allCases.map { (rendered.text.string as NSString).range(of: $0.title + "\n").location }
        XCTAssertEqual(locations, locations.sorted())
        XCTAssertFalse(rendered.text.string.unicodeScalars.contains { $0.value == 0xFFFD })
        let omitted = Doc.render(Doc.Input(project: value.project, publication: .init("missing"), sections: []), style: style())
        XCTAssertTrue(omitted.text.string.contains("Presentation not supplied"))
        XCTAssertTrue(omitted.routes.isEmpty)
    }

    func testStableBlockAndRouteIdentitySurvivesReorderAndRejectsOldPublication() throws {
        let mount = Mount(); defer { mount.close() }
        let target = block("synthetic-stable-block", "Readable target", action: action())
        mount.update(input("one", blocks: [target]), style: style())
        let oldURL = try firstRoute(mount)
        let old = try XCTUnwrap(mount.coordinator.actionHandler(for: oldURL))
        old(); XCTAssertEqual(mount.calls.count, 1)
        mount.update(input("two", blocks: [block("synthetic-prefix", "Prefix"), target]), style: style())
        old(); XCTAssertEqual(mount.calls.count, 1)
        XCTAssertNil(mount.coordinator.actionHandler(for: oldURL), "Old attributed link must not resolve through a newer current map")
        let currentURL = try firstRoute(mount)
        XCTAssertNotEqual(oldURL, currentURL, "Publication provenance must be present in the link payload")
        XCTAssertNotNil(mount.coordinator.rendered?.ranges[.init(section: .tracker, supplied: .init("synthetic-stable-block"))])
        let currentActionRange = try range("read", in: mount)
        XCTAssertTrue(mount.coordinator.textView(mount.view, clickedOnLink: oldURL, at: currentActionRange.location))
        XCTAssertEqual(mount.calls.count, 1, "Old attributed event cannot retarget the current action")
        XCTAssertTrue(mount.coordinator.textView(mount.view, clickedOnLink: currentURL, at: currentActionRange.location))
        XCTAssertEqual(mount.calls.last?.publication, .init("two"))
        XCTAssertEqual(mount.calls.count, 2)
        mount.update(input("ambiguous", blocks: [target, target,
            block("", "Missing supplied block identity", action: action())]), style: style())
        XCTAssertTrue(try XCTUnwrap(mount.coordinator.rendered).routes.isEmpty)
        XCTAssertTrue(mount.view.string.contains("Readable target"), "Ambiguity refuses routing without hiding supplied text")
        XCTAssertTrue(mount.view.string.contains("Unavailable"))
    }

    func testUTF16SelectionAndFindPinsSurviveSameProjectInsertion() throws {
        let mount = Mount(); defer { mount.close() }
        let stable = block("synthetic-selected", "🙂 e\u{301} needle selected bytes")
        mount.update(input("one", blocks: [stable]), style: style())
        mount.coordinator.find("needle", in: mount.scroll)
        XCTAssertNotNil(mount.coordinator.activeFind)
        let selection = try range("selected bytes", in: mount)
        mount.view.setSelectedRange(selection)
        mount.update(input("two", blocks: [block("synthetic-prefix", "🙂 é earlier"), stable]), style: style())
        XCTAssertEqual((mount.view.string as NSString).substring(with: mount.view.selectedRange()), "selected bytes")
        XCTAssertNotNil(mount.coordinator.activeFind)
        XCTAssertEqual(mount.coordinator.findRanges.count, 1)
        let retained = mount.view.selectedRange()
        mount.update(input("two", blocks: [stable]), style: style()) // Same equality token: cached publication remains installed.
        XCTAssertEqual(mount.view.selectedRange(), retained)
        mount.update(input("removed", blocks: [block("synthetic-other", "needle unrelated selected bytes")]), style: style())
        XCTAssertEqual(mount.view.selectedRange().length, 0)
        XCTAssertNil(mount.coordinator.activeFind, "A removed semantic pin must not become the other block's same-looking match")
    }

    func testReadingAnchorSurvivesPrependAndResizeWithoutForcingTop() throws {
        let mount = Mount(width: 360, height: 180); defer { mount.close() }
        let blocks = (0..<7).map { index in
            block("synthetic-long-\(index)", "Block \(index) " + String(repeating: "wrapped evidence text ", count: 55))
        }
        mount.update(input("one", blocks: blocks), style: style())
        let lower = try range("Block 3", in: mount)
        mount.view.scrollRangeToVisible(lower)
        let before = try XCTUnwrap(mount.coordinator.captureAnchor(in: mount.scroll))
        XCTAssertGreaterThan(mount.scroll.contentView.bounds.minY, 0, "Treatment must be a real nonzero clip origin")
        mount.update(input("two", blocks: [block("synthetic-new", String(repeating: "New activity ", count: 40))] + blocks), style: style())
        let after = try XCTUnwrap(mount.coordinator.captureAnchor(in: mount.scroll))
        XCTAssertEqual(after.block, before.block)
        XCTAssertEqual(after.offset, before.offset, accuracy: 2)
        // The intentional top-reset opponent must discriminate from retention.
        mount.scroll.contentView.scroll(to: .zero)
        mount.scroll.reflectScrolledClipView(mount.scroll.contentView)
        let reset = try XCTUnwrap(mount.coordinator.captureAnchor(in: mount.scroll))
        XCTAssertNotEqual(reset.block, before.block)
        mount.view.scrollRangeToVisible(try range("Block 3", in: mount))
        let beforeResize = try XCTUnwrap(mount.coordinator.captureAnchor(in: mount.scroll))
        mount.resize(width: 960)
        let wide = try XCTUnwrap(mount.coordinator.captureAnchor(in: mount.scroll))
        XCTAssertEqual(wide.block, beforeResize.block)
        XCTAssertEqual(wide.offset, beforeResize.offset, accuracy: 2)
        let end = try range("Block 6", in: mount)
        mount.view.scrollRangeToVisible(end)
        XCTAssertGreaterThan(mount.scroll.contentView.bounds.minY, 0)
        XCTAssertLessThanOrEqual(mount.scroll.contentView.bounds.maxY, mount.view.bounds.height + 2)
    }

    func testRetiredMountRejectsProjectSwitchABAAndDismantledCallbacks() throws {
        let mount = Mount(); defer { mount.close() }
        let target = block("synthetic-stable", "Target", action: action())
        mount.update(input("one", blocks: [target]), style: style())
        let url = try firstRoute(mount)
        let old = try XCTUnwrap(mount.coordinator.actionHandler(for: url))
        mount.update(input("one", project: "synthetic-project-B", blocks: [target]), style: style())
        old(); XCTAssertTrue(mount.calls.isEmpty)
        mount.update(input("one", blocks: [target]), style: style())
        old(); XCTAssertTrue(mount.calls.isEmpty)
        XCTAssertNil(mount.coordinator.actionHandler(for: url), "ABA must not revalidate an old attributed URL")
        let fresh = try XCTUnwrap(mount.coordinator.actionHandler(for: try firstRoute(mount)))
        fresh(); XCTAssertEqual(mount.calls.count, 1)
        mount.coordinator.retire(mount.scroll)
        fresh(); old(); XCTAssertEqual(mount.calls.count, 1)
        XCTAssertNil(mount.coordinator.rendered)
        XCTAssertNil(mount.view.delegate)
        XCTAssertNil(mount.view.localFind)
        mount.update(input("after-retire", blocks: [target]), style: style())
        XCTAssertNil(mount.coordinator.rendered)
        let successor = Mount(); defer { successor.close() }
        successor.update(input("one", blocks: [target]), style: style())
        XCTAssertNil(successor.coordinator.actionHandler(for: url), "A new mount must refuse the old mount URL even with identical supplied keys")
    }

    func testSingleNativeDocumentSupportsLocalFindAndOwnedCleanup() throws {
        weak var weakWindow: NSWindow?
        weak var weakScroll: NSScrollView?
        autoreleasepool {
            let mount = Mount()
            weakWindow = mount.window; weakScroll = mount.scroll
            mount.update(input("one", blocks: [block("synthetic-full-bytes", "🙂 full selectable displayed bytes", action: action())]), style: style())
            XCTAssertTrue(mount.scroll.documentView === mount.view)
            XCTAssertTrue(mount.view.enclosingScrollView === mount.scroll)
            XCTAssertTrue(mount.view.isSelectable); XCTAssertFalse(mount.view.isEditable)
            XCTAssertEqual(mount.view.accessibilityIdentifier(), "project.dashboard.document")
            XCTAssertEqual(mount.scroll.accessibilityIdentifier(), "project.dashboard.scroll")
            XCTAssertTrue(mount.view.string.utf8.elementsEqual(mount.coordinator.rendered!.text.string.utf8))
            mount.view.performFindPanelAction(nil)
            XCTAssertEqual(mount.findCalls, 1, "Local selector is the delivered treatment; no shared Find pasteboard")
            XCTAssertFalse(mount.window.isVisible); XCTAssertFalse(mount.window.isKeyWindow)
            mount.close()
            XCTAssertNil(mount.window.contentView)
        }
        XCTAssertNil(weakScroll, "Owned document/scroll must release after coordinator retirement")
        XCTAssertNil(weakWindow, "Owned captured hidden window must release after explicit close and fixture lifetime")
        // This method does not claim native keyboard-link/AX action delivery. Those
        // need a separately admitted exact-owned native event/AX sample, not metadata.
    }
}
