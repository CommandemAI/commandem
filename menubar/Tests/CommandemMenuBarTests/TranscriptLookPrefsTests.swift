import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// U2 (context-menu design, "U2: canonical global transcript values"):
/// font family, line spacing, code wrap, transcript density.
@MainActor
final class TranscriptLookPrefsTests: XCTestCase {
    private typealias Look = TranscriptLookPrefs

    private func withDefaults(_ body: (UserDefaults, String) throws -> Void) throws {
        let suite = "transcript-look-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        try body(defaults, suite)
    }

    private func leaves(_ entries: [ContextMenuEntry<ChatAppearanceMenu.Action>])
        -> [ContextMenuAction<ChatAppearanceMenu.Action>] {
        entries.flatMap { e -> [ContextMenuAction<ChatAppearanceMenu.Action>] in
            switch e {
            case .action(let a): return [a]
            case .submenu(_, let c): return leaves(c)
            case .separator: return []
            }
        }
    }

    private func submenuTitles(_ entries: [ContextMenuEntry<ChatAppearanceMenu.Action>]) -> [String] {
        entries.flatMap { e -> [String] in
            if case .submenu(let t, let c) = e { return [t] + submenuTitles(c) }
            return []
        }
    }

    // MARK: schema / defaults

    func testAbsentKeysResolveToDocumentedDefaultsWithoutWriting() throws {
        try withDefaults { defaults, suite in
            let v = Look.Values.read(from: defaults)
            XCTAssertNil(v.family)
            XCTAssertEqual(v.lineSpacing, .standard)
            XCTAssertEqual(v.lineSpacing.points, 2)
            XCTAssertFalse(v.wrapCode)
            XCTAssertEqual(v.density, .relaxed)
            XCTAssertEqual(v.densityScale, 1.25)
            _ = ChatAppearanceMenu.entries(snapshot: .read(in: defaults), dispatch: { _ in })
            XCTAssertTrue((defaults.persistentDomain(forName: suite) ?? [:]).isEmpty,
                          "reading or building the menu must not write")
        }
    }

    func testPresetValuesMatchTheApprovedSchema() {
        XCTAssertEqual(Look.LineSpacing.allCases.map(\.points), [2, 4, 6])
        XCTAssertEqual(Look.Density.allCases.map(\.scale), [0.75, 1.0, 1.25])
        // The four U2 keys, then the five added by the look and colour work
        // (design review 11 and 14); both groups are cleared by a reset.
        XCTAssertEqual(Look.allKeys, ["commandem.chatFontFamily", "commandem.chatLineSpacing",
                                      "commandem.chatWrapCode", "commandem.chatTranscriptDensity",
                                      "commandem.chatUserFill", "commandem.chatAgentFill",
                                      "commandem.chatMeasure", "commandem.chatColumn",
                                      "commandem.chatColourLevel"])
    }

    func testMalformedValuesResolveToDefaultsAndLeaveRawValuesAlone() throws {
        try withDefaults { defaults, suite in
            defaults.set("loud", forKey: Look.lineSpacingKey)
            defaults.set(7, forKey: Look.densityKey)
            defaults.set("yes", forKey: Look.wrapCodeKey)
            defaults.set(String(repeating: "x", count: 129), forKey: Look.familyKey)
            let before = defaults.persistentDomain(forName: suite)! as NSDictionary
            let v = Look.Values.read(from: defaults)
            XCTAssertEqual(v.lineSpacing, .standard)
            XCTAssertEqual(v.density, .relaxed)
            XCTAssertFalse(v.wrapCode)
            XCTAssertNil(v.family)
            XCTAssertEqual(defaults.persistentDomain(forName: suite)! as NSDictionary, before)
        }
    }

    func testFamilyValidation() {
        XCTAssertEqual(Look.validFamily("  Georgia  "), "Georgia")
        XCTAssertNil(Look.validFamily(nil))
        XCTAssertNil(Look.validFamily("   "))
        XCTAssertNil(Look.validFamily("Geor\u{0007}gia"))
        XCTAssertNil(Look.validFamily(String(repeating: "a", count: 129)))
        XCTAssertNotNil(Look.validFamily(String(repeating: "a", count: 128)))
    }

    // MARK: menu

    func testMenuHasTheApprovedEntriesAndStaysBounded() throws {
        try withDefaults { defaults, _ in
            let entries = ChatAppearanceMenu.entries(snapshot: .read(in: defaults), dispatch: { _ in })
            let titles = submenuTitles(entries)
            for t in ["Font Design", "Font Family", "Text Size", "Line Spacing", "Transcript Density",
                      "Control Density (App-wide)"] {
                XCTAssertTrue(titles.contains(t), t)
            }
            let all = leaves(entries)
            XCTAssertTrue(all.contains { $0.id == .wrapCode && $0.title == "Wrap Code" })
            XCTAssertTrue(all.contains { $0.id == .chooseFontFamily && $0.title == "Choose Font\u{2026}" })
            XCTAssertEqual(all.first { $0.id == .useFontDesign }?.checked, true)
            XCTAssertEqual(all.filter { $0.id == .currentFontFamily }.count, 0, "no family selected, no status row")
        }
    }

    func testEveryNewChoiceWritesOnlyItsCanonicalKeyAndReopensChecked() throws {
        try withDefaults { defaults, suite in
            let choices: [(ChatAppearanceMenu.Action, String, String)] =
                Look.LineSpacing.allCases.map { (.lineSpacing($0.rawValue), Look.lineSpacingKey, $0.rawValue) }
                + Look.Density.allCases.map { (.transcriptDensity($0.rawValue), Look.densityKey, $0.rawValue) }
            for (action, key, value) in choices {
                defaults.removePersistentDomain(forName: suite)
                defaults.set("untouched", forKey: "synthetic.unrelated")
                XCTAssertTrue(ChatAppearanceMenu.perform(action, in: defaults))
                let persistent = defaults.persistentDomain(forName: suite) ?? [:]
                XCTAssertEqual(Set(persistent.keys), [key, "synthetic.unrelated"])
                XCTAssertEqual(persistent[key] as? String, value)
                let rebuilt = leaves(ChatAppearanceMenu.entries(snapshot: .read(in: defaults), dispatch: { _ in }))
                XCTAssertEqual(rebuilt.first { $0.id == action }?.checked, true, "\(action)")
            }
            // Transcript density never touches the app-wide control density.
            XCTAssertNil(defaults.object(forKey: ControlDensityPrefs.key))
        }
    }

    func testInvalidPresetsAreRefusedWithoutWriting() throws {
        try withDefaults { defaults, suite in
            XCTAssertFalse(ChatAppearanceMenu.perform(.lineSpacing("huge"), in: defaults))
            XCTAssertFalse(ChatAppearanceMenu.perform(.transcriptDensity("large"), in: defaults))
            XCTAssertFalse(ChatAppearanceMenu.perform(.currentFontFamily, in: defaults))
            XCTAssertTrue((defaults.persistentDomain(forName: suite) ?? [:]).isEmpty)
        }
    }

    func testWrapCodeTogglesFromTheValueReadAtSelectionTime() throws {
        try withDefaults { defaults, _ in
            let stale = ChatAppearanceMenu.Snapshot.read(in: defaults) // opened with wrap off
            _ = stale
            defaults.set(true, forKey: Look.wrapCodeKey)              // changed elsewhere meanwhile
            XCTAssertTrue(ChatAppearanceMenu.perform(.wrapCode, in: defaults))
            XCTAssertEqual(defaults.object(forKey: Look.wrapCodeKey) as? Bool, false)
        }
    }

    func testChooseFontOpensThePanelRouteOnlyAndCancelWritesNothing() throws {
        try withDefaults { defaults, suite in
            var opened = 0
            XCTAssertTrue(ChatAppearanceMenu.perform(.chooseFontFamily, in: defaults, chooseFont: { opened += 1 }))
            XCTAssertEqual(opened, 1)
            XCTAssertTrue((defaults.persistentDomain(forName: suite) ?? [:]).isEmpty,
                          "a panel that is dismissed without a selection persists nothing")
        }
    }

    func testPanelSelectionPersistsOnlyTheFamilyAndUseFontDesignRemovesOnlyThatKey() throws {
        try withDefaults { defaults, suite in
            defaults.set("Serif", forKey: ChatAppearancePrefs.designKey)
            defaults.set("130", forKey: ChatAppearancePrefs.sizeKey)
            let coordinator = TranscriptFontPanelCoordinator.shared
            let saved = coordinator.defaults
            defer { coordinator.defaults = saved }
            coordinator.defaults = defaults
            coordinator.select("   ")
            XCTAssertNil(defaults.object(forKey: Look.familyKey))
            coordinator.select(" Georgia ")
            XCTAssertEqual(defaults.string(forKey: Look.familyKey), "Georgia")
            XCTAssertEqual(defaults.string(forKey: ChatAppearancePrefs.designKey), "Serif")
            XCTAssertEqual(defaults.string(forKey: ChatAppearancePrefs.sizeKey), "130")
            let withFamily = leaves(ChatAppearanceMenu.entries(snapshot: .read(in: defaults), dispatch: { _ in }))
            let status = try XCTUnwrap(withFamily.first { $0.id == .currentFontFamily })
            XCTAssertEqual(status.title, "Georgia")
            XCTAssertFalse(withFamily.first { $0.id == .useFontDesign }?.checked ?? true)
            XCTAssertTrue(ChatAppearanceMenu.perform(.useFontDesign, in: defaults))
            XCTAssertEqual(Set((defaults.persistentDomain(forName: suite) ?? [:]).keys),
                           [ChatAppearancePrefs.designKey, ChatAppearancePrefs.sizeKey])
        }
    }

    func testMissingFamilyKeepsTheSelectionAndSaysItIsUnavailable() throws {
        try withDefaults { defaults, _ in
            let ghost = "NoSuchFamilyForCommandemTests"
            defaults.set(ghost, forKey: Look.familyKey)
            defaults.set("Rounded", forKey: ChatAppearancePrefs.designKey)
            let all = leaves(ChatAppearanceMenu.entries(snapshot: .read(in: defaults), dispatch: { _ in }))
            let status = try XCTUnwrap(all.first { $0.id == .currentFontFamily })
            XCTAssertEqual(status.title, "\(ghost) (unavailable; using Rounded)")
            XCTAssertEqual(defaults.string(forKey: Look.familyKey), ghost, "intent is not erased")
            var style = TranscriptDoc.Style(bodySize: 14, designName: "Rounded")
            style.apply(look: Look.Values.read(from: defaults))
            let plain = TranscriptDoc.Style(bodySize: 14, designName: "Rounded")
            XCTAssertEqual(style.body.fontName, plain.body.fontName, "falls back to the font design")
        }
    }

    // MARK: native document

    func testSelectedFamilySupersedesDesignInTheNativeBodyFont() {
        var style = TranscriptDoc.Style(bodySize: 14, designName: "Monospaced")
        let design = style.body.familyName
        style.familyName = "Georgia"
        XCTAssertEqual(style.body.familyName, "Georgia")
        XCTAssertNotEqual(style.body.familyName, design)
        XCTAssertEqual(style.body.pointSize, 14, "zoom stays authoritative")
    }

    private func fragment(_ text: String, _ configure: (inout TranscriptDoc.Style) -> Void = { _ in })
        -> NSAttributedString {
        var style = TranscriptDoc.Style(bodySize: 14, designName: "System")
        configure(&style)
        return TranscriptDoc.fragment(CommandemChat.ChatMessage(role: "assistant", text: text), style: style)
    }

    func testLineSpacingAppliesToProseAndCodeAndNeverChangesTheText() {
        let text = "Prose line.\n\n```swift\nlet a = 1\n```\n\nMore prose."
        let base = fragment(text)
        for (spacing, pts) in [(Look.LineSpacing.standard, 2.0), (.comfortable, 4.0), (.spacious, 6.0)] {
            let f = fragment(text) { $0.lineSpacing = spacing.points }
            XCTAssertEqual(f.string, base.string, "raw text/copy bytes and offsets do not move")
            var seen = 0
            f.enumerateAttribute(.paragraphStyle, in: NSRange(location: 0, length: f.length)) { v, _, _ in
                if let ps = v as? NSParagraphStyle { seen += 1; XCTAssertGreaterThanOrEqual(ps.lineSpacing, pts) }
            }
            XCTAssertGreaterThan(seen, 2)
        }
    }

    func testDensityScalesOnlyTheLeadingGapAndRegularIsIdentity() {
        func lead(_ f: NSAttributedString) -> CGFloat {
            (f.attribute(.paragraphStyle, at: 0, effectiveRange: nil) as? NSParagraphStyle)?
                .paragraphSpacingBefore ?? -1
        }
        let text = "Hello there."
        let regular = fragment(text)
        XCTAssertEqual(lead(fragment(text) { $0.densityScale = 1 }), lead(regular))
        XCTAssertGreaterThan(lead(regular), 0)
        XCTAssertEqual(lead(fragment(text) { $0.densityScale = 0.75 }), lead(regular) * 0.75, accuracy: 0.001)
        XCTAssertEqual(lead(fragment(text) { $0.densityScale = 1.25 }), lead(regular) * 1.25, accuracy: 0.001)
        XCTAssertEqual(fragment(text) { $0.densityScale = 1.25 }.string, regular.string)
    }

    func testLookIsPartOfTheFragmentCacheKeyAndStyleIdentity() {
        let m = CommandemChat.ChatMessage(role: "assistant", text: "x")
        let base = TranscriptDoc.Style(bodySize: 14, designName: "System")
        var keys = Set([TranscriptDoc.fragmentKey(m, style: base)])
        for tweak: (inout TranscriptDoc.Style) -> Void in [
            { $0.familyName = "Georgia" }, { $0.lineSpacing = 4 }, { $0.densityScale = 0.75 },
        ] {
            var s = base; tweak(&s)
            XCTAssertNotEqual(s, base)
            XCTAssertTrue(keys.insert(TranscriptDoc.fragmentKey(m, style: s)).inserted)
        }
    }

    func testNeutralLookLeavesNonChatSurfacesUnchanged() {
        XCTAssertEqual(Look.Values.neutral.lineSpacingPoints, 0)
        var style = TranscriptDoc.Style(bodySize: 12, designName: "default")
        let before = style
        style.apply(look: .neutral)
        XCTAssertEqual(style, before)
    }

    // MARK: SwiftUI code wrap

    func testWrapCodeWrapsLongTokensAndOffKeepsASingleLine() {
        _ = NSApplication.shared // SyntaxHighlight.highlight(code:language:) reads NSApp.effectiveAppearance
        let long = "let x = " + String(repeating: "abcdefghij", count: 30)
        func height(wrap: Bool) -> CGFloat {
            let view = MarkdownText.CodeBlockView.codeBody(code: long, language: nil, showLineNumbers: false,
                                                           wrap: wrap)
                .frame(width: 240, alignment: .topLeading)
            let host = NSHostingView(rootView: view)
            host.frame = NSRect(x: 0, y: 0, width: 240, height: 10)
            host.layoutSubtreeIfNeeded()
            return host.fittingSize.height
        }
        let off = height(wrap: false)
        let on = height(wrap: true)
        XCTAssertGreaterThan(on, off * 2, "wrapped code occupies several rows (on=\(on) off=\(off))")
    }
}
