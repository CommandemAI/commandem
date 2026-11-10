import XCTest
import SwiftUI
import AppKit
@testable import CommandemMenuBar
final class CredentialRoutesPresentationTests: XCTestCase {
    func testCredentialsHasItsOwnAppRoute() {
        XCTAssertEqual(WorkPane.forCommand("credentials")?.title, "Credentials")
    }

    func testArgumentsRequestReferencesAndOneExactProjectOnly() {
        XCTAssertEqual(CredentialRoutePresentation.arguments("list"), ["provider", "credential-list", "--json"])
        XCTAssertEqual(CredentialRoutePresentation.arguments("grant", name: "fixture", project: "A B"), ["provider", "credential-grant", "fixture", "--for-project", "A B", "--json"])
        XCTAssertEqual(CredentialRoutePresentation.arguments("add", name: "fixture", reference: "op://vault/item/password"), ["provider", "credential-add", "fixture", "--credential-ref", "op://vault/item/password", "--json"])
    }
    @MainActor func testReferenceOnlyDocumentFixtureRender() throws {
        let routes = [CredentialRoutePresentation(name: "build-key", reference: "keychain:fixture-account", grants: [.init(project: "Fixture", root: "/fixture/project")]),
                      CredentialRoutePresentation(name: "deploy-key", reference: "op://fixture-vault/deploy/password", grants: [])]
        let host = NSHostingView(rootView: CredentialRoutesDocument(routes: routes).frame(width: 700, height: 420).background(Color(nsColor: .windowBackgroundColor)))
        host.frame = NSRect(x: 0, y: 0, width: 700, height: 420)
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 700, height: 420), styleMask: [.borderless], backing: .buffered, defer: false)
        window.contentView = host; window.setIsVisible(true)
        defer { window.orderOut(nil); window.contentView = nil }
        RunLoop.current.run(until: Date().addingTimeInterval(0.8)); host.layoutSubtreeIfNeeded()
        let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds)); host.cacheDisplay(in: host.bounds, to: bitmap)
        let png = try XCTUnwrap(bitmap.representation(using: .png, properties: [:])); XCTAssertGreaterThan(png.count, 4000)
        if let root = ProcessInfo.processInfo.environment["COMMANDEM_POST_TALK_RENDER_DIR"] { try png.write(to: URL(fileURLWithPath: root).appendingPathComponent("unit5-credential-references.png")) }
    }

    func testExitAndUnknownStatusCannotImplyResolvedAccess() {
        XCTAssertTrue(CredentialRoutePresentation.accessMessage(status: "resolved", reason: "access_resolved", ok: true).hasPrefix("Access resolved"))
        for status in ["resolved", "future", "verified", ""] {
            XCTAssertFalse(CredentialRoutePresentation.accessMessage(status: status, reason: nil, ok: false).hasPrefix("Access resolved"))
        }
        XCTAssertTrue(CredentialRoutePresentation.accessMessage(status: "unavailable", reason: "missing_cli", ok: false).contains("CLI is missing"))
    }
    @MainActor func testFullPaneUnavailableFixtureRender() throws {
        let model = CommandemModel(); model.commandemPath = nil
        let host = NSHostingView(rootView: CredentialRoutesPane(model: model).frame(width: 700, height: 520).background(Color(nsColor: .windowBackgroundColor)))
        host.frame = NSRect(x: 0, y: 0, width: 700, height: 520)
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 700, height: 520), styleMask: [.borderless], backing: .buffered, defer: false)
        window.contentView = host; window.setIsVisible(true)
        defer { window.orderOut(nil); window.contentView = nil }
        RunLoop.current.run(until: Date().addingTimeInterval(0.8)); host.layoutSubtreeIfNeeded()
        let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds)); host.cacheDisplay(in: host.bounds, to: bitmap)
        let png = try XCTUnwrap(bitmap.representation(using: .png, properties: [:])); XCTAssertGreaterThan(png.count, 4000)
        if let root = ProcessInfo.processInfo.environment["COMMANDEM_POST_TALK_RENDER_DIR"] { try png.write(to: URL(fileURLWithPath: root).appendingPathComponent("unit5-credentials-pane.png")) }
        XCTAssertNil(model.commandemPath)
    }

    func testFailedInventoryDoesNotClaimThereAreNoReferences() {
        XCTAssertTrue(CredentialRoutesDocument.text(routes: [], available: true).hasPrefix("No credential references"))
        XCTAssertTrue(CredentialRoutesDocument.text(routes: [], available: false).hasPrefix("Credential inventory unavailable"))
        XCTAssertFalse(CredentialRoutesDocument.text(routes: [], available: false).contains("No credential references saved"))
    }

    func testIntroCopyDoesNotClaimGrantsEnforceAccess() {
        let copy = CredentialRoutesPane.introCopy
        XCTAssertTrue(copy.contains("not enforced yet"))
        XCTAssertFalse(copy.contains("grant an exact project, then check"))
    }
}
