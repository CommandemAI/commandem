import AppKit
import SwiftUI

// CommandPaletteView is the ⌘K quick-switcher - the defining
// "command center" interaction. Type to fuzzy-filter projects and
// verbs; Enter runs the top match, click runs any. macOS-13-friendly
// (no .onKeyPress): Enter = top result, click = that result, Esc =
// close. Pure dispatch + selection; no logic in Swift.
struct CommandPaletteView: View {
    @ObservedObject var model: PolarisModel
    @Binding var selection: String?
    @Environment(\.dismiss) private var dismiss
    @State private var query = ""
    @State private var highlight = 0
    @FocusState private var focused: Bool

    private struct Item: Identifiable {
        // STABLE id (the title is unique per project+verb). A fresh UUID here
        // would change on every `items` recompute -- i.e. every body eval -- so
        // the ForEach rebuilt all rows each keystroke and scrollTo chased an id
        // that no longer existed, which crashed while scrolling.
        var id: String { title }
        let title: String
        let run: () -> Void
    }

    private var items: [Item] {
        var out: [Item] = []
        for p in model.projects.sorted(by: { $0.name < $1.name }) {
            let n = p.name
            out.append(Item(title: "Go to \(n)") { selection = n })
            out.append(Item(title: "\(n) - Open in claude") {
                PolarisDispatch.open(polarisPath: model.polarisPath, project: n)
                model.flash("Opening \(n) in claude")
            })
            out.append(Item(title: "\(n) - Open in VS Code") {
                PolarisDispatch.openCode(polarisPath: model.polarisPath, project: n)
            })
            out.append(Item(title: "\(n) - Run") {
                PolarisDispatch.runJob(polarisPath: model.polarisPath, project: n)
                model.flash("Started \(n)")
            })
            out.append(Item(title: "\(n) - Stop") {
                PolarisDispatch.stopJob(polarisPath: model.polarisPath, project: n)
                model.flash("Stopping \(n)")
            })
            out.append(Item(title: "\(n) - Dismiss") {
                PolarisDispatch.ack(polarisPath: model.polarisPath, project: n)
                model.flash("Dismissed \(n)")
            })
            out.append(Item(title: "\(n) - Snooze 24h") {
                PolarisDispatch.snooze(polarisPath: model.polarisPath,
                                       project: n, duration: "24h")
                model.flash("Snoozed \(n) 24h")
            })
        }
        return out
    }

    private var filtered: [Item] {
        let q = query.trimmingCharacters(in: .whitespaces).lowercased()
        guard !q.isEmpty else { return Array(items.prefix(50)) }
        return items.filter { paletteMatch(title: $0.title, query: q) }
    }

    var body: some View {
        let list = filtered
        VStack(spacing: 0) {
            TextField("Jump to a project or run a verb…", text: $query)
                .textFieldStyle(.plain)
                .font(.title3)
                .padding(14)
                .focused($focused)
                .onSubmit {
                    let idx = min(highlight, list.count - 1)
                    if list.indices.contains(idx) { list[idx].run(); dismiss() }
                }
                .onChange(of: query) { _ in highlight = 0 }
            Divider()
            ScrollViewReader { proxy in
                ScrollView {
                    LazyVStack(spacing: 0) {
                        ForEach(Array(list.enumerated()), id: \.element.id) { i, it in
                            Button {
                                it.run(); dismiss()
                            } label: {
                                HStack {
                                    Text(it.title)
                                    Spacer()
                                }
                                .contentShape(Rectangle())
                                .padding(.horizontal, 14)
                                .padding(.vertical, 7)
                                .background(i == highlight
                                    ? Color.accentColor.opacity(0.15)
                                    : Color.clear)
                                .cornerRadius(4)
                            }
                            .buttonStyle(.plain)
                            .id(it.id)
                        }
                        if list.isEmpty {
                            Text("No matches")
                                .foregroundStyle(.secondary)
                                .padding(20)
                        }
                    }
                }
                .frame(maxHeight: 360)
                .onChange(of: highlight) { idx in
                    if idx >= 0, idx < list.count {
                        withAnimation { proxy.scrollTo(list[idx].id) }
                    }
                }
            }
            Divider()
            HStack {
                Text("↑↓ navigate · ↩ run · esc close")
                    .font(.caption2).foregroundStyle(.secondary)
                Spacer()
                Button("Close") { dismiss() }
                    .keyboardShortcut(.cancelAction)
            }
            .padding(8)
        }
        .frame(width: 520)
        .onAppear { focused = true }
        .background(PaletteKeyHandler(
            onUp: { highlight = max(0, highlight - 1) },
            onDown: { highlight = list.isEmpty ? 0 : min(list.count - 1, highlight + 1) }
        ))
    }
}

// PaletteKeyHandler was `private` when it lived in the same file as
// CommandPaletteView; it is only used by CommandPaletteView so keeping
// it private here (within this file) is correct.
private struct PaletteKeyHandler: NSViewRepresentable {
    let onUp: () -> Void
    let onDown: () -> Void

    func makeNSView(context: Context) -> KeyView {
        let v = KeyView()
        v.onUp = onUp
        v.onDown = onDown
        return v
    }
    func updateNSView(_ v: KeyView, context: Context) {
        v.onUp = onUp
        v.onDown = onDown
    }

    final class KeyView: NSView {
        var onUp: (() -> Void)?
        var onDown: (() -> Void)?
        override var acceptsFirstResponder: Bool { true }
        override func keyDown(with event: NSEvent) {
            switch event.keyCode {
            case 126: onUp?()
            case 125: onDown?()
            default: super.keyDown(with: event)
            }
        }
    }
}
