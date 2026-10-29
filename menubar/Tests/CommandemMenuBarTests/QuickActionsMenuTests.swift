import XCTest
@testable import CommandemMenuBar

/// Quick Actions (owner request 2026-10-29): pure, view-independent logic
/// only -- the popover/async-fetch plumbing is exercised live by the off-
/// screen snapshot case and by hand against a real project. These pin the
/// decisions that are easy to get subtly wrong: the "/" trigger's
/// native-slash-commands carve-out, the UTF-8 byte-range placeholder
/// substitution, and the save-name validator mirroring internal/recipe's
/// `nameRe`.
final class QuickActionsMenuTests: XCTestCase {

    // MARK: - Slash trigger

    func testSlashOpensOnlyFromAnEmptyDraft() {
        XCTAssertTrue(QuickActionsSlashTrigger.shouldOpen(old: "", new: "/", nativeSlashCommandsAvailable: false))
        XCTAssertFalse(QuickActionsSlashTrigger.shouldOpen(old: "x", new: "x/", nativeSlashCommandsAvailable: false),
                       "a slash mid-draft must not hijack typing")
        XCTAssertFalse(QuickActionsSlashTrigger.shouldOpen(old: "", new: "//", nativeSlashCommandsAvailable: false),
                       "only the exact single-character draft \"/\" triggers it")
    }

    func testSlashStepsAsideForNativeSlashCommands() {
        XCTAssertFalse(QuickActionsSlashTrigger.shouldOpen(old: "", new: "/", nativeSlashCommandsAvailable: true),
                       "ComposerField's own autocomplete owns \"/\" when the agent advertises commands")
    }

    // MARK: - Input placeholder substitution (UTF-8 byte ranges, as Go reports them)

    func testPlaceholderReplacesExactASCIIRange() {
        // "Say hi to " is 10 ASCII bytes; the sentinel occupied bytes [10,10)
        // when the caller passed an empty --input (the common composer path).
        let rendered = "Say hi to  in demo." // input slot currently empty
        let out = quickActionsApplyInputPlaceholder(to: rendered, start: 10, end: 10, placeholder: "⟨fill in⟩")
        XCTAssertEqual(out, "Say hi to ⟨fill in⟩ in demo.")
    }

    func testPlaceholderReplacesNonEmptyRange() {
        // Simulates a render that already substituted a default/example value
        // the placeholder should overwrite outright.
        let rendered = "Summarize Ada's work."
        guard let start = rendered.range(of: "Ada")?.lowerBound,
              let end = rendered.range(of: "Ada")?.upperBound else {
            return XCTFail("fixture setup")
        }
        let startByte = rendered.utf8.distance(from: rendered.utf8.startIndex, to: start.samePosition(in: rendered.utf8)!)
        let endByte = rendered.utf8.distance(from: rendered.utf8.startIndex, to: end.samePosition(in: rendered.utf8)!)
        let out = quickActionsApplyInputPlaceholder(to: rendered, start: startByte, end: endByte, placeholder: "⟨fill in⟩")
        XCTAssertEqual(out, "Summarize ⟨fill in⟩'s work.")
    }

    func testPlaceholderHandlesMultiByteUTF8Content() {
        // A project name or prior text containing multi-byte UTF-8 (emoji,
        // accented letters) must not shift the byte offset Go reported.
        let rendered = "Résumé: review café notes."
        // "café" starts right after "review " -- compute its exact byte range
        // the same way production code would receive it from Go.
        guard let range = rendered.range(of: "café") else { return XCTFail("fixture setup") }
        let startByte = rendered.utf8.distance(from: rendered.utf8.startIndex, to: range.lowerBound.samePosition(in: rendered.utf8)!)
        let endByte = rendered.utf8.distance(from: rendered.utf8.startIndex, to: range.upperBound.samePosition(in: rendered.utf8)!)
        let out = quickActionsApplyInputPlaceholder(to: rendered, start: startByte, end: endByte, placeholder: "X")
        XCTAssertEqual(out, "Résumé: review X notes.")
    }

    func testPlaceholderFallsBackOnInvalidRange() {
        let out = quickActionsApplyInputPlaceholder(to: "hello", start: 999, end: 999, placeholder: "⟨fill in⟩")
        XCTAssertEqual(out, "hello ⟨fill in⟩", "an out-of-bounds range appends rather than crashing or silently dropping the placeholder")
    }

    // MARK: - Save-name validation (mirrors internal/recipe's nameRe)

    func testSaveNameValidation() {
        XCTAssertTrue(quickActionsIsValidSaveName("review-diff"))
        XCTAssertTrue(quickActionsIsValidSaveName("a1"))
        XCTAssertFalse(quickActionsIsValidSaveName(""))
        XCTAssertFalse(quickActionsIsValidSaveName("Review-Diff"), "uppercase must be rejected like the Go side")
        XCTAssertFalse(quickActionsIsValidSaveName("-leading-dash"))
        XCTAssertFalse(quickActionsIsValidSaveName("has space"))
        XCTAssertFalse(quickActionsIsValidSaveName("has_underscore"))
    }

    // MARK: - Wire decoding (the four-section envelope)

    func testDecodesFullPayload() throws {
        let json = """
        {
          "quick": {
            "project": "demo",
            "frequent": {"status":"ok","items":[{"text":"run the tests","reason":"recent","score":0.8}]},
            "saved": {"status":"empty","reason":"no saved quick messages yet","items":[]},
            "scripts": {"status":"ok","items":[{"id":"deploy","name":"deploy","kind":"manifest","command":"echo ship","outward":true}]},
            "context": {"status":"unavailable","reason":"project working_dir not found","items":[]}
          }
        }
        """
        struct Envelope: Decodable { var quick: QuickActionsPayload }
        let decoded = try JSONDecoder().decode(Envelope.self, from: Data(json.utf8))
        XCTAssertEqual(decoded.quick.project, "demo")
        XCTAssertEqual(decoded.quick.frequent.status, "ok")
        XCTAssertEqual(decoded.quick.frequent.items.first?.text, "run the tests")
        XCTAssertEqual(decoded.quick.saved.status, "empty")
        XCTAssertEqual(decoded.quick.saved.items.count, 0)
        XCTAssertEqual(decoded.quick.scripts.items.first?.isOutward, true)
        XCTAssertEqual(decoded.quick.context.status, "unavailable")
    }

    func testSavedItemDisplayTitleFallsBackToName() throws {
        let withTitle = try JSONDecoder().decode(QuickSavedItem.self, from: Data("""
        {"name":"review-diff","title":"Review Diff","builtin":true,"needs_input":false}
        """.utf8))
        XCTAssertEqual(withTitle.displayTitle, "Review Diff")

        let withoutTitle = try JSONDecoder().decode(QuickSavedItem.self, from: Data("""
        {"name":"review-diff","builtin":true,"needs_input":false}
        """.utf8))
        XCTAssertEqual(withoutTitle.displayTitle, "review-diff")
    }

    // MARK: - Row equality excludes the closure (render-performance doctrine)

    func testQuickActionRowEqualityIgnoresClosureIdentity() {
        var fired1 = false
        var fired2 = false
        let a = QuickActionRow(title: "Run tests", subtitle: "recent", action: { fired1 = true })
        let b = QuickActionRow(title: "Run tests", subtitle: "recent", action: { fired2 = true })
        XCTAssertEqual(a, b, "two rows with identical display content must compare equal regardless of their distinct action closures")
        let c = QuickActionRow(title: "Run tests", subtitle: "older", action: { })
        XCTAssertNotEqual(a, c)
        _ = (fired1, fired2) // silence unused-write warnings; closures are never invoked here
    }
}
