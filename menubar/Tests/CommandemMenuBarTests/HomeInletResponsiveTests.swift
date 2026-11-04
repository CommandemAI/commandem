import XCTest
import SwiftUI
import AppKit
@testable import CommandemMenuBar

@MainActor
final class HomeInletResponsiveTests: XCTestCase {
    private final class Inputs: ObservableObject {
        @Published var mode: HomeCommandBar.Mode = .command
        @Published var scope: HomeCommandBar.Scope = .pinned
        @Published var workers = 5
        @Published var draft = "synthetic draft, retained on resize"
    }

    private struct BindingHost: View {
        @ObservedObject var inputs: Inputs
        var wrongSelection = false
        var droppedDraft = false
        var body: some View {
            VStack(alignment: .leading, spacing: 8) {
                HomeInletModePicker(selection: wrongSelection ? .constant(.goal) : $inputs.mode)
                HomeInletResponsiveRow(spacing: 8) {
                    Picker("Scope", selection: $inputs.scope) {
                        ForEach(HomeCommandBar.Scope.allCases) { Text($0.rawValue).tag($0) }
                    }.pickerStyle(.segmented).labelsHidden().fixedSize()
                    Stepper("Workers: \(inputs.workers)", value: $inputs.workers, in: 1...16).fixedSize()
                }
                TextField("Draft", text: droppedDraft ? .constant("") : $inputs.draft)
                    .textFieldStyle(.roundedBorder)
            }.padding(20).frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        }
    }

    private struct Observation {
        let mode: String?
        let scope: String?
        let draft: String?
        let segmentedModes: NSSegmentedControl?
        let menuModes: NSButton?
        let scopeControl: NSSegmentedControl?
        let draftControl: NSTextField?
        func mismatches(_ inputs: Inputs) -> Set<String> {
            var mismatches = Set<String>()
            if mode != inputs.mode.displayName { mismatches.insert("mode") }
            if scope != inputs.scope.rawValue { mismatches.insert("scope") }
            if draft != inputs.draft { mismatches.insert("draft") }
            return mismatches
        }
    }

    private func descendants(_ root: NSView) -> [NSView] {
        [root] + root.subviews.flatMap(descendants)
    }

    private func observe(_ host: NSView) -> Observation {
        let views = descendants(host).filter { view in
            !view.isHiddenOrHasHiddenAncestor
                && host.convert(view.bounds, from: view).intersects(host.bounds)
                && view.bounds.width > 0 && view.bounds.height > 0
        }
        let segments = views.compactMap { $0 as? NSSegmentedControl }
        let mode = segments.first { control in
            control.segmentCount == 5 && (0..<control.segmentCount).contains {
                control.label(forSegment: $0) == "Broadcast goal"
            }
        }
        let menu = views.compactMap { $0 as? NSButton }.first {
            $0.accessibilityLabel()?.hasPrefix("Action: ") == true
                && $0.target is DeferredMenu.Coordinator
        }
        let scope = segments.first { control in
            control.segmentCount == 4 && control.label(forSegment: 0) == "All"
        }
        let draft = views.compactMap { $0 as? NSTextField }.first { $0.isEditable }
        func selected(_ control: NSSegmentedControl?) -> String? {
            guard let control, control.selectedSegment >= 0 else { return nil }
            return control.label(forSegment: control.selectedSegment)
        }
        return Observation(mode: selected(mode) ?? menu?.title,
                           scope: selected(scope), draft: draft?.stringValue,
                           segmentedModes: mode, menuModes: menu,
                           scopeControl: scope, draftControl: draft)
    }

    private func mount<V: View>(_ view: V, width: CGFloat, height: CGFloat = 250) -> (NSWindow, NSHostingView<V>) {
        let host = NSHostingView(rootView: view)
        host.frame = NSRect(x: 0, y: 0, width: width, height: height)
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: width, height: height),
                              styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        window.initialFirstResponder = nil
        window.setIsVisible(true)
        window.makeFirstResponder(nil)
        settle(host)
        return (window, host)
    }

    private func settle(_ host: NSView) {
        RunLoop.current.run(until: Date().addingTimeInterval(0.25))
        host.layoutSubtreeIfNeeded()
    }

    func testMountedProductionControlsPreserveBindingsAcrossWidthChanges() throws {
        let inputs = Inputs()
        let (window, host) = mount(BindingHost(inputs: inputs), width: 760)
        defer { window.contentView = nil; window.close() }
        var observed = observe(host)
        XCTAssertEqual(observed.mismatches(inputs), [])
        let modes = try XCTUnwrap(observed.segmentedModes, "normal width must retain five segmented modes")
        modes.selectedSegment = 2
        XCTAssertTrue(modes.sendAction(modes.action, to: modes.target))
        let scopes = try XCTUnwrap(observed.scopeControl)
        scopes.selectedSegment = 2
        XCTAssertTrue(scopes.sendAction(scopes.action, to: scopes.target))
        let draft = try XCTUnwrap(observed.draftControl)
        draft.stringValue = "edited synthetic draft, no dispatch"
        draft.delegate?.controlTextDidChange?(Notification(name: NSControl.textDidChangeNotification, object: draft))
        settle(host)
        XCTAssertEqual(inputs.mode, .queue)
        XCTAssertEqual(inputs.scope, .tag)
        XCTAssertEqual(inputs.draft, "edited synthetic draft, no dispatch")
        window.setContentSize(NSSize(width: 390, height: 250))
        host.frame.size = NSSize(width: 390, height: 250)
        settle(host)
        observed = observe(host)
        XCTAssertEqual(observed.mismatches(inputs), [])
        let menu = try XCTUnwrap(observed.menuModes, "narrow width must use the readable Action menu")
        let coordinator = try XCTUnwrap(menu.target as? DeferredMenu.Coordinator)
        let nativeMenu = coordinator.makePrimaryMenu()
        XCTAssertEqual(nativeMenu.items.map(\.title), HomeCommandBar.Mode.allCases.map(\.displayName))
        let choice = try XCTUnwrap(nativeMenu.items.firstIndex { $0.title == "Announce to chats" })
        nativeMenu.performActionForItem(at: choice) // actual retained handler, without popup/global input
        settle(host)
        XCTAssertEqual(inputs.mode, .announce)
        window.setContentSize(NSSize(width: 760, height: 250))
        host.frame.size = NSSize(width: 760, height: 250)
        settle(host)
        observed = observe(host)
        XCTAssertEqual(observed.mismatches(inputs), [])
        XCTAssertNotNil(observed.segmentedModes)
        // Worker bindings/actions are source-reviewed unchanged. This mounted
        // observer certifies mode/scope/draft continuity, not native Stepper edits.
    }

    func testMountedBindingObserverRejectsWrongSelectionAndDroppedDraft() {
        let inputs = Inputs()
        let (healthyWindow, healthy) = mount(BindingHost(inputs: inputs), width: 760)
        defer { healthyWindow.contentView = nil; healthyWindow.close() }
        XCTAssertEqual(observe(healthy).mismatches(inputs), [], "healthy real mounted controls must pass the same observer")
        let (wrongWindow, wrong) = mount(BindingHost(inputs: inputs, wrongSelection: true, droppedDraft: true), width: 760)
        defer { wrongWindow.contentView = nil; wrongWindow.close() }
        XCTAssertEqual(observe(wrong).mismatches(inputs), ["mode", "draft"],
                       "private wrong bindings must be observed through real controls; not a deployed-code defect")
    }

    func testActualOverviewFitsAndUsesExpectedNativeModeControls() throws {
        for width in [CGFloat(390), CGFloat(760)] {
            let model = Snapshot.reviewQueueFixtureModel(count: 7)
            XCTAssertNil(model.commandemPath)
            XCTAssertEqual(model.reviewTotal, 7)
            XCTAssertEqual(model.attentionProjects.count, 1)
            XCTAssertEqual(model.notificationCount, 3)
            // Start work is collapsed by default on the redesigned Home; this test is
            // about the inlet's own controls, so it opens the section.
            let (window, host) = mount(ReviewQueueSnapshotFixture(model: model, startWorkOpen: true).frame(width: width, height: 760), width: width, height: 760)
            defer { window.contentView = nil; window.close() }
            let scroll = try XCTUnwrap(descendants(host).compactMap { $0 as? NSScrollView }.first)
            let frame = host.convert(scroll.bounds, from: scroll)
            XCTAssertGreaterThanOrEqual(frame.minX, -1, "actual Overview left edge must fit")
            XCTAssertLessThanOrEqual(frame.maxX, width + 1, "actual Overview right edge must fit")
            let observed = observe(host)
            if width == 760 {
                XCTAssertNotNil(observed.segmentedModes, "normal-width production inlet keeps five segments")
            } else {
                XCTAssertNotNil(observed.menuModes, "narrow production inlet uses real Action menu")
            }
        }
    }
}
