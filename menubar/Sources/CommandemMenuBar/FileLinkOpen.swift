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

    /// Resolve the forms a Markdown renderer can attach to an absolute local
    /// file link. Foundation preserves `[doc](/Users/me/repo/doc.md)` as a URL
    /// with no scheme, while an explicitly-authored file URL arrives with the
    /// `file` scheme. Neither should be handed to the browser: both are file
    /// navigation intents and belong on the same in-app route as tool file
    /// chips. Web/custom schemes and relative paths deliberately stay nil.
    static func localPath(fromMarkdownURL url: URL) -> String? {
        let scheme = url.scheme?.lowercased()
        guard scheme == nil || scheme == "file" else { return nil }
        if scheme == "file", let host = url.host, !host.isEmpty, host != "localhost" {
            return nil
        }
        let decoded = url.path.removingPercentEncoding ?? url.path
        guard decoded.hasPrefix("/"), !decoded.hasPrefix("//") else { return nil }
        return URL(fileURLWithPath: decoded).standardizedFileURL.path
    }

    /// Shared click decision for SwiftUI Text and the settled NSTextView.
    /// Returning false tells each renderer to retain its normal URL behavior.
    @discardableResult
    static func routeMarkdownURL(_ url: URL, open: (String) -> Void) -> Bool {
        guard let path = localPath(fromMarkdownURL: url) else { return false }
        open(path)
        return true
    }

    /// open routes an ABSOLUTE file path (what a file tool reports) either to the
    /// in-app pane or to VS Code. Falls back to VS Code when the pane can't show
    /// it (unknown project, or the file is outside the repo, so there's no
    /// repo-relative path the preview pane can resolve).
    @MainActor
    static func open(absPath: String, project: String, model: CommandemModel) {
        // Claude frequently reports RELATIVE paths in tool calls (Read/Edit/
        // Write with cwd-relative inputs). The resolver assumed absolute, so
        // a relative path failed every containment check and fell through to
        // the external editor -- "links still don't open in the app"
        // (field report 2026-07-27). Anchor it to the clicked project's dir.
        var absPath = absPath
        if !absPath.hasPrefix("/"),
           let wd = model.projects.first(where: { $0.name == project })?.workingDir {
            absPath = ((wd as NSString).expandingTildeInPath as NSString)
                .appendingPathComponent(absPath)
        }
        defer {
            NSLog("commandem-filelink: %@ (project %@) -> %@", absPath, project,
                  model.openFileRequest.map { "pane \($0.project):\($0.relativePath)" } ?? "external")
        }
        // A screenshot / PDF / media file has no useful TEXT rendering: the
        // in-app preview pane would slice it as text and `code --goto` opens a
        // binary buffer. Hand those to the system default app (Preview,
        // QuickTime, ...) under EITHER open-in mode -- clicking a file link
        // should show you the file. Owner report 2026-09-06: clicking a
        // Read tool's ".png" row did nothing useful.
        if isOpaqueToTextViewers(absPath) {
            NSWorkspace.shared.open(URL(fileURLWithPath: absPath))
            return
        }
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

    /// Extensions no TEXT viewer can render meaningfully. Deliberately a small
    /// allowlist of things agents actually attach (screenshots, PDFs, media,
    /// archives, sqlite) -- an unknown extension stays on the text path, which
    /// is the safe default for source files with odd suffixes.
    static let opaqueExtensions: Set<String> = [
        "png", "jpg", "jpeg", "gif", "heic", "heif", "webp", "bmp", "tiff", "tif",
        "icns", "ico", "svg", "pdf",
        "mov", "mp4", "m4v", "avi", "webm", "mp3", "wav", "aiff", "m4a",
        "zip", "gz", "tgz", "bz2", "xz", "tar", "dmg", "pkg",
        "sqlite", "sqlite3", "db", "woff", "woff2", "ttf", "otf",
        // Office/OpenDocument/iWork files are ZIP or compound-document
        // containers, not source text. Sending one to PaneContent.file either
        // renders binary noise or appears to do nothing; macOS should dispatch
        // it to Word, Pages, LibreOffice, or the owner's chosen default app.
        "doc", "docx", "xls", "xlsx", "ppt", "pptx",
        "odt", "ods", "odp", "pages", "numbers", "keynote", "rtf", "rtfd",
    ]

    /// True when the path should bypass both text viewers and open in the
    /// system default app.
    static func isOpaqueToTextViewers(_ path: String) -> Bool {
        opaqueExtensions.contains((path as NSString).pathExtension.lowercased())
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
