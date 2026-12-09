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
}
