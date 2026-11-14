import AppKit
import XCTest
@testable import CommandemMenuBar

/// Added before product changes: existing APIs only, and no Finder, pasteboard,
/// chooser, launchable-file open, or editor operation is invoked.
final class LinkOpenBaselineSafetyTests: XCTestCase {
    private func source(_ name: String) throws -> String {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
        return try String(contentsOf: root.appendingPathComponent("Sources/CommandemMenuBar/" + name), encoding: .utf8)
    }
    func testFixtureReadsRealLinkOwnerSources() throws {
        XCTAssertTrue(try source("LinkOpen.swift").contains("enum LinkOpen"))
        XCTAssertTrue(try source("FileLinkOpen.swift").contains("enum FileLinkOpen"))
        XCTAssertTrue(try source("CommandemFiles.swift").contains("MarkdownText(text:"))
    }
    func testExternalFileEffectsAreInsideTheInertSystemSeam() throws {
        let text = try source("FileLinkOpen.swift")
        for token in ["NSWorkspace.shared.open(", "activateFileViewerSelecting", "openFileInVSCode("] {
            XCTAssertFalse(text.contains(token), "FileLinkOpen bypasses inert seam: " + token)
        }
        let link = try source("LinkOpen.swift")
        let begin = try XCTUnwrap(link.range(of: "// MARK: live system begin"), "effectful calls need one explicit live boundary")
        let end = try XCTUnwrap(link.range(of: "// MARK: live system end"))
        let outside = String(link[..<begin.lowerBound]) + String(link[end.upperBound...])
        for token in ["NSPasteboard.general", "NSOpenPanel(", "runModal(", "activateFileViewerSelecting", "NSWorkspace.shared.open(", "openFileInVSCode("] {
            XCTAssertFalse(outside.contains(token), "LinkOpen bypasses inert seam: " + token)
        }
    }
    @MainActor
    func testStringTypedBlockedClickIsConsumedWithoutAnExternalOpen() {
        let prior = LinkOpen.system
        var opened = 0
        var refusals: [String] = []
        LinkOpen.system = LinkOpen.System(open: { _, _, _, _ in opened += 1 }, handler: { _ in nil },
                                          ask: { _ in .cancel }, notice: { refusals.append($0) })
        defer { LinkOpen.system = prior }
        let coordinator = DecoratedDocView.Coordinator()
        let tv = NSTextView()
        let url = URL(string: "javascript:alert(1)")!
        XCTAssertTrue(coordinator.textView(tv, clickedOnLink: url, at: 0), "URL-typed blocked opposite stays consumed")
        XCTAssertEqual(opened, 0)
        XCTAssertEqual(refusals.count, 1)
        XCTAssertTrue(coordinator.textView(tv, clickedOnLink: url.absoluteString, at: 0), "String-typed blocked link must not fall through to AppKit")
        XCTAssertEqual(opened, 0)
        XCTAssertEqual(refusals.count, 2)
    }
    func testFilePreviewsAddRoutingWithoutChangingTheirDocumentRoots() throws {
        let previews = [
            ("CommandemFiles.swift", "baseURL: URL(fileURLWithPath: \"\\(workingDir)/\\(node.relativePath)\").deletingLastPathComponent()"),
            ("SidebarFileBrowser.swift", "baseURL: URL(fileURLWithPath: fullPath).deletingLastPathComponent()"),
        ]
        for (name, baseURL) in previews {
            let text = try source(name)
            XCTAssertTrue(text.contains(baseURL), name + " must keep its actual preview document's directory")
            XCTAssertTrue(text.contains(".linkOpenRouted("), name + " has unguarded Markdown links")
        }
        let policy = try source("FileLinkOpen.swift")
        XCTAssertTrue(policy.contains("model.projects.first(where: { $0.name == project })?.workingDir"),
                      "relative file links resolve from the clicked project's actual root")
        XCTAssertTrue(policy.contains("absPath = URL(fileURLWithPath: absPath).standardizedFileURL.path"))
        XCTAssertEqual(FileLinkOpen.relativePath("/owned/project/docs/readme.md", under: "/owned/project"), "docs/readme.md")
        XCTAssertNil(FileLinkOpen.relativePath("/owned/project-elsewhere/readme.md", under: "/owned/project"))
        XCTAssertNil(FileLinkOpen.relativePath("/owned/project/../outside.md", under: "/owned/project"))
    }
    func testDesignContractAndLogButtonsUseTheSharedOpenPolicy() throws {
        XCTAssertTrue(try source("RoadmapView.swift").contains("FileLinkOpen.open(absPath: path, project: project, model: model"), "design file bypasses FileLinkOpen")
        XCTAssertFalse(try source("AutomationsView.swift").contains("NSWorkspace.shared.open("), "contract button bypasses LinkOpen")
        XCTAssertFalse(try source("UpdateBanner.swift").contains("NSWorkspace.shared.open("), "log button bypasses LinkOpen")
    }
    func testBothTranscriptDelegatesNormalizeStringLinksBeforeDispatch() throws {
        func body(_ text: String, matching pattern: String) throws -> String {
            let expression = try NSRegularExpression(pattern: pattern)
            let range = try XCTUnwrap(expression.firstMatch(in: text,
                range: NSRange(text.startIndex..., in: text))?.range)
            let signature = try XCTUnwrap(Range(range, in: text))
            let open = text.index(before: signature.upperBound)
            var depth = 0
            for index in text[open...].indices {
                if text[index] == "{" { depth += 1 }
                else if text[index] == "}" {
                    depth -= 1
                    if depth == 0 { return String(text[open...index]) }
                }
            }
            XCTFail("The real link owner has no complete function body")
            return ""
        }
        let delegate = #"func\s+textView\s*\([^)]*clickedOnLink\s+\w+\s*:\s*Any[^)]*\)[^{]*\{"#
        let appKit = try body(source("AppKitTranscript.swift"), matching: delegate)
        XCTAssertTrue(appKit.contains("guard let url = LinkOpen.clickedURL(link)"),
                      "AppKitTranscript.swift declines String links")
        let document = try body(source("ChatTranscriptDoc.swift"), matching: delegate)
        XCTAssertTrue(document.contains("return TranscriptLinkRouter.clicked(link, sinks: linkSinks)"),
                      "the settled delegate must forward the original Any link to the shared normalizer")
        let shared = try body(source("TranscriptLinkRouter.swift"),
            matching: #"static func clicked\([^)]*\)[^{]*\{"#)
        XCTAssertTrue(shared.contains("guard let url = LinkOpen.clickedURL(link) else { return true }"),
                      "the actual shared body must normalize String links and consume invalid values")
        XCTAssertFalse(shared.contains("return false"), "shared refusals must not leak back to AppKit")
        XCTAssertTrue(shared.contains("return activate(url, openPath: sinks.openPath, flash: sinks.flash)"),
                      "normalized links must reach the shared policy after document actions")
    }
}
