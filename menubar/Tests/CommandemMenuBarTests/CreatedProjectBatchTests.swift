import Foundation
import XCTest
@testable import CommandemMenuBar

/// Candidate-only transport controls. No running App/owner CLI/provider. Each
/// command uses a private fake process and checks actual argv + completion.
@MainActor
final class CreatedProjectBatchTests: XCTestCase {
    func testMultiRegistrationCancelsPriorHandoffEvenWhenItsExactProjectArrives() async throws {
        let f = try Fixture(); defer { f.close() }
        let m = try f.model(); defer { m.cancelCreatedProjectOpen() }
        m.requestCreatedProjectOpen(.init(directory: f.actual.path, expectedName: f.receiptName,
                                         displayName: "Earlier request"), refresh: false)
        guard m.pendingWindowCommand == "projectCreatedOpenWaiting" else {
            XCTFail("INVALID: earlier pending request not delivered"); return
        }
        m.addProjectsAtPaths([f.good.path, f.fail.path], scaffoldIfMissing: false)
        XCTAssertNil(m.createdProjectOpenRequest, "multi intent cancels the old request before async add")
        let expected = [["add", f.good.path, "--json"], ["add", f.fail.path, "--json"], ["status", "--json"]]
        guard await admitted({ f.calls == expected && m.toast?.hasPrefix("Added 1 projects;") == true
            && m.projects.first?.name == f.receiptName && m.projects.first?.workingDir == f.actual.path }) else { return }
        XCTAssertNil(m.createdProjectOpenReady)
        XCTAssertNil(m.pendingWindowCommand)
        XCTAssertNil(m.consumeCreatedProjectOpen())
        XCTAssertNil(m.pendingNavigation)
    }

    func testWindowSingleMissingManifestScaffoldsThenOpensReceiptIdentity() async throws {
        let f = try Fixture(); defer { f.close() }
        let m = try f.model(); defer { m.cancelCreatedProjectOpen() }
        m.addProjectsAtPaths([f.missing.path], scaffoldIfMissing: true)
        guard await admitted({ f.calls == [["init", f.missing.path], ["add", f.missing.path, "--json"], ["status", "--json"]]
            && m.projects.first?.name == f.receiptName && m.pendingWindowCommand == "projectCreatedOpen" }) else { return }
        XCTAssertNotEqual(f.missing.path, f.actual.path, "INVALID: receipt must distinguish chosen folder from registered working_dir")
        XCTAssertEqual(m.createdProjectOpenReady?.project.workingDir, f.actual.path)
        XCTAssertEqual(m.createdProjectOpenReady?.project.name, f.receiptName)
        XCTAssertNil(m.pendingNavigation)
    }

    func testDockSingleMissingManifestNeverScaffoldsAndDoesNotOpenOnRefusal() async throws {
        let f = try Fixture(missingExit: 73); defer { f.close() }
        let m = try f.model(); defer { m.cancelCreatedProjectOpen() }
        m.addProjectsAtPaths([f.missing.path], scaffoldIfMissing: false)
        guard await admitted({ f.calls == [["add", f.missing.path, "--json"]] && m.toast?.hasPrefix("Couldn't add ") == true }) else { return }
        XCTAssertNil(m.createdProjectOpenRequest)
        XCTAssertNil(m.pendingWindowCommand)
        XCTAssertNil(m.pendingNavigation)
        XCTAssertTrue(m.projects.isEmpty)
    }

    func testDockSingleManifestUsesActualReceiptWithoutInit() async throws {
        let f = try Fixture(); defer { f.close() }
        let m = try f.model(); defer { m.cancelCreatedProjectOpen() }
        m.addProjectsAtPaths([f.good.path], scaffoldIfMissing: false)
        guard await admitted({ f.calls == [["add", f.good.path, "--json"], ["status", "--json"]]
            && m.projects.first?.workingDir == f.actual.path && m.pendingWindowCommand == "projectCreatedOpen" }) else { return }
        XCTAssertEqual(m.createdProjectOpenReady?.project.name, f.receiptName)
        XCTAssertNil(m.pendingNavigation)
    }

    func testWindowMultiSkipsKnownAndSeriallySummarizesSuccessAndFailureWithoutOpen() async throws {
        let f = try Fixture(); defer { f.close() }
        let m = try f.model(); defer { m.cancelCreatedProjectOpen() }
        m.projects = [try f.knownProject()]
        m.addProjectsAtPaths([f.known.path, f.missing.path, f.fail.path], scaffoldIfMissing: true)
        let expected = [["init", f.missing.path], ["add", f.missing.path, "--json"], ["add", f.fail.path, "--json"], ["status", "--json"]]
        guard await admitted({ f.calls == expected && m.toast?.hasPrefix("Added 1 projects;") == true && m.projects.first?.name == f.receiptName }) else { return }
        XCTAssertTrue(m.toast?.contains("Fail Fixture") == true)
        XCTAssertNil(m.createdProjectOpenRequest)
        XCTAssertNil(m.pendingWindowCommand)
        XCTAssertNil(m.pendingNavigation)
    }

    func testDockMultiNeverScaffoldsOrNavigatesAndNamesFailedFolder() async throws {
        let f = try Fixture(missingExit: 73); defer { f.close() }
        let m = try f.model(); defer { m.cancelCreatedProjectOpen() }
        m.projects = [try f.knownProject()]
        m.addProjectsAtPaths([f.known.path, f.good.path, f.missing.path], scaffoldIfMissing: false)
        let expected = [["add", f.good.path, "--json"], ["add", f.missing.path, "--json"], ["status", "--json"]]
        guard await admitted({ f.calls == expected && m.toast?.hasPrefix("Added 1 projects;") == true && m.projects.first?.name == f.receiptName }) else { return }
        XCTAssertTrue(m.toast?.contains("Missing Fixture") == true)
        XCTAssertNil(m.createdProjectOpenRequest)
        XCTAssertNil(m.pendingWindowCommand)
        XCTAssertNil(m.pendingNavigation)
    }

    func testSuccessfulReceiptRepointOfKnownNameRefreshesWithoutNewOpen() async throws {
        let f = try Fixture(receiptName: "KnownCanonical"); defer { f.close() }
        let m = try f.model(); defer { m.cancelCreatedProjectOpen() }
        m.projects = [try f.knownProject()]
        m.addProjectsAtPaths([f.good.path], scaffoldIfMissing: false)
        guard await admitted({ f.calls == [["add", f.good.path, "--json"], ["status", "--json"]]
            && m.projects.first?.workingDir == f.actual.path && m.toast == "Registered KnownCanonical" }) else { return }
        XCTAssertNotEqual(f.known.path, f.actual.path)
        XCTAssertNil(m.createdProjectOpenRequest)
        XCTAssertNil(m.pendingWindowCommand)
        XCTAssertNil(m.pendingNavigation)
    }

    private func admitted(_ predicate: () -> Bool) async -> Bool {
        let deadline = ProcessInfo.processInfo.systemUptime + 5
        while !predicate(), ProcessInfo.processInfo.systemUptime < deadline {
            do { try await Task.sleep(nanoseconds: 10_000_000) }
            catch { XCTFail("INVALID: candidate fixture wait cancelled"); return false }
        }
        guard predicate() else { XCTFail("INVALID: actual argv/completion/status witness missing"); return false }
        return true
    }

    @MainActor private final class Fixture {
        let root: URL, good: URL, missing: URL, fail: URL, known: URL, actual: URL
        let executable: URL, ledger: URL, suite: String, defaults: UserDefaults
        let receiptName: String

        init(missingExit: Int = 0, receiptName: String = "ActualCanonical") throws {
            let fixtureRoot = FileManager.default.temporaryDirectory.resolvingSymlinksInPath()
                .appendingPathComponent("created-batch-" + UUID().uuidString, isDirectory: true)
            let suiteName = "created-batch-" + UUID().uuidString
            root = fixtureRoot
            good = fixtureRoot.appendingPathComponent("Good Fixture", isDirectory: true)
            missing = fixtureRoot.appendingPathComponent("Missing Fixture", isDirectory: true)
            fail = fixtureRoot.appendingPathComponent("Fail Fixture", isDirectory: true)
            known = fixtureRoot.appendingPathComponent("Known Fixture", isDirectory: true)
            actual = fixtureRoot.appendingPathComponent("Actual Receipt Root", isDirectory: true)
            executable = fixtureRoot.appendingPathComponent("fake-commandem")
            ledger = fixtureRoot.appendingPathComponent("argv.tsv")
            suite = suiteName
            defaults = try XCTUnwrap(ScratchDefaults(suiteName: suiteName))
            self.receiptName = receiptName
            defaults.removePersistentDomain(forName: suite)
            try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
            for directory in [good, missing, fail, known, actual] {
                try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
            }
            for directory in [good, fail, known] {
                try write(Data("name = \"Fixture\"\n".utf8), directory.appendingPathComponent("commandem.toml"))
            }
            try write(Data(), ledger)
            let project: [String: Any] = ["name": receiptName, "working_dir": actual.path, "bucket": "quiet"]
            let receipt = root.appendingPathComponent("receipt.json")
            let status = root.appendingPathComponent("status.json")
            try write(JSONSerialization.data(withJSONObject: ["project": project]), receipt)
            try write(JSONSerialization.data(withJSONObject: ["sources": ["polaris": [project]]]), status)
            let script = """
            #!/bin/sh
            { for arg in "$@"; do printf '%s\\t' "$arg"; done; printf '\\n'; } >> \(Self.quote(ledger.path))
            if [ "$#" -eq 2 ] && [ "$1" = init ] && [ "$2" = \(Self.quote(missing.path)) ]; then exit 0; fi
            if [ "$#" -eq 3 ] && [ "$1" = add ] && [ "$3" = --json ]; then
              if [ "$2" = \(Self.quote(fail.path)) ]; then printf 'fixture add refused\\n' >&2; exit 73; fi
              if [ "$2" = \(Self.quote(missing.path)) ] && [ \(missingExit) -ne 0 ]; then printf 'missing manifest refused\\n' >&2; exit \(missingExit); fi
              if [ "$2" = \(Self.quote(good.path)) ] || [ "$2" = \(Self.quote(missing.path)) ]; then exec /bin/cat \(Self.quote(receipt.path)); fi
            fi
            if [ "$#" -eq 2 ] && [ "$1" = status ] && [ "$2" = --json ]; then exec /bin/cat \(Self.quote(status.path)); fi
            printf 'unexpected candidate invocation\\n' >&2
            exit 94
            """
            try write(Data(script.utf8), executable, mode: 0o700)
        }

        func model() throws -> CommandemModel {
            guard !LiveSoak.ownsProjects else { throw FixtureError.invalidEnvironment }
            let m = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
                synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
            m.commandemPath = executable.path
            XCTAssertNil(m.pendingWindowCommand, "INVALID: nonempty initial command")
            XCTAssertNil(m.pendingNavigation, "INVALID: nonempty initial navigation")
            return m
        }
        func knownProject() throws -> CommandemProject {
            try JSONDecoder().decode(CommandemProject.self, from: JSONSerialization.data(withJSONObject:
                ["name": "KnownCanonical", "working_dir": known.path]))
        }
        var calls: [[String]] {
            guard let bytes = try? Data(contentsOf: ledger) else { return [] }
            return String(decoding: bytes, as: UTF8.self).split(separator: "\n").map {
                $0.split(separator: "\t", omittingEmptySubsequences: true).map(String.init)
            }
        }
        func close() { defaults.removePersistentDomain(forName: suite); try? FileManager.default.removeItem(at: root) }
        private func write(_ data: Data, _ url: URL, mode: Int = 0o600) throws {
            try data.write(to: url); try FileManager.default.setAttributes([.posixPermissions: mode], ofItemAtPath: url.path)
        }
        private static func quote(_ s: String) -> String { "'" + s.replacingOccurrences(of: "'", with: "'\\''") + "'" }
        private enum FixtureError: Error { case invalidEnvironment }
    }
}
