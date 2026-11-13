import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

#if DEBUG
/// Same real representable pipeline in both arms. This isolates native super
/// menu construction from the custom override; it is not a vanilla-class test.
@MainActor
final class ComposerNativeSuperDiagnosticTests: XCTestCase {
    private final class FixtureWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ rect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: rect.size)
        }
    }
    private final class Probe {
        var draft = "committed draft"
        var calls = 0
        var binding: Binding<String> { Binding(get: { self.draft }, set: { self.draft = $0 }) }
    }
    private struct Root: View {
        let probe: Probe
        let namespace: String
        var body: some View {
            ComposerField(text: probe.binding, placeholder: "Synthetic composer", isEnabled: true,
                onSend: { probe.calls += 1 }, onManualClear: { probe.calls += 1 },
                onRecall: { probe.calls += 1 }, onRecallForward: { probe.calls += 1 },
                onRecallCancel: { probe.calls += 1 }, flushKey: namespace,
                allowsMirroredTransfer: true, onFlushPersist: { probe.calls += 1 },
                contextMenuScopeKey: "owner-one", onAttachImage: { probe.calls += 1 },
                onOpenQuickActions: { probe.calls += 1 }, onDiscoverRecipes: { probe.calls += 1 })
                .frame(width: 600, height: 120)
        }
    }
    private struct Fixture {
        let host: NSHostingView<Root>
        let window: FixtureWindow
        let editor: ComposerTextView
        let scroll: NSScrollView
        let coordinator: ComposerField.Coordinator
        let probe: Probe
        func close() {
            ComposerField.dismantleNSView(scroll, coordinator: coordinator)
            window.orderOut(nil); window.contentView = nil; window.close()
        }
    }
    private func find(_ view: NSView) -> ComposerTextView? {
        if let result = view as? ComposerTextView { return result }
        return view.subviews.lazy.compactMap { self.find($0) }.first
    }
    private func mount() throws -> Fixture {
        let probe = Probe(), namespace = "composer-native-super-synthetic-" + UUID().uuidString
        let host = NSHostingView(rootView: Root(probe: probe, namespace: namespace))
        host.frame = NSRect(x: 0, y: 0, width: 600, height: 120)
        let window = FixtureWindow(contentRect: host.frame, styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
        window.contentView = host; window.setIsVisible(true)
        host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.05))
        host.layoutSubtreeIfNeeded()
        do {
            let editor = try XCTUnwrap(find(host)), scroll = try XCTUnwrap(editor.enclosingScrollView)
            let coordinator = try XCTUnwrap(editor.delegate as? ComposerField.Coordinator)
            return .init(host: host, window: window, editor: editor, scroll: scroll,
                         coordinator: coordinator, probe: probe)
        } catch {
            window.orderOut(nil); window.contentView = nil; window.close()
            throw error
        }
    }
    private func rect(_ r: NSRect) -> [Double] { [r.minX, r.minY, r.width, r.height].map { Double($0) } }
    private func geometry(_ v: NSTextView) throws -> [String: Any] {
        let lm = try XCTUnwrap(v.layoutManager), tc = try XCTUnwrap(v.textContainer)
        lm.ensureLayout(for: tc)
        return ["frame": rect(v.frame), "bounds": rect(v.bounds), "visible": rect(v.visibleRect),
            "inset": [Double(v.textContainerInset.width), Double(v.textContainerInset.height)],
            "origin": [Double(v.textContainerOrigin.x), Double(v.textContainerOrigin.y)],
            "container": [Double(tc.containerSize.width), Double(tc.containerSize.height)],
            "padding": Double(tc.lineFragmentPadding), "used": rect(lm.usedRect(for: tc)),
            "layoutClass": String(describing: type(of: lm)), "containerClass": String(describing: type(of: tc)),
            "flags": [v.isEditable, v.isSelectable, v.isRichText, v.allowsUndo, v.isFlipped,
                      v.hasMarkedText(), v.isFieldEditor, v.isVerticallyResizable, v.isHorizontallyResizable,
                      tc.widthTracksTextView, tc.heightTracksTextView,
                      v.isAutomaticQuoteSubstitutionEnabled, v.isAutomaticDashSubstitutionEnabled,
                      v.isAutomaticTextCompletionEnabled],
            "min": [Double(v.minSize.width), Double(v.minSize.height)],
            "max": [Double(v.maxSize.width), Double(v.maxSize.height)],
            "mask": v.autoresizingMask.rawValue, "affinity": v.selectionAffinity.rawValue,
            "granularity": v.selectionGranularity.rawValue]
    }

    /// Immutable values only: no NSMenu/NSMenuItem is retained by a snapshot.
    private struct MenuRow: Equatable {
        let identifier: String?
        let selector: String?
        let title: String
        let enabled: Bool
        let depth: Int
        var record: [String: Any] {
            ["id": identifier ?? "", "selector": selector ?? "", "title": title,
             "enabled": enabled, "depth": depth]
        }
    }
    private struct MenuSnapshot {
        let rows: [MenuRow]
        let selection: NSRange
        let overflow: Bool
        var ownedIDs: [String] {
            rows.compactMap(\.identifier).filter { $0.hasPrefix("composer.context.") }
        }
        var selectors: [String] { rows.compactMap(\.selector) }
        var record: [String: Any] {
            ["rows": rows.map(\.record), "ownedIDs": ownedIDs, "overflow": overflow,
             "selection": [selection.location, selection.length]]
        }
    }
    private func snapshot(_ menu: NSMenu, editor: NSTextView) -> MenuSnapshot {
        var visited = 0
        var overflow = false
        func rows(_ menu: NSMenu, depth: Int) -> [MenuRow] {
            guard depth < 8 else { overflow = true; return [] }
            var result: [MenuRow] = []
            for item in menu.items {
                guard visited < 256 else { overflow = true; break }
                visited += 1
                result.append(MenuRow(identifier: item.identifier?.rawValue,
                    selector: item.action.map(NSStringFromSelector), title: item.title,
                    enabled: item.isEnabled, depth: depth))
                if let child = item.submenu { result += rows(child, depth: depth + 1) }
            }
            return result
        }
        let values = rows(menu, depth: 0)
        return .init(rows: values, selection: editor.selectedRange(), overflow: overflow)
    }
    private func emit(_ record: [String: Any]) throws {
        let data = try JSONSerialization.data(withJSONObject: record, options: [.sortedKeys])
        print("composer_native_super_diagnostic " + String(decoding: data, as: UTF8.self))
    }
    private func event(_ fixture: Fixture, point: NSPoint) throws -> NSEvent {
        try XCTUnwrap(NSEvent.mouseEvent(with: .rightMouseDown,
            location: fixture.editor.convert(point, to: nil), modifierFlags: [], timestamp: 0,
            windowNumber: fixture.window.windowNumber, context: nil, eventNumber: 1, clickCount: 1, pressure: 1))
    }
    private func hit(_ fixture: Fixture, point: NSPoint) -> Bool {
        let windowPoint = fixture.editor.convert(point, to: nil)
        let parentPoint = fixture.host.superview?.convert(windowPoint, from: nil)
            ?? fixture.host.convert(windowPoint, from: nil)
        return fixture.host.hitTest(parentPoint) === fixture.editor
    }
    private func diagnose(inside: Bool) throws {
        _ = NSApplication.shared
        let suite = "composer-native-super-diagnostic-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite)), prior = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = prior; defaults.removePersistentDomain(forName: suite) }
        // Both are fresh actual ComposerField hosts; namespaces differ only to
        // preserve each real registry owner's lifecycle. No vanilla Peer exists.
        let baseline = try mount(); defer { baseline.close() }
        let custom = try mount(); defer { custom.close() }
        let b = baseline.editor, c = custom.editor
        let body = NSAttributedString(attributedString: try XCTUnwrap(b.textStorage))
        let selected = (b.string as NSString).range(of: "draft")
        b.setSelectedRange(selected); c.setSelectedRange(selected)
        let bg = try geometry(b), cg = try geometry(c)
        let geometryMatch = NSDictionary(dictionary: bg).isEqual(to: cg)
        let bodyMatch = body.string == "committed draft" && b.textStorage?.isEqual(to: body) == true
            && c.textStorage?.isEqual(to: body) == true
            && NSDictionary(dictionary: b.typingAttributes).isEqual(to: c.typingAttributes)
        let rootMatch = ObjectIdentifier(type(of: baseline.host)) == ObjectIdentifier(type(of: custom.host))
            && ObjectIdentifier(type(of: b)) == ObjectIdentifier(type(of: c))
            && baseline.host.frame == custom.host.frame
        let responderMatch = (baseline.window.firstResponder === b) == (custom.window.firstResponder === c)
            && baseline.window.firstResponder.map { String(describing: type(of: $0)) }
                == custom.window.firstResponder.map { String(describing: type(of: $0)) }
        let windowMatch = baseline.window.frame == custom.window.frame
            && baseline.window.styleMask == custom.window.styleMask && baseline.window.level == custom.window.level
            && baseline.window.isVisible && custom.window.isVisible
            && !baseline.window.isKeyWindow && !baseline.window.isMainWindow
            && !custom.window.isKeyWindow && !custom.window.isMainWindow
            && baseline.scroll.frame == custom.scroll.frame && baseline.scroll.bounds == custom.scroll.bounds
            && baseline.scroll.contentView.frame == custom.scroll.contentView.frame
            && baseline.scroll.contentView.bounds == custom.scroll.contentView.bounds
            && baseline.scroll.documentVisibleRect == custom.scroll.documentVisibleRect
        let layout = try XCTUnwrap(b.layoutManager), container = try XCTUnwrap(b.textContainer)
        let glyph = layout.glyphRange(forCharacterRange: NSRange(location: selected.location + 1, length: 1),
                                      actualCharacterRange: nil)
        let glyphRect = layout.boundingRect(forGlyphRange: glyph, in: container)
        let point = inside ? NSPoint(x: glyphRect.midX + b.textContainerOrigin.x,
                                    y: glyphRect.midY + b.textContainerOrigin.y) : NSPoint(x: 5, y: 5)
        let indices = [b.characterIndexForInsertion(at: point), c.characterIndexForInsertion(at: point)]
        let insideDelivered = !inside || indices.allSatisfy { NSLocationInRange($0, selected) }
        let hitMatch = hit(baseline, point: point) && hit(custom, point: point)
            && b.convert(point, to: nil) == c.convert(point, to: nil)
        let matched = geometryMatch && bodyMatch && rootMatch && responderMatch && windowMatch && hitMatch
            && insideDelivered && selected == NSRange(location: 10, length: 5)
            && b.selectedRange() == selected && c.selectedRange() == selected
            && baseline.probe.calls == 0 && custom.probe.calls == 0
        try emit(["phase": "before", "inside": inside, "matched": matched,
            "geometry_match": geometryMatch, "body_match": bodyMatch, "root_match": rootMatch,
            "responder_match": responderMatch, "window_match": windowMatch, "hit_match": hitMatch,
            "inside_delivered": insideDelivered, "point": [Double(point.x), Double(point.y)], "indices": indices,
            "baseline_geometry": bg, "custom_geometry": cg,
            "baseline_calls": baseline.probe.calls, "custom_calls": custom.probe.calls])
        guard matched else { XCTFail("INSTRUMENT_INVALID: fresh actual composer arms did not match before menus"); return }

        // Direct-super MUST run first. Copy every value before the override can
        // append to an AppKit-cached shared NSMenu or submenu object.
        let native = try XCTUnwrap(b.nativeMenuForContextMenuDiagnostic(event(baseline, point: point)))
        let nativeBeforeCustom = snapshot(native, editor: b)
        let copySelector = NSStringFromSelector(#selector(NSText.copy(_:)))
        let pasteSelector = NSStringFromSelector(#selector(NSText.paste(_:)))
        let baselineDelivered = !nativeBeforeCustom.overflow && nativeBeforeCustom.ownedIDs.isEmpty
            && nativeBeforeCustom.selectors.contains(copySelector) && nativeBeforeCustom.selectors.contains(pasteSelector)
            && b.textStorage?.isEqual(to: body) == true && c.textStorage?.isEqual(to: body) == true
            && c.selectedRange() == selected && baseline.probe.calls == 0 && custom.probe.calls == 0
        try emit(["phase": "direct_super_before_custom", "inside": inside,
            "baseline_delivered": baselineDelivered, "snapshot": nativeBeforeCustom.record,
            "baseline_menu_identity": String(describing: ObjectIdentifier(native))])
        guard baselineDelivered else {
            XCTFail("INSTRUMENT_INVALID: native-super baseline was contaminated or healthy native controls failed")
            return
        }
        let customMenu = try XCTUnwrap(c.menu(for: event(custom, point: point)))
        let customSnapshot = snapshot(customMenu, editor: c)
        let nativeAfterCustom = snapshot(native, editor: b)
        let sharedOuterMenu = native === customMenu
        // A native plain-paste responder row suppresses only our equivalent
        // plain-paste descriptor. Every supplied optional route must still exist.
        var expectedIDs = Set(ComposerContextMenu.Action.allCases.map(\.menuIdentifier))
        if customSnapshot.selectors.contains(NSStringFromSelector(#selector(NSTextView.pasteAsPlainText(_:)))) {
            expectedIDs.remove(ComposerContextMenu.Action.pastePlainText.menuIdentifier)
        }
        let customPathDelivered = !customSnapshot.overflow && !nativeAfterCustom.overflow
            && Set(customSnapshot.ownedIDs) == expectedIDs
            && customSnapshot.ownedIDs.count == expectedIDs.count
        try emit(["phase": "after_both", "inside": inside, "order": ["direct-super", "override"],
            "shared_outer_menu": sharedOuterMenu,
            "baseline_live_rows_changed_after_custom": nativeBeforeCustom.rows != nativeAfterCustom.rows,
            "baseline_before_custom": nativeBeforeCustom.record, "baseline_live_after_custom": nativeAfterCustom.record,
            "custom": customSnapshot.record, "custom_path_delivered": customPathDelivered,
            "expected_custom_ids": expectedIDs.sorted(), "baseline_calls": baseline.probe.calls,
            "custom_calls": custom.probe.calls, "body_unchanged": b.textStorage?.isEqual(to: body) == true
                && c.textStorage?.isEqual(to: body) == true])
        guard customPathDelivered else {
            XCTFail("INSTRUMENT_INVALID: override lacked exact expected owned descriptors; paths not established")
            return
        }
        // Immutable native-before-custom snapshot is the comparison baseline,
        // even when the live menu later acquires our rows through AppKit reuse.
        XCTAssertTrue(nativeBeforeCustom.ownedIDs.isEmpty)
        XCTAssertTrue(customSnapshot.selectors.contains(copySelector))
        XCTAssertTrue(customSnapshot.selectors.contains(pasteSelector))
        XCTAssertEqual(b.selectedRange(), nativeBeforeCustom.selection,
                       "constructing the other host's menu must not alter the baseline editor")
        XCTAssertTrue(b.textStorage?.isEqual(to: body) == true && c.textStorage?.isEqual(to: body) == true)
        XCTAssertEqual(baseline.probe.draft, "committed draft"); XCTAssertEqual(custom.probe.draft, "committed draft")
        XCTAssertEqual(baseline.probe.calls, 0); XCTAssertEqual(custom.probe.calls, 0)
        let expected = inside ? NSRange(location: 10, length: 5) : NSRange(location: 0, length: 9)
        XCTAssertEqual(nativeBeforeCustom.selection, expected, "native-super must deliver the original event condition")
        XCTAssertEqual(customSnapshot.selection, expected, "override must independently deliver the same event condition")
    }
    func testOutsideSelectionEventMatchesActualNativeSuperclassWordSelection() throws { try diagnose(inside: false) }
    func testInsideSelectionEventMatchesActualNativeSuperclassPreservedSelection() throws { try diagnose(inside: true) }
}
#endif
