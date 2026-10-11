import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Confirms the private creation context and exposed wizard footer only.
/// Hosted SwiftUI scroll content is not qualified by this instrument, so no
/// starter action or hidden-scroll-content claim belongs to these tests.
@MainActor
final class GuidedPrivateCreationFooterTests: XCTestCase {
    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: frameRect.size)
        }
    }

    private func settle(_ host: NSView) {
        for _ in 0..<3 {
            host.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.05))
        }
    }

    private func objects(_ host: NSView) throws -> [NSObject] {
        var pending: [Any] = [host]
        var seen = Set<ObjectIdentifier>()
        var found: [NSObject] = []
        while !pending.isEmpty {
            guard let object = pending.removeFirst() as? NSObject,
                  seen.insert(ObjectIdentifier(object)).inserted else { continue }
            guard seen.count <= 2000 else {
                throw NSError(domain: "GuidedPrivateCreationFixture", code: 1,
                              userInfo: [NSLocalizedDescriptionKey: "hosted accessibility tree exceeded its bound"])
            }
            found.append(object)
            if let accessible = object as? any NSAccessibilityProtocol {
                pending += accessible.accessibilityChildren() ?? []
                pending += accessible.accessibilityContents() ?? []
                pending += accessible.accessibilityChildrenInNavigationOrder() ?? []
            } else {
                pending += (object as AnyObject).accessibilityChildren?() ?? []
            }
            pending += object.accessibilityAttributeValue(.children) as? [Any] ?? []
            if let view = object as? NSView { pending += view.subviews }
        }
        return found
    }

    private func label(_ object: NSObject) -> String? {
        if let accessible = object as? any NSAccessibilityProtocol {
            if let text = accessible.accessibilityLabel(), !text.isEmpty { return text }
            if let text = accessible.accessibilityTitle(), !text.isEmpty { return text }
        }
        let dynamic: AnyObject = object
        for text in [dynamic.accessibilityLabel?(), dynamic.accessibilityTitle?(),
                     object.accessibilityAttributeValue(.description) as? String,
                     object.accessibilityAttributeValue(.title) as? String] {
            if let text, !text.isEmpty { return text }
        }
        return nil
    }

    private func role(_ object: NSObject) -> NSAccessibility.Role? {
        if let accessible = object as? any NSAccessibilityProtocol {
            return accessible.accessibilityRole()
        }
        return (object as AnyObject).accessibilityRole?()
    }

    private func enabled(_ object: NSObject) -> Bool? {
        if let accessible = object as? any NSAccessibilityProtocol {
            return accessible.isAccessibilityEnabled()
        }
        return (object as AnyObject).isAccessibilityEnabled?()
            ?? (object.accessibilityAttributeValue(.enabled) as? NSNumber)?.boolValue
    }

    private func uniqueLabel(_ text: String, in host: NSView) throws -> NSObject {
        let matches = try objects(host).filter { label($0) == text }
        XCTAssertEqual(matches.count, 1, "exact hosted label must be unique")
        return try XCTUnwrap(matches.first, text)
    }

    private func next(in host: NSView) throws -> NSObject {
        let matches = try objects(host).filter { role($0) == .button && label($0) == "Next" }
        XCTAssertEqual(matches.count, 1, "the actual footer Next must be unique")
        return try XCTUnwrap(matches.first, "Next")
    }

    private func capture(_ host: NSView, name: String) throws {
        guard let directory = ProcessInfo.processInfo.environment["COMMANDEM_GUIDED_CAPTURE_DIR"] else { return }
        let image = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
        host.cacheDisplay(in: host.bounds, to: image)
        try XCTUnwrap(image.representation(using: .png, properties: [:]))
            .write(to: URL(fileURLWithPath: directory).appendingPathComponent(name + ".png"))
    }

    private func withGallery(privateDirectory: String? = nil, fixtureStep: GuidedNewView.Step = .type,
                             fixtureSelection: String? = nil, fixtureFinished: Bool = false,
                             _ body: (NSView) throws -> Void) throws {
        _ = NSApplication.shared
        let model = CommandemModel(
            notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
            synchronizeManifestPreferences: false,
            manifestMirrorSync: { _ in XCTFail("private fixture must not mirror owner preferences") })
        model.commandemPath = "/usr/bin/false"
        // Mount only the private branch, so this production view cannot
        // consult its normal parent preference.
        let ownedParent = URL(fileURLWithPath: "/private/tmp", isDirectory: true)
            .appendingPathComponent("guided-host-parent-" + UUID().uuidString)
        if privateDirectory == nil {
            try FileManager.default.createDirectory(at: ownedParent, withIntermediateDirectories: true)
        }
        defer { if privateDirectory == nil { try? FileManager.default.removeItem(at: ownedParent) } }
        let host = NSHostingView(rootView: GuidedNewView(model: model, fixtureBlueprints: [
            GuidedBlueprint(name: "workspace-documents", description: "A documents workspace."),
            GuidedBlueprint(name: "workspace-blank", description: "An empty workspace."),
        ], fixtureStep: fixtureStep, fixtureSelection: fixtureSelection,
                                    fixtureName: "private-notes", fixtureFinished: fixtureFinished,
                                    privateDemoParentDirectory: privateDirectory ?? ownedParent.path)
            .environment(\.accessibilityEnabled, true)
            .environment(\.colorScheme, .dark)
            .background(Color(nsColor: .windowBackgroundColor)))
        host.frame = NSRect(x: 0, y: 0, width: 720, height: 640)
        let window = OffscreenWindow(contentRect: NSRect(x: -10000, y: -10000, width: 720, height: 640),
                                     styleMask: [.titled], backing: .buffered, defer: false)
        window.appearance = NSAppearance(named: .darkAqua)
        window.isReleasedWhenClosed = false
        window.contentView = host
        window.setIsVisible(true)
        defer { window.contentView = nil; window.close() }
        XCTAssertEqual(window.frame.origin, NSPoint(x: -10000, y: -10000))
        XCTAssertFalse(window.canBecomeKey)
        XCTAssertFalse(window.canBecomeMain)
        settle(host)
        try body(host)
    }

    func testMissingPrivateParentDisablesActualFooterNext() throws {
        let missing = URL(fileURLWithPath: "/private/tmp", isDirectory: true)
            .appendingPathComponent("guided-missing-" + UUID().uuidString).path
        XCTAssertFalse(FileManager.default.fileExists(atPath: missing))
        try withGallery(privateDirectory: missing, fixtureStep: .describe,
                        fixtureSelection: "workspace-documents") { host in
            XCTAssertEqual(enabled(try next(in: host)), false)
            try capture(host, name: "guided-private-missing-parent")
        }
    }

    func testExistingPhysicalPrivateParentEnablesSameFooterNext() throws {
        try withGallery(fixtureStep: .describe, fixtureSelection: "workspace-documents") { host in
            XCTAssertEqual(enabled(try next(in: host)), true,
                           "same footer getter must discriminate a valid physical parent")
            try capture(host, name: "guided-private-valid-parent")
        }
    }

    func testPhysicalStagingParentEnablesNextAndPublicAliasDisablesIt() throws {
        let parent = URL(fileURLWithPath: "/private/tmp", isDirectory: true)
            .appendingPathComponent("guided-staging-parent-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: parent, withIntermediateDirectories: false)
        defer { try? FileManager.default.removeItem(at: parent) }
        try withGallery(privateDirectory: parent.path, fixtureStep: .describe,
                        fixtureSelection: "workspace-documents") { host in
            XCTAssertEqual(enabled(try next(in: host)), true)
        }
        let alias = parent.path.replacingOccurrences(of: "/private/tmp/", with: "/tmp/")
        try withGallery(privateDirectory: alias, fixtureStep: .describe,
                        fixtureSelection: "workspace-documents") { host in
            XCTAssertEqual(enabled(try next(in: host)), false)
        }
    }

    func testPrivateCompletionExposesOnlyDoneInFooter() throws {
        try withGallery(fixtureStep: .review, fixtureSelection: "workspace-documents",
                        fixtureFinished: true) { host in
            XCTAssertEqual(enabled(try uniqueLabel("Done", in: host)), true)
            // These normal navigation actions are in the ordinary footer,
            // outside ScrollView. An absent scroll subtree is not their proof.
            let buttons = try objects(host).filter { role($0) == .button }
            XCTAssertEqual(buttons.compactMap { label($0) }, ["Done"])
            print("GUIDED_PRIVATE_FOOTER_RECEIPT buttons=Done enabled=true")
            try capture(host, name: "guided-private-completion")
        }
    }
}

final class GuidedPrivateCreationContextTests: XCTestCase {
    private func withParent(_ body: (URL) throws -> Void) throws {
        let parent = URL(fileURLWithPath: "/private/tmp", isDirectory: true)
            .appendingPathComponent("guided-context-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: parent, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: parent) }
        try body(parent)
    }

    func testExistingPhysicalParentAllowsOnlyWorkspaceStarters() throws {
        try withParent { parent in
            let context = GuidedPrivateCreationContext(directory: parent.path)
            XCTAssertTrue(context.parentIsValid)
            for name in GuidedBlueprint.workspaceNames { XCTAssertTrue(context.allows(blueprint: name)) }
            for name in ["app-api", "site-landing", "workspace-documents-extra", ""] {
                XCTAssertFalse(context.allows(blueprint: name))
            }
            XCTAssertFalse(context.allows(blueprint: nil))
        }
    }

    func testMissingFileRelativeAndNoncanonicalParentsRefuse() throws {
        try withParent { parent in
            let file = parent.appendingPathComponent("not-a-directory")
            try Data("fixture".utf8).write(to: file)
            for directory in [parent.appendingPathComponent("missing").path, file.path, "relative-parent", "/",
                              parent.path + "/../" + parent.lastPathComponent, parent.path + "\0"] {
                let context = GuidedPrivateCreationContext(directory: directory)
                XCTAssertFalse(context.parentIsValid)
                XCTAssertFalse(context.allows(blueprint: "workspace-documents"))
            }
            XCTAssertEqual(try Data(contentsOf: file), Data("fixture".utf8))
        }
    }

    func testSymlinkParentRefusesInsteadOfFollowingAnotherDirectory() throws {
        try withParent { parent in
            let real = parent.appendingPathComponent("real")
            try FileManager.default.createDirectory(at: real, withIntermediateDirectories: false)
            let link = parent.appendingPathComponent("link")
            try FileManager.default.createSymbolicLink(at: link, withDestinationURL: real)
            let context = GuidedPrivateCreationContext(directory: link.path)
            XCTAssertFalse(context.parentIsValid)
            XCTAssertFalse(context.allows(blueprint: "workspace-documents"))
        }
    }
}
