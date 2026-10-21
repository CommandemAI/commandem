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
            for f in t.files { h.combine(f.path); h.combine(f.status); h.combine(f.written); h.combine(f.refused) }
            for w in t.warnings { h.combine(w.field); h.combine(w.message) }
        }
        return h.finalize()
    }
}

/// The compile-preview panel: the ONE document (built above) plus an
/// explicit, separate "Apply" action. Nothing is written by viewing this --
/// only the Apply button spends a write, and a hand-authored (unmarked)
/// target is surfaced BEFORE the user can silently clobber it: Apply first
/// asks for confirmation, and if any planned file is unmarked, the
/// confirmation names them and requires an explicit "overwrite anyway"
/// opt-in before a force apply is sent.
struct AgentCompilePreviewView: View {
    let result: AgentCompileResult
    var applying: Bool = false
    var applyError: String = ""
    /// Called with `force: true` only when the user explicitly opted into
    /// overwriting a hand-authored file in the confirmation sheet below.
    var onApply: (_ force: Bool) -> Void = { _ in }

    @State private var confirming = false

    private var unmarkedPaths: [String] {
        result.targets.flatMap { t in t.files.filter { $0.status == "unmarked" }.map { "\(t.target): \($0.path)" } }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            ScrollView {
                Text(AgentCompileDoc.build(result))
                    .font(.system(.body, design: .monospaced))
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .frame(minHeight: 120, maxHeight: 220)
            .overlay(RoundedRectangle(cornerRadius: 6).strokeBorder(.separator))

            if !applyError.isEmpty {
                Text(applyError).font(.caption).foregroundStyle(.red)
            }

            HStack {
                if applying { ProgressView().controlSize(.small) }
                Spacer()
                Button(result.applied ? "Re-apply" : "Apply") {
                    confirming = true
                }
                .disabled(applying)
            }
        }
        .confirmationDialog(
            unmarkedPaths.isEmpty ? "Write these files?" : "Some files are hand-authored",
            isPresented: $confirming, titleVisibility: .visible
        ) {
            if unmarkedPaths.isEmpty {
                Button("Write the files") { onApply(false) }
                Button("Cancel", role: .cancel) {}
            } else {
                Button("Skip the hand-authored files, write the rest") { onApply(false) }
                Button("Overwrite the hand-authored files too") { onApply(true) }
                Button("Cancel", role: .cancel) {}
            }
        } message: {
            if unmarkedPaths.isEmpty {
                Text("Nothing has been written yet. This writes the file(s) shown above.")
            } else {
                Text("These files have no commandem marker, meaning they were written by hand, "
                    + "not by a previous compile: \(unmarkedPaths.joined(separator: ", ")). "
                    + "They are skipped unless you choose to overwrite them.")
            }
        }
    }
}
