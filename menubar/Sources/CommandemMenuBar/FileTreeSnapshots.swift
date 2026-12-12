#if DEBUG
import SwiftUI

extension Snapshot {
    /// COMMANDEM_SNAPSHOT_ONLY=filetree-menu: the sidebar file tree's right-click
    /// menu rows (drawn from the real entry list, since a native NSMenu does not
    /// render off-screen) and the inline name field in its three states.
    static func renderFileTreeMenuSamples(into dir: String) {
        let entries = FileContextMenu.entries(for: .sidebar) { _ in }
        let target = FileTreeTarget(root: "/Users/example/project", relativePath: "src/main.swift",
                                    isDirectory: false)
        for (suffix, dark) in [("light", false), ("dark", true)] {
            shot("filetree-menu-\(suffix)", into: dir, size: CGSize(width: 260, height: 230)) {
                VStack(alignment: .leading, spacing: 6) {
                    ForEach(entries.indices, id: \.self) { i in
                        switch entries[i] {
                        case .separator: Divider()
                        case .action(let a): Text(a.title).font(.callout)
                        case .submenu(let title, _): Text(title).font(.callout)
                        }
                    }
                }
                .padding(12)
                .frame(width: 240, alignment: .leading)
                .preferredColorScheme(dark ? .dark : .light)
            }
            shot("filetree-namebar-new-\(suffix)", into: dir, size: CGSize(width: 300, height: 80)) {
                FileTreeNameBar(pending: .init(kind: .newFile, target: target), error: nil,
                                onCommit: { _ in }, onCancel: {})
                    .frame(width: 280).preferredColorScheme(dark ? .dark : .light)
            }
            shot("filetree-namebar-rename-error-\(suffix)", into: dir, size: CGSize(width: 300, height: 90)) {
                FileTreeNameBar(pending: .init(kind: .rename, target: target),
                                error: "\"util.swift\" already exists here.", initialName: "util.swift",
                                onCommit: { _ in }, onCancel: {})
                    .frame(width: 280).preferredColorScheme(dark ? .dark : .light)
            }
        }
    }
}
#endif
