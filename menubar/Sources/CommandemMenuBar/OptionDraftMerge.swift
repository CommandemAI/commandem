import Foundation

/// OptionDraftMerge: the pure text-merge behind "live-populate the composer
/// while checking `options-multi` boxes" (owner, 2026-10-21, screenshot of
/// the old plain-link trailer: "i select multiple options but they don't
/// populate or stack in chat. i usually need to copy and paste what i'm
/// selecting").
///
/// Exactly ONE managed block lives inside the draft at a time: each checked
/// option on its own line, in the block's original on-screen order.
/// Toggling a checkbox updates that block IN PLACE; unchecking the last box
/// removes it; text the user typed outside the block is preserved byte for
/// byte. If the user has edited inside the block since this last wrote it,
/// management stops for this draft (never clobber a hand edit) -- except
/// when the whole draft is simply empty, the ordinary case right after
/// sending a turn, which is not an edit and never needs a notice.
///
/// Pure and side-effect-free by design (no AppKit/SwiftUI types), so the
/// merge policy is unit-testable without a live composer or window --
/// see OptionDraftMergeTests.
enum OptionDraftMerge {
    struct Result: Equatable {
        /// The draft text to apply. `nil` means "leave the draft exactly as
        /// it is" -- either there was nothing to do, or management just
        /// stopped because of a hand edit.
        let draft: String?
        /// The exact substring just written as the managed block, to pass
        /// back in as `lastManaged` on the next call. `nil` once the block
        /// is empty (nothing checked) or management has stopped.
        let managedBlock: String?
        /// True exactly once -- the call that first detects `lastManaged`
        /// is no longer present verbatim in a NON-EMPTY draft (a hand edit
        /// inside or around it). The caller's cue to surface a one-time
        /// notice, never to repeat it on every subsequent toggle.
        let editedExternally: Bool

        static let noChange = Result(draft: nil, managedBlock: nil, editedExternally: false)
    }

    /// The block text for a set of selected option lines, in order.
    static func blockText(for selected: [String]) -> String {
        selected.joined(separator: "\n")
    }

    /// Computes the result of inserting, updating, or removing the managed
    /// selection block within `draft`.
    ///
    /// - draft: the composer's current text.
    /// - lastManaged: the exact block text this merge last wrote (nil if
    ///   nothing is currently managed).
    /// - selected: the block's currently-checked option texts, in their
    ///   original on-screen order.
    static func apply(draft: String, lastManaged: String?, selected: [String]) -> Result {
        let newBlock = blockText(for: selected)

        // The whole draft is empty -- most commonly because the previous
        // turn was just sent. Starting fresh here is normal, not a hand
        // edit, so management resets silently (no notice) regardless of
        // what `lastManaged` used to be.
        if draft.isEmpty {
            guard !newBlock.isEmpty else { return .noChange }
            return Result(draft: newBlock, managedBlock: newBlock, editedExternally: false)
        }

        guard let lastManaged, !lastManaged.isEmpty else {
            // Nothing managed yet in this (non-empty) draft: append, never
            // clobbering whatever the user already typed, byte for byte.
            guard !newBlock.isEmpty else { return .noChange }
            let merged = draft.hasSuffix("\n") ? draft + newBlock : draft + "\n" + newBlock
            return Result(draft: merged, managedBlock: newBlock, editedExternally: false)
        }

        // A REMOVE (newBlock empty) only DELETES characters, so any literal
        // substring match is safe to act on -- there is nothing to corrupt,
        // and `testUncheckingTheLastBoxPreservesTrailingTypedTextExactly`
        // deliberately relies on this leniency (deleting "Alpha" out of
        // "Alpha and then more notes", text the user typed directly after
        // the block with no separating newline, must still leave exactly
        // " and then more notes"). A REPLACE (newBlock non-empty) INSERTS
        // text at the match, so it additionally requires the match to be
        // ISOLATED -- bounded by a draft edge or "\n" on both sides, never
        // glued to another character -- or a hand edit that merely extended
        // the block (e.g. "Alpha" -> "Alpha!") would read as "still exactly
        // present" and get a new block spliced into the middle of it (e.g.
        // "Alpha\nBeta!"), instead of being recognized as a hand edit.
        let range = newBlock.isEmpty
            ? draft.range(of: lastManaged)
            : Self.isolatedRange(of: lastManaged, in: draft)
        guard let range else {
            // The exact text this wrote is no longer present verbatim --
            // the user edited inside it (or removed just it) by hand.
            // Stop managing; never guess at the edit or reassert state over
            // it. (A fully-empty draft, the OTHER way the block can vanish,
            // is handled above and never reaches here.)
            return Result(draft: nil, managedBlock: nil, editedExternally: true)
        }

        if newBlock.isEmpty {
            // Every box unchecked: remove EXACTLY the block's own text and
            // nothing else -- deliberately NOT the separator newline this
            // file may have added before it, because that newline is
            // indistinguishable from one the user already had there
            // themselves (e.g. a draft that already ended in "\n" before
            // the first checkbox was ever touched). Preserving outside text
            // byte for byte outranks tidiness here: the cost is at most one
            // harmless blank line left behind, which the next append below
            // absorbs without compounding (it never adds a second "\n"
            // after a draft that already ends in one).
            var result = draft
            result.removeSubrange(range)
            return Result(draft: result, managedBlock: nil, editedExternally: false)
        }

        // Swap the old block text for the new one in place -- everything
        // before and after the range is untouched, byte for byte.
        var result = draft
        result.replaceSubrange(range, with: newBlock)
        return Result(draft: result, managedBlock: newBlock, editedExternally: false)
    }

    /// Finds `needle` in `haystack` only where it is NOT glued to another
    /// character -- the character immediately before and after the match
    /// (when one exists) must be a draft edge or "\n". A plain substring
    /// search would match "Alpha" inside a hand-edited "Alpha!" just as
    /// readily as inside the untouched block, and a REPLACE must never
    /// treat the former as the latter (see `apply`'s comment above).
    private static func isolatedRange(of needle: String, in haystack: String) -> Range<String.Index>? {
        guard !needle.isEmpty else { return nil }
        var searchStart = haystack.startIndex
        while let r = haystack.range(of: needle, range: searchStart..<haystack.endIndex) {
            let beforeOK = r.lowerBound == haystack.startIndex
                || haystack[haystack.index(before: r.lowerBound)] == "\n"
            let afterOK = r.upperBound == haystack.endIndex || haystack[r.upperBound] == "\n"
            if beforeOK && afterOK { return r }
            searchStart = haystack.index(after: r.lowerBound)
        }
        return nil
    }
}
