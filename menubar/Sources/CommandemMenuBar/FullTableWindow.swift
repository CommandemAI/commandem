import SwiftUI

// FullTableWindow presents ONE markdown table at full width in its own
// window (phase 385): the transcript is a width-bound document, so a wide
// feature matrix clips at the pane edge -- this is the browse path. A
// standalone NSWindow (not a sheet threaded through the pane bodies, which
// sit at a type-check ceiling) hosting the existing content-width
// TableBlockView inside its OWN two-axis scroll view -- the
// contentFoldThreshold idiom ported to width, per the render doctrine's
// "a read cap is not a render cap; width is now in that class too".
enum FullTableWindow {
    // One reusable window; showing a new table replaces the content. Weak so
    // a closed window releases its hierarchy.
    private static weak var current: NSWindow?

    static func show(table: MarkdownText.ParsedTable) {
        let view = FullTableView(table: table)
        if let w = current {
            w.contentView = NSHostingView(rootView: view)
            // Already open: leave it where the user has it. A hidden one is placed again.
            if !w.isVisible { MainActor.assumeIsolated { WindowPlacement.place(w, name: "table") } }
            w.makeKeyAndOrderFront(nil)
            return
        }
        let w = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: 760, height: 480),
            styleMask: [.titled, .closable, .resizable],
            backing: .buffered, defer: false)
        w.title = "Table"
        w.isReleasedWhenClosed = false
        w.contentView = NSHostingView(rootView: view)
        // Opens on the opening window's screen, relative to it (owner report 2026-11-13).
        MainActor.assumeIsolated { WindowPlacement.place(w, name: "table") }
        current = w
        w.makeKeyAndOrderFront(nil)
    }
}

// FullTableView: the full table + a copy-as-markdown control. SHORT AND
// SHALLOW by construction (one table, no live state) -- the composed-rows
// exception applies; TableBlockView already sizes to its CONTENT's width and
// never reflows, which is exactly what a horizontal scroller wants.
struct FullTableView: View {
    let table: MarkdownText.ParsedTable
    @State private var copied = false

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text("\(table.headers.count) columns · \(table.rows.count) rows")
                    .font(.caption).foregroundStyle(.secondary)
                Spacer()
                Button {
                    let md = TranscriptDoc.tableMarkdown(table)
                    NSPasteboard.general.clearContents()
                    NSPasteboard.general.setString(md, forType: .string)
                    copied = true
                    DispatchQueue.main.asyncAfter(deadline: .now() + 1.4) { copied = false }
                } label: {
                    Label(copied ? "Copied" : "Copy markdown",
                          systemImage: copied ? "checkmark" : "doc.on.doc")
                }
                .controlSize(.small)
            }
            .padding(10)
            Divider()
            ScrollView([.horizontal, .vertical]) {
                MarkdownText.TableBlockView(table: table,
                                            inlineMarkdown: MarkdownText.inlineMarkdown)
                    .padding(14)
            }
        }
        .frame(minWidth: 420, minHeight: 260)
    }
}
