import XCTest
@testable import CommandemMenuBar

final class CommandemExecTests: XCTestCase {
    func testEveryProductionCLIResolverDelegatesToCanonicalBundledFirstLookup() throws {
        let menubar = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let sourceRoot = menubar.appendingPathComponent("Sources/CommandemMenuBar", isDirectory: true)
        let resolvers = [
            ("RenderWatch.swift", "private static func commandemBinaryPath() -> String? {"),
            ("ChatTransportAdoption.swift", "static func resolveCommandemPathForLaunch() -> String? {"),
            ("CommandemStream.swift", "private func findCommandem() -> URL? {")
        ]
        for (file, signature) in resolvers {
            let source = try String(contentsOf: sourceRoot.appendingPathComponent(file), encoding: .utf8)
            guard let start = source.range(of: signature),
                  let end = source.range(of: "\n    }", range: start.upperBound..<source.endIndex) else {
                XCTFail("RESOLVER_INVENTORY_INVALID missing resolver body in \(file)")
                continue
            }
            let body = String(source[start.upperBound..<end.lowerBound])
            XCTAssertTrue(body.contains("CommandemExec.commandemBinaryPath()"),
                          "\(file) must use the canonical bundled-first resolver")
            for copiedFallback in ["go/bin", "homebrew/bin", "isExecutableFile"] {
                XCTAssertFalse(body.contains(copiedFallback),
                               "\(file) keeps a private external-only CLI resolver")
            }
        }
    }

    private struct OwnedCLIPaths {
        let root, bundle, helper, developer, resourcesCopy: URL
        var home: String { root.appendingPathComponent("home").path }
    }

    private func ownedCLIPaths() throws -> OwnedCLIPaths {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("bundled-cli-owned-" + UUID().uuidString)
        let bundle = root.appendingPathComponent("Owned Commandem.app", isDirectory: true)
        let helper = bundle.appendingPathComponent("Contents/Helpers/commandem")
        let developer = root.appendingPathComponent("home/go/bin/commandem")
        let resourcesCopy = bundle.appendingPathComponent("Contents/Resources/commandem")
        for directory in [root, helper.deletingLastPathComponent(), developer.deletingLastPathComponent(), resourcesCopy.deletingLastPathComponent()] {
            try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        }
        addTeardownBlock { try FileManager.default.removeItem(at: root) }
        for file in [helper, developer, resourcesCopy] {
            try Data("#!/bin/sh\nexit 73\n".utf8).write(to: file)
            try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: file.path)
        }
        return OwnedCLIPaths(root: root, bundle: bundle, helper: helper, developer: developer, resourcesCopy: resourcesCopy)
    }

    func testPackagedCLIInjectedOwnedBundleUsesTheExecutableInHelpersBeforeDeveloperCopy() throws {
        let fixture = try ownedCLIPaths()
        let resolved = CommandemExec.commandemBinaryPath(home: fixture.home, environment: [:], bundleURL: fixture.bundle)
        XCTAssertEqual(resolved, fixture.helper.path)
        // No executable is launched: this receiver exercises the real default
        // executable predicate on owned files, including a bundle path with spaces.
    }

    func testPackagedCLIInjectedBundleMissingHelperKeepsOwnedDeveloperFallback() throws {
        let fixture = try ownedCLIPaths()
        try FileManager.default.removeItem(at: fixture.helper)
        let resolved = CommandemExec.commandemBinaryPath(home: fixture.home, environment: [:], bundleURL: fixture.bundle)
        XCTAssertEqual(resolved, fixture.developer.path, "a Resources copy must not masquerade as the Helpers executable")
    }

    func testPackagedCLIInjectedBundleNonExecutableHelperKeepsOwnedDeveloperFallback() throws {
        let fixture = try ownedCLIPaths()
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: fixture.helper.path)
        let resolved = CommandemExec.commandemBinaryPath(home: fixture.home, environment: [:], bundleURL: fixture.bundle)
        XCTAssertEqual(resolved, fixture.developer.path)
    }

    // Existing resolver API only: pretend named candidates are executable;
    // never inspect/create a real app bundle or start a subprocess here.
    func testPackagedCLIBundledCopyOutranksDeveloperInstall() {
        let bundled = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/commandem").path
        let home = "/owned-bundle-lookup-home"
        let developer = home + "/go/bin/commandem"
        var checked: [String] = []
        let resolved = CommandemExec.commandemBinaryPath(home: home, environment: [:], isExecutable: { path in
            checked.append(path)
            return path == bundled || path == developer
        })
        XCTAssertEqual(resolved, bundled, "PACKAGED_CLI_MUST_PRECEDE_POSSIBLY_STALE_DEVELOPER_COPY")
        XCTAssertEqual(checked.first, bundled, "BUNDLED_CLI_CANDIDATE_WAS_NEVER_PROBED_FIRST")
        XCTAssertEqual(checked, [bundled], "successful bundled lookup must stop before probing external copies")
    }

    func testPackagedCLIOnlyInstallationResolvesWithoutExternalDeveloperPaths() {
        let bundled = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/commandem").path
        var checked: [String] = []
        let resolved = CommandemExec.commandemBinaryPath(home: "/owned-bundle-only-home", environment: [:], isExecutable: { path in
            checked.append(path)
            return path == bundled
        })
        XCTAssertEqual(resolved, bundled, "PACKAGED_APP_WITH_ONLY_ITS_OWN_CLI_MUST_RESOLVE")
        XCTAssertEqual(checked, [bundled])
    }

    func testPackagedCLIMissingBundledCopyKeepsDeveloperFallback() {
        let home = "/owned-developer-lookup-home"
        let developer = home + "/go/bin/commandem"
        let resolved = CommandemExec.commandemBinaryPath(home: home, environment: [:], isExecutable: { $0 == developer })
        XCTAssertEqual(resolved, developer)
    }

    func testPackagedCLILegacyNameRemainsAvailableAfterCommandemCandidates() {
        let home = "/owned-legacy-lookup-home"
        let legacy = home + "/go/bin/polaris"
        var checked: [String] = []
        let resolved = CommandemExec.commandemBinaryPath(home: home, environment: [:], isExecutable: { path in
            checked.append(path)
            return path == legacy
        })
        XCTAssertEqual(resolved, legacy)
        XCTAssertTrue(checked.contains(home + "/go/bin/commandem"))
        XCTAssertTrue(checked.contains(home + "/.local/bin/commandem"))
        XCTAssertEqual(checked.last, legacy)
    }

    func testPackagedCLIPrivateDemoExactOverrideStillWins() {
        let exact = "/owned-private-demo/bin/commandem"
        var checked: [String] = []
        let environment = ["COMMANDEM_PRIVATE_DEMO": "1", "COMMANDEM_PRIVATE_DEMO_CLI": exact]
        let resolved = CommandemExec.commandemBinaryPath(home: "/owned-demo-lookup-home", environment: environment, isExecutable: { path in
            checked.append(path)
            return true
        })
        XCTAssertEqual(resolved, exact)
        XCTAssertEqual(checked, [exact], "demo isolation must precede bundled and developer candidates")
    }

    func testPackagedCLIPrivateDemoRefusalDoesNotFallThrough() {
        var checked: [String] = []
        let resolved = CommandemExec.commandemBinaryPath(home: "/owned-demo-lookup-home",
            environment: ["COMMANDEM_PRIVATE_DEMO": "1"], isExecutable: { path in
                checked.append(path)
                return true
            })
        XCTAssertNil(resolved)
        XCTAssertTrue(checked.isEmpty, "missing exact demo CLI must not select any ordinary executable")
    }

    func testPackagedCLINoExecutableCandidateStillReturnsNil() {
        let resolved = CommandemExec.commandemBinaryPath(home: "/owned-empty-lookup-home", environment: [:], isExecutable: { _ in false })
        XCTAssertNil(resolved)
    }

    func testCaptureWithNilPath() async {
        let r = await CommandemExec.capture(commandemPath: nil, ["status"])
        XCTAssertFalse(r.ok)
        XCTAssertEqual(r.exitCode, -1)
        XCTAssertTrue(r.output.contains("not resolved"))
    }

    func testCaptureRawEcho() async {
        let r = await CommandemExec.captureRaw(
            binary: "/bin/echo", args: ["hello", "world"], cwd: nil)
        XCTAssertTrue(r.ok)
        XCTAssertEqual(r.exitCode, 0)
        XCTAssertEqual(r.output, "hello world")
    }

    func testCaptureRawExitCode() async {
        let r = await CommandemExec.captureRaw(
            binary: "/bin/sh", args: ["-c", "exit 42"], cwd: nil)
        XCTAssertFalse(r.ok)
        XCTAssertEqual(r.exitCode, 42)
    }

    func testCaptureRawWithCwd() async {
        let r = await CommandemExec.captureRaw(
            binary: "/bin/pwd", args: [], cwd: "/tmp")
        XCTAssertTrue(r.ok)
        XCTAssertTrue(r.output.hasSuffix("/tmp") || r.output.contains("/private/tmp"))
    }

    func testCaptureRawBadBinary() async {
        let r = await CommandemExec.captureRaw(
            binary: "/nonexistent/binary", args: [], cwd: nil)
        XCTAssertFalse(r.ok)
        XCTAssertEqual(r.exitCode, -1)
        XCTAssertTrue(r.output.contains("spawn failed"))
    }

    // stdout and stderr arrive on separate pipes: .output is stdout ONLY
    // (so JSON consumers can't be corrupted by a stderr warning), .stderr
    // carries the diagnostic, .combined concatenates for display.
    func testCaptureRawSeparatesStdoutFromStderr() async {
        let r = await CommandemExec.captureRaw(
            binary: "/bin/sh",
            args: ["-c", "echo real-payload; echo warning-noise 1>&2"],
            cwd: nil)
        XCTAssertTrue(r.ok)
        XCTAssertEqual(r.output, "real-payload")
        XCTAssertEqual(r.stderr, "warning-noise")
        XCTAssertEqual(r.combined, "real-payload\nwarning-noise")
    }

    // The regression this guards: a `--json` payload on stdout must decode
    // even when the child prints a warning to stderr (the old single merged
    // pipe silently no-op'd every such poll tick).
    func testJSONOnStdoutSurvivesStderrNoise() async {
        let r = await CommandemExec.captureRaw(
            binary: "/bin/sh",
            args: ["-c", #"echo 'commandem: reconcile warning' 1>&2; echo '{"ok":true}'"#],
            cwd: nil)
        XCTAssertTrue(r.ok)
        struct Payload: Decodable { let ok: Bool }
        let decoded = r.output.data(using: .utf8)
            .flatMap { try? JSONDecoder().decode(Payload.self, from: $0) }
        XCTAssertEqual(decoded?.ok, true)
        XCTAssertTrue(r.stderr.contains("reconcile warning"))
    }

    func testCombinedFallsBackWhenOneSideEmpty() async {
        let outOnly = await CommandemExec.captureRaw(
            binary: "/bin/echo", args: ["just-stdout"], cwd: nil)
        XCTAssertEqual(outOnly.combined, "just-stdout")
        let errOnly = await CommandemExec.captureRaw(
            binary: "/bin/sh", args: ["-c", "echo just-stderr 1>&2; exit 3"], cwd: nil)
        XCTAssertFalse(errOnly.ok)
        XCTAssertEqual(errOnly.output, "")
        XCTAssertEqual(errOnly.combined, "just-stderr")
    }

    // A child that writes far more than a pipe buffer (64 KiB) to BOTH
    // streams must not deadlock now that the two are read separately.
    func testLargeOutputOnBothPipesDoesNotDeadlock() async {
        let r = await CommandemExec.captureRaw(
            binary: "/bin/sh",
            args: ["-c", "yes A | head -c 200000; yes B | head -c 200000 1>&2"],
            cwd: nil)
        XCTAssertTrue(r.ok)
        XCTAssertGreaterThan(r.output.count, 100_000)
        XCTAssertGreaterThan(r.stderr.count, 100_000)
        XCTAssertTrue(r.output.hasPrefix("A"))
        XCTAssertTrue(r.stderr.hasPrefix("B"))
    }

    func testTimedOutCaptureStopsItsPipeHoldingDescendant() async throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: false)
        defer { try? FileManager.default.removeItem(at: dir) }
        let entered = dir.appendingPathComponent("entered")
        let survived = dir.appendingPathComponent("survived")
        let r = await CommandemExec.captureRaw(binary: "/bin/sh",
            args: ["-c", #"(echo entered > entered; /bin/sleep 2; echo escaped > survived) & exit 0"#],
            cwd: dir.path, timeout: 1)
        XCTAssertEqual(r.exitCode, -1)
        XCTAssertEqual(r.output, "")
        XCTAssertEqual(r.stderr, "Subprocess exceeded its capture timeout.")
        XCTAssertTrue(FileManager.default.fileExists(atPath: entered.path), "the fixture child owned the pipe")
        try await Task.sleep(for: .seconds(2))
        XCTAssertFalse(FileManager.default.fileExists(atPath: survived.path), "the expired capture left its descendant alive")
    }

    func testResultOkMatchesExitCode() async {
        let success = await CommandemExec.captureRaw(
            binary: "/usr/bin/true", args: [], cwd: nil)
        XCTAssertTrue(success.ok)
        XCTAssertEqual(success.exitCode, 0)

        let failure = await CommandemExec.captureRaw(
            binary: "/usr/bin/false", args: [], cwd: nil)
        XCTAssertFalse(failure.ok)
        XCTAssertNotEqual(failure.exitCode, 0)
    }
}
