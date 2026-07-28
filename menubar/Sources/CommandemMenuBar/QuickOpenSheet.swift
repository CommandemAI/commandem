import SwiftUI

// QuickOpenSheet: fuzzy file open (Cmd-Shift-O, Xcode Open Quickly parity;
// Cmd-P alias), scoped to the selected project.
// The minor-edit-parity phase's first item and the one that decides whether
// a small edit feels like a detour: without it, touching a file means
// navigating a tree; with it, two keystrokes and typing.
//
// Files come from `git ls-files` (respects .gitignore, no walk of
// node_modules), loaded once per open into @State. Matching is subsequence
// fuzzy over the path with a simple, explainable score: earlier matches and
// basename hits rank first -- no fancy ranking that surprises.
struct QuickOpenSheet: View {
    let project: String
    let workingDir: String
    let onOpen: (String) -> Void   // repo-relative path

    @Environment(\.dismiss) private var dismiss
    @State private var query = ""
    @State private var files: [String] = []
    @State private var loading = true
    @State private var selection: Int = 0

    // Bounded: a huge repo must not put 100k rows through layout (the
    // DisplaySlice doctrine applied to a list).
    private static let maxRows = 200

    private var matches: [String] {
        let q = query.trimmingCharacters(in: .whitespaces)
        guard !q.isEmpty else { return Array(files.prefix(Self.maxRows)) }
        let scored = files.compactMap { f -> (String, Int)? in
            guard let s = QuickOpenSheet.score(path: f, query: q) else { return nil }
            return (f, s)
        }
        return scored.sorted { $0.1 == $1.1 ? $0.0.count < $1.0.count : $0.1 > $1.1 }
            .prefix(Self.maxRows).map(\.0)
    }

    /// Subsequence match with a transparent score. The BASENAME is scored
    /// first and wins outright when it matches: a greedy left-to-right scan
    /// over the whole path would consume the query in a DIRECTORY segment
    /// and never reach the filename (typing "rules" in a repo with a
    /// rules/ directory ranked the wrong files first -- caught by the
    /// ranking test). Falls back to the full path, scored lower. +2 per
    /// contiguous run either way. nil = no match. Pure, unit-tested.
    static func score(path: String, query: String) -> Int? {
        let base = (path as NSString).lastPathComponent
        if let s = subsequenceScore(base.lowercased(), query.lowercased()) {
            return s + 1000 // basename hits outrank every path-only hit
        }
        return subsequenceScore(path.lowercased(), query.lowercased())
    }

    private static func subsequenceScore(_ hay: String, _ needle: String) -> Int? {
        let h = Array(hay), n = Array(needle)
        var hi = 0, score = 0, lastHit = -2
        for ch in n {
            var found = false
            while hi < h.count {
                if h[hi] == ch {
                    score += 1
                    if hi == lastHit + 1 { score += 2 }
                    if hi == 0 { score += 2 } // prefix match reads as intent
                    lastHit = hi
                    hi += 1
                    found = true
                    break
                }
                hi += 1
            }
            if !found { return nil }
        }
        return score
    }

    var body: some View {
        VStack(spacing: 0) {
            TextField("Open file in \(project)…", text: $query)
                .textFieldStyle(.plain)
                .font(.title3)
                .padding(12)
                .onSubmit { openSelected() }
            Divider()
            if loading {
                ProgressView().padding()
            } else {
                List(Array(matches.enumerated()), id: \.offset, selection: $selection) { i, f in
                    HStack(spacing: 6) {
                        Image(systemName: fileIconForExtension((f as NSString).lastPathComponent))
                            .font(.caption)
                            .foregroundStyle(fileColorForExtension((f as NSString).lastPathComponent))
                        Text((f as NSString).lastPathComponent).font(.callout)
                        Text((f as NSString).deletingLastPathComponent)
                            .font(.caption2).foregroundStyle(.secondary)
                            .lineLimit(1).truncationMode(.head)
                        Spacer()
                    }
                    .contentShape(Rectangle())
                    .onTapGesture { selection = i; openSelected() }
                    .listRowBackground(i == selection ? Color.accentColor.opacity(0.15) : Color.clear)
                }
                .listStyle(.plain)
            }
        }
        .frame(width: 560, height: 380)
        .task { await load() }
        .onChange(of: query) { _ in selection = 0 }
        .background(KeyCatcher(onUp: { selection = max(0, selection - 1) },
                               onDown: { selection = min(matches.count - 1, selection + 1) },
                               onEscape: { dismiss() }))
    }

    private func openSelected() {
        let m = matches
        guard selection >= 0, selection < m.count else { return }
        onOpen(m[selection])
        dismiss()
    }

    private func load() async {
        let r = await CommandemExec.captureRaw(binary: "/usr/bin/git",
                                               args: ["ls-files"], cwd: workingDir)
        files = r.output.split(separator: "\n").map(String.init)
        loading = false
    }
}

// KeyCatcher: arrow/escape handling for the list without stealing typing
// from the field (SwiftUI's List selection can't take keys while a TextField
// holds focus, which is exactly the quick-open interaction).
private struct KeyCatcher: NSViewRepresentable {
    let onUp: () -> Void
    let onDown: () -> Void
    let onEscape: () -> Void

    func makeNSView(context: Context) -> NSView {
        let v = NSView()
        NSEvent.addLocalMonitorForEvents(matching: .keyDown) { e in
            switch e.keyCode {
            case 126: onUp(); return nil     // up
            case 125: onDown(); return nil   // down
            case 53: onEscape(); return nil  // esc
            default: return e
            }
        }
        return v
    }

    func updateNSView(_ nsView: NSView, context: Context) {}
}
