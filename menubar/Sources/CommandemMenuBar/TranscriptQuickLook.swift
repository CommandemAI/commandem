import AppKit
import Quartz

/// Quick Look for an inline picture or video poster. Only a file that is a
/// regular file inside the allowed roots (the pane's project roots, the same
/// ones the Open With menu uses) after symlink resolution is ever handed to
/// the panel; anything else offers no item. The panel is a system window and
/// is never opened from a render path: only from a menu choice or a key press.
enum TranscriptQuickLook {
    /// `url` resolved through symlinks, when it is an existing regular file
    /// that lies inside one of `roots` both as written and after resolution.
    static func confined(_ url: URL, roots: [String]) -> URL? {
        guard !roots.isEmpty else { return nil }
        let written = url.standardizedFileURL.path
        guard roots.contains(where: { FileLinkOpen.relativePath(written, under: $0) != nil }) else { return nil }
        let real = url.resolvingSymlinksInPath().path
        guard roots.contains(where: {
            FileLinkOpen.relativePath(real, under: URL(fileURLWithPath: $0).resolvingSymlinksInPath().path) != nil
        }) else { return nil }
        var isDirectory: ObjCBool = false
        guard FileManager.default.fileExists(atPath: real, isDirectory: &isDirectory), !isDirectory.boolValue else { return nil }
        return URL(fileURLWithPath: real)
    }

    /// The panel's data source: exactly one confined file.
    final class DataSource: NSObject, QLPreviewPanelDataSource {
        let url: URL
        init(url: URL) { self.url = url }
        func numberOfPreviewItems(in panel: QLPreviewPanel!) -> Int { 1 }
        func previewPanel(_ panel: QLPreviewPanel!, previewItemAt index: Int) -> (any QLPreviewItem)! {
            index == 0 ? url as NSURL : nil
        }
    }

    /// Test seam: replaces the real panel.
    nonisolated(unsafe) static var present: ((URL) -> Void)?
    private static var source: DataSource?

    @MainActor
    static func show(_ url: URL) {
        if let present { present(url); return }
        let data = DataSource(url: url)
        source = data // the panel keeps its data source weakly
        guard let panel = QLPreviewPanel.shared() else { return }
        panel.dataSource = data
        panel.reloadData()
        panel.makeKeyAndOrderFront(nil)
    }
}
