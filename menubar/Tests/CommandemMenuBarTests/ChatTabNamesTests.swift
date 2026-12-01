import Foundation
import XCTest
@testable import CommandemMenuBar

final class ChatTabNamesTests: XCTestCase {
    func testRenamedAliasIsHiddenButCanonicalNameRemains() async throws {
        let old = ["name": "old", "project": "P", "preference_key": "P", "alias_for": "new"]
        let current = ["name": "new", "project": "P", "preference_key": "P"]
        let probe = Probe([try reply([old, current])])
        let value = await reader(probe).lookup(commandemPath: "/fixture", project: "P", preferenceKey: "P")
        XCTAssertEqual(value, .available(["new"]))
    }

    /// A refusal for the 128-name cap is its own state, keyed by the exit
    /// status Go documents, never by matching the error text. A different
    /// failure (exit 1) stays "unavailable", and a later success clears it.
    func testLimitRefusalShowsNameLimitReachedAndOtherFailuresDoNot() async throws {
        let target = OpenChatTabName(project: "P", preferenceKey: "P", agent: "claude", commandemPath: "/fixture")
        let empty = try reply([])
        let refused = Reply(ok: false, output: "", exitCode: ChatTabNameReader.nameLimitExitCode)
        let probe = Probe([refused, empty, Reply(ok: false, output: "", exitCode: 1), empty])
        let names = reader(probe)
        let ensured = await names.ensureName(target)
        XCTAssertEqual(ensured, .limitReached)
        let hover = await names.lookup(commandemPath: "/fixture", project: "P", preferenceKey: "P")
        XCTAssertEqual(hover, .limitReached)
        XCTAssertEqual(hover.detailText, "Name limit reached")
        XCTAssertNil(hover.copyText)

        // An unrelated failure of the same command is not a limit refusal.
        let other = OpenChatTabName(project: "Q", preferenceKey: "Q", agent: "claude", commandemPath: "/fixture")
        let failed = await names.ensureName(other)
        XCTAssertEqual(failed, .unavailable)
        let otherHover = await names.lookup(commandemPath: "/fixture", project: "Q", preferenceKey: "Q")
        XCTAssertEqual(otherHover, .available([]), "an empty directory without a refusal keeps the old text")
    }

    private typealias Reply = ChatTabNameReader.CaptureResult
    private struct Call: Equatable, Sendable {
        let path: String
        let arguments: [String]
        let timeout: TimeInterval
    }
    private actor Probe {
        private var replies: [Reply]
        private var calls: [Call] = []
        private let held: Bool
        private let started: (@Sendable () -> Void)?
        private var pending: [(Reply, CheckedContinuation<Reply, Never>)] = []

        init(_ replies: [Reply], held: Bool = false, started: (@Sendable () -> Void)? = nil) {
            self.replies = replies
            self.held = held
            self.started = started
        }
        func capture(_ path: String, _ args: [String], _ timeout: TimeInterval) async -> Reply {
            calls.append(Call(path: path, arguments: args, timeout: timeout))
            started?()
            let result = replies.isEmpty ? Reply(ok: false, output: "") : replies.removeFirst()
            if held { return await withCheckedContinuation { pending.append((result, $0)) } }
            return result
        }
        func release() {
            let waiting = pending
            pending = []
            for (result, continuation) in waiting { continuation.resume(returning: result) }
        }
        func recorded() -> [Call] { calls }
    }
    private final class Clock: @unchecked Sendable {
        private let lock = NSLock()
        private var date = Date(timeIntervalSince1970: 1_000)
        private var reads = 0
        private var observer: (@Sendable (Int) -> Void)?
        func now() -> Date {
            lock.lock()
            reads += 1
            let result = date, count = reads, callback = observer
            lock.unlock()
            callback?(count)
            return result
        }
        func advance(_ seconds: TimeInterval) {
            lock.lock(); defer { lock.unlock() }; date.addTimeInterval(seconds)
        }
        func observe(_ callback: @escaping @Sendable (Int) -> Void) {
            lock.lock(); defer { lock.unlock() }; observer = callback
        }
    }

    private func binding(_ name: String, project: String = "P", key: String = "P\u{1}tab:a") -> [String: String] {
        ["name": name, "project": project, "preference_key": key]
    }
    private func reply(_ bindings: [[String: String]]) throws -> Reply {
        let data = try JSONSerialization.data(withJSONObject: ["schema_version": 1, "bindings": bindings])
        return Reply(ok: true, output: String(decoding: data, as: UTF8.self))
    }
    private func reader(_ probe: Probe, clock: Clock? = nil) -> ChatTabNameReader {
        if let clock {
            return ChatTabNameReader(capture: { await probe.capture($0, $1, $2) }, clock: { clock.now() })
        }
        return ChatTabNameReader(capture: { await probe.capture($0, $1, $2) })
    }

    func testDetailAndCopyShowEverySortedAliasAndDistinguishUnavailable() {
        let aliases = ChatTabNameLookup.available(["zeta", "alpha"])
        XCTAssertEqual(aliases.detailText, "Names: @alpha, @zeta")
        XCTAssertEqual(aliases.copyText, "@alpha\n@zeta")
        XCTAssertEqual(ChatTabNameLookup.available(["alpha"]).detailText, "Name: @alpha")
        XCTAssertEqual(ChatTabNameLookup.available([]).detailText, "No permanent @name assigned")
        XCTAssertEqual(ChatTabNameLookup.unavailable.detailText, "Permanent @name unavailable")
        XCTAssertNotEqual(ChatTabNameLookup.available([]).detailText, ChatTabNameLookup.unavailable.detailText)
        XCTAssertNil(ChatTabNameLookup.available([]).copyText)
        XCTAssertNil(ChatTabNameLookup.unavailable.copyText)
    }

    func testHoverShowsFirstFourAliasesAndDisclosesCopyIncludesAll128() {
        let names = (0..<128).reversed().map { String(format: "alias-%03d", $0) }
        let value = ChatTabNameLookup.available(names)
        XCTAssertEqual(value.detailText,
            "Names: @alias-000, @alias-001, @alias-002, @alias-003 and 124 more; Copy @name copies all")
        XCTAssertFalse(value.detailText.contains("@alias-004"))
        XCTAssertEqual(value.copyText?.split(separator: "\n").count, 128)
        XCTAssertEqual(value.copyText?.split(separator: "\n").last, "@alias-127")
    }

    func testExactProjectAndFullNamespaceUseOnePassiveDirectoryRead() async throws {
        let probe = Probe([try reply([
            binding("alpha"), binding("other", project: "Other", key: "Other\u{1}tab:a"),
            binding("nested", key: "P\u{1}tab:a\u{1}split:b")
        ])])
        let subject = reader(probe)
        let exact = await subject.lookup(commandemPath: "/fixture/cli", project: "P", preferenceKey: "P\u{1}tab:a")
        let split = await subject.lookup(commandemPath: "/fixture/cli", project: "P", preferenceKey: "P\u{1}tab:a\u{1}split:b")
        let wrongProject = await subject.lookup(commandemPath: "/fixture/cli", project: "p", preferenceKey: "P\u{1}tab:a")
        let whitespace = await subject.lookup(commandemPath: "/fixture/cli", project: "P ", preferenceKey: "P\u{1}tab:a")
        let partial = await subject.lookup(commandemPath: "/fixture/cli", project: "P", preferenceKey: "tab:a")
        XCTAssertEqual(exact, .available(["alpha"]))
        XCTAssertEqual(split, .available(["nested"]))
        XCTAssertEqual(wrongProject, .available([]))
        XCTAssertEqual(whitespace, .available([]))
        XCTAssertEqual(partial, .available([]))
        let calls = await probe.recorded()
        XCTAssertEqual(calls, [Call(path: "/fixture/cli", arguments: ["announce", "name", "ls", "--json"], timeout: 8)])
    }

    func testMovedNamespaceAndMultipleAliasesDoNotInventPrimaryName() async throws {
        let old = "P\u{1}tab:a", new = "P\u{1}workspace:next\u{1}tab:a"
        let probe = Probe([try reply([binding("zeta", key: old), binding("alpha", key: old)]),
                           try reply([binding("zeta", key: new), binding("alpha", key: new)])])
        let subject = reader(probe)
        let original = await subject.lookup(commandemPath: "/fixture/cli", project: "P", preferenceKey: old)
        let moved = await subject.lookup(commandemPath: "/fixture/cli", project: "P", preferenceKey: old, forceRefresh: true)
        let current = await subject.lookup(commandemPath: "/fixture/cli", project: "P", preferenceKey: new)
        XCTAssertEqual(original.copyText, "@alpha\n@zeta")
        XCTAssertEqual(moved, .available([]))
        XCTAssertNil(moved.copyText)
        XCTAssertEqual(current, .available(["alpha", "zeta"]))
        let calls = await probe.recorded()
        XCTAssertEqual(calls.count, 2)
    }

    func testProjectAndFullNamespaceAreUTF8ExactWithoutUnicodeNormalization() async throws {
        let composed = "Caf\u{e9}", decomposed = "Cafe\u{301}"
        let keyComposed = "P\u{1}tab:\u{e9}", keyDecomposed = "P\u{1}tab:e\u{301}"
        let probe = Probe([try reply([
            binding("composed", project: composed, key: composed + "\u{1}tab:a"),
            binding("decomposed", project: decomposed, key: decomposed + "\u{1}tab:a"),
            binding("key-composed", key: keyComposed), binding("key-decomposed", key: keyDecomposed)
        ])])
        let subject = reader(probe)
        let first = await subject.lookup(commandemPath: "/fixture/cli", project: composed, preferenceKey: composed + "\u{1}tab:a")
        let second = await subject.lookup(commandemPath: "/fixture/cli", project: decomposed, preferenceKey: decomposed + "\u{1}tab:a")
        let opposed = await subject.lookup(commandemPath: "/fixture/cli", project: decomposed, preferenceKey: composed + "\u{1}tab:a")
        let firstKey = await subject.lookup(commandemPath: "/fixture/cli", project: "P", preferenceKey: keyComposed)
        let secondKey = await subject.lookup(commandemPath: "/fixture/cli", project: "P", preferenceKey: keyDecomposed)
        XCTAssertEqual(first, .available(["composed"]))
        XCTAssertEqual(second, .available(["decomposed"]))
        XCTAssertEqual(opposed, .available([]))
        XCTAssertEqual(firstKey, .available(["key-composed"]))
        XCTAssertEqual(secondKey, .available(["key-decomposed"]))
    }

    func testEmptyIsAvailableButInvalidFailedOrTruncatedDirectoryIsUnavailable() async throws {
        let good = try reply([binding("alpha")])
        let empty = try reply([])
        let invalid: [Reply] = [
            Reply(ok: false, output: good.output), Reply(ok: true, output: good.output, truncated: true),
            Reply(ok: true, output: "not JSON"), Reply(ok: true, output: String(good.output.dropLast())),
            Reply(ok: true, output: #"{"schema_version":2,"bindings":[]}"#),
            Reply(ok: true, output: #"{"schema_version":1}"#),
            Reply(ok: true, output: #"{"schema_version":1,"bindings":null}"#),
            Reply(ok: true, output: #"{"schema_version":1,"bindings":[],"truncated":true}"#),
            Reply(ok: true, output: #"{"schema_version":1,"bindings":[{"name":"alpha","project":"P"}]}"#),
            Reply(ok: true, output: String(repeating: " ", count: 2_097_153))
        ]
        let emptySubject = ChatTabNameReader(capture: { _, _, _ in empty })
        let emptyValue = await emptySubject.lookup(commandemPath: "/fixture/cli", project: "P", preferenceKey: "P")
        XCTAssertEqual(emptyValue, .available([]))
        for bad in invalid {
            let subject = ChatTabNameReader(capture: { _, _, _ in bad })
            let value = await subject.lookup(commandemPath: "/fixture/cli", project: "P", preferenceKey: "P")
            XCTAssertEqual(value, .unavailable)
        }
    }

    func testGoNameGrammarGlobalUniquenessAnd128BindingLimit() async throws {
        let longest = String(repeating: "a", count: 48)
        let valid = try reply([binding(longest), binding("a-0")])
        let goodReader = ChatTabNameReader(capture: { _, _, _ in valid })
        let good = await goodReader.lookup(commandemPath: "/fixture/cli", project: "P", preferenceKey: "P\u{1}tab:a")
        XCTAssertEqual(good, .available(["a-0", longest]))
        for name in ["", "Alpha", "@alpha", "a_b", "0alpha", "a\n", "\u{e9}", String(repeating: "a", count: 49)] {
            let bad = try reply([binding(name)])
            let subject = ChatTabNameReader(capture: { _, _, _ in bad })
            let value = await subject.lookup(commandemPath: "/fixture/cli", project: "P", preferenceKey: "P\u{1}tab:a")
            XCTAssertEqual(value, .unavailable, name)
        }
        let duplicate = try reply([binding("alpha"), binding("alpha", project: "Other", key: "Other")])
        let duplicateReader = ChatTabNameReader(capture: { _, _, _ in duplicate })
        let duplicateValue = await duplicateReader.lookup(commandemPath: "/fixture/cli", project: "P", preferenceKey: "P\u{1}tab:a")
        XCTAssertEqual(duplicateValue, .unavailable, "duplicate names in another namespace still invalidate the directory")
        for count in [128, 129] {
            let directory = try reply((0..<count).map { binding("name-\($0)") })
            let subject = ChatTabNameReader(capture: { _, _, _ in directory })
            let value = await subject.lookup(commandemPath: "/fixture/cli", project: "P", preferenceKey: "P\u{1}tab:a")
            if count == 128 {
                guard case .available(let names) = value else { XCTFail("Go's full128-name directory must be accepted"); continue }
                XCTAssertEqual(names.count, 128)
            } else { XCTAssertEqual(value, .unavailable) }
        }
    }

    func testTTLForcedRefreshAndFailureReplaceCompletedSuccess() async throws {
        let clock = Clock()
        let probe = Probe([try reply([binding("alpha")]), try reply([binding("beta")]),
                           Reply(ok: false, output: ""), try reply([binding("gamma")])])
        let subject = reader(probe, clock: clock)
        let first = await subject.lookup(commandemPath: "/fixture/cli", project: "P", preferenceKey: "P\u{1}tab:a")
        clock.advance(9)
        let cached = await subject.lookup(commandemPath: "/fixture/cli", project: "P", preferenceKey: "P\u{1}tab:a")
        clock.advance(1)
        let expired = await subject.lookup(commandemPath: "/fixture/cli", project: "P", preferenceKey: "P\u{1}tab:a")
        let refused = await subject.lookup(commandemPath: "/fixture/cli", project: "P", preferenceKey: "P\u{1}tab:a", forceRefresh: true)
        let noStale = await subject.lookup(commandemPath: "/fixture/cli", project: "P", preferenceKey: "P\u{1}tab:a")
        clock.advance(10)
        let recovered = await subject.lookup(commandemPath: "/fixture/cli", project: "P", preferenceKey: "P\u{1}tab:a")
        XCTAssertEqual(first, .available(["alpha"]))
        XCTAssertEqual(cached, first)
        XCTAssertEqual(expired, .available(["beta"]))
        XCTAssertEqual(refused, .unavailable)
        XCTAssertEqual(noStale, .unavailable)
        XCTAssertEqual(recovered, .available(["gamma"]))
        let calls = await probe.recorded()
        XCTAssertEqual(calls.count, 4)
    }

    func testConcurrentHoverAndForcedCopyShareOneInFlightDirectory() async throws {
        let started = expectation(description: "first capture started")
        let secondEntered = expectation(description: "forced lookup entered reader")
        let clock = Clock()
        clock.observe { count in if count == 2 { secondEntered.fulfill() } }
        let probe = Probe([try reply([binding("alpha"), binding("beta", project: "Other", key: "Other")])],
                          held: true, started: { started.fulfill() })
        let subject = reader(probe, clock: clock)
        let hover = Task { await subject.lookup(commandemPath: "/fixture/cli", project: "P", preferenceKey: "P\u{1}tab:a") }
        await fulfillment(of: [started], timeout: 2)
        let copy = Task { await subject.lookup(commandemPath: "/fixture/cli", project: "Other", preferenceKey: "Other", forceRefresh: true) }
        await fulfillment(of: [secondEntered], timeout: 2)
        let pendingCalls = await probe.recorded()
        XCTAssertEqual(pendingCalls.count, 1)
        await probe.release()
        let hoverValue = await hover.value
        let copyValue = await copy.value
        XCTAssertEqual(hoverValue, .available(["alpha"]))
        XCTAssertEqual(copyValue, .available(["beta"]))
        let calls = await probe.recorded()
        XCTAssertEqual(calls.count, 1)
    }

    func testCLIPathCacheUsesUTF8Identity() async throws {
        let probe = Probe([try reply([binding("alpha")]), try reply([binding("beta")])])
        let subject = reader(probe)
        let first = await subject.lookup(commandemPath: "/fixture/Caf\u{e9}", project: "P", preferenceKey: "P\u{1}tab:a")
        let second = await subject.lookup(commandemPath: "/fixture/Cafe\u{301}", project: "P", preferenceKey: "P\u{1}tab:a")
        XCTAssertEqual(first, .available(["alpha"]))
        XCTAssertEqual(second, .available(["beta"]))
        let calls = await probe.recorded()
        XCTAssertEqual(calls.count, 2)
    }

    func testNilOrEmptyCLIPathDoesNotCapture() async {
        let probe = Probe([])
        let subject = reader(probe)
        let absent = await subject.lookup(commandemPath: nil, project: "P", preferenceKey: "P")
        let empty = await subject.lookup(commandemPath: "", project: "P", preferenceKey: "P", forceRefresh: true)
        XCTAssertEqual(absent, .unavailable)
        XCTAssertEqual(empty, .unavailable)
        let calls = await probe.recorded()
        XCTAssertTrue(calls.isEmpty)
    }
}
