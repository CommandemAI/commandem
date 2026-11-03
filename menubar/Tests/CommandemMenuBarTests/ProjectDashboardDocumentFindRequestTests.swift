import AppKit
import XCTest
@testable import CommandemMenuBar

/// Bounded optional-command controls. The six original document test bodies are
/// selected byteexact from source-r1; this file does not rewrite them.
@MainActor
final class ProjectDashboardDocumentFindRequestTests: XCTestCase {
    private typealias Doc = ProjectDashboardDocument
    private let issuer = UUID()
    private final class Window: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
    }
    @MainActor
    private final class Mount {
        let coordinator = Doc.Coordinator()
        let scroll: Doc.ScrollView
        let window: Window
        private var closed = false
        var view: Doc.TextView { scroll.documentView as! Doc.TextView }
        init() {
            _ = NSApplication.shared
            scroll = Doc.makeNative(coordinator: coordinator)
            window = Window(contentRect: NSRect(x: -10000, y: -10000, width: 360, height: 180),
                            styleMask: [.titled], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false; window.animationBehavior = .none
            window.contentView = scroll
            scroll.frame = NSRect(x: 0, y: 0, width: 360, height: 180)
            scroll.layoutSubtreeIfNeeded()
        }
        func update(project: String = "synthetic-A", publication: String = "one",
                    request: Doc.FindRequest? = nil, prepend: Bool = false) {
            let row = Doc.Block(id: .init("supplied-stable-block"), text: "🙂 alpha alpha alpha", role: .body)
            let blocks = prepend ? [Doc.Block(id: .init("supplied-prefix"), text: "Prefix", role: .secondary), row] : [row]
            let input = Doc.Input(project: .init(project), publication: .init(publication),
                                  sections: [.init(section: .tracker, blocks: blocks)])
            let style = Doc.Style(key: .init("synthetic-style"), body: .systemFont(ofSize: 13),
                                  heading: .boldSystemFont(ofSize: 16), primary: .labelColor,
                                  secondary: .secondaryLabelColor, warning: .systemOrange, link: .linkColor)
            coordinator.update(input, style: style, in: scroll,
                               onAction: { _ in XCTFail("Find request cannot dispatch a business action") },
                               findRequest: request)
            scroll.layoutSubtreeIfNeeded()
        }
        func close() {
            guard !closed else { return }; closed = true
            coordinator.retire(scroll)
            guard window.contentView === scroll, !window.isKeyWindow, !window.isMainWindow, !window.isVisible else {
                XCTFail("INSTRUMENT_INVALID: exact owned hidden window changed"); return
            }
            window.contentView = nil; window.close()
        }
    }
    private func command(_ query: String = "alpha", step: Int = 0, project: String = "synthetic-A",
                         revision: UInt64, issuer: UUID? = nil, id: UUID = UUID()) -> Doc.FindRequest {
        .init(id: id, issuer: issuer ?? self.issuer, revision: revision, project: .init(project), query: query, step: step)
    }

    func testExplicitQueryNextAndPreviousDeliverActualLocalUTF16Ranges() throws {
        let mount = Mount(); defer { mount.close() }
        mount.update(request: command(revision: 1))
        let hits = PaneDocumentFind.ranges(in: mount.view.string, query: "alpha")
        XCTAssertEqual(hits.count, 3)
        XCTAssertEqual(mount.coordinator.findQuery, "alpha")
        XCTAssertEqual(mount.view.selectedRange(), hits[0])
        XCTAssertEqual((mount.view.string as NSString).substring(with: hits[0]), "alpha")
        mount.update(request: command(step: 1, revision: 2))
        XCTAssertEqual(mount.view.selectedRange(), hits[1])
        mount.update(request: command(step: -1, revision: 3))
        XCTAssertEqual(mount.view.selectedRange(), hits[0])
        mount.update(request: command("missing", revision: 4))
        XCTAssertTrue(mount.coordinator.findRanges.isEmpty)
        XCTAssertNil(mount.coordinator.activeFind, "Opposed absent query must not manufacture a match")
    }

    func testRepeatedRequestNeverReplaysAcrossRerenderRefreshOrInterveningCommand() throws {
        let mount = Mount(); defer { mount.close() }
        let original = command(revision: 1)
        mount.update(request: original)
        let next = command(step: 1, revision: 2)
        mount.update(request: next)
        let second = mount.view.selectedRange()
        mount.update(request: original)
        XCTAssertEqual(mount.view.selectedRange(), second, "An old UUID does not re-show the first result")
        mount.update(publication: "two", request: next, prepend: true)
        let hits = PaneDocumentFind.ranges(in: mount.view.string, query: "alpha")
        XCTAssertEqual(mount.view.selectedRange(), hits[1], "Refresh remaps existing hit without stepping again")
        mount.update(publication: "two", request: next, prepend: true)
        XCTAssertEqual(mount.view.selectedRange(), hits[1])
        mount.update(publication: "two", request: command(step: 1, revision: 3), prepend: true)
        XCTAssertEqual(mount.view.selectedRange(), hits[2], "Healthy new explicit UUID still delivers")
    }

    func testForeignProjectDecisionCannotReplayOnSwitchAndRetiredMountRefusesCommands() throws {
        let mount = Mount(); defer { mount.close() }
        let foreign = command(project: "synthetic-B", revision: 1)
        mount.update(request: foreign)
        XCTAssertEqual(mount.coordinator.findQuery, "")
        XCTAssertEqual(mount.view.selectedRange().length, 0)
        mount.update(project: "synthetic-B", request: foreign)
        XCTAssertEqual(mount.coordinator.findQuery, "", "Foreign command is refused, not queued for a later project")
        mount.update(project: "synthetic-B", request: command(project: "synthetic-B", revision: 2))
        XCTAssertEqual(mount.coordinator.findQuery, "alpha")
        XCTAssertEqual(mount.view.selectedRange().length, 5)
        mount.coordinator.retire(mount.scroll)
        mount.update(project: "synthetic-B", publication: "after-retire", request: command(project: "synthetic-B", revision: 3))
        XCTAssertNil(mount.coordinator.rendered)
        XCTAssertEqual(mount.coordinator.findQuery, "")
        XCTAssertEqual(mount.view.string, "")
    }

    func testNilRequestPreservesLegacyReadingAndProjectKeysRemainByteExact() throws {
        let mount = Mount(); defer { mount.close() }
        mount.update()
        XCTAssertEqual(mount.coordinator.findQuery, "")
        let foreignEquivalent = command(project: "e\u{301}", revision: 1)
        mount.update(project: "é", request: foreignEquivalent)
        XCTAssertEqual(mount.coordinator.findQuery, "", "Canonical equality must not broaden receiving scope")
        mount.update(project: "é", request: command(project: "é", revision: 2))
        let hit = mount.view.selectedRange()
        mount.update(project: "é") // Default nil neither clears nor reissues local Find.
        XCTAssertEqual(mount.view.selectedRange(), hit)
        XCTAssertEqual(mount.coordinator.findQuery, "alpha")
        XCTAssertFalse(mount.window.isVisible); XCTAssertFalse(mount.window.isKeyWindow)
    }

    func testManyCommandsUseFixedStateRejectReplayIssuerResetAndExhaustion() throws {
        let mount = Mount(); defer { mount.close() }
        let old = command("missing", revision: 1)
        mount.update(request: old)
        for revision in UInt64(2)...UInt64(256) {
            mount.update(request: command("missing", revision: revision))
        }
        XCTAssertEqual(mount.coordinator.findIssuer, issuer)
        XCTAssertEqual(mount.coordinator.findHighWater, 256)
        let current = command(revision: 257)
        mount.update(request: current)
        XCTAssertEqual(mount.coordinator.lastFindRequestID, current.id)
        XCTAssertEqual(mount.coordinator.findQuery, "alpha")
        let selection = mount.view.selectedRange()
        mount.update(request: old)
        XCTAssertEqual(mount.coordinator.findHighWater, 257)
        XCTAssertEqual(mount.view.selectedRange(), selection)
        XCTAssertEqual(mount.coordinator.findQuery, "alpha", "Old request must not replace the live query")
        mount.update(request: command("missing", revision: 1, issuer: UUID()))
        XCTAssertEqual(mount.coordinator.findHighWater, 257, "New issuer cannot reset a retained native coordinator")
        XCTAssertEqual(mount.coordinator.findQuery, "alpha")
        mount.update(request: command("missing", revision: 0))
        XCTAssertEqual(mount.coordinator.findHighWater, 257)
        // Even a foreign-project terminal intent is consumed and never wraps.
        mount.update(request: command("missing", project: "synthetic-B", revision: UInt64.max))
        XCTAssertEqual(mount.coordinator.findHighWater, UInt64.max)
        XCTAssertEqual(mount.coordinator.findQuery, "alpha")
        mount.update(project: "synthetic-B", request: command("missing", project: "synthetic-B", revision: 1))
        XCTAssertEqual(mount.coordinator.findHighWater, UInt64.max)
        XCTAssertEqual(mount.coordinator.findQuery, "", "A normal project switch clears reading state, not sequence exhaustion")
        let fresh = Mount(); defer { fresh.close() }
        let freshIssuer = UUID()
        fresh.update(request: command(revision: 1, issuer: freshIssuer))
        XCTAssertEqual(fresh.coordinator.findIssuer, freshIssuer)
        XCTAssertEqual(fresh.coordinator.findHighWater, 1)
        XCTAssertEqual(fresh.coordinator.findQuery, "alpha", "Genuine new coordinator owns an independent sequence")
    }

}
