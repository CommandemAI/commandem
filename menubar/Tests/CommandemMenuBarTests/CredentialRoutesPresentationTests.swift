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

    func testEveryReasonCodeHasItsOwnUserMessageWithoutEmDashes() {
        let fallback = CredentialRoutePresentation.accessMessage(status: "denied", reason: "unknown_code", ok: false)
        var seen = Set<String>()
        for reason in ["project_not_granted", "agent_not_granted", "grant_expired", "grant_changed", "presence_required_unattended",
                       "presence_denied", "presence_helper_missing", "presence_helper_unavailable", "missing_cli", "reader_timeout", "reader_refused_or_locked",
                       "empty_response", "oversized_response", "receipt_write_failed"] {
            let message = CredentialRoutePresentation.accessMessage(status: "denied", reason: reason, ok: false)
            XCTAssertNotEqual(message, fallback, reason)
            XCTAssertFalse(message.contains("\u{2014}"), reason)
            XCTAssertTrue(seen.insert(message).inserted, "duplicate message for \(reason)")
        }
    }

    func testGrantArgumentsCarryAgentsExpiryAndPresence() {
        XCTAssertEqual(CredentialRoutePresentation.arguments("grant", name: "fixture", project: "P", agents: ["claude", "codex"], span: "1h"),
                       ["provider", "credential-grant", "fixture", "--for-project", "P", "--agent", "claude", "--agent", "codex", "--for", "1h", "--json"])
        XCTAssertEqual(CredentialRoutePresentation.arguments("check", name: "fixture", project: "P", agents: ["codex", "claude"]),
                       ["provider", "credential-check", "fixture", "--for-project", "P", "--agent", "codex", "--json"])
        XCTAssertEqual(CredentialRoutePresentation.arguments("revoke", name: "fixture", project: "P", agents: ["claude"], span: "1h"),
                       ["provider", "credential-revoke", "fixture", "--for-project", "P", "--json"])
        XCTAssertEqual(CredentialRoutePresentation.arguments("add", name: "fixture", reference: "keychain:a", presenceRequired: true),
                       ["provider", "credential-add", "fixture", "--credential-ref", "keychain:a", "--presence", "required", "--json"])
        XCTAssertEqual(CredentialRoutePresentation.arguments("audit"), ["provider", "credential-audit", "--since", "7d", "--json"])
    }

    func testInventoryDecodesAdditiveFieldsAndStillDecodesLegacyGrants() throws {
        let json = #"[{"name":"a","reference":"keychain:x","presence":"required","grants":[{"project":"P","root":"/r","agents":["claude"],"expires_at":"2026-11-19T13:00:00Z"},{"project":"Q","root":"/q"}]}]"#
        let routes = try JSONDecoder().decode([CredentialRoutePresentation].self, from: Data(json.utf8))
        XCTAssertEqual(routes[0].grants[0].agents, ["claude"])
        XCTAssertNil(routes[0].grants[1].agents)
        let text = CredentialRoutesDocument.text(routes: routes, available: true)
        XCTAssertTrue(text.contains("Touch ID on every read"))
        XCTAssertTrue(text.contains("for claude, expires 2026-11-19T13:00:00Z"))
        XCTAssertTrue(text.contains("for any agent"))
    }

    func testActivityTextIsOneDocumentNewestFirstAndCapped() {
        XCTAssertTrue(CredentialActivityDocument.text(reads: [], available: true).hasPrefix("No credential reads"))
        XCTAssertTrue(CredentialActivityDocument.text(reads: [], available: false).hasPrefix("Activity unavailable"))
        let reads = (0..<250).map { CredentialRoutePresentation.Read(at: "t\($0)", name: "n", project: "P", agent: $0 == 249 ? "" : "claude", outcome: "resolved", reason: "access_resolved") }
        let text = CredentialActivityDocument.text(reads: reads, available: true)
        XCTAssertTrue(text.hasPrefix("Showing the newest 200 of 250 reads."))
        XCTAssertEqual(text.split(separator: "\n").count, 201)
        XCTAssertTrue(text.contains("t249  n  project P  agent owner"))
        XCTAssertFalse(text.contains("t49  "))
    }

    @MainActor func testActivityDocumentFixtureRender() throws {
        let reads = [CredentialRoutePresentation.Read(at: "2026-11-19T12:00:00Z", name: "build-key", project: "Fixture", agent: "claude", outcome: "resolved", reason: "access_resolved"),
                     CredentialRoutePresentation.Read(at: "2026-11-19T12:05:00Z", name: "build-key", project: "Fixture", agent: "gemini", outcome: "denied", reason: "agent_not_granted"),
                     CredentialRoutePresentation.Read(at: "2026-11-19T12:09:00Z", name: "deploy-key", project: "Fixture", agent: "codex", outcome: "denied", reason: "presence_required_unattended")]
        let host = NSHostingView(rootView: CredentialActivityDocument(reads: reads).frame(width: 760, height: 200).background(Color(nsColor: .windowBackgroundColor)))
        host.frame = NSRect(x: 0, y: 0, width: 760, height: 200)
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 760, height: 200), styleMask: [.borderless], backing: .buffered, defer: false)
        window.contentView = host; window.setIsVisible(true)
        defer { window.orderOut(nil); window.contentView = nil }
        RunLoop.current.run(until: Date().addingTimeInterval(0.8)); host.layoutSubtreeIfNeeded()
        let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds)); host.cacheDisplay(in: host.bounds, to: bitmap)
        let png = try XCTUnwrap(bitmap.representation(using: .png, properties: [:])); XCTAssertGreaterThan(png.count, 4000)
        if let root = ProcessInfo.processInfo.environment["COMMANDEM_POST_TALK_RENDER_DIR"] { try png.write(to: URL(fileURLWithPath: root).appendingPathComponent("credential-activity.png")) }
    }

    func testPresenceOptionIsOfferedOnlyWhenTheHelperSelfCheckPassed() {
        XCTAssertEqual(CredentialRoutePresentation.arguments("capabilities"), ["provider", "credential-capabilities", "--json"])
        XCTAssertTrue(CredentialRoutePresentation.presenceOffered(#"{"presence":{"available":true,"reason":""}}"#))
        XCTAssertFalse(CredentialRoutePresentation.presenceOffered(#"{"presence":{"available":false,"reason":"presence_helper_unavailable"}}"#))
        XCTAssertFalse(CredentialRoutePresentation.presenceOffered("not json"))
        XCTAssertFalse(CredentialRoutePresentation.presenceOffered(nil))
    }
}
