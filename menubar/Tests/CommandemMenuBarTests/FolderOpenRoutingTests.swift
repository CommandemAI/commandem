import XCTest
@testable import CommandemMenuBar

/// Mission m-625f8d30: a folder opened from chat or any surface follows the
/// "Open file links in" setting through one route. Pure routing; nothing launches.
final class FolderOpenRoutingTests: XCTestCase {
    private let pathem = URL(fileURLWithPath: "/Applications/Pathem.app")
    private let forklift = URL(fileURLWithPath: "/Applications/ForkLift.app")
    private let folder = URL(fileURLWithPath: "/Users/example/project/src", isDirectory: true)

    private func route(_ d: FileLinkOpen.Destination, pathem: URL? = nil, app: URL? = nil) -> FileReveal.FolderRoute {
        FileReveal.folderRoute(folder: folder, destination: d, pathemApplication: pathem, chosenApplication: app)
    }

    func testPathemChosenAndInstalledOpensTheFolderInPathem() throws {
        for d in [FileLinkOpen.Destination.pathemPreview, .pathemReveal] {
            guard case .pathem(let request) = route(d, pathem: pathem) else { return XCTFail("\(d)") }
            XCTAssertEqual(request.url.absoluteString, "pathem://open?path=/Users/example/project/src")
            XCTAssertEqual(request.applicationURL, pathem)
        }
    }

    func testPathemChosenButMissingFallsBackToFinder() {
        XCTAssertEqual(route(.pathemReveal), .finder)
    }

    func testChosenApplicationOpensTheFolder() {
        XCTAssertEqual(route(.application, pathem: pathem, app: forklift), .application(forklift))
        XCTAssertEqual(route(.application, pathem: pathem, app: nil), .finder, "a missing app is not a dead end")
    }

    func testVSCodeOpensTheFolder() {
        XCTAssertEqual(route(.vscode, pathem: pathem), .vscode)
    }

    func testEverythingElseIsFinder() {
        for d in [FileLinkOpen.Destination.pane, .chatTab, .system] {
            XCTAssertEqual(route(d, pathem: pathem, app: forklift), .finder, "\(d)")
        }
    }

    func testRevealLabelNamesTheDestination() {
        XCTAssertEqual(FileReveal.revealTitle(destination: .pathemReveal, pathemInstalled: true), "Reveal in Pathem")
        XCTAssertEqual(FileReveal.revealTitle(destination: .pathemPreview, pathemInstalled: false), "Reveal in Finder")
        XCTAssertEqual(FileReveal.revealTitle(destination: .chatTab, pathemInstalled: true), "Reveal in Finder")
        XCTAssertEqual(FileReveal.folderDestinationName(.application(forklift)), "ForkLift")
    }

    /// Static guard: no surface opens a folder through NSWorkspace directly.
    func testChatFolderLinksTakeTheFolderRoute() throws {
        let src = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("Sources/CommandemMenuBar")
        let link = try String(contentsOf: src.appendingPathComponent("FileLinkOpen.swift"), encoding: .utf8)
        XCTAssertTrue(link.contains("FileReveal.openFolder("), "chat folder links must use the folder route")
        let sheet = try String(contentsOf: src.appendingPathComponent("ProjectPropertiesSheet.swift"), encoding: .utf8)
        XCTAssertFalse(sheet.contains("NSWorkspace.shared.open(URL(fileURLWithPath: project.workingDir"))
    }
}
