import SwiftUI

// BriefEditorView edits the standing directives file that
// `commandem brief --apply` propagates into every project's CLAUDE.md.
struct BriefEditorView: View {
    let model: CommandemModel
    @Environment(\.dismiss) private var dismiss
    @State private var content = ""
    @State private var loaded = false
    @State private var saving = false
    @State private var dryRunOutput = ""
    @State private var lastError = ""

    private var directivesPath: String {
        let home = FileManager.default.homeDirectoryForCurrentUser.path
        return "\(home)/Library/Application Support/commandem/directives.md"
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text("Standing Directives").font(.title2).bold()
                Spacer()
                Button("Close") { dismiss() }
                    .keyboardShortcut(.cancelAction)
            }
            .padding()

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
        .frame(minWidth: 700, idealWidth: 700, minHeight: 600, idealHeight: 600)
        .task { loadDirectives() }
    }

    private func loadDirectives() {
        if let data = FileManager.default.contents(atPath: directivesPath),
           let str = String(data: data, encoding: .utf8) {
            content = str
        } else {
            content = "# Standing directives\n\n(Write your directives here. They will be propagated to every project's CLAUDE.md by `commandem brief --apply`.)\n"
        }
        loaded = true
    }

    private func dryRun() async {
        saving = true
        lastError = ""
        do {
            try content.write(toFile: directivesPath, atomically: true,
                              encoding: .utf8)
        } catch {
            lastError = "write failed: \(error.localizedDescription)"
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
        } catch {
            lastError = "write failed: \(error.localizedDescription)"
            saving = false
            return
        }
        let r = await CommandemExec.capture(
            commandemPath: model.commandemPath, ["brief", "--apply"])
        dryRunOutput = r.combined
        if r.ok {
            model.flash("Directives applied to all projects")
        } else {
            lastError = "brief --apply exited \(r.exitCode)"
        }
        saving = false
    }
}
