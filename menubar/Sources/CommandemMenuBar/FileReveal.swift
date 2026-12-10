import AppKit
import Foundation

/// One place that "Reveal in Finder" goes through, so every reveal follows the
/// file-link setting (Settings > Layout, `commandem.openFilesIn`). When a
/// Pathem destination is chosen and Pathem is installed, Pathem opens a tab at
/// the location: the directory itself, or the file's folder with the file
/// selected (the `pathem://open` and `pathem://reveal` verbs). Otherwise
/// Finder, as before. Mission m-625f8d30, t-87a8ae1a.
///
/// Render-path rule: nothing here runs while a view renders. It runs when a
/// menu item is chosen. The Pathem lookup is `PathemAvailability`'s cached one.
enum FileReveal {
    enum Route: Equatable {
        case pathem(request: PathemAvailability.HandoffRequest)
        case finder(URL)
    }

    /// Pure routing. Pathem when a Pathem destination is chosen and an
    /// application URL is known; Finder in every other case (the setting is
    /// Finder or anything else, or Pathem is chosen but missing).
    static func route(target: URL, isDirectory: Bool, destination: FileLinkOpen.Destination,
                      pathemApplication: URL?) -> Route {
        guard destination == .pathemReveal || destination == .pathemPreview,
              let application = pathemApplication,
              let request = PathemAvailability.handoffRequest(
                isDirectory ? .open : .reveal, path: target.path, applicationURL: application)
        else { return .finder(target) }
        return .pathem(request: request)
    }

    /// Finder end. Inert under XCTest and snapshots, like `LinkOpen.inert`.
    nonisolated(unsafe) static var finder: (URL) -> Void = { url in
        if isRunningTests { return }
        NSWorkspace.shared.activateFileViewerSelecting([url])
    }

    private static var isRunningTests: Bool {
        NSClassFromString("XCTestCase") != nil
            || ProcessInfo.processInfo.environment["XCTestConfigurationFilePath"] != nil
    }

    /// Reveals `url` where the setting says. A failed Pathem handoff falls back to Finder.
    @MainActor
    static func reveal(_ url: URL) {
        var isDir: ObjCBool = false
        FileManager.default.fileExists(atPath: url.path, isDirectory: &isDir)
        let route = route(target: url, isDirectory: isDir.boolValue,
                          destination: FileLinkOpen.destination(),
                          pathemApplication: PathemAvailability.applicationURL)
        switch route {
        case .finder(let target):
            finder(target)
        case .pathem(let request):
            LinkOpen.system.openWith([request.url], request.applicationURL) { _ in finder(url) }
        }
    }

    @MainActor
    static func reveal(path: String, isDirectory: Bool = false) {
        reveal(URL(fileURLWithPath: path, isDirectory: isDirectory))
    }

    // MARK: Folder opens (Mission m-625f8d30)
    //
    // A chat link, file chip or "open folder" button that points at a
    // DIRECTORY used to fall into the file-link path: "Commandem tab" tried to
    // open the folder as a text file, "Default application" handed it to
    // NSWorkspace (Finder). Folders now take one route that follows the same
    // "Open file links in" setting, so a file-manager choice (Pathem, or a
    // chosen app such as Path Finder or ForkLift) also opens folders.

    enum FolderRoute: Equatable {
        case pathem(request: PathemAvailability.HandoffRequest)
        case application(URL)
        case vscode
        case finder
    }

    /// Pure routing for opening a folder. Pathem when a Pathem destination is
    /// chosen and installed; the chosen app when "Chosen application" is set and
    /// still present; VS Code when chosen; Finder for everything else.
    static func folderRoute(folder: URL, destination: FileLinkOpen.Destination,
                            pathemApplication: URL?, chosenApplication: URL?) -> FolderRoute {
        switch destination {
        case .pathemPreview, .pathemReveal:
            if let app = pathemApplication,
               let request = PathemAvailability.handoffRequest(.open, path: folder.path, applicationURL: app) {
                return .pathem(request: request)
            }
            return .finder
        case .application:
            if let app = chosenApplication { return .application(app) }
            return .finder
        case .vscode:
            return .vscode
        case .pane, .chatTab, .system:
            return .finder
        }
    }

    /// The Settings-chosen application, when it is still an installed `.app`.
    static func chosenApplication(defaults: UserDefaults = TestPrefsOverride.defaults) -> URL? {
        guard let raw = defaults.string(forKey: FileLinkOpen.applicationPathKey), !raw.isEmpty else { return nil }
        let url = URL(fileURLWithPath: raw).standardizedFileURL
        var isDir: ObjCBool = false
        guard url.pathExtension.lowercased() == "app",
              FileManager.default.fileExists(atPath: url.path, isDirectory: &isDir), isDir.boolValue
        else { return nil }
        return url
    }

    /// Finder end for a folder open (the folder itself, not its parent). Inert under tests.
    nonisolated(unsafe) static var finderOpen: (URL) -> Void = { url in
        if isRunningTests { return }
        NSWorkspace.shared.open(url)
    }

    /// Opens `folder` where the setting says. Every failure falls back to Finder.
    @MainActor
    static func openFolder(_ folder: URL) {
        let route = folderRoute(folder: folder, destination: FileLinkOpen.destination(),
                                pathemApplication: PathemAvailability.applicationURL,
                                chosenApplication: chosenApplication())
        switch route {
        case .finder:
            finderOpen(folder)
        case .pathem(let request):
            LinkOpen.system.openWith([request.url], request.applicationURL) { _ in finderOpen(folder) }
        case .application(let app):
            LinkOpen.system.openWith([folder], app) { _ in finderOpen(folder) }
        case .vscode:
            LinkOpen.system.openInEditor(folder.path) { _ in finderOpen(folder) }
        }
    }

    // MARK: Reveal labels

    /// Names where "Reveal" goes: "Pathem" when a Pathem destination is chosen
    /// and Pathem is installed, otherwise "Finder" (matches `route`).
    static func revealDestinationName(destination: FileLinkOpen.Destination, pathemInstalled: Bool) -> String {
        (destination == .pathemPreview || destination == .pathemReveal) && pathemInstalled ? "Pathem" : "Finder"
    }

    static func revealTitle(destination: FileLinkOpen.Destination, pathemInstalled: Bool) -> String {
        "Reveal in " + revealDestinationName(destination: destination, pathemInstalled: pathemInstalled)
    }

    /// Names where `openFolder` goes, for a button label ("Open in Pathem").
    static func folderDestinationName(_ route: FolderRoute) -> String {
        switch route {
        case .pathem: "Pathem"
        case .application(let app): app.deletingPathExtension().lastPathComponent
        case .vscode: "VS Code"
        case .finder: "Finder"
        }
    }

    static var folderDestinationName: String {
        folderDestinationName(folderRoute(folder: URL(fileURLWithPath: "/"), destination: FileLinkOpen.destination(),
                                          pathemApplication: PathemAvailability.applicationURL,
                                          chosenApplication: chosenApplication()))
    }

    /// The live label for a reveal button or menu row.
    static var revealTitle: String {
        revealTitle(destination: FileLinkOpen.destination(), pathemInstalled: PathemAvailability.isInstalled)
    }
}
