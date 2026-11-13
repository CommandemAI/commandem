import Foundation
import XCTest
@testable import CommandemMenuBar

/// Existing-model-API baseline. A handoff signal is not proof that a Window
/// consumed it, dismissed Home, selected a sidebar row, or mounted a tab.
@MainActor
final class CreatedProjectDropBaselineTests: XCTestCase {
    func testSuccessfulNewDropRequestsCanonicalProjectHandoffAfterStatusArrival() async throws {
        let fixture = try Fixture()
        defer { fixture.close() }
        let model = try fixture.model()
        try fixture.writeStatus(name: "CanonicalFixture")

        model.addProjectAtPath(fixture.project.path)

        guard await admitted("successful add/status and exact project arrival", {
            fixture.arguments == [["add", fixture.project.path, "--json"], ["status", "--json"]]
                && model.projects.contains {
                    $0.name == "CanonicalFixture" && $0.workingDir == fixture.project.path
                }
        }) else { return }
        XCTAssertNotEqual(fixture.project.lastPathComponent, "CanonicalFixture",
                          "INVALID: the fixture must distinguish basename from registry name")
        print("CREATED_DROP_ADMITTED actualName=\(model.projects[0].name) actualRoot=\(model.projects[0].workingDir) calls=\(fixture.arguments)")
        XCTAssertEqual(model.pendingWindowCommand, "projectCreatedOpen",
                       "CREATED_PROJECT_HANDOFF_MISSING: successful registration and actual canonical project arrival did not request the final Window handoff")
    }

    func testFailedAddNeverRequestsHandoffOrStatusRefresh() async throws {
        let fixture = try Fixture(addExit: 73)
        defer { fixture.close() }
        let model = try fixture.model()
        let before = model.projects

        model.addProjectAtPath(fixture.project.path)

        guard await admitted("actual refused add completion", {
            fixture.arguments == [["add", fixture.project.path, "--json"]]
                && model.toast?.hasPrefix("Couldn't add ") == true
        }) else { return }
        XCTAssertEqual(model.projects, before)
        XCTAssertNil(model.pendingWindowCommand)
        XCTAssertNil(model.pendingNavigation)
        XCTAssertEqual(fixture.arguments, [["add", fixture.project.path, "--json"]])
    }

    func testAlreadyRegisteredDropRetainsExistingNavigationWithoutAdd() throws {
        let fixture = try Fixture()
        defer { fixture.close() }
        let model = try fixture.model()
        model.projects = [try fixture.projectValue(name: "ExistingCanonicalFixture")]

        model.addProjectAtPath(fixture.project.path)

        XCTAssertEqual(model.pendingNavigation, "ExistingCanonicalFixture")
        XCTAssertNil(model.pendingWindowCommand)
        XCTAssertTrue(fixture.arguments.isEmpty)
    }

    func testStatusRefreshWitnessDecodesCustomNameAtExactDirectory() async throws {
        let fixture = try Fixture()
        defer { fixture.close() }
        let model = try fixture.model()
        try fixture.writeStatus(name: "StatusWitnessFixture")

        model.refreshProjectsFromStatus()

        guard await admitted("actual status argv and decoded assignment", {
            fixture.arguments == [["status", "--json"]]
                && model.projects.count == 1
                && model.projects[0].name == "StatusWitnessFixture"
                && model.projects[0].workingDir == fixture.project.path
        }) else { return }
        XCTAssertNil(model.pendingWindowCommand)
        XCTAssertNil(model.pendingNavigation)
    }

    /// A bounded fixture-completion wait, not a delivery oracle. Semantic
    /// assertions run only after the real fake-CLI ledger/model witness agrees.
    private func admitted(_ witness: String, _ predicate: () -> Bool) async -> Bool {
        let deadline = ProcessInfo.processInfo.systemUptime + 5
        while !predicate(), ProcessInfo.processInfo.systemUptime < deadline {
            do { try await Task.sleep(nanoseconds: 10_000_000) }
            catch { XCTFail("INVALID: fixture wait cancelled: \(witness)"); return false }
        }
        guard predicate() else {
            XCTFail("INVALID: fixture witness not delivered: \(witness)")
            return false
        }
        return true
    }

    @MainActor
    private final class Fixture {
        let root: URL
        let project: URL
        let executable: URL
        let ledger: URL
        let status: URL
        let registration: URL
        let suite: String
        let defaults: UserDefaults

        init(addExit: Int = 0) throws {
            let fixtureRoot = FileManager.default.temporaryDirectory.resolvingSymlinksInPath()
                .appendingPathComponent("created project drop " + UUID().uuidString, isDirectory: true)
            let suiteName = "created-project-drop-baseline-" + UUID().uuidString
            root = fixtureRoot
            project = fixtureRoot.appendingPathComponent("Folder Fixture", isDirectory: true)
            executable = fixtureRoot.appendingPathComponent("fake-commandem")
            ledger = fixtureRoot.appendingPathComponent("argv.tsv")
            status = fixtureRoot.appendingPathComponent("status.json")
            registration = fixtureRoot.appendingPathComponent("registration.json")
            suite = suiteName
            defaults = try XCTUnwrap(ScratchDefaults(suiteName: suiteName), "INVALID: private defaults unavailable")
            defaults.removePersistentDomain(forName: suiteName)
            try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                attributes: [.posixPermissions: 0o700])
            try FileManager.default.createDirectory(at: project, withIntermediateDirectories: false,
                attributes: [.posixPermissions: 0o700])
            try write(Data("name = \"CanonicalFixture\"\n".utf8), to: project.appendingPathComponent("commandem.toml"))
            try write(Data(), to: ledger)
            try writeStatus(name: "CanonicalFixture")
            try write(JSONSerialization.data(withJSONObject: ["project": ["name": "CanonicalFixture", "working_dir": project.path]]), to: registration)
            let script = """
            #!/bin/sh
            {
              for arg in "$@"; do printf '%s\\t' "$arg"; done
              printf '\\n'
            } >> \(Self.quote(ledger.path))
            if [ "$#" -eq 3 ] && [ "$1" = add ] && [ "$2" = \(Self.quote(project.path)) ] && [ "$3" = --json ]; then
              if [ \(addExit) -ne 0 ]; then printf 'fixture add refused\\n' >&2; exit \(addExit); fi
              exec /bin/cat \(Self.quote(registration.path))
            fi
            if [ "$#" -eq 2 ] && [ "$1" = status ] && [ "$2" = --json ]; then
              exec /bin/cat \(Self.quote(status.path))
            fi
            printf 'unexpected fixture invocation\\n' >&2
            exit 94
            """
            try write(Data(script.utf8), to: executable, mode: 0o700)
        }

        func model() throws -> CommandemModel {
            guard !LiveSoak.ownsProjects else {
                XCTFail("INVALID: the live soak owns model.projects")
                throw FixtureError.invalidEnvironment
            }
            let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
                synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
            model.commandemPath = executable.path
            XCTAssertNil(model.pendingWindowCommand, "INVALID: unexpected initial Window command")
            XCTAssertNil(model.pendingNavigation, "INVALID: unexpected initial navigation")
            return model
        }

        func writeStatus(name: String) throws {
            let value: [String: Any] = ["sources": ["polaris": [
                ["name": name, "working_dir": project.path, "bucket": "quiet"]
            ]]]
            try write(JSONSerialization.data(withJSONObject: value), to: status)
        }

        func projectValue(name: String) throws -> CommandemProject {
            let data = try JSONSerialization.data(withJSONObject: ["name": name, "working_dir": project.path])
            return try JSONDecoder().decode(CommandemProject.self, from: data)
        }

        var arguments: [[String]] {
            guard let data = try? Data(contentsOf: ledger) else { return [] }
            return String(decoding: data, as: UTF8.self).split(separator: "\n").map {
                $0.split(separator: "\t", omittingEmptySubsequences: true).map(String.init)
            }
        }

        func close() {
            defaults.removePersistentDomain(forName: suite)
            try? FileManager.default.removeItem(at: root)
        }

        private func write(_ data: Data, to path: URL, mode: Int = 0o600) throws {
            try data.write(to: path)
            try FileManager.default.setAttributes([.posixPermissions: mode], ofItemAtPath: path.path)
        }

        private static func quote(_ value: String) -> String {
            "'" + value.replacingOccurrences(of: "'", with: "'\\''") + "'"
        }

        private enum FixtureError: Error { case invalidEnvironment }
    }
}
