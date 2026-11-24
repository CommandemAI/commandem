import SwiftUI

// TagReleaseSheet (phase 144): release tagging had no UI -- the tag IS the
// version (no hand-maintained constant), so cutting a release is exactly one
// annotated tag, optionally mirrored as a GitHub release. This sheet shows
// the git-describe context (what you are tagging on top of), takes tag +
// message, and creates them via the app's sanctioned git/gh side-channels.
// Outward-facing semantics: the Create button IS the confirm (one click, the
// dialog is the review), and the gh half is an explicit opt-in toggle that
// disables itself when gh is absent.
struct TagReleaseSheet: View {
    let project: String
    let workingDir: String
    let onDone: (String) -> Void
    @Environment(\.dismiss) private var dismiss

    @State private var describe = "…"
    @State private var lastTag = ""
    @State private var tag = ""
    @State private var message = ""
    @State private var alsoGH = false
    @State private var ghAvailable = false
    @State private var working = false
    @State private var error = ""

    var body: some View {
        VStack(alignment: .leading, spacing: Space.md) {
            Label("Tag release · \(project)", systemImage: "tag")
                .font(.title3).bold()
            Text("HEAD is \(describe)\(lastTag.isEmpty ? "" : " · last tag \(lastTag)")")
                .font(.system(.caption, design: .monospaced)).foregroundStyle(.secondary)
            TextField("Tag (e.g. v1.2.0)", text: $tag)
                .textFieldStyle(.roundedBorder)
            TextField("Annotation message", text: $message)
                .textFieldStyle(.roundedBorder)
            Toggle("Also create a GitHub release (gh)", isOn: $alsoGH)
                .disabled(!ghAvailable)
                .help(ghAvailable ? "Runs `gh release create` after tagging."
                                  : "gh CLI not found on PATH.")
            if !error.isEmpty {
                Text(error).font(.caption).foregroundStyle(StatusPalette.bad).lineLimit(3)
            }
            HStack {
                Spacer()
                Button("Cancel") { dismiss() }.keyboardShortcut(.cancelAction)
                Button(working ? "Creating…" : "Create tag") { Task { await create() } }
                    .buttonStyle(.borderedProminent)
                    .disabled(working || tag.trimmingCharacters(in: .whitespaces).isEmpty
                              || message.trimmingCharacters(in: .whitespaces).isEmpty)
            }
        }
        .padding()
        .frame(width: 440)
        .task { await loadContext() }
    }

    private func loadContext() async {
        let d = await CommandemExec.captureRaw(
            binary: "/usr/bin/git", args: ["describe", "--tags", "--always", "--dirty"],
            cwd: workingDir)
        describe = d.exitCode == 0 ? d.output.trimmingCharacters(in: .whitespacesAndNewlines)
                                   : "(no describe)"
        let t = await CommandemExec.captureRaw(
            binary: "/usr/bin/git", args: ["describe", "--tags", "--abbrev=0"],
            cwd: workingDir)
        lastTag = t.exitCode == 0 ? t.output.trimmingCharacters(in: .whitespacesAndNewlines) : ""
        ghAvailable = await CommandemExec.captureRaw(
            binary: "/usr/bin/env", args: ["which", "gh"], cwd: nil).exitCode == 0
    }

    private func create() async {
        working = true
        defer { working = false }
        error = ""
        let name = tag.trimmingCharacters(in: .whitespaces)
        let tr = await CommandemExec.captureRaw(
            binary: "/usr/bin/git", args: ["tag", "-a", name, "-m", message],
            cwd: workingDir)
        guard tr.exitCode == 0 else {
            error = "git tag failed: \(tr.combined.suffix(200))"
            return
        }
        if alsoGH {
            // The tag must be on the remote before gh can attach a release;
            // push only the tag ref (not branches) -- minimal, explicit.
            let pr = await CommandemExec.captureRaw(
                binary: "/usr/bin/git", args: ["push", "origin", name], cwd: workingDir)
            guard pr.exitCode == 0 else {
                error = "tag created locally, but pushing it failed: \(pr.combined.suffix(160))"
                return
            }
            let gr = await CommandemExec.captureRaw(
                binary: "/usr/bin/env",
                args: ["gh", "release", "create", name, "--title", name, "--notes", message],
                cwd: workingDir)
            guard gr.exitCode == 0 else {
                error = "tag pushed, but gh release failed: \(gr.combined.suffix(160))"
                return
            }
            onDone("Tagged + released \(name) on \(project)")
        } else {
            onDone("Tagged \(name) on \(project) (local; push when ready)")
        }
        dismiss()
    }
}
