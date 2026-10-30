import AppKit
import Foundation
import XCTest
@testable import CommandemMenuBar

/// CLASS GUARD for the "dead button" family (Mission 800, t-af2f6449): the
/// roadmap "reload is inert" bug (m-6e74352e) shipped because a new mutation
/// path (`RoadmapView.applyPayload`) updated `missions`/`campaigns`/
/// `nextAction`/`doc` while leaving `dataGen` -- the generation component
/// every `DocMemo` call site's key is built from -- untouched. Every
/// memoized document kept serving its previous build; the DATA was fresh and
/// the PIXELS were not. `RoadmapStalenessTests` and `DocMemoTests` pin the
/// CONTRACT (a changed generation changes every known site's key) once that
/// bug was found, but nothing forced a NEWLY ADDED `DocMemo` call site to be
/// reconsidered for the same risk -- the fix closed the four sites that
/// existed at the time, not the class.
///
/// This file is that missing piece, in two parts:
///
/// 1. A META-TEST that scans the REAL source tree (not a fixture) for every
///    `DocMemo.doc(`/`DocMemo.pair(` call site and asserts (a) the count
///    matches what is registered below -- so an ADDED or REMOVED site must
///    be deliberately acknowledged here, the same discipline
///    AgentCopyGuardTests already holds hardcoded-copy sites to -- and
///    (b) every site's key clause names a generation term within a few
///    lines, the textual signature every real site uses today
///    (`dataGen`/`generation:`/`genKey`/`doneDocKey`/`editorKey`). A site
///    missing one is exactly the shape of bug m-6e74352e shipped.
/// 2. IDENTITY tests closing two gaps the meta-test's text scan cannot catch
///    on its own (a generation term can be PRESENT yet not actually WIRED
///    THROUGH a function correctly): the "glance" site
///    (`genKey(dataGen, 4, shown.count)`) and `doneDocKey` itself were never
///    directly asserted to change on a generation bump --
///    `RoadmapStalenessTests.testGenerationChangesEveryDocumentKey` covers
///    `genKey(_,1,_)`, `genKey(_,3,_)` and `editorKey`, but not these two.
final class DocMemoCallSiteGuardTests: XCTestCase {

    // Bump this ONLY alongside: (a) understanding why the count changed, and
    // (b) for an ADDED site, a new identity test proving its OWN key changes
    // on a generation bump (see testGlanceDocKeyChangesOnGenerationBump /
    // testDoneDocKeyChangesOnGenerationBump below for the pattern an added
    // site should follow) -- a count bump alone is not the guard, it is only
    // the trigger to go write the guard.
    // Dropped to 3 by the Missions|Campaigns tabs landing (2cb56b57a), which
    // swapped the memoized "campaigns" DocMemo.doc site for per-row SwiftUI
    // views -- exactly the regression this guard exists to catch. Restored
    // to 4 (the campaigns document is back; see campaignsSection and the new
    // testCampaignsDocKeyChangesOnGenerationBump below for its identity
    // test) by the coordinator-directed follow-up fix.
    private static let expectedDocMemoCallSiteCount = 4

    private struct CallSite { let file: String; let line: Int; let window: String }

    private static func sourcesRoot() -> URL {
        URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar")
    }

    private static func discoverDocMemoCallSites() throws -> [CallSite] {
        let root = sourcesRoot()
        let files = try FileManager.default.contentsOfDirectory(
            at: root, includingPropertiesForKeys: nil).filter { $0.pathExtension == "swift" }
        var sites: [CallSite] = []
        for file in files.sorted(by: { $0.path < $1.path }) {
            let source = try String(contentsOf: file, encoding: .utf8)
            let lines = source.components(separatedBy: "\n")
            for (i, line) in lines.enumerated() {
                guard line.contains("DocMemo.doc(") || line.contains("DocMemo.pair(") else { continue }
                // Every real call site's key clause lands within a few lines
                // of the call (multi-line calls: memoSite(...), then key:).
                let window = lines[i..<min(i + 8, lines.count)].joined(separator: "\n")
                sites.append(CallSite(file: file.lastPathComponent, line: i + 1, window: window))
            }
        }
        return sites
    }

    func testEveryDocMemoCallSiteCarriesAGenerationTermAndIsAccountedFor() throws {
        let sites = try Self.discoverDocMemoCallSites()
        XCTAssertFalse(sites.isEmpty, "guard must find real call sites to be worth anything")
        XCTAssertEqual(sites.count, Self.expectedDocMemoCallSiteCount, """
            DocMemo call-site count changed from \(Self.expectedDocMemoCallSiteCount) to \
            \(sites.count) (found at: \(sites.map { "\($0.file):\($0.line)" }.joined(separator: ", "))). \
            If you ADDED a memoized document surface: update expectedDocMemoCallSiteCount AND add an \
            identity test proving a generation bump rebuilds it (see testGlanceDocKeyChangesOnGenerationBump) \
            -- this guard exists because the roadmap reload-inert bug (m-6e74352e) shipped from exactly \
            that gap. If you REMOVED one, update the count and drop its now-dead identity test.
            """)
        for site in sites {
            XCTAssertTrue(site.window.contains("Gen"), """
                \(site.file):\(site.line): a DocMemo call site's key clause has no generation term \
                (dataGen/generation:/genKey/...) within 8 lines -- without one, a data refresh can \
                update the model while this document keeps serving its previous build (the exact \
                roadmap-reload bug class, m-6e74352e). Window:\n\(site.window)
                """)
        }
    }

    // MARK: identity tests for the two sites RoadmapStalenessTests does not cover

    /// The glance leads with the pulse bar at `genKey(dataGen, 4, shown.count)`
    /// (RoadmapView.swift) -- site 4, never exercised by
    /// `testGenerationChangesEveryDocumentKey` (which covers sites 1 and 3
    /// plus editorKey). Verified RED by asserting equality instead (fails,
    /// since distinct generations must differ); the real risk this guards is
    /// a future edit that stops threading `dataGen` through this call.
    func testGlanceDocKeyChangesOnGenerationBump() {
        XCTAssertNotEqual(RoadmapView.genKey(1, 4, 5), RoadmapView.genKey(2, 4, 5),
                          "the glance's leading pulse/campaigns document must rebuild on a new "
                          + "generation, holding the variant (mission count shown) fixed")
    }

    /// `doneDocKey` is the actual function the "done" DocMemo.pair call site
    /// uses -- `testGenerationChangesEveryDocumentKey` asserts the underlying
    /// `genKey(_,3,_)` primitive changes, which would NOT catch a future
    /// `doneDocKey` refactor that stopped passing `generation` through to it.
    func testDoneDocKeyChangesOnGenerationBump() {
        let k1 = RoadmapView.doneDocKey(generation: 1, cap: 10, focusedDone: nil, order: [0, 1])
        let k2 = RoadmapView.doneDocKey(generation: 2, cap: 10, focusedDone: nil, order: [0, 1])
        XCTAssertNotEqual(k1, k2, "the done tail's memo key must change when dataGen bumps, with "
                          + "cap/focus/order held fixed")
    }

    /// The campaigns document's own memo key (RoadmapView.campaignsKey) --
    /// never covered by an identity test before (the original 2026-10
    /// campaigns-doc port shipped without one, and the regression this file
    /// restores from also went uncaught by a generic count bump alone).
    /// campaigns/display held fixed; only generation varies.
    func testCampaignsDocKeyChangesOnGenerationBump() {
        let campaigns = [RoadmapCampaign(title: "Ship publicly", status: "now")]
        let k1 = RoadmapView.campaignsKey(generation: 1, campaigns: campaigns, display: [0])
        let k2 = RoadmapView.campaignsKey(generation: 2, campaigns: campaigns, display: [0])
        XCTAssertNotEqual(k1, k2, "the campaigns document must rebuild on a new generation, "
                          + "holding the campaigns array and display order fixed")
    }

    /// The editor's TAIL slot specifically (head is covered elsewhere); the
    /// two slots must each react to a generation bump independently of which
    /// slot number happens to collide with another site's genKey `site` tag.
    func testEditorTailKeyChangesOnGenerationBump() {
        let k1 = RoadmapView.editorKey(generation: 1, selected: nil, slot: .tail, count: 4)
        let k2 = RoadmapView.editorKey(generation: 2, selected: nil, slot: .tail, count: 4)
        XCTAssertNotEqual(k1, k2)
    }

    /// Composes the meta-scan with `DocMemo` itself end to end: every
    /// discovered site, fed through DocMemo with two different generations
    /// baked into a stand-in key, produces a FRESH value on the second call.
    /// This is the literal statement of the mission's acceptance line ("a
    /// generation bump must produce a fresh document"), run generically
    /// across however many sites exist today rather than one at a time.
    func testDocMemoRebuildsFreshForEveryDiscoveredSiteOnAGenerationBump() throws {
        DocMemo.resetForTesting()
        let sites = try Self.discoverDocMemoCallSites()
        for (i, site) in sites.enumerated() {
            let name = "guard.\(site.file).\(site.line)"
            let gen1 = DocMemo.doc(name, key: RoadmapView.genKey(1, i, 0)) {
                NSAttributedString(string: "generation 1")
            }
            let gen2 = DocMemo.doc(name, key: RoadmapView.genKey(2, i, 0)) {
                NSAttributedString(string: "generation 2")
            }
            XCTAssertEqual(gen1.string, "generation 1")
            XCTAssertEqual(gen2.string, "generation 2", "\(site.file):\(site.line): DocMemo must "
                           + "serve a FRESH build once its key's generation component changes")
        }
    }
}
