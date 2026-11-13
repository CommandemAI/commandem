import AppKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Baseline-existing interfaces only. A finite fake CLI returns one readable
/// project plus a named bad manifest. Before treatment: healthy must pass,
/// direct partial loader must lose the good card, and mounted Plan must lack
/// the bad-project note. No app activation, provider, capture or installed CLI.
@MainActor
final class RoadmapPartialReadBaselineTests: XCTestCase {
    private typealias Board = CommandemRoadmapBoard
    private let cardID = "Healthy\tm-11111111"
    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
    }

    private func withCLI(partial: Bool, _ body: (URL) async throws -> Void) async throws {
        let root = URL(fileURLWithPath: "/private/var/tmp/roadmap-partial-" + UUID().uuidString,
                       isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        defer { try? FileManager.default.removeItem(at: root) }
        let cli = root.appendingPathComponent("commandem-fixture")
        let source = #"""
        #!/bin/sh
        base_dir=${0%/*}
        printf '%s\n' "$*" >> "$base_dir/calls"
        card='{"project":"Healthy","working_dir":"/fixture/healthy","id":"m-11111111","index":1,"title":"Keep this good card","status":"now"}'
        errors='ERRORS'
        case "$*" in
          'roadmap --help') printf '%s\n' '      --partial-ok   Return readable projects with source_errors' ;;
          'roadmap --board --json'|'roadmap --board --json --partial-ok')
            printf '{"missions":[%s],"campaigns":[],"source_errors":%s}\n' "$card" "$errors"
            if [ "$errors" != '{}' ] && [ "$*" = 'roadmap --board --json' ]; then exit 1; fi
            ;;
          'plan --json')
            printf '{"missions":[%s],"campaigns":[],"committed":[],"needs_you":[],"source_ms":{},"source_errors":{}}\n' "$card"
            ;;
          *) printf '%s\n' 'unexpected fixture arguments' >&2; exit 91 ;;
        esac
        """#.replacingOccurrences(of: "ERRORS", with: partial ? #"{"Broken":"invalid manifest"}"# : "{}")
        try Data(source.utf8).write(to: cli)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: cli.path)
        try await body(cli)
    }

    private final class Witness {
        let installed = XCTestExpectation(description: "existing Plan refresh installed")
        var refresh: (@MainActor () async -> Void)?
        var publications: [Board.RefreshPublication] = []
    }

    private func mountedText(cli: URL) async throws -> (String, Board.RefreshPublication?) {
        _ = NSApplication.shared
        let suite = "commandem-roadmap-partial-test-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defaults.set("Table", forKey: "commandem.plan.view")
        defaults.set("all", forKey: "commandem.plan.scope")
        defaults.set("", forKey: "commandem.plan.theater")
        defaults.set(false, forKey: "commandem.plan.groupByTheater")
        defaults.set(RoadmapSortMode.workflow.rawValue, forKey: "commandem.planSort")
        let prior = TestPrefsOverride.active
        let keys = ["HOME", "CFFIXED_USER_HOME", "COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR", "POLARIS_HOME", "POLARIS_SUPPORT_DIR"]
        var saved: [String: String?] = [:]
        for key in keys {
            saved.updateValue(getenv(key).map { String(cString: $0) }, forKey: key)
            setenv(key, cli.deletingLastPathComponent().path, 1)
        }
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = prior
            defaults.removePersistentDomain(forName: suite)
            for (key, value) in saved {
                if let value { setenv(key, value, 1) } else { unsetenv(key) }
            }
        }
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
                                   synchronizeManifestPreferences: false,
                                   manifestMirrorSync: { _ in XCTFail("fixture must not synchronize manifests") })
        model.commandemPath = cli.path
        let witness = Witness()
        let fixture = Board.RefreshFixture(makePorts: {
            Board.RefreshPorts(board: { await Board.loadSnapshotIfAvailable(commandemPath: $0) },
                plan: { await Board.loadPlanSnapshot(commandemPath: $0) },
                tasks: { _, _ in [:] }, counts: { _, _ in LocalCommentCountIndex() },
                publish: { witness.publications.append($0) })
        }, run: { action in witness.refresh = action; witness.installed.fulfill() })
        let missing = CommandemGate.Entry(path: "", readiness: "missing", contract: nil,
                                          issues: [], written: false)
        let viewsBefore = RenderWatch.evaluationCount(for: "RoadmapBoardView")
        let host = NSHostingView(rootView: AnyView(RoadmapBoardView(model: model,
            previewGateEntries: [cardID: missing], refreshFixture: fixture)
            .defaultAppStorage(defaults).environment(\.accessibilityEnabled, true)
            .frame(width: 980, height: 620)))
        host.frame = NSRect(x: 0, y: 0, width: 980, height: 620)
        let window = OffscreenWindow(contentRect: NSRect(x: -9000, y: -9000, width: 980, height: 620),
                              styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        defer { window.orderOut(nil); window.contentView = nil; window.close(); witness.refresh = nil }
        // Match the realized-window posture of the existing privacy fixture.
        // State/row witnesses below distinguish filtering from reader failure.
        // Only this non-key/non-main window is visible, outside every display.
        guard !NSScreen.screens.isEmpty,
              NSScreen.screens.allSatisfy({ !window.frame.intersects($0.frame) }),
              !window.canBecomeKey, !window.canBecomeMain else {
            XCTFail("fixture invalid: owned lazy-content posture")
            return ("", nil)
        }
        window.setIsVisible(true)
        host.layoutSubtreeIfNeeded()
        let installed = await XCTWaiter.fulfillment(of: [witness.installed], timeout: 2)
        guard installed == .completed else {
            XCTFail("fixture invalid: existing refresh did not mount")
            return ("", nil)
        }
        let refresh = try XCTUnwrap(witness.refresh)
        await refresh()
        // Finite layout allowance only; no owner-UI latency claim.
        try await Task.sleep(for: .milliseconds(100))
        host.layoutSubtreeIfNeeded()
        let publication = try XCTUnwrap(witness.publications.last, "fixture invalid: no real refresh publication")
        XCTAssertEqual(publication.canonicalIDs, [cardID], "fixture invalid: canonical payload missing")
        XCTAssertEqual(publication.displayedIDs, [cardID], "fixture invalid: displayed payload missing")
        XCTAssertEqual(publication.scopedIDs, [cardID], "fixture invalid: scope/theater excludes known-good card")
        XCTAssertFalse(publication.loading, "fixture invalid: real refresh still loading")
        let text = try readOwnedBoardText(host: host, window: window)
        // The Table is one document now (no per-row views to count): the mounted
        // board body must have evaluated, and each test asserts the document's
        // own text below.
        XCTAssertGreaterThan(RenderWatch.evaluationCount(for: "RoadmapBoardView"), viewsBefore,
                             "fixture invalid: the mounted board never evaluated")
        print("ROADMAP_PARTIAL_READER_STATE canonical=\(publication.canonicalIDs) displayed=\(publication.displayedIDs) scoped=\(publication.scopedIDs) loading=\(publication.loading) model_projects=\(model.projects.count)")
        return (text, publication)
    }

    /// Public owned-host hit testing supplements traversal for SwiftUI lazy
    /// ScrollView fields, matching PrivacyRecoveryInboxStoreTests' reader.
    /// No source-model text is admitted as observed UI text.
    private func readOwnedBoardText(host: NSView, window: OffscreenWindow) throws -> String {
        let deadline = ProcessInfo.processInfo.systemUptime + 3
        func check() throws {
            guard ProcessInfo.processInfo.systemUptime <= deadline,
                  host.window === window, window.contentView === host,
                  host.bounds == NSRect(x: 0, y: 0, width: 980, height: 620),
                  window.frame == NSRect(x: -9000, y: -9000, width: 980, height: 620),
                  window.isVisible, !window.canBecomeKey, !window.canBecomeMain,
                  !window.isKeyWindow, !window.isMainWindow,
                  !NSScreen.screens.isEmpty,
                  NSScreen.screens.allSatisfy({ !window.frame.intersects($0.frame) }) else {
                throw NSError(domain: "RoadmapPartialOwnedReaderInvalid", code: 1,
                    userInfo: [NSLocalizedDescriptionKey: "fixture invalid: owned reader bounds/posture/deadline"])
            }
        }
        try check()
        host.layoutSubtreeIfNeeded(); host.displayIfNeeded()
        let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
        host.cacheDisplay(in: host.bounds, to: bitmap)
        try check()
        var pending: [NSObject] = [host], seen = Set<ObjectIdentifier>(), fields: [String] = []
        var edges = 1, bytes = 0, hits = 0
        func append(_ children: [Any]) throws {
            guard edges + children.count <= 16384 else {
                throw NSError(domain: "RoadmapPartialOwnedReaderInvalid", code: 2)
            }
            edges += children.count
            pending += children.compactMap { $0 as? NSObject }
        }
        func field(_ value: Any?) throws {
            let text = (value as? String) ?? (value as? NSAttributedString)?.string
            guard let text else { return }
            guard text.utf8.count <= 8192, bytes + text.utf8.count <= 131072, fields.count < 8192 else {
                throw NSError(domain: "RoadmapPartialOwnedReaderInvalid", code: 3)
            }
            bytes += text.utf8.count; fields.append(text)
        }
        for row in 0..<30 {
            for column in 0..<20 {
                try check()
                let point = NSPoint(x: CGFloat(24 + 49 * column), y: CGFloat(10 + 20 * row))
                let screen = NSAccessibility.screenPoint(fromView: host, point: point)
                guard host.bounds.contains(point), NSAccessibility.screenRect(fromView: host, rect: host.bounds).contains(screen) else {
                    throw NSError(domain: "RoadmapPartialOwnedReaderInvalid", code: 4)
                }
                if let hit = host.accessibilityHitTest(screen) as? NSObject { try append([hit]); hits += 1 }
            }
        }
        while let node = pending.popLast() {
            try check()
            guard seen.insert(ObjectIdentifier(node)).inserted else { continue }
            guard seen.count <= 4096 else { throw NSError(domain: "RoadmapPartialOwnedReaderInvalid", code: 5) }
            if let view = node as? NSView, view.window !== window {
                throw NSError(domain: "RoadmapPartialOwnedReaderInvalid", code: 6)
            }
            if let accessible = node as? any NSAccessibilityProtocol {
                try field(accessible.accessibilityLabel()); try field(accessible.accessibilityTitle())
                try field(accessible.accessibilityValue())
                try append(accessible.accessibilityChildren() ?? [])
                try append(accessible.accessibilityContents() ?? [])
                // AppKit can return NSAccessibilitySegment here despite the
                // SDK's [NSAccessibilityElement] annotation. Receive the actual
                // NSArray without forcing that inaccurate element cast.
                let navigation = NSSelectorFromString("accessibilityChildrenInNavigationOrder")
                if node.responds(to: navigation),
                   let children = node.perform(navigation)?.takeUnretainedValue() as? NSArray {
                    try append(children.map { $0 })
                }
            } else {
                for name in ["accessibilityValue", "accessibilityLabel", "accessibilityTitle"] {
                    let selector = NSSelectorFromString(name)
                    if node.responds(to: selector) { try field(node.perform(selector)?.takeUnretainedValue()) }
                }
                for name in ["accessibilityChildren", "accessibilityContents", "accessibilityChildrenInNavigationOrder"] {
                    let selector = NSSelectorFromString(name)
                    if node.responds(to: selector), let children = node.perform(selector)?.takeUnretainedValue() as? NSArray {
                        try append(children.map { $0 })
                    }
                }
            }
            for key in [NSAccessibility.Attribute.value, .title, .description] { try field(node.accessibilityAttributeValue(key)) }
            for key in [NSAccessibility.Attribute.children, .contents] {
                if let children = node.accessibilityAttributeValue(key) as? NSArray { try append(children.map { $0 }) }
            }
            if let text = node as? NSTextField { try field(text.stringValue) }
            if let text = node as? NSTextView { try field(text.string) }
            if let view = node as? NSView { try append(view.subviews) }
        }
        try check()
        let result = fields.joined(separator: "\n")
        XCTAssertFalse(result.contains("ROADMAP_READER_ABSENT_SENTINEL_61A4"))
        print("ROADMAP_PARTIAL_READER_SUMMARY queries=600 hits=\(hits) nodes=\(seen.count) edges=\(edges) fields=\(fields.count) bytes=\(bytes)")
        print("ROADMAP_PARTIAL_READER_FIELDS " + fields.prefix(32).map { String($0.prefix(160)) }.joined(separator: " | "))
        return result
    }

    func testHealthyExistingLoaderAndMountedCardOpposite() async throws {
        try await withCLI(partial: false) { cli in
            let direct = await Board.loadSnapshotIfAvailable(commandemPath: cli.path)
            XCTAssertEqual(direct?.missions.map(\.id), [self.cardID])
            let (text, publication) = try await self.mountedText(cli: cli)
            XCTAssertEqual(publication?.canonicalIDs, [self.cardID])
            XCTAssertTrue(text.contains("Keep this good card"), "fixture invalid: known-good mounted row absent")
            XCTAssertFalse(text.contains("Broken: invalid manifest"))
        }
    }

    func testPartialExistingLoaderKeepsReadableCard() async throws {
        try await withCLI(partial: true) { cli in
            let direct = await Board.loadSnapshotIfAvailable(commandemPath: cli.path)
            XCTAssertEqual(direct?.missions.map(\.id), [self.cardID],
                           "partial fleet read must preserve the readable project's card")
        }
    }

    func testPartialMountedBoardShowsNamedProjectNoteBesideGoodCard() async throws {
        try await withCLI(partial: true) { cli in
            let (text, publication) = try await self.mountedText(cli: cli)
            XCTAssertEqual(publication?.canonicalIDs, [self.cardID])
            XCTAssertTrue(text.contains("Keep this good card"), "fixture invalid: fallback/loaded card absent")
            XCTAssertTrue(text.contains("Broken: invalid manifest"),
                          "partial roadmap must display the named failed project beside readable cards")
        }
    }

    func testInPlaceDowngradeDoesNotReceiveCachedNewFlag() async throws {
        try await withCLI(partial: false) { cli in
            let first = await Board.loadSnapshotIfAvailable(commandemPath: cli.path)
            XCTAssertEqual(first?.missions.map(\.id), [self.cardID], "known-good first installation must load")
            // Preserve path and inode: ordinary in-place replacement must be
            // detected by task-time mtime/size metadata as well as atomic installs.
            let legacy = #"""
            #!/bin/sh
            base_dir=${0%/*}
            printf '%s\n' "$*" >> "$base_dir/calls"
            case "$*" in
              'roadmap --help') printf '%s\n' '      --json   JSON output' ;;
              'roadmap --board --json')
                printf '%s\n' '{"missions":[{"project":"Healthy","working_dir":"/fixture/healthy","id":"m-11111111","index":1,"title":"Legacy good card","status":"now"}],"campaigns":[]}'
                ;;
              *) printf '%s\n' 'unsupported flag on downgraded CLI' >&2; exit 91 ;;
            esac
            """#
            let handle = try FileHandle(forWritingTo: cli)
            try handle.truncate(atOffset: 0)
            try handle.write(contentsOf: Data(legacy.utf8))
            try handle.close()
            let replaced = await Board.loadSnapshotIfAvailable(commandemPath: cli.path)
            XCTAssertEqual(replaced?.missions.map(\.title), ["Legacy good card"],
                           "same-path downgrade must not inherit --partial-ok support")
            let calls = try String(contentsOf: cli.deletingLastPathComponent().appendingPathComponent("calls"), encoding: .utf8)
            XCTAssertEqual(calls.split(separator: "\n").last, "roadmap --board --json")
        }
    }
}
