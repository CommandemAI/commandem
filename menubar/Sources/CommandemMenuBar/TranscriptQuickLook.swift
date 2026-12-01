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
    /// Test instrument: called whenever the file system is touched.
    nonisolated(unsafe) static var fileSystemProbe: (@Sendable (String) -> Void)?

    /// The text-only half of confinement: `url` lies under a root as written.
    /// Touches no file, so a menu can be built from it on the main thread.
    static func isLexicallyInside(_ url: URL, roots: [String]) -> Bool {
        let written = url.standardizedFileURL.path
        return roots.contains { FileLinkOpen.relativePath(written, under: $0) != nil }
    }

    /// The full check (symlinks, regular file, one name) off the main thread,
    /// then the panel. Nothing is shown for a file that fails it.
    /// What the owner is told when the full check refuses a file.
    static let refusalMessage = "Quick Look can't preview this file: it is not a plain file inside the project."
    /// Test seam: receives the reason instead of a sheet.
    nonisolated(unsafe) static var refusal: ((String) -> Void)?

    /// One plain line, as a sheet on the view's window (or the seam in tests).
    @MainActor
    private static func refuse(owner: AnyObject?) {
        if let refusal { refusal(refusalMessage); return }
        guard let window = (owner as? NSView)?.window else { NSSound.beep(); return }
        let alert = NSAlert()
        alert.messageText = refusalMessage
        alert.addButton(withTitle: "OK")
        alert.beginSheetModal(for: window)
    }

    @MainActor
    static func showConfined(_ url: URL, roots: [String], owner: AnyObject?) {
        guard isLexicallyInside(url, roots: roots) else { return }
        Task.detached(priority: .userInitiated) { [weak owner] in
            guard let confined = confined(url, roots: roots) else {
                await MainActor.run { refuse(owner: owner) }
                return
            }
            await MainActor.run { show(confined, owner: owner) }
        }
    }

    static func confined(_ url: URL, roots: [String]) -> URL? {
        fileSystemProbe?(url.path)
        guard !roots.isEmpty else { return nil }
        let written = url.standardizedFileURL.path
        guard roots.contains(where: { FileLinkOpen.relativePath(written, under: $0) != nil }) else { return nil }
        let real = url.resolvingSymlinksInPath().path
        guard roots.contains(where: {
            FileLinkOpen.relativePath(real, under: URL(fileURLWithPath: $0).resolvingSymlinksInPath().path) != nil
        }) else { return nil }
        guard TranscriptMedia.regularFileStat(real) != nil else { return nil }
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

    /// Test seam: stands in for closing the real panel.
    nonisolated(unsafe) static var closePanel: (() -> Void)?
    /// The one view that opened the panel; only it takes panel control.
    nonisolated(unsafe) private(set) static weak var owner: AnyObject?
    static var hasSource: Bool { source != nil }
    static func owns(_ candidate: AnyObject) -> Bool { source != nil && owner === candidate }

    /// The panel asks the responder chain for control; the opener hands over
    /// its one-item data source and nothing else.
    @MainActor
    static func begin(_ panel: QLPreviewPanel) {
        panel.dataSource = source
        panel.delegate = nil
        panel.reloadData()
    }

    /// The panel let go (closed, or another responder took it): forget the file.
    @MainActor
    static func end(_ panel: QLPreviewPanel?, owner candidate: AnyObject) {
        guard owner === candidate else { return }
        if let panel, panel.dataSource === source { panel.dataSource = nil }
        source = nil; owner = nil
    }

    /// The opening view left its window (the chat or image changed): close the
    /// panel if it is ours and drop the data source.
    @MainActor
    static func release(owner candidate: AnyObject) {
        guard owner === candidate else { return }
        if let closePanel { closePanel() }
        else if present == nil, QLPreviewPanel.sharedPreviewPanelExists(), let panel = QLPreviewPanel.shared(),
                panel.dataSource === source {
            panel.dataSource = nil
            panel.close()
        }
        source = nil; Self.owner = nil
    }

    @MainActor
    static func show(_ url: URL, owner: AnyObject? = nil) {
        let data = DataSource(url: url)
        source = data // the panel keeps its data source weakly
        Self.owner = owner
        if let present { present(url); return }
        guard let panel = QLPreviewPanel.shared() else { return }
        panel.dataSource = data
        panel.reloadData()
        panel.requestFocus(.makeKeyAndOrderFront, because: "show-quick-look")
    }
}
