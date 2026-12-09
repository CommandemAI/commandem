import XCTest
@testable import CommandemMenuBar

/// Mission m-625f8d30 t-87a8ae1a: every "Reveal in Finder" site follows the
/// file-link setting through one helper. Pure routing; nothing is launched.
final class FileRevealRoutingTests: XCTestCase {
    /// Static guard: the Finder call lives only in the helper.
    func testOnlyTheHelperCallsActivateFileViewerSelecting() throws {
        let sources = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar")
        let files = try FileManager.default.contentsOfDirectory(atPath: sources.path).filter { $0.hasSuffix(".swift") }
        XCTAssertGreaterThan(files.count, 100, "the guard must see the app sources")
        var offenders: [String] = []
        for name in files where name != "FileReveal.swift" {
            let text = try String(contentsOf: sources.appendingPathComponent(name), encoding: .utf8)
            if text.contains("activateFileViewerSelecting") { offenders.append(name) }
        }
        XCTAssertEqual(offenders, [], "route these through FileReveal.reveal")
    }

    private let pathemApp = URL(fileURLWithPath: "/Applications/Pathem.app")
    private let folder = URL(fileURLWithPath: "/Users/example/project/src")
    private let file = URL(fileURLWithPath: "/Users/example/project/src/main.swift")

    private func pathemRequest(_ route: FileReveal.Route) -> PathemAvailability.HandoffRequest? {
        if case .pathem(let request) = route { return request }
        return nil
    }

    /// Pathem chosen and installed: a file is revealed in its folder, a directory is opened.
    func testPathemChosenAndInstalledRoutesToPathem() throws {
        for destination in [FileLinkOpen.Destination.pathemReveal, .pathemPreview] {
            let fileRoute = FileReveal.route(target: file, isDirectory: false, destination: destination,
                                             pathemApplication: pathemApp)
            let fileRequest = try XCTUnwrap(pathemRequest(fileRoute), "\(destination)")
            XCTAssertEqual(fileRequest.url.absoluteString, "pathem://reveal?path=/Users/example/project/src/main.swift")
            XCTAssertEqual(fileRequest.applicationURL, pathemApp)
            let dirRoute = FileReveal.route(target: folder, isDirectory: true, destination: destination,
                                            pathemApplication: pathemApp)
            XCTAssertEqual(try XCTUnwrap(pathemRequest(dirRoute)).url.absoluteString,
                           "pathem://open?path=/Users/example/project/src")
        }
    }

    /// Pathem chosen but not installed: Finder, never a dead end.
    func testPathemChosenButMissingFallsBackToFinder() {
        XCTAssertEqual(FileReveal.route(target: file, isDirectory: false, destination: .pathemReveal,
                                        pathemApplication: nil), .finder(file))
        XCTAssertEqual(FileReveal.route(target: folder, isDirectory: true, destination: .pathemPreview,
                                        pathemApplication: nil), .finder(folder))
    }

    /// Any other setting: Finder, even when Pathem is installed.
    func testOtherSettingsStayOnFinderEvenWithPathemInstalled() {
        for destination in FileLinkOpen.Destination.allCases
        where destination != .pathemReveal && destination != .pathemPreview {
            XCTAssertEqual(FileReveal.route(target: file, isDirectory: false, destination: destination,
                                            pathemApplication: pathemApp), .finder(file), "\(destination)")
        }
    }

    /// Spaces and reserved characters stay path data.
    func testPathWithSpacesAndReservedCharactersSurvives() throws {
        let odd = URL(fileURLWithPath: "/Users/example/a b/c?d&e#f.txt")
        let route = FileReveal.route(target: odd, isDirectory: false, destination: .pathemReveal, pathemApplication: pathemApp)
        let components = try XCTUnwrap(URLComponents(url: try XCTUnwrap(pathemRequest(route)).url, resolvingAgainstBaseURL: false))
        XCTAssertEqual(components.queryItems?.first { $0.name == "path" }?.value, odd.path)
    }
}
