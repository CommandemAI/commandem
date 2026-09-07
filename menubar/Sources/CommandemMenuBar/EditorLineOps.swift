import Foundation

// EditorLineOps: pure, line-oriented text transforms for the minor-edit-parity
// editor commands the underlying CodeEditSourceEditor does NOT ship keybound
// (duplicate-line, move-line up/down). They operate on the `text` binding --
// guaranteed to re-render -- driven by the current cursor line, which the editor
// reliably reports back through its state binding (SourceEditor+Coordinator's
// textControllerCursorsDidUpdate).
//
// Kept pure (String in, String + new-line out) so the logic is unit-tested
// without a live editor -- the transform is verified here; only the keyboard
// wiring needs a click-through. Lines are 1-indexed to match CursorPosition.
enum EditorLineOps {
    struct Result: Equatable {
        let text: String
        let cursorLine: Int   // where the caret should land (1-indexed)
    }

    // Split preserving a trailing empty line if the text ends in "\n".
    private static func split(_ s: String) -> [String] {
        s.components(separatedBy: "\n")
    }

    // resolveGoToLine turns what the user typed into a line to jump to, or nil
    // when there is nothing sensible to do.
    //
    // Go-to-line is the one editor command CodeEditSourceEditor does not ship
    // AT ALL (comment-toggle and indent it handles itself, via its own key
    // monitor). It needs no controller though: SourceEditorState.cursorPositions
    // is public and the wrapper already holds that state, so setting a position
    // moves and scrolls the caret.
    //
    // CLAMPING rather than rejecting is deliberate: typing 9999 in a 40-line
    // file means "the end", and bouncing that back as an error would be a
    // pointless dead end (every editor clamps). Only genuinely unusable input
    // -- empty, non-numeric, or <= 0 after parsing -- returns nil, so the caller
    // can leave the caret alone instead of jumping somewhere arbitrary.
    static func resolveGoToLine(_ text: String, input: String) -> Int? {
        let trimmed = input.trimmingCharacters(in: .whitespaces)
        guard let n = Int(trimmed), n > 0 else { return nil }
        let count = max(split(text).count, 1)
        return min(n, count)
    }

    // duplicate copies the caret's line and inserts the copy directly below it;
    // the caret follows to the new copy (VS Code / Xcode behavior).
    static func duplicate(_ text: String, line: Int) -> Result {
        var lines = split(text)
        guard line >= 1, line <= lines.count else { return Result(text: text, cursorLine: line) }
        lines.insert(lines[line - 1], at: line)   // insert copy after current
        return Result(text: lines.joined(separator: "\n"), cursorLine: line + 1)
    }

    // moveUp swaps the caret's line with the one above it; caret follows up.
    static func moveUp(_ text: String, line: Int) -> Result {
        var lines = split(text)
        guard line >= 2, line <= lines.count else { return Result(text: text, cursorLine: line) }
        lines.swapAt(line - 1, line - 2)
        return Result(text: lines.joined(separator: "\n"), cursorLine: line - 1)
    }

    // moveDown swaps the caret's line with the one below it; caret follows down.
    static func moveDown(_ text: String, line: Int) -> Result {
        var lines = split(text)
        guard line >= 1, line < lines.count else { return Result(text: text, cursorLine: line) }
        lines.swapAt(line - 1, line)
        return Result(text: lines.joined(separator: "\n"), cursorLine: line + 1)
    }
}
