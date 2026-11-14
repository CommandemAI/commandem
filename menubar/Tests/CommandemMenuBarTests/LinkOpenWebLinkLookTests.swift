import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// LinkOpenWebLink replaces SwiftUI `Link` in the Log ("View commit") and in
/// Reviews ("GitHub"). The first version hard-coded `.buttonStyle(.link)`,
/// which is innermost and so overrode each caller's style: the Log link lost
/// its kind accent and the Reviews link lost its bordered button (audit
/// 2026-11-13). These tests render the control and a real `Link` under each
/// caller's styling through the snapshot renderer and compare the pixels.
/// Each also renders the old hard-coded style and requires it to DIFFER, so
/// the comparison is known to be able to fail.
@MainActor
final class LinkOpenWebLinkLookTests: XCTestCase {
    private let url = URL(string: "https://github.com/x/api/pull/128")!
    private var dir: URL!

    override func setUp() async throws {
        dir = FileManager.default.temporaryDirectory.appendingPathComponent("linklook-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    }

    override func tearDown() async throws {
        try? FileManager.default.removeItem(at: dir)
    }

    private func pixels(_ name: String, size: CGSize, @ViewBuilder _ view: () -> some View) throws -> Data {
        Snapshot.shot(name, into: dir.path, size: size, view)
        let data = try Data(contentsOf: dir.appendingPathComponent(name + ".png"))
        let rep = try XCTUnwrap(NSBitmapImageRep(data: data))
        return try XCTUnwrap(rep.tiffRepresentation)
    }

    /// The Log row's link: `.buttonStyle(.plain)` plus the kind accent.
    func testLogLinkLooksLikeTheLinkItReplaced() throws {
        let size = CGSize(width: 220, height: 40)
        let accent = Color.orange
        func label() -> some View {
            Label("View commit", systemImage: "arrow.up.forward.square").font(.caption2)
        }
        let reference = try pixels("log-link", size: size) {
            Link(destination: url) { label() }.buttonStyle(.plain).foregroundStyle(accent)
        }
        let ours = try pixels("log-ours", size: size) {
            LinkOpenWebLink(url: url) { label() }.buttonStyle(.plain).foregroundStyle(accent)
        }
        let hardCoded = try pixels("log-hardcoded", size: size) {
            Button {} label: { label() }.buttonStyle(.link).buttonStyle(.plain).foregroundStyle(accent)
        }
        let empty = try pixels("log-empty", size: size) { Color.clear }
        XCTAssertNotEqual(reference, empty, "the renderer must draw the link or this test proves nothing")
        XCTAssertNotEqual(reference, hardCoded, "the old hard-coded link style must be visibly different")
        XCTAssertEqual(ours, reference, "the Log link must draw exactly as SwiftUI Link did under the row's style")
    }

    /// A caller that set no style had SwiftUI Link's own look. LinkOpenWebLink
    /// applies none, so those callers now say `.buttonStyle(.link)` themselves
    /// (Discover, the provider account links, the install guides, the MCP
    /// confirmation). This compares that with a bare `Link`.
    func testUnstyledCallerKeepsTheLinkLookWithAnExplicitLinkStyle() throws {
        let size = CGSize(width: 220, height: 40)
        let reference = try pixels("bare-link", size: size) { Link("Install guide", destination: url) }
        let ours = try pixels("bare-ours", size: size) {
            LinkOpenWebLink(url: url) { Text("Install guide") }.buttonStyle(.link)
        }
        let unstyled = try pixels("bare-unstyled", size: size) { LinkOpenWebLink(url: url) { Text("Install guide") } }
        XCTAssertNotEqual(reference, unstyled, "without a style the control is a push button, visibly different")
        XCTAssertEqual(ours, reference, "an explicit link style reproduces SwiftUI Link's own look")
    }

    /// The Reviews action row: every control inherits `.bordered`, small.
    func testReviewsLinkLooksLikeTheLinkItReplaced() throws {
        let size = CGSize(width: 320, height: 48)
        func label() -> some View { Label("GitHub", systemImage: "arrow.up.forward.square") }
        func row(@ViewBuilder _ link: () -> some View) -> some View {
            HStack(spacing: 8) {
                Button {} label: { Label("Merge", systemImage: "arrow.triangle.merge") }
                Spacer()
                link()
            }
            .buttonStyle(.bordered)
            .controlSize(.small)
            .padding(8)
        }
        let reference = try pixels("reviews-link", size: size) { row { Link(destination: url) { label() } } }
        let ours = try pixels("reviews-ours", size: size) { row { LinkOpenWebLink(url: url) { label() } } }
        let hardCoded = try pixels("reviews-hardcoded", size: size) {
            row { Button {} label: { label() }.buttonStyle(.link) }
        }
        XCTAssertNotEqual(reference, hardCoded, "the old hard-coded link style must be visibly different")
        XCTAssertEqual(ours, reference, "the Reviews link must draw exactly as SwiftUI Link did in the bordered row")
    }
}
