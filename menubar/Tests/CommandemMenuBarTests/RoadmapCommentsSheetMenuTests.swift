import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// External instrument proposal, not compiled/run. Requires the separately
/// source-reviewed DEBUG dependency seam; missing API is instrument INVALID.
@MainActor
final class RoadmapCommentsSheetMenuTests: XCTestCase {
    private enum Invalid: Error { case fixture(String) }
    private func need(_ value: @autoclosure () -> Bool, _ reason: String) throws {
        guard value() else {
            XCTFail("ROADMAP_SHEET_INSTRUMENT_INVALID: " + reason)
            throw Invalid.fixture(reason)
        }
    }
    private func emit(_ phase: String, _ fields: [String: Any] = [:]) throws {
        var record = fields
        record["phase"] = phase
        var data = Data("ROADMAP_SHEET_HEALTHY schema=1 ".utf8)
        data.append(try JSONSerialization.data(withJSONObject: record, options: [.sortedKeys]))
        data.append(0x0A)
        try FileHandle.standardOutput.write(contentsOf: data)
    }
    private final class Window: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
    }
    private actor FakeCLI {
        let expected: [String]
        let result: CommandemExec.Result
        private(set) var localCalls: [[String]] = []
        private(set) var syncCalls = 0
        private(set) var unexpectedCalls = 0
        init(expected: [String], result: CommandemExec.Result) {
            self.expected = expected
            self.result = result
        }
        func local(_ arguments: [String]) -> CommandemExec.Result {
            localCalls.append(arguments)
            guard arguments == expected && localCalls.count == 1 else {
                unexpectedCalls += 1
                return .init(ok: false, output: "", stderr: "unexpected synthetic request", exitCode: 1)
            }
            return result
        }
        func sync(_ arguments: [String], _ input: String?) -> CommandemExec.Result {
            syncCalls += 1
            unexpectedCalls += 1
            return .init(ok: false, output: "", stderr: "unexpected synthetic sync request", exitCode: 1)
        }
    }
    @MainActor
    private final class Fixture {
        let window: Window
        let host: NSHostingView<AnyView>
        // Keep the actual model/observers alive for exactly the mounted host.
        let model: CommandemModel
        init(tab: RoadmapTab, defaults: UserDefaults, fake: FakeCLI) {
            _ = NSApplication.shared
            let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
                synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
            model.commandemPath = nil
            let preview = RoadmapPreview(
                missions: [RoadmapMission(stableID: "m-sheet-fixture", title: "Synthetic sheet target", status: "next")],
                passed: 0, total: 0, failing: [],
                campaigns: [RoadmapCampaign(stableID: "c-sheet-fixture", title: "Synthetic sheet target", status: "next")])
            let dependencies = LocalCommentThreadFixtureDependencies(defaults: defaults,
                runner: { await fake.local($0) }, syncRunner: { await fake.sync($0, $1) })
            let root = RoadmapView(project: "synthetic-roadmap-sheet", model: model,
                preview: preview, previewSelect: tab == .missions ? 0 : nil, previewTab: tab, localCommentThreadFixture: dependencies)
                .defaultAppStorage(defaults)
                .environment(\.accessibilityEnabled, true)
            let host = NSHostingView(rootView: AnyView(root))
            host.frame = NSRect(x: 0, y: 0, width: 800, height: 700)
            let window = Window(contentRect: host.frame, styleMask: .borderless,
                backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
            window.contentView = host
            window.setIsVisible(true)
            host.layoutSubtreeIfNeeded()
            self.model = model
            self.host = host
            self.window = window
        }
        func close() {
            if let sheet = window.attachedSheet {
                window.endSheet(sheet)
                sheet.orderOut(nil)
                sheet.contentView = nil
                sheet.close()
            }
            window.orderOut(nil)
            window.contentView = nil
            window.close()
        }
    }
    private struct Link {
        let text: NSTextView
        let url: URL
        let range: NSRange
    }
    private func descendants(_ view: NSView) -> [NSView] {
        [view] + view.subviews.flatMap(descendants)
    }
    private func links(_ host: NSView, kind: String) -> [Link] {
        host.layoutSubtreeIfNeeded()
        var result: [Link] = []
        for text in descendants(host).compactMap({ $0 as? NSTextView }) {
            guard text.delegate is DecoratedDocInlineView.Coordinator, let storage = text.textStorage else { continue }
            storage.enumerateAttribute(.link, in: NSRange(location: 0, length: storage.length)) { value, range, _ in
                guard let url = value as? URL, url.scheme == "commandem", url.host == kind,
                      url.pathComponents.filter({ $0 != "/" }) == ["0"],
                      storage.attribute(DocDecor.itemIndexAttr, at: range.location, effectiveRange: nil) as? Int == 0
                else { return }
                result.append(Link(text: text, url: url, range: range))
            }
        }
        return result
    }
    private func waitFor(_ predicate: () throws -> Bool) async throws -> Bool {
        for _ in 0..<150 {
            if try predicate() { return true }
            try await Task.sleep(nanoseconds: 10_000_000)
        }
        return false
    }
    /// Only owned view descendants and their public child getters. No global AX,
    /// focus, parent traversal, action/press or private SwiftUI introspection.
    /// Getter materialization/availability is not assumed; absence refuses H2.
    private func hasUnavailableTitle(in root: NSView) throws -> Bool {
        // ContentUnavailableCompat publishes its title and description in one
        // combined public value. Require BOTH full canonical tokens in that
        // same value; never combine strings from separate nodes/getters.
        func matches(_ value: Any?) -> Bool {
            let text: String
            if let attributed = value as? NSAttributedString { text = attributed.string }
            else if let string = value as? String { text = string }
            else { return false }
            return text.contains(Self.unavailableTitle) && text.contains(Self.unavailableDescription)
        }
        var queue: [(NSObject, Int)] = [(root, 0)], cursor = 0
        var seen = Set<ObjectIdentifier>()
        var found = false
        while cursor < queue.count {
            let (node, depth) = queue[cursor]
            cursor += 1
            guard seen.insert(ObjectIdentifier(node)).inserted else { continue }
            try need(seen.count <= 256 && depth <= 16, "owned sheet AX observation exceeds bounds")
            try need(!(node is NSApplication) && !(node is NSWindow), "owned AX observation escaped view graph")
            if let view = node as? NSView {
                try need(view === root || view.isDescendant(of: root), "native observation escaped sheet root")
                if let text = view as? NSTextField, matches(text.stringValue) { found = true }
                if let text = view as? NSTextView, matches(text.string) { found = true }
            }
            // All queried selectors return Objective-C objects, not struct/Bool.
            for name in ["accessibilityLabel", "accessibilityTitle", "accessibilityValue"] {
                let selector = NSSelectorFromString(name)
                if node.responds(to: selector),
                   matches(node.perform(selector)?.takeUnretainedValue()) { found = true }
            }
            // Same public object-valued attribute routes as the calibrated
            // diagnostic census; no raw observed value leaves this helper.
            for attribute in [NSAccessibility.Attribute.description, .title, .value] {
                if matches(node.accessibilityAttributeValue(attribute)) { found = true }
            }
            var children: [NSObject] = []
            func append(_ values: NSArray?) throws {
                guard let values else { return }
                try need(values.count <= 64, "owned child getter exceeds bound")
                for value in values {
                    guard let child = value as? NSObject else {
                        try need(false, "non-object owned accessibility child")
                        return
                    }
                    children.append(child)
                }
            }
            if let ax = node as? any NSAccessibilityProtocol {
                try append(ax.accessibilityChildren() as NSArray?)
                try append(ax.accessibilityChildrenInNavigationOrder() as NSArray?)
            }
            for name in ["accessibilityChildren", "accessibilityChildrenInNavigationOrder", "accessibilityContents"] {
                let selector = NSSelectorFromString(name)
                if node.responds(to: selector) {
                    try append(node.perform(selector)?.takeUnretainedValue() as? NSArray)
                }
            }
            for attribute in [NSAccessibility.Attribute.children, .contents] {
                try append(node.accessibilityAttributeValue(attribute) as? NSArray)
            }
            if let view = node as? NSView { try append(view.subviews as NSArray) }
            for child in children {
                try need(queue.count < 2048, "owned observation edge queue exceeds bound")
                queue.append((child, depth + 1))
            }
        }
        return found
    }
    private static let unavailableTitle = "Comments unavailable"
    private static let unavailableDescription = "The thread could not be read. Your draft is kept. Retry refresh reads local comments only."
    /// Diagnostic reader only: no assertions, input or raw observed text. A
    /// bounded-reader refusal is recorded and cannot bypass the original guard.
    private func refusalCensus(in root: NSView) -> [String: Any] {
        var queue: [(NSObject, Int)] = [(root, 0)], cursor = 0
        var seen = Set<ObjectIdentifier>()
        var issue = "NONE"
        var stringReads = 0, attributedReads = 0, otherReads = 0
        var exactTitleReads = 0, exactDescriptionReads = 0, bothTokenReads = 0
        func inspect(_ value: Any?) {
            guard let value else { return }
            let text: String
            if let attributed = value as? NSAttributedString {
                attributedReads += 1
                text = attributed.string
            } else if let string = value as? String {
                stringReads += 1
                text = string
            } else { otherReads += 1; return }
            if text == Self.unavailableTitle { exactTitleReads += 1 }
            if text == Self.unavailableDescription { exactDescriptionReads += 1 }
            if text.contains(Self.unavailableTitle) && text.contains(Self.unavailableDescription) {
                bothTokenReads += 1
            }
        }
        while cursor < queue.count && issue == "NONE" {
            let (node, depth) = queue[cursor]
            cursor += 1
            guard seen.insert(ObjectIdentifier(node)).inserted else { continue }
            guard seen.count <= 256 && depth <= 16 else { issue = "NODE_OR_DEPTH_BOUND"; break }
            guard !(node is NSApplication) && !(node is NSWindow) else { issue = "OUTSIDE_VIEW_GRAPH"; break }
            if let view = node as? NSView {
                guard view === root || view.isDescendant(of: root) else { issue = "FOREIGN_NATIVE_VIEW"; break }
                if let text = view as? NSTextField { inspect(text.stringValue) }
                if let text = view as? NSTextView { inspect(text.string) }
            }
            for name in ["accessibilityLabel", "accessibilityTitle", "accessibilityValue"] {
                let selector = NSSelectorFromString(name)
                if node.responds(to: selector) {
                    inspect(node.perform(selector)?.takeUnretainedValue())
                }
            }
            for attribute in [NSAccessibility.Attribute.description, .title, .value] {
                inspect(node.accessibilityAttributeValue(attribute))
            }
            var children: [NSObject] = []
            func append(_ values: NSArray?) {
                guard issue == "NONE", let values else { return }
                guard values.count <= 64 else { issue = "CHILD_SOURCE_BOUND"; return }
                for value in values {
                    guard let child = value as? NSObject else { issue = "NONOBJECT_CHILD"; return }
                    children.append(child)
                }
            }
            if let ax = node as? any NSAccessibilityProtocol {
                append(ax.accessibilityChildren() as NSArray?)
                append(ax.accessibilityChildrenInNavigationOrder() as NSArray?)
            }
            for name in ["accessibilityChildren", "accessibilityChildrenInNavigationOrder", "accessibilityContents"] {
                let selector = NSSelectorFromString(name)
                if node.responds(to: selector) {
                    append(node.perform(selector)?.takeUnretainedValue() as? NSArray)
                }
            }
            for attribute in [NSAccessibility.Attribute.children, .contents] {
                append(node.accessibilityAttributeValue(attribute) as? NSArray)
            }
            if let view = node as? NSView { append(view.subviews as NSArray) }
            for child in children {
                guard queue.count < 2048 else { issue = "EDGE_QUEUE_BOUND"; break }
                queue.append((child, depth + 1))
            }
        }
        return ["readerStatus": issue == "NONE" ? "BOUNDED_COMPLETE" : "INVALID",
                "issue": issue, "visited": seen.count, "queuedEdges": queue.count,
                "stringReads": stringReads, "attributedStringReads": attributedReads, "otherValueReads": otherReads,
                "exactTitleStringReads": exactTitleReads, "exactDescriptionStringReads": exactDescriptionReads,
                "bothFullTokensStringReads": bothTokenReads]
    }
    private func refusalReaderReference(description: String) -> [String: Any] {
        // Independent component calibration only, not sheet/root equivalence.
        // Deliberately no pump/sleep/readiness retry: unavailable means UNKNOWN.
        let host = NSHostingView(rootView: AnyView(ContentUnavailableCompat(
            title: Self.unavailableTitle, systemImage: "exclamationmark.bubble", description: description)
            .frame(width: 620, height: 590).environment(\.accessibilityEnabled, true)))
        host.frame = NSRect(x: 0, y: 0, width: 620, height: 590)
        let window = Window(contentRect: host.frame, styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
        window.contentView = host
        window.setIsVisible(true)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        host.layoutSubtreeIfNeeded()
        let attached = window.contentView === host && host.window === window && window.isVisible
            && !window.isKeyWindow && !window.isMainWindow && host.bounds.width > 0 && host.bounds.height > 0
        let census = refusalCensus(in: host)
        return ["attachedNonKeyNonMain": attached, "census": census,
                "keyAfter": window.isKeyWindow, "mainAfter": window.isMainWindow,
                "addedPumps": 0, "addedWaits": 0]
    }
    private func syntheticTheme() -> LoadedTheme {
        let syntax = SyntaxColors(comment: "#777777", string: "#777777", keyword: "#777777",
            number: "#777777", function: "#777777", type: "#777777", variable: "#777777", constant: "#777777")
        return LoadedTheme(name: "fixture", appearance: "dark", background: "#111111",
            foreground: "#eeeeee", accent: "#777777", editorBackground: "#111111",
            editorForeground: "#eeeeee", terminalBackground: "#111111", terminalForeground: "#eeeeee",
            ansi: Array(repeating: "#777777", count: 16), status: nil, syntax: syntax, surfaces: nil, chrome: nil)
    }
    /// Real existing delegate preservation first, then actual AppKit native
    /// menu. Sentinel preservation does not claim AppKit publishes Services.
    private func commentsMenu(_ link: Link, fixture: Fixture, kind: String) throws -> NSMenu {
        let view = link.text
        let coordinator = try XCTUnwrap(view.delegate as? DecoratedDocInlineView.Coordinator)
        try need(view.window === fixture.window && fixture.window.contentView === fixture.host,
                 "menu target must be the actual mounted roadmap native document")
        try need(view.textStorage?.attribute(DocDecor.itemIndexAttr,
                    at: link.range.location, effectiveRange: nil) as? Int == 0,
                 "actual Comments link must lie in the exact synthetic item zero")
        let before = Data(view.string.utf8)
        view.setSelectedRange(link.range)
        let layout = try XCTUnwrap(view.layoutManager)
        let container = try XCTUnwrap(view.textContainer)
        layout.ensureLayout(for: container)
        let glyphs = layout.glyphRange(forCharacterRange: link.range, actualCharacterRange: nil)
        let bounds = layout.boundingRect(forGlyphRange: glyphs, in: container)
        try need(glyphs.length > 0 && bounds.width > 0 && bounds.height > 0
                 && bounds.minX.isFinite && bounds.minY.isFinite,
                 "actual inline Comments glyphs must have finite native geometry")
        // A range's union bounding-box midpoint need not map back into that
        // range. The matched native diagnostic admitted this first-glyph point.
        let firstGlyphRange = NSRange(location: glyphs.location, length: 1)
        let firstGlyphRect = layout.boundingRect(forGlyphRange: firstGlyphRange, in: container)
        try need(firstGlyphRect.width > 0 && firstGlyphRect.height > 0
                 && firstGlyphRect.minX.isFinite && firstGlyphRect.minY.isFinite
                 && firstGlyphRect.width.isFinite && firstGlyphRect.height.isFinite,
                 "first selected Comments glyph must have positive finite native geometry")
        let point = NSPoint(x: view.textContainerOrigin.x + firstGlyphRect.midX,
                            y: view.textContainerOrigin.y + firstGlyphRect.midY)
        try need(point.x.isFinite && point.y.isFinite,
                 "first selected Comments glyph must produce a finite native request point")
        let character = view.characterIndexForInsertion(at: point)
        try need(NSLocationInRange(character, link.range),
                 "native request point must land inside the exact inline Comments range")
        let event = try XCTUnwrap(NSEvent.mouseEvent(with: .rightMouseDown,
            location: view.convert(point, to: nil), modifierFlags: [], timestamp: 0,
            windowNumber: fixture.window.windowNumber, context: nil,
            eventNumber: 1, clickCount: 1, pressure: 1))
        // First exercise preservation in the REAL provider. A later native
        // request replaces its handler array; do not retain/use these old rows.
        let copy = NSMenuItem(title: "Synthetic Copy preservation", action: #selector(NSText.copy(_:)), keyEquivalent: "")
        let services = NSMenuItem(title: "Synthetic Services preservation", action: nil, keyEquivalent: "")
        let serviceChildren = NSMenu(title: "Synthetic Services preservation")
        services.submenu = serviceChildren
        let supplied = NSMenu(); supplied.addItem(copy); supplied.addItem(services)
        let preserved = try XCTUnwrap(coordinator.textView(view, menu: supplied, for: event, at: character))
        try need(preserved === supplied && preserved.items.contains { $0 === copy }
                 && preserved.items.contains { $0 === services } && services.submenu === serviceChildren
                 && copy.action == #selector(NSText.copy(_:)) && copy.target == nil,
                 "real native provider must preserve supplied responder Copy and Services identities")
        // THIS menu, not the injected preservation menu, is the capability probe.
        let native = try XCTUnwrap(view.menu(for: event), "INSTRUMENT_INVALID: actual AppKit native menu must exist")
        let pins = native.items.filter { $0.title == "Pin" }
        try need(pins.count == 1 && pins[0].isEnabled,
                 "actual mounted native roadmap menu must keep its original enabled Pin")
        let pinTarget = try XCTUnwrap(pins[0].target as? NSObject)
        let pinSelector = try XCTUnwrap(pins[0].action)
        try need(pinTarget.responds(to: pinSelector), "original Pin must have its actual installed handler")
        try need(native.items.contains { $0.action == #selector(NSText.copy(_:)) }
                 && view.selectedRange() == link.range && Data(view.string.utf8) == before,
                 "same actual native menu must retain Copy, selected range and rendered bytes")
        try need(!fixture.window.isKeyWindow && !fixture.window.isMainWindow
                 && fixture.window.attachedSheet == nil,
                 "menu construction cannot take focus or open a thread")
        try emit("nativeMenuHealthy", ["kind": kind, "actualNativeMenu": true,
            "exactItemIndex": 0, "originalPinInstalled": true, "nativeCopy": true,
            "suppliedCopyServicesIdentityRetained": true, "bodySelectionUnchanged": true,
            "pinSelected": false])
        return native
    }
    private func invokeNativeComments(_ menu: NSMenu) throws {
        // Explicit try binding outside XCTest autoclosures. A baseline missing
        // action terminates here, never enters actual sheet assertions.
        let comments = try XCTUnwrap(menu.items.first { $0.title == ConversationLanguage.comments },
            "MISSING_ROADMAP_COMMENTS_ACTION: actual mounted native menu")
        try need(menu.items.filter { $0.title == ConversationLanguage.comments }.count == 1
                 && comments.isEnabled, "exactly one enabled native Comments route must be installed")
        let target = try XCTUnwrap(comments.target as? NSObject)
        let selector = try XCTUnwrap(comments.action)
        try need(target.responds(to: selector), "native Comments item must retain its actual canonical handler")
        _ = target.perform(selector, with: comments)
    }
    /// Mission tab: the Missions document list selects a Mission and its actions
    /// live in the shared per-Mission menu (and the details panel, whose SwiftUI
    /// button is not reachable without global AX; both set the same
    /// localCommentTarget). Drive the real list's native right-click menu.
    private func missionList(in root: NSView) -> PlanMissionsTextView? {
        if let list = root as? PlanMissionsTextView { return list }
        for child in root.subviews { if let found = missionList(in: child) { return found } }
        return nil
    }
    private func hasPanelComments(in host: NSView) -> Bool {
        guard let list = missionList(in: host), let storage = list.textStorage else { return false }
        var found = false
        storage.enumerateAttribute(PlanMissionsDoc.missionIDAttr, in: NSRange(location: 0, length: storage.length)) { v, _, stop in
            if v is String { found = true; stop.pointee = true }
        }
        return found
    }
    private func pressPanelComments(in host: NSView) -> Bool {
        guard let list = missionList(in: host), let storage = list.textStorage,
              let layout = list.layoutManager, let container = list.textContainer,
              let window = host.window else { return false }
        list.layoutSubtreeIfNeeded()
        var location: Int?
        storage.enumerateAttribute(PlanMissionsDoc.missionIDAttr, in: NSRange(location: 0, length: storage.length)) { v, r, stop in
            if v is String { location = r.location; stop.pointee = true }
        }
        guard let at = location else { return false }
        let rect = layout.boundingRect(forGlyphRange: NSRange(location: layout.glyphIndexForCharacter(at: at), length: 1), in: container)
        let point = NSPoint(x: list.textContainerOrigin.x + rect.midX, y: list.textContainerOrigin.y + rect.midY)
        guard let event = NSEvent.mouseEvent(with: .rightMouseDown, location: list.convert(point, to: nil),
                modifierFlags: [], timestamp: 0, windowNumber: window.windowNumber, context: nil,
                eventNumber: 1, clickCount: 1, pressure: 1),
              let menu = list.menu(for: event),
              let item = menu.items.first(where: { $0.title == ConversationLanguage.comments }),
              item.isEnabled, let target = item.target as? NSObject, let action = item.action,
              target.responds(to: action) else { return false }
        _ = target.perform(action, with: item)
        return true
    }
    private func openNativeComments(_ link: Link, fixture: Fixture, kind: String,
                                    fake: FakeCLI, defaults: UserDefaults,
                                    draftKey: String, draft: String) async throws {
        let native = try commentsMenu(link, fixture: fixture, kind: kind)
        let constructionCalls = await fake.localCalls
        let constructionSync = await fake.syncCalls
        let constructionUnexpected = await fake.unexpectedCalls
        try need(constructionCalls.isEmpty && constructionSync == 0 && constructionUnexpected == 0
                 && defaults.string(forKey: draftKey)?.utf8.elementsEqual(draft.utf8) == true,
                 "actual native menu construction must preserve private draft and perform no CLI")
        try emit("beforeCommentsLookup", ["kind": kind, "healthySameMenu": true,
            "localReadCalls": 0, "syncCalls": 0, "unexpectedCalls": 0, "privateDraftExact": true])
        try invokeNativeComments(native)
        // No menu/handler reference is carried out of this selection helper
        // into the subsequent real sheet wait or fixture teardown.
    }
    private static let savedBody = "Synthetic canonical local thread body."
    private func exercise(tab: RoadmapTab, refusal: Bool) async throws {
        let suite = "roadmap-local-sheet-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let priorDefaults = TestPrefsOverride.active
        let priorTheme = ThemeStore.verificationOverride
        TestPrefsOverride.active = defaults
        ThemeStore.verificationOverride = syntheticTheme()
        defer {
            TestPrefsOverride.active = priorDefaults
            ThemeStore.verificationOverride = priorTheme
            defaults.removePersistentDomain(forName: suite)
        }
        let isMission = tab == .missions
        let kind = isMission ? "mission" : "campaign"
        let stableID = isMission ? "m-sheet-fixture" : "c-sheet-fixture"
        let draft = isMission ? "Private mission draft sentinel." : "Private campaign draft sentinel."
        let draftKey = "commandem.local-comment-draft.\(kind):synthetic-roadmap-sheet:\(stableID)"
        defaults.set(draft, forKey: draftKey)
        let expected = ["comment", "thread", "synthetic-roadmap-sheet", "--\(kind)-id", stableID, "--json"]
        let success = """
        {"local_comments":{"exists":true,"comments":[{
          "id":"comment-sheet-fixture","thread_id":"thread-sheet-fixture","revision":"revision-sheet-fixture",
          "body":"Synthetic canonical local thread body.","author":{"kind":"human","id":"fixture-author"},
          "created_at":"2026-11-01T00:00:00Z","tombstone":false}],"revisions":[]}}
        """
        let response = CommandemExec.Result(ok: !refusal, output: refusal ? "" : success,
            stderr: refusal ? "synthetic local read refusal" : "", exitCode: refusal ? 1 : 0)
        let fake = FakeCLI(expected: expected, result: response)
        let fixture = Fixture(tab: tab, defaults: defaults, fake: fake)
        defer { fixture.close() }
        let hostKind = isMission ? "localcommentmission" : "localcommentcampaign"
        if isMission {
            // Missions list + details panel: Comments is the panel's own button.
            let panelReady = try await waitFor { self.hasPanelComments(in: fixture.host) }
            try need(panelReady, "Missions list must expose the selected Mission line")
            try need(fixture.window.contentView === fixture.host && fixture.window.isVisible
                     && !fixture.window.isKeyWindow && !fixture.window.isMainWindow
                     && fixture.window.attachedSheet == nil, "actual private roadmap host must mount without focus or sheet")
            let before = await fake.localCalls, syncBefore = await fake.syncCalls
            try need(before.isEmpty && syncBefore == 0, "roadmap construction must not read/write local thread")
            try need(defaults.string(forKey: draftKey)?.utf8.elementsEqual(draft.utf8) == true,
                     "mounting must preserve the private draft")
            try need(pressPanelComments(in: fixture.host), "list Comments menu item must be enabled and invoked")
        } else {
            let mounted = try await waitFor { self.links(fixture.host, kind: hostKind).count == 1 }
            try need(mounted, "actual rendered inline target/link must be delivered exactly once")
            try need(fixture.window.contentView === fixture.host && fixture.host.window === fixture.window
                     && fixture.window.isVisible && !fixture.window.isKeyWindow && !fixture.window.isMainWindow
                     && fixture.window.attachedSheet == nil, "actual private roadmap host must mount without focus or sheet")
            let callsBefore = await fake.localCalls
            let syncBefore = await fake.syncCalls
            try need(callsBefore.isEmpty && syncBefore == 0, "roadmap construction must not read/write local thread")
            let link = try XCTUnwrap(links(fixture.host, kind: hostKind).first)
            try need(link.text.window === fixture.window, "actual rendered handler must belong to owned roadmap")
            try await openNativeComments(link, fixture: fixture, kind: kind,
                fake: fake, defaults: defaults, draftKey: draftKey, draft: draft)
        }
        // The selected REAL native item must attach the same canonical sheet;
        // no synthetic consumed Bool, AX press or direct callback substitute.
        let attached = try await waitFor { fixture.window.attachedSheet?.contentView != nil }
        try need(attached, "selected native Comments item must attach its real local-comment sheet; no detached fallback")
        let sheet = try XCTUnwrap(fixture.window.attachedSheet)
        let content = try XCTUnwrap(sheet.contentView)
        try need(sheet.sheetParent === fixture.window && content.window === sheet && sheet.isVisible
                 && !sheet.isKeyWindow && !sheet.isMainWindow
                 && !fixture.window.isKeyWindow && !fixture.window.isMainWindow,
                 "real sheet must attach to private parent without owner focus")
        try emit("attached", ["kind": kind, "actualAttachedSheet": true, "key": false, "main": false])
        // Never accept a counter-only/factory-only substitute for attachment.
        var lastInspection = 0, lastNativeTextCount = 0, lastEditableCount = 0
        var lastExactDraftAnyCount = 0, lastExactDraftEditableCount = 0
        var lastTitleAttempted = false
        var lastTitleResult: Bool?
        let settled = try await waitFor {
            content.layoutSubtreeIfNeeded()
            let texts = self.descendants(content).compactMap { $0 as? NSTextView }
            let hasDraft = texts.contains { $0.isEditable && $0.string.utf8.elementsEqual(draft.utf8) }
            if refusal {
                lastInspection += 1
                lastNativeTextCount = texts.count
                lastEditableCount = texts.filter { $0.isEditable }.count
                lastExactDraftAnyCount = texts.filter { $0.string.utf8.elementsEqual(draft.utf8) }.count
                lastExactDraftEditableCount = texts.filter {
                    $0.isEditable && $0.string.utf8.elementsEqual(draft.utf8)
                }.count
                lastTitleAttempted = hasDraft
                lastTitleResult = nil
                guard hasDraft else { return false }
                let titleResult = try self.hasUnavailableTitle(in: content)
                lastTitleResult = titleResult
                return titleResult
            }
            return hasDraft && texts.contains {
                $0.delegate is DecoratedDocView.Coordinator && $0.string.contains(Self.savedBody)
            }
        }
        if refusal {
            // Freeze the ORIGINAL predicate before any extra AX reference,
            // actor await, store read or observation. Never revise `settled`.
            try emit("h2PredicateFrozen", ["settled": settled, "inspection": lastInspection,
                "nativeTextCount": lastNativeTextCount, "editableTextCount": lastEditableCount,
                "exactDraftAnyCount": lastExactDraftAnyCount,
                "exactDraftEditableCount": lastExactDraftEditableCount,
                "hasDraft": lastExactDraftEditableCount > 0, "titleProbeAttempted": lastTitleAttempted,
                "titleProbeResult": lastTitleResult.map { $0 as Any } ?? NSNull()])
            let diagnosticCalls = await fake.localCalls
            let diagnosticSync = await fake.syncCalls
            let diagnosticUnexpected = await fake.unexpectedCalls
            let storedDraft = defaults.string(forKey: draftKey)
            try emit("h2TransportStoreAfterFreeze", ["localReadCalls": diagnosticCalls.count,
                "expectedArgv": expected, "exactExpectedArgv": diagnosticCalls == [expected],
                "perCallExactExpectedArgv": diagnosticCalls.map { $0 == expected }, "syncCalls": diagnosticSync,
                "unexpectedCalls": diagnosticUnexpected, "expectedPrivateKeyPresent": storedDraft != nil,
                "privateDraftExact": storedDraft?.utf8.elementsEqual(draft.utf8) == true,
                "privateDraftUTF8Bytes": storedDraft?.utf8.count ?? 0,
                "settledUnchanged": settled])
            try emit("h2OwnedRefusalCensus", ["observationAfterPredicateFreeze": true,
                "attached": sheet.sheetParent === fixture.window && content.window === sheet,
                "key": sheet.isKeyWindow || fixture.window.isKeyWindow,
                "main": sheet.isMainWindow || fixture.window.isMainWindow,
                "census": refusalCensus(in: content)])
            let positive = refusalReaderReference(description: Self.unavailableDescription)
            let opposite = refusalReaderReference(description: "Synthetic distinct-description opposite.")
            try emit("h2ReaderCalibration", ["positive": positive, "distinctDescriptionOpposite": opposite,
                "originalSettledStillFrozen": settled])
        }
        try need(settled, "real sheet must expose exact private draft and expected loaded/refused body; unobservable UI is INVALID")
        let callsAfter = await fake.localCalls
        let syncAfter = await fake.syncCalls
        let unexpected = await fake.unexpectedCalls
        try need(callsAfter == [expected] && syncAfter == 0 && unexpected == 0,
                 "real sheet task/model must issue exactly the durable-target fake local read, never sync/write/other CLI")
        try need(defaults.string(forKey: draftKey)?.utf8.elementsEqual(draft.utf8) == true,
                 "opening/success/refusal must preserve only the private seeded draft")
        if refusal {
            let text = descendants(content).compactMap { $0 as? NSTextView }.map(\.string).joined(separator: "\n")
            try need(!text.contains(Self.savedBody), "refusal cannot display a success response from another arm")
        }
        try need(!sheet.isKeyWindow && !sheet.isMainWindow
                 && !fixture.window.isKeyWindow && !fixture.window.isMainWindow,
                 "no owner focus may be taken while settling the actual sheet")
        try emit("complete", ["kind": kind, "actualAttachedSheet": true, "privateDraftPreserved": true,
            "exactLocalReadCalls": 1, "syncCalls": 0, "unexpectedCalls": 0,
            "expectedUI": refusal ? "REFUSED" : "LOADED", "canonicalWritesAttempted": false])
    }
    func testMissionNativeCommentsOpensActualSheetThroughFakeLocalReadAndPrivateDraft() async throws {
        try await exercise(tab: .missions, refusal: false)
    }
    func testCampaignNativeCommentsReadRefusalKeepsActualSheetAndPrivateDraft() async throws {
        try await exercise(tab: .campaigns, refusal: true)
    }
}
