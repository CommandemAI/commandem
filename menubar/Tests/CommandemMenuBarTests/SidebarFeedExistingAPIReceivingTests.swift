import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

// DRAFT ONLY. Ordinary full-suite wrappers own their fresh isolated child.
// Only testOwnedSidebarReceiverChildEntry skips outside that owned child.
// No new product API, gate change, installed app or owner-state fallback.
// Expected REDs and existing GREEN opposites are specified in CRITERIA.md.
@MainActor
final class SidebarFeedExistingAPIReceivingTests: XCTestCase {
    private static let mixed = #"[{"name":"fixture-attention","working_dir":"/fixture/attention","bucket":"attention","suggest":"Review the fixture plan"},{"name":"fixture-active","working_dir":"/fixture/active","bucket":"active"},{"name":"fixture-idle","working_dir":"/fixture/idle","bucket":"quiet"}]"#
    private static let projectError = #"[{"name":"fixture-broken","working_dir":"/fixture/broken","bucket":"attention","error":"owned project check failed","suggest":"Debug the error in fixture-broken"}]"#
    private static let cached = #", "stale":true,"as_of":"2000-01-02T03:04:05Z""#

    private static func invalid(_ reason: String) -> NSError {
        NSError(domain: "SidebarReceiverInstrument", code: 1,
                userInfo: [NSLocalizedDescriptionKey: "INSTRUMENT_INVALID: " + reason])
    }

    private static func admittedChildRoot() throws -> URL {
        let env = ProcessInfo.processInfo.environment
        guard let path = env["COMMANDEM_SIDEBAR_RECEIVER_ROOT"] else {
            throw invalid("fresh process binding mismatched: ROOT_present")
        }
        typealias DirectoryIdentity = (device: dev_t, inode: ino_t)
        func ownedDirectory(_ candidate: String) -> DirectoryIdentity? {
            var info = stat()
            guard Darwin.lstat(candidate, &info) == 0,
                  info.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR),
                  info.st_uid == geteuid(), info.st_mode & mode_t(0o7777) == mode_t(0o700) else { return nil }
            return (info.st_dev, info.st_ino)
        }
        func physical(_ candidate: String) -> String? {
            guard let pointer = Darwin.realpath(candidate, nil) else { return nil }
            defer { free(pointer) }
            return String(cString: pointer)
        }
        func sameDevice(_ a: DirectoryIdentity?, _ b: DirectoryIdentity?) -> Bool {
            guard let a, let b else { return false }; return a.device == b.device
        }
        func sameInode(_ a: DirectoryIdentity?, _ b: DirectoryIdentity?) -> Bool {
            guard let a, let b else { return false }; return a.inode == b.inode
        }
        let privatePrefix = "/private/tmp/commandem-sidebar-receivers-"
        guard path.hasPrefix(privatePrefix) else { throw invalid("fresh process binding mismatched: ROOT_private_prefix") }
        let tmpAlias = String(path.dropFirst("/private".count))
        let normalizedRoot = URL(fileURLWithPath: path).resolvingSymlinksInPath().path
        let expectedHome = path + "/home", foundationHome = NSHomeDirectory()
        let rootIdentity = ownedDirectory(path), rootAliasIdentity = ownedDirectory(tmpAlias)
        let expectedHomeIdentity = ownedDirectory(expectedHome), foundationHomeIdentity = ownedDirectory(foundationHome)
        let rootSameDevice = sameDevice(rootIdentity, rootAliasIdentity)
        let rootSameInode = sameInode(rootIdentity, rootAliasIdentity)
        let homeSameDevice = sameDevice(expectedHomeIdentity, foundationHomeIdentity)
        let homeSameInode = sameInode(expectedHomeIdentity, foundationHomeIdentity)
        let rootAliasExact = normalizedRoot == tmpAlias && rootSameDevice && rootSameInode
            && physical(tmpAlias) == path
        let homeSpellingAdmitted = foundationHome == expectedHome || foundationHome == tmpAlias + "/home"
        let homeIdentityAdmitted = homeSpellingAdmitted && homeSameDevice && homeSameInode
            && physical(foundationHome) == expectedHome
        // Fixed boolean witnesses prove the exact OS alias identity without
        // disclosing any observed path, environment value, device or inode.
        let identityFacts: [(String, Bool)] = [
            ("ROOT_normalized_is_tmp_alias", normalizedRoot == tmpAlias),
            ("HOME_is_tmp_alias", foundationHome == tmpAlias + "/home"),
            ("ROOT_alias_same_device", rootSameDevice), ("ROOT_alias_same_inode", rootSameInode),
            ("HOME_same_device", homeSameDevice), ("HOME_same_inode", homeSameInode),
            ("ROOT_lstat_owned_directory", rootIdentity != nil),
            ("HOME_expected_lstat_owned_directory", expectedHomeIdentity != nil),
            ("HOME_actual_lstat_owned_directory", foundationHomeIdentity != nil),
            ("ROOT_posix_is_expected", physical(path) == path),
            ("HOME_posix_is_expected", physical(foundationHome) == expectedHome),
        ]
        let diagnostic = "SIDEBAR_RECEIVER_IDENTITY " + identityFacts.map { "\($0.0)=\($0.1)" }.joined(separator: " ") + "\n"
        try FileHandle.standardError.write(contentsOf: Data(diagnostic.utf8))
        // HOME/support/environment bindings stay exact. Foundation's sole
        // accepted alternate spelling is the /tmp alias of this same owned
        // root/home, with strict no-symlink leaf, owner, mode and POSIX identity.
        let bindings: [(String, Bool)] = [
            ("CHILD_arm", env["COMMANDEM_SIDEBAR_RECEIVER_CHILD"] == "1"),
            ("ROOT_private_prefix", path.hasPrefix(privatePrefix)),
            ("ROOT_physical", physical(path) == path && rootIdentity != nil),
            ("ROOT_foundation_identity", normalizedRoot == path || rootAliasExact),
            ("HOME", env["HOME"] == path + "/home"),
            ("NSHomeDirectory", homeIdentityAdmitted),
            ("CFFIXED_USER_HOME", env["CFFIXED_USER_HOME"] == path + "/home"),
            ("COMMANDEM_HOME", env["COMMANDEM_HOME"] == path + "/support"),
            ("POLARIS_HOME", env["POLARIS_HOME"] == path + "/support"),
            ("COMMANDEM_SUPPORT_DIR", env["COMMANDEM_SUPPORT_DIR"] == path + "/support"),
            ("POLARIS_SUPPORT_DIR", env["POLARIS_SUPPORT_DIR"] == path + "/support"),
            ("TMPDIR", env["TMPDIR"] == path + "/tmp"),
            ("PATH", env["PATH"] == "/usr/bin:/bin"),
            ("NO_COMMANDEM_SOAK", env["COMMANDEM_SOAK"] == nil),
            ("NO_COMMANDEM_LIVE_SNAPSHOT", env["COMMANDEM_LIVE_SNAPSHOT"] == nil),
            ("NO_COMMANDEM_PRIVATE_DEMO", env["COMMANDEM_PRIVATE_DEMO"] == nil),
        ]
        let mismatched = bindings.filter { !$0.1 }.map { $0.0 }
        guard mismatched.isEmpty else {
            throw invalid("fresh process binding mismatched: " + mismatched.joined(separator: ","))
        }
        let root = URL(fileURLWithPath: path, isDirectory: true)
        for relative in ["", "home", "tmp", "support", "providers", "providers/codex", "providers/claude"] {
            let directory = relative.isEmpty ? path : path + "/" + relative
            guard physical(directory) == directory, ownedDirectory(directory) != nil else {
                throw invalid("private directory physical identity/owner/mode")
            }
        }
        let receipt = Dictionary(uniqueKeysWithValues: identityFacts + bindings + [("private_directories_admitted", true)])
        let receiptData = try JSONSerialization.data(withJSONObject: receipt, options: [.sortedKeys])
        guard receiptData.count <= 8192 else { throw invalid("bounded admission receipt exceeded") }
        let receiptFile = root.appendingPathComponent("admission.json")
        try receiptData.write(to: receiptFile, options: [.atomic])
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: receiptFile.path)
        return root
    }

    private enum ReceiverCase: String {
        case cachedReconnect, unknownFreshness, coldCached, healthyEmpty
        case genuineProjectError, helloCacheRecovery, monitorOnlyError
        case failedReconnect, exitAfterSnapshot
        case liveIncomplete, statusIncomplete, statusEmpty, invalidAvailability
    }

    // These nine are ordinary, mandatory suite tests. Every wrapper creates
    // its own root; none expects an externally supplied environment or skips.
    func testReconnectCachedEmptyAndAllErrorCannotReplaceKnownSections() throws {
        try runOwnedCase(.cachedReconnect)
    }
    func testUnknownFreshnessCannotReplaceKnownSections() throws {
        try runOwnedCase(.unknownFreshness)
    }
    func testColdCachedSnapshotIsAdmittedAndDisclosed() throws {
        try runOwnedCase(.coldCached)
    }
    func testHealthyFreshEmptyRegistryReallyClearsSections() throws {
        try runOwnedCase(.healthyEmpty)
    }
    func testFreshExplicitProjectErrorRemainsActionable() throws {
        try runOwnedCase(.genuineProjectError)
    }
    func testHelloAndRepeatedCacheKeepOutOfDateCaptionUntilFreshRecovery() throws {
        try runOwnedCase(.helloCacheRecovery)
    }
    func testMonitorDecodeFailureDoesNotInvalidateAcceptedProjectData() throws {
        try runOwnedCase(.monitorOnlyError)
    }
    func testFailedReconnectRetainsKnownSectionsAndExplainsNoOutputExit() throws {
        try runOwnedCase(.failedReconnect)
    }
    func testChildExitAfterActualSnapshotRetainsSectionsAndExplainsExit() throws {
        try runOwnedCase(.exitAfterSnapshot)
    }
    func testTypedIncompletePolarisStreamRetainsCachedMixedSections() throws {
        try runOwnedCase(.liveIncomplete)
    }
    func testTypedIncompletePolarisStatusRetainsCachedMixedSections() throws {
        try runOwnedCase(.statusIncomplete)
    }
    func testActualHealthyEmptyStatusShapeClearsKnownSections() throws {
        try runOwnedCase(.statusEmpty)
    }
    func testPresentUnknownAvailabilityDoesNotBehaveLikeAbsentMetadata() throws {
        try runOwnedCase(.invalidAvailability)
    }

    private func runOwnedCase(_ selected: ReceiverCase) throws {
        guard ProcessInfo.processInfo.environment["COMMANDEM_SIDEBAR_RECEIVER_CHILD"] == nil else {
            throw Self.invalid("parent wrapper selected inside child")
        }
        let root = URL(fileURLWithPath: "/private/tmp", isDirectory: true)
            .appendingPathComponent("commandem-sidebar-receivers-" + UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        var closed = false, passed = false
        defer {
            if closed && passed { try? FileManager.default.removeItem(at: root) }
            else { print("SIDEBAR_RECEIVER_EVIDENCE_RETAINED case=\(selected.rawValue) root=\(root.path)") }
        }
        for relative in ["home", "tmp", "support", "providers", "providers/codex", "providers/claude"] {
            try FileManager.default.createDirectory(at: root.appendingPathComponent(relative),
                withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        }
        // Match ChatReconnectCheckpointStoreTests' loaded-framework lookup.
        let framework = Bundle(for: XCTestCase.self).bundleURL.path
        guard let marker = framework.range(of: "/Contents/Developer/") else {
            throw Self.invalid("matching loaded XCTest developer directory missing")
        }
        let developer = String(framework[..<marker.lowerBound]) + "/Contents/Developer"
        let xctest = developer + "/usr/bin/xctest"
        guard FileManager.default.isExecutableFile(atPath: xctest) else {
            throw Self.invalid("matching loaded XCTest launcher missing")
        }
        var repository = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
        while repository.path != "/", !FileManager.default.fileExists(atPath:
            repository.appendingPathComponent("scripts/native-qualification/snapshot-child.py").path) {
            repository.deleteLastPathComponent()
        }
        guard repository.path != "/" else { throw Self.invalid("existing owned child watchdog missing") }
        func quote(_ text: String) -> String {
            "'" + text.replacingOccurrences(of: "'", with: "'\\''") + "'"
        }
        // The exec shim adds XCTest selection arguments without changing the
        // existing lifetime runner. exec preserves the runner-owned group.
        let shim = root.appendingPathComponent("owned-xctest")
        let selection = String(reflecting: Self.self) + "/testOwnedSidebarReceiverChildEntry"
        // The shared watchdog intentionally discards renderer output. Retain
        // this owned child's launch/loader diagnostics privately before exec.
        // RLIMIT_FSIZE bounds each file to 128 shell blocks (at most 128KiB
        // with either 512- or 1024-byte shell units); exceeding it fails the
        // child rather than turning truncated output into a passing receiver.
        let stdout = root.appendingPathComponent("child.stdout.log")
        let stderr = root.appendingPathComponent("child.stderr.log")
        let script = "#!/bin/sh\numask 077\nexec > " + quote(stdout.path)
            + " 2> " + quote(stderr.path) + " || exit 94\nulimit -f 128 || exit 95\nexec "
            + [xctest, "-XCTest", selection,
            Bundle(for: Self.self).bundleURL.path].map(quote).joined(separator: " ") + "\n"
        try Data(script.utf8).write(to: shim, options: [.withoutOverwriting])
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: shim.path)
        // No inherited credentials, provider settings, real support paths,
        // loader overrides, demo/soak flags or parent test-selection flags.
        let env = ["PATH": "/usr/bin:/bin", "LANG": "C", "LC_ALL": "C",
            "HOME": root.appendingPathComponent("home").path,
            "CFFIXED_USER_HOME": root.appendingPathComponent("home").path,
            "TMPDIR": root.appendingPathComponent("tmp").path,
            "COMMANDEM_HOME": root.appendingPathComponent("support").path,
            "POLARIS_HOME": root.appendingPathComponent("support").path,
            "COMMANDEM_SUPPORT_DIR": root.appendingPathComponent("support").path,
            "POLARIS_SUPPORT_DIR": root.appendingPathComponent("support").path,
            "CODEX_HOME": root.appendingPathComponent("providers/codex").path,
            "CLAUDE_CONFIG_DIR": root.appendingPathComponent("providers/claude").path,
            "COMMANDEM_NO_DOTENV": "1", "DEVELOPER_DIR": developer,
            "COMMANDEM_SIDEBAR_RECEIVER_CHILD": "1",
            "COMMANDEM_SIDEBAR_RECEIVER_CASE": selected.rawValue,
            "COMMANDEM_SIDEBAR_RECEIVER_ROOT": root.path]
        let result = try SnapshotChildLifetime.run(executable: shim, environment: env,
            repository: repository, receiptURL: root.appendingPathComponent("lifetime.json"),
            timeout: 10, receivingTimeout: 30, cleanupReceivingTimeout: 10)
        closed = result.receipt.renderer_reaped && result.receipt.guardian_reaped
            && result.receipt.owned_group_absent && result.receipt.cleanup_status == "closed"
        XCTAssertTrue(closed, "Owned child/group closure must be independently attested")
        XCTAssertEqual(result.receipt.outcome, "child_exit")
        XCTAssertEqual(result.watchdogStatus, 0, "Owned receiver failed; retained observations identify actual state")
        XCTAssertEqual(result.receipt.renderer_returncode, 0)
        guard let entry = try? String(contentsOf: root.appendingPathComponent("entry"), encoding: .utf8),
              let finished = try? String(contentsOf: root.appendingPathComponent("finished"), encoding: .utf8) else {
            throw Self.invalid("selected child entry/finish receipt missing; private evidence retained")
        }
        XCTAssertEqual(entry, selected.rawValue, "Selected child test must actually execute")
        XCTAssertEqual(finished, selected.rawValue, "Selected receiver must actually return")
        for name in ["admission.json", "executable-admission.json"] {
            let file = root.appendingPathComponent(name)
            if name == "executable-admission.json", !FileManager.default.fileExists(atPath: file.path) { continue }
            let descriptor = Darwin.open(file.path, O_RDONLY | O_NOFOLLOW | O_CLOEXEC)
            guard descriptor >= 0 else { throw Self.invalid("private admission receipt missing") }
            let handle = FileHandle(fileDescriptor: descriptor, closeOnDealloc: true)
            var info = stat()
            guard Darwin.fstat(descriptor, &info) == 0, info.st_mode & mode_t(S_IFMT) == mode_t(S_IFREG),
                  info.st_uid == geteuid(), info.st_mode & mode_t(0o7777) == mode_t(0o600),
                  info.st_nlink == 1, info.st_size > 0, info.st_size <= 8192 else {
                throw Self.invalid("private admission receipt identity/size")
            }
            let raw = try handle.read(upToCount: 8193) ?? Data()
            try handle.close()
            guard raw.count == info.st_size, raw.count <= 8192,
                  let line = String(data: raw, encoding: .utf8) else {
                throw Self.invalid("bounded admission receipt incomplete")
            }
            _ = try JSONDecoder().decode([String: Bool].self, from: raw)
            print("SIDEBAR_RECEIVER_ADMISSION case=\(selected.rawValue) receipt=\(name) \(line)")
        }
        passed = closed && result.receipt.outcome == "child_exit"
            && result.watchdogStatus == 0 && result.receipt.renderer_returncode == 0
            && entry == selected.rawValue && finished == selected.rawValue
    }

    // The only named helper skip: ordinary full runs still execute all nine
    // wrappers above. A supplied but invalid child arm fails, never skips.
    func testOwnedSidebarReceiverChildEntry() async throws {
        let env = ProcessInfo.processInfo.environment
        guard let arm = env["COMMANDEM_SIDEBAR_RECEIVER_CHILD"] else {
            throw XCTSkip("owned child entry; all nine mandatory parent wrappers execute it")
        }
        guard arm == "1", let raw = env["COMMANDEM_SIDEBAR_RECEIVER_CASE"],
              let selected = ReceiverCase(rawValue: raw),
              let path = env["COMMANDEM_SIDEBAR_RECEIVER_ROOT"],
              path.hasPrefix("/private/tmp/commandem-sidebar-receivers-") else {
            throw Self.invalid("invalid explicit child arm/case/root")
        }
        let root = try Self.admittedChildRoot()
        try Data(raw.utf8).write(to: root.appendingPathComponent("entry"), options: [.withoutOverwriting])
        switch selected {
        case .cachedReconnect: try receiveCachedReconnect()
        case .unknownFreshness: try receiveUnknownFreshness()
        case .coldCached: try receiveColdCached()
        case .healthyEmpty: try receiveHealthyEmpty()
        case .genuineProjectError: try receiveGenuineProjectError()
        case .helloCacheRecovery: try receiveHelloCacheRecovery()
        case .monitorOnlyError: try receiveMonitorOnlyError()
        case .failedReconnect: try await receiveFailedReconnect()
        case .exitAfterSnapshot: try await receiveExitAfterSnapshot()
        case .liveIncomplete: try receiveLiveIncomplete()
        case .statusIncomplete: try await receiveStatusIncomplete()
        case .statusEmpty: try await receiveStatusEmpty()
        case .invalidAvailability: try receiveInvalidAvailability()
        }
        try Data(raw.utf8).write(to: root.appendingPathComponent("finished"), options: [.withoutOverwriting])
    }

    @MainActor private final class Fixture {
        let root: URL
        let home: URL
        let executable: URL
        let peer: URL
        let defaults: UserDefaults
        let suite = "sidebar-existing-api-" + UUID().uuidString
        let previousDefaults: UserDefaults?
        let model: CommandemModel
        let stream: CommandemStream
        private var observations: [[String: Any]] = []

        init() throws {
            root = try SidebarFeedExistingAPIReceivingTests.admittedChildRoot()
            home = root.appendingPathComponent("home", isDirectory: true)
            executable = home.appendingPathComponent("go/bin/commandem")
            peer = root.appendingPathComponent("peer-" + UUID().uuidString, isDirectory: true)
            try FileManager.default.createDirectory(at: peer, withIntermediateDirectories: false,
                                                    attributes: [.posixPermissions: 0o700])
            defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
            previousDefaults = TestPrefsOverride.active
            TestPrefsOverride.active = defaults
            // runOnce otherwise consults .standard here. Prime this process's
            // supervisor using the owned suite, with restoration explicitly off.
            WebServerPrefs.setKeepAvailable(false, defaults: defaults)
            _ = WebServerSupervisor.shared.restoreIfEnabled(commandemPath: nil, boundURL: "",
                                                            defaults: defaults)
            model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
                                   synchronizeManifestPreferences: false)
            let diagnosticsURL = root.appendingPathComponent("support/render_storms.log")
            stream = CommandemStream(model: model, diagnosticsSink: { line in
                RenderWatch.persistForTesting(line, to: diagnosticsURL)
            })
            model.streamConnected = true
        }

        func close() {
            stream.stop()
            TestPrefsOverride.active = previousDefaults
            defaults.removePersistentDomain(forName: suite)
        }

        func capture() throws {
            let caption = ConnectionStatusBar.text(for: model)
            guard observations.count < 32, caption.utf8.count <= 512 else {
                throw SidebarFeedExistingAPIReceivingTests.invalid("bounded receiver observation exceeded")
            }
            observations.append(["seq": observations.count, "connected": model.streamConnected,
                "caption": caption, "last_error_present": model.lastError != nil,
                "projects": model.projects.map(\.name),
                "attention": model.attentionProjects.map(\.name),
                "active": model.activeProjects.map(\.name), "quiet": model.quietProjects.map(\.name)])
            let data = try JSONSerialization.data(withJSONObject: observations, options: [.sortedKeys])
            guard data.count <= 65536 else {
                throw SidebarFeedExistingAPIReceivingTests.invalid("bounded receiver evidence exceeded")
            }
            let file = root.appendingPathComponent("observations.json")
            try data.write(to: file, options: [.atomic])
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: file.path)
        }

        func deliver(_ projects: String, metadata: String = "") {
            stream.handle(line: Data("{\"event\":\"snapshot\",\"projects\":\(projects)\(metadata)}".utf8))
            XCTAssertNoThrow(try capture(), "INSTRUMENT_INVALID: actual snapshot receiver evidence")
        }

        func seed() {
            deliver(SidebarFeedExistingAPIReceivingTests.mixed)
        }

        func installPeer(exit: Int, snapshot: Bool, statusPayload: String? = nil) throws {
            func quote(_ text: String) -> String {
                "'" + text.replacingOccurrences(of: "'", with: "'\\''") + "'"
            }
            try FileManager.default.createDirectory(at: executable.deletingLastPathComponent(),
                withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
            let payload = statusPayload ?? ("{\"event\":\"snapshot\",\"projects\":" + SidebarFeedExistingAPIReceivingTests.mixed + "}")
            // Shell builtins only, no descendants, blocking reads or providers.
            // The external parent still gives the whole XCTest worker a bound.
            let script = """
            #!/bin/sh
            umask 077
            fixture=\(quote(peer.path))
            [ "$1" = \(statusPayload == nil ? "stream" : "status") ] || exit 91
            [ "$HOME" = \(quote(home.path)) ] || exit 92
            [ "$COMMANDEM_SUPPORT_DIR" = \(quote(root.appendingPathComponent("support").path)) ] || exit 93
            printf '%s\\n' "$@" > "$fixture/argv"
            printf admitted > "$fixture/environment-ok"
            trap 'printf closed > "$fixture/closed"' EXIT
            printf '%s\\n' 'owned stderr sentinel' >&2
            \((snapshot || statusPayload != nil) ? "printf '%s\\n' " + quote(payload) : ":")
            exit \(exit)
            """
            try script.write(to: executable, atomically: true, encoding: .utf8)
            try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)
            let expected = executable.path
            guard expected.hasPrefix("/private/tmp/commandem-sidebar-receivers-"),
                  let resolved = CommandemExec.commandemBinaryPath() else {
                throw SidebarFeedExistingAPIReceivingTests.invalid("owned CLI resolver/private path missing")
            }
            let alias = String(expected.dropFirst("/private".count))
            func physical(_ path: String) -> String? {
                guard let pointer = Darwin.realpath(path, nil) else { return nil }
                defer { free(pointer) }; return String(cString: pointer)
            }
            var expectedInfo = stat(), resolvedInfo = stat()
            let expectedOwned = Darwin.lstat(expected, &expectedInfo) == 0
                && expectedInfo.st_mode & mode_t(S_IFMT) == mode_t(S_IFREG)
                && expectedInfo.st_uid == geteuid() && expectedInfo.st_nlink == 1
                && expectedInfo.st_mode & mode_t(0o7777) == mode_t(0o700)
                && FileManager.default.isExecutableFile(atPath: expected)
            let resolvedOwned = Darwin.lstat(resolved, &resolvedInfo) == 0
                && resolvedInfo.st_mode & mode_t(S_IFMT) == mode_t(S_IFREG)
                && resolvedInfo.st_uid == geteuid() && resolvedInfo.st_nlink == 1
                && resolvedInfo.st_mode & mode_t(0o7777) == mode_t(0o700)
                && FileManager.default.isExecutableFile(atPath: resolved)
            let sameDevice = expectedOwned && resolvedOwned && expectedInfo.st_dev == resolvedInfo.st_dev
            let sameInode = expectedOwned && resolvedOwned && expectedInfo.st_ino == resolvedInfo.st_ino
            let samePhysical = physical(expected) == expected && physical(resolved) == expected
            let admitted = (resolved == expected || resolved == alias)
                && expectedOwned && resolvedOwned && sameDevice && sameInode && samePhysical
            let facts = ["resolved_is_tmp_alias": resolved == alias,
                "expected_regular_owned_executable": expectedOwned,
                "resolved_regular_owned_executable": resolvedOwned,
                "same_device": sameDevice, "same_inode": sameInode,
                "same_posix_identity": samePhysical, "executable_admitted": admitted]
            let receipt = try JSONSerialization.data(withJSONObject: facts, options: [.sortedKeys])
            guard receipt.count <= 8192 else {
                throw SidebarFeedExistingAPIReceivingTests.invalid("bounded executable admission receipt exceeded")
            }
            let file = root.appendingPathComponent("executable-admission.json")
            try receipt.write(to: file, options: [.atomic])
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: file.path)
            guard admitted else {
                throw SidebarFeedExistingAPIReceivingTests.invalid("owned CLI resolver identity refused")
            }
        }

        func requirePeerDelivery(expectedArgs: [String]? = nil) throws {
            let args = try String(contentsOf: peer.appendingPathComponent("argv"), encoding: .utf8)
                .split(separator: "\n").map(String.init)
            XCTAssertEqual(args, expectedArgs ?? CommandemStream.streamArguments)
            XCTAssertTrue(FileManager.default.fileExists(atPath: peer.appendingPathComponent("environment-ok").path))
            XCTAssertTrue(FileManager.default.fileExists(atPath: peer.appendingPathComponent("closed").path))
        }
    }

    private func requireMixed(_ f: Fixture, file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertNoThrow(try f.capture(), "INSTRUMENT_INVALID: receiver evidence", file: file, line: line)
        XCTAssertEqual(f.model.attentionProjects.map(\.name), ["fixture-attention"], file: file, line: line)
        XCTAssertEqual(f.model.activeProjects.map(\.name), ["fixture-active"], file: file, line: line)
        XCTAssertEqual(f.model.quietProjects.map(\.name), ["fixture-idle"], file: file, line: line)
        XCTAssertEqual(f.model.attentionProjects.first?.suggest, "Review the fixture plan", file: file, line: line)
    }

    private func requireOutOfDate(_ f: Fixture, file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertNoThrow(try f.capture(), "INSTRUMENT_INVALID: receiver evidence", file: file, line: line)
        let caption = ConnectionStatusBar.text(for: f.model).lowercased()
        XCTAssertTrue(caption.contains("out of date"), "Missing retained-data status: \(caption)", file: file, line: line)
        XCTAssertTrue(caption.contains("since"), "Missing first-outage time: \(caption)", file: file, line: line)
    }

    private func waitForPeer(_ f: Fixture, _ predicate: @MainActor () -> Bool) async throws {
        let deadline = ContinuousClock.now.advanced(by: .seconds(2))
        while ContinuousClock.now < deadline {
            if FileManager.default.fileExists(atPath: f.peer.appendingPathComponent("closed").path),
               !f.model.streamConnected, predicate() { return }
            try await Task.sleep(nanoseconds: 10_000_000)
        }
        throw Self.invalid("owned finite peer did not reach model/EOF receiver within bound")
    }

    private func receiveCachedReconnect() throws {
        let f = try Fixture(); defer { f.close() }
        for cachedRows in ["[]", Self.projectError] {
            f.seed(); requireMixed(f)
            let before = f.model.projects
            f.deliver(cachedRows, metadata: Self.cached)
            XCTAssertEqual(f.model.projects, before, "Cached reconnect replaced last accepted project rows")
            requireMixed(f); requireOutOfDate(f)
        }
    }

    private func receiveUnknownFreshness() throws {
        let f = try Fixture(); defer { f.close() }
        f.seed(); requireMixed(f)
        f.deliver("[]", metadata: #", "stale":"unknown""#)
        requireMixed(f); requireOutOfDate(f)
    }

    private func receiveColdCached() throws {
        let f = try Fixture(); defer { f.close() }
        XCTAssertTrue(f.model.projects.isEmpty)
        f.deliver(Self.mixed, metadata: Self.cached)
        requireMixed(f); requireOutOfDate(f)
    }

    private func receiveHealthyEmpty() throws {
        let f = try Fixture(); defer { f.close() }
        f.seed(); requireMixed(f)
        f.deliver("[]")
        XCTAssertTrue(f.model.projects.isEmpty)
        XCTAssertTrue(f.model.attentionProjects.isEmpty)
        XCTAssertTrue(f.model.activeProjects.isEmpty)
        XCTAssertTrue(f.model.quietProjects.isEmpty)
        XCTAssertFalse(ConnectionStatusBar.text(for: f.model).lowercased().contains("out of date"))
    }

    private func receiveGenuineProjectError() throws {
        let f = try Fixture(); defer { f.close() }
        f.seed(); requireMixed(f)
        f.deliver(Self.projectError)
        XCTAssertEqual(f.model.projects.map(\.name), ["fixture-broken"])
        XCTAssertEqual(f.model.attentionProjects.map(\.name), ["fixture-broken"])
        XCTAssertEqual(f.model.attentionProjects.first?.error, "owned project check failed")
        XCTAssertEqual(f.model.attentionProjects.first?.suggest, "Debug the error in fixture-broken")
        XCTAssertFalse(ConnectionStatusBar.text(for: f.model).lowercased().contains("out of date"))
    }

    private func receiveHelloCacheRecovery() throws {
        let f = try Fixture(); defer { f.close() }
        f.seed(); requireMixed(f)
        f.deliver("[]", metadata: Self.cached)
        requireOutOfDate(f)
        let firstCaption = ConnectionStatusBar.text(for: f.model)
        f.stream.handle(line: Data(#"{"event":"hello","schema_version":2}"#.utf8))
        XCTAssertEqual(ConnectionStatusBar.text(for: f.model), firstCaption)
        f.deliver("[]", metadata: Self.cached)
        XCTAssertEqual(ConnectionStatusBar.text(for: f.model), firstCaption)
        f.seed(); requireMixed(f)
        XCTAssertFalse(ConnectionStatusBar.text(for: f.model).lowercased().contains("out of date"))
    }

    private func receiveMonitorOnlyError() throws {
        let f = try Fixture(); defer { f.close() }
        f.seed(); requireMixed(f)
        f.stream.handle(line: Data(#"{"event":"monitor_snapshot","snapshot":"malformed"}"#.utf8))
        requireMixed(f)
        XCTAssertFalse(ConnectionStatusBar.text(for: f.model).lowercased().contains("out of date"))
    }

    private func receiveFailedReconnect() async throws {
        let f = try Fixture(); defer { f.close() }
        f.seed(); requireMixed(f)
        let before = f.model.projects
        try f.installPeer(exit: 17, snapshot: false)
        f.stream.start()
        try await waitForPeer(f) { f.model.lastError != nil }
        try f.requirePeerDelivery()
        XCTAssertEqual(f.model.projects, before, "Failed reconnect alone must not remove projects")
        requireMixed(f); requireOutOfDate(f)
        let caption = ConnectionStatusBar.text(for: f.model).lowercased()
        XCTAssertTrue(caption.contains("reconnect"))
        XCTAssertTrue(caption.contains("exit 17"), "Caption must identify the observed no-output exit")
        XCTAssertFalse(caption.contains("owned stderr sentinel"), "Raw stderr is not product context")
    }

    private func receiveExitAfterSnapshot() async throws {
        let f = try Fixture(); defer { f.close() }
        try f.installPeer(exit: 7, snapshot: true)
        f.stream.start()
        try await waitForPeer(f) { f.model.projects.count == 3 }
        try f.requirePeerDelivery()
        requireMixed(f); requireOutOfDate(f)
        let caption = ConnectionStatusBar.text(for: f.model).lowercased()
        XCTAssertTrue(caption.contains("reconnect"))
        XCTAssertTrue(caption.contains("exit 7"), "Post-output process exit context must survive")
        XCTAssertFalse(caption.contains("owned stderr sentinel"))
    }

    private static let incomplete = #", "source_availability":{"source":"polaris","state":"incomplete","reason":"fanout_deadline"}"#

    private func receiveLiveIncomplete() throws {
        let f = try Fixture(); defer { f.close() }
        f.deliver(Self.mixed, metadata: Self.cached); requireMixed(f)
        let before = f.model.projects
        f.deliver(Self.projectError, metadata: Self.incomplete)
        XCTAssertEqual(f.model.projects, before, "Explicit polaris incompleteness replaced accepted cached rows")
        requireMixed(f); requireOutOfDate(f)
        XCTAssertTrue(ConnectionStatusBar.text(for: f.model).lowercased().contains("project status"), "Footer must identify the actual aggregate source")
    }

    private func receiveInvalidAvailability() throws {
        let f = try Fixture(); defer { f.close() }
        f.seed(); requireMixed(f)
        f.deliver(Self.projectError, metadata: #", "source_availability":{"source":"polaris","state":"unknown","reason":"fanout_deadline"}"#)
        requireMixed(f); requireOutOfDate(f)
        // Existing genuine-error/empty receivers pin absence as not-reported,
        // retaining the old producer behavior rather than inventing completeness.
    }

    private func configureStatus(_ f: Fixture, projects: String?, metadata: String = "") throws {
        for name in ["argv", "closed", "environment-ok"] {
            let file = f.peer.appendingPathComponent(name)
            if FileManager.default.fileExists(atPath: file.path) { try FileManager.default.removeItem(at: file) }
        }
        let sources = projects.map { "{\"polaris\":" + $0 + "}" } ?? "{}"
        let payload = "{\"sources\":" + sources + metadata + "}"
        try f.installPeer(exit: 0, snapshot: false, statusPayload: payload)
        f.model.commandemPath = f.executable.path
    }

    private func observeStatus(_ f: Fixture, until predicate: @MainActor () -> Bool) async throws -> Bool {
        let deadline = ContinuousClock.now.advanced(by: .seconds(2))
        while ContinuousClock.now < deadline {
            if FileManager.default.fileExists(atPath: f.peer.appendingPathComponent("closed").path), predicate() {
                try f.requirePeerDelivery(expectedArgs: ["status", "--json"])
                return true
            }
            try await Task.sleep(nanoseconds: 10_000_000)
        }
        // A semantic non-update is not mislabeled instrument-invalid: the
        // receiver records actual peer delivery and the asserted model state.
        try f.requirePeerDelivery(expectedArgs: ["status", "--json"])
        return false
    }

    private func primeActualStatus(_ f: Fixture) async throws {
        try configureStatus(f, projects: Self.mixed)
        f.model.refreshProjectsFromStatus()
        let admitted = try await observeStatus(f) { f.model.projects.count == 3 }
        guard admitted else { throw Self.invalid("healthy actual status control never reached model") }
        requireMixed(f)
    }

    private func receiveStatusIncomplete() async throws {
        let f = try Fixture(); defer { f.close() }
        try await primeActualStatus(f)
        f.deliver(Self.mixed, metadata: Self.cached)
        let before = f.model.projects
        try configureStatus(f, projects: Self.projectError, metadata: Self.incomplete)
        f.model.refreshProjectsFromStatus()
        let applied = try await observeStatus(f) {
            let caption = ConnectionStatusBar.text(for: f.model).lowercased()
            return f.model.projects != before || (caption.contains("project status") && (caption.contains("incomplete") || caption.contains("interrupted") || caption.contains("deadline")))
        }
        XCTAssertTrue(applied, "Actual status response must produce either its rejected-source status or received rows")
        XCTAssertEqual(f.model.projects, before, "Interrupted polaris status replaced accepted sections")
        requireMixed(f); requireOutOfDate(f)
        XCTAssertTrue(ConnectionStatusBar.text(for: f.model).lowercased().contains("project status"))
    }

    private func receiveStatusEmpty() async throws {
        let f = try Fixture(); defer { f.close() }
        try await primeActualStatus(f)
        let actualLegacyShape = Data(#"{"sources":{}}"#.utf8)
        do {
            let decoded = try JSONDecoder().decode(StatusProjectsEnvelope.self, from: actualLegacyShape)
            XCTAssertTrue(decoded.projects.isEmpty)
        } catch {
            XCTFail("HEALTHY_EMPTY_STATUS_REFUSED: actual sources:{} must decode as an empty registry")
        }
        try configureStatus(f, projects: nil)
        f.model.refreshProjectsFromStatus()
        let cleared = try await observeStatus(f) { f.model.projects.isEmpty }
        try f.capture()
        XCTAssertTrue(cleared, "Healthy actual empty status must clear prior rows")
        XCTAssertTrue(f.model.projects.isEmpty)
        XCTAssertFalse(ConnectionStatusBar.text(for: f.model).lowercased().contains("out of date"))
    }
}
