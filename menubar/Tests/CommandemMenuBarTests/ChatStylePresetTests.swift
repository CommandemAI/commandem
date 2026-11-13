import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

final class ChatStylePresetTests: XCTestCase {
    private var defaults: UserDefaults!
    private var suite: String!

    override func setUp() {
        suite = "commandem-style-tests-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suite)!
        defaults.removePersistentDomain(forName: suite)
    }

    override func tearDown() {
        defaults.removePersistentDomain(forName: suite)
        defaults = nil
    }

    func testUnsetPreferencesMatchTheConversationDefault() {
        // Owner decision: the default look is Conversation (soft bubbles).
        XCTAssertEqual(ChatStylePreset.current(in: defaults), .conversation)
        XCTAssertEqual(ChatStylePreset.conversation.values, ChatStylePreset.Values())
        XCTAssertEqual(ChatStylePreset.conversation.values.radius, 14)
        XCTAssertEqual(ChatStylePreset.conversation.values.longUserStyle, "block")
        let look = TranscriptLookPrefs.Values.read(from: defaults)
        XCTAssertEqual(look.userFill, .tint)
        XCTAssertEqual(look.agentFill, .soft)
        XCTAssertEqual(look.column, .centered)
        XCTAssertEqual(look.measure, 680)
        XCTAssertEqual(look.colour, .vivid)
        // Raw (unset @AppStorage) values resolve to the same look.
        XCTAssertEqual(TranscriptLookPrefs.Values(familyRaw: "", lineSpacingRaw: "", wrapCode: false, densityRaw: "",
                                                  measure: TranscriptLookPrefs.chatDefaultMeasure).userFill, .tint)
    }

    func testApplyEachPresetOverwritesCustomValuesAndRoundTrips() {
        for preset in ChatStylePreset.allCases {
            defaults.set("unknown", forKey: ChatAppearancePrefs.colorKey)
            defaults.set(false, forKey: ChatAppearancePrefs.senderKey)
            preset.apply(to: defaults)
            XCTAssertEqual(ChatStylePreset.current(in: defaults), preset)
            XCTAssertEqual(ChatStylePreset.Values.read(from: defaults), preset.values)
            XCTAssertTrue(ChatAppearancePrefs.bubbleColors.contains(preset.values.color))
            XCTAssertTrue(ChatAppearancePrefs.fontDesigns.contains(preset.values.design))
            XCTAssertTrue(ChatAppearancePrefs.fontSizes.contains(preset.values.size))
            XCTAssertTrue(ChatAppearancePrefs.animationSpeeds.contains(preset.values.speed))
        }
    }

    func testEveryBundledControlCanMakeTheStyleCustomWithoutReasserting() {
        let edits: [(String, Any)] = [
            (ChatAppearancePrefs.colorKey, "Green"),
            (ChatAppearancePrefs.designKey, "Serif"),
            (ChatAppearancePrefs.sizeKey, "110"),
            (ChatAppearancePrefs.speedKey, "Slow"),
            (ChatAppearancePrefs.senderKey, false),
            (ChatAppearancePrefs.stampKey, false),
            (ChatAppearancePrefs.showThinkingKey, false),
            (ChatAppearancePrefs.foldStepsKey, false),
            (ChatAppearancePrefs.bubbleRadiusKey, 15.0),
            (ChatAppearancePrefs.inlineActionsKey, true),
            (ChatAppearancePrefs.thinkingIconKey, "custom"),
            (ChatAppearancePrefs.longUserStyleKey, "pills"),
            // Values no preset uses, so the change is a real departure from each.
            (TranscriptLookPrefs.userFillKey, "custom-fill"),
            (TranscriptLookPrefs.agentFillKey, "custom-fill"),
            (TranscriptLookPrefs.measureKey, 555.0),
            (TranscriptLookPrefs.columnKey, "custom-column"),
            (TranscriptLookPrefs.lineSpacingKey, "spacious"),
            (TranscriptLookPrefs.densityKey, "relaxed"),
        ]
        XCTAssertEqual(Set(edits.map(\.0)), Set(ChatStylePreset.managedKeys))
        for preset in ChatStylePreset.allCases {
            for (key, value) in edits {
                preset.apply(to: defaults)
                defaults.set(value, forKey: key)
                XCTAssertNil(ChatStylePreset.current(in: defaults), "\(preset): \(key)")
                XCTAssertEqual(defaults.object(forKey: key) as? NSObject, value as? NSObject,
                               "detecting Custom must not rewrite the user's change")
            }
        }
    }

    func testTheOriginalThreePresetsKeepTheirExactValues() {
        // Adding the three new looks must not move today's presets.
        func old(_ v: inout ChatStylePreset.Values) {
            v.userFill = "solid"; v.agentFill = "none"; v.measure = 0; v.column = "leading"
        }
        var b = ChatStylePreset.Values(); old(&b)
        XCTAssertEqual(ChatStylePreset.bubbles.values, b)
        b.color = "None"; b.design = "Monospaced"; b.radius = 0; b.longUserStyle = "document"
        XCTAssertEqual(ChatStylePreset.vsCode.values, b)
        var c = ChatStylePreset.Values(); old(&c); c.size = "90"; c.speed = "Fast"
        XCTAssertEqual(ChatStylePreset.compact.values, c)
        XCTAssertEqual(ChatStylePreset.allCases.prefix(3).map(\.rawValue), ["bubbles", "vsCode", "compact"])
    }

    func testTheNewLooksAreDistinctAndOnlyChangeTheStructuralKeysTheyOwn() {
        let looks: [ChatStylePreset] = [.page, .conversation, .console]
        for p in looks {
            p.apply(to: defaults)
            XCTAssertEqual(ChatStylePreset.current(in: defaults), p, p.name)
            let v = TranscriptLookPrefs.Values.read(from: defaults)
            XCTAssertEqual(v.measure, CGFloat(p.values.measure), p.name)
            XCTAssertGreaterThan(v.measure, 0)
        }
        ChatStylePreset.page.apply(to: defaults)
        XCTAssertEqual(TranscriptLookPrefs.Values.read(from: defaults).userFill, .stripe)
        XCTAssertEqual(TranscriptLookPrefs.Values.read(from: defaults).column, .centered)
        ChatStylePreset.conversation.apply(to: defaults)
        XCTAssertEqual(TranscriptLookPrefs.Values.read(from: defaults).userFill, .tint)
        XCTAssertEqual(TranscriptLookPrefs.Values.read(from: defaults).agentFill, .soft)
        ChatStylePreset.console.apply(to: defaults)
        XCTAssertEqual(defaults.string(forKey: ChatAppearancePrefs.designKey), "Monospaced")
        XCTAssertEqual(TranscriptLookPrefs.Values.read(from: defaults).density, .compact)
        // Applying the default look afterwards clears the density key.
        ChatStylePreset.conversation.apply(to: defaults)
        XCTAssertNil(defaults.object(forKey: TranscriptLookPrefs.densityKey))
        XCTAssertEqual(ChatStylePreset.current(in: defaults), .conversation)
    }

    // MARK: Legacy preset migration (audit item 1)

    /// Keys exactly as the OLD preset code stored them: no fill/measure/column keys.
    private func storeLegacy(_ preset: ChatStylePreset) {
        let v = preset.values
        defaults.set(v.color, forKey: ChatAppearancePrefs.colorKey)
        defaults.set(v.design, forKey: ChatAppearancePrefs.designKey)
        defaults.set(v.size, forKey: ChatAppearancePrefs.sizeKey)
        defaults.set(v.speed, forKey: ChatAppearancePrefs.speedKey)
        defaults.set(v.radius, forKey: ChatAppearancePrefs.bubbleRadiusKey)
        defaults.set(v.longUserStyle, forKey: ChatAppearancePrefs.longUserStyleKey)
    }

    func testLegacyStoredPresetsKeepTheirOldStructuralLookAndStillMatch() {
        for preset in [ChatStylePreset.bubbles, .vsCode, .compact] {
            defaults.removePersistentDomain(forName: suite)
            storeLegacy(preset)
            let look = TranscriptLookPrefs.Values.read(from: defaults)
            XCTAssertEqual(look.userFill, .solid, "\(preset): solid user fill, not the new tint")
            XCTAssertEqual(look.agentFill, .none, "\(preset)")
            XCTAssertEqual(look.measure, 0, "\(preset)")
            XCTAssertEqual(look.column, .leading, "\(preset)")
            XCTAssertEqual(ChatStylePreset.current(in: defaults), preset, "\(preset) must not read Custom")
        }
    }

    func testMigrationWritesTheLegacyStructuralKeysOnceSoAppStorageSeesThem() {
        storeLegacy(.vsCode)
        XCTAssertNil(defaults.object(forKey: TranscriptLookPrefs.userFillKey))
        XCTAssertTrue(ChatLookMigration.migrateIfNeeded(defaults))
        XCTAssertEqual(defaults.string(forKey: TranscriptLookPrefs.userFillKey), "solid")
        XCTAssertEqual(defaults.string(forKey: TranscriptLookPrefs.agentFillKey), "none")
        XCTAssertEqual(defaults.string(forKey: TranscriptLookPrefs.columnKey), "leading")
        XCTAssertFalse(ChatLookMigration.migrateIfNeeded(defaults), "idempotent")
    }

    func testAFreshInstallAndAnExplicitNewLookAreNotMigrated() {
        XCTAssertFalse(ChatLookMigration.migrateIfNeeded(defaults), "nothing stored: Conversation applies")
        XCTAssertEqual(TranscriptLookPrefs.Values.read(from: defaults).userFill, .tint)
        ChatStylePreset.page.apply(to: defaults)
        XCTAssertFalse(ChatLookMigration.migrateIfNeeded(defaults), "structural keys present: leave them")
        XCTAssertEqual(defaults.string(forKey: TranscriptLookPrefs.userFillKey), "stripe")
    }

    func testAppearanceDoesNotChangeRendererProviderBackgroundOrScrollSettings() {
        let unrelated: [(String, Any)] = [
            ("commandem.chatList", false), ("commandem.appkitChat", true),
            (ChatBackgroundCatalog.key, "aurora"), ("commandem.defaultChatAgent", "codex"),
            (ThemePrefs.modeKey, "light"),
            ("commandem.chatAutoScroll", "never"),
        ]
        for (key, value) in unrelated { defaults.set(value, forKey: key) }
        for preset in ChatStylePreset.allCases {
            preset.apply(to: defaults)
            for (key, value) in unrelated {
                XCTAssertEqual(defaults.object(forKey: key) as? NSObject, value as? NSObject)
            }
        }
        XCTAssertTrue(Set(ChatStylePreset.managedKeys).isSubset(of: Set(SettingsWindowView.resettableKeys)))
    }
}

/// These assertions interrogate the rendered document attributes, including
/// message targeting; storing a preset name alone cannot make them pass.
///
/// ISOLATION: ChatAppearancePrefs.bubbleRadius/flat and the @AppStorage-
/// backed renderer views (AppKitTranscriptView/TranscriptDocView) this
/// class mounts have no injectable `defaults` parameter of their own --
/// routed through TestPrefsOverride (plain reads) and `.defaultAppStorage`
/// (mounted views) into a per-test isolated suite instead of racing other
/// `swift test` processes on the real, shared UserDefaults.standard domain.
final class ChatStylePresetRendererTests: XCTestCase {
    private var suiteName: String!
    private var defaults: UserDefaults!

    override func setUp() {
        suiteName = "commandem-chat-style-preset-renderer-test-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suiteName)
        TestPrefsOverride.active = defaults
        ChatStylePreset.bubbles.apply()
    }

    override func tearDown() {
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
    }

    func testFlatShortUserTurnIsLeadingReadableAndStillTargetable() throws {
        let message = CommandemChat.ChatMessage(role: "user", text: "flat body")
        let style = TranscriptDoc.Style(bodySize: 14, designName: "Monospaced", bubbleName: "None")
        let fragment = TranscriptDoc.fragment(message, style: style)
        let body = (fragment.string as NSString).range(of: "flat body").location
        let decoration = try XCTUnwrap(fragment.attribute(TranscriptDoc.bubbleAttr, at: body,
                                                          effectiveRange: nil) as? BubbleDecoration)
        let paragraph = try XCTUnwrap(fragment.attribute(.paragraphStyle, at: body,
                                                         effectiveRange: nil) as? NSParagraphStyle)
        XCTAssertEqual(decoration.fill.alphaComponent, 0)
        XCTAssertEqual(decoration.messageID, message.id, "flat messages retain hover/action targeting")
        XCTAssertEqual(paragraph.alignment, .natural)
        XCTAssertEqual(paragraph.headIndent, 0)
        XCTAssertEqual(paragraph.tailIndent, -12)
        XCTAssertEqual(fragment.attribute(.foregroundColor, at: body, effectiveRange: nil) as? NSColor,
                       NSColor.labelColor)
        let font = try XCTUnwrap(fragment.attribute(.font, at: body, effectiveRange: nil) as? NSFont)
        XCTAssertTrue(font.isFixedPitch, "monospaced preference must reach prose glyphs")
        XCTAssertTrue(fragment.string.hasPrefix("● You"))
    }

    func testFlatAssistantHasFullWidthAndBubblesKeepTrailingUserLayout() throws {
        for (color, role, alignment, head, tail) in [
            ("None", "assistant", NSTextAlignment.natural, CGFloat(0), CGFloat(-12)),
            ("Blue", "user", NSTextAlignment.natural, TranscriptDoc.bubbleInset, CGFloat(-12)),
        ] {
            let fragment = TranscriptDoc.fragment(.init(role: role, text: "some body"),
                style: .init(bodySize: 14, designName: "System", bubbleName: color))
            let body = (fragment.string as NSString).range(of: "some body").location
            let paragraph = try XCTUnwrap(fragment.attribute(.paragraphStyle, at: body,
                                                             effectiveRange: nil) as? NSParagraphStyle)
            XCTAssertEqual(paragraph.alignment, alignment)
            XCTAssertEqual(paragraph.headIndent, head)
            XCTAssertEqual(paragraph.tailIndent, tail)
        }
    }

    func testStreamingEquatableGateRecognizesFlatAppearanceChange() {
        let bubbles = ChatStreamingBubble(text: "reply", fontDesignName: "System", fontSizeName: "100")
        defaults.set("None", forKey: ChatAppearancePrefs.colorKey)
        let flat = ChatStreamingBubble(text: "reply", fontDesignName: "System", fontSizeName: "100")
        XCTAssertNotEqual(bubbles, flat, "equal text must still repaint a changed appearance")
    }

    @MainActor
    func testFlatDocumentPaintsNoBubbleAfterKnownBlueControl() throws {
        let blue = try paintedBubble("Blue")
        XCTAssertGreaterThan(blue.sample.blueComponent - blue.sample.redComponent, 0.2,
                             "the positive control must actually paint a blue bubble")
        let flat = try paintedBubble("None")
        XCTAssertGreaterThan(flat.sample.redComponent, 0.98)
        XCTAssertGreaterThan(flat.sample.greenComponent, 0.98)
        XCTAssertGreaterThan(flat.sample.blueComponent, 0.98,
                             "flat must preserve the white page even in the bubble's padding")
        if let dir = ProcessInfo.processInfo.environment["COMMANDEM_STYLE_PROBE_DIR"] {
            try FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
            try blue.png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("blue-control.png"))
            try flat.png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("flat-treatment.png"))
        }
    }

    @MainActor
    private func paintedBubble(_ color: String) throws -> (sample: NSColor, png: Data) {
        let _ = NSApplication.shared
        let storage = NSTextStorage()
        let layout = BubbleLayoutManager()
        storage.addLayoutManager(layout)
        let container = NSTextContainer(size: NSSize(width: 400, height: 140))
        layout.addTextContainer(container)
        let tv = NSTextView(frame: NSRect(x: 0, y: 0, width: 400, height: 140), textContainer: container)
        tv.textContainerInset = NSSize(width: 12, height: 16)
        tv.isEditable = false
        tv.drawsBackground = true
        tv.backgroundColor = .white
        tv.appearance = NSAppearance(named: .aqua)
        let message = CommandemChat.ChatMessage(role: "user", text: "some body text")
        storage.setAttributedString(TranscriptDoc.fragment(message,
            style: .init(bodySize: 14, designName: "System", bubbleName: color,
                         showSender: false, showStamp: false)))
        let window = NSWindow(contentRect: tv.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
        window.contentView = tv
        window.setIsVisible(true)
        defer { window.orderOut(nil) }
        window.makeFirstResponder(nil)
        layout.ensureLayout(for: container)
        tv.layoutSubtreeIfNeeded()
        let glyphs = layout.glyphRange(forCharacterRange: NSRange(location: 0, length: 14), actualCharacterRange: nil)
        let bounds = layout.boundingRect(forGlyphRange: glyphs, in: container)
        let point = NSPoint(x: tv.textContainerOrigin.x + bounds.midX,
                            y: tv.textContainerOrigin.y + bounds.maxY + 2)
        XCTAssertTrue(tv.bounds.contains(point), "sample must be inside the painted view")
        let bitmap = try XCTUnwrap(tv.bitmapImageRepForCachingDisplay(in: tv.bounds))
        tv.cacheDisplay(in: tv.bounds, to: bitmap)
        let pixelX = Int(point.x * CGFloat(bitmap.pixelsWide) / tv.bounds.width)
        let pixelY = Int(point.y * CGFloat(bitmap.pixelsHigh) / tv.bounds.height)
        let sample = try XCTUnwrap(bitmap.colorAt(x: pixelX, y: pixelY)?.usingColorSpace(.deviceRGB))
        print("chat-style painter: color=\(color) pixel=(\(pixelX),\(pixelY)) rgb=(\(sample.redComponent),\(sample.greenComponent),\(sample.blueComponent))")
        return (sample, try XCTUnwrap(bitmap.representation(using: .png, properties: [:])))
    }

    func testExplicitZeroRadiusIsDifferentFromMissingAndBoundsStillHold() {
        defaults.removeObject(forKey: ChatAppearancePrefs.bubbleRadiusKey)
        XCTAssertEqual(ChatAppearancePrefs.bubbleRadius, 14)
        defaults.set(0, forKey: ChatAppearancePrefs.bubbleRadiusKey)
        XCTAssertEqual(ChatAppearancePrefs.bubbleRadius, 0)
        defaults.set(-10, forKey: ChatAppearancePrefs.bubbleRadiusKey)
        XCTAssertEqual(ChatAppearancePrefs.bubbleRadius, 0)
        defaults.set(100, forKey: ChatAppearancePrefs.bubbleRadiusKey)
        XCTAssertEqual(ChatAppearancePrefs.bubbleRadius, 24)
    }

    func testLongUserStyleChangeRebuildsAlreadyCachedFragmentWithoutRestart() throws {
        let message = CommandemChat.ChatMessage(role: "user", text: String(repeating: "long message ", count: 50))
        defaults.set("block", forKey: ChatAppearancePrefs.longUserStyleKey)
        let block = TranscriptDoc.Style(bodySize: 14, designName: "System")
        let first = TranscriptDoc.fragment(message, style: block)
        defaults.set("document", forKey: ChatAppearancePrefs.longUserStyleKey)
        let document = TranscriptDoc.Style(bodySize: 14, designName: "System")
        let second = TranscriptDoc.fragment(message, style: document)
        XCTAssertNotEqual(TranscriptDoc.fragmentKey(message, style: block),
                          TranscriptDoc.fragmentKey(message, style: document))
        XCTAssertNotEqual(TranscriptDoc.docKey([message], style: block, newMarker: nil),
                          TranscriptDoc.docKey([message], style: document, newMarker: nil))
        let body = (second.string as NSString).range(of: "long message").location
        // Alignment no longer distinguishes Block from Document (design review
        // 2026-11-11: multi-line bubble text reads left-aligned in BOTH). The
        // property this test protects -- a long-style-only change repaints an
        // already-cached fragment -- is observed through the bubble's head
        // inset, which Block has and Document (full-width) does not.
        let firstStyle = first.attribute(.paragraphStyle, at: body, effectiveRange: nil) as? NSParagraphStyle
        let secondStyle = second.attribute(.paragraphStyle, at: body, effectiveRange: nil) as? NSParagraphStyle
        XCTAssertGreaterThanOrEqual(firstStyle?.firstLineHeadIndent ?? 0, TranscriptDoc.bubbleInset)
        XCTAssertEqual(secondStyle?.firstLineHeadIndent, 0)
        XCTAssertEqual(secondStyle?.alignment, .natural)
    }

    /// No rootView replacement or unrelated preference change may deliver this
    /// update: the native leaf must observe the long-message preference itself.
    @MainActor
    func testMountedRenderersObserveLongStyleOnlyChangeWithoutReplacingNativeView() throws {
        let _ = NSApplication.shared
        let message = CommandemChat.ChatMessage(role: "user", text: String(repeating: "long message ", count: 50))
        let views: [(String, AnyView)] = [
            ("AppKit", AnyView(AppKitTranscriptView(messages: [message], fontSizeName: "100",
                fontDesignName: "System", newMarker: nil, followBottom: false, windowBase: 1))),
            ("fallback", AnyView(TranscriptDocView(messages: [message], fontSizeName: "100",
                fontDesignName: "System", newMarker: nil))),
        ]
        for (name, view) in views {
            defaults.set("block", forKey: ChatAppearancePrefs.longUserStyleKey)
            // ISOLATION: both AppKitTranscriptView and TranscriptDocView
            // declare @AppStorage(ChatAppearancePrefs.longUserStyleKey),
            // which resolves its store from `.defaultAppStorage`, not
            // TestPrefsOverride.
            let hosting = NSHostingView(rootView: view.frame(width: 640, height: 440)
                .defaultAppStorage(defaults))
            hosting.frame = NSRect(x: 0, y: 0, width: 640, height: 440)
            let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
            window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
            window.contentView = hosting
            window.setIsVisible(true)
            defer { window.orderOut(nil) }
            RunLoop.main.run(until: Date().addingTimeInterval(0.4))
            hosting.layoutSubtreeIfNeeded()
            let initial = try XCTUnwrap(longMessageTextView(in: hosting), "\(name) must mount the actual transcript")
            XCTAssertEqual(longMessageIsBubbled(in: initial), true, "\(name) Block positive control")

            defaults.set("document", forKey: ChatAppearancePrefs.longUserStyleKey)
            RunLoop.main.run(until: Date().addingTimeInterval(0.6))
            hosting.layoutSubtreeIfNeeded()
            let changed = try XCTUnwrap(longMessageTextView(in: hosting))
            XCTAssertTrue(changed === initial, "\(name) must update the existing native view")
            XCTAssertEqual(longMessageIsBubbled(in: changed), false, "\(name) long-style-only Document edit must repaint")

            defaults.set("block", forKey: ChatAppearancePrefs.longUserStyleKey)
            RunLoop.main.run(until: Date().addingTimeInterval(0.6))
            hosting.layoutSubtreeIfNeeded()
            XCTAssertEqual(longMessageIsBubbled(in: initial), true, "\(name) return to Block must repaint")
            print("chat-style mounted: renderer=\(name) native-view-retained=\(changed === initial) final-bubbled=\(String(describing: longMessageIsBubbled(in: initial)))")
        }
    }

    @MainActor
    private func longMessageTextView(in view: NSView) -> NSTextView? {
        if let text = view as? NSTextView, text.string.contains("long message") { return text }
        for child in view.subviews {
            if let text = longMessageTextView(in: child) { return text }
        }
        return nil
    }

    @MainActor
    private func longMessageIsBubbled(in view: NSTextView) -> Bool? {
        let range = (view.string as NSString).range(of: "long message")
        guard range.location != NSNotFound else { return nil }
        let ps = view.textStorage?.attribute(.paragraphStyle, at: range.location,
                                             effectiveRange: nil) as? NSParagraphStyle
        return (ps?.firstLineHeadIndent ?? 0) >= TranscriptDoc.bubbleInset
    }
}
