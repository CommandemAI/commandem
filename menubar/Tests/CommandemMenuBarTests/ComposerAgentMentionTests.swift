import AppKit
import SwiftUI
import XCTest

@testable import CommandemMenuBar

// The "@Commander" typeahead rides the composer's EXISTING native
// @-completion (ComposerField.Coordinator supplies candidates to
// NSTextView's completion panel), so the storm-prone SwiftUI surface gains
// no new view. These probes pin the candidate contract: leading-only,
// case-insensitive prefix match, '@' + trailing space preserved (so an
// accepted completion parses as a summon), and disarmed when the call site
// passes an empty name (non-claude providers).
@MainActor
final class ComposerAgentMentionTests: XCTestCase {
    private func completions(text: String, tokenLocation: Int, tokenLength: Int,
                             agentMention: String) -> [String] {
        let coord = ComposerField.Coordinator(text: .constant(text))
        coord.agentMention = agentMention
        let tv = NSTextView()
        tv.string = text
        return coord.textView(tv, completions: [],
                              forPartialWordRange: NSRange(location: tokenLocation, length: tokenLength),
                              indexOfSelectedItem: nil)
    }

    func testLeadingTokenOffersAgentFirstWithAtAndTrailingSpace() {
        let out = completions(text: "@ad", tokenLocation: 0, tokenLength: 3,
                              agentMention: "Commander")
        XCTAssertEqual(out.first, "@Admiral ",
                       "leading '@ad' must offer the summon candidate first, '@' kept + trailing space so the accepted text parses as a summon")
        // The accepted completion round-trips through the summon parser.
        XCTAssertEqual(CommanderSummon.parse("@Admiral status", agentName: "Commander"), "status")
        // The old name is a hidden alias: it is not offered.
        XCTAssertFalse(completions(text: "@co", tokenLocation: 0, tokenLength: 3, agentMention: "Commander").contains("@Commander "))
    }

    func testMatchIsCaseInsensitive() {
        let out = completions(text: "@ADM", tokenLocation: 0, tokenLength: 4,
                              agentMention: "Commander")
        XCTAssertEqual(out.first, "@Admiral ")
    }

    func testBareLeadingAtOffersAgent() {
        // Manual completion on a bare '@' (empty query): the name still shows.
        let out = completions(text: "@", tokenLocation: 0, tokenLength: 1,
                              agentMention: "Commander")
        XCTAssertEqual(out.first, "@Admiral ")
    }

    func testMidTextTokenNeverOffersAgent() {
        // CommanderSummon.parse is leading-only; a mid-text "@co" completes
        // files only, so accepting can't produce text submit treats as plain.
        let out = completions(text: "fix @co", tokenLocation: 4, tokenLength: 3,
                              agentMention: "Commander")
        XCTAssertFalse(out.contains("@Admiral "))
    }

    func testNonPrefixQueryOffersNoAgent() {
        let out = completions(text: "@zzz", tokenLocation: 0, tokenLength: 4,
                              agentMention: "Commander")
        XCTAssertFalse(out.contains("@Admiral "))
    }

    func testEmptyAgentMentionDisarms() {
        // The call site passes "" for non-claude providers (the summon's own
        // submit gate); the candidate must not appear.
        let out = completions(text: "@co", tokenLocation: 0, tokenLength: 3,
                              agentMention: "")
        XCTAssertFalse(out.contains { $0.hasPrefix("@") && $0.hasSuffix(" ") })
    }
}
