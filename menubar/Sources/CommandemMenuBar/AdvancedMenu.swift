import SwiftUI

/// The Advanced group: power surfaces that stay one click away but out of the
/// everyday overflow and Tools menus. One list feeds the titlebar overflow
/// submenu and Tools > Advanced, so the two cannot drift. Commands are the
/// frozen pane commands (saved shortcuts and deep links use them).
enum AdvancedMenu {
    struct Item: Identifiable, Equatable {
        let pane: WorkPane
        let title: String
        var id: String { pane.rawValue }
        var command: String { pane.command }
    }

    static let items: [Item] = [
        Item(pane: .automations, title: ProductWorkspace.automations.title),
        Item(pane: .experiments, title: ProductWorkspace.experiments.title),
        Item(pane: .runner, title: "Runner settings"),
        Item(pane: .discover, title: "Discover recipes"),
        Item(pane: .gitRollup, title: ProductPaneName.gitAcrossProjects),
        Item(pane: .brief, title: ProductPaneName.standingDirectives),
        Item(pane: .matrix, title: ProductWorkspace.matrix.title),
    ]
}

/// The submenu in the titlebar overflow menu. Its own view because
/// CommandemWindow.body is at its type-check ceiling.
struct AdvancedOverflowSubmenu: View {
    let open: (WorkPane) -> Void

    var body: some View {
        Menu {
            ForEach(AdvancedMenu.items) { item in
                // Text rows: a symbol label in eager menu content is a render cost.
                Button(item.title) { open(item.pane) }
            }
        } label: {
            Text("Advanced")
        }
    }
}

/// Tools > Advanced in the app menu bar.
struct AdvancedToolsSubmenu: View {
    let run: (String) -> Void

    var body: some View {
        Menu("Advanced") {
            ForEach(AdvancedMenu.items) { item in
                Button(item.title + "…") { run(item.command) }
            }
        }
    }
}

/// Snapshot stand-in for the bottom of the titlebar overflow menu: the same
/// Advanced list the live submenu iterates, above Guide and Keyboard shortcuts.
struct OverflowMenuTailPreview: View {
    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack {
                Text("Advanced")
                Spacer()
                Image(systemName: "chevron.right").font(.caption)
            }
            .padding(.vertical, 3)
            ForEach(AdvancedMenu.items) { item in
                Text(item.title)
                    .padding(.leading, 18).padding(.vertical, 2)
            }
            Divider().padding(.vertical, 3)
            Text("Guide (help)…").padding(.vertical, 3)
            Text("Keyboard shortcuts…").padding(.vertical, 3)
        }
        .font(.system(size: 13))
        .padding(10)
        .frame(width: 280, alignment: .leading)
    }
}
