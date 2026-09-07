import AppKit

/// ShareContent presents the macOS system share sheet for a piece of chat
/// content (Messages, Mail, Notes, AirDrop, Reminders, ...).
///
/// Why this exists: the transcript had exactly ONE way to get content out --
/// the clipboard. Copy is the right primitive for "paste it into the thing I'm
/// already in", but not for "send this tool output to someone" or "keep this in
/// Notes", which meant leaving the app and re-pasting. The share sheet is the
/// native, zero-config answer, and it costs one hover-bar control.
///
/// Deliberately NOT an export/publish pipeline. This hands text to a system
/// service the user picks, in the moment; it never writes files, never posts to
/// a network surface, and adds no outward-facing authority the guardrails would
/// need to gate. Sharing what is already on your screen, to a target you choose
/// in a system UI, is the user's own action.
enum ShareContent {
    /// present shows the picker anchored at the pointer inside the key window.
    ///
    /// Anchoring at the mouse (rather than threading a button rect down through
    /// the hover bar's action dispatch) keeps the dispatch signature a plain
    /// `(action, id)` -- the "ONE dispatch for both affordances" contract the
    /// bar and the inline link runs share. The trigger is always a control
    /// under the cursor, so the sheet lands where the user clicked.
    @MainActor
    static func present(_ text: String) {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        // Nothing to share is a no-op, not an empty sheet: a tool row whose
        // text is empty (the content lives in toolResult) would otherwise open
        // a picker with an empty string and every service disabled.
        guard !trimmed.isEmpty else {
            NSLog("commandem-share: nothing to share (empty content)")
            return
        }
        guard let view = NSApp.keyWindow?.contentView else {
            NSLog("commandem-share: no key window to anchor the share sheet")
            return
        }
        let anchor = NSApp.currentEvent?.locationInWindow
            ?? NSPoint(x: view.bounds.midX, y: view.bounds.midY)
        let p = view.convert(anchor, from: nil)
        let rect = NSRect(x: p.x, y: p.y, width: 1, height: 1)
        NSSharingServicePicker(items: [trimmed])
            .show(relativeTo: rect, of: view, preferredEdge: .minY)
    }
}
