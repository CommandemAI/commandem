import AppKit
import SwiftUI

/// LinkOpen is the ONE entry point for opening a link and for the per-link
/// "Open With" menu (owner request 2026-11-13: "what if I don't want to use the
/// default or internal app"). Before this there was one global preference
/// (FileLinkOpen.prefKey) for local file links and no choice at all for web
/// links.
///
/// Rules this file keeps:
/// - Nothing here runs at render time. The menu is built when it OPENS: an
///   NSTextView `menu(for:)`, the menu key, or a SwiftUI context menu whose
///   content is its own View (`LinkOpenFileMenu`, `LinkOpenWebMenu`). A
///   `.contextMenu { }` closure itself runs on every body pass of the row that
///   owns it, so it may only construct one of those views, never read the
///   application lists. The NSWorkspace lists are cached per extension for the
///   session, and the default browser for a short time, so a second open costs
///   nothing.
/// - Preferences are written only on an explicit "Always open ... with" click.
///   Anyone who never uses the menu sees exactly the old behaviour: with no
///   per-kind default and no modifier, resolution falls through to the global
///   "Open file links in" preference and to AppKit's own web-link handling.
/// - The safety checks the opener already had are kept: a path outside every
///   registered project never reaches the in-app preview, a missing file
///   offers only Reveal/Copy, and a launchable file (an app bundle, script,
///   .command) is limited to Reveal/Copy in the menu and asks before any
///   external handoff.
enum LinkOpen {
    /// JSON object `{"md": "vscode", "csv": "app:/Applications/Numbers.app"}`,
    /// extension (lowercased, no dot) to a Choice token. One string key so it is
    /// an ordinary @AppStorage value and one resettable preference.
    static let extensionDefaultsKey = "commandem.openFilesWithByExtension"
    /// Absolute path of the application web links open in. Empty = the system
    /// default browser.
    static let webApplicationKey = "commandem.openWebLinksWith"

    // MARK: Classification

    enum Target: Equatable {
        /// A local file (absolute path, already standardized).
        case file(path: String)
        /// http/https with a host.
        case web(URL)
        /// mailto:, commandem://, any other custom scheme. Open + Copy Link only.
        /// Opening asks first unless the scheme is Commandem's own or the owner
        /// chose Always for it (`gate`).
        case other(URL)
        /// `javascript:`, `data:`, a `file:` URL on a remote host, or an http
        /// URL with no host: refused by a click and by the menu alike, with the
        /// reason shown (`gate`, `refusalReason`). Copy Link only.
        case blocked(URL)
    }

    /// Schemes that carry code or content in the link itself. Never opened.
    static let refusedSchemes: Set<String> = ["javascript", "data", "vbscript"]
    /// Commandem's own URL scheme: opened without asking.
    static let ownSchemes: Set<String> = ["commandem"]

    /// nil = an internal action link (`commandem-chat://`, `commandem-msg://`
    /// ...) or a relative reference: no Open With menu, existing handling.
    static func classify(_ url: URL) -> Target? {
        let scheme = url.scheme?.lowercased()
        if let scheme, scheme.hasPrefix("commandem-") { return nil }
        if let path = FileLinkOpen.localPath(fromMarkdownURL: url) { return .file(path: path) }
        guard let scheme else { return nil }
        if scheme == "file" || refusedSchemes.contains(scheme) { return .blocked(url) }
        if scheme == "http" || scheme == "https" {
            return (url.host?.isEmpty == false) ? .web(url) : .blocked(url)
        }
        return .other(url)
    }

    // MARK: Choices

    /// What a link opens in. `.destination` reuses the existing typed
    /// destinations (Commandem preview/tab, VS Code, default application ...).
    enum Choice: Equatable {
        case destination(FileLinkOpen.Destination)
        case application(URL)
        case reveal

        var token: String {
            switch self {
            case .destination(let d): return d.rawValue
            case .application(let url): return "app:" + url.standardizedFileURL.path
            case .reveal: return "reveal"
            }
        }

        init?(token: String) {
            if token == "reveal" { self = .reveal; return }
            if token.hasPrefix("app:") {
                let path = String(token.dropFirst(4))
                guard path.hasPrefix("/") else { return nil }
                self = .application(URL(fileURLWithPath: path))
                return
            }
            guard let d = FileLinkOpen.Destination(rawValue: token) else { return nil }
            self = .destination(d)
        }
    }

    // MARK: Modifier clicks

    enum ClickAction: Equatable {
        /// Plain click: the per-kind default, else the global preference.
        case standard
        /// Option-click: the system default application / browser, bypassing
        /// the internal preview and any per-kind default.
        case systemDefault
        /// Command-click: Reveal in Finder for files, open in the background
        /// for web links.
        case alternate
    }

    /// Command wins when both are held: it is the less destructive reading
    /// (reveal / do not steal focus).
    static func clickAction(for flags: NSEvent.ModifierFlags) -> ClickAction {
        let f = flags.intersection(.deviceIndependentFlagsMask)
        if f.contains(.command) { return .alternate }
        if f.contains(.option) { return .systemDefault }
        return .standard
    }

    /// The modifiers of the mouse click being delivered right now, or none when
    /// the open was not caused by a click (keyboard, menu, programmatic).
    static func currentClickModifiers(event: NSEvent? = NSApp?.currentEvent) -> NSEvent.ModifierFlags {
        guard let event else { return [] }
        switch event.type {
        case .leftMouseDown, .leftMouseUp: return event.modifierFlags
        default: return []
        }
    }

    /// Tooltip text appended to link help, so the modifier behaviour is stated
    /// where the pointer already is.
    static func helpText(for target: Target) -> String? {
        switch target {
        case .file:
            return "Click to open. Option-click: default application. Command-click: reveal in Finder. Right-click: Open With."
        case .web:
            return "Click to open. Option-click: default browser. Command-click: open in the background. Right-click: Open With."
        case .other:
            return "Click to open (asks first). Right-click: Open or Copy Link."
        case .blocked(let url):
            return refusalReason(url) + " Right-click: Copy Link."
        }
    }

    // MARK: Per-kind defaults (preferences; written only on an explicit click)

    static func fileDefaults(_ defaults: UserDefaults = TestPrefsOverride.defaults) -> [String: String] {
        guard let raw = defaults.string(forKey: extensionDefaultsKey),
              let data = raw.data(using: .utf8),
              let dict = try? JSONSerialization.jsonObject(with: data) as? [String: String] else { return [:] }
        return dict
    }

    static func extensionKey(forPath path: String) -> String {
        (path as NSString).pathExtension.lowercased()
    }

    /// The per-extension default for `path`, or nil. A default naming an
    /// application that is no longer installed is ignored (falls back to the
    /// global preference) rather than failing every click.
    static func fileDefault(forPath path: String,
                            defaults: UserDefaults = TestPrefsOverride.defaults,
                            applicationExists: (URL) -> Bool = { FileManager.default.fileExists(atPath: $0.path) }) -> Choice? {
        let ext = extensionKey(forPath: path)
        guard !ext.isEmpty, let token = fileDefaults(defaults)[ext], let choice = Choice(token: token) else { return nil }
        if case .application(let url) = choice, !applicationExists(url) { return nil }
        return choice
    }

    static func setFileDefault(_ choice: Choice?, forExtension ext: String,
                               defaults: UserDefaults = TestPrefsOverride.defaults) {
        let key = ext.lowercased()
        guard !key.isEmpty else { return }
        var dict = fileDefaults(defaults)
        if let choice { dict[key] = choice.token } else { dict.removeValue(forKey: key) }
        if dict.isEmpty {
            defaults.removeObject(forKey: extensionDefaultsKey)
        } else if let data = try? JSONSerialization.data(withJSONObject: dict, options: [.sortedKeys]),
                  let text = String(data: data, encoding: .utf8) {
            defaults.set(text, forKey: extensionDefaultsKey)
        }
    }

    static func webDefault(_ defaults: UserDefaults = TestPrefsOverride.defaults,
                           applicationExists: (URL) -> Bool = { FileManager.default.fileExists(atPath: $0.path) }) -> URL? {
        guard let path = defaults.string(forKey: webApplicationKey), !path.isEmpty else { return nil }
        let url = URL(fileURLWithPath: path)
        return applicationExists(url) ? url : nil
    }

    static func setWebDefault(_ app: URL?, defaults: UserDefaults = TestPrefsOverride.defaults) {
        if let app { defaults.set(app.standardizedFileURL.path, forKey: webApplicationKey) }
        else { defaults.removeObject(forKey: webApplicationKey) }
    }

    // MARK: Resolution (pure)

    /// What a click on a file link opens in. Order: an explicit menu choice, then
    /// Command (reveal), then Option (system default), then the per-extension
    /// default, then the global "Open file links in" preference.
    static func resolveFileChoice(path: String, explicit: Choice?, modifiers: NSEvent.ModifierFlags,
                                  defaults: UserDefaults = TestPrefsOverride.defaults,
                                  applicationExists: (URL) -> Bool = { FileManager.default.fileExists(atPath: $0.path) }) -> Choice {
        if let explicit { return explicit }
        switch clickAction(for: modifiers) {
        case .alternate: return .reveal
        case .systemDefault: return .destination(.system)
        case .standard:
            if let kind = fileDefault(forPath: path, defaults: defaults, applicationExists: applicationExists) {
                return kind
            }
            return .destination(FileLinkOpen.destination(rawValue: defaults.string(forKey: FileLinkOpen.prefKey) ?? "chat-tab"))
        }
    }

    enum WebPlan: Equatable {
        case system(URL, activates: Bool)
        case application(URL, appURL: URL, activates: Bool)
    }

    static func webPlan(url: URL, explicit: Choice?, modifiers: NSEvent.ModifierFlags,
                        defaults: UserDefaults = TestPrefsOverride.defaults,
                        applicationExists: (URL) -> Bool = { FileManager.default.fileExists(atPath: $0.path) }) -> WebPlan {
        let action = clickAction(for: modifiers)
        let activates = action != .alternate
        if let explicit, case .application(let app) = explicit {
            return .application(url, appURL: app, activates: activates)
        }
        if action == .systemDefault { return .system(url, activates: true) }
        if let app = webDefault(defaults, applicationExists: applicationExists) {
            return .application(url, appURL: app, activates: activates)
        }
        return .system(url, activates: activates)
    }

    // MARK: One decision for a click and a menu

    /// Comma-separated, lowercased schemes the owner chose "Always open" for
    /// in the prompt. Written only on that explicit click.
    static let alwaysSchemesKey = "commandem.openSchemesWithoutAsking"

    static func alwaysSchemes(_ defaults: UserDefaults = TestPrefsOverride.defaults) -> [String] {
        (defaults.string(forKey: alwaysSchemesKey) ?? "").split(separator: ",")
            .map { $0.trimmingCharacters(in: .whitespaces).lowercased() }.filter { !$0.isEmpty }
    }

    static func setAlwaysScheme(_ scheme: String, allowed: Bool,
                                defaults: UserDefaults = TestPrefsOverride.defaults) {
        let key = scheme.lowercased()
        var schemes = alwaysSchemes(defaults).filter { $0 != key }
        if allowed, !key.isEmpty { schemes.append(key) }
        if schemes.isEmpty { defaults.removeObject(forKey: alwaysSchemesKey) }
        else { defaults.set(schemes.sorted().joined(separator: ","), forKey: alwaysSchemesKey) }
    }

    /// A question put to the owner before a link leaves Commandem.
    struct Prompt: Equatable {
        var title: String
        var detail: String
        /// Non-nil offers "Always": the scheme stored when that is chosen.
        var alwaysScheme: String? = nil
    }

    enum Answer: Equatable { case cancel, open, always }

    enum Gate: Equatable {
        case allow
        case ask(Prompt)
        case refuse(String)
    }

    /// Why a blocked link is not opened. One line, shown in the link's help
    /// text and in the flash when it is clicked.
    static func refusalReason(_ url: URL) -> String {
        let scheme = url.scheme?.lowercased() ?? ""
        if refusedSchemes.contains(scheme) { return "Commandem does not open \(scheme): links." }
        if scheme == "file" {
            return "Commandem does not open file links on another computer (\(url.host ?? "remote host"))."
        }
        if scheme == "http" || scheme == "https" { return "This web link has no host, so there is nothing to open." }
        return "Commandem does not open this link."
    }

    /// Why a link nothing claimed does nothing: an internal action nobody
    /// handled, or a relative reference with nothing to resolve it against.
    /// One line, bounded, no em-dash. Shown through the same channel as a refusal.
    static func discardReason(_ url: URL) -> String {
        if let scheme = url.scheme?.lowercased(), !scheme.isEmpty {
            let name = scheme.count > 120 ? String(scheme.prefix(119)) + "…" : scheme
            return "Commandem has no action for this link (\(name))."
        }
        return "This link is a relative reference (\(shown(url))); there is nothing to open it against."
    }

    /// The link as shown in a prompt: bounded, and with any password removed.
    static func shown(_ url: URL) -> String {
        var text = url.absoluteString
        if var parts = URLComponents(url: url, resolvingAgainstBaseURL: false), parts.password != nil {
            parts.password = nil
            text = parts.string ?? text
        }
        return text.count > 120 ? String(text.prefix(120)) + "…" : text
    }

    /// THE decision every open shares: a click in a text view, a SwiftUI link,
    /// a row button and a menu item all pass through it, so a link the menu
    /// will not open cannot be opened by clicking it either (audit 2026-11-13:
    /// `blocked` was menu-only; a click returned false to AppKit, which then
    /// opened the link). Pure. `handler` is asked only for a custom scheme
    /// that is neither Commandem's own nor on the Always list.
    static func gate(_ target: Target, defaults: UserDefaults = TestPrefsOverride.defaults,
                     handler: (URL) -> URL?) -> Gate {
        switch target {
        case .file:
            // The launchable prompt applies where a file is handed to another
            // application (`allowsExternalOpen`).
            return .allow
        case .blocked(let url):
            return .refuse(refusalReason(url))
        case .web(let url):
            guard url.user != nil || url.password != nil else { return .allow }
            let host = url.host ?? ""
            return .ask(Prompt(title: "Open \(host)?",
                               detail: "This link has sign-in details written into its address. It goes to \(host)."))
        case .other(let url):
            let scheme = url.scheme?.lowercased() ?? ""
            if ownSchemes.contains(scheme) || alwaysSchemes(defaults).contains(scheme) { return .allow }
            guard let app = handler(url) else { return .refuse("No application is set to open \(scheme) links.") }
            let name = app.deletingPathExtension().lastPathComponent
            return .ask(Prompt(title: "Open in \(name)?",
                               detail: "This \(scheme) link opens outside Commandem: \(shown(url))",
                               alwaysScheme: scheme))
        }
    }

    /// The system calls an open needs. Replaceable in tests, which is how the
    /// click path is asserted without launching anything. Every call that can
    /// open an application, show a modal or touch the real pasteboard is a
    /// member here, so under XCTest (`inert`) none of them can happen unless a
    /// test installs its own recorder. The members after `notice` default to
    /// the inert behaviour, so a test that builds a `System` with only the
    /// first four still cannot reach the real system.
    struct System {
        /// Open `url` in `application` (nil = the system default). `failed`
        /// receives a one-line reason on the main queue.
        var open: (_ url: URL, _ application: URL?, _ activates: Bool, _ failed: ((String) -> Void)?) -> Void
        /// The application registered for a custom-scheme URL, if any.
        var handler: (URL) -> URL?
        var ask: (Prompt) -> Answer
        /// Shows a refusal when the caller supplied no flash channel.
        var notice: (String) -> Void
        /// Hand a local file to its default application. False = nothing could open it.
        var openFile: (URL) -> Bool
        /// Hand items to one specific application. `failed` receives the
        /// system's own error text on the main queue.
        var openWith: (_ items: [URL], _ application: URL, _ failed: @escaping (String) -> Void) -> Void
        /// Open a file in VS Code (`code --goto`). `failed` is the one-line reason.
        var openInEditor: (_ path: String, _ failed: ((String) -> Void)?) -> Void
        /// Ask before an external application opens a launchable file.
        var confirmLaunch: (_ path: String) -> Bool
        /// Let the owner choose an application (nil = cancelled).
        var pickApplication: () -> URL?
        /// Reveal a file in Finder.
        var reveal: (URL) -> Void
        /// Replace the general pasteboard's text. False = it was not written.
        var copy: (String) -> Bool

        init(open: @escaping (_ url: URL, _ application: URL?, _ activates: Bool, _ failed: ((String) -> Void)?) -> Void,
             handler: @escaping (URL) -> URL?,
             ask: @escaping (Prompt) -> Answer,
             notice: @escaping (String) -> Void,
             openFile: @escaping (URL) -> Bool = { _ in true },
             openWith: @escaping (_ items: [URL], _ application: URL, _ failed: @escaping (String) -> Void) -> Void = { _, _, _ in },
             openInEditor: @escaping (_ path: String, _ failed: ((String) -> Void)?) -> Void = { _, _ in },
             confirmLaunch: @escaping (_ path: String) -> Bool = { _ in false },
             pickApplication: @escaping () -> URL? = { nil },
             reveal: @escaping (URL) -> Void = { _ in },
             copy: @escaping (String) -> Bool = { _ in true }) {
            self.open = open
            self.handler = handler
            self.ask = ask
            self.notice = notice
            self.openFile = openFile
            self.openWith = openWith
            self.openInEditor = openInEditor
            self.confirmLaunch = confirmLaunch
            self.pickApplication = pickApplication
            self.reveal = reveal
            self.copy = copy
        }

        // MARK: live system begin
        // The ONLY place LinkOpen and FileLinkOpen touch NSWorkspace, a modal
        // alert or panel, or the pasteboard. A source scan
        // (LinkOpenTests.testLiveSystemCallsLiveOnlyInsideTheLiveBlock) fails
        // if one appears anywhere else in those two files.
        static let live = System(
            open: { url, application, activates, failed in
                let configuration = NSWorkspace.OpenConfiguration()
                configuration.activates = activates
                let done: (NSRunningApplication?, Error?) -> Void = { _, error in
                    guard let error, let failed else { return }
                    DispatchQueue.main.async { failed("Couldn’t open the link: \(error.localizedDescription)") }
                }
                if let application {
                    NSWorkspace.shared.open([url], withApplicationAt: application, configuration: configuration,
                                            completionHandler: done)
                } else {
                    NSWorkspace.shared.open(url, configuration: configuration, completionHandler: done)
                }
            },
            handler: { WorkspaceApplicationLister.shared.handlerApplication(for: $0) },
            ask: { prompt in
                let alert = NSAlert()
                alert.messageText = prompt.title
                alert.informativeText = prompt.detail
                // Cancel is first, so Return does not open the link.
                alert.addButton(withTitle: "Cancel")
                alert.addButton(withTitle: "Open")
                if let scheme = prompt.alwaysScheme { alert.addButton(withTitle: "Always Open \(scheme) Links") }
                switch alert.runModal() {
                case .alertSecondButtonReturn: return .open
                case .alertThirdButtonReturn: return .always
                default: return .cancel
                }
            },
            notice: { reason in
                let alert = NSAlert()
                alert.messageText = "Link not opened"
                alert.informativeText = reason
                alert.runModal()
            },
            openFile: { file in NSWorkspace.shared.open(file) },
            openWith: { items, application, failed in
                let configuration = NSWorkspace.OpenConfiguration()
                configuration.activates = true
                NSWorkspace.shared.open(items, withApplicationAt: application,
                                        configuration: configuration) { _, error in
                    guard let error else { return }
                    DispatchQueue.main.async { failed(error.localizedDescription) }
                }
            },
            openInEditor: { path, failed in openFileInVSCode(path, onError: failed) },
            confirmLaunch: { path in
                let alert = NSAlert()
                alert.messageText = "Open “\((path as NSString).lastPathComponent)”?"
                alert.informativeText = "This file can run code. Opening it may launch it."
                alert.addButton(withTitle: "Cancel")
                alert.addButton(withTitle: "Open")
                return alert.runModal() == .alertSecondButtonReturn
            },
            pickApplication: {
                let panel = NSOpenPanel()
                panel.title = "Choose an application"
                panel.directoryURL = URL(fileURLWithPath: "/Applications", isDirectory: true)
                panel.allowedContentTypes = [.application]
                panel.allowsMultipleSelection = false
                panel.canChooseDirectories = false
                panel.canChooseFiles = true
                guard panel.runModal() == .OK, let url = panel.url else { return nil }
                return url.standardizedFileURL
            },
            reveal: { url in
                if Thread.isMainThread { MainActor.assumeIsolated { FileReveal.reveal(url) } }
                else { DispatchQueue.main.async { FileReveal.reveal(url) } }
            },
            copy: { text in
                let pasteboard = NSPasteboard.general
                pasteboard.clearContents()
                return pasteboard.setString(text, forType: .string)
            })
        // MARK: live system end
    }

    /// Opens nothing and answers Cancel. The default under XCTest: a test that
    /// reaches an open without installing its own recorder must not launch a
    /// browser, reveal in Finder, write the pasteboard or block on a modal
    /// alert. (The first run of the click-path change launched a browser and
    /// blocked, through an older test that clicks an https link.)
    static let inert = System(open: { _, _, _, _ in }, handler: { _ in nil }, ask: { _ in .cancel }, notice: { _ in })

    private static var isRunningTests: Bool {
        NSClassFromString("XCTestCase") != nil
            || ProcessInfo.processInfo.environment["XCTestConfigurationFilePath"] != nil
    }

    nonisolated(unsafe) static var system: System = isRunningTests ? inert : System.live

    /// What one open did.
    enum Outcome: Equatable {
        /// An internal action link or a relative reference: not a link LinkOpen opens.
        case notHandled
        case opened
        case refused(String)
        case cancelled
    }

    // MARK: Opening

    /// The single path every open takes after classification.
    @MainActor
    @discardableResult
    private static func open(_ target: Target, choice: Choice?, modifiers: NSEvent.ModifierFlags,
                             route: Route?, flash: ((String) -> Void)?,
                             defaults: UserDefaults = TestPrefsOverride.defaults) -> Outcome {
        let say = flash ?? route?.flash ?? system.notice
        switch gate(target, defaults: defaults, handler: system.handler) {
        case .allow:
            break
        case .refuse(let reason):
            say(reason)
            return .refused(reason)
        case .ask(let prompt):
            switch system.ask(prompt) {
            case .cancel: return .cancelled
            case .open: break
            case .always:
                if let scheme = prompt.alwaysScheme { setAlwaysScheme(scheme, allowed: true, defaults: defaults) }
            }
        }
        switch target {
        case .file(let path):
            if let route {
                route.openFile(path, choice)
                return .opened
            }
            // No pane owns this file link: the default application, behind
            // the launchable prompt.
            guard allowsExternalOpen(path: path) else { return .cancelled }
            system.open(URL(fileURLWithPath: path), nil, true, say)
        case .web(let url):
            switch webPlan(url: url, explicit: choice, modifiers: modifiers, defaults: defaults) {
            case .system(let u, let activates): system.open(u, nil, activates, say)
            case .application(let u, let app, let activates): system.open(u, app, activates, say)
            }
        case .other(let url):
            system.open(url, nil, true, say)
        case .blocked(let url):
            // Unreachable: the gate refuses every blocked target.
            return .refused(refusalReason(url))
        }
        return .opened
    }

    /// The hook for a link CLICK (NSTextView `clickedOnLink`, SwiftUI
    /// `openURL`). True = LinkOpen took the click, whatever it decided (opened,
    /// asked, refused), so the caller must not also hand the link to AppKit or
    /// the system. False only for an internal action link or a relative
    /// reference, which stay the surface's own business.
    @MainActor
    static func routeClick(_ url: URL, modifiers: NSEvent.ModifierFlags = currentClickModifiers(),
                           flash: ((String) -> Void)? = nil,
                           defaults: UserDefaults = TestPrefsOverride.defaults) -> Bool {
        open(url, modifiers: modifiers, flash: flash, defaults: defaults) != .notHandled
    }

    /// The SwiftUI `openURL` fallthrough: what a handler returns for a link
    /// that is not one of its own actions. It replaces `.systemAction`, which
    /// handed any URL found in agent-authored text straight to the system. A
    /// link LinkOpen does not open (an internal action nobody claimed, a
    /// relative reference) is discarded rather than leaked to the OS.
    ///
    /// Nobody can claim the link after this, so the owner is told why the
    /// click did nothing (`discardReason`), through the same channel a refusal
    /// uses (`flash`, else the system notice).
    @MainActor
    static func openURLResult(_ url: URL, flash: ((String) -> Void)? = nil) -> OpenURLAction.Result {
        if routeClick(url, flash: flash) { return .handled }
        (flash ?? system.notice)(discardReason(url))
        return .discarded
    }

    /// The last resort of an NSTextView `clickedOnLink` that has nothing left
    /// to try after this call: like `routeClick`, but a link LinkOpen does not
    /// open is explained (`discardReason`) instead of silently ignored, and the
    /// click is always taken (true), so AppKit never opens it. An owner that
    /// still has its own handling after this call keeps using `routeClick`.
    @MainActor
    static func routeClickOrExplain(_ url: URL, modifiers: NSEvent.ModifierFlags = currentClickModifiers(),
                                    flash: ((String) -> Void)? = nil,
                                    defaults: UserDefaults = TestPrefsOverride.defaults) -> Bool {
        if routeClick(url, modifiers: modifiers, flash: flash, defaults: defaults) { return true }
        (flash ?? system.notice)(discardReason(url))
        return true
    }

    /// The URL a text view's `.link` attribute value denotes. AppKit accepts a
    /// `String` as well as a `URL` there, and opens a String-typed link itself
    /// when the delegate declines it, so every `clickedOnLink` owner converts
    /// with this and treats nil (not a URL at all) as handled: return true and
    /// open nothing.
    static func clickedURL(_ link: Any) -> URL? {
        if let url = link as? URL { return url.absoluteString.isEmpty ? nil : url }
        if let string = link as? String {
            guard !string.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return nil }
            return URL(string: string)
        }
        return nil
    }

    /// The entry point for "open this URL" from a button or row (Inbox,
    /// notifications, Roadmap and pinned links ...). Classifies first: only a
    /// web target uses the web default and the modifier clicks; a custom scheme
    /// asks; a blocked link is refused with its reason.
    @MainActor
    @discardableResult
    static func open(_ url: URL, modifiers: NSEvent.ModifierFlags = currentClickModifiers(),
                     flash: ((String) -> Void)? = nil,
                     defaults: UserDefaults = TestPrefsOverride.defaults) -> Outcome {
        guard let target = classify(url) else { return .notHandled }
        return open(target, choice: nil, modifiers: modifiers, route: nil, flash: flash, defaults: defaults)
    }

    // MARK: Launchable files

    /// Extensions whose open can LAUNCH code or REDIRECT to something else. A
    /// link to one never offers Open or Open With, and an external handoff
    /// asks first.
    ///
    /// THIS IS A PROMPT ON THE LISTED TYPES, NOT A BOUNDARY. A file of any
    /// other type is handed to its default application without a question,
    /// and what that application does with it is outside Commandem's control.
    /// The list is the types an agent could plausibly leave in a project whose
    /// default open runs or follows them; it is not, and cannot be, complete.
    static let launchableExtensions: Set<String> = [
        "app", "command", "tool", "pkg", "mpkg", "dmg", "workflow", "action",
        "scpt", "scptd", "terminal", "jar", "exe", "bat",
        "sh", "bash", "zsh", "csh", "ksh", "fish",
        // Scripts whose default application may run them rather than show them.
        "py", "pyw", "rb", "pl", "tcl", "applescript", "jxa",
        // Redirecting files: opening one opens whatever it points at.
        "inetloc", "fileloc", "webloc", "url",
        // Things the system installs or loads when they are opened.
        "prefpane", "saver", "mobileconfig", "shortcut", "service", "qlgenerator", "kext", "osax",
    ]

    /// `resolve` follows symlinks. Both the link's own name and the file it
    /// resolves to are checked, so `notes.md` that is a symlink to
    /// `run.command` is launchable (the first version looked only at the
    /// link path's extension).
    static func isLaunchable(path: String,
                             isExecutableFile: (String) -> Bool = { FileManager.default.isExecutableFile(atPath: $0) },
                             isDirectory: (String) -> Bool = { path in
                                 var d: ObjCBool = false
                                 return FileManager.default.fileExists(atPath: path, isDirectory: &d) && d.boolValue
                             },
                             resolve: (String) -> String = { URL(fileURLWithPath: $0).resolvingSymlinksInPath().path }) -> Bool {
        let resolved = resolve(path)
        for candidate in resolved == path ? [path] : [path, resolved] {
            let ext = (candidate as NSString).pathExtension.lowercased()
            if launchableExtensions.contains(ext) { return true }
            if ext.isEmpty && !isDirectory(candidate) && isExecutableFile(candidate) { return true }
        }
        return false
    }

    /// Asks before an external application opens a launchable file. Replaceable
    /// in tests. The default goes through `system.confirmLaunch` (a modal alert
    /// when live, only on a click and never at render; Cancel under XCTest).
    nonisolated(unsafe) static var confirmLaunch: (String) -> Bool = { path in
        LinkOpen.system.confirmLaunch(path)
    }

    /// Gate for every external handoff of a local file. A prompt on the
    /// listed launchable types (see `launchableExtensions`), not a boundary.
    static func allowsExternalOpen(path: String) -> Bool {
        guard isLaunchable(path: path) else { return true }
        return confirmLaunch(path)
    }

    // MARK: Applications

    struct AppInfo: Equatable {
        let url: URL
        var name: String { url.deletingPathExtension().lastPathComponent }
    }

    static let visibleApplicationCap = 12

    // MARK: Menu model

    struct Entry: Equatable {
        enum Action: Equatable {
            case open
            case openWith(Choice)
            /// An open panel on /Applications. `always` also stores it as the default.
            case chooseOther(always: Bool)
            case setDefault(Choice)
            case resetDefault
            case reveal
            case copyPath
            case copyRelativePath
            case copyLink
        }
        var title: String
        var action: Action?
        var appURL: URL? = nil
        var children: [Entry] = []
        var isSeparator = false
        var checked = false

        static let separator = Entry(title: "", action: nil, isSeparator: true)
        var isSubmenu: Bool { !children.isEmpty }
    }

    /// The facts the builder needs, all injectable so the builder is a pure
    /// function in tests.
    struct MenuEnvironment {
        var projectRoots: [String]
        var lister: LinkApplicationLister
        var defaults: UserDefaults = TestPrefsOverride.defaults
        var fileExists: (String) -> Bool = { FileManager.default.fileExists(atPath: $0) }
        var isExecutableFile: (String) -> Bool = { FileManager.default.isExecutableFile(atPath: $0) }
        var isDirectory: (String) -> Bool = { path in
            var d: ObjCBool = false
            return FileManager.default.fileExists(atPath: path, isDirectory: &d) && d.boolValue
        }
        var applicationExists: (URL) -> Bool = { FileManager.default.fileExists(atPath: $0.path) }
        var resolveSymlinks: (String) -> String = { URL(fileURLWithPath: $0).resolvingSymlinksInPath().path }
    }

    // MARK: Relative links in chat replies

    /// What a relative Markdown link (no scheme) resolves to on click.
    enum RelativeResolution: Equatable {
        /// Not a relative file reference (a scheme, an absolute path, an anchor, empty): untouched.
        case notRelative
        /// An existing regular file inside a project root; routed like an absolute file link.
        case file(String)
        /// A plain one-line refusal naming what was looked for.
        case refused(String)
    }

    /// Resolves `url` against `roots` in order. File checks run here, on click, never during layout.
    static func resolveRelative(_ url: URL, roots: [String],
                                fileManager: FileManager = .default) -> RelativeResolution {
        guard url.scheme == nil else { return .notRelative }
        var text = url.relativeString
        if let cut = text.firstIndex(where: { $0 == "#" || $0 == "?" }) { text = String(text[..<cut]) }
        guard !text.isEmpty, !text.hasPrefix("/") else { return .notRelative }
        guard let rel = text.removingPercentEncoding, !rel.isEmpty, !rel.contains("\0") else { return .notRelative }
        let shownPath = rel.count > 120 ? String(rel.prefix(119)) + "…" : rel
        guard !roots.isEmpty else {
            return .refused("Cannot open \(shownPath): this chat has no project folder to look in.")
        }
        func inside(_ path: String, _ root: String) -> Bool { path == root || path.hasPrefix(root + "/") }
        var escaped = false
        for rawRoot in roots {
            let root = URL(fileURLWithPath: rawRoot).standardizedFileURL.path
            let candidate = URL(fileURLWithPath: root).appendingPathComponent(rel).standardizedFileURL.path
            guard inside(candidate, root) else { escaped = true; continue }
            let realRoot = URL(fileURLWithPath: root).resolvingSymlinksInPath().path
            let real = URL(fileURLWithPath: candidate).resolvingSymlinksInPath().path
            var isDirectory: ObjCBool = false
            guard fileManager.fileExists(atPath: real, isDirectory: &isDirectory), !isDirectory.boolValue,
                  (try? fileManager.attributesOfItem(atPath: real))?[.type] as? FileAttributeType == .typeRegular
            else { continue }
            guard inside(real, realRoot) else { escaped = true; continue }
            return .file(real)
        }
        if escaped { return .refused("Cannot open \(shownPath): it points outside the project folder.") }
        let looked = URL(fileURLWithPath: roots[0]).appendingPathComponent(rel).standardizedFileURL.path
        return .refused("Cannot open \(shownPath): no file at \(looked).")
    }

    /// The project root that contains `path`, if any.
    static func containingRoot(of path: String, roots: [String]) -> String? {
        roots.first { FileLinkOpen.relativePath(path, under: $0) != nil }
    }

    static func title(for choice: Choice, path: String? = nil, env: MenuEnvironment) -> String {
        switch choice {
        case .destination(.system):
            if let path, let app = env.lister.defaultApplication(toOpenFileAt: path) { return app.url.lastPathComponent }
            return FileLinkOpen.Destination.system.title
        case .destination(.application):
            return FileLinkOpen.selectedApplicationName(path: env.defaults.string(forKey: FileLinkOpen.applicationPathKey))
                ?? FileLinkOpen.Destination.application.title
        case .destination(let d): return d.title
        case .application(let url): return url.lastPathComponent
        case .reveal: return "Finder"
        }
    }

    /// What a plain click would actually do for `path`, after the same
    /// downgrades FileLinkOpen.open applies (a preview of an opaque type or of
    /// a path outside every project falls to the default application).
    static func effectiveChoice(path: String, env: MenuEnvironment) -> Choice {
        let choice = resolveFileChoice(path: path, explicit: nil, modifiers: [], defaults: env.defaults,
                                       applicationExists: env.applicationExists)
        guard case .destination(let d) = choice, d == .pane || d == .chatTab else { return choice }
        if FileLinkOpen.isOpaqueToTextViewers(path) || containingRoot(of: path, roots: env.projectRoots) == nil {
            return .destination(.system)
        }
        return choice
    }

    static func entries(for target: Target, env: MenuEnvironment) -> [Entry] {
        switch target {
        case .file(let path): return fileEntries(path: path, env: env)
        case .web(let url): return webEntries(url: url, env: env)
        case .other: return [Entry(title: "Open", action: .open), Entry(title: "Copy Link", action: .copyLink)]
        case .blocked: return [Entry(title: "Copy Link", action: .copyLink)]
        }
    }

    private static func fileEntries(path: String, env: MenuEnvironment) -> [Entry] {
        let copies = [Entry(title: "Copy Path", action: .copyPath),
                      Entry(title: "Copy Relative Path", action: .copyRelativePath)]
        let exists = env.fileExists(path)
        // Missing file: nothing can open it. Reveal falls back to the parent.
        if !exists {
            return [Entry(title: "Reveal Parent in Finder", action: .reveal)] + copies
        }
        // Launchable: limited to Reveal + Copy (no Open / Open With).
        if isLaunchable(path: path, isExecutableFile: env.isExecutableFile, isDirectory: env.isDirectory,
                        resolve: env.resolveSymlinks) {
            return [Entry(title: FileReveal.revealTitle(destination: FileLinkOpen.destination(rawValue: env.defaults.string(forKey: FileLinkOpen.prefKey)), pathemInstalled: PathemAvailability.isInstalled), action: .reveal)] + copies
        }

        let inRoot = containingRoot(of: path, roots: env.projectRoots) != nil
        let opaque = FileLinkOpen.isOpaqueToTextViewers(path)
        let ext = extensionKey(forPath: path)
        let current = fileDefault(forPath: path, defaults: env.defaults, applicationExists: env.applicationExists)
        let effective = effectiveChoice(path: path, env: env)

        // Candidate choices, in menu order.
        var choices: [Entry] = []
        func add(_ choice: Choice, _ title: String, app: URL? = nil) {
            choices.append(Entry(title: title, action: .openWith(choice), appURL: app,
                                 checked: current == choice))
        }
        if inRoot && !opaque {
            add(.destination(.pane), FileLinkOpen.Destination.pane.title)
            add(.destination(.chatTab), FileLinkOpen.Destination.chatTab.title)
        }
        let vscode = env.lister.vscodeURL()
        if vscode != nil { add(.destination(.vscode), FileLinkOpen.Destination.vscode.title, app: vscode) }
        let defaultApp = env.lister.defaultApplication(toOpenFileAt: path)
        add(.destination(.system),
            defaultApp.map { "Default application (\($0.url.lastPathComponent))" }
                ?? FileLinkOpen.Destination.system.title,
            app: defaultApp?.url)
        var seen: Set<String> = []
        for u in [vscode, defaultApp?.url].compactMap({ $0 }) { seen.insert(u.standardizedFileURL.path) }
        let others = env.lister.applications(toOpenFileAt: path)
            .filter { seen.insert($0.url.standardizedFileURL.path).inserted }
            .sorted { $0.name.localizedCaseInsensitiveCompare($1.name) == .orderedAscending }
            .prefix(visibleApplicationCap)
        for app in others { add(.application(app.url), app.name, app: app.url) }

        var openWith = choices
        openWith.append(Entry(title: "Other…", action: .chooseOther(always: false)))
        if !ext.isEmpty {
            openWith.append(.separator)
            var always = choices.map { entry -> Entry in
                var e = entry
                if case .openWith(let c) = entry.action { e.action = .setDefault(c) }
                return e
            }
            always.append(Entry(title: "Other…", action: .chooseOther(always: true)))
            if current != nil {
                always.append(.separator)
                always.append(Entry(title: "Use the “Open file links in” setting", action: .resetDefault))
            }
            openWith.append(Entry(title: "Always Open .\(ext) Files With", action: nil, children: always))
        }

        return [
            Entry(title: "Open in " + title(for: effective, path: path, env: env), action: .open),
            Entry(title: "Open With", action: nil, children: openWith),
            .separator,
            Entry(title: FileReveal.revealTitle(destination: FileLinkOpen.destination(rawValue: env.defaults.string(forKey: FileLinkOpen.prefKey)), pathemInstalled: PathemAvailability.isInstalled), action: .reveal),
        ] + copies
    }

    private static func webEntries(url: URL, env: MenuEnvironment) -> [Entry] {
        let current = webDefault(env.defaults, applicationExists: env.applicationExists)
        let system = env.lister.defaultBrowser(for: url)
        let openName = (current ?? system?.url)?.deletingPathExtension().lastPathComponent
        var browsers: [Entry] = []
        for app in env.lister.browsers(for: url).prefix(visibleApplicationCap) {
            browsers.append(Entry(title: app.name, action: .openWith(.application(app.url)), appURL: app.url,
                                  checked: current?.standardizedFileURL.path == app.url.standardizedFileURL.path))
        }
        var openWith = browsers
        openWith.append(Entry(title: "Other…", action: .chooseOther(always: false)))
        openWith.append(.separator)
        var always = browsers.map { entry -> Entry in
            var e = entry
            if case .openWith(let c) = entry.action { e.action = .setDefault(c) }
            return e
        }
        always.append(Entry(title: "Other…", action: .chooseOther(always: true)))
        if current != nil {
            always.append(.separator)
            always.append(Entry(title: "Use the system default browser", action: .resetDefault))
        }
        openWith.append(Entry(title: "Always Open Web Links With", action: nil, children: always))
        return [
            Entry(title: openName.map { "Open in \($0)" } ?? "Open", action: .open),
            Entry(title: "Open With", action: nil, children: openWith),
            .separator,
            Entry(title: "Copy Link", action: .copyLink),
        ]
    }

    // MARK: Tool-row filename links

    /// A tool row's underlined filename is a `commandem-msg://open/<id>` action
    /// link; its path lives on the message. Relative paths anchor to the
    /// clicked project (the route lists it first), as FileLinkOpen.open does.
    static func toolRowTarget(_ url: URL, messages: [CommandemChat.ChatMessage], route: Route?) -> Target? {
        guard let hit = TranscriptDoc.parseLink(url), hit.action == "open",
              let m = messages.first(where: { $0.id == hit.id }), !m.filePath.isEmpty else { return nil }
        var path = m.filePath
        if !path.hasPrefix("/"), let root = route?.projectRoots().first {
            path = (root as NSString).appendingPathComponent(path)
        }
        return .file(path: URL(fileURLWithPath: path).standardizedFileURL.path)
    }

    static func toolRowResolver(messages: [CommandemChat.ChatMessage], route: Route?) -> (URL) -> Target? {
        { toolRowTarget($0, messages: messages, route: route) }
    }

    /// Registered project directories, the clicked project first.
    @MainActor
    static func projectRoots(model: CommandemModel, first project: String) -> [String] {
        let all = model.projects.map { (name: $0.name, dir: ($0.workingDir as NSString).expandingTildeInPath) }
            .filter { !$0.dir.isEmpty }
        return all.filter { $0.name == project }.map(\.dir) + all.filter { $0.name != project }.map(\.dir)
    }

    /// Only the clicked chat's own project folder (a relative link must never reach into another project).
    @MainActor
    static func ownProjectRoots(model: CommandemModel, project: String) -> [String] {
        model.projects.filter { $0.name == project }.prefix(1)
            .map { ($0.workingDir as NSString).expandingTildeInPath }.filter { !$0.isEmpty }
    }

    // MARK: Route + perform

    /// How a menu choice reaches the pane that owns the click. Built by the
    /// chat pane (project, pane key, model are its business); nil in
    /// surfaces that have no file-opening policy.
    struct Route {
        var openFile: (String, Choice?) -> Void
        var projectRoots: () -> [String]
        var flash: ((String) -> Void)? = nil
        /// The clicked chat's own project folder only: the sole roots a relative link may resolve against.
        /// nil (a surface with no chat) means a relative link has nothing to resolve against.
        var ownProjectRoots: (() -> [String])? = nil
    }

    /// The lister every on-demand menu path reads. Replaceable in tests, which
    /// is also how a test proves a row does not query it while rendering.
    nonisolated(unsafe) static var applicationLister: LinkApplicationLister = WorkspaceApplicationLister.shared

    @MainActor
    static func menuEnvironment(route: Route?) -> MenuEnvironment {
        MenuEnvironment(projectRoots: route?.projectRoots() ?? [], lister: applicationLister)
    }

    @MainActor
    static func perform(_ action: Entry.Action, target: Target, route: Route?, env: MenuEnvironment,
                        pickApplication: (() -> URL?)? = nil) {
        switch action {
        case .open:
            open(target, choice: nil, modifiers: [], route: route, flash: nil, defaults: env.defaults)
        case .openWith(let choice):
            open(target, choice: choice, modifiers: [], route: route, flash: nil, defaults: env.defaults)
        case .chooseOther(let always):
            guard let app = (pickApplication ?? { LinkOpen.pickApplication() })() else { return }
            let choice = Choice.application(app)
            if always { storeDefault(choice, for: target, env: env) }
            open(target, choice: choice, modifiers: [], route: route, flash: nil, defaults: env.defaults)
        case .setDefault(let choice):
            storeDefault(choice, for: target, env: env)
            open(target, choice: choice, modifiers: [], route: route, flash: nil, defaults: env.defaults)
        case .resetDefault:
            storeDefault(nil, for: target, env: env)
        case .reveal:
            if case .file(let path) = target {
                var p = path
                while !env.fileExists(p), p.count > 1 { p = (p as NSString).deletingLastPathComponent }
                system.reveal(URL(fileURLWithPath: p))
            }
        case .copyPath:
            if case .file(let path) = target {
                _ = system.copy(path)
            }
        case .copyRelativePath:
            if case .file(let path) = target {
                let rel = containingRoot(of: path, roots: env.projectRoots)
                    .flatMap { FileLinkOpen.relativePath(path, under: $0) } ?? path
                _ = system.copy(rel)
            }
        case .copyLink:
            let text: String
            switch target {
            case .file(let path): text = path
            case .web(let u), .other(let u), .blocked(let u): text = u.absoluteString
            }
            _ = system.copy(text)
        }
    }

    private static func storeDefault(_ choice: Choice?, for target: Target, env: MenuEnvironment) {
        switch target {
        case .file(let path):
            setFileDefault(choice, forExtension: extensionKey(forPath: path), defaults: env.defaults)
        case .web:
            if case .application(let url)? = choice { setWebDefault(url, defaults: env.defaults) }
            else { setWebDefault(nil, defaults: env.defaults) }
        default: break
        }
    }

    /// The application chooser behind "Other...". Goes through the system seam
    /// (an open panel when live; nil, as if cancelled, under XCTest).
    @MainActor
    static func pickApplication() -> URL? {
        system.pickApplication()
    }

    // MARK: Native menu rendering

    private final class MenuHandler: NSObject {
        let run: () -> Void
        init(_ run: @escaping () -> Void) { self.run = run }
        @objc func fire(_ sender: Any?) { run() }
    }

    /// NSMenuItems for `entries`. Each item retains its handler through
    /// representedObject (NSMenuItem.target is weak). Icons are loaded here, at
    /// menu-open time only.
    @MainActor
    static func nativeItems(_ entries: [Entry], perform: @escaping (Entry.Action) -> Void) -> [NSMenuItem] {
        entries.map { entry -> NSMenuItem in
            if entry.isSeparator { return NSMenuItem.separator() }
            let item = NSMenuItem(title: entry.title, action: nil, keyEquivalent: "")
            if entry.checked { item.state = .on }
            if let app = entry.appURL {
                let icon = NSWorkspace.shared.icon(forFile: app.path)
                icon.size = NSSize(width: 16, height: 16)
                item.image = icon
            }
            if entry.isSubmenu {
                let sub = NSMenu(title: entry.title)
                for child in nativeItems(entry.children, perform: perform) { sub.addItem(child) }
                item.submenu = sub
            } else if let action = entry.action {
                let handler = MenuHandler { perform(action) }
                item.target = handler
                item.action = #selector(MenuHandler.fire(_:))
                item.representedObject = handler
            }
            return item
        }
    }

    // MARK: NSTextView integration

    /// The link URL under `point` (text view coordinates), only when the point
    /// is really over the glyph (a click in empty space after a short line is
    /// not "on" the link).
    @MainActor
    static func linkURL(at point: NSPoint, in tv: NSTextView) -> (url: URL, index: Int)? {
        guard let lm = tv.layoutManager, let tc = tv.textContainer, let storage = tv.textStorage,
              storage.length > 0, lm.numberOfGlyphs > 0 else { return nil }
        let origin = tv.textContainerOrigin
        let p = NSPoint(x: point.x - origin.x, y: point.y - origin.y)
        var fraction: CGFloat = 0
        let glyph = lm.glyphIndex(for: p, in: tc, fractionOfDistanceThroughGlyph: &fraction)
        guard glyph < lm.numberOfGlyphs else { return nil }
        let rect = lm.boundingRect(forGlyphRange: NSRange(location: glyph, length: 1), in: tc)
        guard rect.contains(p) else { return nil }
        let index = lm.characterIndexForGlyph(at: glyph)
        guard index < storage.length, let url = linkValue(in: storage, at: index) else { return nil }
        return (url, index)
    }

    static func linkValue(in storage: NSTextStorage, at index: Int) -> URL? {
        guard index >= 0, index < storage.length else { return nil }
        let value = storage.attribute(.link, at: index, effectiveRange: nil)
        if let url = value as? URL { return url }
        if let string = value as? String { return URL(string: string) }
        return nil
    }

    /// Menu items (plus a trailing separator) for a link, or nil when the link
    /// is an internal action. `resolve` lets a surface map its own action URLs
    /// (a tool row's filename, a pinned link) to a Target.
    @MainActor
    static func menuItems(for url: URL, route: Route?,
                          resolve: ((URL) -> Target?)? = nil) -> [NSMenuItem]? {
        guard let target = resolve?(url) ?? classify(url) else { return nil }
        // File actions need the pane's opener; without one only Copy remains.
        if case .file = target, route == nil { return nil }
        let env = menuEnvironment(route: route)
        let entries = entries(for: target, env: env)
        guard !entries.isEmpty else { return nil }
        let items = nativeItems(entries) { action in
            LinkOpen.perform(action, target: target, route: route, env: env)
        }
        return items + [NSMenuItem.separator()]
    }

    /// Native "Open Link" / "Copy Link" rows AppKit adds for a link, which the
    /// Open With menu replaces. Matched by selector name, never by title.
    static func isNativeLinkItem(_ item: NSMenuItem) -> Bool {
        guard let action = item.action else { return false }
        let name = NSStringFromSelector(action).lowercased()
        return name.contains("openlink") || name.contains("copylink")
    }

    /// Tooltip for the link at `index`, or nil to keep AppKit's own.
    @MainActor
    static func tooltip(forLinkAt index: Int, in tv: NSTextView, resolve: ((URL) -> Target?)? = nil) -> String? {
        guard let storage = tv.textStorage, let url = linkValue(in: storage, at: index),
              let target = resolve?(url) ?? classify(url) else { return nil }
        return helpText(for: target)
    }

    /// The rect (text view coordinates) of the link under the selection, for
    /// the keyboard-invoked menu.
    @MainActor
    static func keyboardLink(in tv: NSTextView) -> (url: URL, rect: NSRect)? {
        guard let storage = tv.textStorage, let lm = tv.layoutManager, let tc = tv.textContainer,
              storage.length > 0 else { return nil }
        let sel = tv.selectedRange()
        var index = min(sel.location, storage.length - 1)
        if linkValue(in: storage, at: index) == nil, index > 0, linkValue(in: storage, at: index - 1) != nil {
            index -= 1
        }
        var effective = NSRange(location: 0, length: 0)
        guard let value = storage.attribute(.link, at: index, effectiveRange: &effective),
              let url = (value as? URL) ?? (value as? String).flatMap({ URL(string: $0) }) else { return nil }
        let glyphs = lm.glyphRange(forCharacterRange: effective, actualCharacterRange: nil)
        var rect = lm.boundingRect(forGlyphRange: glyphs, in: tc)
        rect.origin.x += tv.textContainerOrigin.x
        rect.origin.y += tv.textContainerOrigin.y
        return (url, rect)
    }

    /// Shift-F10 or the menu key (key code 110).
    static func isMenuKey(_ event: NSEvent) -> Bool {
        guard event.type == .keyDown else { return false }
        if event.keyCode == 110 { return true }
        return event.keyCode == 109 && event.modifierFlags.intersection(.deviceIndependentFlagsMask) == .shift
    }
}

// MARK: - Application lister

/// The application lists the menu needs. A protocol so the builder is tested
/// with a fake and the real one (NSWorkspace) is touched only at menu-open time.
protocol LinkApplicationLister {
    func applications(toOpenFileAt path: String) -> [LinkOpen.AppInfo]
    func defaultApplication(toOpenFileAt path: String) -> LinkOpen.AppInfo?
    func vscodeURL() -> URL?
    func browsers(for url: URL) -> [LinkOpen.AppInfo]
    func defaultBrowser(for url: URL) -> LinkOpen.AppInfo?
}

/// NSWorkspace-backed lister. The application list is cached per file
/// extension (and once for web) for the session: the lookups are LaunchServices
/// queries and must not repeat on every right-click. The default browser is
/// cached too, but only briefly and until the app is next activated, because
/// the owner can change it in System Settings while Commandem runs.
final class WorkspaceApplicationLister: LinkApplicationLister, @unchecked Sendable {
    nonisolated(unsafe) static let shared = WorkspaceApplicationLister()
    /// How long one default-browser answer is reused. Activation also drops it.
    static let defaultBrowserTTL: TimeInterval = 60
    private let lock = NSLock()
    private var fileApps: [String: [LinkOpen.AppInfo]] = [:]
    private var fileDefaults: [String: LinkOpen.AppInfo?] = [:]
    private var webApps: [LinkOpen.AppInfo]?
    private var webDefault: (app: LinkOpen.AppInfo?, at: Date)?
    private var vscode: URL??
    private let queryDefaultBrowser: (URL) -> URL?
    private let now: () -> Date
    private var activation: NSObjectProtocol?

    init(queryDefaultBrowser: @escaping (URL) -> URL? = { NSWorkspace.shared.urlForApplication(toOpen: $0) },
         now: @escaping () -> Date = { Date() }) {
        self.queryDefaultBrowser = queryDefaultBrowser
        self.now = now
        activation = NotificationCenter.default.addObserver(
            forName: NSApplication.didBecomeActiveNotification, object: nil, queue: nil) { [weak self] _ in
                self?.invalidateDefaultBrowser()
            }
    }

    deinit {
        if let activation { NotificationCenter.default.removeObserver(activation) }
    }

    func invalidateDefaultBrowser() {
        lock.lock(); defer { lock.unlock() }
        webDefault = nil
    }

    private func key(_ path: String) -> String { (path as NSString).pathExtension.lowercased() }

    func applications(toOpenFileAt path: String) -> [LinkOpen.AppInfo] {
        let k = key(path)
        lock.lock(); defer { lock.unlock() }
        if !k.isEmpty, let hit = fileApps[k] { return hit }
        let apps = NSWorkspace.shared.urlsForApplications(toOpen: URL(fileURLWithPath: path)).map(LinkOpen.AppInfo.init)
        if !k.isEmpty { fileApps[k] = apps }
        return apps
    }

    func defaultApplication(toOpenFileAt path: String) -> LinkOpen.AppInfo? {
        let k = key(path)
        lock.lock(); defer { lock.unlock() }
        if !k.isEmpty, let hit = fileDefaults[k] { return hit }
        let app = NSWorkspace.shared.urlForApplication(toOpen: URL(fileURLWithPath: path)).map(LinkOpen.AppInfo.init)
        if !k.isEmpty { fileDefaults[k] = .some(app) }
        return app
    }

    /// The application registered for a custom-scheme link. Asked only when
    /// such a link is clicked or opened from its menu, to name the application
    /// in the prompt. Not cached: it is one query per explicit action.
    func handlerApplication(for url: URL) -> URL? {
        NSWorkspace.shared.urlForApplication(toOpen: url)
    }

    func vscodeURL() -> URL? {
        lock.lock(); defer { lock.unlock() }
        if let cached = vscode { return cached }
        let url = NSWorkspace.shared.urlForApplication(withBundleIdentifier: "com.microsoft.VSCode")
        vscode = .some(url)
        return url
    }

    func browsers(for url: URL) -> [LinkOpen.AppInfo] {
        lock.lock(); defer { lock.unlock() }
        if let hit = webApps { return hit }
        let probe = URL(string: "https://example.com") ?? url
        var seen = Set<String>()
        let apps = NSWorkspace.shared.urlsForApplications(toOpen: probe)
            .filter { seen.insert($0.standardizedFileURL.path).inserted }
            .map(LinkOpen.AppInfo.init)
            .sorted { $0.name.localizedCaseInsensitiveCompare($1.name) == .orderedAscending }
        webApps = apps
        return apps
    }

    /// The system default browser. One LaunchServices query per TTL window or
    /// app activation, never one per row or per menu: the answer is the same
    /// for every https link, so the probe is a fixed URL.
    func defaultBrowser(for url: URL) -> LinkOpen.AppInfo? {
        lock.lock(); defer { lock.unlock() }
        let t = now()
        if let hit = webDefault, t.timeIntervalSince(hit.at) < Self.defaultBrowserTTL, t >= hit.at { return hit.app }
        let probe = URL(string: "https://example.com") ?? url
        let app = queryDefaultBrowser(probe).map(LinkOpen.AppInfo.init)
        webDefault = (app, t)
        return app
    }
}

// MARK: - Environment

private struct LinkOpenRouteKey: EnvironmentKey {
    static let defaultValue: LinkOpen.Route? = nil
}

extension EnvironmentValues {
    /// Supplied by the chat pane (project, pane key and model are its business).
    var linkOpenRoute: LinkOpen.Route? {
        get { self[LinkOpenRouteKey.self] }
        set { self[LinkOpenRouteKey.self] = newValue }
    }
}

extension View {
    /// Routes every link a SwiftUI `Text` below this view opens (Markdown or
    /// attributed links in agent- or file-authored text) through LinkOpen's one
    /// decision. Without an `OpenURLAction` the system opens those links
    /// itself, with none of the refusal, prompt or default handling. A surface
    /// with its own actions installs its own `OpenURLAction` that falls
    /// through to `LinkOpen.openURLResult` instead.
    @MainActor
    func linkOpenRouted(flash: ((String) -> Void)? = nil) -> some View {
        environment(\.openURL, OpenURLAction { url in LinkOpen.openURLResult(url, flash: flash) })
    }
}

// MARK: - SwiftUI context menu (rows that are not text runs)

/// A file row's "Open With" menu, for use as the whole content of a
/// `.contextMenu { }`. The closure a caller passes to `.contextMenu` is not
/// lazy (it runs on every body pass of the row), so the application lists are
/// read here, in this view's own `body`, and never in that closure.
/// LinkOpenTests mounts rows and asserts the lister is not queried.
struct LinkOpenFileMenu: View {
    let path: String
    let route: LinkOpen.Route
    /// A host that already has its own Reveal / Copy Path rows keeps only the
    /// Open and Open With rows (and Copy Relative Path) from this menu.
    var omitsRevealAndCopyPath = false

    var body: some View {
        let env = LinkOpen.menuEnvironment(route: route)
        LinkOpenEntriesView(entries: visibleEntries(env: env)) { action in
            LinkOpen.perform(action, target: .file(path: path), route: route, env: env)
        }
    }

    private func visibleEntries(env: LinkOpen.MenuEnvironment) -> [LinkOpen.Entry] {
        var entries = LinkOpen.entries(for: .file(path: path), env: env)
        if omitsRevealAndCopyPath {
            entries.removeAll { $0.action == .reveal || $0.action == .copyPath }
            while entries.last?.isSeparator == true { entries.removeLast() }
        }
        return entries
    }
}

/// A web link row (a SwiftUI control, not a text run): click honours the
/// per-kind default and modifiers; the context menu is the same Open With menu.
/// Replaces SwiftUI `Link`, which always handed the URL to the system.
///
/// It applies NO button style. `Link` takes whatever style its surroundings
/// set (plain plus the kind accent in the Log, bordered in Reviews), and a
/// style applied here is the innermost one, so it would override the caller's
/// (the first version hard-coded `.link` and restyled both rows). Each caller
/// keeps the style it had. LinkOpenWebLinkLookTests compares the pixels with
/// `Link` under both callers' styles. It is announced as a link, as `Link` is.
struct LinkOpenWebLink<Label: View>: View {
    let url: URL
    @ViewBuilder var label: () -> Label

    var body: some View {
        Button { LinkOpen.open(url) } label: { label() }
            .accessibilityRemoveTraits(.isButton)
            .accessibilityAddTraits(.isLink)
            .contextMenu { LinkOpenWebMenu(url: url) }
    }
}

/// The Open With menu for a web link row. Its own View for the reason given on
/// `LinkOpenFileMenu`: `body` is where the application lists are read.
struct LinkOpenWebMenu: View {
    let url: URL

    var body: some View {
        let target = LinkOpen.classify(url) ?? .blocked(url)
        let env = LinkOpen.menuEnvironment(route: nil)
        LinkOpenEntriesView(entries: LinkOpen.entries(for: target, env: env)) { action in
            LinkOpen.perform(action, target: target, route: nil, env: env)
        }
    }
}

struct LinkOpenEntriesView: View {
    let entries: [LinkOpen.Entry]
    let perform: (LinkOpen.Entry.Action) -> Void

    var body: some View {
        ForEach(Array(entries.enumerated()), id: \.offset) { _, entry in
            if entry.isSeparator {
                Divider()
            } else if entry.isSubmenu {
                Menu(entry.title) {
                    LinkOpenEntriesView(entries: entry.children, perform: perform)
                }
            } else if let action = entry.action {
                Button(entry.checked ? entry.title + " (current)" : entry.title) { perform(action) }
            }
        }
    }
}

// MARK: - Settings

/// Shows and resets the per-kind defaults beside the global "Open file links in"
/// control. Reads/writes only through the two preference keys.
struct LinkOpenDefaultsSettings: View {
    @AppStorage(LinkOpen.extensionDefaultsKey) private var fileDefaultsJSON = ""
    @AppStorage(LinkOpen.webApplicationKey) private var webApplication = ""
    @AppStorage(LinkOpen.alwaysSchemesKey) private var alwaysSchemes = ""

    private var schemeRows: [String] {
        alwaysSchemes.split(separator: ",").map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
    }

    private var fileRows: [(ext: String, name: String)] {
        guard let data = fileDefaultsJSON.data(using: .utf8),
              let dict = try? JSONSerialization.jsonObject(with: data) as? [String: String] else { return [] }
        return dict.keys.sorted().map { ext in
            let name: String
            switch dict[ext].flatMap(LinkOpen.Choice.init(token:)) {
            case .destination(let d)?: name = d.title
            case .application(let url)?: name = url.deletingPathExtension().lastPathComponent
            case .reveal?: name = "Finder"
            case nil: name = "Unknown"
            }
            return (ext, name)
        }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text("Per-link defaults").font(.callout.weight(.semibold))
            if fileRows.isEmpty && webApplication.isEmpty && schemeRows.isEmpty {
                Text("None set. Right-click a link and choose Always Open With to set one.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            ForEach(fileRows, id: \.ext) { row in
                HStack {
                    Text(".\(row.ext) files open in \(row.name)")
                    Spacer()
                    Button("Reset") { reset(extension: row.ext) }
                        .accessibilityIdentifier("settings.linkdefault.reset.\(row.ext)")
                }
            }
            if !webApplication.isEmpty {
                HStack {
                    Text("Web links open in \(URL(fileURLWithPath: webApplication).deletingPathExtension().lastPathComponent)")
                    Spacer()
                    Button("Reset") { webApplication = "" }
                        .accessibilityIdentifier("settings.linkdefault.reset.web")
                }
            }
            ForEach(schemeRows, id: \.self) { scheme in
                HStack {
                    Text("\(scheme) links open without asking")
                    Spacer()
                    Button("Reset") {
                        LinkOpen.setAlwaysScheme(scheme, allowed: false, defaults: TestPrefsOverride.defaults)
                        alwaysSchemes = TestPrefsOverride.defaults.string(forKey: LinkOpen.alwaysSchemesKey) ?? ""
                    }
                    .accessibilityIdentifier("settings.linkdefault.reset.scheme.\(scheme)")
                }
            }
            Text("Plain click uses these first, then the setting above. Option-click opens in the system default; Command-click reveals a file or opens a web link in the background.")
                .font(.caption).foregroundStyle(.secondary)
        }
        .accessibilityIdentifier("settings.linkdefaults")
    }

    private func reset(extension ext: String) {
        LinkOpen.setFileDefault(nil, forExtension: ext, defaults: TestPrefsOverride.defaults)
        fileDefaultsJSON = TestPrefsOverride.defaults.string(forKey: LinkOpen.extensionDefaultsKey) ?? ""
    }
}
