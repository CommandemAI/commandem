import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Existing-API sample: every symbol/initializer in this file exists in the
/// bound Pin-only baseline. No popup/posted input/owner window, clipboard,
/// provider, real Pin selection, CommentSheet startup or global defaults write.
@MainActor
final class RoadmapCommentsExistingAPITests: XCTestCase {
    private final class Window: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
    }

    @MainActor private final class Fixture {
        let window: Window
        let host: NSHostingView<AnyView>
        init(_ root: AnyView) {
            _ = NSApplication.shared
            host = NSHostingView(rootView: root)
            host.frame = NSRect(x: 0, y: 0, width: 800, height: 700)
            window = Window(contentRect: host.frame, styleMask: .borderless, backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
            window.contentView = host
            window.setIsVisible(true)
            pump()
            XCTAssertFalse(window.isKeyWindow || window.isMainWindow)
        }
        func pump() {
            host.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.05))
            host.layoutSubtreeIfNeeded()
        }
        func close() {
            window.orderOut(nil)
            window.contentView = nil
            window.close()
        }
    }

    private var suite = ""
    private var defaults: UserDefaults!
    private var priorDefaults: UserDefaults?
    override func setUp() {
        super.setUp()
        suite = "roadmap-comments-carrier-" + UUID().uuidString
        defaults = ScratchDefaults(suiteName: suite)!
        priorDefaults = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
    }
    override func tearDown() {
        TestPrefsOverride.active = priorDefaults
        defaults.removePersistentDomain(forName: suite)
        defaults = nil
        super.tearDown()
    }

    private func document(_ title: String = "Synthetic card") -> NSAttributedString {
        NSAttributedString(string: title, attributes: [DocDecor.itemIndexAttr: 0])
    }

    private func field(_ text: NSAttributedString, target: LocalCommentTarget,
                       received: @escaping (LocalCommentTarget) -> Void,
                       pin: @escaping () -> Void = {}) -> AnyView {
        AnyView(DecoratedDocInlineView(text: text, contextMenuAttr: DocDecor.itemIndexAttr,
            contextMenuItems: { _ in [
                (ConversationLanguage.comments, { received(target) }), ("Pin", pin)
            ] }))
    }

    private func documents(in root: NSView) -> [NSTextView] {
        var result: [NSTextView] = []
        if let text = root as? NSTextView, text.delegate is DecoratedDocInlineView.Coordinator {
            result.append(text)
        }
        for child in root.subviews { result += documents(in: child) }
        return result
    }

    private func tagged(_ fixture: Fixture) throws -> (NSTextView, DecoratedDocInlineView.Coordinator, Int) {
        for text in documents(in: fixture.host) {
            guard let storage = text.textStorage else { continue }
            var position: Int?
            storage.enumerateAttribute(DocDecor.itemIndexAttr, in: NSRange(location: 0, length: storage.length)) {
                value, range, stop in
                if value as? Int == 0 { position = range.location; stop.pointee = true }
            }
            if let position {
                return (text, try XCTUnwrap(text.delegate as? DecoratedDocInlineView.Coordinator), position)
            }
        }
        throw NSError(domain: "RoadmapCommentsFixture", code: 1,
            userInfo: [NSLocalizedDescriptionKey: "INSTRUMENT_INVALID: no actual tagged native roadmap document"])
    }

    private func request(_ view: NSTextView, coordinator: DecoratedDocInlineView.Coordinator,
                         at index: Int, window: NSWindow, native: NSMenu = NSMenu()) throws -> NSMenu {
        XCTAssertNotNil(view.window)
        XCTAssertEqual(view.textStorage?.attribute(DocDecor.itemIndexAttr, at: index,
                                                   effectiveRange: nil) as? Int, 0)
        let event = try XCTUnwrap(NSEvent.mouseEvent(with: .rightMouseDown,
            location: view.convert(NSPoint(x: 12, y: 12), to: nil), modifierFlags: [], timestamp: 0,
            windowNumber: window.windowNumber, context: nil, eventNumber: 1, clickCount: 1, pressure: 1))
        return try XCTUnwrap(coordinator.textView(view, menu: native, for: event, at: index))
    }

    private func request(_ fixture: Fixture, native: NSMenu = NSMenu()) throws -> NSMenu {
        let (view, coordinator, index) = try tagged(fixture)
        return try request(view, coordinator: coordinator, at: index, window: fixture.window, native: native)
    }

    private func item(_ title: String, in menu: NSMenu) throws -> NSMenuItem {
        try XCTUnwrap(menu.items.first { $0.title == title }, "MISSING_ROADMAP_COMMENTS_ACTION: " + title)
    }

    private func invoke(_ item: NSMenuItem) throws {
        XCTAssertTrue(item.isEnabled, "INSTRUMENT_INVALID: enabled native target required")
        let target = try XCTUnwrap(item.target as? NSObject)
        let action = try XCTUnwrap(item.action)
        XCTAssertTrue(target.responds(to: action))
        _ = target.perform(action, with: item)
    }

    private func missionsList(in root: NSView) -> PlanMissionsTextView? {
        if let list = root as? PlanMissionsTextView { return list }
        for child in root.subviews { if let found = missionsList(in: child) { return found } }
        return nil
    }

    private func missionRightClick(_ list: PlanMissionsTextView, window: NSWindow) throws -> NSEvent {
        list.layoutSubtreeIfNeeded()
        let storage = try XCTUnwrap(list.textStorage), layout = try XCTUnwrap(list.layoutManager)
        let container = try XCTUnwrap(list.textContainer)
        var location: Int?
        storage.enumerateAttribute(PlanMissionsDoc.missionIDAttr, in: NSRange(location: 0, length: storage.length)) {
            value, range, stop in
            if value is String { location = range.location; stop.pointee = true }
        }
        let at = try XCTUnwrap(location, "INSTRUMENT_INVALID: no Mission line in the document")
        let rect = layout.boundingRect(forGlyphRange: NSRange(location: layout.glyphIndexForCharacter(at: at), length: 1),
                                       in: container)
        let point = NSPoint(x: list.textContainerOrigin.x + rect.midX, y: list.textContainerOrigin.y + rect.midY)
        return try XCTUnwrap(NSEvent.mouseEvent(with: .rightMouseDown, location: list.convert(point, to: nil),
            modifierFlags: [], timestamp: 0, windowNumber: window.windowNumber, context: nil,
            eventNumber: 1, clickCount: 1, pressure: 1))
    }

    private func roadmap(_ tab: RoadmapTab, select: Int? = nil) -> Fixture {
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
            synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        model.commandemPath = nil
        let preview = RoadmapPreview(
            missions: [RoadmapMission(stableID: "m-synthetic", title: "Synthetic mission", status: "next")],
            passed: 0, total: 0, failing: [],
            campaigns: [RoadmapCampaign(stableID: "c-synthetic", title: "Synthetic campaign", status: "next")])
        return Fixture(AnyView(RoadmapView(project: "synthetic-project", model: model,
            preview: preview, previewSelect: select, previewTab: tab).defaultAppStorage(defaults)))
    }

    /// The per-project Missions tab is the shared Missions document list: its
    /// per-Mission right-click menu (the real PlanMissionsTextView) keeps Pin and
    /// offers Comments. (Before the redesign this tab was composed inline rows
    /// with a Pin-only native menu; see docs/design-plan-missions-list.md.)
    func testMissionListMenuKeepsPinAndOffersComments() throws {
        let fixture = roadmap(.missions, select: 0); defer { fixture.close() }
        let list = try XCTUnwrap(missionsList(in: fixture.host),
                                 "INSTRUMENT_INVALID: no actual Missions document list")
        let menu = try XCTUnwrap(list.menu(for: try missionRightClick(list, window: fixture.window)),
                                 "INSTRUMENT_INVALID: Mission line must produce a menu")
        let pin = try item("Pin", in: menu)
        XCTAssertTrue(pin.isEnabled)
        XCTAssertNotNil(pin.target); XCTAssertNotNil(pin.action)
        let comments = try item(ConversationLanguage.comments, in: menu)
        XCTAssertTrue(comments.isEnabled)
        XCTAssertNotNil(comments.target); XCTAssertNotNil(comments.action)
        XCTAssertEqual(menu.items.filter { $0.title == ConversationLanguage.comments }.count, 1)
    }

    func testCampaignPinOnlyBaselineHasInstalledPinAndLacksComments() throws {
        let fixture = roadmap(.campaigns); defer { fixture.close() }
        let menu = try request(fixture)
        let pin = try item("Pin", in: menu)
        XCTAssertTrue(pin.isEnabled)
        XCTAssertNotNil(pin.target); XCTAssertNotNil(pin.action)
        _ = try item(ConversationLanguage.comments, in: menu)
    }

    func testActualCarrierConstructsWithoutDispatchAndHealthyPinCommentsPreserveTarget() throws {
        let target = LocalCommentTarget(kind: .mission, project: "synthetic-project",
            objectID: "m-captured", title: "Equal title")
        var received: [LocalCommentTarget] = [], pins = 0
        let fixture = Fixture(field(document(), target: target, received: { received.append($0) }, pin: { pins += 1 }))
        defer { fixture.close() }
        XCTAssertTrue(received.isEmpty); XCTAssertEqual(pins, 0)
        let menu = try request(fixture)
        XCTAssertTrue(received.isEmpty); XCTAssertEqual(pins, 0)
        try invoke(item("Pin", in: menu))
        try invoke(item(ConversationLanguage.comments, in: menu))
        XCTAssertEqual(pins, 1)
        XCTAssertEqual(received.map(\.objectID), ["m-captured"])
    }

    func testActualReusedCarrierDocumentChangeRefusesRetainedTargetAndFreshOppositeRuns() throws {
        let first = LocalCommentTarget(kind: .mission, project: "synthetic-project", objectID: "m-first", title: "Equal title")
        let second = LocalCommentTarget(kind: .mission, project: "synthetic-project", objectID: "m-second", title: "Equal title")
        var received: [String] = []
        let fixture = Fixture(field(document(), target: first, received: { received.append($0.objectID) }))
        defer { fixture.close() }
        let (oldView, _, _) = try tagged(fixture)
        let retained = try item(ConversationLanguage.comments, in: request(fixture))
        let actualTarget = try XCTUnwrap(retained.target as? NSObject)
        fixture.host.rootView = field(document(), target: second, received: { received.append($0.objectID) })
        fixture.pump()
        XCTAssertTrue(try tagged(fixture).0 === oldView, "INSTRUMENT_INVALID: actual native reuse required")
        try withExtendedLifetime(actualTarget) { try invoke(retained) }
        XCTAssertEqual(received, [], "STALE_DOCUMENT_ACTION_ACCEPTED")
        try invoke(item(ConversationLanguage.comments, in: request(fixture)))
        XCTAssertEqual(received, ["m-second"])
    }

    func testActualDismantleRefusesOldAndFreshOldHostRequestsButNewMountWorks() throws {
        let target = LocalCommentTarget(kind: .campaign, project: "synthetic-project", objectID: "c-first", title: "Synthetic")
        var received = 0
        let makeRoot = { self.field(self.document(), target: target, received: { _ in received += 1 }) }
        let fixture = Fixture(makeRoot()); defer { fixture.close() }
        let (oldView, oldCoordinator, index) = try tagged(fixture)
        let retained = try item(ConversationLanguage.comments, in: request(fixture))
        let actualTarget = try XCTUnwrap(retained.target as? NSObject)
        fixture.host.rootView = AnyView(EmptyView()); fixture.pump()
        XCTAssertTrue(documents(in: fixture.host).isEmpty, "INSTRUMENT_INVALID: actual representable removal required")
        oldView.removeFromSuperview()
        let container = NSView(frame: fixture.host.frame)
        fixture.window.contentView = container; container.addSubview(oldView)
        XCTAssertNotNil(oldView.window)
        try withExtendedLifetime(actualTarget) { try invoke(retained) }
        XCTAssertEqual(received, 0, "RETIRED_TARGET_ACCEPTED")
        let freshOld = try request(oldView, coordinator: oldCoordinator, at: index, window: fixture.window)
        XCTAssertFalse(freshOld.items.contains { $0.title == ConversationLanguage.comments },
                       "MISSING_PERMANENT_RETIREMENT: old host offered fresh Comments")
        XCTAssertEqual(received, 0)
        fixture.window.contentView = fixture.host
        fixture.host.rootView = makeRoot(); fixture.pump()
        XCTAssertFalse(try tagged(fixture).0 === oldView, "INSTRUMENT_INVALID: distinct new native host required")
        try invoke(item(ConversationLanguage.comments, in: request(fixture)))
        XCTAssertEqual(received, 1)
    }
}
