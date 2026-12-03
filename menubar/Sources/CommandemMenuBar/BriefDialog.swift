import SwiftUI

// BriefEditorView edits the standing directives file that
// `commandem brief --apply` propagates into every project's CLAUDE.md.
struct BriefEditorView: View {
    @Environment(\.renderContext) private var renderContext
    let model: CommandemModel
    /// Set when hosted as a main-window WorkPane (a stable reference, NOT a
    /// closure: see WorkPaneHost). The chrome owns title and close.
    var paneHost: WorkPaneHost? = nil
    private var inPane: Bool { paneHost != nil }
    @Environment(\.dismiss) private var dismiss
    @State private var paneGeneration: Int? = nil
    @State private var content = ""
    @State private var loaded = false
    @State private var saving = false
    @State private var dryRunOutput = ""
    @State private var lastError = ""
    /// Text last written to (or read from) directives.md; `content` differing
    /// from it means unsaved edits. The sheet needed an explicit Close; the
    /// pane also closes on Esc, a project selection and the x.
    @State private var savedText = ""
    @State private var restoredNotice = false
    private var draft: BriefDraft { BriefDraft(saved: savedText, current: content) }

    private var directivesPath: String {
        CommandemSupportDir.resolved.appendingPathComponent("directives.md").path
    }

    var body: some View {
        let _ = RenderWatch.tick("BriefEditorView", context: renderContext)
        VStack(alignment: .leading, spacing: 0) {
            if !inPane {
                HStack {
                    Text(ProductPaneName.standingDirectives).font(.title2).bold()
                    Spacer()
                    Button("Close") { dismiss() }
                        .keyboardShortcut(.cancelAction)
                }
                .padding()
            }

            Text("Your standing directives for every project. Save & Apply writes them as a text block into each project's CLAUDE.md; your own notes in those files are preserved and nothing is run. Dry-run previews first.")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.horizontal)

            Divider().padding(.top, Space.sm)

            if !loaded {
                HStack { Spacer(); ProgressView().controlSize(.small); Spacer() }
                    .padding()
            } else {
                CommandemSourceEditor(text: $content, languageHint: "md")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }

            if restoredNotice {
                Text("Restored your unsaved edits from before the pane closed.")
                    .font(.caption).foregroundStyle(.secondary).padding(.horizontal)
            }
            if !lastError.isEmpty {
                Text(lastError).font(.caption).foregroundStyle(.red)
                    .padding(.horizontal)
            }

            Divider()

            HStack(spacing: Space.md) {
                Button("Dry-run (commandem brief)") {
                    Task { await dryRun() }
                }
                .disabled(saving)
                Button("Save & Apply") {
                    Task { await saveAndApply() }
                }
                .disabled(saving)
                if saving {
                    ProgressView().controlSize(.small)
                }
                Spacer()
            }
            .padding()

            if !dryRunOutput.isEmpty {
                ScrollView {
                    Text(String(DisplaySlice.tail(dryRunOutput, cap: 16 * 1024).shown))  // audit #19
                        .font(.system(.caption, design: .monospaced))
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(Space.sm)
                }
                .frame(maxHeight: 200)  // bounded-scroller: single Text, 16KB display slice, fixed sheet, no churn
                .themedSurface(.inset, fallback: Color.secondary.opacity(0.08),
                               in: RoundedRectangle(cornerRadius: Radius.sm))
                .padding(.horizontal)
                .padding(.bottom)
            }
        }
        .frame(minWidth: inPane ? nil : 700, idealWidth: inPane ? nil : 700,
               maxWidth: inPane ? .infinity : nil,
               minHeight: inPane ? nil : 600, idealHeight: inPane ? nil : 600,
               maxHeight: inPane ? .infinity : nil)
        .task { loadDirectives() }
        .onAppear {
            // The chrome asks before a user-initiated close (x, Esc, selecting a
            // project) while this is true, and owns the confirmation dialog.
            paneGeneration = paneHost?.claimMount()
            paneHost?.hasUnsavedWork = { draft.isDirty }
            paneHost?.unsavedWorkSummary = "Your standing directives have unsaved edits. Dry-run or Save & Apply writes them."
            paneHost?.onDiscard = { BriefDraftStash.clear(); savedText = content }
        }
        .onDisappear {
            paneHost?.reset(generation: paneGeneration)
            // Paths that clear the pane directly (another super-pane opening)
            // cannot be guarded; stash the text so it is not lost. A confirmed
            // Discard cleared it already (onDiscard), so it is not restored.
            if draft.isDirty { BriefDraftStash.stash(content) }
        }
    }

    private func loadDirectives() {
        if let data = FileManager.default.contents(atPath: directivesPath),
           let str = String(data: data, encoding: .utf8) {
            content = str
            savedText = str
        } else {
            content = "# Standing directives\n\n(Write your directives here. They will be propagated to every project's CLAUDE.md by `commandem brief --apply`.)\n"
            savedText = content
        }
        if let stashed = BriefDraftStash.take(), stashed != content {
            content = stashed
            restoredNotice = true
        }
        loaded = true
    }

    private func dryRun() async {
        saving = true
        lastError = ""
        do {
            try content.write(toFile: directivesPath, atomically: true,
                              encoding: .utf8)
            savedText = content
        } catch {
            lastError = UserErrorText.describe(error, fallback: "Could not save the brief.")
            saving = false
            return
        }
        let r = await CommandemExec.capture(
            commandemPath: model.commandemPath, ["brief"])
        dryRunOutput = r.combined
        if !r.ok { lastError = "brief exited \(r.exitCode)" }
        saving = false
    }

    private func saveAndApply() async {
        saving = true
        lastError = ""
        do {
            try content.write(toFile: directivesPath, atomically: true,
                              encoding: .utf8)
            savedText = content
        } catch {
            lastError = UserErrorText.describe(error, fallback: "Could not save the brief.")
            saving = false
            return
        }
        let r = await CommandemExec.capture(
            commandemPath: model.commandemPath, ["brief", "--apply"])
        dryRunOutput = r.combined
        if r.ok {
            model.flash("\(ProductPaneName.standingDirectives) applied to all projects")
        } else {
            lastError = "brief --apply exited \(r.exitCode)"
        }
        saving = false
    }
}
