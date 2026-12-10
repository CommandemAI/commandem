import AppKit
import Foundation

/// FileLinkOpen owns the typed handoff contract for local chat file links. A
/// preference chooses a Commandem preview, Pathem preview/reveal, the system
/// default, VS Code, or one selected application.
///
/// The pane is owned by CommandemWindow, so the "open internally" path can't set
/// it directly from a deeply-nested (and persistent) chat view. Instead it posts
/// a request on the shared model, which the window consumes -- a small bus that
/// avoids threading a closure through the Equatable transcript boundary.
enum FileLinkOpen {
    static let prefKey = "commandem.openFilesIn"
    static let applicationPathKey = "commandem.openFilesApplication"

    enum Destination: String, CaseIterable {
        case pane
        case chatTab = "chat-tab"
        case pathemPreview = "pathem-preview"
        case pathemReveal = "pathem-reveal"
        case system
        case vscode
        case application

        var title: String {
            switch self {
            case .pane: "Commandem preview"
            case .chatTab: "Commandem tab"
            case .pathemPreview: "Pathem preview"
            case .pathemReveal: "Reveal in Pathem"
            case .system: "Default application"
            case .vscode: "VS Code"
            case .application: "Chosen application"
            }
        }
    }

    static func mode() -> String {
        destination().rawValue
    }

    static func destination(rawValue: String? = nil) -> Destination {
        Destination(rawValue: rawValue ?? TestPrefsOverride.defaults.string(forKey: prefKey) ?? "chat-tab")
            ?? .chatTab
    }

    static func selectedApplicationName(path: String? = nil) -> String? {
        let path = path ?? TestPrefsOverride.defaults.string(forKey: applicationPathKey)
        guard let path, !path.isEmpty else { return nil }
        return URL(fileURLWithPath: path).deletingPathExtension().lastPathComponent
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
        // URL.path is already decoded; start from the encoded path so literal
        // percent-escape text in a filename is decoded exactly once.
        let decoded = url.path(percentEncoded: true).removingPercentEncoding ?? url.path
        guard decoded.hasPrefix("/"), !decoded.hasPrefix("//") else { return nil }
        return URL(fileURLWithPath: decoded).standardizedFileURL.path
    }

    /// Opens a file as a tab in `paneKey`'s chat strip and brings that pane to
    /// its Chat tab. The file may belong to another project (agents write
    /// across repos); the tab still lands in the pane that was clicked.
    @MainActor
    static func openAsChatTab(project: String, relativePath: String, paneKey: String,
                              model: CommandemModel) {
        let pane = ChatRegistry.basePaneKey(paneKey)
        // The file tab takes the selection, unmounting the chat composer:
        // save its draft first (the e7006372 tab-switch guard).
        ComposerFlushRegistry.flushSelectedChatTab(inPane: pane)
        ChatTabStore.openFile(project: project, path: relativePath, in: pane)
        let paneProject = pane.components(separatedBy: "\u{1}").first ?? pane
        ChatRegistry.shared.viewState(project: paneProject, key: pane).tab = .chat
    }

    /// Shared click decision for SwiftUI Text and the settled NSTextView.
    /// Returning false tells each renderer to retain its normal URL behavior.
    @discardableResult
    static func routeMarkdownURL(_ url: URL, open: (String) -> Void) -> Bool {
        guard let path = localPath(fromMarkdownURL: url) else { return false }
        open(path)
        return true
    }

    /// Route an absolute (or project-relative) file path through the selected
    /// typed destination. Every external failure uses the visible flash channel.
    @MainActor
    static func open(absPath: String, project: String, model: CommandemModel,
                     paneKey: String? = nil, choice: LinkOpen.Choice? = nil,
                     modifiers: NSEvent.ModifierFlags = LinkOpen.currentClickModifiers()) {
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
        absPath = URL(fileURLWithPath: absPath).standardizedFileURL.path
        // Resolution order (LinkOpen.resolveFileChoice): an explicit "Open With"
        // choice, Command (reveal), Option (system default), the per-extension
        // default, then the global "Open file links in" preference -- so a user
        // who never touches the menu or a modifier gets exactly the old path.
        let resolved = LinkOpen.resolveFileChoice(path: absPath, explicit: choice, modifiers: modifiers)
        let destination: Destination
        switch resolved {
        case .destination(let d): destination = d
        case .application: destination = .application
        case .reveal: destination = .system
        }
        defer {
            let kind = (absPath as NSString).pathExtension.lowercased()
            NSLog("commandem-filelink: kind=%@ destination=%@", kind, destination.rawValue)
        }
        guard FileManager.default.fileExists(atPath: absPath) else {
            model.flash("Couldn’t open \((absPath as NSString).lastPathComponent). The file no longer exists.")
            return
        }

        if case .reveal = resolved {
            LinkOpen.system.reveal(URL(fileURLWithPath: absPath))
            return
        }
        // A folder link (markdown, bare path, file:// URL, tool chip) is not a
        // text file: open it where the setting sends folders (FileReveal).
        // An explicit "Open With" app still wins below.
        var isDir: ObjCBool = false
        FileManager.default.fileExists(atPath: absPath, isDirectory: &isDir)
        if isDir.boolValue, case .destination = resolved {
            guard LinkOpen.allowsExternalOpen(path: absPath) else { return }
            FileReveal.openFolder(URL(fileURLWithPath: absPath, isDirectory: true))
            return
        }
        if case .application(let appURL) = resolved {
            openInApplication(absPath, appURL: appURL, model: model)
            return
        }
        switch destination {
        case .pathemPreview:
            openInPathem(.preview, absPath: absPath, model: model)
            return
        case .pathemReveal:
            openInPathem(.reveal, absPath: absPath, model: model)
            return
        case .system:
            openInSystem(absPath, model: model)
            return
        case .application:
            openInSelectedApplication(absPath, model: model)
            return
        case .vscode:
            LinkOpen.system.openInEditor(absPath) { model.flash($0) }
            return
        case .pane, .chatTab:
            break
        }

        if isOpaqueToTextViewers(absPath) {
            model.flash("This file type uses the default application instead of the text preview.")
            openInSystem(absPath, model: model)
            return
        }
        // Resolve against the named project first, then EVERY registered
        // project -- one agent writing a file into another project's repo is
        // normal here (the command center spans them), and the old
        // clicked-project-only resolution sent any cross-project file
        // straight to VS Code (which then just fails without the `code`
        // CLI). "One surface for many projects" applies to file views too.
        // "Commandem tab" opens the file beside the chats of the pane the
        // link was clicked in (Mission 662); "Commandem preview" keeps its
        // second-pane glance with the preview-return contract.
        let deliver: (String, String) -> Void = { fileProject, rel in
            if destination == .chatTab {
                openAsChatTab(project: fileProject, relativePath: rel,
                              paneKey: paneKey ?? project, model: model)
            } else {
                model.openFileRequest = FileOpenRequest(project: fileProject, relativePath: rel)
            }
        }
        if let raw = model.projects.first(where: { $0.name == project })?.workingDir,
           !raw.isEmpty,
           let rel = relativePath(absPath, under: (raw as NSString).expandingTildeInPath) {
            deliver(project, rel)
            return
        }
        for p in model.projects where p.name != project {
            let wd = (p.workingDir as NSString).expandingTildeInPath
            guard !wd.isEmpty, let rel = relativePath(absPath, under: wd) else { continue }
            deliver(p.name, rel)
            return
        }
        model.flash("Outside a registered project. Opening the default application.")
        openInSystem(absPath, model: model)
    }

    @MainActor
    private static func openInPathem(_ verb: PathemAvailability.HandoffVerb,
                                     absPath: String, model: CommandemModel) {
        guard LinkOpen.allowsExternalOpen(path: absPath) else { return }
        guard let applicationURL = PathemAvailability.applicationURL else {
            model.flash("Pathem isn’t installed, so Commandem couldn’t complete the file handoff.")
            return
        }
        guard let request = PathemAvailability.handoffRequest(
            verb, path: absPath, applicationURL: applicationURL) else {
            model.flash("Commandem couldn’t create the Pathem \(verb.rawValue) request.")
            return
        }
        LinkOpen.system.openWith([request.url], request.applicationURL) { reason in
            model.flash("Pathem couldn’t open the file: \(reason)")
        }
    }

    @MainActor
    private static func openInSystem(_ absPath: String, model: CommandemModel) {
        guard LinkOpen.allowsExternalOpen(path: absPath) else { return }
        guard LinkOpen.system.openFile(URL(fileURLWithPath: absPath)) else {
            model.flash("No application could open \((absPath as NSString).lastPathComponent).")
            return
        }
    }

    @MainActor
    private static func openInSelectedApplication(_ absPath: String, model: CommandemModel) {
        let defaults = TestPrefsOverride.defaults
        guard let appPath = defaults.string(forKey: applicationPathKey), !appPath.isEmpty else {
            model.flash("Choose an application in Settings › Layout before using this destination.")
            return
        }
        let appURL = URL(fileURLWithPath: appPath).standardizedFileURL
        var isDirectory: ObjCBool = false
        guard FileManager.default.fileExists(atPath: appURL.path, isDirectory: &isDirectory),
              isDirectory.boolValue, appURL.pathExtension.lowercased() == "app" else {
            model.flash("The chosen application is no longer available. Choose it again in Settings.")
            return
        }
        openInApplication(absPath, appURL: appURL, model: model, namedAs: selectedApplicationName(path: appPath))
    }

    /// Hand a file to one specific application (the Settings-chosen one, or one
    /// picked from the Open With menu). Launchable files ask first.
    @MainActor
    private static func openInApplication(_ absPath: String, appURL: URL, model: CommandemModel,
                                          namedAs: String? = nil) {
        guard LinkOpen.allowsExternalOpen(path: absPath) else { return }
        LinkOpen.system.openWith([URL(fileURLWithPath: absPath)], appURL) { reason in
            let name = namedAs ?? appURL.deletingPathExtension().lastPathComponent
            model.flash("\(name) couldn’t open the file: \(reason)")
        }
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
        "odt", "ods", "odp", "pages", "numbers", "keynote", "rtf", "rtfd", "ipynb",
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
