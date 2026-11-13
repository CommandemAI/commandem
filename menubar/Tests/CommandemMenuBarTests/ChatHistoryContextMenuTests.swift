import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Author proposal only. Factory-only mounting can compile against existing
/// U1 renderers: candidate native menu assertions then provide behavioral RED.
/// Inert injected callbacks prove descriptor/carrier behavior, not pane owner
/// admission or physical Latest scrolling; those need the separate pane plan.
@MainActor
final class ChatHistoryContextMenuTests: XCTestCase {
    private typealias Menu = ChatHistoryContextMenu
    private let fixtureBody = "synthetic selected history body"

    private enum InvalidInstrument: Error { case fixture(String) }

    private func requireHealthy(_ condition: @autoclosure () -> Bool, _ message: String) throws {
        guard condition() else {
            XCTFail("INSTRUMENT_INVALID: " + message)
            throw InvalidInstrument.fixture(message)
        }
    }

    /// Direct bounded diagnostic writes preserve call order under piped XCTest.
    private func marker(_ line: String) throws {
        try FileHandle.standardOutput.write(contentsOf: Data((line + "\n").utf8))
    }

    private func scope(_ identity: NSObject, generation: Int = 1, project: String = "synthetic-project") -> Menu.Scope {
        .init(chat: ObjectIdentifier(identity), project: project, generation: generation)
    }

    private func actions(_ routes: Menu.Routes) -> [ContextMenuAction<Menu.Action>] {
        Menu.entries(routes: routes).compactMap { if case .action(let action) = $0 { return action }; return nil }
    }

    private func invoke(_ item: NSMenuItem) throws {
        let target = try XCTUnwrap(item.target as? NSObject)
        let selector = try XCTUnwrap(item.action)
        XCTAssertTrue(target.responds(to: selector))
        _ = target.perform(selector, with: item)
    }

    private func item(_ action: Menu.Action, in menu: NSMenu) throws -> NSMenuItem {
        try XCTUnwrap(menu.items.first { $0.identifier?.rawValue == action.menuIdentifier },
                      "production menu must receive the supplied history route")
    }

    func testBoundedConstructionHasStableSemanticIDsAndDoesNotDispatch() {
        let target = NSObject()
        var witnesses = 0, effects = 0
        let routes = Menu.Routes(scope: scope(target), isCurrent: { witnesses += 1; return true },
                                 find: { effects += 1 }, latest: { effects += 1 })
        let descriptors = actions(routes)
        XCTAssertEqual(descriptors.map(\.id), [.findInConversation, .goToLatest])
        XCTAssertEqual(descriptors.map(\.title), ["Find in Conversation…", "Go to Latest"])
        XCTAssertEqual(descriptors.map { $0.id.menuIdentifier },
                       ["chat.history.findInConversation", "chat.history.goToLatest"])
        XCTAssertEqual(witnesses, 1, "construction reads exactly one supplied memory witness")
        XCTAssertEqual(effects, 0)
        _ = ContextMenuPresentation.nativeMenu(Menu.entries(routes: routes))
        _ = ContextMenuPresentation.deferredItems(Menu.entries(routes: routes))
        XCTAssertEqual(witnesses, 3)
        XCTAssertEqual(effects, 0, "neither presentation adapter invokes navigation")
    }

    func testMissingRoutesAndInactiveScopeAreDisabledWithReasons() {
        let target = NSObject()
        var effects = 0
        let missing = actions(.init(scope: scope(target), isCurrent: { true }, find: nil))
        XCTAssertTrue(missing.allSatisfy { !$0.isEnabled && $0.disabledReason != nil })
        let inactive = actions(.init(scope: scope(target), isCurrent: { false },
                                     find: { effects += 1 }, latest: { effects += 1 }))
        XCTAssertTrue(inactive.allSatisfy { $0.disabledReason == "This conversation is no longer presented." })
        inactive.forEach { $0.perform() }
        XCTAssertEqual(effects, 0)
    }

    func testRetainedDescriptorRejectsDifferentProjectChatAndGenerationAtSelection() {
        let first = NSObject(), second = NSObject()
        let original = scope(first)
        var active = original
        var calls: [String] = []
        let old = actions(.init(scope: original, isCurrent: { active == original },
                                 find: { calls.append("old-find") }, latest: { calls.append("old-latest") }))
        for retired in [scope(first, project: "other-project"), scope(second), scope(first, generation: 2)] {
            active = retired
            old.forEach { $0.perform() }
        }
        XCTAssertEqual(calls, [])
        active = original
        old.forEach { $0.perform() }
        XCTAssertEqual(calls, ["old-find", "old-latest"], "healthy opposite reaches the exact old callbacks")
    }

    func testNativeAndDeferredAdaptersDispatchSameCapturedCanonicalRoutes() throws {
        let target = NSObject()
        var calls: [String] = []
        let routes = Menu.Routes(scope: scope(target), isCurrent: { true },
                                 find: { calls.append("find-counter") }, latest: { calls.append("actual-latest") })
        let entries = Menu.entries(routes: routes)
        let native = ContextMenuPresentation.nativeMenu(entries)
        try invoke(item(.findInConversation, in: native))
        try invoke(item(.goToLatest, in: native))
        ContextMenuPresentation.deferredItems(entries).forEach { $0.action?() }
        XCTAssertEqual(calls, ["find-counter", "actual-latest", "find-counter", "actual-latest"])
    }

    func testChildLatestMergePreservesOriginalFindAndCurrentWitness() {
        let target = NSObject()
        var current = true, calls: [String] = []
        let parent = Menu.Routes(scope: scope(target), isCurrent: { current }, find: { calls.append("find") })
        XCTAssertFalse(parent.snapshot().canGoToLatest)
        let child = parent.withLatest { calls.append("proxy-latest") }
        XCTAssertEqual(child.scope, parent.scope)
        let descriptors = actions(child)
        descriptors.forEach { $0.perform() }
        XCTAssertEqual(calls, ["find", "proxy-latest"])
        current = false
        descriptors.forEach { $0.perform() }
        XCTAssertEqual(calls, ["find", "proxy-latest"])
    }

    private enum Renderer: CaseIterable { case document, appKit }
    private final class StorageWrites: NSObject, NSTextStorageDelegate {
        var edits = 0
        func textStorage(_ textStorage: NSTextStorage, didProcessEditing editedMask: NSTextStorageEditActions,
                         range editedRange: NSRange, changeInLength delta: Int) {
            edits += 1
        }
    }
    private final class FixtureWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ rect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: rect.size)
        }
    }

    private func nativeView(in view: NSView) -> TranscriptTextView? {
        if let text = view as? TranscriptTextView { return text }
        return view.subviews.lazy.compactMap { self.nativeView(in: $0) }.first
    }

    private func root(_ renderer: Renderer, routes: Menu.Routes?, defaults: UserDefaults) -> AnyView {
        var message = CommandemChat.ChatMessage(role: "assistant", text: fixtureBody)
        message.id = UUID(uuidString: "00000000-0000-0000-0000-000000000071")!
        message.timestamp = Date(timeIntervalSince1970: 100)
        let messages = [message]
        let content: AnyView
        switch renderer {
        case .document:
            content = AnyView(TranscriptDocView(messages: messages,
                fontSizeName: "100", fontDesignName: "System", newMarker: nil))
        case .appKit:
            content = AnyView(AppKitTranscriptView(messages: messages,
                fontSizeName: "100", fontDesignName: "System", newMarker: nil,
                actions: nil, windowBase: messages.count, onShowAllHistory: nil, findScrollTarget: nil))
        }
        return AnyView(content.environment(\.chatHistoryContextMenuRoutes, routes)
            .frame(width: 640, height: 300).defaultAppStorage(defaults))
    }

    private func withHost(_ renderer: Renderer, routes: Menu.Routes?,
                          _ body: (NSHostingView<AnyView>, TranscriptTextView, UserDefaults) throws -> Void) throws {
        _ = NSApplication.shared
        let suite = "history-menu-native-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let prior = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = prior; defaults.removePersistentDomain(forName: suite) }
        let host = NSHostingView(rootView: root(renderer, routes: routes, defaults: defaults))
        host.frame = NSRect(x: 0, y: 0, width: 640, height: 300)
        let window = FixtureWindow(contentRect: host.frame, styleMask: .borderless,
                                   backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
        window.contentView = host
        window.setIsVisible(true)
        defer {
            host.rootView = AnyView(EmptyView())
            host.layoutSubtreeIfNeeded()
            window.orderOut(nil); window.contentView = nil; window.close()
        }
        host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.15))
        try requireHealthy(!window.isKeyWindow && !window.isMainWindow, "fixture window must not take owner focus")
        let text = try XCTUnwrap(nativeView(in: host), "INSTRUMENT_INVALID: production native view was not mounted")
        try prepareSelectedFixture(text)
        try body(host, text, defaults)
    }

    /// Treatment setup happens before menu construction and never repairs a
    /// missing/wrong body. Every host, including the no-route opposite, uses it.
    private func prepareSelectedFixture(_ text: TranscriptTextView) throws {
        let body = (text.string as NSString).range(of: fixtureBody)
        try requireHealthy(body.location != NSNotFound && body.length == (fixtureBody as NSString).length
                           && text.string.components(separatedBy: fixtureBody).count == 2,
                           "exact synthetic body must reach the production document")
        let selected = (text.string as NSString).range(of: "selected", options: [], range: body)
        try requireHealthy(selected.location != NSNotFound && selected.length == 8,
                           "exact selected word must be inside the synthetic body")
        text.setSelectedRange(selected)
        try requireHealthy(text.selectedRange() == selected, "fixture selection setup must be delivered")
    }

    private func requestMenu(_ text: TranscriptTextView) throws -> NSMenu {
        let before = text.string
        let body = (before as NSString).range(of: fixtureBody)
        try requireHealthy(body.location != NSNotFound && body.length == (fixtureBody as NSString).length
                           && before.components(separatedBy: fixtureBody).count == 2,
                           "exact synthetic body must still be present before native open")
        let selectedWord = (before as NSString).range(of: "selected", options: [], range: body)
        try requireHealthy(text.selectedRange() == selectedWord && selectedWord.length == 8,
                           "menu treatment must target the exact selected word")
        let window = try XCTUnwrap(text.window, "INSTRUMENT_INVALID: native view must have its fixture window")
        let layout = try XCTUnwrap(text.layoutManager, "INSTRUMENT_INVALID: real layout manager required")
        let container = try XCTUnwrap(text.textContainer, "INSTRUMENT_INVALID: real text container required")
        try requireHealthy(window.isVisible && !window.isKeyWindow && !window.isMainWindow,
                           "window must be mounted offscreen without owner focus")
        try requireHealthy(text.bounds.width > 0 && text.bounds.height > 0 && container.size.width > 0,
                           "nonempty native/container geometry is required")
        layout.ensureLayout(for: container)
        let glyphs = layout.glyphRange(forCharacterRange: text.selectedRange(), actualCharacterRange: nil)
        let selected = layout.boundingRect(forGlyphRange: glyphs, in: container)
        try requireHealthy(layout.numberOfGlyphs > 0 && glyphs.length > 0,
                           "selected treatment must reach actual production glyph layout")
        try requireHealthy(selected.width > 0 && selected.height > 0
                           && selected.minX.isFinite && selected.minY.isFinite
                           && selected.width.isFinite && selected.height.isFinite,
                           "selected-word glyph rectangle must be nonempty and finite")
        let point = text.convert(NSPoint(x: text.textContainerOrigin.x + selected.midX,
                                        y: text.textContainerOrigin.y + selected.midY), to: nil)
        let event = try XCTUnwrap(NSEvent.mouseEvent(with: .rightMouseDown,
            location: point, modifierFlags: [], timestamp: 0,
            windowNumber: window.windowNumber, context: nil, eventNumber: 1, clickCount: 1, pressure: 1),
            "INSTRUMENT_INVALID: bounded synthetic native menu event required")
        try requireHealthy(event.type == .rightMouseDown && event.windowNumber == window.windowNumber
                           && event.locationInWindow == point, "event must carry exact selected-word treatment")
        // Direct construction only: no event delivery or NSMenu tracking.
        let menu = try XCTUnwrap(text.menu(for: event), "INSTRUMENT_INVALID: real native menu required")
        // These healthy SAME-MENU controls must complete BEFORE any throwing
        // lookup of the deliberately missing history capability in bootstrap.
        try requireHealthy(menu.items.contains { $0.action == #selector(NSText.copy(_:)) },
                           "same selected native menu must retain Copy responder command")
        let appearance = menu.items.filter { $0.title == "Appearance (All Chats)" }
        try requireHealthy(appearance.count == 1 && (appearance[0].submenu?.numberOfItems ?? 0) > 0,
                           "same native menu must contain one populated Appearance submenu")
        try requireHealthy(text.selectedRange() == selectedWord && text.string == before,
                           "native construction must preserve exact selected range and document")
        try marker("HISTORY_MENU_HEALTHY schema=2 nativeType=\(NSStringFromClass(type(of: text))) bodyExact=true selectedWordExact=true layoutGlyphs=\(layout.numberOfGlyphs) selectedGlyphs=\(glyphs.length) selectedWidth=\(selected.width) selectedHeight=\(selected.height) eventExact=true nativeCopy=true appearanceCount=1 selectionUnchanged=true bodyUnchanged=true")
        return menu
    }

    private func assertMountedProductionConsumer(_ renderer: Renderer) throws {
        let target = NSObject()
        var effects = 0
        let routes = Menu.Routes(scope: scope(target), isCurrent: { true },
                                 find: { effects += 1 }, latest: { effects += 1 })
        try withHost(renderer, routes: routes) { _, text, _ in
            let selected = (text.string as NSString).range(of: "selected")
            XCTAssertNotEqual(selected.location, NSNotFound)
            text.setSelectedRange(selected)
            let before = text.string, beforeEffects = effects
            let menu = try requestMenu(text)
            try requireHealthy(effects == beforeEffects,
                               "construction must not dispatch callbacks before the missing-row probe")
            try marker("HISTORY_MENU_BOOTSTRAP_BEFORE_LOOKUP schema=2 renderer=\(renderer) healthySameMenu=true callbackEffects=0")
            let find = try item(.findInConversation, in: menu)
            XCTAssertTrue(find.isEnabled)
            XCTAssertTrue(try item(.goToLatest, in: menu).isEnabled)
            XCTAssertTrue(menu.items.contains { $0.action == #selector(NSText.copy(_:)) })
            XCTAssertEqual(menu.items.filter { $0.title == "Appearance (All Chats)" }.count, 1)
            XCTAssertEqual(text.selectedRange(), selected)
            XCTAssertEqual(text.string, before)
            XCTAssertEqual(effects, beforeEffects)
            try invoke(item(.findInConversation, in: menu))
            XCTAssertEqual(effects, beforeEffects + 1)
        }
    }

    func testMountedDocumentConsumerPresentsSuppliedRoutesAfterHealthyNativeControls() throws {
        try assertMountedProductionConsumer(.document)
    }

    func testMountedAppKitConsumerPresentsSuppliedRoutesAfterHealthyNativeControls() throws {
        try assertMountedProductionConsumer(.appKit)
    }

    func testNativeOpenReadsInactiveToActiveWitnessWithoutARootObserverOrRerender() throws {
        let target = NSObject()
        var current = false, effects = 0
        let routes = Menu.Routes(scope: scope(target), isCurrent: { current }, find: { effects += 1 })
        for renderer in Renderer.allCases {
            current = false
            try withHost(renderer, routes: routes) { _, text, _ in
                let inactive = try requestMenu(text)
                let disabled = try item(.findInConversation, in: inactive)
                XCTAssertFalse(disabled.isEnabled)
                XCTAssertEqual(disabled.toolTip, "This conversation is no longer presented.")
                current = true // no host mutation: native menu-open reads the live memory witness
                let active = try requestMenu(text)
                XCTAssertTrue(try item(.findInConversation, in: active).isEnabled)
                let before = effects
                try invoke(item(.findInConversation, in: active))
                XCTAssertEqual(effects, before + 1)
            }
        }
    }

    func testEqualBodyUpdateRefreshesRoutesAndOldRetainedNativeMenuCannotRetarget() throws {
        let a = NSObject(), b = NSObject()
        var calls: [String] = []
        let first = Menu.Routes(scope: scope(a), isCurrent: { true }, find: { calls.append("a") })
        let next = Menu.Routes(scope: scope(b), isCurrent: { true }, find: { calls.append("b") })
        for renderer in Renderer.allCases {
            try withHost(renderer, routes: first) { host, text, defaults in
                let old = try item(.findInConversation, in: requestMenu(text))
                let storage = try XCTUnwrap(text.textStorage)
                let previousDelegate = storage.delegate
                let writes = StorageWrites()
                storage.delegate = writes
                defer { storage.delegate = previousDelegate }
                host.rootView = root(renderer, routes: next, defaults: defaults)
                host.layoutSubtreeIfNeeded()
                RunLoop.main.run(until: Date().addingTimeInterval(0.15))
                XCTAssertTrue(nativeView(in: host) === text, "opposite requires reused native consumer")
                XCTAssertEqual(writes.edits, 0, "same exact body/style must take the equal-key path while routes refresh")
                let current = try item(.findInConversation, in: requestMenu(text))
                let before = calls
                try invoke(old)
                XCTAssertEqual(calls, before, "native epoch refuses old target even when its supplied witness stays true")
                try invoke(current)
                XCTAssertEqual(calls, before + ["b"])
                // Going back to the same target must not revive the old mount epoch.
                host.rootView = root(renderer, routes: first, defaults: defaults)
                host.layoutSubtreeIfNeeded()
                RunLoop.main.run(until: Date().addingTimeInterval(0.15))
                let after = calls
                try invoke(old)
                XCTAssertEqual(calls, after)
            }
        }
    }

    func testActualDismantleRevokesRetainedNativeRoutes() throws {
        let target = NSObject()
        var effects = 0
        let routes = Menu.Routes(scope: scope(target), isCurrent: { true }, find: { effects += 1 })
        for renderer in Renderer.allCases {
            try withHost(renderer, routes: routes) { host, text, _ in
                let retained = try item(.findInConversation, in: requestMenu(text))
                let before = effects
                host.rootView = AnyView(EmptyView())
                host.layoutSubtreeIfNeeded()
                RunLoop.main.run(until: Date().addingTimeInterval(0.05))
                try invoke(retained)
                XCTAssertEqual(effects, before)
                XCTAssertNil(text.window, "actual mounted native consumer must be detached")
            }
        }
    }

    func testNilHistoryLatestWorksAndPresentationInstallationRetiresOldCallback() throws {
        let target = NSObject(), presentation = NSObject()
        var calls: [String] = []
        let parent = Menu.Routes(scope: scope(target), isCurrent: { true }, find: nil)
        let live = parent.withLatest { calls.append("live-nil-history") }
        let bound = parent.withLatest(presentation: presentation) { calls.append("bound-presentation") }
        XCTAssertTrue(live.snapshot().canGoToLatest)
        XCTAssertNotEqual(live.callbackIdentity, bound.callbackIdentity)
        for renderer in Renderer.allCases {
            try withHost(renderer, routes: live) { host, text, defaults in
                let retained = try item(.goToLatest, in: requestMenu(text))
                XCTAssertTrue(retained.isEnabled)
                let before = calls
                try invoke(retained)
                XCTAssertEqual(calls, before + ["live-nil-history"])
                host.rootView = root(renderer, routes: bound, defaults: defaults)
                host.layoutSubtreeIfNeeded()
                RunLoop.main.run(until: Date().addingTimeInterval(0.15))
                XCTAssertTrue(nativeView(in: host) === text)
                let after = calls
                try invoke(retained)
                XCTAssertEqual(calls, after, "same scope with newly bound presentation retires old nil-history callback")
                try invoke(item(.goToLatest, in: requestMenu(text)))
                XCTAssertEqual(calls, after + ["bound-presentation"])
            }
        }
    }

    func testSameScopeRefreshKeepsRetainedCallbacksBoundWhileFreshMenuUsesFreshRoutes() throws {
        let target = NSObject()
        var calls: [String] = []
        let first = Menu.Routes(scope: scope(target), isCurrent: { true }, find: { calls.append("captured") })
        let next = Menu.Routes(scope: scope(target), isCurrent: { true }, find: { calls.append("fresh") })
        XCTAssertEqual(first.callbackIdentity, next.callbackIdentity)
        for renderer in Renderer.allCases {
            try withHost(renderer, routes: first) { host, text, defaults in
                let retained = try item(.findInConversation, in: requestMenu(text))
                host.rootView = root(renderer, routes: next, defaults: defaults)
                host.layoutSubtreeIfNeeded()
                RunLoop.main.run(until: Date().addingTimeInterval(0.15))
                XCTAssertTrue(nativeView(in: host) === text)
                let before = calls
                try invoke(retained)
                try invoke(item(.findInConversation, in: requestMenu(text)))
                XCTAssertEqual(calls, before + ["captured", "fresh"],
                    "retained selection must not look up a new callback even for an unchanged scope")
            }
        }
    }

    func testUnroutedNativeFixtureKeepsAppearanceAndOmitsHistoryCapabilities() throws {
        for renderer in Renderer.allCases {
            try withHost(renderer, routes: nil) { _, text, _ in
                let menu = try requestMenu(text)
                XCTAssertFalse(menu.items.contains { $0.identifier?.rawValue.hasPrefix("chat.history.") == true })
                XCTAssertNotNil(menu.items.first { $0.title == "Appearance (All Chats)" })
            }
        }
    }
}
