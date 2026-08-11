import SwiftUI

// ConflictResolveSheet: the merge-conflict resolution UI (queued phase; the
// primary-use push's top strategic item). Agent branches make conflicts
// ROUTINE, and Review & Merge used to dead-end with "resolve in the repo".
// Now a conflicted merge opens this sheet: per-file Ours/Theirs choices (a
// choice stages the file), Open-in-editor for real manual merges, an
// optional check gate, then complete -- or abort, which is always one
// click and restores the pre-merge tree.
//
// Scope, honestly: Ours/Theirs covers the agent-branch common case (the
// agent rewrote a file you also touched -- you pick a side). Hunk-level
// interactive merging stays out; "Open in editor" + the conflict markers
// are the escape for genuinely interleaved edits.
struct ConflictResolveSheet: View {
    let project: String
    let branch: String
    let dir: String
    let commandemPath: String?
    let onDone: (Bool) -> Void   // true = merged; false = aborted/left

    @Environment(\.dismiss) private var dismiss
    @State private var files: [String] = []
    @State private var resolved: Set<String> = []
    @State private var previewFile: String?
    @State private var previewText = ""
    @State private var checkOutput = ""
    @State private var checking = false
    @State private var completing = false
    @State private var notice = ""

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack {
                Label("Resolve conflicts: \(branch) → \(project)",
                      systemImage: "arrow.triangle.merge")
                    .font(.title3.bold())
                Spacer()
                Button("Abort merge", role: .destructive) { Task { await abort() } }
                    .help("git merge --abort: restores the pre-merge working tree")
            }
            if !notice.isEmpty {
                Text(notice).font(.caption).foregroundStyle(.orange)
            }
            List(files, id: \.self, selection: $previewFile) { f in
                HStack(spacing: 8) {
                    Image(systemName: resolved.contains(f)
                          ? "checkmark.circle.fill" : "exclamationmark.triangle")
                        .foregroundStyle(resolved.contains(f) ? StatusPalette.good : StatusPalette.warn)
                    Text(f).font(.system(.callout, design: .monospaced)).lineLimit(1)
                    Spacer()
                    Button("Ours") { Task { await choose(f, side: "--ours") } }
                        .controlSize(.small)
                        .help("Keep \(project)'s current version of this file")
                    Button("Theirs") { Task { await choose(f, side: "--theirs") } }
                        .controlSize(.small)
                        .help("Take \(branch)'s version of this file")
                    Button {
                        openFileInVSCode((dir as NSString).appendingPathComponent(f))
                    } label: { Image(systemName: "square.and.pencil") }
                        .buttonStyle(.borderless)
                        .help("Open with conflict markers in the editor; stage it yourself when merged")
                }
                .padding(.vertical, 2)
            }
            .frame(minHeight: 160, maxHeight: 260)
            if let f = previewFile, !previewText.isEmpty {
                Text("Preview: \(f)").font(.caption.weight(.semibold))
                // The nested viewport is legitimate here (a fixed sheet, not a
                // row in another scroller), but the sheet VStack still probes
                // it for ideal height -- the embedded budget bounds what that
                // probe lays out (the branch-review wedge class).
                ScrollView { DiffText(raw: previewText, lineCap: DiffText.embeddedLineCap).padding(4) }
                    .frame(maxHeight: 200)  // bounded-scroller: DiffText embeddedLineCap budget, fixed sheet
            }
            if !checkOutput.isEmpty {
                ScrollView {
                    Text(String(DisplaySlice.tail(checkOutput, cap: 8 * 1024).shown))
                        .font(.caption.monospaced())
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                .frame(maxHeight: 120)  // bounded-scroller: single Text, 8KB tail slice, fixed sheet
            }
            HStack {
                Text(resolved.count == files.count && !files.isEmpty
                     ? "All files resolved."
                     : "\(files.count - resolved.count) unresolved file(s).")
                    .font(.caption).foregroundStyle(.secondary)
                Spacer()
                Button("Close (resolve later)") { onDone(false); dismiss() }
                Button(checking ? "Checking…" : "Check & complete merge") {
                    Task { await checkAndComplete() }
                }
                .buttonStyle(.borderedProminent)
                .disabled(completing || checking || files.isEmpty || resolved.count < files.count)
            }
        }
        .padding()
        .frame(minWidth: 640, minHeight: 420)
        .task { await load() }
        .onChange(of: previewFile) { f in Task { await loadPreview(f) } }
    }

    private func git(_ args: [String]) async -> CommandemExec.Result {
        await CommandemExec.captureRaw(binary: "/usr/bin/git", args: args, cwd: dir)
    }

    private func load() async {
        let r = await git(["diff", "--name-only", "--diff-filter=U"])
        files = r.output.split(separator: "\n").map(String.init)
        resolved = []
        previewFile = files.first
        await loadPreview(previewFile)
    }

    private func loadPreview(_ f: String?) async {
        previewText = ""
        guard let f else { return }
        // The combined-diff view shows exactly what conflicts (bounded).
        let r = await git(["diff", "--", f])
        previewText = String(DisplaySlice.head(r.output, cap: 32 * 1024).shown)
    }

    private func choose(_ f: String, side: String) async {
        let co = await git(["checkout", side, "--", f])
        guard co.ok else {
            notice = "checkout \(side) failed for \(f): \(co.combined.prefix(120))"
            return
        }
        let add = await git(["add", "--", f])
        guard add.ok else {
            notice = "stage failed for \(f)"
            return
        }
        resolved.insert(f)
        // A file resolved outside (editor path) also counts: re-scan.
        let u = await git(["diff", "--name-only", "--diff-filter=U"])
        let still = Set(u.output.split(separator: "\n").map(String.init))
        resolved = Set(files.filter { !still.contains($0) })
    }

    private func checkAndComplete() async {
        checking = true
        defer { checking = false }
        checkOutput = ""
        // The check gate: the project's own check_command must pass before
        // the merge commits (skippable only by resolving + committing in a
        // terminal -- the honest escape, not a button that hides failures).
        let chk = await CommandemExec.capture(commandemPath: commandemPath, ["check", project])
        // Exit 2 = "not a periodic project" (no check_command), NOT a
        // failing check (audit H5): treating it as failure dead-ended every
        // project without checks configured. Skip the gate and say so.
        if chk.exitCode == 2 {
            checkOutput = "No check_command configured for \(project) -- completing without a check gate."
        } else if !chk.ok {
            checkOutput = chk.combined
            notice = "Checks failed -- the merge is NOT committed. Fix (or abort), then retry."
            return
        }
        completing = true
        let c = await git(["commit", "--no-edit"])
        completing = false
        if c.ok {
            onDone(true)
            dismiss()
        } else {
            notice = "commit failed: \(c.combined.prefix(160))"
        }
    }

    private func abort() async {
        let r = await git(["merge", "--abort"])
        if !r.ok {
            // Never discard this failure (audit H5): an abort that didn't
            // work leaves a half-merged tree the user must know about.
            notice = "merge --abort FAILED: \(r.combined.prefix(160)) -- the working tree may still be mid-merge."
            return
        }
        onDone(false)
        dismiss()
    }
}
