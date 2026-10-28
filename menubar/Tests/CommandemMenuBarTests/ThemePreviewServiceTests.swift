import XCTest
import Darwin
@testable import CommandemMenuBar

/// Production adapters, real subprocess argv/envelopes, isolated support tree.
/// The controller's ordering tests use fakes separately; these do not substitute
/// verificationOverride for the actual ThemeStore lease or persistence path.
@MainActor
final class ThemePreviewServiceTests: XCTestCase {
    private struct Fixture {
        let root: URL
        let cli: URL
        let support: URL
        let marker: URL
        let a: LoadedTheme
        let b: LoadedTheme
        var commands: [String] {
            ((try? String(contentsOf: root.appendingPathComponent("commands"), encoding: .utf8)) ?? "")
                .split(separator: "\n").map(String.init)
        }
        func flag(_ name: String) throws {
            try Data().write(to: root.appendingPathComponent(name))
        }
        func unflag(_ name: String) throws {
            try FileManager.default.removeItem(at: root.appendingPathComponent(name))
        }
    }

    private let preferenceKeys = [ThemePrefs.modeKey, ThemePrefs.accentKey,
                                  ThemePrefs.presetKey, ThemePrefs.toolbarStyleKey,
                                  ChatAppearancePrefs.colorKey, ThemeStore.generationKey]

    private func snapshotPrefs() -> [String: NSObject] {
        Dictionary(uniqueKeysWithValues: preferenceKeys.compactMap { key in
            (UserDefaults.standard.object(forKey: key) as? NSObject).map { (key, $0) }
        })
    }

    private func withFixture<T>(_ body: (Fixture) async throws -> T) async throws -> T {
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("theme-preview-service-" + UUID().uuidString, isDirectory: true)
        let support = root.appendingPathComponent("support", isDirectory: true)
        let themes = support.appendingPathComponent("themes", isDirectory: true)
        try FileManager.default.createDirectory(at: themes, withIntermediateDirectories: true)
        let marker = themes.appendingPathComponent(".active")
        let cli = root.appendingPathComponent("fake-commandem")
        let priorSupport = ProcessInfo.processInfo.environment["COMMANDEM_SUPPORT_DIR"]
        let priorOverride = ThemeStore.verificationOverride
        let priorPreferences = snapshotPrefs()
        setenv("COMMANDEM_SUPPORT_DIR", support.path, 1)
        ThemeStore.verificationOverride = nil
        defer {
            // Any completed test must explicitly release its lease. Acquiring
            // and releasing a fresh lease also cleans up an assertion failure
            // that returned before the test's own cleanup path.
            let cleanupOwner = ThemeStore.acquirePreview()
            ThemeStore.releasePreview(cleanupOwner)
            if let priorSupport { setenv("COMMANDEM_SUPPORT_DIR", priorSupport, 1) }
            else { unsetenv("COMMANDEM_SUPPORT_DIR") }
            for key in preferenceKeys {
                if let value = priorPreferences[key] { UserDefaults.standard.set(value, forKey: key) }
                else { UserDefaults.standard.removeObject(forKey: key) }
            }
            ThemeStore.reload()
            ThemeStore.verificationOverride = priorOverride
            try? FileManager.default.removeItem(at: root)
        }

        func palette(_ name: String, _ background: String) -> [String: Any] {
            ["name": name, "appearance": "dark", "background": background,
             "foreground": "#eeeeee", "accent": "#7c9cff",
             "editor_background": background, "editor_foreground": "#eeeeee",
             "terminal_background": background, "terminal_foreground": "#eeeeee",
             "ansi": Array(repeating: "#666666", count: 16),
             "syntax": ["comment": "#888888", "string": "#eeeeee", "keyword": "#eeeeee",
                        "number": "#eeeeee", "function": "#eeeeee", "type": "#eeeeee",
                        "variable": "#eeeeee", "constant": "#eeeeee"],
             "surfaces": ["base": background, "surface": background, "elevated": background,
                          "sidebar": background, "inset": background]]
        }
        let aObject = palette("Fixture A", "#101820")
        let bObject = palette("Fixture B", "#201810")
        for (id, object) in [("a", aObject), ("b", bObject)] {
            try JSONSerialization.data(withJSONObject: object).write(to: themes.appendingPathComponent(id + ".json"))
            try JSONSerialization.data(withJSONObject: ["theme": object, "active": id == "a"])
                .write(to: root.appendingPathComponent(id + ".response.json"))
        }
        try Data("a\n".utf8).write(to: marker)
        let choices: [[String: String]] = [
            ["id": "a", "name": "Fixture A", "appearance": "dark", "accent": "#7c9cff", "source": "commandem:builtin"],
            ["id": "b", "name": "Fixture B", "appearance": "dark", "accent": "#7c9cff", "source": "fixture"]]
        try JSONSerialization.data(withJSONObject: ["items": choices, "active": "a"])
            .write(to: root.appendingPathComponent("catalog.json"))
        let script = #"""
        #!/bin/sh
        root="${0%/*}"
        printf '%s\n' "$*" >> "$root/commands"
        case "$1:$2" in
          theme:ls)
            if [ -f "$root/fail-catalog" ]; then printf 'fixture-catalog-error\n' >&2; exit 9; fi
            if [ -f "$root/malformed-catalog" ]; then printf '{}\n'; exit 0; fi
            /bin/cat "$root/catalog.json" ;;
          theme:show)
            if [ -f "$root/malformed-show" ]; then printf '{"name":"not-an-envelope"}\n'; exit 0; fi
            /bin/cat "$root/$3.response.json" ;;
          theme:use)
            if [ -f "$root/fail-use" ]; then printf 'fixture-save-refused\n' >&2; exit 9; fi
            if [ -f "$root/hold-use" ]; then
              printf '%s\n' "$$" > "$root/held-child.pid"
              IFS= read -r release < "$root/release.fifo" || exit 65
              printf '%s\n' "$release" > "$root/held-child.received"
              [ "$release" = 'release-fixture-writer' ] || exit 66
            fi
            if [ "$3" = '--none' ]; then /bin/rm -f "$root/support/themes/.active"
            else printf '%s\n' "$3" > "$root/support/themes/.active"; fi ;;
          *) printf 'unexpected-command\n' >&2; exit 64 ;;
        esac
        """#
        try Data(script.utf8).write(to: cli)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: cli.path)
        let a = try JSONDecoder().decode(LoadedTheme.self, from: JSONSerialization.data(withJSONObject: aObject))
        let b = try JSONDecoder().decode(LoadedTheme.self, from: JSONSerialization.data(withJSONObject: bObject))
        ThemeStore.reload()
        XCTAssertEqual(ThemeStore.current, a, "The test must use the actual isolated durable theme.")
        return try await body(Fixture(root: root, cli: cli, support: support, marker: marker, a: a, b: b))
    }

    func testCatalogAndShowEnvelopePreviewThenCancelNeverWriteSelectionOrPreferences() async throws {
        try await withFixture { fixture in
            let before = snapshotPrefs()
            let originalMarker = try Data(contentsOf: fixture.marker)
            let dependencies = ThemeStore.previewDependencies(commandemPath: fixture.cli.path)
            let owner = dependencies.acquire()
            let catalog = try await dependencies.catalog()
            XCTAssertEqual(catalog.activeID, "a")
            XCTAssertEqual(catalog.choices.map(\.id), ["a", "b"])
            let loaded = try await dependencies.palette("b")
            XCTAssertEqual(loaded, fixture.b)
            XCTAssertTrue(dependencies.preview(owner, loaded))
            XCTAssertEqual(ThemeStore.current, fixture.b)
            XCTAssertEqual(ThemeStore.active, fixture.a)
            XCTAssertEqual(try Data(contentsOf: fixture.marker), originalMarker)
            XCTAssertEqual(snapshotPrefs(), before)
            XCTAssertTrue(dependencies.preview(owner, nil))
            XCTAssertNil(ThemeStore.current, "An explicit preset preview must not coalesce back to the authored active theme.")
            XCTAssertEqual(snapshotPrefs(), before)
            dependencies.release(owner)
            XCTAssertEqual(ThemeStore.current, fixture.a)
            XCTAssertEqual(try Data(contentsOf: fixture.marker), originalMarker)
            XCTAssertEqual(snapshotPrefs(), before)
            XCTAssertEqual(fixture.commands, ["theme ls --json", "theme show b --json"])
        }
    }

    func testFailedKeepRetainsLeaseAndPreviewThenRetryPersistsOnceSuccessfully() async throws {
        try await withFixture { fixture in
            let before = snapshotPrefs()
            let dependencies = ThemeStore.previewDependencies(commandemPath: fixture.cli.path)
            let owner = dependencies.acquire()
            XCTAssertTrue(dependencies.preview(owner, fixture.b))
            try fixture.flag("fail-use")
            do {
                try await dependencies.persist(owner, "b")
                XCTFail("A nonzero fake CLI must not count as a successful Keep.")
            } catch { XCTAssertTrue(error.localizedDescription.contains("fixture-save-refused")) }
            XCTAssertTrue(dependencies.owns(owner))
            XCTAssertEqual(ThemeStore.current, fixture.b)
            XCTAssertEqual(ThemeStore.active, fixture.a)
            XCTAssertEqual(try String(contentsOf: fixture.marker, encoding: .utf8), "a\n")
            XCTAssertEqual(snapshotPrefs(), before)
            try fixture.unflag("fail-use")
            try await dependencies.persist(owner, "b")
            XCTAssertFalse(dependencies.owns(owner))
            XCTAssertEqual(ThemeStore.current, fixture.b)
            XCTAssertEqual(ThemeStore.active, fixture.b)
            XCTAssertEqual(try String(contentsOf: fixture.marker, encoding: .utf8), "b\n")
            for key in preferenceKeys where key != ThemeStore.generationKey {
                XCTAssertEqual(UserDefaults.standard.object(forKey: key) as? NSObject, before[key])
            }
            XCTAssertEqual(fixture.commands, ["theme use b", "theme use b"])
        }
    }

    func testKeepAppearanceAndAccentClearsOnlyAuthoredTheme() async throws {
        try await withFixture { fixture in
            let before = snapshotPrefs()
            let dependencies = ThemeStore.previewDependencies(commandemPath: fixture.cli.path)
            let owner = dependencies.acquire()
            XCTAssertTrue(dependencies.preview(owner, nil))
            XCTAssertTrue(FileManager.default.fileExists(atPath: fixture.marker.path))
            XCTAssertEqual(snapshotPrefs(), before)
            try await dependencies.persist(owner, "")
            XCTAssertFalse(FileManager.default.fileExists(atPath: fixture.marker.path))
            XCTAssertNil(ThemeStore.current)
            for key in preferenceKeys where key != ThemeStore.generationKey {
                XCTAssertEqual(UserDefaults.standard.object(forKey: key) as? NSObject, before[key])
            }
            XCTAssertEqual(fixture.commands, ["theme use --none"])
        }
    }

    func testIndependentActivationInvalidatesLeaseAndStaleCancelCannotRestoreIt() async throws {
        try await withFixture { fixture in
            let dependencies = ThemeStore.previewDependencies(commandemPath: fixture.cli.path)
            let owner = dependencies.acquire()
            XCTAssertTrue(dependencies.preview(owner, fixture.a))
            let activated = await ThemeStore.activate("b", commandemPath: fixture.cli.path)
            XCTAssertTrue(activated)
            XCTAssertFalse(dependencies.owns(owner))
            dependencies.release(owner)
            XCTAssertEqual(ThemeStore.current, fixture.b)
            XCTAssertEqual(try String(contentsOf: fixture.marker, encoding: .utf8), "b\n")
            XCTAssertEqual(fixture.commands, ["theme use b"])
        }
    }

    func testCatalogErrorsAndMalformedShowAreReportedInsteadOfSuccess() async throws {
        try await withFixture { fixture in
            let before = snapshotPrefs()
            let dependencies = ThemeStore.previewDependencies(commandemPath: fixture.cli.path)
            try fixture.flag("fail-catalog")
            do { _ = try await dependencies.catalog(); XCTFail("Nonzero catalog command was accepted.") }
            catch { XCTAssertFalse(error.localizedDescription.isEmpty) }
            try fixture.unflag("fail-catalog")
            try fixture.flag("malformed-catalog")
            do { _ = try await dependencies.catalog(); XCTFail("Malformed catalog was accepted as empty success.") }
            catch { XCTAssertFalse(error.localizedDescription.isEmpty) }
            try fixture.flag("malformed-show")
            do { _ = try await dependencies.palette("b"); XCTFail("A bare theme instead of {theme: ...} was accepted.") }
            catch { XCTAssertFalse(error.localizedDescription.isEmpty) }
            XCTAssertEqual(snapshotPrefs(), before)
            XCTAssertEqual(try String(contentsOf: fixture.marker, encoding: .utf8), "a\n")
            XCTAssertEqual(ThemeStore.current, fixture.a)
            XCTAssertEqual(fixture.commands, ["theme ls --json", "theme ls --json", "theme show b --json"])
        }
    }

    private func waitForFile(_ url: URL, timeout: TimeInterval) async -> Bool {
        let deadline = ProcessInfo.processInfo.systemUptime + timeout
        while ProcessInfo.processInfo.systemUptime < deadline {
            if FileManager.default.fileExists(atPath: url.path) { return true }
            try? await Task.sleep(nanoseconds: 10_000_000)
        }
        return FileManager.default.fileExists(atPath: url.path)
    }

    /// O_NONBLOCK makes absence of a reader an ENXIO result, never a blocked
    /// detached worker. F_SETNOSIGPIPE also prevents a disappearing reader from
    /// terminating the XCTest process. Every retry has one monotonic deadline.
    private func releaseFIFO(_ fifo: URL, timeout: TimeInterval) async throws {
        let deadline = ProcessInfo.processInfo.systemUptime + timeout
        var fd: Int32 = -1
        while ProcessInfo.processInfo.systemUptime < deadline {
            fd = Darwin.open(fifo.path, O_WRONLY | O_NONBLOCK)
            if fd >= 0 { break }
            guard errno == ENXIO || errno == EINTR else {
                throw NSError(domain: NSPOSIXErrorDomain, code: Int(errno))
            }
            try? await Task.sleep(nanoseconds: 10_000_000)
        }
        guard fd >= 0 else { throw ThemePreviewSession.Failure("Timed out waiting for the owned fake writer's FIFO reader.") }
        defer { Darwin.close(fd) }
        guard fcntl(fd, F_SETNOSIGPIPE, 1) == 0 else {
            throw NSError(domain: NSPOSIXErrorDomain, code: Int(errno))
        }
        let bytes = Array("release-fixture-writer\n".utf8)
        var offset = 0
        while offset < bytes.count, ProcessInfo.processInfo.systemUptime < deadline {
            let count = bytes.withUnsafeBytes { buffer in
                Darwin.write(fd, buffer.baseAddress!.advanced(by: offset), bytes.count - offset)
            }
            if count > 0 { offset += count; continue }
            guard count < 0, errno == EINTR || errno == EAGAIN else {
                throw NSError(domain: NSPOSIXErrorDomain, code: Int(errno))
            }
            try? await Task.sleep(nanoseconds: 10_000_000)
        }
        guard offset == bytes.count else { throw ThemePreviewSession.Failure("Timed out delivering the fake writer release token.") }
    }

    func testPendingKeepRejectsCompetingWritersAndPreviewAcquisition() async throws {
        try await withFixture { fixture in
            let before = snapshotPrefs()
            let dependencies = ThemeStore.previewDependencies(commandemPath: fixture.cli.path)
            let owner = dependencies.acquire()
            XCTAssertTrue(dependencies.preview(owner, fixture.b))
            let fifo = fixture.root.appendingPathComponent("release.fifo")
            guard mkfifo(fifo.path, 0o600) == 0 else {
                throw NSError(domain: NSPOSIXErrorDomain, code: Int(errno))
            }
            try fixture.flag("hold-use")
            let keepTask = Task { @MainActor in
                try await dependencies.persist(owner, "b")
            }
            // This is an actual child-delivery receipt, rather than an actor
            // scheduling assumption. The shell writes it before blocking in its
            // own builtin read; there is no descendant to orphan on timeout.
            let pidURL = fixture.root.appendingPathComponent("held-child.pid")
            let delivered = await waitForFile(pidURL, timeout: 3)
            XCTAssertTrue(delivered, "The owned child must reach its held persistence branch.")
            if delivered {
                let competingWrite = await ThemeStore.activate("a", commandemPath: fixture.cli.path)
                XCTAssertFalse(competingWrite)
                let competingOwner = ThemeStore.acquirePreview()
                XCTAssertFalse(ThemeStore.ownsPreview(competingOwner))
                XCTAssertTrue(dependencies.owns(owner))
                dependencies.release(owner)
                XCTAssertTrue(dependencies.owns(owner), "A pending Keep must retain ownership until it settles.")
                XCTAssertEqual(snapshotPrefs(), before)
                XCTAssertEqual(try? String(contentsOf: fixture.marker, encoding: .utf8), "a\n")
            }
            // Join the production persistence operation even if the release
            // instrument fails. Its own 15-second capture bound settles the
            // shell and returns an error; no detached blocked open is left.
            var releaseError: Error?
            do { try await releaseFIFO(fifo, timeout: 3) }
            catch { releaseError = error }
            var keepError: Error?
            do { try await keepTask.value }
            catch { keepError = error }
            let received = try? String(contentsOf: fixture.root.appendingPathComponent("held-child.received"), encoding: .utf8)
            XCTAssertEqual(received, "release-fixture-writer\n", "The exact token must be consumed by the actual child.")
            if let rawPID = try? String(contentsOf: pidURL, encoding: .utf8),
               let pid = Int32(rawPID.trimmingCharacters(in: .whitespacesAndNewlines)) {
                let deadline = ProcessInfo.processInfo.systemUptime + 3
                var absent = false
                repeat {
                    errno = 0
                    absent = Darwin.kill(pid, 0) == -1 && errno == ESRCH
                    if absent { break }
                    try? await Task.sleep(nanoseconds: 10_000_000)
                } while ProcessInfo.processInfo.systemUptime < deadline
                XCTAssertTrue(absent, "The owned fake child must be confirmed absent before fixture teardown.")
            } else { XCTFail("The held child PID receipt was missing or invalid.") }
            if let releaseError { throw releaseError }
            if let keepError { throw keepError }
            XCTAssertFalse(dependencies.owns(owner))
            XCTAssertEqual(ThemeStore.current, fixture.b)
            XCTAssertEqual(try String(contentsOf: fixture.marker, encoding: .utf8), "b\n")
            XCTAssertEqual(fixture.commands, ["theme use b"], "A denied competing activation must not spawn another writer.")
        }
    }
}
