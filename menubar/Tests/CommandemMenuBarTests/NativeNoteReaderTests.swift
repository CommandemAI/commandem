import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class NativeNoteReaderTests: XCTestCase {
    private typealias Fixture = NativeNoteReaderFixtures

    func testRequestsCarryOnlyExactSelectorsAndStrictPermitsLocalReads() throws {
        let row = Fixture.row(noteID: "  exact-note\u{202e}\t", revision: " exact-revision ")
        let inventory = try object(NativeNoteReaderRequest.inventory(project: row.target.projectID, privacy: .strict))
        XCTAssertEqual(Set(inventory.keys), ["schema_version", "project_id", "privacy_mode"])
        XCTAssertEqual(inventory["privacy_mode"] as? String, "strict")
        let capture = try object(NativeNoteReaderRequest.capture(row: row, privacy: .standard))
        XCTAssertEqual(Set(capture.keys), ["schema_version", "artifact_kind", "artifact_id", "target", "expected_revision", "privacy_mode"])
        XCTAssertEqual(capture["artifact_kind"] as? String, "note")
        XCTAssertEqual(Data(try XCTUnwrap(capture["artifact_id"] as? String).utf8), row.id)
        XCTAssertEqual(Data(try XCTUnwrap(capture["expected_revision"] as? String).utf8), Data(row.currentRevision.utf8))
        let target = try XCTUnwrap(capture["target"] as? [String: Any])
        XCTAssertEqual(Set(target.keys), ["kind", "project_id", "object_id"])
        XCTAssertNil(capture["body"])
        XCTAssertThrowsError(try NativeNoteReaderRequest.inventory(project: Fixture.project, privacy: .incognito))
        XCTAssertThrowsError(try NativeNoteReaderRequest.capture(row: row, privacy: .incognito))
    }

    func testVerifiedEmptyExactUnicodeRowsAllTargetsAndWholeDuplicateRefusal() throws {
        let empty = try NativeNoteInventory(response: Fixture.inventory(rows: []), project: Fixture.project)
        XCTAssertTrue(empty.rows.isEmpty)
        let composed = Fixture.row(noteID: "note-\u{e9}"), decomposed = Fixture.row(noteID: "note-e\u{301}")
        XCTAssertEqual(composed.noteID, decomposed.noteID, "Swift String equality alone cannot key native identities.")
        let targets = ["project", "campaign", "mission"].map { Fixture.row(noteID: "target-\($0)", kind: $0) }
        let read = try NativeNoteInventory(response: Fixture.inventory(rows: [composed, decomposed] + targets), project: Fixture.project)
        XCTAssertEqual(Set(read.rows.map(\.id)).count, 5)
        XCTAssertTrue(read.rows.contains { $0.id == composed.id })
        XCTAssertTrue(read.rows.contains { $0.id == decomposed.id })
        XCTAssertThrowsError(try NativeNoteInventory(response: Fixture.inventory(rows: [composed, composed]), project: Fixture.project))
        XCTAssertThrowsError(try NativeNoteInventory(response: Fixture.inventory(), project: Fixture.project.uppercased()))
        let foreign = Fixture.row(project: "foreign-project")
        XCTAssertThrowsError(try NativeNoteInventory(response: Fixture.inventory(rows: [foreign]), project: Fixture.project))
    }

    func testNativeNonblankSemanticsPreserveLongWhitespaceAndControlIdentities() throws {
        let id = " \t" + String(repeating: "x", count: 5000) + "\u{202e} "
        let row = Fixture.row(noteID: id)
        let inventory = try NativeNoteInventory(response: Fixture.inventory(rows: [row]), project: Fixture.project)
        XCTAssertEqual(inventory.rows.first?.id, Data(id.utf8))
        let wire = try object(NativeNoteReaderRequest.capture(row: inventory.rows[0], privacy: .standard))
        XCTAssertEqual(Data(try XCTUnwrap(wire["artifact_id"] as? String).utf8), Data(id.utf8))
        for blank in ["", " \t\n", "\u{85}\u{a0}\u{3000}"] {
            XCTAssertThrowsError(try NativeNoteReaderRequest.inventory(project: blank, privacy: .standard))
        }
        // U+FEFF is not Go Unicode White_Space and must not be silently trimmed.
        XCTAssertNoThrow(try NativeNoteReaderRequest.inventory(project: "\u{feff}", privacy: .standard))
    }

    func testRichNoteMetadataTombstonesNonlocalOriginsAndFreshPresentation() throws {
        for origin in ["local", "legacy", "provider"] {
            let row = Fixture.row()
            let read = try NativeNoteCapture(response: Fixture.capture(row: row, origin: origin, tombstone: true), expected: row)
            XCTAssertEqual(read.title, "Fresh captured title")
            XCTAssertEqual(read.visibility, "shared")
            XCTAssertTrue(read.tombstone)
            XCTAssertEqual(read.target.displayPath, "Stored/path")
            XCTAssertEqual(try read.source.field("provenance").string("origin"), origin)
            let attachments = try read.source.array("attachments")
            XCTAssertEqual(try attachments.map { try $0.field("size_bytes").int64() }, [9007199254740993, 9007199254740994, Int64.max])
            XCTAssertEqual(try attachments[0].string("digest"), "opaque-attachment-digest")
            XCTAssertEqual(try read.source.array("mentions").first?.field("author").string("kind"), "provider_user")
        }
    }

    func testKindRevisionIDAndEveryForeignTargetComponentRefuse() throws {
        let row = Fixture.row()
        XCTAssertNoThrow(try NativeNoteCapture(response: Fixture.capture(row: row), expected: row))
        for (path, value) in [
            (["kind"], "comment"), (["id"], "another-note"), (["revision"], "older-revision"),
            (["target", "kind"], "campaign"), (["target", "project_id"], "foreign-project"),
            (["target", "object_id"], "foreign-object")
        ] {
            var response = Fixture.captureObject(row: row)
            Fixture.set(&response, path: ["native_source_capture", "source"] + path, value: value)
            XCTAssertThrowsError(try NativeNoteCapture(response: Fixture.json(response), expected: row), path.joined(separator: "."))
        }
        let unicode = Fixture.row(noteID: "note-\u{e9}", revision: "revision-\u{e9}", project: "project-\u{e9}")
        let good = Fixture.capture(row: unicode)
        let substituted = good.replacingOccurrences(of: "\u{e9}", with: "e\u{301}")
        XCTAssertEqual(good, substituted)
        XCTAssertNoThrow(try NativeNoteCapture(response: good, expected: unicode))
        XCTAssertThrowsError(try NativeNoteCapture(response: substituted, expected: unicode))
    }

    func testOptionalTypedNoteFieldsAndBenignCommentDefaultsHaveHealthyOpposites() throws {
        let row = Fixture.row()
        var minimal = Fixture.captureObject(row: row)
        for key in ["title", "mentions", "attachments", "tombstone"] {
            Fixture.remove(&minimal, path: ["native_source_capture", "source", key])
        }
        Fixture.set(&minimal, path: ["native_source_capture", "source", "parent_id"], value: "")
        Fixture.set(&minimal, path: ["native_source_capture", "source", "reactions"], value: [])
        Fixture.set(&minimal, path: ["native_source_capture", "source", "resolved"], value: false)
        let read = try NativeNoteCapture(response: Fixture.json(minimal), expected: row)
        XCTAssertEqual(read.title, ""); XCTAssertFalse(read.tombstone)
        for (key, value) in [("title", true as Any), ("mentions", NSNull()), ("attachments", NSNull()),
                             ("tombstone", 1), ("resolved", true), ("parent_id", "parent-comment"),
                             ("reactions", [["key": "eyes"]]), ("created_at", "invented-time")] {
            var bad = minimal
            Fixture.set(&bad, path: ["native_source_capture", "source", key], value: value)
            XCTAssertThrowsError(try NativeNoteCapture(response: Fixture.json(bad), expected: row), key)
        }
    }

    func testMetadataRequiresActualNativeSemanticsWithoutDigestOverreach() throws {
        let row = Fixture.row()
        for (path, value) in [
            (["provenance", "origin"], "unknown" as Any), (["provenance", "account"], " \t"),
            (["target", "display_path"], 1), (["visibility"], "unknown")
        ] {
            var bad = Fixture.captureObject(row: row, origin: "provider")
            Fixture.set(&bad, path: ["native_source_capture", "source"] + path, value: value)
            XCTAssertThrowsError(try NativeNoteCapture(response: Fixture.json(bad), expected: row), path.joined(separator: "."))
        }
        for field in ["provider", "account", "remote_id"] {
            var bad = Fixture.captureObject(row: row, origin: "provider")
            Fixture.remove(&bad, path: ["native_source_capture", "source", "provenance", field])
            XCTAssertThrowsError(try NativeNoteCapture(response: Fixture.json(bad), expected: row), field)
        }
        for attachment in [
            ["id": "", "name": "a", "digest": "opaque"],
            ["id": "a", "name": " \t", "digest": "opaque"],
            ["id": "a", "name": "a", "digest": ""]
        ] {
            var bad = Fixture.captureObject(row: row)
            Fixture.set(&bad, path: ["native_source_capture", "source", "attachments"], value: [attachment])
            XCTAssertThrowsError(try NativeNoteCapture(response: Fixture.json(bad), expected: row))
        }
        for author in [["kind": "provider_user", "id": "actor", "provider": "provider"],
                       ["kind": "unknown-kind", "id": "actor"], ["kind": "human", "id": " \t"]] {
            var bad = Fixture.captureObject(row: row)
            Fixture.set(&bad, path: ["native_source_capture", "source", "mentions"], value: [["id": "mention", "author": author]])
            XCTAssertThrowsError(try NativeNoteCapture(response: Fixture.json(bad), expected: row))
        }
        XCTAssertNoThrow(try NativeNoteCapture(response: Fixture.capture(row: row, origin: "provider"), expected: row))
    }

    func testStrictJSONDuplicatesUnicodeTrailingAndEnvelopeRefuse() throws {
        let row = Fixture.row(), good = Fixture.capture()
        let bad = [
            good.replacingOccurrences(of: "\"native_schema_version\":2", with: "\"native_schema_version\":2,\"native_schema_version\":2"),
            good.replacingOccurrences(of: "\"native_schema_version\":2", with: "\"native_schema_version\":2,\"native_schema_\\u0076ersion\":2"),
            good.replacingOccurrences(of: "Fresh captured title", with: "\\ud800"),
            good.replacingOccurrences(of: "Fresh captured title", with: "\\udc00"),
            good.replacingOccurrences(of: "Fresh captured title", with: "\\ud800\\u0041"),
            good.replacingOccurrences(of: "Fresh captured title", with: "\\q"),
            good.replacingOccurrences(of: "\"action\":\"preview\"", with: "\"action\":\"apply\""),
            good.replacingOccurrences(of: "\"collaboration_sync\":null", with: "\"collaboration_sync\":{}"),
            good.replacingOccurrences(of: "\"schema_version\":1", with: "\"Schema_Version\":1"),
            good + " {}", String(good.dropLast()), "[]", "null"
        ]
        XCTAssertNoThrow(try NativeNoteCapture(response: good, expected: row))
        for (index, raw) in bad.enumerated() { XCTAssertThrowsError(try NativeNoteCapture(response: raw, expected: row), "mutation \(index)") }
        var unknown = Fixture.captureObject()
        unknown["native_note_inventory"] = [:]
        XCTAssertThrowsError(try NativeNoteCapture(response: Fixture.json(unknown), expected: row))
        let inventory = Fixture.inventory()
        XCTAssertThrowsError(try NativeNoteInventory(response: inventory.replacingOccurrences(of: "\"tombstone\":false", with: "\"tombstone\":false,\"tombstone\":false"), project: Fixture.project))
    }

    func testNumericCoercionOverflowAndAdjacentInt64Discriminate() throws {
        let row = Fixture.row(), good = Fixture.capture()
        for number in ["true", "2.0", "2e0", "02", "9223372036854775808"] {
            let bad = good.replacingOccurrences(of: "\"native_schema_version\":2", with: "\"native_schema_version\":\(number)")
            XCTAssertThrowsError(try NativeNoteCapture(response: bad, expected: row), number)
        }
        for number in ["false", "9007199254740993.0", "9007199254740993e0", "-1", "9223372036854775808"] {
            let bad = good.replacingOccurrences(of: "\"size_bytes\":9007199254740993", with: "\"size_bytes\":\(number)")
            XCTAssertThrowsError(try NativeNoteCapture(response: bad, expected: row), number)
        }
        let read = try NativeNoteCapture(response: good, expected: row)
        let sizes = try read.source.array("attachments").map { try $0.field("size_bytes").int64() }
        XCTAssertEqual(sizes, [9007199254740993, 9007199254740994, Int64.max])
        XCTAssertTrue(read.pages.joined().contains("9223372036854775807"))
    }

    func testProofShapesDoNotAuthenticateOrRequireStateDigestEquality() throws {
        let inventory = try NativeNoteInventory(response: Fixture.inventory(), project: Fixture.project)
        var response = Fixture.captureObject()
        Fixture.set(&response, path: ["native_source_capture", "state_digest"], value: Fixture.proof("f"))
        Fixture.set(&response, path: ["native_source_capture", "source_digest"], value: Fixture.proof("f"))
        let read = try NativeNoteCapture(response: Fixture.json(response), expected: inventory.rows[0])
        XCTAssertNotEqual(read.stateDigest, inventory.stateDigest)
        XCTAssertEqual(read.sourceDigest, read.stateDigest, "Proof roles impose no invented inequality rule.")
        for proof in ["sha256:short", "sha256:" + String(repeating: "F", count: 64), "sha256:" + String(repeating: "g", count: 64)] {
            var bad = response
            Fixture.set(&bad, path: ["native_source_capture", "source_digest"], value: proof)
            XCTAssertThrowsError(try NativeNoteCapture(response: Fixture.json(bad), expected: inventory.rows[0]))
        }
    }

    func testConsumerByteAndRowCapsHaveExactHealthyBoundaries() throws {
        let rows = (0..<256).map { Fixture.row(noteID: "note-\($0)") }
        XCTAssertEqual(try NativeNoteInventory(response: Fixture.inventory(rows: rows), project: Fixture.project).rows.count, 256)
        XCTAssertThrowsError(try NativeNoteInventory(response: Fixture.inventory(rows: rows + [Fixture.row(noteID: "extra")]), project: Fixture.project))
        let inventory = Fixture.inventory()
        let atInventoryLimit = inventory + String(repeating: " ", count: NativeNoteInventory.responseByteLimit - inventory.utf8.count)
        XCTAssertNoThrow(try NativeNoteInventory(response: atInventoryLimit, project: Fixture.project))
        XCTAssertThrowsError(try NativeNoteInventory(response: atInventoryLimit + " ", project: Fixture.project))
        let capture = Fixture.capture()
        let atCaptureLimit = capture + String(repeating: " ", count: NativeNoteCapture.responseByteLimit - capture.utf8.count)
        XCTAssertNoThrow(try NativeNoteCapture(response: atCaptureLimit, expected: Fixture.row()))
        XCTAssertThrowsError(try NativeNoteCapture(response: atCaptureLimit + " ", expected: Fixture.row()))
    }

    func testUnchangedScannerDepthAndNodeLimitsDiscriminate() throws {
        func nested(_ count: Int) -> String { "{\"x\":" + String(repeating: "[", count: count) + "0" + String(repeating: "]", count: count) + "}" }
        XCTAssertNoThrow(try SavedDeliveryJSON(nested(63), limit: 4096))
        XCTAssertThrowsError(try SavedDeliveryJSON(nested(64), limit: 4096))
        func nodes(_ integers: Int) -> String { "{\"x\":[" + Array(repeating: "0", count: integers).joined(separator: ",") + "]}" }
        XCTAssertNoThrow(try SavedDeliveryJSON(nodes(199998), limit: 1024 * 1024))
        XCTAssertThrowsError(try SavedDeliveryJSON(nodes(199999), limit: 1024 * 1024))
    }

    func testWholeDocumentControlEscapingAndScalarPagesPreserveAllValues() throws {
        let directional = "\u{202e}"
        let body = "FIRST-SENTINEL\t\r\u{0}\n" + String(repeating: "é🙂e\u{301}", count: 12000) + "FINAL-SENTINEL" + directional
        let row = Fixture.row(noteID: "note" + directional)
        var response = Fixture.captureObject(row: row, body: body, origin: "provider")
        for (path, value) in [(["title"], "title" + directional), (["target", "display_path"], "path" + directional),
                              (["provenance", "provider"], "provider" + directional)] {
            Fixture.set(&response, path: ["native_source_capture", "source"] + path, value: value)
        }
        Fixture.set(&response, path: ["native_source_capture", "source", "mentions"], value: [
            ["id": "mention", "label": "label" + directional, "author": ["kind": "human", "id": "fixture-actor"]]
        ])
        let read = try NativeNoteCapture(response: Fixture.json(response), expected: row)
        let raw = NativeNoteReaderDocument.raw(source: read.source, sourceDigest: read.sourceDigest, stateDigest: read.stateDigest)
        XCTAssertGreaterThan(read.pages.count, 3)
        XCTAssertTrue(read.pages.allSatisfy { $0.utf8.count <= 32768 })
        XCTAssertEqual(read.pages.joined(), NativeNoteReaderDocument.escaped(raw))
        XCTAssertTrue(read.pages.first?.contains("FIRST-SENTINEL") == true)
        XCTAssertTrue(read.pages.last?.contains("FINAL-SENTINEL") == true)
        XCTAssertTrue(read.pages.joined().contains("\\t\\r\\u{0}\n"))
        XCTAssertTrue(read.pages.joined().contains("\\u{202e}"))
        XCTAssertFalse(read.pages.joined().unicodeScalars.contains { $0.value == 0x202e })
        XCTAssertEqual(Data(read.body.utf8), Data(body.utf8))
        XCTAssertEqual(Data(read.title.utf8), Data(("title" + directional).utf8))
        XCTAssertEqual(Data(try read.source.field("provenance").string("provider").utf8), Data(("provider" + directional).utf8))
        let selector = try object(NativeNoteReaderRequest.capture(row: row, privacy: .standard))
        XCTAssertEqual(Data(try XCTUnwrap(selector["artifact_id"] as? String).utf8), row.id)
        XCTAssertTrue(NativeNoteReaderDocument.pages(String(repeating: "x", count: 32767) + directional).allSatisfy { $0.utf8.count <= 32768 })
        let empty = try NativeNoteCapture(response: Fixture.capture(body: ""), expected: Fixture.row())
        XCTAssertEqual(empty.body, ""); XCTAssertTrue(empty.pages.joined().contains("Body: (empty)"))
    }

    func testExplicitRefreshAndSelectionUseOnlyInspectorsAndAwaitedCompletion() async throws {
        let probe = NativeNoteReaderProbe(responses: [Fixture.success(Fixture.inventory()), Fixture.success(Fixture.capture())])
        let mode = NativeNotePrivacyFixture(.strict)
        let model = makeModel(probe, mode: mode)
        await assertCalls(probe, 0)
        let loading = try XCTUnwrap(model.refresh())
        XCTAssertTrue(model.busy)
        await loading.value
        XCTAssertNotNil(model.inventory); XCTAssertNil(model.selectedRowID); XCTAssertNil(model.capture)
        let selecting = try XCTUnwrap(model.select(rowKey: Fixture.row().id))
        await selecting.value
        XCTAssertNotNil(model.capture); XCTAssertFalse(model.busy)
        let calls = await probe.calls
        XCTAssertEqual(calls.map(\.arguments), [NativeNoteReaderRequest.inventoryArguments, NativeNoteReaderRequest.captureArguments])
        XCTAssertEqual(try object(try XCTUnwrap(calls[0].input))["privacy_mode"] as? String, "strict")
        XCTAssertEqual(try object(try XCTUnwrap(calls[1].input))["expected_revision"] as? String, "revision-0")
        XCTAssertNil(try object(try XCTUnwrap(calls[1].input))["body"])
    }

    func testUnavailableAndMalformedAreNeverVerifiedEmptyAndErrorsStayFixed() async throws {
        for response in [Fixture.failure(), Fixture.success("{\"schema_version\":3}"), Fixture.success("not JSON")] {
            let probe = NativeNoteReaderProbe(responses: [response])
            let model = makeModel(probe)
            try await XCTUnwrap(model.refresh()).value
            XCTAssertNil(model.inventory); XCTAssertNotNil(model.error); XCTAssertFalse(model.busy)
            XCTAssertFalse(model.error?.contains("PRIVATE_") == true)
        }
        let probe = NativeNoteReaderProbe(responses: [Fixture.success(Fixture.inventory(rows: []))])
        let model = makeModel(probe)
        try await XCTUnwrap(model.refresh()).value
        XCTAssertTrue(model.inventory?.rows.isEmpty == true); XCTAssertNil(model.error)
        let missing = NativeNoteReaderModel(project: Fixture.project, commandemPath: nil, runner: { a, i in await probe.run(a, i) })
        XCTAssertNil(missing.refresh()); XCTAssertNotNil(missing.error)
        await assertCalls(probe, 1)
    }

    func testIncognitoClearsSynchronouslyAndAllowedReturnRequiresExplicitRefresh() async throws {
        let probe = NativeNoteReaderProbe(responses: [Fixture.success(Fixture.inventory()), Fixture.success(Fixture.capture()), Fixture.success(Fixture.inventory())])
        let mode = NativeNotePrivacyFixture(.incognito), model = makeModel(probe, mode: mode)
        XCTAssertNil(model.refresh()); XCTAssertNil(model.select(rowKey: Fixture.row().id))
        await assertCalls(probe, 0)
        mode.value = .strict; model.privacyChanged()
        await assertCalls(probe, 0)
        try await XCTUnwrap(model.refresh()).value
        try await XCTUnwrap(model.select(rowKey: Fixture.row().id)).value
        XCTAssertNotNil(model.capture)
        mode.value = .incognito; model.privacyChanged()
        XCTAssertNil(model.inventory); XCTAssertNil(model.capture); XCTAssertNil(model.selectedRowID)
        XCTAssertEqual(model.privacyMode, .incognito)
        mode.value = .standard; model.privacyChanged()
        XCTAssertNil(model.inventory); await assertCalls(probe, 2)
        try await XCTUnwrap(model.refresh()).value
        XCTAssertNotNil(model.inventory); await assertCalls(probe, 3)
    }

    func testStaleRefusalNeverSubstitutesNewRevisionAndExplicitRefreshSucceeds() async throws {
        let next = Fixture.row(revision: "revision-next")
        let probe = NativeNoteReaderProbe(responses: [Fixture.success(Fixture.inventory()), Fixture.failure(),
            Fixture.success(Fixture.inventory(rows: [next])), Fixture.success(Fixture.capture(row: next, body: "New current body"))])
        let model = makeModel(probe)
        try await XCTUnwrap(model.refresh()).value
        try await XCTUnwrap(model.select(rowKey: Fixture.row().id)).value
        XCTAssertNil(model.capture); XCTAssertNotNil(model.error); await assertCalls(probe, 2)
        try await XCTUnwrap(model.refresh()).value
        try await XCTUnwrap(model.select(rowKey: next.id)).value
        XCTAssertEqual(model.capture?.revision, "revision-next"); XCTAssertEqual(model.capture?.body, "New current body")
        let calls = await probe.calls
        XCTAssertEqual(try object(try XCTUnwrap(calls[1].input))["expected_revision"] as? String, "revision-0")
        XCTAssertEqual(try object(try XCTUnwrap(calls[3].input))["expected_revision"] as? String, "revision-next")
    }

    func testHeldCaptureIncognitoRetiresValuesWithoutReleasingTheReadLease() async throws {
        let probe = NativeNoteReaderProbe(responses: [Fixture.success(Fixture.inventory()),
            Fixture.success(Fixture.capture(body: "Retired private body")), Fixture.success(Fixture.inventory())], heldCalls: [1])
        let mode = NativeNotePrivacyFixture(.standard), model = makeModel(probe, mode: mode)
        try await XCTUnwrap(model.refresh()).value
        let old = try XCTUnwrap(model.select(rowKey: Fixture.row().id))
        await probe.waitForCallCount(2)
        mode.value = .incognito; model.privacyChanged()
        XCTAssertNil(model.inventory); XCTAssertNil(model.capture); XCTAssertNil(model.selectedRowID)
        XCTAssertTrue(model.busy); XCTAssertEqual(model.phase, .idle)
        XCTAssertNil(model.refresh()); XCTAssertNil(model.select(rowKey: Fixture.row().id))
        await assertCalls(probe, 2)
        mode.value = .standard; model.privacyChanged()
        XCTAssertNil(model.refresh()); XCTAssertTrue(model.busy)
        await assertCalls(probe, 2)
        await probe.release(call: 1); await old.value
        XCTAssertNil(model.capture); XCTAssertNil(model.inventory); XCTAssertNil(model.error)
        XCTAssertFalse(model.busy)
        try await XCTUnwrap(model.refresh()).value
        XCTAssertNotNil(model.inventory); await assertCalls(probe, 3)
    }

    func testSelectionABAInvalidatesPublicationButKeepsPhysicalReadLease() async throws {
        let first = Fixture.row(), second = Fixture.row(noteID: "second-note")
        let probe = NativeNoteReaderProbe(responses: [Fixture.success(Fixture.inventory(rows: [first, second])),
            Fixture.success(Fixture.capture(row: first, body: "Retired body")), Fixture.success(Fixture.capture(row: first, body: "Current body"))], heldCalls: [1, 2])
        let model = makeModel(probe)
        try await XCTUnwrap(model.refresh()).value
        let old = try XCTUnwrap(model.select(rowKey: first.id))
        await probe.waitForCallCount(2)
        XCTAssertNil(model.select(rowKey: second.id)); XCTAssertNil(model.select(rowKey: first.id))
        XCTAssertTrue(model.busy); XCTAssertEqual(model.phase, .idle); await assertCalls(probe, 2)
        await probe.release(call: 1); await old.value
        XCTAssertNil(model.capture); XCTAssertNil(model.error); XCTAssertFalse(model.busy)
        let current = try XCTUnwrap(model.select(rowKey: first.id))
        await probe.waitForCallCount(3)
        await old.value
        XCTAssertTrue(model.busy); XCTAssertNil(model.capture)
        await probe.release(call: 2); await current.value
        XCTAssertEqual(model.capture?.body, "Current body"); XCTAssertFalse(model.busy)
    }

    func testPathProjectPrivacyABAAndAttemptedRefreshRetireHeldInventory() async throws {
        for treatment in ["path", "project", "privacy", "refresh"] {
            let probe = NativeNoteReaderProbe(responses: [Fixture.success(Fixture.inventory()), Fixture.success(Fixture.inventory())], heldCalls: [0])
            let mode = NativeNotePrivacyFixture(.standard), model = makeModel(probe, mode: mode)
            let old = try XCTUnwrap(model.refresh())
            await probe.waitForCallCount(1)
            switch treatment {
            case "path": model.updateCommandemPath("/fixture/other-cli"); model.updateCommandemPath("/fixture/commandem")
            case "project": model.updateProjectContext("other-project"); model.updateProjectContext(Fixture.project)
            case "privacy": mode.value = .strict; model.privacyChanged(); mode.value = .standard; model.privacyChanged()
            default: XCTAssertNil(model.refresh())
            }
            XCTAssertTrue(model.busy); XCTAssertEqual(model.phase, .idle); await assertCalls(probe, 1, treatment)
            await probe.release(call: 0); await old.value
            XCTAssertNil(model.inventory); XCTAssertNil(model.error); XCTAssertFalse(model.busy, treatment)
            try await XCTUnwrap(model.refresh()).value
            XCTAssertNotNil(model.inventory); await assertCalls(probe, 2, treatment)
        }
    }

    func testCanonicalProjectABAIsARealContextTransition() async throws {
        let composed = "project-\u{e9}", decomposed = "project-e\u{301}"
        let probe = NativeNoteReaderProbe(responses: [Fixture.success(Fixture.inventory(rows: [], project: composed))], heldCalls: [0])
        let model = NativeNoteReaderModel(project: composed, commandemPath: "/fixture/commandem",
            runner: { a, i in await probe.run(a, i) }, privacy: { .standard })
        let old = try XCTUnwrap(model.refresh())
        await probe.waitForCallCount(1)
        model.updateProjectContext(decomposed)
        XCTAssertEqual(Data(model.project.utf8), Data(decomposed.utf8))
        model.updateProjectContext(composed)
        await probe.release(call: 0); await old.value
        XCTAssertNil(model.inventory); XCTAssertFalse(model.busy)
    }

    func testCloseBeforeStartAndHeldClosePreventLatePublication() async throws {
        let unopened = NativeNoteReaderProbe(responses: [Fixture.success(Fixture.inventory())])
        let closedBeforeStart = makeModel(unopened)
        let queued = try XCTUnwrap(closedBeforeStart.refresh())
        closedBeforeStart.close()
        await queued.value
        await assertCalls(unopened, 0); XCTAssertNil(closedBeforeStart.inventory)
        let probe = NativeNoteReaderProbe(responses: [Fixture.failure()], heldCalls: [0])
        let model = makeModel(probe), old = try XCTUnwrap(model.refresh())
        await probe.waitForCallCount(1)
        model.close(); model.close(); model.privacyChanged(); model.updateCommandemPath("/fixture/other-cli")
        XCTAssertTrue(model.busy); XCTAssertEqual(model.phase, .idle); XCTAssertNil(model.refresh())
        await assertCalls(probe, 1)
        await probe.release(call: 0); await old.value
        XCTAssertNil(model.inventory); XCTAssertNil(model.error); XCTAssertFalse(model.busy)
    }

    func testCancellationRetiresReplyWithoutClaimingSubprocessTermination() async throws {
        let probe = NativeNoteReaderProbe(responses: [Fixture.success(Fixture.inventory()), Fixture.success(Fixture.inventory())], heldCalls: [0])
        let model = makeModel(probe), old = try XCTUnwrap(model.refresh())
        await probe.waitForCallCount(1)
        old.cancel(); XCTAssertTrue(model.busy); XCTAssertNil(model.refresh())
        await probe.release(call: 0); await old.value
        XCTAssertNil(model.inventory); XCTAssertFalse(model.busy)
        try await XCTUnwrap(model.refresh()).value
        XCTAssertNotNil(model.inventory)
    }

    func testEffectivePrivacyIsRecheckedImmediatelyBeforeStartAndAfterAwait() async throws {
        let mode = NativeNotePrivacyFixture(.standard)
        let probe = NativeNoteReaderProbe(responses: [Fixture.success(Fixture.inventory())])
        let model = makeModel(probe, mode: mode), beforeStart = try XCTUnwrap(model.refresh())
        mode.value = .incognito
        await beforeStart.value
        await assertCalls(probe, 0); XCTAssertNil(model.inventory); XCTAssertEqual(model.privacyMode, .incognito)
        let returnMode = NativeNotePrivacyFixture(.standard)
        let held = NativeNoteReaderProbe(responses: [Fixture.success(Fixture.inventory())], heldCalls: [0])
        let returning = makeModel(held, mode: returnMode), old = try XCTUnwrap(returning.refresh())
        await held.waitForCallCount(1)
        returnMode.value = .incognito
        await held.release(call: 0); await old.value
        XCTAssertNil(returning.inventory); XCTAssertEqual(returning.privacyMode, .incognito); XCTAssertFalse(returning.busy)
    }

    private func object(_ json: String) throws -> [String: Any] {
        try XCTUnwrap(JSONSerialization.jsonObject(with: Data(json.utf8)) as? [String: Any])
    }

    private func assertCalls(_ probe: NativeNoteReaderProbe, _ expected: Int, _ message: String = "",
                             file: StaticString = #filePath, line: UInt = #line) async {
        let count = await probe.count()
        XCTAssertEqual(count, expected, message, file: file, line: line)
    }

    private func makeModel(_ probe: NativeNoteReaderProbe, mode: NativeNotePrivacyFixture? = nil) -> NativeNoteReaderModel {
        NativeNoteReaderModel(project: Fixture.project, commandemPath: "/fixture/commandem",
            runner: { a, i in await probe.run(a, i) }, privacy: { mode?.value ?? .standard })
    }
}

/// Shared value fixtures for owned native hosts. These never read a real store.
enum NativeNoteReaderFixtures {
    static let project = "fixture-project"
    static func proof(_ character: String) -> String { "sha256:" + String(repeating: character, count: 64) }

    static func row(noteID: String = "note-fixture", revision: String = "revision-0", kind: String = "project",
                    project: String = NativeNoteReaderFixtures.project) -> NativeNoteRow {
        NativeNoteRow(noteID: noteID, target: NativeNoteTarget(kind: kind, projectID: project, objectID: "object-fixture"),
            currentRevision: revision, title: "Inventory title", visibility: "private", tombstone: false)
    }

    static func rowObject(_ row: NativeNoteRow) -> [String: Any] {
        ["id": row.noteID, "target": ["kind": row.target.kind, "project_id": row.target.projectID, "object_id": row.target.objectID],
         "current_revision": row.currentRevision, "title": row.title, "visibility": row.visibility, "tombstone": row.tombstone]
    }

    static func inventory(rows: [NativeNoteRow] = [NativeNoteReaderFixtures.row()], project: String = NativeNoteReaderFixtures.project) -> String {
        json(["schema_version": 1, "action": "preview", "collaboration_sync": NSNull(),
              "native_note_inventory": ["schema_version": 1, "native_schema_version": 2, "project_id": project,
                                        "state_digest": proof("a"), "notes": rows.map(rowObject)]])
    }

    static func capture(row: NativeNoteRow = NativeNoteReaderFixtures.row(), body: String = "Captured body", origin: String = "local", tombstone: Bool = false) -> String {
        json(captureObject(row: row, body: body, origin: origin, tombstone: tombstone))
    }

    static func captureObject(row: NativeNoteRow = NativeNoteReaderFixtures.row(), body: String = "Captured body", origin: String = "local", tombstone: Bool = false) -> [String: Any] {
        let source: [String: Any] = [
            "kind": "note", "id": row.noteID, "revision": row.currentRevision, "body": body,
            "target": ["kind": row.target.kind, "project_id": row.target.projectID, "object_id": row.target.objectID, "display_path": "Stored/path"],
            "title": "Fresh captured title", "visibility": "shared", "tombstone": tombstone,
            "provenance": ["origin": origin, "provider": "fixture-provider", "account": "fixture-account", "remote_id": "fixture-remote"],
            "mentions": [["id": "mention-fixture", "label": "Mention label", "author": ["kind": "provider_user", "id": "fixture-actor", "provider": "fixture-provider", "account": "fixture-account"]]],
            "attachments": [9007199254740993, 9007199254740994, Int64.max].enumerated().map { index, size -> [String: Any] in
                ["id": "attachment-\(index)", "name": "file-\(index).txt", "media_type": "text/plain", "size_bytes": size, "digest": "opaque-attachment-digest"]
            }
        ]
        return ["schema_version": 1, "action": "preview", "collaboration_sync": NSNull(),
                "native_source_capture": ["schema_version": 1, "native_schema_version": 2, "source": source,
                                          "source_digest": proof("b"), "state_digest": proof("c")]]
    }

    static func json(_ object: [String: Any]) -> String {
        String(decoding: try! JSONSerialization.data(withJSONObject: object, options: [.sortedKeys, .withoutEscapingSlashes]), as: UTF8.self)
    }

    static func set(_ object: inout [String: Any], path: [String], value: Any) {
        guard let first = path.first else { return }
        if path.count == 1 { object[first] = value; return }
        var child = object[first] as? [String: Any] ?? [:]
        set(&child, path: Array(path.dropFirst()), value: value)
        object[first] = child
    }

    static func remove(_ object: inout [String: Any], path: [String]) {
        guard let first = path.first else { return }
        if path.count == 1 { object.removeValue(forKey: first); return }
        var child = object[first] as? [String: Any] ?? [:]
        remove(&child, path: Array(path.dropFirst()))
        object[first] = child
    }

    static func success(_ output: String) -> CommandemExec.Result { .init(ok: true, output: output, stderr: "", exitCode: 0) }
    static func failure() -> CommandemExec.Result { .init(ok: false, output: "PRIVATE_OUTPUT_CANARY", stderr: "PRIVATE_STDERR_CANARY", exitCode: 1) }
}

@MainActor
private final class NativeNotePrivacyFixture {
    var value: PrivacyMode
    init(_ value: PrivacyMode) { self.value = value }
}

/// Continuations deliver actual async treatments. No sleeps, processes or writes.
private actor NativeNoteReaderProbe {
    struct Call { let arguments: [String]; let input: String? }
    private(set) var calls: [Call] = []
    private let responses: [CommandemExec.Result]
    private let heldCalls: Set<Int>
    private var held: [Int: (CheckedContinuation<CommandemExec.Result, Never>, CommandemExec.Result)] = [:]
    private var waiters: [(Int, CheckedContinuation<Void, Never>)] = []

    init(responses: [CommandemExec.Result], heldCalls: Set<Int> = []) {
        self.responses = responses; self.heldCalls = heldCalls
    }

    func count() -> Int { calls.count }

    func run(_ arguments: [String], _ input: String?) async -> CommandemExec.Result {
        let index = calls.count
        calls.append(Call(arguments: arguments, input: input))
        let response = index < responses.count ? responses[index] : NativeNoteReaderFixtures.failure()
        if heldCalls.contains(index) {
            return await withCheckedContinuation { continuation in
                held[index] = (continuation, response); announceCalls()
            }
        }
        announceCalls()
        return response
    }

    func waitForCallCount(_ count: Int) async {
        guard calls.count < count else { return }
        await withCheckedContinuation { waiters.append((count, $0)) }
    }

    func release(call: Int) {
        guard let (continuation, response) = held.removeValue(forKey: call) else { return }
        continuation.resume(returning: response)
    }

    private func announceCalls() {
        let ready = waiters.filter { $0.0 <= calls.count }
        waiters.removeAll { $0.0 <= calls.count }
        for (_, continuation) in ready { continuation.resume() }
    }
}
