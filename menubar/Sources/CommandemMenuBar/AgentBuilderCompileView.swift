import SwiftUI

// Agent Builder compile preview (Mission m-ad137ec2 task t-761b418c, U2
// slice). Renders what `agents <project> --compile <name> --engine all
// --json` (a DRY RUN -- no `--apply` sent) says each engine target WOULD
// write, through the project's document-not-rows render path: one `Text`
// over an `AttributedString`, the RunTimelineDoc/DiffText precedent, never a
// `ForEach` of per-file/per-warning SwiftUI rows. The design doc's own
// affordance ledger calls this out directly: "Compile preview | Compile |
// `DiffDoc` (one document) | per-file collapse becomes headers in one
// document" and "Warning rows... one document, capped... kept."
//
// This renders STATUS, not byte diffs: the CLI's compile JSON carries each
// planned file's path/status/warnings, never its content (`f.Data` is
// write-only server-side), so there is no unified-diff hunk to color the
// way DiffDoc colors `git diff` output. What IS reused from DiffDoc/DiffText
// is the SHAPE of the fix -- one laid-out document, not N per-file row
// views -- and the color vocabulary (green=new/good, gray=unchanged,
// orange=warning/drift, red=refused/unmarked).
enum AgentCompileDoc {
    /// Mirrors the design doc's "capped at 200 rows with a +N more line"
    /// convention for warning rows (section 6.2's affordance ledger).
    static let maxWarnings = 200

    static func build(_ result: AgentCompileResult) -> AttributedString {
        if result.targets.isEmpty {
            var line = AttributedString("No compile targets for this definition.\n")
            line.foregroundColor = .secondary
            return line
        }
        var out = AttributedString()
        var shownWarnings = 0
        var hiddenWarnings = 0
        for (i, target) in result.targets.enumerated() {
            if i > 0 { out += AttributedString("\n") }
            out += header(target.target)
            // Round 1: an engine this agent cannot be compiled for is a
            // per-target SKIP with the CLI's plain reason, not a failure of
            // the whole preview.
            if target.skipped {
                out += skipLine(target)
                continue
            }
            if target.files.isEmpty {
                var none = AttributedString("  (no file for this target)\n")
                none.font = .caption
                none.foregroundColor = .secondary
                out += none
            }
            for f in target.files {
                out += fileLine(f, applied: result.applied)
            }
            for w in target.warnings {
                if shownWarnings >= maxWarnings {
                    hiddenWarnings += 1
                    continue
                }
                shownWarnings += 1
                out += warningLine(w)
            }
        }
        if hiddenWarnings > 0 {
            var note = AttributedString("\n\u{2026} \(hiddenWarnings) more warning(s) not shown.")
            note.font = .caption
            note.foregroundColor = .secondary
            out += note
        }
        out += AttributedString("\n")
        out += footer(result)
        return out
    }

    private static func header(_ target: String) -> AttributedString {
        var h = AttributedString("[\(target)]\n")
        h.font = .system(.callout, weight: .semibold)
        h.foregroundColor = .primary
        return h
    }

    static func skipLine(_ target: AgentCompileResult.Target) -> AttributedString {
        let reason = target.skipReason.isEmpty ? "This agent is not compatible with this engine." : target.skipReason
        var label = AttributedString("  skipped  ")
        label.font = .system(.body, design: .monospaced, weight: .semibold)
        label.foregroundColor = StatusPalette.warn
        var text = AttributedString("\(reason)\n")
        text.font = .caption
        text.foregroundColor = .secondary
        return label + text
    }

    private static func fileLine(_ f: AgentCompileResult.File, applied: Bool) -> AttributedString {
        var path = AttributedString("  \(f.path)  ")
        path.font = .system(.body, design: .monospaced)
        var status = AttributedString(statusLabel(f, applied: applied))
        status.font = .system(.body, design: .monospaced, weight: .semibold)
        status.foregroundColor = statusColor(f, applied: applied)
        path += status
        path += AttributedString("\n")
        return path
    }

    private static func statusLabel(_ f: AgentCompileResult.File, applied: Bool) -> String {
        if applied {
            if f.refused { return "refused (hand-authored)" }
            if f.written { return "written" }
            return "unchanged"
        }
        switch f.status {
        case "new": return "would create"
        case "current": return "unchanged"
        case "drifted": return "would overwrite (drifted)"
        case "unmarked": return "would be refused (hand-authored)"
        default: return "(\(f.status))"
        }
    }

    private static func statusColor(_ f: AgentCompileResult.File, applied: Bool) -> Color {
        if applied {
            if f.refused { return StatusPalette.bad }
            if f.written { return StatusPalette.good }
            return .secondary
        }
        switch f.status {
        case "new": return StatusPalette.good
        case "current": return .secondary
        case "drifted": return StatusPalette.warn
        case "unmarked": return StatusPalette.bad
        default: return StatusPalette.warn
        }
    }

    private static func warningLine(_ warning: AgentCompileResult.Warning) -> AttributedString {
        var line = AttributedString("    \u{26A0} \(warning.field): \(warning.message)\n")
        line.font = .caption
        line.foregroundColor = StatusPalette.warn
        return line
    }

    private static func footer(_ result: AgentCompileResult) -> AttributedString {
        var note: AttributedString
        if result.applied {
            note = AttributedString("These files have been written.")
        } else {
            note = AttributedString("Nothing has been written yet. This is a preview of what Apply would do.")
        }
        note.font = .caption.italic()
        note.foregroundColor = .secondary
        return note
    }

    /// Stable content key so the representable rebuilds storage only when
    /// the result actually changes (the DiffDoc/docKey precedent).
    static func docKey(_ result: AgentCompileResult) -> Int {
        var h = Hasher()
        h.combine(result.slug)
        h.combine(result.applied)
        for t in result.targets {
            h.combine(t.target)
            h.combine(t.skipped)
            h.combine(t.skipReason)
            for f in t.files { h.combine(f.path); h.combine(f.status); h.combine(f.written); h.combine(f.refused) }
            for w in t.warnings { h.combine(w.field); h.combine(w.message) }
        }
        return h.finalize()
    }
}

/// The compile-preview panel: the ONE document (built above), a PLAIN-WORDS
/// outcome line stated above the button (owner review, same-day follow-up:
/// the preview could show claude unchanged + codex refused while Apply sat
/// enabled, implying a write that would not actually happen), and Apply
/// itself disabled outright when it would write nothing. `--force` is NEVER
/// folded into plain Apply -- a hand-authored (unmarked) target gets its own
/// separate "Overwrite hand-authored files" action, shown only when one
/// exists, with its own confirmation naming the paths before a
/// `--compile --apply --force` is ever sent.
struct AgentCompilePreviewView: View {
    let result: AgentCompileResult
    var applying: Bool = false
    var applyError: String = ""
    /// Called with `force: true` only from the SEPARATE Overwrite action --
    /// plain Apply always calls this with `force: false`.
    var onApply: (_ force: Bool) -> Void = { _ in }

    @State private var confirmingApply = false
    @State private var confirmingOverwrite = false

    /// Files a plain (non-force) apply would actually write: `new`/`drifted`
    /// in a dry-run preview, or `written` once `result.applied` is true (a
    /// re-apply's own preview of what's STILL left to do). Pure + static so
    /// the Apply-enabled and outcome-text decisions are unit-testable
    /// without mounting a view.
    static func writableFiles(_ result: AgentCompileResult) -> [AgentCompileResult.File] {
        result.targets.flatMap(\.files).filter { f in
            result.applied ? f.written : (f.status == "new" || f.status == "drifted")
        }
    }
    /// Hand-authored files a plain apply refuses (and force would
    /// overwrite): `unmarked` in a dry-run preview, or `refused` once
    /// `result.applied` is true.
    static func refusedPaths(_ result: AgentCompileResult) -> [String] {
        result.targets.flatMap { t in
            t.files.filter { f in result.applied ? f.refused : f.status == "unmarked" }
                .map { "\(t.target): \($0.path)" }
        }
    }

    /// The plain-words outcome stated above the button. Owner review
    /// (same-day follow-up): the preview could show claude unchanged +
    /// codex refused while Apply sat enabled, implying a write that would
    /// not actually happen -- this states exactly what a click does, in
    /// words, every time.
    static func outcomeText(_ result: AgentCompileResult) -> String {
        let writable = writableFiles(result)
        let refused = refusedPaths(result)
        let n = writable.count
        let filesWord = n == 1 ? "file" : "files"
        var text = result.applied
            ? "Apply wrote \(n) \(filesWord)."
            : "Apply writes \(n) \(filesWord)."
        if !refused.isEmpty {
            let refusedWord = refused.count == 1 ? "file is" : "files are"
            text += " \(refused.count) \(refusedWord) hand-authored and "
                + (result.applied ? "stayed as is" : "stays as is")
                + ", unless you choose Overwrite."
        } else if n == 0 {
            text = "Nothing to apply; every file is already up to date."
        }
        let skipped = result.skippedTargets.count
        if skipped > 0 {
            text += " \(skipped) \(skipped == 1 ? "engine is" : "engines are") skipped because this agent is not compatible with \(skipped == 1 ? "it" : "them")."
        }
        return text
    }

    private var writableFiles: [AgentCompileResult.File] { Self.writableFiles(result) }
    private var refusedPaths: [String] { Self.refusedPaths(result) }
    private var outcomeText: String { Self.outcomeText(result) }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            ScrollView {
                Text(AgentCompileDoc.build(result))
                    .font(.system(.body, design: .monospaced))
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            // A FIXED height, never a floor-only/banded flex frame: this
            // ScrollView now sits inside the sheet's own outer ScrollView
            // (the layout-overlap fix), and a nested scroller with only a
            // `minHeight` floor has nothing stable to measure against
            // there -- the same class RenderStormGuardTests pins for
            // CommandemSourceEditor, applied here too.
            .frame(height: 200)
            .overlay(RoundedRectangle(cornerRadius: 6).strokeBorder(.separator))

            if !applyError.isEmpty {
                Text(applyError).font(.caption).foregroundStyle(.red)
            }

            // The plain-words outcome, stated ABOVE the button(s) -- never
            // leave the user to infer what a click does from colored status
            // words alone.
            Text(outcomeText).font(.caption2).foregroundStyle(.secondary)

            HStack {
                if applying { ProgressView().controlSize(.small) }
                Spacer()
                if !refusedPaths.isEmpty {
                    Button("Overwrite hand-authored files\u{2026}") {
                        confirmingOverwrite = true
                    }
                    .disabled(applying)
                }
                Button(result.applied ? "Re-apply" : "Apply") {
                    confirmingApply = true
                }
                // Disabled outright when a plain apply would write nothing
                // -- never an enabled button whose click does less than it
                // implies.
                .disabled(applying || writableFiles.isEmpty)
            }
        }
        .confirmationDialog("Write these files?", isPresented: $confirmingApply, titleVisibility: .visible) {
            Button("Write the files") { onApply(false) }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("Nothing has been written yet. This writes \(writableFiles.count) "
                + (writableFiles.count == 1 ? "file" : "files") + " (shown above). "
                + "Hand-authored files are never touched by this button.")
        }
        .confirmationDialog("Overwrite hand-authored files?", isPresented: $confirmingOverwrite, titleVisibility: .visible) {
            Button("Overwrite", role: .destructive) { onApply(true) }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("These files have no commandem marker, meaning they were written by hand, "
                + "not by a previous compile: \(refusedPaths.joined(separator: ", ")). "
                + "Overwriting replaces their content with the compiled version.")
        }
    }
}
