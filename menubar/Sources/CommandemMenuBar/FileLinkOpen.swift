import AppKit
import Foundation

/// FileLinkOpen decides where a tapped file link opens: the in-app preview pane
/// or VS Code. The chat's file chips (files the agent touched) historically
/// always shelled `code --goto`; this makes it a preference and lets them open
/// INTERNALLY (PaneContent.file, the same read-only preview the sidebar file
/// browser uses) so you don't have to leave the window to glance at a change.
///
/// The pane is owned by CommandemWindow, so the "open internally" path can't set
/// it directly from a deeply-nested (and persistent) chat view. Instead it posts
/// a request on the shared model, which the window consumes -- a small bus that
/// avoids threading a closure through the Equatable transcript boundary.
enum FileLinkOpen {
    /// "pane" (in-app preview) | "vscode" (external editor). Default pane.
    static let prefKey = "commandem.openFilesIn"

    static func mode() -> String {
        UserDefaults.standard.string(forKey: prefKey) ?? "pane"
    }

    /// open routes an ABSOLUTE file path (what a file tool reports) either to the
    /// in-app pane or to VS Code. Falls back to VS Code when the pane can't show
    /// it (unknown project, or the file is outside the repo, so there's no
    /// repo-relative path the preview pane can resolve).
    @MainActor
    static func open(absPath: String, project: String, model: CommandemModel) {
        if mode() == "vscode" {
            openFileInVSCode(absPath, onError: { model.flash($0) })
            return
        }
        // Resolve against the named project first, then EVERY registered
        // project -- one agent writing a file into another project's repo is
        // normal here (the command center spans them), and the old
        // clicked-project-only resolution sent any cross-project file
        // straight to VS Code (which then just fails without the `code`
        // CLI). "One surface for many projects" applies to file views too.
        if let raw = model.projects.first(where: { $0.name == project })?.workingDir,
           !raw.isEmpty,
           let rel = relativePath(absPath, under: (raw as NSString).expandingTildeInPath) {
            model.openFileRequest = FileOpenRequest(project: project, relativePath: rel)
            return
        }
        for p in model.projects where p.name != project {
            let wd = (p.workingDir as NSString).expandingTildeInPath
            guard !wd.isEmpty, let rel = relativePath(absPath, under: wd) else { continue }
            model.openFileRequest = FileOpenRequest(project: p.name, relativePath: rel)
            return
        }
        // Under no registered project: external is the only option. VS Code
        // if available; else the system default app, so the click always
        // opens SOMETHING instead of dead-ending on a missing `code` CLI.
        openFileInVSCode(absPath, onError: { _ in
            NSWorkspace.shared.open(URL(fileURLWithPath: absPath))
        })
    }

    /// relativePath strips a working-dir prefix, or nil if abs isn't under dir.
    ///
    /// Both paths are standardized first (resolving `.`/`..`) so a crafted path
    /// like "/repo/../../etc/passwd" collapses to "/etc/passwd" and fails the
    /// containment check -> nil -> the caller falls back to VS Code, never
    /// previewing a file outside the repo. The source is the agent's tool
    /// stream, so a compromised/prompt-injected transcript can't use a file
    /// chip to read an arbitrary path through the in-app preview pane.
    static func relativePath(_ abs: String, under dir: String) -> String? {
        let absStd = URL(fileURLWithPath: abs).standardizedFileURL.path
        let dirStd = URL(fileURLWithPath: dir).standardizedFileURL.path
        let d = dirStd.hasSuffix("/") ? dirStd : dirStd + "/"
        guard absStd.hasPrefix(d) else { return nil }
        let rel = String(absStd.dropFirst(d.count))
        // Belt-and-suspenders: standardization already removed "..", so a
        // remaining ".." component would be anomalous -- refuse it.
        if rel.isEmpty || rel.split(separator: "/").contains("..") {
            return nil
        }
        return rel
    }
}

/// A pending "open this file in the detail's second pane" request, set by a file
/// tap and consumed (then cleared) by CommandemWindow.
struct FileOpenRequest: Equatable {
    let project: String
    let relativePath: String
}
