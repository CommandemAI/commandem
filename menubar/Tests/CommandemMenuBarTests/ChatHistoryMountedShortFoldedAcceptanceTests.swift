import AppKit
import CryptoKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Mounted synthetic source-action and native-boundary controls using owned
/// windows and a strict fake CLI. Wheel input remains unqualified.
/// Persistent captures require the explicit COMMANDEM_PAGING_CAPTURE_DIR opt-in.
@MainActor
final class ChatHistoryMountedShortFoldedAcceptanceTests: XCTestCase {
    private final class OwnedWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
    }
    private struct Root: View {
        let chat: CommandemChat
        let project: String
        let history: ChatHistoryPresentation
        var menuRoutes: ChatHistoryContextMenu.Routes? = nil
        var body: some View {
            ChatTranscriptView(project: project, chat: chat, bubbleColorName: "Blue",
                fontDesignName: "System", fontSizeName: "Default", showAllHistory: false,
                expandedTools: [], findScrollTarget: nil, isResume: true, onShowAllHistory: {},
                actions: ChatRowActions(copy: { _ in }, reply: { _ in }, editRewind: { _ in },
                    copyToComposer: { _ in }, resend: { _ in }, retry: {},
                    toggleTool: { _ in }, openFile: { _ in }),
                history: history, navigation: history.navigation)
                .environment(\.chatHistoryContextMenuRoutes, menuRoutes)
        }
    }
    private struct Native {
        let text: TranscriptDocView.HistoryMountTextView
        let owner: TranscriptDocView.Coordinator
        let scroll: NSScrollView
        let document: NSView
    }
    private struct Anchor {
        let id: UUID
        let offset: CGFloat
    }
    @MainActor private final class BoundsNoticeCount {
        var value = 0
        var receipts: [[String: Double]] = []
        var overflow = false
    }
    private func invalid(_ reason: String) -> NSError {
        NSError(domain: "MountedShortFoldedAcceptance", code: 1,
            userInfo: [NSLocalizedDescriptionKey: "INSTRUMENT_INVALID: " + reason])
    }
    private func need(_ condition: Bool, _ reason: String) throws {
        if !condition { throw invalid(reason) }
    }
    private func wait(_ reason: String, seconds: TimeInterval = 3,
                      diagnostics: (() -> [String: Any])? = nil,
                      receiveTimeout: (([String: Any], String) -> Void)? = nil,
                      file: StaticString = #fileID, line: UInt = #line,
                      _ condition: () -> Bool) throws {
        let started = Date(), end = started.addingTimeInterval(seconds)
        var evaluations = 0
        func sample() -> Bool { evaluations += 1; return condition() }
        while !sample(), Date() < end {
            RunLoop.main.run(until: min(end, Date().addingTimeInterval(0.01)))
        }
        let passed = sample()
        guard !passed else { return }
        let observation: [String: Any] = ["reason": reason, "test": name,
            "file": String(describing: file), "line": line, "seconds": seconds,
            "elapsed_seconds": Date().timeIntervalSince(started), "evaluations": evaluations,
            "clauses": diagnostics?() ?? [:]]
        let bytes = (try? JSONSerialization.data(withJSONObject: observation, options: [.sortedKeys])) ?? Data("{\"diagnostic_encoding_failed\":true}".utf8)
        let detail = bytes.count <= 32768 ? String(decoding: bytes, as: UTF8.self)
            : "{\"diagnostic_payload_overflow\":true}"
        let output = "MOUNTED_WAIT_TIMEOUT_V1 " + detail + "\n"
        FileHandle.standardError.write(Data(output.utf8))
        receiveTimeout?(observation, output)
        try need(false, reason + " wait_timeout=" + detail)
    }
    /// Real wait-helper controls, not a source-string or native-history claim.
    /// Both synthetic false clauses must reach the actual timeout/throw/output
    /// path. The all-true opposite must emit nothing. Existing waits stay at3s.
    func testWaitDiagnosticsActualTimeoutDistinguishesFalseClauses() throws {
        for (currentReading, nativeIDsMatch) in [(false, true), (true, false)] {
            let latchedReading = true
            let clauses: [String: Bool] = ["reading_latched": latchedReading,
                "reading_current": currentReading, "reading_latch_matches": currentReading == latchedReading,
                "native_ids_match": nativeIDsMatch]
            var emissions: [([String: Any], String)] = []
            var diagnosticsRead = 0
            XCTAssertThrowsError(try wait("synthetic false-clause control", seconds: 0.02,
                diagnostics: { diagnosticsRead += 1; return clauses },
                receiveTimeout: { emissions.append(($0, $1)) },
                file: "owned-synthetic-wait.swift", line: 442) {
                    currentReading == latchedReading && nativeIDsMatch
                }) { error in
                    XCTAssertEqual((error as NSError).domain, "MountedShortFoldedAcceptance")
                    XCTAssertTrue(error.localizedDescription.contains("INSTRUMENT_INVALID: synthetic false-clause control"))
                    XCTAssertTrue(error.localizedDescription.contains("wait_timeout="))
                }
            XCTAssertEqual(diagnosticsRead, 1)
            XCTAssertEqual(emissions.count, 1)
            let emission = try XCTUnwrap(emissions.first)
            XCTAssertEqual(emission.0["clauses"] as? [String: Bool], clauses)
            let prefix = "MOUNTED_WAIT_TIMEOUT_V1 "
            XCTAssertTrue(emission.1.hasPrefix(prefix))
            XCTAssertTrue(emission.1.hasSuffix("\n"))
            let decoded = try XCTUnwrap(try JSONSerialization.jsonObject(
                with: Data(emission.1.dropFirst(prefix.count).utf8)) as? [String: Any])
            XCTAssertEqual(decoded["reason"] as? String, "synthetic false-clause control")
            XCTAssertEqual(decoded["file"] as? String, "owned-synthetic-wait.swift")
            XCTAssertEqual((decoded["line"] as? NSNumber)?.intValue, 442)
            XCTAssertEqual(decoded["seconds"] as? Double, 0.02)
            XCTAssertGreaterThanOrEqual((decoded["evaluations"] as? NSNumber)?.intValue ?? 0, 2)
            XCTAssertEqual(decoded["clauses"] as? [String: Bool], clauses)
        }
    }

    func testWaitDiagnosticsHealthyOppositeDoesNotEmitOrInspectFailureClauses() throws {
        var diagnosticsRead = 0, emissions = 0
        XCTAssertNoThrow(try wait("synthetic healthy control", seconds: 0.02,
            diagnostics: { diagnosticsRead += 1; return ["unexpected": true] },
            receiveTimeout: { _, _ in emissions += 1 }) { true })
        XCTAssertEqual(diagnosticsRead, 0)
        XCTAssertEqual(emissions, 0)
    }

    func testWaitTimeoutCarriesActualCallerContextWithoutChangingAcceptance() throws {
        let reason = "owned synthetic timeout context control"
        let expectedFile: String = #fileID
        var conditionCalls = 0
        var actualFailure: NSError?
        let callStart = #line
        do {
            try wait(reason, seconds: 0.02) {
                conditionCalls += 1
                return false
            }
            XCTFail("The actual false-condition wait must still throw")
        } catch {
            actualFailure = error as NSError
        }
        let callEnd = #line
        // Both old and instrumented helpers must keep the same acceptance:
        // false throws; true returns. Only failure context is being added.
        XCTAssertGreaterThanOrEqual(conditionCalls, 2)
        XCTAssertNoThrow(try wait("owned healthy opposite", seconds: 0.02) { true })
        let failure = try XCTUnwrap(actualFailure, "Actual timeout failure was not delivered")
        XCTAssertEqual(failure.domain, "MountedShortFoldedAcceptance")
        XCTAssertTrue(failure.localizedDescription.hasPrefix("INSTRUMENT_INVALID: " + reason))
        let marker = failure.localizedDescription.range(of: " wait_timeout=")
        XCTAssertNotNil(marker, "Actual timeout NSError lacks caller-context JSON")
        guard let marker else { return }
        let payload = String(failure.localizedDescription[marker.upperBound...])
        let observed = try XCTUnwrap(try JSONSerialization.jsonObject(with: Data(payload.utf8)) as? [String: Any])
        XCTAssertEqual(observed["reason"] as? String, reason)
        XCTAssertEqual(observed["test"] as? String, name)
        XCTAssertEqual(observed["file"] as? String, expectedFile)
        let line = try XCTUnwrap((observed["line"] as? NSNumber)?.intValue)
        XCTAssertGreaterThanOrEqual(line, callStart)
        XCTAssertLessThanOrEqual(line, callEnd)
        XCTAssertEqual((observed["evaluations"] as? NSNumber)?.intValue, conditionCalls)
        XCTAssertEqual(observed["seconds"] as? Double, 0.02)
        XCTAssertNotNil(observed["elapsed_seconds"] as? Double)
        XCTAssertNotNil(observed["clauses"] as? [String: Any])
    }

    private func descendants(_ view: NSView) -> [NSView] {
        [view] + view.subviews.flatMap(descendants)
    }
    private static func sha(_ data: Data) -> String {
        SHA256.hash(data: data).map { String(format: "%02x", $0) }.joined()
    }
    private static func quote(_ value: String) -> String {
        "'" + value.replacingOccurrences(of: "'", with: "'\\''") + "'"
    }
    private static func row(_ source: String, text: String, tool: Bool = false) -> [String: Any] {
        var result: [String: Any] = ["event": tool ? "history_activity" : "message",
            "role": "assistant", "text": text, "historical": true,
            "source_id": source, "record_revision": "revision-" + source,
            "ts": "2026-10-31T12:00:00Z"]
        if tool {
            result["history_partial"] = true
            result["history_activity_kind"] = "tool_call"
            result["tool"] = "fixture_tool"
            result["tool_id"] = "call-" + source
            result["tool_input"] = "{\"fixture\":true}"
        }
        return result
    }
    private static func metadata(session: String, rows: [[String: Any]], more: Bool,
                                 nextCursor: String = "fixture-before-initial") -> [String: Any] {
        var result: [String: Any] = ["schema_version": 1, "provider": "codex", "account": "default",
            "session": session, "representation": "response_item", "source_current": true,
            "rows": rows, "has_more": more, "body_preview_limited": false,
            "accounting": ["lookup_unbounded": true, "lookup_microseconds": 0,
                "source_bytes": 1, "metadata_bytes": 1, "witness_bytes": 1,
                "discovery_bytes": 1, "decoded_records": rows.count]]
        if more { result["next_cursor"] = nextCursor }
        return result
    }

    @MainActor private final class Fixture {
        let root: URL
        let chat: CommandemChat
        let project = "mounted-folded-" + UUID().uuidString
        let session = "mounted-session-" + UUID().uuidString
        let host: NSHostingView<AnyView>
        let window: OwnedWindow
        let executable: URL
        let calls: URL
        let response: URL
        let completedResponse: URL
        let producerFailure: URL
        let expectedCompletion: String
        let intendedInitialRows: [HistoryPageWire.Row]
        let intendedInitialSourceIDs: [String]
        let initialSources: Set<String>
        let olderSources: Set<String>
        let olderSourcesInOrder: [String]
        let expectedArguments: [String]
        let scriptDigest: String
        let responseDigest: String
        var history: ChatHistoryPresentation!
        var live = 0
        var observer: NSObjectProtocol?
        var captureRoot: URL?
        var captureFacts: [[String: Any]] = []
        var latestFollowEvents: [[String: Any]] = []
        var latestFollowOverflow = false
        var facts: [String: Any] = ["route": "explicit_source_action_not_wheel",
                                  "wheel_route": "UNQUALIFIED", "active_find_ui": "UNQUALIFIED"]
        init(root: URL, defaults: UserDefaults, wrongSession: Bool, scopedContextMenu: Bool = false,
             width: CGFloat = 640, historyPages: Int = 1) throws {
            self.root = root
            executable = root.appendingPathComponent("fake-commandem")
            calls = root.appendingPathComponent("calls")
            response = root.appendingPathComponent("response.json")
            completedResponse = root.appendingPathComponent("response-completed")
            producerFailure = root.appendingPathComponent("producer-failure")
            let initial: [[String: Any]] = [Self.messageRow("initial-anchor", "fixture-find-needle initial anchor")]
                + (0..<8).map { ChatHistoryMountedShortFoldedAcceptanceTests.row("initial-tool-\($0)", text: "", tool: true) }
                + [Self.messageRow("initial-answer", "Short final answer.")]
                // Keep the shipped six-row SwiftUI tail. The first ten source
                // rows form the actual default settled folded document.
                + (0..<6).map { Self.messageRow("initial-tail-\($0)", "Recent short row \($0).") }
            let rowsPerPage = historyPages > 1 ? 8 : 12
            let pages = (0..<historyPages).map { page in
                (0..<rowsPerPage).map { index in
                    let ordinal = (historyPages - 1 - page) * rowsPerPage + index
                    return Self.messageRow("older-\(ordinal)", "Older saved paragraph \(ordinal).\n"
                        + String(repeating: "A visible older source line.\n", count: 3))
                }
            }
            initialSources = Set(initial.compactMap { $0["source_id"] as? String })
            intendedInitialRows = try JSONDecoder().decode([HistoryPageWire.Row].self,
                from: JSONSerialization.data(withJSONObject: initial))
            intendedInitialSourceIDs = initial.compactMap { $0["source_id"] as? String }
            olderSources = Set(pages[0].compactMap { $0["source_id"] as? String })
            olderSourcesInOrder = pages.reversed().flatMap { $0.compactMap { $0["source_id"] as? String } }
            expectedArguments = ["sessions", "--view", "--page", "--json", "--agent", "codex",
                "--account", "default", "--session", session, "--limit", "40", "--before",
                "fixture-before-initial", "--", project]
            func cursor(_ page: Int) -> String { page == 0 ? "fixture-before-initial" : "fixture-before-\(page)" }
            let responseSession = wrongSession ? "wrong-session" : session
            let payloads = try pages.enumerated().map { page, rows in
                try JSONSerialization.data(withJSONObject: ["schema_version": 1,
                    "history_page": ChatHistoryMountedShortFoldedAcceptanceTests.metadata(
                        session: responseSession, rows: rows,
                        more: page + 1 < historyPages, nextCursor: cursor(page + 1))], options: [.sortedKeys])
            }
            let payload = payloads[0]
            responseDigest = ChatHistoryMountedShortFoldedAcceptanceTests.sha(payload)
            expectedCompletion = responseDigest + " " + String(payload.count) + "\n"
            try payload.write(to: response, options: .atomic)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: response.path)
            var script = "#!/bin/sh\nset -eu\numask 077\ndir=${0%/*}\nprintf '%s\\n' \"$@\" >> \"$dir/calls\"\n"
            script += "[ \"$#\" -eq \(expectedArguments.count) ] || exit 91\n"
            let cursorPosition = expectedArguments.firstIndex(of: cursor(0))!
            for (index, value) in expectedArguments.enumerated() where index != cursorPosition {
                script += "[ \"${\(index + 1)}\" = \(ChatHistoryMountedShortFoldedAcceptanceTests.quote(value)) ] || exit 92\n"
            }
            script += "case \"${\(cursorPosition + 1)}\" in\n"
            for (page, data) in payloads.enumerated() {
                let name = page == 0 ? "response.json" : "response-\(page).json"
                if page > 0 { try data.write(to: root.appendingPathComponent(name), options: .atomic) }
                let completion = ChatHistoryMountedShortFoldedAcceptanceTests.sha(data) + " " + String(data.count)
                script += "\(cursor(page))) file=\(name); completion=\(ChatHistoryMountedShortFoldedAcceptanceTests.quote(completion));;\n"
            }
            script += "*) exit 92;;\nesac\n"
            // Marker is written only after cat fully emits the immutable
            // response and reports success. Shell stays the capture's direct
            // child and exits0 only after the completed marker write succeeds.
            script += "if /bin/cat \"$dir/$file\"; then\n"
            script += "  printf '%s\\n' \"$completion\" > \"$dir/response-completed\"\n"
            script += "  exit 0\nelse\n  rc=$?\n  printf '%s\\n' \"$rc\" > \"$dir/producer-failure\"\n  exit \"$rc\"\nfi\n"
            let scriptData = Data(script.utf8)
            scriptDigest = ChatHistoryMountedShortFoldedAcceptanceTests.sha(scriptData)
            try scriptData.write(to: executable, options: .atomic)
            try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)
            chat = CommandemChat()
            host = NSHostingView(rootView: AnyView(EmptyView()))
            host.frame = NSRect(x: 0, y: 0, width: width, height: 620)
            window = OwnedWindow(contentRect: NSRect(x: -10000, y: -10000, width: width, height: 620),
                styleMask: [.borderless], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            chat.registryProject = project; chat.registryPreferenceKey = project; chat.registryAgent = "codex"
            chat.setLastStartArgsForTesting(commandemPath: executable.path, project: project, agent: "codex")
            chat.testPrepareForStart(resume: nil, fork: false, project: project)
            try send(["event": "hello", "provider": "codex", "project": project, "account": "default"])
            chat.testSetSessionID(session)
            for row in initial { try send(row) }
            try send(["event": "history_page", "provider": "codex",
                "history_page": ChatHistoryMountedShortFoldedAcceptanceTests.metadata(session: session, rows: [], more: true)])
            try send(["event": "ready"])
            history = ChatHistoryPresentation(currentOwner: { [weak self] in
                guard let self else { return nil }
                return .init(chat: self.chat, project: self.project, presentationGeneration: 1,
                    executable: self.executable.path, commandemIdentity: self.scriptDigest,
                    placement: historyPages > 1 ? .sequentialSourceBlocks : .unqualified)
            }, validateExecutable: { [weak self] in
                guard let self, FileManager.default.isExecutableFile(atPath: self.executable.path),
                      let data = try? Data(contentsOf: self.executable) else { return false }
                return ChatHistoryMountedShortFoldedAcceptanceTests.sha(data) == self.scriptDigest
            })
            history.configure(chat: chat, project: project)
            // Supply only the pane's captured scope. The test supplies NO
            // Latest callback: ChatTranscriptView adds its real proxy-owned
            // jumpToLatest through historyMenuRoutes(...).withLatest.
            let scopedChat = chat, scopedProject = project, scopedGeneration = chat.generation
            let baseRoutes: ChatHistoryContextMenu.Routes? = scopedContextMenu ? .init(
                scope: .init(chat: ObjectIdentifier(scopedChat), project: scopedProject, generation: scopedGeneration),
                isCurrent: { [weak scopedChat] in
                    scopedChat?.generation == scopedGeneration && scopedChat?.registryProject == scopedProject
                }, find: nil) : nil
            host.rootView = AnyView(Root(chat: chat, project: project, history: history, menuRoutes: baseRoutes).defaultAppStorage(defaults))
            window.contentView = host
            window.setIsVisible(true)
            host.layoutSubtreeIfNeeded()
        }
        private static func messageRow(_ source: String, _ text: String) -> [String: Any] {
            ChatHistoryMountedShortFoldedAcceptanceTests.row(source, text: text)
        }
        func send(_ value: [String: Any]) throws {
            let data = try JSONSerialization.data(withJSONObject: value)
            _ = try JSONDecoder().decode(ChatEvent.self, from: data)
            chat.handle(data)
        }
        func arguments() throws -> [String] {
            guard FileManager.default.fileExists(atPath: calls.path) else { return [] }
            return try String(contentsOf: calls, encoding: .utf8).split(separator: "\n").map(String.init)
        }
        func close() {
            if let observer { NotificationCenter.default.removeObserver(observer) }
            history?.deactivate()
            host.rootView = AnyView(EmptyView()); window.contentView = nil; window.orderOut(nil); window.close()
            chat.stop(); ChatLastRead.flush(project); ChatLastRead.resetForTesting()
        }
    }

    // Diagnostic-only pre-teardown reads of this synthetic fixture. No native
    // snapshot, proof mutation, layout forcing, scroll, wait or acceptance.
    private func finalNativeDiagnostic(_ f: Fixture) -> [String: Any] {
        func scalar(_ value: CGFloat) -> Any { value.isFinite ? Double(value) as Any : NSNull() }
        func rect(_ value: NSRect) -> [String: Any] {
            ["x": scalar(value.minX), "y": scalar(value.minY), "width": scalar(value.width),
             "height": scalar(value.height), "finite": value.minX.isFinite && value.minY.isFinite
                && value.width.isFinite && value.height.isFinite]
        }
        func token(_ value: HistoryReadingWindow.Token?) -> Any {
            guard let value else { return NSNull() }
            return ["presentation": value.presentation.uuidString,
                    "publication": value.publication, "interaction": value.interaction] as [String: Any]
        }
        let candidates = descendants(f.host).compactMap { $0 as? TranscriptDocView.HistoryMountTextView }
        let anchorID = (f.facts["initial_anchor"] as? String).flatMap(UUID.init(uuidString:))
        var result: [String: Any] = ["stage": "pre_teardown_synthetic_fixture_only",
            "candidate_count": candidates.count, "candidate_limit": 4, "overflow": candidates.count > 4,
            "initial_anchor_recorded": anchorID != nil, "presentation_publication": f.history.publication,
            "reading_reserve_height": f.history.readingReserve?.height ?? 0,
            "viewport_token": token(f.history.viewport.currentToken), "batch_token": token(f.history.batch?.token),
            "batch_restore_pending": f.history.batch?.restorePending ?? false,
            "batch_restore_failed": f.history.batch?.restoreFailed ?? false]
        var measured: [[String: Any]] = []
        for text in candidates.prefix(4) {
            let storage = text.textStorage, owner = text.delegate as? TranscriptDocView.Coordinator
            let scroll = text.enclosingScrollView, document = scroll?.documentView
            var value: [String: Any] = ["text_identity": String(describing: ObjectIdentifier(text)),
                "text_frame": rect(text.frame), "text_bounds": rect(text.bounds),
                "window_present": text.window != nil, "window_is_expected": text.window === f.window,
                "window_number": text.window?.windowNumber ?? -1,
                "expected_window_number": f.window.windowNumber, "body_storage_present": storage != nil,
                "body_utf16_length": storage?.length ?? -1, "coordinator_present": owner != nil,
                "scroll_present": scroll != nil, "document_present": document != nil]
            if let owner {
                value["coordinator_identity"] = String(describing: ObjectIdentifier(owner))
                value["coordinator_viewport_is_expected"] = owner.historyViewport === f.history.viewport
                value["coordinator_dismantled"] = owner.dismantled
                value["source_id_count"] = owner.historyMessageIDs.count
                value["source_ids_equal_batch"] = f.history.batch.map { owner.historyMessageIDs == $0.windowIDs } ?? false
                value["range_count"] = owner.ranges.count
                value["native_installation_present"] = owner.nativeInstallation != nil
                value["source_projection_installation_present"] = owner.sourceProjectionInstallation != nil
                #if DEBUG
                value["source_projection_installation_phase"] = owner.sourceProjectionInstallationPhaseForTesting
                value["source_projection_match_phase"] = owner.sourceProjectionMatchPhaseForTesting
                value["native_installation_phase"] = owner.nativeInstallationPhaseForTesting
                value["native_document_match_phase"] = owner.nativeDocumentMatchPhaseForTesting
                value["native_body_height"] = owner.historyBodyHeightForTesting.map { $0 as Any } ?? NSNull()
                value["native_allocated_reserve_height"] = owner.historyAllocatedReserveHeightForTesting
                value["last_write_site_is_this_text"] = owner.lastHistoryWriteSiteTextForTesting === text
                #endif
                // Read identity components only; do NOT invoke matches(),
                // readoption, snapshot or any proof-producing/refusing method.
                if let proof = owner.sourceProjectionInstallation {
                    value["source_proof_owner_matches"] = proof.owner === owner
                    value["source_proof_view_matches"] = proof.view === text
                    value["source_proof_storage_matches"] = proof.storage === storage
                    value["source_proof_key_matches"] = proof.key == owner.key
                    value["source_proof_ids_match"] = proof.projection.allSourceIDs == owner.historyMessageIDs
                    value["source_proof_input_ids_match"] = proof.inputs.messages.map(\.id) == owner.historyMessageIDs
                }
            }
            if let scroll {
                value["scroll_identity"] = String(describing: ObjectIdentifier(scroll))
                value["clip_identity"] = String(describing: ObjectIdentifier(scroll.contentView))
                value["clip_bounds"] = rect(scroll.contentView.bounds)
            }
            if let document {
                value["document_identity"] = String(describing: ObjectIdentifier(document))
                value["document_height"] = scalar(document.bounds.height)
                value["document_bounds"] = rect(document.bounds)
                value["text_rect_in_document"] = rect(text.convert(text.bounds, to: document))
            }
            let selected = text.selectedRange()
            value["selection_length"] = selected.length
            if let storage {
                let valid = selected.location != NSNotFound && selected.location >= 0 && selected.length >= 0
                    && selected.location <= storage.length && selected.length <= storage.length - selected.location
                value["selection_range_valid"] = valid
                value["selection_equals_synthetic_needle"] = valid
                    && (storage.string as NSString).substring(with: selected) == "fixture-find-needle"
            }
            if let anchorID, let owner {
                value["initial_anchor_in_current_ids"] = owner.historyMessageIDs.contains(anchorID)
                value["initial_anchor_range_present"] = owner.ranges[anchorID] != nil
                if let range = owner.ranges[anchorID], let storage, let manager = text.layoutManager,
                   let container = text.textContainer, let document, let scroll,
                   range.location != NSNotFound && range.location >= 0 && range.length > 0
                    && range.location <= storage.length && range.length <= storage.length - range.location {
                    var firstUnlaidCharacter = 0, firstUnlaidGlyph = 0
                    manager.getFirstUnlaidCharacterIndex(&firstUnlaidCharacter, glyphIndex: &firstUnlaidGlyph)
                    value["first_unlaid_character"] = firstUnlaidCharacter
                    value["first_unlaid_glyph"] = firstUnlaidGlyph
                    let alreadyLaidOut = NSMaxRange(range) <= firstUnlaidCharacter
                    value["initial_anchor_already_laid_out"] = alreadyLaidOut
                    if alreadyLaidOut {
                        let glyphs = manager.glyphRange(forCharacterRange: range, actualCharacterRange: nil)
                        if NSMaxRange(glyphs) <= firstUnlaidGlyph {
                            var bounds = manager.boundingRect(forGlyphRange: glyphs, in: container)
                            bounds.origin.x += text.textContainerOrigin.x; bounds.origin.y += text.textContainerOrigin.y
                            bounds = text.convert(bounds, to: document)
                            value["initial_anchor_rect_in_document"] = rect(bounds)
                            value["initial_anchor_offset"] = scalar(bounds.minY - scroll.contentView.bounds.minY)
                            value["initial_anchor_visible"] = bounds.maxY > scroll.contentView.bounds.minY
                                && bounds.minY < scroll.contentView.bounds.maxY
                        } else { value["initial_anchor_geometry_unavailable"] = "glyphs_not_already_laid_out" }
                    } else { value["initial_anchor_geometry_unavailable"] = "characters_not_already_laid_out" }
                }
            }
            measured.append(value)
        }
        result["candidates"] = measured
        return result
    }

    private func withFixture(wrongSession: Bool = false, scopedContextMenu: Bool = false,
                             width: CGFloat = 640, historyPages: Int = 1,
                             _ body: (Fixture) throws -> Void) throws {
        try need(TestPrefsOverride.active == nil && !AutoScrollLiveProbe.enabled && !ChatTrace.enabled
            && InteractionEventJournal.pathOverride == nil && HistoryPageCapture.Admission.shared.activeCount == 0,
            "fresh private XCTest overrides/capture pool required")
        try need(ChatTranscriptView.liveTailCount == 6, "shipped default live tail required; no sweep override")
        _ = NSApplication.shared
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("mounted-short-folded-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
            attributes: [.posixPermissions: 0o700])
        let suite = "commandem.mounted-short-folded." + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previousDefaults = TestPrefsOverride.active, previousJournal = InteractionEventJournal.pathOverride
        InteractionEventJournal.flushForTesting()
        TestPrefsOverride.active = defaults
        InteractionEventJournal.pathOverride = root.appendingPathComponent("interaction.jsonl")
        defaults.set(true, forKey: ChatAppearancePrefs.foldStepsKey)
        defaults.set("block", forKey: ChatAppearancePrefs.longUserStyleKey)
        defaults.set(false, forKey: "commandem.chatSmartReplies")
        defaults.set(ChatLifecyclePrefs.ResumeUnsent.chip.rawValue, forKey: ChatLifecyclePrefs.resumeUnsentKey)
        var fixture: Fixture?
        var completed = false
        defer {
            var joined = HistoryPageCapture.Admission.shared.activeCount == 0
            if let f = fixture {
                f.facts["source_action_sample_completed"] = completed
                f.facts["capture_leases_before_teardown"] = HistoryPageCapture.Admission.shared.activeCount
                f.facts["restore_pending"] = f.history.batch?.restorePending ?? false
                f.facts["restore_failed"] = f.history.batch?.restoreFailed ?? false
                f.facts["batch_status_before_teardown"] = f.history.batch.map { String(describing: $0.status) } ?? "none"
                f.facts["batch_failure_before_teardown"] = f.history.batch?.failure ?? "none"
                f.facts["native_live"] = f.live
                f.facts["final_native_diagnostic"] = finalNativeDiagnostic(f)
                f.facts["producer_completion_marker_present"] = FileManager.default.fileExists(atPath: f.completedResponse.path)
                f.facts["producer_completion_marker_matches"] = FileManager.default.fileExists(atPath: f.completedResponse.path)
                    && (try? String(contentsOf: f.completedResponse, encoding: .utf8)) == f.expectedCompletion
                f.facts["producer_response_sha256"] = f.responseDigest
                f.facts["producer_response_bytes"] = (try? Data(contentsOf: f.response).count) ?? -1
                f.facts["producer_failure_marker_present"] = FileManager.default.fileExists(atPath: f.producerFailure.path)
                if FileManager.default.fileExists(atPath: f.producerFailure.path),
                   let raw = try? String(contentsOf: f.producerFailure, encoding: .utf8),
                   let code = Int32(raw.trimmingCharacters(in: .whitespacesAndNewlines)) {
                    f.facts["producer_failure_exit"] = code
                }
                #if DEBUG
                // Small independent stderr records; the existing large JSON
                // print can interleave with NSLog. Generated XCTest name only.
                let generatedMethod = self.name
                func boundaryMarker(_ kind: String, _ value: String) {
                    func admitted(_ field: String, limit: Int) -> Bool {
                        field.utf8.count < limit && field.utf8.allSatisfy { $0 >= 0x20 && $0 <= 0x7e }
                    }
                    let method = admitted(generatedMethod, limit: 256) ? generatedMethod : "INVALID_TEST_LABEL"
                    let receipt = admitted(value, limit: 1024) ? value : "INVALID_DIAGNOSTIC_FIELD"
                    let proposed = "MOUNTED_BOUNDARY_V1\tmethod=\(method)\tkind=\(kind)\tvalue=\(receipt)\n"
                    let line = proposed.utf8.count < 1024 ? proposed
                        : "MOUNTED_BOUNDARY_V1\tmethod=\(method)\tkind=\(kind)\tvalue=INVALID_DIAGNOSTIC_RECORD\n"
                    FileHandle.standardError.write(Data(line.utf8))
                }
                // Retained values name their own actual recorded branch; an
                // unattempted response qualification must stay unattempted.
                boundaryMarker("response_retained", f.history.responseQualificationForTesting)
                boundaryMarker("native_retained", f.history.nativeViewportQualificationForTesting)
                // Current teardown geometry is not response-time evidence.
                boundaryMarker("teardown_current", f.history.viewport.passiveNativeBoundaryForTesting())
                if let scope = f.facts["retained_rebuild_scope"] as? String {
                    boundaryMarker("retained_rebuild_scope", scope)
                }
                if let result = f.facts["retained_rebuild_result"] as? String {
                    boundaryMarker("retained_rebuild_result", result)
                }
                let lineage = f.history.viewport.publicationLineageForTesting
                let lineageOverflow = f.history.viewport.publicationLineageOverflowForTesting
                boundaryMarker("publication_lineage_summary", "count=\(lineage.count) overflow=\(lineageOverflow || lineage.count > 24)")
                for (index, record) in lineage.prefix(24).enumerated() {
                    boundaryMarker(String(format: "publication_lineage_%02d", index), record)
                }
                if f.facts["bottom_origin_immediate"] != nil {
                    // Actual counts/equalities only after delivered owned bottom
                    // input; no payload, UUID list, snapshot or proof operation.
                    let latest = ChatTranscriptView.displayedMessages(messages: f.chat.messages, showAll: false)
                    let expectedIDs = Array(latest.prefix(ChatTranscriptView.settledSplit(latest))).map(\.id)
                    let texts = descendants(f.host).compactMap { $0 as? TranscriptDocView.HistoryMountTextView }
                    let nativeCounts = texts.prefix(4).enumerated().map { index, text in
                        let owner = text.delegate as? TranscriptDocView.Coordinator
                        return "v\(index):count=\(owner?.historyMessageIDs.count ?? -1),latestEqual=\(owner?.historyMessageIDs == expectedIDs),source=\(owner?.sourceProjectionInstallation != nil)"
                    }.joined(separator: ";")
                    boundaryMarker("bottom_counts", "canonical=\(f.chat.savedHistory?.messages.count ?? -1) live=\(f.chat.messages.count) latest=\(latest.count) expectedNative=\(expectedIDs.count) reading=\(f.history.isBrowsing) reserve=\(f.history.readingReserve?.height ?? 0) candidates=\(texts.count) overflow=\(texts.count > 4) \(nativeCounts)")
                    let ownedTexts = texts.prefix(4).filter { text in
                        guard let owner = text.delegate as? TranscriptDocView.Coordinator else { return false }
                        return text.window === f.window && owner.historyViewport === f.history.viewport && !owner.dismantled
                    }
                    if texts.count == 1, ownedTexts.count == 1, let text = ownedTexts.first,
                       let owner = text.delegate as? TranscriptDocView.Coordinator {
                        // One combined retained receipt, read once from the
                        // sole actual owned coordinator; no acceptance of nil.
                        boundaryMarker("bottom_write", "views=1 owned=1 " + owner.historyNativeWriteForTesting)
                    } else {
                        boundaryMarker("bottom_write", "INVALID_NATIVE_OWNER views=\(texts.count) owned=\(ownedTexts.count) overflow=\(texts.count > 4)")
                    }
                }
                if f.facts["explicit_latest_source_action"] as? Bool == true {
                    // Healthy contrast: retained coordinator receipt at teardown,
                    // not a whole-lifecycle timestamp or callback-time proof.
                    let texts = descendants(f.host).compactMap { $0 as? TranscriptDocView.HistoryMountTextView }
                    let ownedTexts = texts.prefix(4).filter { text in
                        guard let owner = text.delegate as? TranscriptDocView.Coordinator else { return false }
                        return text.window === f.window && owner.historyViewport === f.history.viewport && !owner.dismantled
                    }
                    if texts.count == 1, ownedTexts.count == 1, let text = ownedTexts.first,
                       let owner = text.delegate as? TranscriptDocView.Coordinator {
                        boundaryMarker("explicit_latest_write", "views=1 owned=1 " + owner.historyNativeWriteForTesting)
                    } else {
                        boundaryMarker("explicit_latest_write", "INVALID_NATIVE_OWNER views=\(texts.count) owned=\(ownedTexts.count) overflow=\(texts.count > 4)")
                    }
                }
                #endif
                if let data = try? JSONSerialization.data(withJSONObject: f.facts, options: [.sortedKeys]),
                   let line = String(data: data, encoding: .utf8) { print("MOUNTED_SHORT_FOLDED " + line) }
                f.close()
                do {
                    try wait("capture teardown", seconds: 3) { HistoryPageCapture.Admission.shared.activeCount == 0 }
                    joined = true
                } catch { joined = false; XCTFail(String(describing: error)) }
            }
            InteractionEventJournal.flushForTesting(); InteractionEventJournal.pathOverride = previousJournal
            TestPrefsOverride.active = previousDefaults; defaults.removePersistentDomain(forName: suite)
            // Only this invocation's freshly created private fixture directory.
            let finalLeases = HistoryPageCapture.Admission.shared.activeCount
            var rootRemoved = false
            if joined && finalLeases == 0 {
                do { try FileManager.default.removeItem(at: root); rootRemoved = true }
                catch { XCTFail("INSTRUMENT_INVALID: private root cleanup failed: \(error)") }
            }
            let cleanup: [String: Any] = ["fixture_constructed": fixture != nil,
                "capture_join_succeeded": joined, "capture_leases_final": finalLeases,
                "root_removed": rootRemoved, "root_retained": FileManager.default.fileExists(atPath: root.path)]
            if let data = try? JSONSerialization.data(withJSONObject: cleanup, options: [.sortedKeys]),
               let line = String(data: data, encoding: .utf8) { print("MOUNTED_SHORT_FOLDED_CLEANUP " + line) }
        }
        let f = try Fixture(root: root, defaults: defaults, wrongSession: wrongSession,
            scopedContextMenu: scopedContextMenu, width: width, historyPages: historyPages); fixture = f
        f.facts["setup_phase"] = "body_entry"
        do { try body(f); completed = true }
        catch {
            f.facts["body_error_before_teardown"] = String(describing: error)
            throw error
        }
    }

    private func native(_ f: Fixture, ids: [UUID]? = nil) throws -> Native {
        let canonical = try admitInitialRecipe(f)
        // UUIDs come from the real canonical replay only AFTER all sixteen
        // intended ordered sources/revisions/payloads passed admission.
        let intendedNative = Array(canonical.prefix(10)).map(\.id)
        let intendedTail = Set(canonical.suffix(6).map(\.id))
        let expected = ids ?? intendedNative
        if ids == nil {
            let displayed = ChatTranscriptView.displayedMessages(messages: canonical, showAll: false)
            try need(displayed.map(\.sourceID) == f.intendedInitialSourceIDs
                && ChatTranscriptView.settledSplit(displayed) == 10
                && Set(intendedNative).isDisjoint(with: intendedTail),
                "intended sixteen canonical/ten settled/six tail recipe before native acceptance")
        }
        if ids != nil, f.history.isBrowsing || f.history.readingReserve != nil {
            // Reading native replacements need not issue a bootstrap receipt,
            // including an anchorless controller rejection at publication zero.
            // Initial sixteen/ten/six/bootstrap admission remains a prerequisite.
            return try currentNative(f, exactIDs: expected)
        }
        try wait("actual default TranscriptDocView installation") {
            self.descendants(f.host).contains {
                guard let text = $0 as? TranscriptDocView.HistoryMountTextView,
                      let owner = text.delegate as? TranscriptDocView.Coordinator else { return false }
                return owner.historyViewport === f.history.viewport && owner.historyMessageIDs == expected
                    && owner.nativeInstallation != nil && owner.sourceProjectionInstallation != nil
            }
        }
        let candidates = descendants(f.host).compactMap { $0 as? TranscriptDocView.HistoryMountTextView }
        try need(candidates.count == 1, "one actual native document")
        let text = try XCTUnwrap(candidates.first)
        let owner = try XCTUnwrap(text.delegate as? TranscriptDocView.Coordinator)
        let scroll = try XCTUnwrap(text.enclosingScrollView), document = try XCTUnwrap(scroll.documentView)
        try need(text.window === f.window && owner.historyViewport === f.history.viewport
            && owner.historyMessageIDs == expected && !f.window.isKeyWindow && !f.window.isMainWindow,
            "exact owner/window/source IDs")
        return Native(text: text, owner: owner, scroll: scroll, document: document)
    }
    private func admitInitialRecipe(_ f: Fixture) throws -> [CommandemChat.ChatMessage] {
        let canonical = try XCTUnwrap(f.chat.savedHistory).messages
        try need(f.intendedInitialRows.count == 16 && f.intendedInitialSourceIDs.count == 16
            && Set(f.intendedInitialSourceIDs).count == 16
            && canonical.count == 16 && canonical.map(\.sourceID) == f.intendedInitialSourceIDs
            && f.chat.messages.map(\.sourceID) == f.intendedInitialSourceIDs,
            "exact intended sixteen ordered canonical sources and six recent tail sources")
        let expected = try ChatHistoryRows.messages(f.intendedInitialRows, preserving: canonical)
        try need(canonical == expected, "every intended initial source revision and payload is exact")
        return canonical
    }
    private func rect(_ id: UUID, in n: Native) throws -> NSRect {
        let range = try XCTUnwrap(n.owner.ranges[id]), manager = try XCTUnwrap(n.text.layoutManager)
        let container = try XCTUnwrap(n.text.textContainer)
        manager.ensureLayout(for: container)
        let glyphs = manager.glyphRange(forCharacterRange: range, actualCharacterRange: nil)
        var value = manager.boundingRect(forGlyphRange: glyphs, in: container)
        value.origin.x += n.text.textContainerOrigin.x; value.origin.y += n.text.textContainerOrigin.y
        value = n.text.convert(value, to: n.document)
        try need(value.minY.isFinite && value.maxY.isFinite && value.height > 0, "actual finite TextKit anchor")
        return value
    }
    private func prepare(_ f: Fixture) throws -> (Native, ChatHistoryViewport.Snapshot, Anchor, String) {
        f.facts["setup_phase"] = "availability"
        try need(f.history.isAvailable && !f.history.isBrowsing && f.chat.processIdentifierForTesting == nil,
            "default available source without provider process")
        f.facts["setup_phase"] = "native_installation"
        let n = try native(f)
        let canonical = try admitInitialRecipe(f)
        try need(n.owner.historyMessageIDs == Array(canonical.prefix(10)).map(\.id)
            && Set(n.owner.historyMessageIDs).isDisjoint(with: Set(canonical.suffix(6).map(\.id))),
            "actual default native slice is exactly intended first ten, with all six intended tail rows outside")
        let aliases = n.owner.ranges.values.map { "\($0.location):\($0.length)" }
        try need(Set(aliases).count < aliases.count && n.owner.lastStyle?.foldSteps == true,
            "actual collapsed tool run aliases")
        let nativeFrame = n.text.convert(n.text.bounds, to: n.document)
        f.facts["setup_phase"] = "native_short_frame"
        f.facts["initial_whole_document_height"] = n.document.bounds.height
        f.facts["initial_native_frame_height"] = nativeFrame.height
        f.facts["initial_native_frame_min_y"] = nativeFrame.minY
        f.facts["initial_native_frame_max_y"] = nativeFrame.maxY
        f.facts["initial_clip_height"] = n.scroll.contentView.bounds.height
        try need(nativeFrame.height < n.scroll.contentView.bounds.height,
            "actual initial native settled document is shorter than clip")
        n.scroll.contentView.scroll(to: .zero) // setup only; never after source action
        n.scroll.reflectScrolledClipView(n.scroll.contentView)
        let storage = try XCTUnwrap(n.text.textStorage)
        let needle = (storage.string as NSString).range(of: "fixture-find-needle")
        try need(needle.location != NSNotFound, "unique initial selection/find needle rendered")
        n.text.setSelectedRange(needle) // actual native selection feeds real coordinator protection
        f.facts["setup_phase"] = "before_native_snapshot"
        f.facts["canonical_recipe_count"] = canonical.count
        f.facts["canonical_recipe_exact"] = canonical.map(\.sourceID) == f.intendedInitialSourceIDs
        f.facts["native_source_count"] = n.owner.historyMessageIDs.count
        f.facts["initial_height"] = n.document.bounds.height
        f.facts["clip_height"] = n.scroll.contentView.bounds.height
        f.facts["native_projection_installation_present"] = n.owner.sourceProjectionInstallation != nil
        let snapshot = try f.history.viewport.snapshotForAdoption()
        f.facts["native_snapshot_accepted"] = true
        f.facts["setup_phase"] = "native_snapshot_accepted"
        try need(snapshot.evidence.coverageComplete && snapshot.sourceProjection != nil
            && !snapshot.evidence.protectedIDs.isEmpty, "genuine native projection/coverage/selection protection")
        let anchorRect = try rect(snapshot.evidence.anchorID, in: n)
        f.observer = NotificationCenter.default.addObserver(forName: NSScrollView.didLiveScrollNotification,
            object: n.scroll, queue: .main) { [weak f] _ in MainActor.assumeIsolated { f?.live += 1 } }
        f.facts["initial_count"] = n.owner.historyMessageIDs.count
        f.facts["canonical_recipe_count"] = canonical.count
        f.facts["canonical_recipe_exact"] = canonical.map(\.sourceID) == f.intendedInitialSourceIDs
        f.facts["intended_native_count"] = 10; f.facts["intended_tail_count"] = 6
        f.facts["initial_height"] = n.document.bounds.height; f.facts["clip_height"] = n.scroll.contentView.bounds.height
        f.facts["initial_alias_count"] = aliases.count - Set(aliases).count
        f.facts["initial_anchor"] = snapshot.evidence.anchorID.uuidString
        let anchor = Anchor(id: snapshot.evidence.anchorID, offset: anchorRect.minY - n.scroll.contentView.bounds.minY)
        // Persist the actual initial receipt before requestOlder can fail or time out.
        f.facts["initial_anchor_offset"] = anchor.offset
        f.facts["initial_native_identities"] = [
            "text_identity": String(describing: ObjectIdentifier(n.text)),
            "coordinator_identity": String(describing: ObjectIdentifier(n.owner)),
            "scroll_identity": String(describing: ObjectIdentifier(n.scroll)),
            "clip_identity": String(describing: ObjectIdentifier(n.scroll.contentView)),
            "document_identity": String(describing: ObjectIdentifier(n.document))]
        return (n, snapshot, anchor, storage.string)
    }
    private func assertWitness(_ f: Fixture) throws {
        let args = try f.arguments()
        f.facts["request_arguments_match"] = args == f.expectedArguments
        try need(args == f.expectedArguments, "exactly one strict fake CLI request")
        let completion = try String(contentsOf: f.completedResponse, encoding: .utf8)
        f.facts["producer_response_completed"] = completion == f.expectedCompletion
        try need(completion == f.expectedCompletion
            && !FileManager.default.fileExists(atPath: f.producerFailure.path),
            "producer successfully emitted complete pinned digest/byte-count response and exited without pipe failure")
        try need(Self.sha(Data(contentsOf: f.executable)) == f.scriptDigest
            && Self.sha(Data(contentsOf: f.response)) == f.responseDigest, "fixture executable/response unchanged")
    }

    private func currentNative(_ f: Fixture, exactIDs: [UUID],
                               file: StaticString = #fileID, line: UInt = #line) throws -> Native {
        // Post-live lookup does not re-admit the sixteen-row recipe. Its real
        // incoming action has appended a seventeenth row. Reading installs
        // authenticate through source proof and the closed controller state,
        // not an intentionally absent bootstrap NativeInstallation receipt.
        let reading = f.history.isBrowsing || f.history.readingReserve != nil
        // Preserve the original latch and acceptance conjunction. A persisted
        // mode change can make this wait unsatisfiable; record it before choosing
        // a treatment. The single failure log did not identify its false clause.
        var observedReadingStates: [Bool] = [], readingTraceOverflow = false
        func waitClauses() -> [String: Any] {
            let current = f.history.isBrowsing || f.history.readingReserve != nil
            let batch = f.history.batch
            let currentToken = f.history.viewport.currentToken
            let publication = f.history.publication
            var batchClauses: [String: Bool] = ["batch_present": false,
                "batch_not_loading": false, "batch_not_restore_pending": false,
                "batch_not_restore_failed": false, "batch_ids_match": false,
                "batch_token_current": false, "batch_publication_current": false]
            if let batch {
                batchClauses["batch_present"] = true
                batchClauses["batch_not_loading"] = !batch.loading
                batchClauses["batch_not_restore_pending"] = !batch.restorePending
                batchClauses["batch_not_restore_failed"] = !batch.restoreFailed
                batchClauses["batch_ids_match"] = batch.windowIDs == exactIDs
                batchClauses["batch_token_current"] = currentToken.map { batch.token == $0 } ?? false
                batchClauses["batch_publication_current"] = batch.token.publication == publication
            }
            let texts = self.descendants(f.host).compactMap { $0 as? TranscriptDocView.HistoryMountTextView }
            var nativeClauses: [[String: Any]] = []
            for text in texts.prefix(4) {
                let owner = text.delegate as? TranscriptDocView.Coordinator
                let source = owner?.sourceProjectionInstallation
                var clauses: [String: Bool] = ["coordinator_present": owner != nil, "source_present": source != nil,
                    "history_ids_match": false, "viewport_match": false, "owned_window_match": text.window === f.window,
                    "source_owner_match": false, "source_view_match": false,
                    "source_publication_current": false, "projection_ids_match": false,
                    "reading_or_bootstrap_receipt": false]
                if let owner, let source {
                    clauses["history_ids_match"] = owner.historyMessageIDs == exactIDs
                    clauses["viewport_match"] = owner.historyViewport === f.history.viewport
                    clauses["source_owner_match"] = source.owner === owner
                    clauses["source_view_match"] = source.view === text
                    clauses["source_publication_current"] = source.publication == publication
                    clauses["projection_ids_match"] = source.projection.allSourceIDs == exactIDs
                    clauses["reading_or_bootstrap_receipt"] = reading || owner.nativeInstallation != nil
                }
                nativeClauses.append(["clauses": clauses, "all_clauses": clauses.values.allSatisfy { $0 },
                    "actual_id_count": owner?.historyMessageIDs.count ?? 0,
                    "source_publication": source.map { String($0.publication) } ?? "missing"])
            }
            // Failure-only bounded census: distinguish an absent native host
            // from a hosted document outside the LazyVStack viewport. Read no
            // text, source IDs, owner data, pixels or layout/proof operations.
            func finite(_ value: CGFloat) -> Any { value.isFinite ? Double(value) as Any : NSNull() }
            func geometry(_ value: NSRect) -> [String: Any] {
                ["x": finite(value.minX), "y": finite(value.minY),
                 "width": finite(value.width), "height": finite(value.height)]
            }
            var queue: [NSView] = [f.host], next = 0, visited = 0
            var censusOverflow = false, textOverflow = false
            var textCount = 0, nativeCensus: [[String: Any]] = []
            var scrollCount = 0, clipCount = 0
            var scrollCensus: [[String: Any]] = [], clipCensus: [[String: Any]] = []
            while next < queue.count, visited < 512 {
                let view = queue[next]; next += 1; visited += 1
                let children = view.subviews
                let room = max(0, 512 - queue.count)
                if children.count > room { censusOverflow = true }
                queue.append(contentsOf: children.prefix(room))
                if let scroll = view as? NSScrollView {
                    scrollCount += 1
                    if scrollCensus.count < 4 {
                        let clip = scroll.contentView, document = scroll.documentView
                        var row: [String: Any] = ["class": String(reflecting: type(of: scroll)),
                            "scroll_identity": String(describing: ObjectIdentifier(scroll)),
                            "owned_window": scroll.window === f.window, "frame": geometry(scroll.frame),
                            "bounds": geometry(scroll.bounds), "clip_bounds": geometry(clip.bounds),
                            "clip_frame": geometry(clip.frame), "clip_flipped": clip.isFlipped,
                            "clip_in_host": geometry(clip.convert(clip.bounds, to: f.host)),
                            "has_vertical_scroller": scroll.hasVerticalScroller,
                            "has_horizontal_scroller": scroll.hasHorizontalScroller]
                        if let document {
                            let maximumY = max(document.bounds.minY, document.bounds.maxY - clip.bounds.height)
                            row["document_identity"] = String(describing: ObjectIdentifier(document))
                            row["document_class"] = String(reflecting: type(of: document))
                            row["document_frame"] = geometry(document.frame)
                            row["document_bounds"] = geometry(document.bounds)
                            row["document_visible_rect"] = geometry(document.visibleRect)
                            row["document_visible_empty"] = document.visibleRect.isEmpty
                            row["document_flipped"] = document.isFlipped
                            row["clip_valid_min_y"] = finite(document.bounds.minY)
                            row["clip_valid_max_y"] = finite(maximumY)
                            row["clip_origin_out_of_document_range"] = clip.bounds.minY < document.bounds.minY - 0.5
                                || clip.bounds.minY > maximumY + 0.5
                            let parts = document.subviews
                            row["document_child_count"] = parts.count
                            row["document_children_overflow"] = parts.count > 8
                            row["document_children"] = parts.prefix(8).map { part -> [String: Any] in
                                ["class": String(reflecting: type(of: part)), "frame": geometry(part.frame),
                                 "bounds": geometry(part.bounds), "visible_rect": geometry(part.visibleRect),
                                 "hidden": part.isHiddenOrHasHiddenAncestor, "children": part.subviews.count]
                            }
                        }
                        scrollCensus.append(row)
                    }
                }
                if let clip = view as? NSClipView {
                    clipCount += 1
                    if clipCensus.count < 4 {
                        clipCensus.append(["class": String(reflecting: type(of: clip)),
                            "owned_window": clip.window === f.window, "frame": geometry(clip.frame),
                            "bounds": geometry(clip.bounds), "visible_rect": geometry(clip.visibleRect),
                            "document_class": clip.documentView.map { String(reflecting: type(of: $0)) } ?? "nil",
                            "document_bounds": clip.documentView.map { geometry($0.bounds) } ?? [:]])
                    }
                }
                guard let text = view as? NSTextView else { continue }
                textCount += 1
                guard nativeCensus.count < 8 else { textOverflow = true; continue }
                let scroll = text.enclosingScrollView
                let rectInHost = text.convert(text.bounds, to: f.host)
                let visible = text.visibleRect
                var row: [String: Any] = [
                    "view_class": String(reflecting: type(of: text)),
                    "owner_class": text.delegate.map { String(reflecting: type(of: $0)) } ?? "nil",
                    "is_history_mount": text is TranscriptDocView.HistoryMountTextView,
                    "owned_window": text.window === f.window,
                    "has_superview": text.superview != nil,
                    "hidden": text.isHiddenOrHasHiddenAncestor,
                    "storage_utf16_count": text.textStorage?.length ?? -1,
                    "frame_in_host": geometry(rectInHost), "bounds": geometry(text.bounds),
                    "visible_rect": geometry(visible), "visible_rect_nonempty": !visible.isEmpty,
                    "enclosing_scroll": scroll != nil]
                if let scroll {
                    row["clip_bounds"] = geometry(scroll.contentView.bounds)
                    row["document_bounds"] = scroll.documentView.map { geometry($0.bounds) } ?? [:]
                    row["clip_in_host"] = geometry(scroll.contentView.convert(scroll.contentView.bounds, to: f.host))
                }
                if let owner = text.delegate as? TranscriptDocView.Coordinator {
                    row["history_viewport_matches"] = owner.historyViewport === f.history.viewport
                    row["dismantled"] = owner.dismantled
                    row["installed_source_count"] = owner.historyMessageIDs.count
                    row["source_installation_present"] = owner.sourceProjectionInstallation != nil
                    row["bootstrap_receipt_present"] = owner.nativeInstallation != nil
                }
                nativeCensus.append(row)
            }
            if next < queue.count { censusOverflow = true }
            let latest = ChatTranscriptView.displayedMessages(messages: f.chat.messages, showAll: false)
            let hostCensus: [String: Any] = ["visited_view_count": visited, "view_limit": 512,
                "view_overflow": censusOverflow, "text_count_within_view_bound": textCount,
                "text_limit": 8, "text_overflow": textOverflow, "texts": nativeCensus,
                "scroll_count": scrollCount, "scroll_limit": 4, "scroll_overflow": scrollCount > 4, "scrolls": scrollCensus,
                "clip_count": clipCount, "clip_limit": 4, "clip_overflow": clipCount > 4, "clips": clipCensus,
                "host_frame": geometry(f.host.frame), "host_bounds": geometry(f.host.bounds),
                "owned_window_frame": geometry(f.window.frame), "owned_window_visible": f.window.isVisible,
                "owned_window_key": f.window.isKeyWindow, "owned_window_main": f.window.isMainWindow,
                "latest_message_count": latest.count,
                "latest_settled_count": ChatTranscriptView.settledSplit(latest),
                "retained_viewport_boundary": f.history.viewport.passiveNativeBoundaryForTesting()]
            let observation: [String: Any] = ["reading_latched": reading, "reading_current": current,
                "reading_latch_matches": current == reading, "observed_reading_states": observedReadingStates,
                "reading_trace_overflow": readingTraceOverflow, "batch_required": reading,
                "batch_clauses": batchClauses, "batch_gate": !reading || batchClauses.values.allSatisfy { $0 },
                "batch_publication": batch.map { String($0.token.publication) } ?? "missing",
                "history_publication": String(publication),
                "viewport_publication": currentToken.map { String($0.publication) } ?? "missing",
                "expected_id_count": exactIDs.count, "native_candidate_count": texts.count,
                "native_candidate_overflow": texts.count > 4, "native_candidates": nativeClauses,
                "bounded_host_census": hostCensus,
                "latest_follow_events": f.latestFollowEvents,
                "latest_follow_event_limit": 96,
                "latest_follow_overflow": f.latestFollowOverflow]
            f.facts["current_native_wait_timeout"] = observation
            return observation
        }
        try wait("actual current native source window", diagnostics: waitClauses, file: file, line: line) {
            let observed = f.history.isBrowsing || f.history.readingReserve != nil
            if observedReadingStates.last != observed {
                if observedReadingStates.count < 8 { observedReadingStates.append(observed) }
                else { readingTraceOverflow = true }
            }
            guard (f.history.isBrowsing || f.history.readingReserve != nil) == reading else { return false }
            if reading {
                guard let batch = f.history.batch, !batch.loading,
                      !batch.restorePending, !batch.restoreFailed,
                      batch.windowIDs == exactIDs, batch.token == f.history.viewport.currentToken,
                      batch.token.publication == f.history.publication else { return false }
            }
            return self.descendants(f.host).contains {
                guard let text = $0 as? TranscriptDocView.HistoryMountTextView,
                      let owner = text.delegate as? TranscriptDocView.Coordinator,
                      let source = owner.sourceProjectionInstallation else { return false }
                return owner.historyMessageIDs == exactIDs && owner.historyViewport === f.history.viewport
                    && text.window === f.window && source.owner === owner && source.view === text
                    && source.publication == f.history.publication && source.projection.allSourceIDs == exactIDs
                    && (reading || owner.nativeInstallation != nil)
            }
        }
        let candidates = descendants(f.host).compactMap { $0 as? TranscriptDocView.HistoryMountTextView }
            .filter { ($0.delegate as? TranscriptDocView.Coordinator)?.historyMessageIDs == exactIDs }
        try need(candidates.count == 1, "one exact current native document")
        let text = try XCTUnwrap(candidates.first), owner = try XCTUnwrap(text.delegate as? TranscriptDocView.Coordinator)
        let scroll = try XCTUnwrap(text.enclosingScrollView), document = try XCTUnwrap(scroll.documentView)
        let source = try XCTUnwrap(owner.sourceProjectionInstallation)
        try need((f.history.isBrowsing || f.history.readingReserve != nil) == reading && text.window === f.window
            && owner.historyViewport === f.history.viewport && owner.historyMessageIDs == exactIDs
            && source.publication == f.history.publication && source.projection.allSourceIDs == exactIDs
            && source.matches(view: text, owner: owner)
            && !f.window.isKeyWindow && !f.window.isMainWindow,
            "actual current source installation, publication, native body, IDs and owned window")
        if reading {
            let batch = try XCTUnwrap(f.history.batch)
            try need(!batch.loading && !batch.restorePending && !batch.restoreFailed
                && batch.windowIDs == exactIDs
                && batch.token == f.history.viewport.currentToken,
                "reading native lookup follows the actual closed controller state/current token")
            // Closed controller state does not alone certify a final native
            // restore pass for anchorless rejection. Its test separately checks
            // the authenticated unchanged source/body/owner/exact anchor outcome.
            // Exactly one native measurement after the closed state; never
            // repeat snapshotForAdoption or force layout in the wait predicate.
            let snapshot = try f.history.viewport.snapshotForAdoption()
            try need(snapshot.evidence.token == batch.token && snapshot.evidence.currentIDs == exactIDs
                && snapshot.evidence.coverageComplete && snapshot.sourceProjection === source.projection
                && owner.sourceProjectionInstallation === source
                && f.history.viewport.currentToken == batch.token,
                "one actual native snapshot authenticates current source proof and coverage")
            f.facts["reading_lookup_closed_controller_snapshot"] = true
            f.facts["reading_lookup_controller_anchor_present"] = batch.anchorID != nil
            f.facts["reading_lookup_publication"] = batch.token.publication
            f.facts["reading_lookup_current_id_count"] = snapshot.evidence.currentIDs.count
        } else {
            try need(owner.nativeInstallation != nil, "actual latest bootstrap installation receipt")
        }
        return Native(text: text, owner: owner, scroll: scroll, document: document)
    }
    private func checkCaps(_ f: Fixture) throws {
        let messages = f.history.displayedMessages
        let cost = messages.reduce(0) { $0 + ChatHistoryReadingCost.cost($1) }
        f.facts["reading_control_count"] = messages.count; f.facts["reading_control_cost"] = cost
        try need(messages.count <= 60 && cost <= 12_000,
            "reading rows and cost remain bounded")
    }
    private func matchesInitialNativeReceipt(_ f: Fixture, native n: Native) -> Bool {
        guard let initial = f.facts["initial_native_identities"] as? [String: String] else { return false }
        return initial == [
            "text_identity": String(describing: ObjectIdentifier(n.text)),
            "coordinator_identity": String(describing: ObjectIdentifier(n.owner)),
            "scroll_identity": String(describing: ObjectIdentifier(n.scroll)),
            "clip_identity": String(describing: ObjectIdentifier(n.scroll.contentView)),
            "document_identity": String(describing: ObjectIdentifier(n.document))]
    }
    private func checkReserve(_ f: Fixture, native n: Native, expected: Double, phase: String) throws {
        let reserve = f.history.readingReserve
        let height = reserve?.height ?? 0
        f.facts[phase + "_reserve_height"] = height
        f.facts[phase + "_reading"] = f.history.isBrowsing
        try need(height.isFinite && height >= 0 && height <= expected && abs(height - expected) <= 0.01
            && (expected > 0 ? (f.history.isBrowsing && reserve != nil) : reserve == nil),
            "exact reading-only bounded reserve at " + phase)
        #if DEBUG
        let body = try XCTUnwrap(n.owner.historyBodyHeightForTesting,
            "INSTRUMENT_INVALID: actual native body size receipt unavailable")
        let allocated = Double(n.owner.historyAllocatedReserveHeightForTesting)
        f.facts[phase + "_native_body_height"] = body
        f.facts[phase + "_native_allocated_reserve"] = allocated
        f.facts[phase + "_native_frame_height"] = n.text.frame.height
        f.facts[phase + "_native_bounds_height"] = n.text.bounds.height
        try need(body.isFinite && body >= 0 && allocated.isFinite && abs(allocated - expected) <= 0.01
            && abs(Double(n.text.frame.height) - body - allocated) <= 2
            && abs(Double(n.text.bounds.height) - body - allocated) <= 2,
            "actual native body plus allocated reserve at " + phase)
        #else
        throw invalid("reserve acceptance requires the actual DEBUG layout receipts")
        #endif
    }
    private func captureOwned(_ f: Fixture, phase: String) throws {
        guard let rawRoot = ProcessInfo.processInfo.environment["COMMANDEM_PAGING_CAPTURE_DIR"] else {
            f.facts["capture_opt_in"] = "not_requested"
            return // ordinary full-suite execution writes no persistent capture artifacts
        }
        f.facts["capture_requested"] = true
        do {
            try need(!f.window.isKeyWindow && !f.window.isMainWindow,
                "capture only the non-key owned synthetic window")
            if f.captureRoot == nil {
                let admitted = URL(fileURLWithPath: rawRoot, isDirectory: true).standardizedFileURL
                let attributes = try FileManager.default.attributesOfItem(atPath: admitted.path)
                let resources = try admitted.resourceValues(forKeys: [.isDirectoryKey, .isSymbolicLinkKey])
                let owner = (attributes[.ownerAccountID] as? NSNumber)?.uint32Value
                let mode = (attributes[.posixPermissions] as? NSNumber)?.intValue ?? -1
                try need(rawRoot.hasPrefix("/") && admitted.path == admitted.resolvingSymlinksInPath().path
                    && resources.isDirectory == true && resources.isSymbolicLink != true
                    && owner == getuid() && mode >= 0 && mode & 0o077 == 0,
                    "capture opt-in must name an existing owned private absolute nonsymlink directory")
                let directory = admitted.appendingPathComponent("mounted-reserve-" + UUID().uuidString)
                try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false,
                    attributes: [.posixPermissions: 0o700])
                f.captureRoot = directory // retained only under explicit private capture opt-in
            }
            let directory = try XCTUnwrap(f.captureRoot).appendingPathComponent(phase)
            try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false,
                attributes: [.posixPermissions: 0o700])
            let result = try WindowSelfCapture.captureLatest(window: f.window, supportDirectory: directory)
            try need(result.opaqueFraction >= WindowSelfCapture.completenessFloor,
                "standard eighty-percent owned-window capture completeness")
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: result.url.path)
            let bytes = try Data(contentsOf: result.url)
            let decoded = NSBitmapImageRep(data: bytes)
            // Retain actual API metadata independently of interleavable stdout.
            // This private receipt exists only under the explicit capture opt-in.
            let receipt: [String: Any] = ["schema_version": 1, "phase": phase,
                "source": result.source == .windowServer ? "windowServer" : "viewHierarchy",
                "opaque_fraction": result.opaqueFraction, "sha256": Self.sha(bytes),
                "pixels": decoded.map { [$0.pixelsWide, $0.pixelsHigh] } ?? [],
                "png": "diagnostics/window-latest.png", "synthetic_only": true]
            let receiptURL = directory.appendingPathComponent("CAPTURE_RECEIPT.json")
            try JSONSerialization.data(withJSONObject: receipt, options: [.sortedKeys])
                .write(to: receiptURL, options: .atomic)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: receiptURL.path)
            f.captureFacts.append(["phase": phase, "url": result.url.path, "sha256": Self.sha(bytes),
                "opaque_fraction": result.opaqueFraction,
                "source": result.source == .windowServer ? "windowServer" : "viewHierarchy",
                "pixels": decoded.map { [$0.pixelsWide, $0.pixelsHigh] } ?? [],
                "synthetic_only": true, "visual_review_required": true])
            f.facts["captures"] = f.captureFacts
            f.facts["capture_status"] = "RENDERED_REQUIRES_PRIVATE_VISUAL_REVIEW"
            f.facts["retained_capture_directory"] = f.captureRoot?.path ?? "none"
        } catch {
            f.facts[phase + "_capture_failure"] = String(describing: error)
            f.facts["capture_status"] = "INVALID"
            throw NSError(domain: "MountedReserveCaptureInvalid", code: 1,
                userInfo: [NSLocalizedDescriptionKey: "CAPTURE_INVALID: " + String(describing: error)])
        }
    }
    private func loadedOlderForReserve(_ f: Fixture) throws -> (Native, Anchor, ChatHistoryViewport.Snapshot) {
        let (initialNative, before, anchor, _) = try prepare(f)
        try need(f.history.readingReserve == nil, "latest has no reserve before actual older action")
        let initial = Array(try admitInitialRecipe(f).prefix(10))
        let binding = f.history.bindingID
        f.facts["source_action_invoked"] = true
        f.history.requestOlder() // explicit production source action; never a wheel claim
        try wait("reserve control actual page and native restore closed", seconds: 15) {
            guard let batch = f.history.batch else { return false }
            return f.history.isBrowsing && !batch.loading && !batch.restorePending && !batch.restoreFailed
                && f.history.publication > before.evidence.token.publication
                && f.olderSources.isSubset(of: Set(f.history.displayedMessages.map(\.sourceID)))
                && HistoryPageCapture.Admission.shared.activeCount == 0
        }
        try assertWitness(f)
        let batch = try XCTUnwrap(f.history.batch), n = try native(f, ids: batch.windowIDs)
        try need(n.text === initialNative.text && n.owner === initialNative.owner
            && n.scroll === initialNative.scroll && matchesInitialNativeReceipt(f, native: n)
            && n.document === initialNative.document && f.history.bindingID == binding,
            "same native reader owner through actual successful older page")
        let bounds = try rect(anchor.id, in: n), clip = n.scroll.contentView.bounds
        try need(bounds.maxY > clip.minY && bounds.minY < clip.maxY
            && abs(bounds.minY - clip.minY - anchor.offset) <= 2,
            "actual older source anchor preserves exact identity and offset")
        let messages = f.history.displayedMessages
        let byID = Dictionary(uniqueKeysWithValues: messages.map { ($0.id, $0) })
        try need(initial.allSatisfy { byID[$0.id] == $0 }
            && before.evidence.visibleIDs.union(before.evidence.protectedIDs).isSubset(of: Set(messages.map(\.id)))
            && messages.map(\.id) == batch.windowIDs && n.owner.lastStyle?.foldSteps == true,
            "old visible/selected source payloads and folded native window survive")
        try checkCaps(f)
        try need(before.admittedViewportHeight.isFinite && before.admittedViewportHeight > 0,
            "real initial admitted viewport height")
        try checkReserve(f, native: n, expected: before.admittedViewportHeight, phase: "older")
        f.facts["older_anchor_offset"] = bounds.minY - clip.minY
        return (n, anchor, before)
    }
    private func latestNative(_ f: Fixture) throws -> Native {
        try wait("actual latest state and zero reading reserve") {
            !f.history.isBrowsing && f.history.readingReserve == nil && f.history.isAvailable
        }
        let displayed = ChatTranscriptView.displayedMessages(messages: f.chat.messages, showAll: false)
        let cost = displayed.reduce(0) { $0 + ChatHistoryReadingCost.cost($1) }
        try need(displayed.count <= 60 && cost <= 12_000, "ordinary latest row and cost caps")
        let ids = Array(displayed.prefix(ChatTranscriptView.settledSplit(displayed))).map(\.id)
        let n = try currentNative(f, exactIDs: ids)
        try checkReserve(f, native: n, expected: 0, phase: "latest")
        try need(f.history.navigation.capture() != nil && f.chat.processIdentifierForTesting == nil,
            "actual latest follow lease and no provider")
        return n
    }

    /// Passive receiver around the exact source transition, not fixture setup:
    /// a fresh96-event budget keeps initial paint from hiding later deliveries.
    private func observeLatestFollow(_ f: Fixture, path: String) -> () -> Void {
        #if DEBUG
        let previous = FallbackScrollConverge.observerForTesting
        f.latestFollowEvents = []; f.latestFollowOverflow = false
        f.facts["latest_follow_path"] = path
        FallbackScrollConverge.observerForTesting = { [weak f] event in
            guard let f else { return }
            if f.latestFollowEvents.count < 96 { f.latestFollowEvents.append(event) }
            else { f.latestFollowOverflow = true }
        }
        return {
            FallbackScrollConverge.observerForTesting = previous
            f.facts["latest_follow_events"] = f.latestFollowEvents
            f.facts["latest_follow_event_limit"] = 96
            f.facts["latest_follow_overflow"] = f.latestFollowOverflow
        }
        #else
        return {}
        #endif
    }

    private func ownedBottomToLatest(_ f: Fixture, native n: Native) throws {
        let finishFollowTrace = observeLatestFollow(f, path: "actual_owned_bottom")
        defer { finishFollowTrace() }
        let clip = n.scroll.contentView, document = n.document
        try need(clip.postsBoundsChangedNotifications, "real owned clip already posts native bounds notifications")
        let notices = BoundsNoticeCount()
        let observer = NotificationCenter.default.addObserver(forName: NSView.boundsDidChangeNotification,
            object: clip, queue: .main) { [weak notices] _ in
                MainActor.assumeIsolated { notices?.value += 1 }
            }
        defer { NotificationCenter.default.removeObserver(observer) }
        let origin = clip.bounds.minY
        let bottom = max(document.bounds.minY, document.bounds.maxY - clip.bounds.height)
        try need(bottom.isFinite && bottom - origin > 1, "actual owned downward room to measured document bottom")
        f.facts["bottom_input_route"] = "actual_owned_clip_bounds_change_not_wheel"
        f.facts["bottom_origin_before"] = origin; f.facts["bottom_requested_origin"] = bottom
        clip.scroll(to: NSPoint(x: clip.bounds.minX, y: bottom))
        n.scroll.reflectScrolledClipView(clip)
        let immediate = clip.bounds.minY
        f.facts["bottom_origin_immediate"] = immediate
        try need(immediate - origin > 1, "owned native bounds motion actually delivered")
        _ = try latestNative(f) // only the real owned-bounds callback may perform this transition
        try need(notices.value > 0, "genuine owned clip bounds notification observed")
        try assertWitness(f) // still exactly the one prior page, no implicit follow-up read
        f.facts["owned_bottom_bounds_notices"] = notices.value
        f.facts["owned_bottom_returned_latest"] = true
        try captureOwned(f, phase: "latest-after-owned-bottom")
    }

    func testExplicitOlderFromActualShortFoldedLatestFetchesAndRestoresExactAnchor() throws {
        try withFixture { f in
            let (initialNative, before, anchor, _) = try prepare(f)
            let initial = Array(try admitInitialRecipe(f).prefix(10))
            let binding = f.history.bindingID, presentation = f.history, viewport = f.history.viewport
            f.facts["source_action_invoked"] = true
            f.history.requestOlder() // Explicit source action. NO wheel claim.
            f.facts["presentation_failure_after_action"] = f.history.failure ?? "none"
            try wait("one actual page painted and native restore closed", seconds: 15) {
                guard let batch = f.history.batch else { return false }
                return f.history.isBrowsing && !batch.loading && !batch.restorePending && !batch.restoreFailed
                    && f.history.publication > before.evidence.token.publication
                    && f.olderSources.isSubset(of: Set(f.history.displayedMessages.map(\.sourceID)))
                    && HistoryPageCapture.Admission.shared.activeCount == 0
            }
            try assertWitness(f)
            let batch = try XCTUnwrap(f.history.batch), after = try native(f, ids: batch.windowIDs)
            let messages = f.history.displayedMessages, byID = Dictionary(uniqueKeysWithValues: messages.map { ($0.id, $0) })
            let kept = Set(messages.map(\.id)), rect = try rect(anchor.id, in: after)
            let offset = rect.minY - after.scroll.contentView.bounds.minY
            let visible = rect.maxY > after.scroll.contentView.bounds.minY && rect.minY < after.scroll.contentView.bounds.maxY
            let cost = messages.reduce(0) { $0 + ChatHistoryReadingCost.cost($1) }
            let actualSources = Set(messages.map(\.sourceID))
            f.facts["older_rows_painted"] = f.olderSources.isSubset(of: actualSources)
            f.facts["painted_count"] = messages.count; f.facts["painted_cost"] = cost
            f.facts["anchor_offset_before"] = anchor.offset; f.facts["anchor_offset_after"] = offset
            f.facts["anchor_visible"] = visible
            let selected = after.text.selectedRange()
            let storage = try XCTUnwrap(after.text.textStorage)
            f.facts["native_selected_span_preserved"] = selected.location <= storage.length
                && selected.length <= storage.length - selected.location
                && (storage.string as NSString).substring(with: selected) == "fixture-find-needle"
            XCTAssertTrue(f.history === presentation && f.history.viewport === viewport)
            XCTAssertTrue(after.text === initialNative.text && after.owner === initialNative.owner
                && after.scroll === initialNative.scroll && after.document === initialNative.document,
                "Exact initial native text/coordinator/scroll/document owner survives publication")
            XCTAssertEqual(f.history.bindingID, binding)
            XCTAssertEqual(messages.map(\.id), batch.windowIDs)
            XCTAssertTrue(before.evidence.visibleIDs.union(before.evidence.protectedIDs).isSubset(of: kept))
            for message in initial { XCTAssertEqual(byID[message.id], message, "Exact selected/visible source payload survives") }
            XCTAssertTrue(actualSources.isSubset(of: f.initialSources.union(f.olderSources)))
            XCTAssertTrue(f.olderSources.isSubset(of: actualSources))
            XCTAssertLessThanOrEqual(messages.count, 60); XCTAssertLessThanOrEqual(cost, 12_000)
            XCTAssertTrue(visible); XCTAssertEqual(offset, anchor.offset, accuracy: 2)
            XCTAssertEqual(after.owner.lastStyle?.foldSteps, true)
            let afterRanges = after.owner.ranges.values.map { "\($0.location):\($0.length)" }
            XCTAssertLessThan(Set(afterRanges).count, afterRanges.count, "Collapsed run remains collapsed after prepend")
            XCTAssertTrue(storage.string.contains("fixture-find-needle"), "Retained needle remains searchable")
            XCTAssertNil(f.chat.processIdentifierForTesting)
            try checkReserve(f, native: after, expected: before.admittedViewportHeight, phase: "positive_older")
            f.facts["functional_anchor_checks_completed"] = true
            try captureOwned(f, phase: "positive-older-anchor")
        }
    }

    func testIncomingLiveRetainsReserveUntilActualOwnedBottomMotionReturnsLatest() throws {
        try withFixture { f in
            let (readingNative, anchor, before) = try loadedOlderForReserve(f)
            try captureOwned(f, phase: "reading-before-incoming")
            let publication = f.history.publication, binding = f.history.bindingID
            let originalReserve = try XCTUnwrap(f.history.readingReserve)
            let readingMessages = f.history.displayedMessages, readingIDs = readingMessages.map(\.id)
            let original = readingNative.scroll.contentView.bounds.minY
            let originalClipSize = readingNative.scroll.contentView.bounds.size
            let originalDocumentSize = readingNative.document.bounds.size
            let count = f.chat.messages.count
            let originalChat = f.chat.messages
            let live = "Synthetic incoming live row while saved history is open."
            try f.send(["event": "message", "role": "assistant", "text": live, "historical": false])
            try wait("real incoming live message delivered without provider") {
                f.chat.messages.count == count + 1 && f.chat.messages.last?.text == live
                    && f.chat.messages.last?.historical == false
            }
            RunLoop.main.run(until: Date().addingTimeInterval(0.04))
            try need(Array(f.chat.messages.prefix(count)) == originalChat,
                "incoming append preserves every existing chat payload and identity")
            let afterLive = try currentNative(f, exactIDs: readingIDs)
            let afterAnchor = try rect(anchor.id, in: afterLive)
            try need(f.history.isBrowsing && f.history.readingReserve === originalReserve
                && f.history.bindingID == binding && f.history.publication == publication
                && f.history.displayedMessages == readingMessages && f.history.navigation.capture() == nil
                && afterLive.text === readingNative.text && afterLive.owner === readingNative.owner
                && afterLive.scroll === readingNative.scroll && afterLive.document === readingNative.document
                && matchesInitialNativeReceipt(f, native: afterLive)
                && abs(afterLive.scroll.contentView.bounds.minY - original) <= 2
                && abs(afterAnchor.minY - afterLive.scroll.contentView.bounds.minY - anchor.offset) <= 2,
                "incoming output never exits reading, replaces its owner, or jumps its source anchor")
            try checkReserve(f, native: afterLive, expected: before.admittedViewportHeight, phase: "incoming_reading")
            try checkCaps(f)
            f.facts["incoming_live_delivered"] = true
            f.facts["incoming_did_not_exit_reading"] = true
            f.facts["incoming_clip_document_geometry_unchanged"] =
                afterLive.scroll.contentView.bounds.size == originalClipSize && afterLive.document.bounds.size == originalDocumentSize
            f.facts["incoming_anchor_offset"] = afterAnchor.minY - afterLive.scroll.contentView.bounds.minY
            try captureOwned(f, phase: "reading-after-incoming")

            try ownedBottomToLatest(f, native: afterLive)
        }
    }

    func testRetainedOlderRebuildCannotOverwriteActualLatest() throws {
        try withFixture { f in
            let expectedLatestIDs = Array(try admitInitialRecipe(f).prefix(10)).map(\.id)
            let (older, _, _) = try loadedOlderForReserve(f)
            try need(older.owner.historyMessageIDs.count == 22 && f.history.publication == 1
                && f.history.viewport.currentToken?.publication == 1,
                "actual older writer must be publication1 with22 installed source IDs")
            let staleRebuild = try XCTUnwrap(older.owner.rebuild)
            let finishFollowTrace = observeLatestFollow(f, path: "retained_older_before_direct_latest")
            defer { finishFollowTrace() }
            f.facts["explicit_latest_source_action"] = true
            f.history.jumpLatest()
            let latest = try latestNative(f)
            let latestBinding = try XCTUnwrap(f.history.bindingID)
            let beforeHealthyToken = try XCTUnwrap(f.history.viewport.currentToken)
            let beforeHealthySource = try XCTUnwrap(latest.owner.sourceProjectionInstallation)
            try need(expectedLatestIDs.count == 10 && latest.owner.historyMessageIDs == expectedLatestIDs
                && beforeHealthyToken.presentation == latestBinding && beforeHealthyToken.publication == 0
                && f.history.publication == 0 && beforeHealthySource.publication == 0
                && beforeHealthySource.matches(view: latest.text, owner: latest.owner),
                "actual latest body/source proof/current viewport presentation and publication0 must agree before treatment")
            let currentRebuild = try XCTUnwrap(latest.owner.rebuild)
            let beforeHealthyText = latest.text.textStorage?.string
            let beforeHealthyRanges = latest.owner.ranges
            currentRebuild() // Actual healthy current callback, not a no-op test closure.
            let healthySource = latest.owner.sourceProjectionInstallation
            let healthy = latest.owner.historyMessageIDs == expectedLatestIDs
                && latest.text.textStorage?.string == beforeHealthyText && latest.owner.ranges == beforeHealthyRanges
                && healthySource != nil && healthySource !== beforeHealthySource
                && healthySource?.publication == 0
                && healthySource?.matches(view: latest.text, owner: latest.owner) == true
                && latest.owner.nativeInstallation != nil
                && f.history.viewport.currentToken == beforeHealthyToken
                && f.history.bindingID == latestBinding && f.history.publication == 0
            f.facts["retained_rebuild_healthy_current"] = healthy
            XCTAssertTrue(healthy, "Healthy current latest rebuild must actually write exact10 sources at publication0 before stale treatment")
            guard healthy else { return } // A failed opposite cannot qualify stale-write RED.

            let currentStorage = try XCTUnwrap(latest.text.textStorage)
            let currentBody = try XCTUnwrap(ChatHistoryViewport.sealNativeBody(currentStorage))
            let currentKey = latest.owner.key, currentRanges = latest.owner.ranges
            let currentIDs = latest.owner.historyMessageIDs
            let currentSource = try XCTUnwrap(latest.owner.sourceProjectionInstallation)
            let currentNative = try XCTUnwrap(latest.owner.nativeInstallation)
            let oldStorage = try XCTUnwrap(older.text.textStorage)
            let oldBody: NSAttributedString
            if oldStorage.length == 0 { oldBody = NSAttributedString(string: "") }
            else { oldBody = try XCTUnwrap(ChatHistoryViewport.sealNativeBody(oldStorage)) }
            let oldKey = older.owner.key, oldRanges = older.owner.ranges, oldIDs = older.owner.historyMessageIDs
            let oldSource = older.owner.sourceProjectionInstallation, oldNative = older.owner.nativeInstallation
            let token = try XCTUnwrap(f.history.viewport.currentToken)
            let publication = f.history.publication, displayed = f.history.displayedMessages
            let oldIsCurrent = older.text === latest.text && older.owner === latest.owner
            let oldWindowIsOwned = older.text.window === f.window
            let oldViewportIsOwned = older.owner.historyViewport === f.history.viewport
            let scope = oldIsCurrent && oldWindowIsOwned && oldViewportIsOwned && !older.owner.dismantled
                ? "same_owned_current" : "retained_other"
            f.facts["retained_rebuild_scope"] = "scope=\(scope) oldIsCurrent=\(oldIsCurrent) oldDismantled=\(older.owner.dismantled) oldWindowOwned=\(oldWindowIsOwned) oldViewportOwned=\(oldViewportIsOwned) oldCount=\(oldIDs.count) currentCount=\(currentIDs.count) currentPub=\(token.publication) currentPresentationMatches=\(token.presentation == latestBinding)"
            f.facts["retained_rebuild_invoked"] = true
            staleRebuild() // The retained actual pub1/22 closure is the only treatment.

            let currentBodyUnchanged = latest.text.textStorage === currentStorage
                && ChatHistoryViewport.nativeBodyMatches(currentBody, currentStorage)
            let oldBodyUnchanged = older.text.textStorage === oldStorage
                && ChatHistoryViewport.nativeBodyMatches(oldBody, oldStorage)
            let currentStateUnchanged = latest.owner.key == currentKey && latest.owner.ranges == currentRanges
                && latest.owner.historyMessageIDs == currentIDs
                && latest.owner.sourceProjectionInstallation === currentSource
                && latest.owner.nativeInstallation === currentNative
            let oldStateUnchanged = older.owner.key == oldKey && older.owner.ranges == oldRanges
                && older.owner.historyMessageIDs == oldIDs
                && older.owner.sourceProjectionInstallation === oldSource && older.owner.nativeInstallation === oldNative
            let tokenUnchanged = f.history.viewport.currentToken == token
            let bindingUnchanged = f.history.bindingID == latestBinding && f.history.publication == publication
                && f.history.displayedMessages == displayed
            let latestRemains = !f.history.isBrowsing && f.history.readingReserve == nil
            f.facts["retained_rebuild_result"] = "healthy=true invoked=true scope=\(scope) currentBody=\(currentBodyUnchanged) oldBody=\(oldBodyUnchanged) currentState=\(currentStateUnchanged) oldState=\(oldStateUnchanged) token=\(tokenUnchanged) binding=\(bindingUnchanged) latest=\(latestRemains) currentCount=\(latest.owner.historyMessageIDs.count) oldCount=\(older.owner.historyMessageIDs.count) viewportPub=\(f.history.viewport.currentToken?.publication.description ?? "nil")"
            // These are the semantic zero-write criteria. Keep exact failures;
            // never convert a delivered stale write into INSTRUMENT_INVALID.
            XCTAssertTrue(currentBodyUnchanged, "Retained older rebuild must not change actual current latest storage or attributes")
            XCTAssertTrue(oldBodyUnchanged, "Retained older rebuild must not mutate its retained old view storage or attributes")
            XCTAssertEqual(latest.owner.key, currentKey, "Current native key remains installed")
            XCTAssertEqual(latest.owner.ranges, currentRanges, "Current native ranges remain installed")
            XCTAssertEqual(latest.owner.historyMessageIDs, currentIDs, "Current native source IDs remain installed")
            XCTAssertEqual(latest.owner.historyMessageIDs, expectedLatestIDs, "Actual latest10 native sources cannot be overwritten by old22")
            XCTAssertTrue(latest.owner.sourceProjectionInstallation === currentSource, "Current renderer source proof remains identical")
            XCTAssertTrue(latest.owner.nativeInstallation === currentNative, "Current native proof remains identical")
            XCTAssertEqual(older.owner.key, oldKey, "Retained old native key remains unchanged")
            XCTAssertEqual(older.owner.ranges, oldRanges, "Retained old ranges remain unchanged")
            XCTAssertEqual(older.owner.historyMessageIDs, oldIDs, "Retained old source IDs remain unchanged")
            XCTAssertTrue(older.owner.sourceProjectionInstallation === oldSource, "Retained old source proof remains identical")
            XCTAssertTrue(older.owner.nativeInstallation === oldNative, "Retained old native proof remains identical")
            XCTAssertEqual(f.history.viewport.currentToken, token, "Retained old writer cannot raise current latest publication")
            XCTAssertEqual(f.history.bindingID, latestBinding, "Actual latest presentation binding stays current")
            XCTAssertEqual(f.history.publication, publication)
            XCTAssertEqual(f.history.displayedMessages, displayed)
            XCTAssertTrue(latestRemains, "Stale callback cannot exit latest or add a reading reserve")
        }
    }

    func testActualOwnedBottomWithoutResizeClearsReserveAndNativeBlankTail() throws {
        try withFixture { f in
            let (n, _, _) = try loadedOlderForReserve(f)
            f.facts["owned_bottom_fixture"] = "fresh_successful_restore_without_incoming_or_resize"
            try ownedBottomToLatest(f, native: n)
        }
    }

    func testRealOwnedClipFrameResizeThenClampRetainsReadingReserve() throws {
        try withFixture { f in
            let (n, _, before) = try loadedOlderForReserve(f)
            f.facts["resize_phase"] = "actual_older_restore_closed"
            let originalReserve = try XCTUnwrap(f.history.readingReserve)
            let binding = f.history.bindingID, publication = f.history.publication
            let messages = f.history.displayedMessages
            let clip = n.scroll.contentView, document = n.document
            try need(clip.postsBoundsChangedNotifications && clip.bounds.height > 48 && clip.frame.height > 48
                && !clip.isRotatedOrScaledFromBase
                && abs(clip.frame.width - clip.bounds.width) <= 0.01
                && abs(clip.frame.height - clip.bounds.height) <= 0.01,
                "actual owned clip has unscaled frame/bounds, native bounds notifications and resize room")
            let priorPostsFrame = clip.postsFrameChangedNotifications
            // Configure before observers/baseline: a configuration-time frame
            // notification is not treatment A and must not count as its receipt.
            clip.postsFrameChangedNotifications = true
            let notices = BoundsNoticeCount(), frameNotices = BoundsNoticeCount()
            let observer = NotificationCenter.default.addObserver(forName: NSView.boundsDidChangeNotification,
                object: clip, queue: .main) { [weak notices, weak clip, weak document] _ in
                    MainActor.assumeIsolated {
                        guard let notices, let clip, let document else { return }
                        notices.value += 1
                        if notices.receipts.count < 8 {
                            notices.receipts.append(["origin": Double(clip.bounds.minY),
                                "width": Double(clip.bounds.width), "height": Double(clip.bounds.height),
                                "document_min_y": Double(document.bounds.minY),
                                "document_max_y": Double(document.bounds.maxY),
                                "document_height": Double(document.bounds.height)])
                        } else { notices.overflow = true }
                    }
                }
            let frameObserver = NotificationCenter.default.addObserver(forName: NSView.frameDidChangeNotification,
                object: clip, queue: .main) { [weak frameNotices, weak clip, weak document] _ in
                    MainActor.assumeIsolated {
                        guard let frameNotices, let clip, let document else { return }
                        frameNotices.value += 1
                        if frameNotices.receipts.count < 8 {
                            frameNotices.receipts.append(["frame_x": Double(clip.frame.minX),
                                "frame_y": Double(clip.frame.minY), "frame_width": Double(clip.frame.width),
                                "frame_height": Double(clip.frame.height), "origin": Double(clip.bounds.minY),
                                "width": Double(clip.bounds.width), "height": Double(clip.bounds.height),
                                "document_min_y": Double(document.bounds.minY),
                                "document_max_y": Double(document.bounds.maxY),
                                "document_height": Double(document.bounds.height)])
                        } else { frameNotices.overflow = true }
                    }
                }
            defer {
                NotificationCenter.default.removeObserver(observer)
                NotificationCenter.default.removeObserver(frameObserver)
                clip.postsFrameChangedNotifications = priorPostsFrame
            }
            let original = clip.bounds, originalFrame = clip.frame
            let originalDocumentBounds = document.bounds
            // Real physical viewport resize; never scale bounds or repair origin.
            clip.setFrameSize(NSSize(width: originalFrame.width, height: originalFrame.height - 24))
            let geometry = clip.bounds, geometryFrame = clip.frame
            let noticesAfterGeometry = notices.value, framesAfterGeometry = frameNotices.value
            let geometryDocumentBounds = document.bounds
            let matchingFrameA = frameNotices.receipts.prefix(framesAfterGeometry).contains { receipt in
                receipt["frame_x"] == Double(geometryFrame.minX) && receipt["frame_y"] == Double(geometryFrame.minY)
                    && receipt["frame_width"] == Double(geometryFrame.width) && receipt["frame_height"] == Double(geometryFrame.height)
                    && receipt["origin"] == Double(geometry.minY) && receipt["width"] == Double(geometry.width)
                    && receipt["height"] == Double(geometry.height)
                    && receipt["document_min_y"] == Double(originalDocumentBounds.minY)
                    && receipt["document_max_y"] == Double(originalDocumentBounds.maxY)
                    && receipt["document_height"] == Double(originalDocumentBounds.height)
            }
            let matchingBoundsA = notices.receipts.prefix(noticesAfterGeometry).contains { receipt in
                receipt["origin"] == Double(geometry.minY) && receipt["width"] == Double(geometry.width)
                    && receipt["height"] == Double(geometry.height)
                    && receipt["document_min_y"] == Double(originalDocumentBounds.minY)
                    && receipt["document_max_y"] == Double(originalDocumentBounds.maxY)
                    && receipt["document_height"] == Double(originalDocumentBounds.height)
            }
            let route = noticesAfterGeometry == 0 ? "frame_only" : "frame_and_bounds"
            f.facts["resize_carrier"] = "real_owned_clip_frame"
            f.facts["resize_notification_route"] = route
            f.facts["old_two_bounds_b1_claim"] = "NOT_CLAIMED"
            f.facts["new_user_bottom_after_resize"] = "UNQUALIFIED"
            f.facts["resize_event_a_frame_notices"] = framesAfterGeometry
            f.facts["resize_event_a_matching_frame_receipt"] = matchingFrameA
            f.facts["resize_event_a_matching_bounds_receipt"] = matchingBoundsA
            f.facts["resize_old_origin"] = original.minY
            f.facts["resize_old_height"] = original.height
            f.facts["resize_event_a_origin"] = geometry.minY
            f.facts["resize_event_a_height"] = geometry.height
            f.facts["resize_event_a_notices"] = noticesAfterGeometry
            #if DEBUG
            // Record this NEW frame carrier before admission; frame notices
            // never substitute for the old two-bounds B1 experiment.
            func number(_ value: Double) -> String {
                value.isFinite ? String(format: "%.6f", value) : "nonfinite"
            }
            func geometryText(_ value: NSRect) -> String {
                [value.minX, value.minY, value.width, value.height].map { number(Double($0)) }.joined(separator: ",")
            }
            func emitA(_ kind: String, _ value: String) {
                let generated = self.name
                let method = generated.utf8.count < 256
                    && generated.utf8.allSatisfy { $0 >= 0x20 && $0 <= 0x7e } ? generated : "INVALID_TEST_LABEL"
                let proposed = "MOUNTED_BOUNDARY_V1\tmethod=\(method)\tkind=\(kind)\tvalue=\(value)\n"
                let line = proposed.utf8.count < 1024 ? proposed
                    : "MOUNTED_BOUNDARY_V1\tmethod=\(method)\tkind=\(kind)\tvalue=INVALID_DIAGNOSTIC_RECORD\n"
                FileHandle.standardError.write(Data(line.utf8))
            }
            emitA("frame_a_geometry", "oldFrame=\(geometryText(originalFrame)) oldClip=\(geometryText(original)) oldDoc=\(geometryText(originalDocumentBounds)) actualFrame=\(geometryText(geometryFrame)) actualClip=\(geometryText(geometry)) actualDoc=\(geometryText(geometryDocumentBounds)) frames=\(framesAfterGeometry) bounds=\(noticesAfterGeometry) route=\(route)")
            func receiptText(_ receipt: [String: Double]?, fields: [String]) -> String {
                guard let receipt else { return "none" }
                return fields.map { receipt[$0].map(number) ?? "missing" }.joined(separator: ",")
            }
            let boundsFields = ["origin", "width", "height", "document_min_y", "document_max_y", "document_height"]
            let frameFields = ["frame_x", "frame_y", "frame_width", "frame_height"] + boundsFields
            emitA("frame_a_receipts", "frameMatch=\(matchingFrameA) boundsMatch=\(matchingBoundsA) frameOverflow=\(frameNotices.overflow) boundsOverflow=\(notices.overflow) firstFrame=\(receiptText(frameNotices.receipts.first, fields: frameFields)) lastFrame=\(receiptText(frameNotices.receipts.last, fields: frameFields)) firstBounds=\(receiptText(notices.receipts.first, fields: boundsFields)) lastBounds=\(receiptText(notices.receipts.last, fields: boundsFields))")
            #endif
            try need(abs(geometry.height - original.height) > 1
                && abs(geometry.minY - original.minY) <= 0.01
                && abs(originalFrame.height - geometryFrame.height - 24) <= 0.01
                && abs(original.height - geometry.height - 24) <= 0.01
                && geometryFrame.origin == originalFrame.origin && geometryFrame.width == originalFrame.width
                && geometry.width == original.width && framesAfterGeometry > 0,
                "real frame event A changes clip height by24 at the original scroll origin")
            try need(geometryDocumentBounds == originalDocumentBounds && matchingFrameA
                && (noticesAfterGeometry == 0 || matchingBoundsA) && !frameNotices.overflow && !notices.overflow,
                "real frame A has an exact frame receipt and separately qualified optional bounds receipts")
            f.facts["resize_phase"] = "actual_geometry_a_delivered"
            let bottom = max(document.bounds.minY, document.bounds.maxY - geometry.height)
            try need(bottom.isFinite && bottom - geometry.minY > 1,
                "actual post-resize document has downward clamp room")
            clip.scroll(to: NSPoint(x: geometry.minX, y: bottom)) // real owned clamp event B; no notification post
            n.scroll.reflectScrolledClipView(clip)
            let clamp = clip.bounds
            f.facts["resize_event_b_origin"] = clamp.minY
            f.facts["resize_event_b_height"] = clamp.height
            f.facts["resize_event_b_requested_bottom"] = bottom
            let reachedBottom = abs(clamp.minY - bottom) <= 0.01
                || clamp.maxY >= document.bounds.maxY
            let matchingB = notices.receipts.dropFirst(noticesAfterGeometry).contains { receipt in
                receipt["origin"] == Double(clamp.minY) && receipt["width"] == Double(geometry.width)
                    && receipt["height"] == Double(geometry.height)
                    && receipt["document_min_y"] == Double(geometryDocumentBounds.minY)
                    && receipt["document_max_y"] == Double(geometryDocumentBounds.maxY)
                    && receipt["document_height"] == Double(geometryDocumentBounds.height)
            }
            f.facts["resize_event_b_reached_measured_bottom"] = reachedBottom
            f.facts["resize_event_b_matching_receipt"] = matchingB
            f.facts["resize_event_b_document_bounds_stable"] = document.bounds == geometryDocumentBounds
            try need(clamp.minY - geometry.minY > 1 && clamp.size == geometry.size
                && document.bounds == geometryDocumentBounds && reachedBottom
                && notices.value > noticesAfterGeometry && matchingB && !notices.overflow,
                "event B reaches measured document bottom under stable clip/document dimensions with an exact native notice")
            f.facts["resize_phase"] = "actual_geometry_b_delivered"
            RunLoop.main.run(until: Date().addingTimeInterval(0.04))
            f.facts["resize_phase"] = "post_async_semantic_check"
            f.facts["resize_bounds_receipts"] = notices.receipts
            f.facts["resize_bounds_overflow"] = notices.overflow
            f.facts["resize_retained_reading"] = f.history.isBrowsing
            f.facts["resize_retained_reserve"] = f.history.readingReserve === originalReserve
            f.facts["resize_frame_receipts"] = frameNotices.receipts
            f.facts["resize_frame_overflow"] = frameNotices.overflow
            let stableGeometry = clip.bounds == clamp && clip.frame == geometryFrame
                && document.bounds == originalDocumentBounds
            f.facts["resize_geometry_still_stable"] = stableGeometry
            try need(!f.history.isBrowsing || stableGeometry,
                "a passing resize negative must still present the delivered stable geometry, not an intervening automatic reset")
            let retainedReading = !notices.overflow && !frameNotices.overflow && f.history.isBrowsing && f.history.readingReserve === originalReserve
                && f.history.bindingID == binding && f.history.publication == publication
                && f.history.displayedMessages == messages && matchesInitialNativeReceipt(f, native: n)
                && n.text.window === f.window && n.owner.historyViewport === f.history.viewport
            f.facts["resize_semantic_criterion"] = retainedReading
            XCTAssertTrue(retainedReading,
                "actual clip frame resize followed by a layout-style bottom clamp must retain reading")
            guard retainedReading else { return } // preserve the semantic RED; never unwrap a cleared reserve afterward
            try checkReserve(f, native: n, expected: before.admittedViewportHeight, phase: "resized_reading")
            try checkCaps(f)
            try assertWitness(f)
            f.facts["explicit_latest_after_resize_control"] = true
            f.history.jumpLatest() // only after the negative proves retained reading
            _ = try latestNative(f)
        }
    }

    /// Opposed receiving control: invoke the exact shipped proxy-owned Latest
    /// route retained by the actual reading native view. No scroll setup, menu
    /// replica, owner input, activation or direct history.jumpLatest call.
    func testActualNativeContextMenuLatestRouteRestoresMountedLatestAfterReadingShrink() throws {
        try withFixture(scopedContextMenu: true) { f in
            let (reading, _, _) = try loadedOlderForReserve(f)
            let routes = try XCTUnwrap(reading.text.chatHistoryContextMenuRoutes,
                "INSTRUMENT_INVALID: actual native view must retain the shipped menu route")
            let state = routes.snapshot()
            try need(state.isCurrent && state.canGoToLatest && routes.scope.chat == ObjectIdentifier(f.chat)
                && routes.scope.project == f.project && routes.scope.generation == f.chat.generation,
                "actual proxy-owned Latest route belongs to this exact fixture")
            try need(!f.window.isKeyWindow && !f.window.isMainWindow, "owned source action never activates a window")
            let finishFollowTrace = observeLatestFollow(f, path: "actual_context_menu")
            defer { finishFollowTrace() }
            f.facts["latest_source_action_route"] = "actualNative.chatHistoryContextMenuRoutes.goToLatest"
            routes.perform(.goToLatest)
            _ = try latestNative(f) // unchanged exact native prefix/source/zero-reserve acceptance
            try assertWitness(f) // still exactly the original one bounded source page
            try need(!f.window.isKeyWindow && !f.window.isMainWindow, "source action preserves nonkey/nonmain posture")
            f.facts["actual_proxy_latest_route_received"] = true
        }
    }

    /// These receiving controls prove the native convergence port independently
    /// of whether SwiftUI's proxy happens to realize the latest document.
    func testDirectReadingExitFollowRetainsTheActualOwnedScrollHandle() throws {
        try assertReadingExitNativeHandle(contextMenu: false)
    }

    func testContextMenuReadingExitFollowRetainsTheActualOwnedScrollHandle() throws {
        try assertReadingExitNativeHandle(contextMenu: true)
    }

    private func assertReadingExitNativeHandle(contextMenu: Bool) throws {
        try withFixture(scopedContextMenu: contextMenu) { f in
            let (reading, _, _) = try loadedOlderForReserve(f)
            let expectedScroll = String(describing: ObjectIdentifier(reading.scroll))
            let finishFollowTrace = observeLatestFollow(f,
                path: contextMenu ? "context_menu_exit_native_handle" : "direct_exit_native_handle")
            defer { finishFollowTrace() }
            if contextMenu {
                let routes = try XCTUnwrap(reading.text.chatHistoryContextMenuRoutes,
                    "INSTRUMENT_INVALID: actual native view must retain shipped route")
                let state = routes.snapshot()
                try need(state.isCurrent && state.canGoToLatest
                    && routes.scope.chat == ObjectIdentifier(f.chat)
                    && routes.scope.project == f.project && routes.scope.generation == f.chat.generation,
                    "actual proxy-owned Latest route belongs to this exact fixture")
                routes.perform(.goToLatest)
            } else {
                f.history.jumpLatest() // same shipped direct controller route
            }
            try wait("actual reading-exit reassert request") {
                f.latestFollowEvents.contains { ($0["phase"] as? String) == "reassert_requested" }
            }
            let requested = try XCTUnwrap(f.latestFollowEvents.first {
                ($0["phase"] as? String) == "reassert_requested"
            })
            XCTAssertFalse(f.latestFollowOverflow, "INSTRUMENT_INVALID: bounded follow observation overflow")
            XCTAssertEqual(requested["scroll_resolved"] as? Bool, true,
                "reading exit must retain its real native convergence port before the lazy bottom realizes")
            XCTAssertEqual(requested["scroll_identity"] as? String, expectedScroll,
                "the retained port belongs to this exact owned scroll, not another pane")
            XCTAssertEqual(requested["scroll_attached"] as? Bool, true,
                "the native port is still attached to the owned window")
        }
    }

    func testExplicitLatestClearsReadingReserveAndNativeBlankTail() throws {
        try withFixture { f in
            _ = try loadedOlderForReserve(f)
            let finishFollowTrace = observeLatestFollow(f, path: "direct_explicit_latest")
            defer { finishFollowTrace() }
            f.facts["explicit_latest_source_action"] = true
            f.history.jumpLatest() // actual existing explicit action; no click/HID claim
            _ = try latestNative(f)
            try assertWitness(f)
            f.facts["explicit_latest_cleared_reserve"] = true
            try captureOwned(f, phase: "latest-after-explicit-action")
        }
    }

    func testLatestAndIncomingLiveHaveNoReserveOrNativeBlankTail() throws {
        try withFixture { f in
            let (initial, _, _, _) = try prepare(f)
            try need(!f.history.isBrowsing, "opposed initial latest state")
            try checkReserve(f, native: initial, expected: 0, phase: "initial_latest")
            let count = f.chat.messages.count
            let originalChat = f.chat.messages
            let live = "Synthetic incoming live row in ordinary latest mode."
            try f.send(["event": "message", "role": "assistant", "text": live, "historical": false])
            try wait("real latest incoming output delivered") {
                f.chat.messages.count == count + 1 && f.chat.messages.last?.text == live
                    && f.chat.messages.last?.historical == false
            }
            _ = try latestNative(f)
            try need(Array(f.chat.messages.prefix(count)) == originalChat,
                "ordinary incoming append preserves the existing chat prefix")
            try need((try f.arguments()).isEmpty, "ordinary live/latest never launches an older read")
            f.facts["ordinary_live_latest_zero_reserve"] = true
            try captureOwned(f, phase: "ordinary-live-latest-no-reserve")
        }
    }

    func testWrongSessionPageIsActuallyDeliveredThenRejectedWithoutNativePublication() throws {
        try withFixture(wrongSession: true) { f in
            let (initialNative, before, anchor, originalText) = try prepare(f)
            f.facts["source_action_invoked"] = true
            f.history.requestOlder()
            f.facts["presentation_failure_after_action"] = f.history.failure ?? "none"
            try wait("wrong-session process captured and rejected", seconds: 15) {
                f.history.batch?.loading == false && f.history.batch?.failure != nil
                    && FileManager.default.fileExists(atPath: f.completedResponse.path)
                    && HistoryPageCapture.Admission.shared.activeCount == 0
            }
            try assertWitness(f)
            let rejection = "The local CLI did not return a supported history page."
            let failed = try XCTUnwrap(f.history.batch)
            try need(failed.status == .readerFailed && failed.availability == .limited(rejection)
                && failed.failure == rejection,
                "wrong-session must reach exact decoder invalidResponse readerFailed/limited outcome; viewport/cancellation/order/publication refusal cannot pass")
            let after = try native(f, ids: before.evidence.currentIDs), rect = try rect(anchor.id, in: after)
            f.facts["wrong_session_decoder_invalid_response"] = true
            XCTAssertTrue(after.text === initialNative.text && after.owner === initialNative.owner
                && after.scroll === initialNative.scroll && after.document === initialNative.document,
                "Exact initial native owner survives rejected page")
            XCTAssertEqual(f.history.publication, before.evidence.token.publication)
            XCTAssertEqual(after.text.textStorage?.string, originalText)
            XCTAssertTrue(f.olderSources.isDisjoint(with: Set(f.history.displayedMessages.map(\.sourceID))))
            XCTAssertEqual(rect.minY - after.scroll.contentView.bounds.minY, anchor.offset, accuracy: 2)
            XCTAssertEqual(f.history.batch?.restorePending, false); XCTAssertEqual(f.history.batch?.restoreFailed, false)
            XCTAssertNil(f.chat.processIdentifierForTesting)
        }
    }

    func testScrollingAtTranscriptTopPrependsWithoutOpeningSavedMessages() throws {
        for width in [CGFloat(480), CGFloat(900)] {
            try withFixture(width: width) { f in
                let (initial, before, anchor, _) = try prepare(f)
                let binding = f.history.bindingID
                // Exercise the production notification route with an owned AppKit
                // scroll view. This synthesizes the notification, not a wheel event.
                NotificationCenter.default.post(name: NSScrollView.didLiveScrollNotification, object: initial.scroll)
                try wait("scroll prepended older source rows and restored the native anchor", seconds: 15) {
                    guard let batch = f.history.batch else { return false }
                    return !batch.loading && !batch.restorePending && !batch.restoreFailed
                        && f.history.publication > before.evidence.token.publication
                        && f.olderSources.isSubset(of: Set(f.history.displayedMessages.map(\.sourceID)))
                }
                try assertWitness(f)
                XCTAssertFalse(f.history.isBrowsing, "Scrolling up must keep the live transcript at width \(width)")
                XCTAssertEqual(f.history.bindingID, binding)
                let batch = try XCTUnwrap(f.history.batch)
                let after = try native(f, ids: batch.windowIDs)
                XCTAssertTrue(after.text === initial.text)
                XCTAssertTrue(after.scroll === initial.scroll)
                XCTAssertEqual(try rect(anchor.id, in: after).minY - after.scroll.contentView.bounds.minY,
                               anchor.offset, accuracy: 2)
                let firstCurrent = try XCTUnwrap(f.history.displayedMessages.firstIndex(where: { $0.id == anchor.id }))
                let beforeAnchor = f.history.displayedMessages.prefix(firstCurrent)
                XCTAssertTrue(f.olderSources.isSubset(of: Set(beforeAnchor.map(\.sourceID))))
                try checkCaps(f)
            }
        }
    }

    func testMountedScrollingBackDownRestoresEvictedHistoryInOrder() throws {
        try withFixture(historyPages: 7) { f in
            let (initial, _, _, _) = try prepare(f)
            let binding = f.history.bindingID

            // Move the owning clip, then use the AppKit notification that
            // delivers live scroll to the same production admission path.
            @MainActor func scroll(_ n: Native, toBottom: Bool, throughReserve: Bool = false) {
                let clip = n.scroll.contentView
                let bottom = max(0, n.document.bounds.maxY - clip.bounds.height)
                let logicalBottom = max(0, bottom - (f.history.readingReserve?.height ?? 0) - 24)
                let end = throughReserve ? bottom : logicalBottom
                clip.scroll(to: NSPoint(x: clip.bounds.minX, y: toBottom ? end : 0))
                n.scroll.reflectScrolledClipView(clip)
                NotificationCenter.default.post(name: NSScrollView.didLiveScrollNotification, object: n.scroll)
                NotificationCenter.default.post(name: NSScrollView.didEndLiveScrollNotification, object: n.scroll)
            }

            for _ in 0..<24 {
                if f.history.batch?.availability == .end { break }
                let n = try native(f, ids: f.history.batch?.windowIDs)
                let before = f.history.publication
                let leadingSource = f.history.displayedMessages.first?.sourceID
                scroll(n, toBottom: false)
                try wait("mounted history loaded at its older edge", seconds: 8) {
                    f.history.publication > before && f.history.batch?.restorePending == false
                        && f.history.batch?.loading == false && f.history.batch?.restoreFailed == false
                        && f.history.displayedMessages.first?.sourceID != leadingSource
                }
            }
            XCTAssertEqual(f.history.batch?.availability, .end)
            XCTAssertEqual(f.history.batch?.hasUnloadedAfter, true, "The mounted window must evict a newer page")
            let expected = f.olderSourcesInOrder
            var greatestSeen = -1
            for _ in 0..<24 {
                let messages = f.history.displayedMessages
                let ranks = messages.compactMap { expected.firstIndex(of: $0.sourceID) }
                XCTAssertEqual(ranks.count, Set(ranks).count)
                if let first = ranks.first, let last = ranks.last, first <= last {
                    XCTAssertEqual(ranks, Array(first...last))
                    XCTAssertLessThanOrEqual(first, greatestSeen + 1, "Returning to latest must not skip a saved message")
                    greatestSeen = max(greatestSeen, last)
                }
                guard let current = f.history.batch, current.hasCachedAfter || current.hasUnloadedAfter else { break }
                let n = try native(f, ids: current.windowIDs)
                let token = f.history.publication
                let trailingSource = messages.last?.sourceID
                let geometry = try XCTUnwrap(n.owner.sourceProjectionInstallation?.readingGeometry(view: n.text, document: n.document))
                let origin = max(n.document.bounds.minY, geometry.body.maxY - n.scroll.contentView.bounds.height)
                let offsets = Dictionary(uniqueKeysWithValues: current.windowIDs.compactMap { id in
                    (try? rect(id, in: n)).map { (id, $0.minY - origin) }
                })
                scroll(n, toBottom: true, throughReserve: true)
                try wait("mounted history advanced to a newer window without jumping to latest", seconds: 8) {
                    f.history.publication > token && f.history.batch?.restorePending == false
                        && f.history.batch?.loading == false && f.history.batch?.restoreFailed == false
                        && f.history.displayedMessages.last?.sourceID != trailingSource
                }
                let updated = try XCTUnwrap(f.history.batch)
                let anchor = try XCTUnwrap(updated.anchorID)
                let previousOffset = try XCTUnwrap(offsets[anchor])
                let after = try native(f, ids: updated.windowIDs)
                XCTAssertEqual(try rect(anchor, in: after).minY - after.scroll.contentView.bounds.minY,
                               previousOffset, accuracy: 2)
                XCTAssertTrue(after.text === initial.text && after.scroll === initial.scroll)
                XCTAssertEqual(f.history.bindingID, binding)
                XCTAssertFalse(f.history.isBrowsing)
                try checkCaps(f)
            }
            XCTAssertEqual(greatestSeen, expected.count - 1)
            XCTAssertEqual(f.history.batch?.hasUnloadedAfter, false)
            let n = try native(f, ids: f.history.batch?.windowIDs)
            let finishFollowTrace = observeLatestFollow(f, path: "inline_roundtrip_bottom")
            defer { finishFollowTrace() }
            scroll(n, toBottom: true, throughReserve: true)
            _ = try latestNative(f)
        }
    }

    func testOwnedTopSetupAndForeignProgrammaticMotionDoNotLaunchRead() throws {
        try withFixture { f in
            let (own, before, _, _) = try prepare(f)
            // This underfilled own fixture proves top setup only. It does
            // not claim an actual owned programmatic-motion negative.
            f.facts["owned_top_setup_origin"] = own.scroll.contentView.bounds.minY
            f.facts["owned_programmatic_motion"] = "UNQUALIFIED"
            let foreign = NSScrollView(frame: NSRect(x: 0, y: 0, width: 640, height: 360))
            let foreignText = NSTextView(frame: NSRect(x: 0, y: 0, width: 640, height: 3000))
            foreign.documentView = foreignText
            foreignText.setFrameSize(NSSize(width: 640, height: 3000))
            let window = OwnedWindow(contentRect: NSRect(x: -12000, y: -10000, width: 640, height: 360),
                styleMask: [.borderless], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false; window.contentView = foreign; window.setIsVisible(true)
            defer { window.contentView = nil; window.orderOut(nil); window.close() }
            let foreignBefore = foreign.contentView.bounds.minY
            foreign.contentView.scroll(to: NSPoint(x: 0, y: 500))
            foreign.reflectScrolledClipView(foreign.contentView)
            RunLoop.main.run(until: Date().addingTimeInterval(0.04))
            let foreignAfter = foreign.contentView.bounds.minY
            f.facts["foreign_programmatic_before"] = foreignBefore
            f.facts["foreign_programmatic_after"] = foreignAfter
            try need(abs(foreignAfter - foreignBefore) > 1, "foreign programmatic movement actually delivered")
            f.facts["programmatic_negative_no_requests"] = (try f.arguments()).isEmpty
            XCTAssertTrue(try f.arguments().isEmpty); XCTAssertEqual(f.live, 0)
            XCTAssertFalse(f.history.isBrowsing); XCTAssertEqual(f.history.publication, before.evidence.token.publication)
            XCTAssertNotNil(own.owner.nativeInstallation)
            XCTAssertNoThrow(try f.history.viewport.snapshotForAdoption())
            XCTAssertNil(f.chat.processIdentifierForTesting)
        }
    }
}
