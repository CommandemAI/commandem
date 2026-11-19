import Foundation
import XCTest
@testable import CommandemMenuBar

/// Source-scan guard (RenderStormGuardTests / AgentCopyGuardTests style).
///
/// Trigger: 2026-11-12, killed harness runs left the owner's real chat style
/// at vsCode + Green, because Snapshot.swift mutated `UserDefaults.standard`
/// and restored it in a `defer` a kill never reaches. The structural fix is
/// process isolation (HarnessPrefsIsolation); this guard keeps harness code
/// from reintroducing a raw write path, so every preference write goes through
/// the single named helper `HarnessPrefs.store`.
final class HarnessPrefsGuardTests: XCTestCase {
    /// Harness sources: Snapshot, LiveSnapshot*, LiveSoak, SeededDemo*.
    static func harnessFiles() throws -> [URL] {
        let dir = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar")
        let names = try FileManager.default.contentsOfDirectory(atPath: dir.path)
        return names.filter {
            $0.hasSuffix(".swift") && ($0 == "Snapshot.swift" || $0 == "LiveSoak.swift"
                || $0.hasPrefix("LiveSnapshot") || $0.hasPrefix("SeededDemo"))
        }.sorted().map { dir.appendingPathComponent($0) }
    }

    /// Reads cannot change the domain; everything else after a bare
    /// `UserDefaults.standard` (set, removeObject, register, an alias
    /// assignment, a passed-around reference) is a potential write path.
    static let readMethods = ["string", "bool", "object", "integer", "double", "float", "array",
                              "dictionary", "data", "stringArray", "url", "value", "volatileDomain",
                              "dictionaryRepresentation"]

    /// Returns "file:line: snippet" for each violation in `text`.
    static func violations(in text: String, file: String) -> [String] {
        var out: [String] = []
        let ns = text as NSString
        let token = "UserDefaults.standard"
        var search = NSRange(location: 0, length: ns.length)
        while true {
            let r = ns.range(of: token, options: [], range: search)
            if r.location == NSNotFound { break }
            search = NSRange(location: r.upperBound, length: ns.length - r.upperBound)
            // Skip comment lines.
            let lineStart = ns.lineRange(for: r)
            let line = ns.substring(with: lineStart)
            if line.trimmingCharacters(in: .whitespaces).hasPrefix("//") { continue }
            // Next non-space characters after the token.
            var tail = ns.substring(from: r.upperBound)
            tail = String(tail.drop(while: { $0 == " " || $0 == "\n" || $0 == "\t" }))
            let isRead = readMethods.contains { tail.hasPrefix(".\($0)(") || tail.hasPrefix(".\($0)\n") }
            if isRead { continue }
            let lineNo = ns.substring(to: r.location).components(separatedBy: "\n").count
            out.append("\(file):\(lineNo): \(line.trimmingCharacters(in: .whitespacesAndNewlines).prefix(110))")
        }
        // A store-less @AppStorage in harness code binds to the standard store.
        for (i, l) in text.components(separatedBy: "\n").enumerated() {
            let t = l.trimmingCharacters(in: .whitespaces)
            if t.hasPrefix("//") { continue }
            if t.contains("@AppStorage(") && !t.contains("store:") {
                out.append("\(file):\(i + 1): store-less @AppStorage")
            }
        }
        return out
    }

    func testHarnessFilesWriteOnlyThroughHarnessPrefsStore() throws {
        let files = try Self.harnessFiles()
        XCTAssertGreaterThanOrEqual(files.count, 4, "harness files not found; the scan would pass vacuously")
        var all: [String] = []
        for f in files {
            all += Self.violations(in: try String(contentsOf: f, encoding: .utf8), file: f.lastPathComponent)
        }
        XCTAssertTrue(all.isEmpty,
                      "\(all.count) raw preference write path(s) in harness code; use HarnessPrefs.store:\n"
                      + all.joined(separator: "\n"))
    }

    /// The scanner must be able to go red: seeded violations are flagged,
    /// reads and the named helper are not.
    func testScannerFlagsSeededViolations() {
        let bad = """
        UserDefaults.standard.set("x", forKey: "k")
        let d = UserDefaults.standard
        UserDefaults.standard
            .removeObject(forKey: "k")
        @AppStorage("k") var v = ""
        """
        XCTAssertEqual(Self.violations(in: bad, file: "x").count, 4)
        let good = """
        HarnessPrefs.store.set("x", forKey: "k")
        let v = UserDefaults.standard.string(forKey: "k")
        // UserDefaults.standard.set("x", forKey: "k")
        @AppStorage("k", store: HarnessPrefs.store) var v = ""
        """
        XCTAssertEqual(Self.violations(in: good, file: "x").count, 0)
    }


    /// Raw `UserDefaults(suiteName:` leaves `<name>.plist` behind forever.
    /// Tests and harness files must use `ScratchDefaults(suiteName:)`.
    static func rawSuiteViolations(in text: String, file: String) -> [String] {
        var out: [String] = []
        for (i, l) in text.components(separatedBy: "\n").enumerated() {
            let t = l.trimmingCharacters(in: .whitespaces)
            if t.hasPrefix("//") { continue }
            if l.contains("UserDefaults(" + "suiteName:") { out.append("\(file):\(i + 1): \(t.prefix(110))") }
        }
        return out
    }

    func testNoRawSuiteCreationInTestsOrHarness() throws {
        let src = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
        let dirs = [src] + (try Self.harnessFiles()).map { $0 }
        var all: [String] = []
        var scanned = 0
        for f in try FileManager.default.contentsOfDirectory(atPath: src.path) where f.hasSuffix(".swift") {
            scanned += 1
            all += Self.rawSuiteViolations(in: try String(contentsOf: src.appendingPathComponent(f), encoding: .utf8), file: f)
        }
        for f in try Self.harnessFiles() {
            scanned += 1
            all += Self.rawSuiteViolations(in: try String(contentsOf: f, encoding: .utf8), file: f.lastPathComponent)
        }
        _ = dirs
        XCTAssertGreaterThan(scanned, 100, "scan found too few files; it would pass vacuously")
        XCTAssertTrue(all.isEmpty, "\(all.count) raw ScratchDefaults(suiteName:) site(s); use ScratchDefaults(suiteName:):\n"
                      + all.prefix(40).joined(separator: "\n"))
    }

    /// Behaviour: a scratch suite leaves no plist behind once cleaned, and the
    /// helper refuses to touch real domains.
    func testScratchDefaultsLeavesNoPlistBehind() throws {
        let name = "commandem-scratch-selftest-" + UUID().uuidString
        let d = try XCTUnwrap(ScratchDefaults(suiteName: name))
        d.set("v", forKey: "k"); d.synchronize()
        XCTAssertTrue(ScratchDefaultsRegistry.pending.contains(name))
        ScratchDefaultsRegistry.cleanupAll()
        XCTAssertFalse(FileManager.default.fileExists(atPath: ScratchDefaultsRegistry.plistURL(for: name).path),
                       "plist left behind")
        XCTAssertFalse(ScratchDefaultsRegistry.pending.contains(name))
        XCTAssertTrue(ScratchDefaultsRegistry.isProtected("CommandemMenuBar"))
        XCTAssertTrue(ScratchDefaultsRegistry.isProtected("com.scarcrux.commandem.menubar"))
        XCTAssertFalse(ScratchDefaultsRegistry.isProtected("commandem-chat-pane-test-1"))
    }

    func testIsolationDecision() {
        let env = ["COMMANDEM_SNAPSHOT": "/tmp/x"]
        XCTAssertEqual(HarnessPrefsIsolation.decide(environment: env, processName: "CommandemMenuBar"), .reexec)
        XCTAssertEqual(HarnessPrefsIsolation.decide(environment: env, processName: "CommandemMenuBar-harness"), .proceed)
        XCTAssertEqual(HarnessPrefsIsolation.decide(environment: ["POLARIS_SOAK": "1"], processName: "CommandemMenuBar"), .reexec)
        XCTAssertEqual(HarnessPrefsIsolation.decide(environment: ["COMMANDEM_LIVE_SNAPSHOT": ""], processName: "CommandemMenuBar"), .reexec)
        XCTAssertEqual(HarnessPrefsIsolation.decide(environment: [:], processName: "CommandemMenuBar"), .proceed)
        XCTAssertEqual(HarnessPrefsIsolation.harnessName(forExecutable: "/a/CommandemMenuBar"), "CommandemMenuBar-harness")
    }
    /// Owner report 2026-11-19: leaked harness apps filled the Dock. A harness
    /// whose launching test process is gone must quit; one started by launchd
    /// (parent 1 from the start) has no owner and must not.
    func testHarnessQuitsOnlyWhenItsLaunchingProcessIsGone() {
        XCTAssertFalse(HarnessPrefsIsolation.isOrphaned(initialParent: 4242, currentParent: 4242))
        XCTAssertTrue(HarnessPrefsIsolation.isOrphaned(initialParent: 4242, currentParent: 1))
        XCTAssertFalse(HarnessPrefsIsolation.isOrphaned(initialParent: 1, currentParent: 1))
    }
}
