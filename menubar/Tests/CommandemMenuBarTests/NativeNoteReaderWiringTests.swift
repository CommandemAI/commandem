import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// These fixtures mount the production NotesPaneContent and use only owned
/// view/attached-sheet descendants. Inspector and scratchpad calls stay separate.
@MainActor
final class NativeNoteReaderWiringTests: XCTestCase {
    func testPublicHostControlCalibrationHasEnabledAndDisabledOpposites() async throws {
        let state = ReaderCalibrationState()
        let host = ReaderHost(ReaderCalibrationView(state: state), accessibilityEnabled: false)
        defer { host.close() }
        let deliveredOff = await eventually { state.observedEnvironment == false }
        XCTAssertTrue(deliveredOff, "The host-local false environment must reach the actual fixture root.")
        XCTAssertNil(host.button(identifier: "native-note-reader.calibration"))
        host.host.rootView = AnyView(ReaderCalibrationView(state: state).environment(\.accessibilityEnabled, true))
        let mounted = await eventually { host.button(identifier: "native-note-reader.calibration") != nil }
        XCTAssertTrue(mounted)
        XCTAssertEqual(state.observedEnvironment, true)
        let enabled = try XCTUnwrap(host.button(identifier: "native-note-reader.calibration"))
        XCTAssertTrue(enabled.enabled)
        enabled.press()
        let delivered = await eventually { state.count == 1 }
        XCTAssertTrue(delivered, "A public accessibility press must reach the real SwiftUI action.")
        state.enabled = false
        let disabled = await eventually { host.button(identifier: "native-note-reader.calibration")?.enabled == false }
        XCTAssertTrue(disabled)
        // Bypass our convenience enabled guard for this negative control: the
        // actual public AX action itself must respect the disabled SwiftUI view.
        try XCTUnwrap(host.button(identifier: "native-note-reader.calibration")).invoke()
        XCTAssertEqual(state.count, 1)
    }

    func testActualNotesEntrySelectionRefreshClosePagingAndScratchpadStayIndependent() async throws {
        let probe = ReaderWiringProbe(body: ReaderWiringFixture.longBody)
        let privacy = ReaderPrivacyFixture()
        let host = ReaderHost(notes(probe, privacy: privacy))
        defer { host.close() }
        let mounted = await eventually { host.button(identifier: "native-note-reader.open") != nil }
        XCTAssertTrue(mounted)
        let legacyLoaded = await waitFor { await probe.scratchpadCalls.count == 1 }
        XCTAssertTrue(legacyLoaded)
        let beforeEntry = await probe.readerCalls
        XCTAssertTrue(beforeEntry.isEmpty, "Mounting the real scratchpad is not native inventory inspection.")
        try host.enterDraft("Unsubmitted scratchpad fixture")
        let draftDelivered = await eventually { host.button(label: "Add")?.enabled == true }
        XCTAssertTrue(draftDelivered)

        try XCTUnwrap(host.button(identifier: "native-note-reader.open")).press()
        let inventoryShown = await eventually { host.selectionLink() != nil }
        XCTAssertTrue(inventoryShown)
        XCTAssertNotNil(host.window.attachedSheet)
        let initialCalls = await probe.readerCalls
        XCTAssertEqual(initialCalls.map(\.arguments), [ReaderWiringFixture.inventoryArguments])
        XCTAssertFalse(host.readerDocument.contains("FIRST_BODY_SENTINEL"))

        let link = try XCTUnwrap(host.selectionLink())
        let consumed = link.textView.delegate?.textView?(
            link.textView, clickedOnLink: link.url, at: link.range.location)
        XCTAssertEqual(consumed, true, "Use the actual inventory document delegate route.")
        let captured = await eventually { host.readerDocument.contains("FIRST_BODY_SENTINEL") }
        XCTAssertTrue(captured)
        let captureCalls = await probe.readerCalls
        XCTAssertEqual(captureCalls.map(\.arguments), [ReaderWiringFixture.inventoryArguments, ReaderWiringFixture.captureArguments])
        let captureCall = try XCTUnwrap(captureCalls.dropFirst().first)
        let request = try XCTUnwrap(try JSONSerialization.jsonObject(with:
            Data(try XCTUnwrap(captureCall.input).utf8)) as? [String: Any])
        XCTAssertEqual(request["artifact_kind"] as? String, "note")
        XCTAssertEqual(request["artifact_id"] as? String, "note-fixture")
        XCTAssertEqual(request["expected_revision"] as? String, "revision-fixture")
        XCTAssertNil(request["body"])

        let textView = try XCTUnwrap(host.readerTextView)
        XCTAssertFalse(textView.isEditable)
        XCTAssertTrue(textView.isSelectable)
        let expected = try ReaderWiringFixture.capture(body: ReaderWiringFixture.longBody)
        XCTAssertGreaterThan(expected.pages.count, 1)
        var actualPages = [host.readerDocument]
        for page in 1..<expected.pages.count {
            let next = try XCTUnwrap(host.button(identifier: "native-note-reader.next"))
            XCTAssertTrue(next.enabled)
            next.press()
            let changed = await eventually { host.readerDocument == expected.pages[page] }
            XCTAssertTrue(changed)
            actualPages.append(host.readerDocument)
        }
        XCTAssertEqual(actualPages, expected.pages)
        XCTAssertTrue(actualPages.last?.contains("FINAL_BODY_SENTINEL") == true)
        XCTAssertTrue(actualPages.allSatisfy { $0.utf8.count <= 32768 })
        XCTAssertTrue(actualPages.joined().contains("\\u{202e}"))
        XCTAssertFalse(actualPages.joined().unicodeScalars.contains { $0.value == 0x202e })
        XCTAssertFalse(try XCTUnwrap(host.button(identifier: "native-note-reader.next")).enabled)
        let previous = try XCTUnwrap(host.button(identifier: "native-note-reader.previous"))
        XCTAssertTrue(previous.enabled)
        previous.press()
        let previousShown = await eventually { host.readerDocument == expected.pages[expected.pages.count - 2] }
        XCTAssertTrue(previousShown)
        try XCTUnwrap(host.button(identifier: "native-note-reader.next")).press()
        let finalShownAgain = await eventually { host.readerDocument == expected.pages.last }
        XCTAssertTrue(finalShownAgain)
        let callsAfterPaging = await probe.readerCalls
        XCTAssertEqual(callsAfterPaging.count, 2, "Page actions must not execute commands.")

        try XCTUnwrap(host.button(identifier: "native-note-reader.refresh")).press()
        let refreshed = await eventually { host.selectionLink() != nil && !host.readerDocument.contains("FIRST_BODY_SENTINEL") }
        XCTAssertTrue(refreshed)
        let refreshedCalls = await probe.readerCalls
        XCTAssertEqual(refreshedCalls.map(\.arguments), [ReaderWiringFixture.inventoryArguments,
            ReaderWiringFixture.captureArguments, ReaderWiringFixture.inventoryArguments])
        try XCTUnwrap(host.button(identifier: "native-note-reader.close")).press()
        let dismissed = await eventually { host.window.attachedSheet == nil }
        XCTAssertTrue(dismissed)
        XCTAssertEqual(host.draft, "Unsubmitted scratchpad fixture")
        let callsAfterClose = await probe.readerCalls
        XCTAssertEqual(callsAfterClose.count, 3)

        // Press the existing Add/Clear controls after the reader is gone. These
        // commands and draft consumption are still owned by CommandemNotes.
        try XCTUnwrap(host.button(label: "Add")).press()
        let appended = await waitFor { await probe.scratchpadCalls.count == 3 }
        XCTAssertTrue(appended)
        let consumedDraft = await eventually { host.draft == "" }
        XCTAssertTrue(consumedDraft)
        try host.enterDraft("Draft kept across clear")
        try XCTUnwrap(host.button(label: "Clear private notes for fixture-project")).press()
        let cleared = await waitFor { await probe.scratchpadCalls.count == 5 }
        XCTAssertTrue(cleared)
        XCTAssertEqual(host.draft, "Draft kept across clear")
        let legacyCalls = await probe.scratchpadCalls
        XCTAssertEqual(legacyCalls, [["notes", "fixture-project", "--json"],
            ["notes", "fixture-project", "--", "Unsubmitted scratchpad fixture"],
            ["notes", "fixture-project", "--json"], ["notes", "fixture-project", "--clear"],
            ["notes", "fixture-project", "--json"]])
        let finalReaderCalls = await probe.readerCalls
        XCTAssertEqual(finalReaderCalls.count, 3)
        XCTAssertTrue(finalReaderCalls.allSatisfy { [ReaderWiringFixture.inventoryArguments,
            ReaderWiringFixture.captureArguments].contains($0.arguments) })
    }

    func testActualCloseRetiresHeldInventoryAndBusyControlsCannotDuplicateRead() async throws {
        let probe = ReaderWiringProbe(holdFirstInventory: true)
        let host = ReaderHost(notes(probe, privacy: ReaderPrivacyFixture()))
        defer { host.close() }
        let mounted = await eventually { host.button(identifier: "native-note-reader.open") != nil }
        XCTAssertTrue(mounted)
        try XCTUnwrap(host.button(identifier: "native-note-reader.open")).press()
        let started = await waitFor { await probe.readerCalls.count == 1 }
        XCTAssertTrue(started)
        guard started else { return }
        await probe.waitForHeldInventory()
        let busyControls = await eventually { host.button(identifier: "native-note-reader.refresh")?.enabled == false }
        XCTAssertTrue(busyControls)
        try XCTUnwrap(host.button(identifier: "native-note-reader.refresh")).press()
        XCTAssertNil(host.selectionLink())
        let callsWhileHeld = await probe.readerCalls
        XCTAssertEqual(callsWhileHeld.count, 1)
        let close = try XCTUnwrap(host.button(identifier: "native-note-reader.close"))
        XCTAssertTrue(close.enabled)
        close.press()
        let dismissed = await eventually { host.window.attachedSheet == nil }
        XCTAssertTrue(dismissed)
        await probe.releaseInventory()
        let returned = await waitFor { await probe.returnedReaderCalls == 1 }
        XCTAssertTrue(returned)
        XCTAssertNil(host.window.attachedSheet)
        XCTAssertNil(host.selectionLink())
        try XCTUnwrap(host.button(identifier: "native-note-reader.open")).press()
        let healthyOpposite = await eventually { host.selectionLink() != nil }
        XCTAssertTrue(healthyOpposite, "A fresh reader can publish its own current inventory after the old reply returns.")
        let callsAfterReopen = await probe.readerCalls
        XCTAssertEqual(callsAfterReopen.count, 2)
    }

    func testLoadedReaderIncognitoClearsDocumentAndStrictNeedsExplicitRefresh() async throws {
        let probe = ReaderWiringProbe()
        let privacy = ReaderPrivacyFixture()
        let host = ReaderHost(notes(probe, privacy: privacy))
        defer { host.close() }
        let mounted = await eventually { host.button(identifier: "native-note-reader.open") != nil }
        XCTAssertTrue(mounted)
        try XCTUnwrap(host.button(identifier: "native-note-reader.open")).press()
        let inventory = await eventually { host.selectionLink() != nil }
        XCTAssertTrue(inventory)
        let link = try XCTUnwrap(host.selectionLink())
        XCTAssertEqual(link.textView.delegate?.textView?(link.textView, clickedOnLink: link.url,
            at: link.range.location), true)
        let captured = await eventually { host.readerDocument.contains("Fixture captured body") }
        XCTAssertTrue(captured)
        privacy.mode = .incognito
        NotificationCenter.default.post(name: .commandemPrivacyModeChanged, object: nil)
        let cleared = await eventually { host.readerTextView == nil && host.button(identifier: "native-note-reader.refresh")?.enabled == false }
        XCTAssertTrue(cleared)
        try XCTUnwrap(host.button(identifier: "native-note-reader.refresh")).press()
        let incognitoCalls = await probe.readerCalls
        XCTAssertEqual(incognitoCalls.count, 2)
        privacy.mode = .strict
        NotificationCenter.default.post(name: .commandemPrivacyModeChanged, object: nil)
        let enabled = await eventually { host.button(identifier: "native-note-reader.refresh")?.enabled == true }
        XCTAssertTrue(enabled)
        XCTAssertNil(host.selectionLink())
        let beforeRefresh = await probe.readerCalls
        XCTAssertEqual(beforeRefresh.count, 2)
        try XCTUnwrap(host.button(identifier: "native-note-reader.refresh")).press()
        let strictInventory = await eventually { host.selectionLink() != nil }
        XCTAssertTrue(strictInventory)
        let strictCalls = await probe.readerCalls
        let request = try XCTUnwrap(try JSONSerialization.jsonObject(with:
            Data(try XCTUnwrap(strictCalls.last?.input).utf8)) as? [String: Any])
        XCTAssertEqual(request["privacy_mode"] as? String, "strict")
    }

    func testActualIncognitoEntryPresentsRefusalWithoutAnyReaderCommand() async throws {
        let probe = ReaderWiringProbe()
        let privacy = ReaderPrivacyFixture()
        privacy.mode = .incognito
        let host = ReaderHost(notes(probe, privacy: privacy))
        defer { host.close() }
        let mounted = await eventually { host.button(identifier: "native-note-reader.open") != nil }
        XCTAssertTrue(mounted)
        try XCTUnwrap(host.button(identifier: "native-note-reader.open")).press()
        let refused = await eventually { host.window.attachedSheet != nil &&
            host.button(identifier: "native-note-reader.refresh")?.enabled == false }
        XCTAssertTrue(refused)
        XCTAssertNil(host.selectionLink())
        XCTAssertNil(host.readerTextView)
        let calls = await probe.readerCalls
        XCTAssertTrue(calls.isEmpty)
        try XCTUnwrap(host.button(identifier: "native-note-reader.close")).press()
        let dismissed = await eventually { host.window.attachedSheet == nil }
        XCTAssertTrue(dismissed)
    }

    func testActualCurrentInitializerProjectUsesExactBytesAcrossCanonicalABA() async throws {
        let probe = ReaderWiringProbe()
        let driver = ReaderProjectFixture(project: "caf\u{e9}")
        let host = ReaderHost(ReaderProjectHostContent(driver: driver, probe: probe))
        defer { host.close() }
        for project in ["caf\u{e9}", "cafe\u{301}", "caf\u{e9}"] {
            driver.project = project
            let mounted = await eventually {
                host.button(identifier: "native-note-reader.open")?.displayLabel.map {
                    Data($0.utf8) == Data(("Read stored Notes for " + project).utf8)
                } == true
            }
            XCTAssertTrue(mounted)
            try XCTUnwrap(host.button(identifier: "native-note-reader.open")).press()
            let loaded = await eventually { host.selectionLink() != nil }
            XCTAssertTrue(loaded)
            try XCTUnwrap(host.button(identifier: "native-note-reader.close")).press()
            let dismissed = await eventually { host.window.attachedSheet == nil }
            XCTAssertTrue(dismissed)
        }
        let calls = await probe.readerCalls
        XCTAssertEqual(calls.count, 3)
        let actual = try calls.map { call -> Data in
            let request = try XCTUnwrap(try JSONSerialization.jsonObject(with:
                Data(try XCTUnwrap(call.input).utf8)) as? [String: Any])
            return Data(try XCTUnwrap(request["project_id"] as? String).utf8)
        }
        XCTAssertEqual(actual, [Data("caf\u{e9}".utf8), Data("cafe\u{301}".utf8), Data("caf\u{e9}".utf8)])
        XCTAssertNotEqual(try XCTUnwrap(actual.first), try XCTUnwrap(actual.dropFirst().first))
    }

    func testRetainedOwnedHostPixelsCoverTruthStatesAndLongNarrowPages() throws {
        guard let directory = ProcessInfo.processInfo.environment["COMMANDEM_NATIVE_NOTE_READER_PIXELS"] else {
            throw XCTSkip("Owned-host pixels need an explicit private evidence directory in the coordinated native window.")
        }
        let root = URL(fileURLWithPath: directory).standardizedFileURL
        guard root.path.hasPrefix("/private/tmp/") || root.path.hasPrefix("/tmp/") else {
            return XCTFail("Pixel evidence must use a private temporary directory.")
        }
        let attributes = try FileManager.default.attributesOfItem(atPath: root.path)
        guard attributes[.type] as? FileAttributeType == .typeDirectory else {
            return XCTFail("Pixel evidence destination must be an existing directory.")
        }
        let inventory = try ReaderWiringFixture.inventory()
        let capture = try ReaderWiringFixture.capture()
        let tombstone = try ReaderWiringFixture.capture(tombstone: true)
        let long = try ReaderWiringFixture.capture(body: ReaderWiringFixture.longBody)
        let cases: [(String, NativeNoteInventory?, NativeNoteCapture?, Bool, NativeNoteReaderPhase, PrivacyMode, String?, Int, CGFloat)] = [
            ("loading", nil, nil, true, .inventory, .standard, nil, 0, 700),
            ("empty", try ReaderWiringFixture.inventory(empty: true), nil, false, .idle, .standard, nil, 0, 700),
            ("error", nil, nil, false, .idle, .standard, "Stored Notes could not be read. Refresh to try again.", 0, 700),
            ("incognito", nil, nil, false, .idle, .incognito, nil, 0, 700),
            ("tombstone", inventory, tombstone, false, .idle, .standard, nil, 0, 700),
            ("captured", inventory, capture, false, .idle, .standard, nil, 0, 700),
            ("long-first-narrow", inventory, long, false, .idle, .standard, nil, 0, 400),
            ("long-final-narrow", inventory, long, false, .idle, .standard, nil, long.pages.count - 1, 400),
        ]
        for (name, rows, source, busy, phase, privacy, error, page, width) in cases {
            let content = NativeNoteReaderContent(inventory: rows, selectedRowID: source == nil ? nil : Data("note-fixture".utf8),
                capture: source, busy: busy, phase: phase, privacyMode: privacy, error: error,
                pageIndex: .constant(page), select: { _ in }, refresh: {}, close: {})
            let host = ReaderHost(content, width: width)
            defer { host.close() }
            host.host.layoutSubtreeIfNeeded()
            if source != nil {
                let document = try XCTUnwrap(host.ownedViews.compactMap { $0 as? NSTextView }.first)
                XCTAssertFalse(document.isEditable)
                XCTAssertTrue(document.isSelectable)
                XCTAssertLessThanOrEqual(document.string.utf8.count, 32768)
            }
            let bitmap = try XCTUnwrap(host.host.bitmapImageRepForCachingDisplay(in: host.host.bounds))
            host.host.cacheDisplay(in: host.host.bounds, to: bitmap)
            XCTAssertGreaterThan(bitmap.pixelsWide, 300)
            XCTAssertGreaterThan(bitmap.pixelsHigh, 400)
            let png = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
            let destination = root.appendingPathComponent("native-note-reader-" + name + ".png")
            guard !FileManager.default.fileExists(atPath: destination.path) else {
                return XCTFail("Never overwrite retained evidence.")
            }
            XCTAssertTrue(FileManager.default.createFile(atPath: destination.path, contents: png,
                attributes: [.posixPermissions: 0o600]))
        }
    }

    private func notes(_ probe: ReaderWiringProbe, privacy: ReaderPrivacyFixture) -> NotesPaneContent {
        NotesPaneContent(project: "fixture-project", commandemPath: "/fixture/commandem",
            scratchpadRunner: { await probe.scratchpad($0) },
            readerRunner: { await probe.read($0, input: $1) }, readerPrivacy: { privacy.mode })
    }

    private func eventually(_ predicate: () -> Bool) async -> Bool {
        for _ in 0..<100 {
            if predicate() { return true }
            try? await Task.sleep(nanoseconds: 10_000_000)
        }
        return predicate()
    }

    private func waitFor(_ predicate: () async -> Bool) async -> Bool {
        for _ in 0..<100 {
            if await predicate() { return true }
            try? await Task.sleep(nanoseconds: 10_000_000)
        }
        return await predicate()
    }
}

@MainActor
private final class ReaderPrivacyFixture { var mode = PrivacyMode.standard }

@MainActor
private final class ReaderProjectFixture: ObservableObject {
    @Published var project: String
    init(project: String) { self.project = project }
}

@MainActor
private struct ReaderProjectHostContent: View {
    @ObservedObject var driver: ReaderProjectFixture
    let probe: ReaderWiringProbe
    var body: some View {
        NotesPaneContent(project: driver.project, commandemPath: "/fixture/commandem",
            scratchpadRunner: { await probe.scratchpad($0) },
            readerRunner: { await probe.read($0, input: $1) }, readerPrivacy: { .standard })
    }
}

@MainActor
private final class ReaderCalibrationState: ObservableObject {
    @Published var enabled = true
    var count = 0
    var observedEnvironment: Bool?
}

@MainActor
private struct ReaderCalibrationView: View {
    @ObservedObject var state: ReaderCalibrationState
    @Environment(\.accessibilityEnabled) private var accessibilityEnabled
    var body: some View {
        Button("Fixture action") { state.count += 1 }
            .disabled(!state.enabled).accessibilityIdentifier("native-note-reader.calibration")
            .onAppear { state.observedEnvironment = accessibilityEnabled }
            .onChange(of: accessibilityEnabled) { _, value in state.observedEnvironment = value }
    }
}

private enum ReaderWiringFixture {
    static let inventoryArguments = ["sync", "collaboration", "--inspect-native-note-inventory", "-", "--json"]
    static let captureArguments = ["sync", "collaboration", "--inspect-native-source", "-", "--json"]
    static let longBody = "FIRST_BODY_SENTINEL\n" + String(repeating: "Readable Unicode é with literal controls \u{202e}.\n", count: 1600) + "FINAL_BODY_SENTINEL"
    static let proof = "sha256:" + String(repeating: "a", count: 64)

    static func inventoryJSON(project: String = "fixture-project", empty: Bool = false) throws -> String {
        let row: [String: Any] = ["id": "note-fixture", "target": ["kind": "project", "project_id": project,
            "object_id": project], "current_revision": "revision-fixture", "title": "Fixture stored Note",
            "visibility": "private", "tombstone": false]
        return try json(["schema_version": 1, "action": "preview", "collaboration_sync": NSNull(),
            "native_note_inventory": ["schema_version": 1, "native_schema_version": 2, "project_id": project,
                "state_digest": proof, "notes": empty ? [] : [row]]])
    }

    static func captureJSON(project: String = "fixture-project", body: String = "Fixture captured body",
                            tombstone: Bool = false) throws -> String {
        return try json(["schema_version": 1, "action": "preview", "collaboration_sync": NSNull(),
            "native_source_capture": ["schema_version": 1, "native_schema_version": 2, "source_digest": proof,
                "state_digest": proof, "source": ["kind": "note", "id": "note-fixture", "target": ["kind": "project",
                    "project_id": project, "object_id": project], "revision": "revision-fixture", "title": "Fixture stored Note",
                    "body": body, "visibility": "private", "provenance": ["origin": "local"], "tombstone": tombstone]]])
    }

    static func inventory(empty: Bool = false) throws -> NativeNoteInventory {
        try NativeNoteInventory(response: inventoryJSON(empty: empty), project: "fixture-project")
    }

    static func capture(body: String = "Fixture captured body", tombstone: Bool = false) throws -> NativeNoteCapture {
        let row = try XCTUnwrap(inventory().rows.first)
        return try NativeNoteCapture(response: captureJSON(body: body, tombstone: tombstone), expected: row)
    }

    static func json(_ object: [String: Any]) throws -> String {
        String(decoding: try JSONSerialization.data(withJSONObject: object, options: [.sortedKeys]), as: UTF8.self)
    }
}

private actor ReaderWiringProbe {
    struct Call { let arguments: [String]; let input: String? }
    private(set) var readerCalls: [Call] = []
    private(set) var scratchpadCalls: [[String]] = []
    private(set) var returnedReaderCalls = 0
    private let body: String
    private let holdFirstInventory: Bool
    private var held: CheckedContinuation<Void, Never>?
    private var heldWaiters: [CheckedContinuation<Void, Never>] = []
    private var scratchpadEntries = ["Previously saved scratchpad fixture"]

    init(body: String = "Fixture captured body", holdFirstInventory: Bool = false) {
        self.body = body; self.holdFirstInventory = holdFirstInventory
    }

    func read(_ arguments: [String], input: String?) async -> CommandemExec.Result {
        readerCalls.append(Call(arguments: arguments, input: input))
        if holdFirstInventory, readerCalls.count == 1 {
            await withCheckedContinuation { continuation in
                held = continuation
                heldWaiters.forEach { $0.resume() }; heldWaiters = []
            }
        }
        defer { returnedReaderCalls += 1 }
        do {
            let request = try JSONSerialization.jsonObject(with: Data((input ?? "").utf8)) as? [String: Any]
            let project = request?["project_id"] as? String ??
                (request?["target"] as? [String: Any])?["project_id"] as? String ?? "fixture-project"
            if arguments == ReaderWiringFixture.inventoryArguments {
                return success(try ReaderWiringFixture.inventoryJSON(project: project))
            }
            if arguments == ReaderWiringFixture.captureArguments {
                return success(try ReaderWiringFixture.captureJSON(project: project, body: body))
            }
        } catch { }
        return .init(ok: false, output: "PRIVATE_UNEXPECTED_OUTPUT", stderr: "PRIVATE_UNEXPECTED_DIAGNOSTIC", exitCode: 1)
    }

    func scratchpad(_ arguments: [String]) -> CommandemExec.Result {
        scratchpadCalls.append(arguments)
        guard arguments.count >= 3, arguments.first == "notes" else {
            return .init(ok: false, output: "", stderr: "unexpected scratchpad fixture call", exitCode: 1)
        }
        if arguments[2] == "--" { scratchpadEntries.append(arguments.last ?? "") }
        if arguments[2] == "--clear" { scratchpadEntries = [] }
        if arguments[2] != "--json" { return success("") }
        let notes = scratchpadEntries.map { ["ts": "fixture", "text": $0] }
        let response = try? ReaderWiringFixture.json(["schema_version": 1, "project": arguments[1], "notes": notes])
        return success(response ?? "{}")
    }

    func waitForHeldInventory() async {
        if held != nil { return }
        await withCheckedContinuation { heldWaiters.append($0) }
    }
    func releaseInventory() { held?.resume(); held = nil }
    private func success(_ output: String) -> CommandemExec.Result { .init(ok: true, output: output, stderr: "", exitCode: 0) }
}

/// Small public-API adapter, following the calibrated saved-Comment host. SwiftUI
/// controls may provide dynamic public AX methods without formal full-protocol
/// conformance. No selectors, unsafe casts, application windows or body logs.
@MainActor
private final class ReaderHost {
    struct Link { let textView: NSTextView; let url: URL; let range: NSRange }
    struct ButtonControl {
        let enabled: Bool
        let displayLabel: String?
        let invoke: () -> Void
        func press() { if enabled { invoke() } }
    }
    let host: NSHostingView<AnyView>
    let window: NSWindow

    init<Content: View>(_ content: Content, width: CGFloat = 700, accessibilityEnabled: Bool = true) {
        _ = NSApplication.shared
        host = NSHostingView(rootView: AnyView(content.environment(\.accessibilityEnabled, accessibilityEnabled)))
        host.frame = NSRect(x: 0, y: 0, width: width, height: 620)
        window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: width, height: 620),
            styleMask: [.titled], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        window.initialFirstResponder = nil
        window.setIsVisible(true)
        window.makeFirstResponder(nil)
        host.layoutSubtreeIfNeeded()
    }

    var ownedViews: [NSView] {
        var roots: [NSView] = [host]
        if let sheet = window.attachedSheet?.contentView { roots.append(sheet) }
        return descendants(of: roots)
    }
    private func descendants(of roots: [NSView]) -> [NSView] {
        var result: [NSView] = []
        func visit(_ view: NSView, depth: Int) {
            guard depth <= 24, result.count < 512 else { return }
            result.append(view)
            for child in view.subviews { visit(child, depth: depth + 1) }
        }
        for root in roots { visit(root, depth: 0) }
        return result
    }
    var readerTextView: NSTextView? {
        guard let sheet = window.attachedSheet?.contentView else { return nil }
        // Reader claims may inspect only the owned sheet document, never a
        // noneditable text view contributed by the legacy scratchpad/main host.
        return descendants(of: [sheet]).compactMap { $0 as? NSTextView }.first { !$0.isEditable }
    }
    var readerDocument: String { readerTextView?.string ?? "" }
    var draft: String {
        if let editor = ownedViews.compactMap({ $0 as? NSTextView }).first(where: \.isEditable) { return editor.string }
        return ownedViews.compactMap { $0 as? NSTextField }.first { $0.isEditable }?.stringValue ?? ""
    }
    func enterDraft(_ text: String) throws {
        if let editor = ownedViews.compactMap({ $0 as? NSTextView }).first(where: \.isEditable) {
            editor.string = text
            editor.didChangeText()
            return
        }
        let field = try XCTUnwrap(ownedViews.compactMap { $0 as? NSTextField }.first { $0.isEditable })
        field.stringValue = text
        field.delegate?.controlTextDidChange?(Notification(name: NSControl.textDidChangeNotification, object: field))
    }
    func selectionLink() -> Link? {
        guard let document = readerTextView, let text = document.textStorage else { return nil }
        var result: Link?
        text.enumerateAttribute(.link, in: NSRange(location: 0, length: text.length)) { value, range, _ in
            if result == nil, let url = value as? URL, url.host == "native-note-reader-select" {
                result = Link(textView: document, url: url, range: range)
            }
        }
        return result
    }

    func button(identifier: String? = nil, label: String? = nil) -> ButtonControl? {
        host.layoutSubtreeIfNeeded()
        window.attachedSheet?.contentView?.layoutSubtreeIfNeeded()
        var seen: Set<ObjectIdentifier> = [], matches: [ButtonControl] = []
        var visited = 0, exceeded = false
        func visit(_ value: Any, depth: Int, navigation: Bool) {
            guard depth <= 24, visited < 512 else { exceeded = true; return }
            visited += 1
            guard let object = value as? NSObject else { return }
            guard seen.insert(ObjectIdentifier(object)).inserted else { return }
            var role: NSAccessibility.Role?, id: String?, title: String?, axLabel: String?, enabled: Bool?
            var children: [Any] = [], press: (() -> Void)?
            if let accessible = object as? any NSAccessibilityProtocol {
                role = accessible.accessibilityRole(); id = accessible.accessibilityIdentifier()
                title = accessible.accessibilityTitle(); axLabel = accessible.accessibilityLabel()
                enabled = accessible.isAccessibilityEnabled()
                children = navigation ? accessible.accessibilityChildrenInNavigationOrder()?.map { $0 as Any } ?? [] :
                    accessible.accessibilityChildren() ?? []
                press = { _ = accessible.accessibilityPerformPress() }
            } else if (object as AnyObject).accessibilityRole != nil {
                let dynamic: AnyObject = object
                role = dynamic.accessibilityRole?(); id = dynamic.accessibilityIdentifier?()
                title = dynamic.accessibilityTitle?(); axLabel = dynamic.accessibilityLabel?()
                enabled = dynamic.isAccessibilityEnabled?()
                if navigation, let descendants = dynamic.accessibilityChildrenInNavigationOrder {
                    children = descendants()?.map { $0 as Any } ?? []
                } else if let descendants = dynamic.accessibilityChildren { children = descendants() ?? [] }
                if let action = dynamic.accessibilityPerformPress { press = { _ = action() } }
            }
            let identityMatches = identifier.map { id?.utf8.elementsEqual($0.utf8) == true } ??
                label.map { title == $0 || axLabel == $0 } ?? false
            if identityMatches, role == .button, let enabled, let press {
                matches.append(ButtonControl(enabled: enabled, displayLabel: axLabel ?? title, invoke: press))
            }
            for child in children { visit(child, depth: depth + 1, navigation: navigation) }
        }
        for navigation in [false, true] {
            seen = []
            // Query a single child order per pass; only an exact owned match is
            // returned. The other order is a fallback, not a duplicate match.
            matches = []; visited = 0; exceeded = false
            visit(host, depth: 0, navigation: navigation)
            if let sheet = window.attachedSheet?.contentView { visit(sheet, depth: 0, navigation: navigation) }
            if !exceeded, matches.count == 1 { return matches[0] }
        }
        return nil
    }
    func close() {
        if let sheet = window.attachedSheet { window.endSheet(sheet); sheet.orderOut(nil) }
        window.makeFirstResponder(nil); window.orderOut(nil); window.contentView = nil; window.close()
    }
}
