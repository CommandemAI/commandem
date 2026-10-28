// Candidate controls; unchanged-source baseline evidence is retained separately.
// Each selected method REQUIRES its own fresh private-HOME test process.
import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

private final class PrefsSavedLaunchArrival: @unchecked Sendable {
    let path: URL
    let arrived: XCTestExpectation
    private let source: DispatchSourceRead
    private let lock = NSLock()
    private var seen = false
    private let descriptor: Int32
    init(root: URL, arrived: XCTestExpectation) throws {
        self.arrived = arrived
        path = root.appendingPathComponent("arrived.fifo")
        guard mkfifo(path.path, mode_t(0o600)) == 0 else { throw NSError(domain: "private-fifo", code: 1) }
        descriptor = Darwin.open(path.path, O_RDWR | O_NONBLOCK | O_CLOEXEC)
        guard descriptor >= 0 else { throw NSError(domain: "private-fifo", code: 2) }
        source = DispatchSource.makeReadSource(fileDescriptor: descriptor, queue: .global(qos: .utility))
        source.setEventHandler { [weak self] in self?.receive() }
        source.setCancelHandler { [descriptor] in _ = Darwin.close(descriptor) }
        source.resume()
    }
    private func receive() {
        var bytes = [UInt8](repeating: 0, count: 64)
        let amount = bytes.withUnsafeMutableBytes { buffer in
            Darwin.read(descriptor, buffer.baseAddress, buffer.count)
        }
        guard amount > 0, String(decoding: bytes.prefix(amount), as: UTF8.self) == "arrived\n" else { return }
        lock.lock(); let first = !seen; seen = true; lock.unlock()
        if first { arrived.fulfill() }
    }
    func close() { source.cancel() }
}

@MainActor
final class PrefsSyncSavedLaunchMatchingTests: XCTestCase {
    private enum Invalid: Error { case privateHome, fixture }
    private func arm(_ wanted: String) throws -> URL {
        let env = ProcessInfo.processInfo.environment
        guard env["COMMANDEM_S3B_PREFS_ADOPTION_ARM"] == wanted else {
            throw XCTSkip("this baseline needs one selected method in its own explicit private process")
        }
        guard let raw = env["COMMANDEM_S3B_SETTINGS_PRIVATE_ROOT"] else { throw Invalid.privateHome }
        func physical(_ value: String?) -> String? {
            value.map { URL(fileURLWithPath: $0).resolvingSymlinksInPath().standardizedFileURL.path }
        }
        let root = URL(fileURLWithPath: raw).resolvingSymlinksInPath().standardizedFileURL
        let home = root.appendingPathComponent("home", isDirectory: true)
        func entry(_ url: URL, kind: mode_t, mode: mode_t) -> Bool {
            var s = stat()
            return lstat(url.path, &s) == 0 && s.st_uid == geteuid()
                && s.st_mode & mode_t(S_IFMT) == kind && s.st_mode & 0o777 == mode
        }
        guard root.path != "/", raw.hasPrefix("/"), physical(env["HOME"]) == home.path,
              physical(env["CFFIXED_USER_HOME"]) == home.path,
              physical(NSHomeDirectory()) == home.path,
              physical(FileManager.default.homeDirectoryForCurrentUser.path) == home.path,
              entry(root, kind: mode_t(S_IFDIR), mode: 0o700),
              entry(home, kind: mode_t(S_IFDIR), mode: 0o700),
              entry(root.appendingPathComponent("S3B_PRIVATE_HOME_ADMISSION"), kind: mode_t(S_IFREG), mode: 0o600),
              try String(contentsOf: root.appendingPathComponent("S3B_PRIVATE_HOME_ADMISSION"), encoding: .utf8) == "synthetic-raw-settings-only\n"
        else { throw Invalid.privateHome }
        let owned = root.appendingPathComponent("adoption-matching-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: owned, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        return owned
    }

    private func exercise(_ selectedArm: String, adoptNewer: Bool) async throws {
        let root = try arm(selectedArm)
        let observed = expectation(description: "actual fake prefs JSON response is held")
        let arrival = try PrefsSavedLaunchArrival(root: root, arrived: observed)
        defer { arrival.close() }
        let release = root.appendingPathComponent("release.fifo")
        guard mkfifo(release.path, mode_t(0o600)) == 0 else { throw Invalid.fixture }
        let releaseFD = Darwin.open(release.path, O_RDWR | O_NONBLOCK | O_CLOEXEC)
        guard releaseFD >= 0 else { throw Invalid.fixture }
        var released = false, releaseFailed = false, releaseClosed = false
        func unblock() {
            guard !released, !releaseClosed else { return }
            let bytes = Array("release\n".utf8)
            var amount: Int = -1
            repeat { amount = bytes.withUnsafeBytes { Darwin.write(releaseFD, $0.baseAddress, $0.count) } }
            while amount < 0 && errno == EINTR
            guard amount == bytes.count else { releaseFailed = true; return }
            released = true
        }
        func closeRelease() {
            guard !releaseClosed else { return }
            unblock()
            if Darwin.close(releaseFD) != 0 { releaseFailed = true }
            releaseClosed = true
        }
        defer { closeRelease() }
        let log = root.appendingPathComponent("requests.log"), fake = root.appendingPathComponent("fake-commandem")
        func quote(_ s: String) -> String { "'" + s.replacingOccurrences(of: "'", with: "'\\''") + "'" }
        let script = """
        #!/bin/sh
        set -eu
        if [ "$#" -ne 2 ] || [ "$1" != prefs ] || [ "$2" != --json ]; then
            printf '%s\\n' 'unexpected-command' >> \(quote(log.path))
            exit 71
        fi
        printf '%s\\n' 'prefs-json' >> \(quote(log.path))
        printf '%s\\n' 'arrived' > \(quote(arrival.path.path))
        exec 3<> \(quote(release.path))
        IFS= read -r -t 8 token <&3 || exit 72
        [ "$token" = release ] || exit 73
        exec 3>&-
        printf '%s\\n' '{"settings":{"agent_name":"Earlier"}}'
        """
        let fakeFD = Darwin.open(fake.path, O_CREAT | O_EXCL | O_WRONLY | O_NOFOLLOW, mode_t(0o700))
        guard fakeFD >= 0 else { throw Invalid.fixture }
        let fakeHandle = FileHandle(fileDescriptor: fakeFD, closeOnDealloc: true)
        try fakeHandle.write(contentsOf: Data(script.utf8)); try fakeHandle.close()
        let defaults = UserDefaults.standard
        let previous = [AgentIdentityPrefs.key, ChatAgentPrefs.defaultKey].map { ($0, defaults.object(forKey: $0)) }
        var restored = false
        func restoreNameAndAgent() {
            guard !restored else { return }
            for (key, value) in previous.reversed() {
                if let value { defaults.set(value, forKey: key) }
                else { defaults.removeObject(forKey: key) }
            }
            restored = true
        }
        defer { restoreNameAndAgent() }
        // Stable through private process exit; restoration must not invent a
        // late mode writeback through the unchanged ordinary defaults observer.
        defaults.set("default", forKey: ChatModePrefs.defaultKey)
        defaults.set("claude", forKey: ChatAgentPrefs.defaultKey)
        defaults.set("Initial", forKey: AgentIdentityPrefs.key)
        let launch = try XCTUnwrap(PrefsSync.shared.start(commandemPath: { fake.path }),
                                   "a fresh process must return its one existing launch task")
        await fulfillment(of: [observed], timeout: 5)
        guard try String(contentsOf: log, encoding: .utf8) == "prefs-json\n",
              defaults.string(forKey: AgentIdentityPrefs.key) == "Initial" else { throw Invalid.fixture }
        if adoptNewer {
            let initial = Data(#"{"settings":{"agent_name":"Initial"}}"#.utf8)
            let newer = Data(#"{"settings":{"agent_name":"Newer"}}"#.utf8)
            let receipt = try PrefsSync.shared.adoptSavedSettingsJSON(newer, previousJSON: initial)
            XCTAssertEqual(receipt.statusMessage, "Saved.")
            XCTAssertEqual(defaults.string(forKey: AgentIdentityPrefs.key), "Newer",
                           "actual synchronous post-save application must be delivered before release")
        }
        unblock()
        guard released, !releaseFailed else { throw Invalid.fixture }
        await launch.value // Exact EXISTING Task, not a newly created waiter/worker.
        XCTAssertEqual(defaults.string(forKey: AgentIdentityPrefs.key), adoptNewer ? "Newer" : "Earlier",
                       "S3_LATE_LAUNCH_IGNORED_NEWER_ADOPTION: awaited launch replaced accepted post-save mirror")
        // These are the same actions as successful defers, now performed before
        // the final journal criterion. No mode restoration/writeback is added.
        restoreNameAndAgent(); closeRelease(); arrival.close()
        XCTAssertFalse(releaseFailed)
        XCTAssertEqual(try String(contentsOf: log, encoding: .utf8), "prefs-json\n",
                       "final after-restore journal: exactly one known JSON read and no hidden seed command")
        // launch.value only joins the launch routine. It does NOT join/cancel
        // detached seeding/defaults writers that a previous current response
        // already scheduled. Stable private mode/agent excludes those branches.
        // The producer must still grade child/process closure independently.
    }

    func testHealthyHeldLaunchAppliesEarlierResponseAfterTaskCompletion() async throws {
        try await exercise("healthy", adoptNewer: false)
    }
    func testActualPostSaveAdoptionSurvivesAwaitedOlderLaunchResponse() async throws {
        try await exercise("newer", adoptNewer: true)
    }
}
