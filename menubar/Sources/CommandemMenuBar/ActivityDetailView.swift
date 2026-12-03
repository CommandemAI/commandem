import SwiftUI

// Detail for a tapped feed item. For a COMMIT it shows the message, the changed
// files, and the diff -- via `git show` through the sanctioned read-only git
// side-channel (the same CommandemExec.captureRaw the diff pane uses). For other
// kinds it shows what the event carries. Read-only.
struct ActivityDetailView: View {
    let event: CommandemActivity.Event
    let workingDir: String?
    let onClose: () -> Void
    // Only the instruction_change detail acts (Accept / Trust); both default so
    // every other call site is unchanged.
    var commandemPath: String? = nil
    var onChanged: (() -> Void)? = nil
    /// Snapshot seam: a ready header and patch, so a render never runs git.
    var fixtureCommit: (header: String, patch: [String])? = nil

    @State private var acting = false
    @State private var actionNote = ""
    @State private var header = ""       // commit: author/date + message + --stat (files)
    @State private var diff = AttributedString()
    @State private var truncated = false
    @State private var loading = false
    @State private var loadError = ""

    private let diffCap = 600

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: Space.sm) {
                Image(systemName: kindGlyph).foregroundStyle(.secondary)
                VStack(alignment: .leading, spacing: 1) {
                    Text(event.project).font(.headline)
                    Text(event.title).font(.caption).foregroundStyle(.secondary).lineLimit(2)
                }
                Spacer()
                Button("Done") { onClose() }.keyboardShortcut(.cancelAction)
            }
            .padding(Space.md)
            Divider()

            ScrollView {
                VStack(alignment: .leading, spacing: Space.sm) {
                    if loading { ProgressView().controlSize(.small) }
                    if !loadError.isEmpty {
                        Text(loadError).foregroundStyle(StatusPalette.bad).font(.callout)
                            .textSelection(.enabled)
                    }
                    if !header.isEmpty {
                        // Phase:/Ticket: trailers + <project>#<n> refs are
                        // live links to the phase (272 leg 2; the trailer's
                        // project is this event's).
                        Text(ActivityRefLink.attributed(header, project: event.project))
                            .font(.system(.caption, design: .monospaced))
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    if !diff.characters.isEmpty {
                        Divider()
                        // One document, not a Text per line (render-performance rule).
                        Text(diff)
                            .font(.system(.caption2, design: .monospaced))
                            .fixedSize(horizontal: false, vertical: true)
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                        if truncated {
                            Text("… diff truncated (\(diffCap) lines shown)")
                                .font(.caption2).foregroundStyle(.tertiary)
                        }
                    }
                    if event.kind == "instruction_change" { instructionDetail }
                    else if event.kind != "commit" { nonCommitDetail }
                }
                .padding(Space.md)
            }
        }
        .frame(width: 640, height: 520)
        .task { await load() }
    }

    @ViewBuilder private var nonCommitDetail: some View {
        VStack(alignment: .leading, spacing: 6) {
            if let d = event.detail, !d.isEmpty { labeled("Detail", d) }
            if let ok = event.ok { labeled("Result", ok ? "ok" : "failed") }
            labeled("When", event.ts)
            if event.kind == "run" {
                Text("Full run receipts are in the queue's Receipts view (`commandem queue --receipts`).")
                    .font(.caption2).foregroundStyle(.tertiary)
            }
        }
    }

    // An instruction or memory file change. Calm by default: the entry says what
    // changed and who the evidence points to. Only a change that needs a look
    // (an agent run, an install, a third-party clone) offers Accept; a cloned
    // file offers Trust. The diff is already redacted and capped Go-side and is
    // rendered as ONE text document, not a stack of rows.
    @ViewBuilder private var instructionDetail: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            if let d = event.detail, !d.isEmpty {
                Text(Self.diffDocument(d))
                    .font(.system(.caption2, design: .monospaced))
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
            } else {
                Text("No line changes to show.").font(.caption).foregroundStyle(.secondary)
            }
            labeled("When", event.ts)
            if event.needsReview == true || event.trustFile != nil {
                HStack(spacing: Space.sm) {
                    if event.needsReview == true {
                        Button("Accept") { run(["instructions", "accept", event.id, "--apply"]) }
                            .help("Mark this change as reviewed. The file is left as it is.")
                    }
                    if let f = event.trustFile {
                        Button("Trust \(f)") { run(["instructions", "trust", event.project, f, "--apply"]) }
                            .help("Mark this file as yours. Commandem never edits or removes it.")
                    }
                    if acting { ProgressView().controlSize(.small) }
                    if !actionNote.isEmpty {
                        Text(actionNote).font(.caption).foregroundStyle(.secondary)
                    }
                }
            }
        }
    }

    static func diffDocument(_ text: String) -> AttributedString {
        var out = AttributedString()
        let lines = text.components(separatedBy: "\n")
        for (i, l) in lines.enumerated() {
            var a = AttributedString(l + (i < lines.count - 1 ? "\n" : ""))
            if l.hasPrefix("+") { a.foregroundColor = StatusPalette.good }
            else if l.hasPrefix("-") { a.foregroundColor = StatusPalette.bad }
            else { a.foregroundColor = .secondary }
            out += a
        }
        return out
    }

    private func run(_ args: [String]) {
        acting = true
        Task {
            let r = await CommandemExec.capture(commandemPath: commandemPath, args)
            acting = false
            actionNote = r.ok ? "Done." : "Could not complete that. Run it from the terminal to see why."
            if r.ok { onChanged?() }
        }
    }

    private func labeled(_ k: String, _ v: String) -> some View {
        HStack(alignment: .top, spacing: Space.sm) {
            Text(k).font(.caption.weight(.semibold)).frame(width: 70, alignment: .leading)
            Text(v).font(.caption).foregroundStyle(.secondary).textSelection(.enabled)
        }
    }

    // load runs `git show` for a commit: the --stat (message + changed files)
    // then the patch. Non-commit kinds have nothing to fetch.
    private func load() async {
        guard event.kind == "commit" else { return }
        if let f = fixtureCommit {
            header = f.header
            let built = ActivityCommitDetail.patchDocument(lines: f.patch, cap: diffCap)
            diff = built.document
            truncated = built.truncated
            return
        }
        if let why = ActivityCommitDetail.blocker(workingDir: workingDir, sha: event.detail) {
            loadError = why
            return
        }
        guard let wd = workingDir, let sha = event.detail else { return }
        loading = true
        defer { loading = false }
        let h = await CommandemExec.captureRaw(binary: "/usr/bin/git",
            args: ["show", "--stat", "--format=%an  %ad%n%n%B", sha], cwd: wd)
        guard h.ok else { loadError = ActivityCommitDetail.unreadable(sha: sha, workingDir: wd); return }
        header = h.output.trimmingCharacters(in: .whitespacesAndNewlines)
        let d = await CommandemExec.captureRaw(binary: "/usr/bin/git",
            args: ["show", "--format=", sha], cwd: wd)
        if d.ok {
            var lines = d.output.components(separatedBy: "\n")
            while lines.last == "" { lines.removeLast() }
            let built = ActivityCommitDetail.patchDocument(lines: lines, cap: diffCap)
            diff = built.document
            truncated = built.truncated
        } else {
            loadError = ActivityCommitDetail.patchUnreadable
        }
    }

    private var kindGlyph: String {
        switch event.kind {
        case "commit": return "arrow.triangle.branch"
        case "run": return "cpu"
        case "deploy": return "shippingbox"
        case "instruction_change": return "doc.text.magnifyingglass"
        default: return "checkmark.seal"
        }
    }
}
