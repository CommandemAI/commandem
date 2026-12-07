import Foundation
import XCTest
@testable import CommandemMenuBar

/// Every user-visible "Fleet" string, with its meaning (design-review 18, B1).
/// Under the owner's 2026-11-12 vocabulary (owner request) means everything you command
/// (all projects). The old meaning, the run queue, is "Bridge" and lands with
/// that screen (slices B3/B7). A new "Fleet" literal fails until it is listed
/// here with a meaning; a listed literal that disappears fails too, so the
/// ledger is always true and may only shrink on the pending rows. CamelCase
/// identifiers (RenderWatch tick names) are not copy and are skipped. The
/// `project ?? "Fleet"` fallback in RemindersWidget (all projects) sits inside an
/// interpolation, which the lexer cannot see; it is the one known blind spot.
final class FleetWordGuardTests: XCTestCase {
    enum Meaning { case allProjects, pending(String) }

    static let ledger: [(file: String, literal: String, meaning: Meaning)] = [
        ("SuperPane.swift", "Fleet terminal", .allProjects),
        ("BridgeStaff.swift", "Fleet watch", .allProjects), // The staff seat that watches every project you command.
        ("PaletteCommandTable.swift", "Fleet terminal (⌥⌘T)", .allProjects),
        ("KeyBindings.swift", "Fleet terminal", .allProjects),
        ("HomeCommandCenter.swift", "Fleet", .pending("old queue meaning, becomes Bridge in B3 (R33)")),
        ("ProductLanguage.swift", "Fleet", .pending("workspace title, deleted in B7 (R03)")),
        ("HomeWidget.swift", "Fleet", .pending("Home widget title, becomes Bridge in B3 (R34); id stays")),
        // Bridge dashboard (152799f6a): one card per project is everything you command.
        ("BridgeDashboardView.swift", "Fleet", .allProjects),
        // An item with no project belongs to everything you command (d900edb0f, DashboardParts).
        ("BridgeCommandView.swift", "Fleet", .allProjects),
        ("DashboardParts.swift", "Fleet", .allProjects),
        ("ProductLanguage.swift", "Fleet work and commands", .allProjects),
        // Live-snapshot harness log lines naming the Bridge Fleet card section; never shown to the owner.
        ("LiveSnapshot.swift", "Fleet cards: no main window", .allProjects),
        ("LiveSnapshot.swift", "Fleet cards: quiet toggle unavailable: \\(error)", .allProjects),
        ("LiveSnapshot.swift", "Fleet cards: incomplete capture", .allProjects),
        ("LiveSnapshot.swift", "Fleet cards: collapsed and expanded captures complete", .allProjects),
    ]
    /// Literals that merely contain the word inside a longer sentence.
    static let sentenceLedger: [(file: String, fragment: String, meaning: String)] = [
    ]

    /// Whether a string literal is a "Fleet" string the ledger must list. Skipped:
    /// plain identifiers (RenderWatch tick names) and dotted lowerCamel
    /// accessibility ids such as "botsFleet.pane", which are not copy. A bare
    /// "Fleet", a sentence, or anything starting with a capital is still caught.
    static func isFleetCandidate(_ text: String) -> Bool {
        guard text.contains("Fleet") else { return false }
        if text == "Fleet" { return true }
        if text.range(of: "^[A-Za-z]+$", options: .regularExpression) != nil { return false }
        if text.range(of: #"^[a-z][A-Za-z0-9]*(\.[A-Za-z0-9]+)+$"#, options: .regularExpression) != nil { return false }
        return true
    }

    func testEveryFleetLiteralIsListedWithAMeaning() throws {
        let files = try ScreenNameGuardTests.sourceFiles()
        var found: [(String, String)] = []
        for f in files {
            for (_, text) in ScreenNameGuardTests.literals(in: try String(contentsOf: f, encoding: .utf8))
            where Self.isFleetCandidate(text) {
                found.append((f.lastPathComponent, text))
            }
        }
        for (file, text) in found {
            let ok = Self.ledger.contains { $0.file == file && $0.literal == text }
                || Self.sentenceLedger.contains { $0.file == file && text.contains($0.fragment) }
            XCTAssertTrue(ok, "\(file): \"\(text)\" is a new Fleet string. Fleet means everything you command; list it with its meaning or use Bridge/Outpost/Squadron.")
        }
        for e in Self.ledger {
            XCTAssertTrue(found.contains { $0.0 == e.file && $0.1 == e.literal }, "stale ledger entry \(e.file) \"\(e.literal)\"")
        }
        for e in Self.sentenceLedger {
            XCTAssertTrue(found.contains { $0.0 == e.file && $0.1.contains(e.fragment) }, "stale ledger entry \(e.file) \"\(e.fragment)\"")
        }
    }

    /// The identifier skip is narrow: dotted lowerCamel ids pass, everything a
    /// person could read does not.
    func testIdentifierSkipIsNarrow() {
        XCTAssertFalse(Self.isFleetCandidate("botsFleet.project"), "an accessibility id is not copy")
        XCTAssertFalse(Self.isFleetCandidate("botsFleet.pane"))
        XCTAssertTrue(Self.isFleetCandidate("Fleet"), "a bare Fleet is still caught")
        XCTAssertTrue(Self.isFleetCandidate("Fleet nodes"), "a user-visible Fleet sentence is still caught")
        XCTAssertTrue(Self.isFleetCandidate("Open the botsFleet.pane page"), "a sentence is not an identifier")
        XCTAssertTrue(Self.isFleetCandidate("Fleet.terminal"), "a capitalized dotted word is copy, not an id")
        XCTAssertFalse(Self.isFleetCandidate("Bridge"))
    }

    func testPlantedFleetStringIsCaughtByTheSameScan() {
        let lits = ScreenNameGuardTests.literals(in: #"Text("Fleet nodes"); Text("Fleet")"#).map(\.text)
        XCTAssertEqual(lits, ["Fleet nodes", "Fleet"])
    }
}

/// The run brake exists once. Screens call RunBrake; only the helper and the
/// three non-screen callers (voice, intents, squadron model) spell the verb.
final class RunBrakeSourceScanTests: XCTestCase {
    func testKillAllIsSpelledOnlyInTheHelperAndNonScreens() throws {
        let allowed: Set<String> = ["RunBrake.swift", "VoiceCommand.swift", "CommandemIntents.swift", "SwarmsModel.swift"]
        for f in try ScreenNameGuardTests.sourceFiles() {
            let name = f.lastPathComponent
            guard !allowed.contains(name) else { continue }
            let src = ScreenNameGuardTests.stripComments(try String(contentsOf: f, encoding: .utf8))
            XCTAssertFalse(src.contains(#"["kill", "--all"]"#), "\(name) spells kill --all itself; call RunBrake")
            XCTAssertFalse(src.contains(#"["kill", "--clear"]"#), "\(name) spells kill --clear itself; call RunBrake")
        }
    }

    func testBrakeWordsAreOneSetOfLabels() {
        XCTAssertEqual(RunBrake.stopAllTitle, "Stop all runs")
        XCTAssertEqual(RunBrake.allowAgainTitle, "Allow runs again")
        XCTAssertEqual(RunBrake.stopAllArguments, ["kill", "--all"])
        XCTAssertEqual(RunBrake.allowAgainArguments, ["kill", "--clear"])
    }
}
