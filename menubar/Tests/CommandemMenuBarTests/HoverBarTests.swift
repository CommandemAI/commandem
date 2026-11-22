import AppKit
import XCTest
@testable import CommandemMenuBar

/// The hover action bar and the document changes that carry it.
@MainActor
final class HoverBarTests: XCTestCase {

    private func msg(_ role: String, _ text: String) -> CommandemChat.ChatMessage {
        CommandemChat.ChatMessage(role: role, text: text)
    }

    private var style: TranscriptDoc.Style {
        .init(bodySize: 14, designName: "System")
    }

    /// THE CACHE-COLLISION REGRESSION TEST. Bubble decorations carry the
    /// message id for the hover bar, and the fragment cache used to key on
    /// content WITHOUT the id -- so two identical-text messages would share a
    /// cached fragment and the second one's bubble would carry the FIRST
    /// message's id: Copy copies the right text (identical), but Edit rewinds
    /// the WRONG TURN. The same key-collision class as the roadmap editor's
    /// head/tail memo bug, caught at design time instead of in the field.
    func testIdenticalMessagesKeepDistinctBubbleIdentity() {
        let a = msg("user", "same text")
        let b = msg("user", "same text")
        let doc = TranscriptDoc.buildWithRanges([a, b], style: style, newMarker: nil,
                                                policy: nil).text
        var ids: [UUID] = []
        doc.enumerateAttribute(TranscriptDoc.bubbleAttr,
                               in: NSRange(location: 0, length: doc.length)) { v, _, _ in
            if let d = v as? BubbleDecoration, let id = d.messageID { ids.append(id) }
        }
        XCTAssertEqual(Set(ids).count, 2,
                       "two identical-text messages must carry DISTINCT ids on their bubbles; "
                       + "a shared cached fragment would make the hover bar edit the wrong turn")
        XCTAssertEqual(Set(ids), Set([a.id, b.id]))
    }

    /// The inline action row is opt-in now; the default document carries no
    /// per-message action links (the hover bar replaced "the row of text
    /// below each message", the owner's words).
    func testInlineActionRowIsOptIn() {
        let m = msg("user", "hello")
        let policy = TranscriptDoc.ActionPolicy(canRetry: true,
                                                expanded: [], expandedTools: [])
        var off = style; off.inlineActions = false
        let quiet = TranscriptDoc.buildWithRanges([m], style: off, newMarker: nil,
                                                  policy: policy).text.string
        XCTAssertFalse(quiet.contains("Resend"),
                       "with inlineActions off the action row must not render")
        var on = style; on.inlineActions = true
        let loud = TranscriptDoc.buildWithRanges([m], style: on, newMarker: nil,
                                                 policy: policy).text.string
        XCTAssertTrue(loud.contains("Resend"), "the opt-in restores the old row")
    }

    /// A style radius change must invalidate the doc key, or the slider moves
    /// and the screen does not.
    func testRadiusChangesTheDocKey() {
        let m = [msg("user", "hi")]
        var a = style; a.bubbleRadius = 12
        var b = style; b.bubbleRadius = 18
        XCTAssertNotEqual(TranscriptDoc.docKey(m, style: a, newMarker: nil),
                          TranscriptDoc.docKey(m, style: b, newMarker: nil))
    }

    /// The bar builds the role-correct vocabulary.
    func testBarSpecVocabulary() {
        let user = msg("user", "hi")
        let long = msg("assistant", String(repeating: "long text ", count: 2000))
        let c = AppKitTranscriptView.Coordinator()
        c.messages = [user, long]
        var spoken = ""
        c.actions = ChatRowActions(copy: { _ in }, reply: { _ in }, editRewind: { _ in },
                                   copyToComposer: { _ in }, resend: { _ in },
                                   retry: {}, toggleTool: { _ in },
                                   openFile: { _ in }, readAloud: { spoken = $0 })
        c.canRetry = true
        let u = c.barSpec(for: user.id)
        XCTAssertEqual(u?.items.map(\.action), ["copy", "reply", "info", "edit", "resend"])
        let a = c.barSpec(for: long.id)
        XCTAssertEqual(a?.items.first?.action, "copy")
        XCTAssertTrue(a?.items.contains { $0.action == "speak" } ?? false)
        XCTAssertTrue(a?.items.contains { $0.action == "retry" } ?? false)
        XCTAssertTrue(a?.items.contains { $0.action == "fold" } ?? false,
                      "a foldable message offers fold from the bar")
        XCTAssertTrue(c.dispatch("speak", id: long.id))
        XCTAssertEqual(spoken, long.text)
        XCTAssertFalse(u?.items.contains { $0.action == "speak" } ?? true,
                       "read-aloud is an agent-response action, not a user-message action")
        c.actions = nil
        XCTAssertNil(c.barSpec(for: user.id), "no wired actions, no bar")
    }

    /// Polish #2: the hover bar carries the per-message timestamp ONLY when the
    /// always-on stamp pref is off -- so it complements the header, never dupes.
    func testBarSpecStampFollowsPref() {
        let m = msg("assistant", "hi")
        let c = AppKitTranscriptView.Coordinator()
        c.messages = [m]
        c.actions = ChatRowActions(copy: { _ in }, reply: { _ in }, editRewind: { _ in },
                                   copyToComposer: { _ in }, resend: { _ in },
                                   retry: {}, toggleTool: { _ in }, openFile: { _ in })
        // ISOLATION: stampKey is a GLOBAL key with no injectable `defaults`
        // parameter -- redirected through TestPrefsOverride into an isolated
        // suite rather than racing other `swift test` processes on the real
        // UserDefaults.standard domain.
        let key = ChatAppearancePrefs.stampKey
        let suiteName = "commandem-hover-bar-test-\(UUID().uuidString)"
        let isolated = ScratchDefaults(suiteName: suiteName)!
        TestPrefsOverride.active = isolated
        defer {
            TestPrefsOverride.active = nil
            isolated.removePersistentDomain(forName: suiteName)
        }

        isolated.set(true, forKey: key) // always-on -> hover stamp omitted
        XCTAssertNil(c.barSpec(for: m.id)?.stamp,
                     "with the always-on stamp ON, the hover bar must not duplicate it")

        isolated.set(false, forKey: key) // header clean -> hover reveals it
        let s = c.barSpec(for: m.id)?.stamp
        XCTAssertNotNil(s, "with the always-on stamp OFF, the hover bar carries the timestamp")
        XCTAssertEqual(s, ChatMessageRow.chatTimestamp(m.timestamp))
    }
}

/// Where the hover bar sits. Pure, so placement is pinned rather than
/// eyeballed -- including the clamp that keeps a dragged bar inside the pane.
@MainActor
final class HoverBarPlacementTests: XCTestCase {
    private let size = NSSize(width: 120, height: 32)
    private let pane = NSRect(x: 0, y: 0, width: 600, height: 400)

    /// Default is the TOP-RIGHT corner (owner's choice), with a margin.
    func testDefaultIsTopRight() {
        let f = HoverTextView.barFrame(size: size, in: pane, offset: .zero, margin: 10)
        XCTAssertEqual(f.maxX, pane.width - 10, accuracy: 0.5, "10pt in from the right edge")
        XCTAssertEqual(f.maxY, pane.height - 10, accuracy: 0.5,
                       "10pt down from the top (AppKit origin is bottom-left, so top is maxY)")
    }

    /// A dragged offset is honoured, still measured from the top-right.
    func testCustomOffsetIsFromTopRight() {
        let f = HoverTextView.barFrame(size: size, in: pane,
                                       offset: CGPoint(x: 40, y: 60))
        XCTAssertEqual(f.maxX, pane.width - 40, accuracy: 0.5)
        XCTAssertEqual(f.maxY, pane.height - 60, accuracy: 0.5)
    }

    /// And an offset that would push it out is clamped back in -- a bar
    /// dragged off the edge is one you cannot retrieve without editing
    /// defaults by hand.
    func testOffsetIsClampedIntoThePane() {
        let f = HoverTextView.barFrame(size: size, in: pane,
                                       offset: CGPoint(x: 5000, y: 5000))
        XCTAssertGreaterThanOrEqual(f.minX, 0)
        XCTAssertGreaterThanOrEqual(f.minY, 0)
        XCTAssertLessThanOrEqual(f.maxX, pane.width)
        XCTAssertLessThanOrEqual(f.maxY, pane.height)
    }

    /// A pane narrower than the bar must not produce a negative origin.
    func testTinyPaneDegradesGracefully() {
        let f = HoverTextView.barFrame(size: size, in: NSRect(x: 0, y: 0, width: 40, height: 20),
                                       offset: .zero)
        XCTAssertEqual(f.minX, 0, accuracy: 0.5)
        XCTAssertEqual(f.minY, 0, accuracy: 0.5)
    }
}

/// The stored offset is a small FINE-TUNE around the per-message anchor.
/// A legacy corner-era value (one drag stored DY=1979) applied as an anchor
/// delta pinned the bar to the pane corner on every hover -- so out-of-band
/// values self-heal to zero and the setter clamps into the band.
///
/// ISOLATION (2026-10-12): `hoverBarDXKey`/`hoverBarDYKey` are GLOBAL keys on
/// plain `UserDefaults.standard`, same class of cross-process hazard as
/// `ShowThinkingTests` (see its header comment) -- every concurrent
/// `swift test` process on the machine shares the one on-disk
/// `com.apple.dt.xctest.tool` domain. Isolated via a per-test suite, read
/// through the injectable `ChatAppearancePrefs.hoverBarOffset(in:)` /
/// `setHoverBarOffset(_:in:)` added alongside that fix.
final class HoverBarOffsetPrefTests: XCTestCase {
    private var suiteName: String!
    private var defaults: UserDefaults!

    override func setUp() {
        super.setUp()
        suiteName = "commandem-hoverbar-offset-test-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suiteName)
    }
    override func tearDown() {
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
        super.tearDown()
    }

    func testLegacyCornerEraOffsetSelfHealsToZero() {
        defaults.set(22.41, forKey: ChatAppearancePrefs.hoverBarDXKey)
        defaults.set(1978.83, forKey: ChatAppearancePrefs.hoverBarDYKey)
        XCTAssertEqual(ChatAppearancePrefs.hoverBarOffset(in: defaults), .zero,
                       "a corner-era value has no meaning under anchor semantics")
        XCTAssertEqual(defaults.double(forKey: ChatAppearancePrefs.hoverBarDYKey), 0,
                       "the heal persists so the bad value cannot come back")
    }

    func testSetterClampsIntoTheFineTuneBand() {
        ChatAppearancePrefs.setHoverBarOffset(CGPoint(x: -500, y: 500), in: defaults)
        let p = ChatAppearancePrefs.hoverBarOffset(in: defaults)
        XCTAssertEqual(p.x, -ChatAppearancePrefs.hoverBarFineTuneBand)
        XCTAssertEqual(p.y, ChatAppearancePrefs.hoverBarFineTuneBand)
    }

    func testInBandOffsetRoundTrips() {
        ChatAppearancePrefs.setHoverBarOffset(CGPoint(x: 12, y: -8), in: defaults)
        XCTAssertEqual(ChatAppearancePrefs.hoverBarOffset(in: defaults), CGPoint(x: 12, y: -8))
    }
}
