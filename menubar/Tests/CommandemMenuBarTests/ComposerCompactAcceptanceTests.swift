import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Whole production composer geometry, not a reconstruction of its rows.
/// ChatPaneView.body is deliberately NOT mounted: its start/receive lifecycle
/// must not run. Pane-owned State below is initial-state evidence only. The
/// supplied agent/model bindings really are mutable and owned by Inputs.
/// Child representable/catalog tasks still run; nil CLI and an empty project
/// list keep them from launching Commandem or completion Git processes.
@MainActor
final class ComposerCompactAcceptanceTests: XCTestCase {
    private final class Inputs: ObservableObject {
        @Published var agent = "claude"
        @Published var model = "opus"
        @Published var effort = "high"
        var modelWrites: [String] = []
        let initialProfile: String
        init(profile: String = "default") { initialProfile = profile }
    }

    private struct ProductionComposer: View {
        @ObservedObject var input: Inputs
        let model: CommandemModel
        let chat: CommandemChat

        var body: some View {
            ChatPaneView(project: chat.registryPreferenceKey, model: model, chat: chat,
                mode: .constant("default"),
                chatModel: Binding(get: { input.model }, set: {
                    input.modelWrites.append($0)
                    input.model = $0
                }),
                chatEffort: Binding(get: { input.effort }, set: { input.effort = $0 }),
                chatAgent: Binding(get: { input.agent }, set: { input.agent = $0 }),
                chatWorkbench: .constant(false), pick: .constant(.fresh),
                reloadNonce: .constant(0), findRequest: .constant(0),
                agentAccount: input.initialProfile,
                agentAccounts: [.init(name: "default", managed: false),
                                .init(name: "synthetic", managed: false)])
                .composerBox
        }
    }

    private final class OwnedWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: frameRect.size)
        }
    }

    @MainActor
    private struct Fixture {
        let host: NSHostingView<AnyView>
        let window: OwnedWindow
        let input: Inputs
        let model: CommandemModel
        let chat: CommandemChat
        func settle() {
            host.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.01))
            host.layoutSubtreeIfNeeded()
        }
    }

    private enum InvalidObserver: Error {
        case unavailable(String)
    }

    private func views(_ root: NSView) throws -> [NSView] {
        var pending = [root], result: [NSView] = []
        while !pending.isEmpty, result.count < 4000 {
            let view = pending.removeLast()
            result.append(view)
            pending.append(contentsOf: view.subviews)
        }
        guard pending.isEmpty else { throw InvalidObserver.unavailable("native view traversal exceeded its bound") }
        return result
    }

    private func nodes(_ root: NSView) throws -> [NSObject] {
        var pending: [NSObject] = [root], seen = Set<ObjectIdentifier>(), result: [NSObject] = []
        while !pending.isEmpty, seen.count < 4000 {
            let object = pending.removeFirst()
            guard seen.insert(ObjectIdentifier(object)).inserted else { continue }
            result.append(object)
            // Never bridge typed accessibilityContents/navigation arrays:
            // a SwiftUI attributed string may contain NSAccessibilityTextLink.
            if NSStringFromClass(type(of: object)).contains("NSAccessibilityTextLink") { continue }
            let children: NSArray?
            if let accessible = object as? any NSAccessibilityProtocol {
                children = accessible.accessibilityChildren() as NSArray?
            } else {
                children = (object as AnyObject).accessibilityChildren?() as NSArray?
            }
            if let children {
                for child in children {
                    if let child = child as? NSObject { pending.append(child) }
                }
            }
            if let view = object as? NSView { pending.append(contentsOf: view.subviews) }
        }
        guard pending.isEmpty else { throw InvalidObserver.unavailable("AX traversal exceeded its bound") }
        return result
    }

    private func label(_ object: NSObject) -> String? {
        if let accessible = object as? any NSAccessibilityProtocol { return accessible.accessibilityLabel() }
        return (object as AnyObject).accessibilityLabel?()
    }

    private func screenFrame(_ object: NSObject, fixture: Fixture) throws -> NSRect {
        let rect: NSRect?
        if let view = object as? NSView {
            rect = fixture.window.convertToScreen(view.convert(view.bounds, to: nil))
        } else if let accessible = object as? any NSAccessibilityProtocol {
            rect = accessible.accessibilityFrame()
        } else {
            rect = (object as AnyObject).accessibilityFrame?()
        }
        guard let rect, [rect.minX, rect.minY, rect.width, rect.height].allSatisfy({ $0.isFinite }),
              rect.width > 0, rect.height > 0 else {
            throw InvalidObserver.unavailable("a required production control has no finite AX/native frame")
        }
        return rect
    }

    private func isContained(_ inner: NSRect, in outer: NSRect) -> Bool {
        inner.width > 0 && inner.height > 0
            && inner.minX >= outer.minX - 1 && inner.maxX <= outer.maxX + 1
            && inner.minY >= outer.minY - 1 && inner.maxY <= outer.maxY + 1
    }

    private func hasNaturalWidth(_ actual: CGFloat, required: CGFloat) -> Bool {
        actual.isFinite && required.isFinite && required > 0 && actual + 1 >= required
    }

    private func selector(_ fixture: Fixture) throws -> NSButton {
        let buttons = try views(fixture.host).compactMap { $0 as? NSButton }.filter {
            $0.target is DeferredMenu.Coordinator && ($0.accessibilityLabel()?.hasPrefix("Agent, ") ?? false)
        }
        guard buttons.count == 1, let button = buttons.first else {
            throw InvalidObserver.unavailable("whole composer must expose one identifiable native target selector")
        }
        return button
    }

    private func action(_ name: String, fixture: Fixture) throws -> NSObject {
        let matches = try nodes(fixture.host).filter { label($0) == name }
        guard let match = matches.first(where: { object in
            if let accessible = object as? any NSAccessibilityProtocol {
                return accessible.accessibilityRole() == .button
            }
            return (object as AnyObject).accessibilityRole?() == .button
        }) else {
            throw InvalidObserver.unavailable("actual production button was not published: \(name)")
        }
        return match
    }

    private func menu(_ button: NSButton) throws -> NSMenu {
        try XCTUnwrap(button.target as? DeferredMenu.Coordinator).makePrimaryMenu()
    }

    private func withComposer(width: CGFloat, profile: String = "default", busy: Bool = false,
                              _ check: (Fixture) throws -> Void) throws {
        _ = NSApplication.shared
        let suite = "commandem-compact-acceptance-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suite)
        }
        // Existing isolated bottom bar remains enabled; no test-only bypass.
        let input = Inputs(profile: profile)
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
            synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        model.commandemPath = nil
        XCTAssertTrue(model.projects.isEmpty)
        let chat = CommandemChat()
        chat.registryPreferenceKey = suite
        chat.busy = busy // Presentation-only; no start, send or provider process.
        let host = NSHostingView(rootView: AnyView(
            ProductionComposer(input: input, model: model, chat: chat)
                .defaultAppStorage(defaults)
                .environment(\.accessibilityEnabled, true)))
        host.frame = NSRect(x: 0, y: 0, width: width, height: 240)
        let window = OwnedWindow(contentRect: NSRect(x: -10000, y: -10000, width: width, height: 240),
            styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.animationBehavior = .none
        window.contentView = host
        window.orderFront(nil)
        let fixture = Fixture(host: host, window: window, input: input, model: model, chat: chat)
        defer {
            host.rootView = AnyView(EmptyView())
            fixture.settle()
            window.makeFirstResponder(nil)
            window.orderOut(nil)
            window.contentView = nil
            window.close()
            fixture.settle()
            XCTAssertFalse(ComposerFlushRegistry.isRegistered(suite), "only this fixture's editor must unregister")
            XCTAssertNil(model.commandemPath)
            XCTAssertTrue(model.projects.isEmpty)
            XCTAssertFalse(chat.connected)
        }
        // Bounded observer admission. Missing editor is INVALID, not a styling RED.
        var ready = false
        for _ in 0..<200 {
            fixture.settle()
            if try views(host).contains(where: { $0 is ComposerTextView }) { ready = true; break }
        }
        guard ready else { throw InvalidObserver.unavailable("production composer editor never mounted") }
        try check(fixture)
    }

    private func assertGeometry(_ fixture: Fixture, actionName: String,
                                expectedAgent: String = "Claude", expectedModel: String = "Opus") throws {
        let target = try selector(fixture)
        let editor = try XCTUnwrap(try views(fixture.host).compactMap { $0 as? ComposerTextView }.first)
        let viewport = try XCTUnwrap(editor.enclosingScrollView)
        let attach = try action("Attach image", fixture: fixture)
        let primary = try action(actionName, fixture: fixture)
        let buttons = try views(fixture.host).compactMap { $0 as? NSButton }
        let slash = try XCTUnwrap(buttons.first { $0.title == "/" && $0.target is DeferredMenu.Coordinator })
        let loadout = try XCTUnwrap(buttons.first { $0.accessibilityLabel()?.hasPrefix("Loadout:") == true })
        let outer = fixture.window.convertToScreen(fixture.host.convert(fixture.host.bounds, to: nil))
        let editorFrame = try screenFrame(viewport, fixture: fixture)
        let targetFrame = try screenFrame(target, fixture: fixture)
        let primaryFrame = try screenFrame(primary, fixture: fixture)
        let attachFrame = try screenFrame(attach, fixture: fixture)
        let slashFrame = try screenFrame(slash, fixture: fixture)
        let loadoutFrame = try screenFrame(loadout, fixture: fixture)
        for rect in [editorFrame, targetFrame, primaryFrame, attachFrame, slashFrame, loadoutFrame] {
            XCTAssertTrue(isContained(rect, in: outer), "visible control/editor viewport must fit whole composer: \(rect) in \(outer)")
        }
        XCTAssertGreaterThan(editorFrame.width, 240, "the text viewport keeps the usable narrow-pane width")
        XCTAssertGreaterThanOrEqual(targetFrame.minY + 1, editorFrame.maxY,
            "target identity belongs above the primary text editor")
        XCTAssertLessThanOrEqual(primaryFrame.maxY, editorFrame.minY + 1)
        for rect in [attachFrame, slashFrame, loadoutFrame] {
            XCTAssertLessThanOrEqual(rect.maxY, editorFrame.minY + 1,
                "attach, slash and Loadout belong in the footer, not the target row")
            XCTAssertLessThanOrEqual(rect.maxX, primaryFrame.minX + 1,
                "footer actions must not overlap the right-side primary action")
        }
        let footerFrames = [attachFrame, slashFrame, loadoutFrame]
        for index in footerFrames.indices {
            for other in footerFrames.indices where other > index {
                let overlap = footerFrames[index].intersection(footerFrames[other])
                XCTAssertFalse(overlap.width > 1 && overlap.height > 1,
                    "each visible footer action needs its own nonoverlapping hit area")
            }
        }
        // Chip tiers (owner 2026-11-29): 560 pt and up keeps agent, model and
        // effort; narrower drops the agent name once a model is set and the
        // default effort drops its suffix.
        let narrow = ComposerStripMetrics.isCompact(width: fixture.host.frame.width)
        XCTAssertFalse(target.title.trimmingCharacters(in: .whitespaces).isEmpty, "compact target must remain readable, not an icon alone")
        if narrow {
            XCTAssertFalse(target.title.hasPrefix(expectedAgent + " "), "the narrow chip drops the agent name: \(target.title)")
        } else {
            XCTAssertTrue(target.title.contains(expectedAgent), "the wide chip keeps the agent name")
        }
        XCTAssertTrue(target.title.contains(expectedModel), "selected model retains visible space at narrow width")
        XCTAssertEqual(target.title.contains(" · "), !narrow || fixture.input.effort != "default",
                       "composer separates a shown effort with the owner-selected dot")
        let naturalWidth = try XCTUnwrap(target.cell).cellSize.width
        guard naturalWidth.isFinite, naturalWidth > 1 else {
            throw InvalidObserver.unavailable("native selector cell did not provide its natural title/image width")
        }
        XCTAssertTrue(hasNaturalWidth(target.bounds.width, required: naturalWidth),
            "caption text existing in the model is insufficient: its actual native frame must fit the cell")
        XCTAssertGreaterThanOrEqual(target.visibleRect.width + 1, target.bounds.width,
            "the header viewport must not clip the target selector")
        XCTAssertFalse(hasNaturalWidth(1, required: naturalWidth),
            "the same caption-fit predicate must reject a compressed one-point button")
        // This assertion is independent of how SwiftUI backs the primary Button.
        XCTAssertFalse(isContained(primaryFrame.offsetBy(dx: outer.width, dy: 0), in: outer),
            "the same measured geometry predicate must reject a genuinely clipped control")
    }

    func testNarrowWholeComposerKeepsReadableTargetEditorAndFooterActions() throws {
        try withComposer(width: 360) { try assertGeometry($0, actionName: "Send message") }
    }

    func testWideWholeComposerRetainsFooterHierarchyAndInitialProfile() throws {
        try withComposer(width: 820, profile: "synthetic") { fixture in
            try assertGeometry(fixture, actionName: "Send message")
            let target = try selector(fixture)
            let account = try XCTUnwrap(try menu(target).submenu("Account:"), "accounts live under an Account submenu")
            let profiles = account.items.prefix { !$0.isSectionHeader && !$0.isSeparatorItem }
            XCTAssertEqual(profiles.first { $0.state == .on }?.title, "synthetic")
            XCTAssertFalse(try views(fixture.host).compactMap { $0 as? NSButton }.contains {
                $0.accessibilityLabel()?.hasPrefix("Agent account ") == true
            }, "the supplied non-default Profile remains in the one selector, not a second chip")
            XCTAssertTrue(fixture.input.modelWrites.isEmpty, "building a menu does not change target bindings")
        }
    }

    func testBusyNarrowWholeComposerKeepsStopVisibleWithoutDispatch() throws {
        try withComposer(width: 360, busy: true) { fixture in
            try assertGeometry(fixture, actionName: "Stop generating")
            XCTAssertTrue(fixture.chat.busy)
            XCTAssertFalse(fixture.chat.connected)
        }
    }

    /// Owner request 2026-11-29: while a turn runs, Stop stays and a Send button
    /// sits beside it, disabled while the draft is empty. Both buttons call the
    /// pane's own `submit` (the path Return uses), so mid-turn dispatch is
    /// unchanged; this pins presence, order and the empty-draft state.
    func testBusyComposerShowsStopAndSendTogether() throws {
        try withComposer(width: 520, busy: true) { fixture in
            let stop = try action("Stop generating", fixture: fixture)
            let send = try action("Send message", fixture: fixture)
            XCTAssertFalse(stop === send)
            let stopFrame = try screenFrame(stop, fixture: fixture)
            let sendFrame = try screenFrame(send, fixture: fixture)
            XCTAssertLessThan(sendFrame.maxX, stopFrame.minX + 1, "Send sits before Stop; Stop keeps the trailing end")
            func enabled(_ o: NSObject) -> Bool {
                (o as? NSControl)?.isEnabled ?? (o as? any NSAccessibilityProtocol)?.isAccessibilityEnabled() ?? false
            }
            XCTAssertFalse(enabled(send), "no draft: Send is disabled while busy")
            // Not asserted here: Send enabling after typing. This harness mounts
            // `ChatPaneView(...).composerBox` outside the SwiftUI graph, so the
            // pane's @State draft cannot update (see the class comment).
            // `canSend` and the Return path are unchanged: both buttons call `submit`.
            XCTAssertNoThrow(try action("Stop generating", fixture: fixture))
        }
    }

    /// Owner report 2026-11-28: after sending, the composer never showed Stop.
    /// The mounted bar must follow `chat.busy` LIVE (idle -> busy -> idle) with
    /// no key change, the way a real send flips it after the bar is mounted.
    func testMountedComposerFollowsBusyLiveBetweenSendAndStop() throws {
        try withComposer(width: 360) { fixture in
            XCTAssertNoThrow(try action("Send message", fixture: fixture))
            XCTAssertThrowsError(try action("Stop generating", fixture: fixture))
            fixture.chat.busy = true
            for _ in 0..<20 { fixture.settle() }
            XCTAssertNoThrow(try action("Stop generating", fixture: fixture),
                "a turn in flight must show Stop on the already-mounted bar")
            fixture.chat.busy = false
            for _ in 0..<20 { fixture.settle() }
            XCTAssertNoThrow(try action("Send message", fixture: fixture),
                "the end of the turn must bring Send back")
        }
    }

    func testWholeComposerModelMenuMutatesOnlyTheSuppliedBindingExactlyOnce() throws {
        try withComposer(width: 820) { fixture in
            let target = try selector(fixture)
            let models = try menu(target).modelGroup().filter { !$0.isSectionHeader && !$0.isSeparatorItem }
            let other = try XCTUnwrap(models.first { $0.state == .off && $0.isEnabled && $0.action != nil })
            XCTAssertTrue(fixture.input.modelWrites.isEmpty)
            let original = fixture.input.model
            let sender = try XCTUnwrap(other.target as? NSObject)
            _ = sender.perform(try XCTUnwrap(other.action), with: other)
            XCTAssertEqual(fixture.input.modelWrites.count, 1)
            XCTAssertNotEqual(fixture.input.model, original)
            for _ in 0..<20 { fixture.settle() }
            let rebuilt = try menu(try selector(fixture))
            XCTAssertEqual(rebuilt.modelGroup().first { $0.title == other.title }?.state, .on)
            XCTAssertEqual(fixture.input.agent, "claude")
            XCTAssertEqual(fixture.input.effort, "high")
            XCTAssertFalse(fixture.chat.connected)
        }
    }
    func testNarrowCodexFullModelAndReasoningRemainReadable() throws {
        try withComposer(width: 360, profile: "synthetic") { fixture in
            fixture.input.agent = "codex"
            fixture.input.model = "gpt-6.1-sol"
            for _ in 0..<20 { fixture.settle() }
            try assertGeometry(fixture, actionName: "Send message",
                               expectedAgent: "Codex", expectedModel: "GPT-6.1-Sol")
            let target = try selector(fixture)
            XCTAssertEqual(target.title, "GPT-6.1-Sol · High", "narrow tier drops the agent name")
            XCTAssertTrue(target.accessibilityLabel()?.contains("gpt-6.1-sol") == true)
            XCTAssertTrue(fixture.input.modelWrites.isEmpty)
            XCTAssertFalse(fixture.chat.connected)
        }
    }

    func testNarrowFullReasoningDefaultAndLongModelKeepTheirNativeViewport() throws {
        try withComposer(width: 360, profile: "synthetic") { fixture in
            fixture.input.effort = "default"
            for _ in 0..<20 { fixture.settle() }
            try assertGeometry(fixture, actionName: "Send message")
            XCTAssertFalse(try selector(fixture).title.contains("Default reasoning"), "the narrow tier drops the default effort suffix")
            XCTAssertFalse(try selector(fixture).title.contains(" · "))
            let longModel = String(repeating: "synthetic-model-", count: 12)
            fixture.input.model = longModel
            for _ in 0..<20 { fixture.settle() }
            let target = try selector(fixture)
            XCTAssertFalse(target.title.contains("Default reasoning"))
            print("clean_model_observation input=\(fixture.input.model) title=\(target.title) AX=\(target.accessibilityLabel() ?? "<nil>")")
            XCTAssertTrue(target.title.contains("synthetic"), "the actual selector must receive the changed model before its accessibility description is graded")
            XCTAssertTrue(target.accessibilityLabel()?.contains(longModel) == true)
            let naturalWidth = try XCTUnwrap(target.cell).cellSize.width
            XCTAssertTrue(hasNaturalWidth(target.bounds.width, required: naturalWidth))
            XCTAssertGreaterThanOrEqual(target.visibleRect.width + 1, target.bounds.width,
                "full reasoning words must not push the selected target outside its viewport")
            XCTAssertFalse(hasNaturalWidth(1, required: naturalWidth))
            XCTAssertTrue(fixture.input.modelWrites.isEmpty)
            XCTAssertFalse(fixture.chat.connected)
        }
    }

}
