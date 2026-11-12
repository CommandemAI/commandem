import SwiftUI

// Agent Builder import/export (Mission m-ad137ec2 task t-a955b0d5, U3
// slice). Two halves, both read-only CLI previews that graduate into an
// explicit, separate write/action only on a confirmed tap -- never on
// merely viewing a tab, the same split U2's compile preview holds.
//
// IMPORT: `agents <project> --import <file> --json` (dry run) maps a
// Managed Agents YAML/JSON file's top-level fields onto commandem.agent's
// schema. The design doc's own affordance ledger calls this out alongside
// Compile's warning rows: "Warning rows (lossy fields) | Compile / Import |
// one document, capped at 200 rows with a '+N more' line | kept." So the
// mapping table renders through the SAME document-not-rows shape
// `AgentCompileDoc` established -- one `Text` over an `AttributedString`,
// never a `ForEach` of per-field SwiftUI rows -- rather than a new pattern.
//
// EXPORT/DEPLOY live mostly in AgentBuilderSheet.swift's `rawSection` (they
// extend the Raw toggle U2 already shipped), but the Deploy tab's own
// static copy stating what it does NOT do is kept here, next to the import
// mapping doc, since both are the "preview only, explicit write is
// separate" story this file tells end to end.
enum AgentImportDoc {
    /// Mirrors AgentCompileDoc.maxWarnings -- the design doc's shared
    /// "capped at 200 rows with a +N more line" convention.
    static let maxRows = 200

    static func build(_ result: AgentImportResult) -> AttributedString {
        var out = AttributedString()
        out += header(result)
        if result.mapping.isEmpty {
            var none = AttributedString("  (no mapped fields in this file)\n")
            none.font = .caption
            none.foregroundColor = .secondary
            out += none
        }
        var shown = 0
        var hidden = 0
        for row in result.mapping {
            if shown >= maxRows {
                hidden += 1
                continue
            }
            shown += 1
            out += rowLine(row)
        }
        if hidden > 0 {
            var note = AttributedString("\n\u{2026} \(hidden) more field(s) not shown.")
            note.font = .caption
            note.foregroundColor = .secondary
            out += note
        }
        out += AttributedString("\n")
        out += footer(result)
        return out
    }

    private static func header(_ result: AgentImportResult) -> AttributedString {
        var h = AttributedString("Importing \u{201c}\(result.name)\u{201d} as \(result.slug)\n")
        h.font = .system(.callout, weight: .semibold)
        h.foregroundColor = .primary
        return h
    }

    // Coordinator review (U3 off-screen snapshots): two fixes to the row
    // text, both about not padding real information with noise or
    // punctuation CLAUDE.md forbids.
    //
    // 1. NO EM-DASHES in user-facing strings (CLAUDE.md: "periods or
    //    '(detail)' instead"). The old separator was U+2014; every detail
    //    below is punctuated with a period or parens instead.
    // 2. The CLI's own `note` field is the SAME generic "modeled field"
    //    boilerplate for every exact/mapped/lossy-import row (cmd/commandem/
    //    agentsdef.go's `buildManagedImportMapping`) -- it carries zero
    //    information and is dropped outright for "exact" (lossless, nothing
    //    to say) rather than shown as noise. For "mapped" and "lossy"
    //    rows, a REAL explanation is shown instead via `knownFieldDetail`
    //    below -- see its doc comment for why this is sourced, not
    //    invented. "passthrough" is the one class where the CLI's `note`
    //    IS already real information ("retained verbatim in managed.raw"),
    //    so that one is kept verbatim.
    private static func rowLine(_ row: AgentImportMappingRow) -> AttributedString {
        var field = AttributedString("  \(row.field)")
        field.font = .system(.body, design: .monospaced)
        var kind = AttributedString("  \(kindLabel(row.kind))")
        kind.font = .system(.body, design: .monospaced, weight: .semibold)
        kind.foregroundColor = kindColor(row.kind)
        var line = field
        line += kind
        line += AttributedString("\n")
        if let detail = detailText(row) {
            var detailLine = AttributedString("    \(detail)\n")
            detailLine.font = .caption
            detailLine.foregroundColor = .secondary
            line += detailLine
        }
        return line
    }

    /// Per-field explanation text for a `mapped` or `lossy-import` row --
    /// sourced VERBATIM in substance from docs/design-agent-builder.md
    /// section 1.3's import/export map (never invented; the design doc is
    /// the one place this project records WHY a field is classified the
    /// way it is). Today the CLI's `managedModeledTopLevelKeys` only ever
    /// classifies "tools" and "multiagent" as `mapped`, and only "skills"
    /// as `lossy-import` -- so those are the three entries here. A field
    /// this map doesn't cover (a future CLI change, or a class this build
    /// doesn't fully understand yet) falls through to `detailText`'s
    /// honest fallback below rather than a guessed sentence.
    private static let knownFieldDetail: [String: String] = [
        "tools": "Core capabilities (bash, read, write, edit, glob, grep, web_fetch, web_search) map one to one. "
            + "A custom hosted tool has no local executor and stays unrunnable locally.",
        "multiagent": "Workflow and subagent enable flags map directly. The advisor binds to a local model id "
            + "(it is consulted on ESCALATE here, not mid-turn, the one way this differs from Managed's advisor).",
        "skills": "A custom skill id only maps to a local name through an explicit link table, which does not "
            + "exist yet. Unlinked skill ids are kept as-is so export can restore them.",
    ]

    /// The detail line shown under a row, per class. `nil` means no line
    /// (exact rows: lossless, nothing to disclose).
    private static func detailText(_ row: AgentImportMappingRow) -> String? {
        switch row.kind {
        case "exact":
            return nil
        case "mapped":
            return knownFieldDetail[row.field]
                ?? "Maps to an equivalent local field (the CLI does not detail the mapping for this field yet)."
        case "lossy-import":
            return knownFieldDetail[row.field]
                ?? "The CLI does not yet explain what is lost for this field. Filed as a follow-up."
        case "passthrough":
            return row.note.isEmpty ? nil : row.note
        default:
            return row.note.isEmpty ? nil : row.note
        }
    }

    /// Go's own mapping vocabulary (cmd/commandem/agentsdef.go's
    /// `managedModeledTopLevelKeys` + `buildManagedImportMapping`), shown
    /// verbatim -- never re-labelled into a different word than the CLI's
    /// own class, so a user reading this and a user reading the raw
    /// `--json` see the same term.
    private static func kindLabel(_ raw: String) -> String {
        switch raw {
        case "exact": return "exact"
        case "mapped": return "mapped"
        case "lossy-import": return "lossy"
        case "passthrough": return "passthrough"
        default: return raw
        }
    }

    private static func kindColor(_ raw: String) -> Color {
        switch raw {
        case "exact", "mapped": return StatusPalette.good
        case "lossy-import": return StatusPalette.warn
        case "passthrough": return .secondary
        default: return StatusPalette.warn
        }
    }

    private static func footer(_ result: AgentImportResult) -> AttributedString {
        var note: AttributedString
        if result.applied {
            note = AttributedString("This definition has been saved.")
        } else {
            note = AttributedString("Nothing has been written yet. This is a preview of what Save would write.")
        }
        note.font = .caption.italic()
        note.foregroundColor = .secondary
        return note
    }

    /// Stable content key, the DiffDoc/AgentCompileDoc.docKey precedent, so
    /// a representable rebuilds storage only when the result actually
    /// changes.
    static func docKey(_ result: AgentImportResult) -> Int {
        var h = Hasher()
        h.combine(result.slug)
        h.combine(result.name)
        h.combine(result.applied)
        for row in result.mapping {
            h.combine(row.field)
            h.combine(row.kind)
            h.combine(row.note)
        }
        return h.finalize()
    }
}

/// The import-preview panel: the ONE mapping document (built above), a
/// PLAIN-WORDS outcome line stated above the button (the same owner-review
/// fix AgentCompilePreviewView applies: never an enabled write button whose
/// click does something other than what the words above it say), and the
/// explicit Save action.
///
/// OVERWRITE PROMPT (Round 1): the CLI now refuses `--import --apply` over an
/// existing agent unless `--force` is passed, and reports `exists` in the
/// preview. When `result.exists` (the CLI's own answer) or `collisionName`
/// (the already-loaded list, a fallback for an older binary) says an agent
/// would be replaced, Save opens a "Replace the existing agent?" prompt and
/// `onApply(true)` (-> `--force`) fires ONLY from its confirm button. A plain
/// Save on a free name always calls `onApply(false)`.
struct AgentImportPreviewView: View {
    let result: AgentImportResult
    var collisionName: String? = nil
    var applying: Bool = false
    var applyError: String = ""
    /// `force` is true only after the owner confirmed replacing an existing agent.
    var onApply: (_ force: Bool) -> Void = { _ in }

    @State private var confirmingSave = false

    /// Would saving replace an existing agent?
    static func replaces(_ result: AgentImportResult, collisionName: String?) -> Bool {
        !result.applied && (result.exists || collisionName != nil)
    }

    /// The plain-words outcome stated above the button. Pure + static so
    /// it's unit-testable without mounting a view, the AgentCompilePreviewView
    /// precedent.
    static func outcomeText(_ result: AgentImportResult, collisionName: String?) -> String {
        if result.applied {
            return "Saved \u{201c}\(result.name)\u{201d} as \(result.slug)."
        }
        var text = "Saves \u{201c}\(result.name)\u{201d} as a new agent definition (slug \(result.slug))."
        if replaces(result, collisionName: collisionName) {
            let who = collisionName.map { "\u{201c}\($0)\u{201d}" } ?? "\u{201c}\(result.slug)\u{201d}"
            text = "An agent named \(who) already exists. Saving would OVERWRITE it with this import. "
                + "Nothing is replaced unless you confirm."
        }
        return text
    }

    private var replaces: Bool { Self.replaces(result, collisionName: collisionName) }
    private var outcomeText: String { Self.outcomeText(result, collisionName: collisionName) }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            ScrollView {
                Text(AgentImportDoc.build(result))
                    .font(.system(.body, design: .monospaced))
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            // A FIXED height, never a floor-only/banded flex frame -- the
            // same RenderStormGuardTests-pinned class AgentCompilePreviewView
            // and CommandemSourceEditor's own frames avoid.
            .frame(height: 170)
            .overlay(RoundedRectangle(cornerRadius: 6).strokeBorder(.separator))

            if !applyError.isEmpty {
                Text(applyError).font(.caption).foregroundStyle(.red)
            }

            Text(outcomeText).font(.caption2).foregroundStyle(replaces ? .orange : .secondary)

            HStack {
                if applying { ProgressView().controlSize(.small) }
                Spacer()
                Button(result.applied ? "Saved" : (replaces ? "Replace\u{2026}" : "Save")) {
                    if replaces { confirmingSave = true } else { onApply(false) }
                }
                .disabled(applying || result.applied)
            }
        }
        .confirmationDialog("Replace the existing agent?",
                            isPresented: $confirmingSave, titleVisibility: .visible) {
            Button("Replace and save", role: .destructive) { onApply(true) }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("An agent with the slug \u{201c}\(result.slug)\u{201d} already exists"
                + (collisionName.map { " (\u{201c}\($0)\u{201d})" } ?? "")
                + ". Saving replaces its definition with this import. This cannot be undone from here.")
        }
    }
}
