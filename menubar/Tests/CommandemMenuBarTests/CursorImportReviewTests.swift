import AppKit
import Foundation
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class CursorImportReviewTests: XCTestCase {
    func testPresentationAndSettersAreInertThenPreviewCapturesExactRequest() async throws {
        let probe = CursorReviewCommandProbe(results: [cursorReviewSuccess(try cursorReviewResponseData())])
        let model = makeModel(probe)
        model.setSelection(cursorReviewSelection())
        XCTAssertFalse(model.associationReviewed, "A declaration passed through a setter is not an explicit review action.")
        model.setAssociationReviewed(true)
        XCTAssertTrue(model.associationReviewed)
        await assertCommandCount(probe, 0)
        await model.preview()
        let received = await probe.snapshot()
        XCTAssertEqual(received.count, 1)
        XCTAssertEqual(received[0].arguments, ["import", "--preview-cursor", "-", "--json"])
        let reviewed = try XCTUnwrap(model.reviewedPreview)
        XCTAssertEqual(reviewed.requestBytes, received[0].input)
        XCTAssertEqual(reviewed.capturedSelection, model.selection)
        let object = try XCTUnwrap(JSONSerialization.jsonObject(with: received[0].input) as? [String: Any])
        XCTAssertEqual(Set(object.keys), Set(["format", "schema_version", "source_root", "archive_root", "owner_id", "workspace_id", "project_id", "reviewed", "sources"]))
        XCTAssertEqual(object["format"] as? String, "commandem.cursor-import-preview-request")
        XCTAssertEqual(object["schema_version"] as? Int, 1)
        XCTAssertEqual(object["reviewed"] as? Bool, true)
        XCTAssertNil(object["privacy"])
        XCTAssertNil(object["apply"])
        XCTAssertLessThanOrEqual(received[0].input.count, 512 * 1024)
        XCTAssertFalse(model.loading)
        XCTAssertNil(model.error)
    }

    func testMixedInputOrderingUsesGroupedConversationAndRuleOutputNotZip() async throws {
        let sources = [
            CursorImportReviewSource(kind: "project_rule", path: ".cursor/rules/a.mdc"),
            CursorImportReviewSource(kind: "chat_markdown", path: "exports/b.md"),
            CursorImportReviewSource(kind: "project_rule", path: ".cursor/rules/c.mdc"),
            CursorImportReviewSource(kind: "chat_markdown", path: "exports/d.md")
        ]
        let probe = CursorReviewCommandProbe(results: [cursorReviewSuccess(try cursorReviewResponseData(kinds: ["conversation", "conversation", "rule", "rule"]))])
        let model = makeModel(probe)
        admit(model, cursorReviewSelection(sources: sources))
        await model.preview()
        let reviewed = try XCTUnwrap(model.reviewedPreview)
        XCTAssertEqual(reviewed.envelope.preview.items.map(\.kind), ["conversation", "conversation", "rule", "rule"])
        XCTAssertEqual(reviewed.envelope.preview.items.map(\.index), [0, 1, 2, 3])
        let commands = await probe.snapshot()
        let received = try XCTUnwrap(commands.first)
        let object = try XCTUnwrap(JSONSerialization.jsonObject(with: received.input) as? [String: Any])
        let sent = try XCTUnwrap(object["sources"] as? [[String: String]])
        XCTAssertEqual(sent.map { $0["path"]! }, sources.map(\.path), "The sender preserves the original input order; the renderer must not zip that order to proposal indices.")
        let text = CursorImportReviewDocument(reviewed).text.string
        XCTAssertTrue(text.contains("conversations first, then rules"))
        XCTAssertTrue(text.contains("not zipped to proposal indices"))
    }

    func testCanonicallyEquivalentUTF8PathsRemainDistinctAndEditsResetAcknowledgement() async throws {
        let composed = "exports/\u{00e9}.md"
        let decomposed = "exports/e\u{0301}.md"
        XCTAssertEqual(composed, decomposed, "Calibrate Swift canonical equivalence independently of byte identity.")
        XCTAssertNotEqual(Data(composed.utf8), Data(decomposed.utf8))
        let sources = [CursorImportReviewSource(kind: "chat_markdown", path: composed),
                       CursorImportReviewSource(kind: "chat_markdown", path: decomposed)]
        let probe = CursorReviewCommandProbe(results: [cursorReviewSuccess(try cursorReviewResponseData(kinds: ["conversation", "conversation"]))])
        let model = makeModel(probe)
        admit(model, cursorReviewSelection(sources: sources))
        await model.preview()
        let first = try XCTUnwrap(model.reviewedPreview)
        let object = try XCTUnwrap(JSONSerialization.jsonObject(with: first.requestBytes) as? [String: Any])
        let sent = try XCTUnwrap(object["sources"] as? [[String: String]])
        XCTAssertEqual(Data(try XCTUnwrap(sent[0]["path"]).utf8), Data(composed.utf8))
        XCTAssertEqual(Data(try XCTUnwrap(sent[1]["path"]).utf8), Data(decomposed.utf8))
        model.setSelection(cursorReviewSelection(sources: sources.reversed().map { $0 }))
        XCTAssertFalse(model.associationReviewed)
        XCTAssertNil(model.reviewedPreview)
        await model.preview()
        await assertCommandCount(probe, 1)
        model.setAssociationReviewed(true)
        await model.preview()
        await assertCommandCount(probe, 2)
        XCTAssertNotEqual(first.requestBytes, try XCTUnwrap(model.reviewedPreview).requestBytes)
    }

    func testAllDraftEditsAndPrivacyContextChangesClearCacheAndAcknowledgement() async throws {
        let base = cursorReviewSelection(privacy: .standard)
        let variants = [
            cursorReviewSelection(sourceRoot: "/synthetic/other-source", privacy: .standard),
            cursorReviewSelection(archiveRoot: "/synthetic/other-archive", privacy: .standard),
            cursorReviewSelection(owner: "other-owner", privacy: .standard),
            cursorReviewSelection(workspace: "other-workspace", privacy: .standard),
            cursorReviewSelection(project: "other-project", privacy: .standard),
            cursorReviewSelection(sources: base.sources.reversed().map { $0 }, privacy: .standard),
            cursorReviewSelection(sources: [CursorImportReviewSource(kind: "chat_markdown", path: "exports/other.md")], privacy: .standard),
            cursorReviewSelection(privacy: .strict), cursorReviewSelection(privacy: .incognito),
            cursorReviewSelection(privacy: .unknown)
        ]
        for changed in variants {
            XCTAssertFalse(base.sameDraft(as: changed), "Every contrary fixture must change the exact draft, including its explicit privacy context.")
            let probe = CursorReviewCommandProbe(results: [cursorReviewSuccess(try cursorReviewResponseData())])
            let model = makeModel(probe)
            admit(model, base)
            await model.preview()
            XCTAssertNotNil(model.reviewedPreview)
            model.setSelection(changed)
            XCTAssertNil(model.reviewedPreview)
            XCTAssertFalse(model.associationReviewed)
            XCTAssertFalse(model.loading)
            await assertCommandCount(probe, 1)
        }
    }

    func testRootFileSelectionControlAdmitsSlashRootAndPreservesExactPrefixBytes() throws {
        let ordinary = try CursorImportReviewFileSelection.source(forPath: "/synthetic/source/exports/exact.md", root: "/synthetic/source")
        XCTAssertEqual(ordinary.kind, "chat_markdown")
        XCTAssertEqual(Data(ordinary.path.utf8), Data("exports/exact.md".utf8))
        let ordinaryRule = try CursorImportReviewFileSelection.source(forPath: "/synthetic/source/.cursor/rules/exact.mdc", root: "/synthetic/source")
        XCTAssertEqual(ordinaryRule.kind, "project_rule")
        XCTAssertThrowsError(try CursorImportReviewFileSelection.source(forPath: "/synthetic/source-other/exact.md", root: "/synthetic/source"))
        XCTAssertThrowsError(try CursorImportReviewFileSelection.source(forPath: "/synthetic/foreign/exact.md", root: "/synthetic/source"))

        let composedRoot = "/synthetic/\u{00e9}"
        let decomposedRoot = "/synthetic/e\u{0301}"
        XCTAssertEqual(composedRoot, decomposedRoot, "Calibrate canonical equivalence before asserting byte-prefix identity.")
        XCTAssertNotEqual(Data(composedRoot.utf8), Data(decomposedRoot.utf8))
        XCTAssertNoThrow(try CursorImportReviewFileSelection.source(forPath: composedRoot + "/exports/exact.md", root: composedRoot))
        XCTAssertNoThrow(try CursorImportReviewFileSelection.source(forPath: decomposedRoot + "/exports/exact.md", root: decomposedRoot))
        XCTAssertThrowsError(try CursorImportReviewFileSelection.source(forPath: decomposedRoot + "/exports/exact.md", root: composedRoot))
        XCTAssertThrowsError(try CursorImportReviewFileSelection.source(forPath: composedRoot + "/exports/exact.md", root: decomposedRoot))

        // '/' is a valid explicit source root in both pure admissions. Its
        // picker prefix must be '/', not an invented double separator '//'.
        var rootSource: CursorImportReviewSource?
        XCTAssertNoThrow(rootSource = try CursorImportReviewFileSelection.source(forPath: "/exports/exact.md", root: "/"))
        XCTAssertEqual(rootSource?.kind, "chat_markdown")
        XCTAssertEqual(rootSource.map { Data($0.path.utf8) }, Data("exports/exact.md".utf8))
    }

    func testMalformedExplicitSelectionRefusesBeforeReceivingProcessAdmission() async throws {
        let invalid = [
            cursorReviewSelection(sourceRoot: ""), cursorReviewSelection(sourceRoot: "relative/source"),
            cursorReviewSelection(sourceRoot: "/synthetic/source/../other"),
            cursorReviewSelection(archiveRoot: ""), cursorReviewSelection(archiveRoot: "~/private-archive"),
            cursorReviewSelection(owner: ""), cursorReviewSelection(owner: "not an opaque label"),
            cursorReviewSelection(workspace: String(repeating: "w", count: 257)),
            cursorReviewSelection(project: "line\nlabel"), cursorReviewSelection(sources: []),
            cursorReviewSelection(sources: [CursorImportReviewSource(kind: "cloud_rule", path: ".cursor/rules/a.mdc")]),
            cursorReviewSelection(sources: [CursorImportReviewSource(kind: "chat_markdown", path: "../outside.md")]),
            cursorReviewSelection(sources: [CursorImportReviewSource(kind: "chat_markdown", path: "exports/../outside.md")]),
            cursorReviewSelection(sources: [CursorImportReviewSource(kind: "chat_markdown", path: "exports/name:\u{0301}.md")]),
            cursorReviewSelection(sources: [CursorImportReviewSource(kind: "chat_markdown", path: "exports/name\\x.md")]),
            cursorReviewSelection(sources: [CursorImportReviewSource(kind: "chat_markdown", path: "exports/a.md\n")]),
            cursorReviewSelection(sources: [CursorImportReviewSource(kind: "chat_markdown", path: "exports/a.mdc")]),
            cursorReviewSelection(sources: [CursorImportReviewSource(kind: "project_rule", path: "rules/a.mdc")]),
            cursorReviewSelection(sources: [CursorImportReviewSource(kind: "project_rule", path: ".cursor/rules/.cursor/rules/a.mdc")]),
            cursorReviewSelection(sources: [CursorImportReviewSource(kind: "chat_markdown", path: "exports/a.md"), CursorImportReviewSource(kind: "chat_markdown", path: "exports/a.md")]),
            cursorReviewSelection(sources: (0..<257).map { CursorImportReviewSource(kind: "chat_markdown", path: "exports/\($0).md") })
        ]
        for selection in invalid {
            let probe = CursorReviewCommandProbe(results: [cursorReviewSuccess(try cursorReviewResponseData())])
            let model = makeModel(probe)
            admit(model, selection)
            await model.preview()
            await assertCommandCount(probe, 0)
            assertRefusal(model)
        }
        let unreviewedProbe = CursorReviewCommandProbe(results: [])
        let unreviewed = makeModel(unreviewedProbe)
        unreviewed.setSelection(cursorReviewSelection())
        await unreviewed.preview()
        await assertCommandCount(unreviewedProbe, 0)
        assertRefusal(unreviewed)
        let disconnected = CursorImportReviewModel(commandemPath: "", runner: { _, _ in
            XCTFail("Disconnected Preview must not admit any receiver")
            return cursorReviewSuccess(Data())
        })
        admit(disconnected, cursorReviewSelection())
        await disconnected.preview()
        assertRefusal(disconnected)
    }

    func testPrivacyContextsRemainExplicitAndDoNotBecomeBackendFlagsOrAuthorization() async throws {
        var originalBytes: Data?
        for context in [CursorImportReviewPrivacyContext.standard, .strict, .incognito, .unknown] {
            let probe = CursorReviewCommandProbe(results: [cursorReviewSuccess(try cursorReviewResponseData())])
            let model = makeModel(probe)
            admit(model, cursorReviewSelection(privacy: context))
            await model.preview()
            let reviewed = try XCTUnwrap(model.reviewedPreview)
            XCTAssertEqual(model.selection.privacyContext, context)
            XCTAssertEqual(reviewed.capturedSelection.privacyContext, context)
            let commands = await probe.snapshot()
            let command = try XCTUnwrap(commands.first)
            XCTAssertEqual(command.arguments, ["import", "--preview-cursor", "-", "--json"])
            XCTAssertFalse(command.arguments.contains("--privacy"))
            let json = try XCTUnwrap(JSONSerialization.jsonObject(with: command.input) as? [String: Any])
            XCTAssertNil(json["privacy"])
            if let originalBytes { XCTAssertEqual(command.input, originalBytes, "Ambient privacy is not encoded as a preview write permission.") }
            else { originalBytes = command.input }
            XCTAssertTrue(CursorImportReviewDocument(reviewed).text.string.contains("not authenticated native accounts"))
        }
    }

    func testHonestQualificationAndConflictRemainDistinctFromImportReadiness() async throws {
        for conflict in [String?.none, "foreign_destination", "identity_content"] {
            let response = try cursorReviewResponseData(conflict: conflict)
            let probe = CursorReviewCommandProbe(results: [cursorReviewSuccess(response)])
            let model = makeModel(probe)
            admit(model, cursorReviewSelection())
            await model.preview()
            let reviewed = try XCTUnwrap(model.reviewedPreview)
            XCTAssertEqual(reviewed.envelope.mode, "read_only")
            XCTAssertEqual(reviewed.envelope.qualification.chatSchema, "unqualified_opaque_markdown")
            XCTAssertEqual(reviewed.envelope.qualification.ruleActivation, "inactive")
            XCTAssertEqual(reviewed.conflictBlocked, conflict != nil)
            let text = CursorImportReviewDocument(reviewed).text.string
            XCTAssertTrue(text.contains("unqualified"))
            XCTAssertTrue(text.contains("rules stay inactive"))
            XCTAssertTrue(text.contains("not an operation ID or Apply authorization"))
            XCTAssertTrue(text.contains(conflict == nil ? "does not certify a real Cursor export" : "proposal is blocked"))
            XCTAssertTrue(text.contains("Declared loss"))
        }
    }

    func testEnvelopeAdmissionControlRejectsMalformedQualificationSummaryLossesAndIdentity() async throws {
        let changes: [(inout [String: Any]) -> Void] = [
            { $0["format"] = "other.preview" }, { $0["schema_version"] = 2 },
            { $0["mode"] = "applied" }, { $0["review_digest"] = String(repeating: "A", count: 64) },
            { $0["qualification"] = ["chat_schema": "native_resume", "rule_activation": "inactive"] },
            { $0["qualification"] = ["chat_schema": "unqualified_opaque_markdown", "rule_activation": "active"] },
            { mutateSummary(&$0) { $0["items"] = 0 } },
            { mutateSummary(&$0) { $0["creates"] = 1 } },
            { mutateSummary(&$0) { $0["sources"] = 1 } },
            { mutateSummary(&$0) { $0["source_bytes"] = 0 } },
            { mutateSummary(&$0) { $0["source_bytes"] = 8 * 1024 * 1024 + 1 } },
            { mutateSummary(&$0) { $0["losses"] = [] } },
            { mutateSummary(&$0) { $0.removeValue(forKey: "conflicts") } },
            { mutateItem(&$0) { $0["index"] = 1 } },
            { mutateItem(&$0) { $0["kind"] = "rule" } },
            { mutateItem(&$0) { $0["archive_id"] = "invalid" } },
            { mutateItem(&$0) { $0["content_sha256"] = String(repeating: "A", count: 64) } },
            { mutateItem(&$0) { $0["destination"] = "../foreign.json" } },
            { mutateItem(&$0) { $0["destination"] = "imports/external-archive/v1/" + String(repeating: "d", count: 64) + "/" + String(repeating: "f", count: 64) + ".json" } },
            { mutateItem(&$0) { $0["disposition"] = "overwritten" } },
            { mutateItem(&$0) { $0["conflict"] = "foreign_destination" } },
            { mutateItem(&$0) { $0["disposition"] = "conflict" } },
            { mutateItem(&$0) { $0["losses"] = [["field": "text", "grade": "certified", "code": "unverified", "count": 1]] } },
            { mutateItem(&$0) { $0["losses"] = [["field": "new_field", "grade": "unknown", "code": "unverified", "count": 1]] } },
            { mutateItem(&$0) { $0["losses"] = [["field": "role", "grade": "unknown", "code": "invented", "count": 1]] } },
            { mutateItem(&$0) { $0["losses"] = [["field": "role", "grade": "unknown", "code": "unverified", "count": 0]] } },
            { mutateItem(&$0) { let rows = $0["losses"] as! [[String: Any]]; $0["losses"] = rows + [rows[0]] } },
            { mutateItem(&$0) { $0["losses"] = NSNull() } }
        ]
        for change in changes {
            let healthy = try cursorReviewResponseData()
            var object = try cursorReviewResponseObject()
            change(&object)
            let bad = try cursorReviewEncode(object)
            let probe = CursorReviewCommandProbe(results: [cursorReviewSuccess(healthy), cursorReviewSuccess(bad)])
            let model = makeModel(probe)
            admit(model, cursorReviewSelection())
            await model.preview()
            XCTAssertNotNil(model.reviewedPreview, "Healthy calibration must pass before its single-field contrary control.")
            await model.preview()
            assertRefusal(model)
            await assertCommandCount(probe, 2)
        }
    }

    func testSourceByteMinimumAdmissionControlRejectsTwoSourcesClaimingOneByte() async throws {
        let healthy = try cursorReviewResponseData()
        var object = try cursorReviewResponseObject()
        mutateSummary(&object) { $0["source_bytes"] = 1 }
        let probe = CursorReviewCommandProbe(results: [cursorReviewSuccess(healthy), cursorReviewSuccess(try cursorReviewEncode(object))])
        let model = makeModel(probe)
        admit(model, cursorReviewSelection())
        await model.preview()
        XCTAssertNotNil(model.reviewedPreview, "The same two-source envelope must calibrate before its impossible byte total.")
        await model.preview()
        assertRefusal(model)
        await assertCommandCount(probe, 2)
    }

    func testDuplicateDispositionAdmissionControlRejectsUniqueArchiveWithoutPriorAlias() async throws {
        let healthy = try cursorReviewResponseData()
        var object = try cursorReviewResponseObject()
        var preview = object["preview"] as! [String: Any]
        var items = preview["items"] as! [[String: Any]]
        XCTAssertNotEqual(items[0]["archive_id"] as? String, items[1]["archive_id"] as? String)
        items[1]["disposition"] = "duplicate"
        preview["items"] = items
        object["preview"] = preview
        mutateSummary(&object) { $0["creates"] = 1; $0["duplicates"] = 1 }
        // Category totals, indices, losses and hashes remain otherwise valid.
        // No collision or duplicate acceptance by actual Cursor is claimed:
        // selected distinct source paths ordinarily derive distinct IDs.
        let probe = CursorReviewCommandProbe(results: [cursorReviewSuccess(healthy), cursorReviewSuccess(try cursorReviewEncode(object))])
        let model = makeModel(probe)
        admit(model, cursorReviewSelection())
        await model.preview()
        XCTAssertNotNil(model.reviewedPreview)
        await model.preview()
        assertRefusal(model)
        await assertCommandCount(probe, 2)
    }

    func testCoreAliasGroupContractAdmitsIdenticalAliasesAndRewrittenConflicts() async throws {
        let cases: [(kinds: [String], dispositions: [String], sameHash: Bool, conflicts: [Int: String])] = [
            (["conversation", "conversation", "conversation"], ["create", "duplicate", "duplicate"], true, [:]),
            (["conversation", "conversation"], ["already_present", "duplicate"], true, [:]),
            (["conversation", "conversation", "conversation"], ["conflict", "conflict", "conflict"], false,
             [0: "identity_content", 1: "identity_content", 2: "identity_content"])
        ]
        for fixture in cases {
            // Synthetic Go core-contract calibration, not a claim that normal
            // distinct Cursor paths collide or that any real export was read.
            let response = try cursorReviewAliasResponseData(kinds: fixture.kinds,
                dispositions: fixture.dispositions, sameHash: fixture.sameHash, conflicts: fixture.conflicts)
            let probe = CursorReviewCommandProbe(results: [cursorReviewSuccess(response)])
            let model = makeModel(probe)
            admit(model, cursorReviewAliasSelection(kinds: fixture.kinds))
            await model.preview()
            let reviewed = try XCTUnwrap(model.reviewedPreview)
            XCTAssertEqual(reviewed.envelope.preview.items.map(\.disposition), fixture.dispositions)
            XCTAssertEqual(Set(reviewed.envelope.preview.items.map(\.archiveID)).count, 1)
            XCTAssertEqual(Set(reviewed.envelope.preview.items.map(\.destination)).count, 1)
            XCTAssertEqual(Set(reviewed.envelope.preview.items.map(\.contentSHA256)).count,
                fixture.sameHash ? 1 : fixture.kinds.count)
            XCTAssertEqual(reviewed.conflictBlocked, !fixture.conflicts.isEmpty)
            XCTAssertNil(model.error)
            await assertCommandCount(probe, 1)
        }
    }

    func testCoreAliasGroupAdmissionControlRejectsUnqualifiedOrMixedDuplicates() async throws {
        let cases: [(name: String, kinds: [String], dispositions: [String], sharedIdentity: Bool, sameHash: Bool, lastHashDiffers: Bool, conflicts: [Int: String])] = [
            ("unique duplicate", ["conversation", "conversation"], ["create", "duplicate"], false, true, false, [:]),
            ("first duplicate", ["conversation", "conversation"], ["duplicate", "create"], true, true, false, [:]),
            ("different hash", ["conversation", "conversation"], ["create", "duplicate"], true, false, false, [:]),
            ("different kind", ["conversation", "rule"], ["create", "duplicate"], true, true, false, [:]),
            ("earlier conflict", ["conversation", "conversation"], ["conflict", "duplicate"], true, true, false,
             [0: "foreign_destination"]),
            ("later conflict rewrites all aliases", ["conversation", "conversation", "conversation"],
             ["create", "duplicate", "conflict"], true, true, true, [2: "identity_content"])
        ]
        for fixture in cases {
            let healthy = try cursorReviewResponseData(kinds: fixture.kinds)
            let contrary = try cursorReviewAliasResponseData(kinds: fixture.kinds,
                dispositions: fixture.dispositions, sharedIdentity: fixture.sharedIdentity,
                sameHash: fixture.sameHash, lastHashDiffers: fixture.lastHashDiffers, conflicts: fixture.conflicts)
            let probe = CursorReviewCommandProbe(results: [cursorReviewSuccess(healthy), cursorReviewSuccess(contrary)])
            let model = makeModel(probe)
            admit(model, cursorReviewAliasSelection(kinds: fixture.kinds))
            await model.preview()
            XCTAssertNotNil(model.reviewedPreview, "Ordinary healthy calibration must be delivered before \(fixture.name).")
            await model.preview()
            assertRefusal(model)
            await assertCommandCount(probe, 2)
        }
    }

    func testMalformedJSONTypesDuplicateKeysAndTrailingFramesReturnNoPartialCache() async throws {
        let healthy = try cursorReviewResponseData()
        let raw = try XCTUnwrap(String(data: healthy, encoding: .utf8))
        let malformed = [
            Data([0xff, 0xfe]), Data("{".utf8), healthy + healthy,
            Data(raw.replacingOccurrences(of: "\"schema_version\":1", with: "\"schema_version\":1,\"schema_version\":1").utf8),
            Data(raw.replacingOccurrences(of: "\"schema_version\":1", with: "\"schema_version\":true").utf8),
            Data(raw.replacingOccurrences(of: "\"mode\":\"read_only\"", with: "\"mode\":null").utf8)
        ]
        for frame in malformed {
            let probe = CursorReviewCommandProbe(results: [cursorReviewSuccess(healthy), cursorReviewSuccess(frame)])
            let model = makeModel(probe)
            admit(model, cursorReviewSelection())
            await model.preview()
            XCTAssertNotNil(model.reviewedPreview)
            await model.preview()
            assertRefusal(model)
        }
    }

    func testMaximum256MetadataEnvelopeAndExactEncodedCeiling() async throws {
        let kinds = Array(repeating: "conversation", count: 256)
        let compact = try cursorReviewResponseData(kinds: kinds)
        let limit = 2 * 1024 * 1024
        XCTAssertLessThan(compact.count, limit)
        let sources = (0..<256).map { CursorImportReviewSource(kind: "chat_markdown", path: "exports/\($0).md") }
        let selection = cursorReviewSelection(sources: sources)
        let exact = compact + Data(repeating: 32, count: limit - compact.count)
        let admitted = try CursorImportReviewModel.decodePreview(exact, selection: selection)
        XCTAssertEqual(admitted.preview.items.count, 256)
        XCTAssertEqual(admitted.preview.summary.sources, 256)
        XCTAssertThrowsError(try CursorImportReviewModel.decodePreview(exact + Data([32]), selection: selection), "Only the encoded byte limit changes; JSON semantics remain identical.")
        let probe = CursorReviewCommandProbe(results: [cursorReviewSuccess(exact), cursorReviewSuccess(exact + Data([32]))])
        let model = makeModel(probe)
        admit(model, selection)
        await model.preview()
        XCTAssertEqual(model.reviewedPreview?.envelope.preview.items.count, 256)
        await model.preview()
        assertRefusal(model)
    }

    func testFailedTransportAndSetupRequiredNeverParsePrivateDiagnosticsOrDispatchWrite() async throws {
        let healthy = cursorReviewSuccess(try cursorReviewResponseData())
        let failures: [CursorImportReviewTransport.Result] = [
            .init(ok: false, output: Data("synthetic-private-output".utf8), exitCode: 1),
            .init(ok: false, output: Data("archive_setup_required".utf8), exitCode: 1),
            .init(ok: false, output: Data("synthetic-private-output".utf8), exitCode: -1, failure: .launch),
            .init(ok: false, output: Data("synthetic-private-output".utf8), exitCode: -1, failure: .timeout),
            .init(ok: false, output: Data("synthetic-private-output".utf8), exitCode: -1, failure: .outputLimit)
        ]
        for failure in failures {
            let probe = CursorReviewCommandProbe(results: [healthy, failure])
            let model = makeModel(probe)
            admit(model, cursorReviewSelection())
            await model.preview()
            XCTAssertNotNil(model.reviewedPreview)
            await model.preview()
            assertRefusal(model)
            XCTAssertFalse(model.error?.contains("synthetic-private") ?? false)
            XCTAssertFalse(model.error?.contains("archive_setup_required") ?? false, "Unstructured output is not an authenticated backend failure frame.")
            let commands = await probe.snapshot()
            XCTAssertEqual(commands.count, 2)
            XCTAssertTrue(commands.allSatisfy { $0.arguments == ["import", "--preview-cursor", "-", "--json"] })
        }
    }

    func testEpochOmissionControlHeldPreviewCannotPublishAfterExactDraftRoundTrip() async throws {
        let probe = CursorReviewCommandProbe(results: [cursorReviewSuccess(try cursorReviewResponseData())], holdAt: 1)
        let model = makeModel(probe)
        let original = cursorReviewSelection()
        admit(model, original)
        let task = Task { await model.preview() }
        guard await waitForHeld(probe) else { task.cancel(); await probe.release(); await task.value; return }
        admit(model, cursorReviewSelection(project: "temporary-project"))
        admit(model, original)
        XCTAssertEqual(model.selection, original)
        XCTAssertFalse(task.isCancelled, "Only epoch admission can reject this otherwise identical original request completion.")
        await probe.release()
        await task.value
        XCTAssertNil(model.reviewedPreview)
        XCTAssertFalse(model.loading)
        await assertNoProbeTimeout(probe)
    }

    func testHeldOldResponseCannotPublishOrClearAYoungerSuccessfulPreview() async throws {
        let probe = CursorReviewCommandProbe(results: [cursorReviewSuccess(try cursorReviewResponseData()), cursorReviewSuccess(try cursorReviewResponseData(digestCharacter: "e"))], holdAt: 1)
        let model = makeModel(probe)
        admit(model, cursorReviewSelection())
        let old = Task { await model.preview() }
        guard await waitForHeld(probe) else { old.cancel(); await probe.release(); await old.value; return }
        admit(model, cursorReviewSelection(project: "younger-project"))
        await model.preview()
        let younger = try XCTUnwrap(model.reviewedPreview)
        await probe.release()
        await old.value
        XCTAssertEqual(model.reviewedPreview?.requestBytes, younger.requestBytes)
        XCTAssertEqual(model.reviewedPreview?.envelope.reviewDigest, String(repeating: "e", count: 64))
        XCTAssertFalse(model.loading)
        XCTAssertNil(model.error)
        await assertNoProbeTimeout(probe)
    }

    func testCloseAndUnreviewInvalidateHeldPreviewWithoutImplicitRetry() async throws {
        for close in [true, false] {
            let probe = CursorReviewCommandProbe(results: [cursorReviewSuccess(try cursorReviewResponseData())], holdAt: 1)
            let model = makeModel(probe)
            admit(model, cursorReviewSelection())
            let task = Task { await model.preview() }
            guard await waitForHeld(probe) else { task.cancel(); await probe.release(); await task.value; return }
            if close { model.cancel() } else { model.setAssociationReviewed(false) }
            await probe.release()
            await task.value
            XCTAssertNil(model.reviewedPreview)
            XCTAssertFalse(model.loading)
            await assertCommandCount(probe, 1)
            await assertNoProbeTimeout(probe)
        }
    }

    func testCallerCancellationClearsCurrentPreviewLoadingAndCache() async throws {
        let probe = CursorReviewCommandProbe(results: [cursorReviewSuccess(try cursorReviewResponseData())], holdAt: 1)
        let model = makeModel(probe)
        admit(model, cursorReviewSelection())
        let task = Task { await model.preview() }
        guard await waitForHeld(probe) else { task.cancel(); await probe.release(); await task.value; return }
        task.cancel()
        await probe.release()
        await task.value
        XCTAssertNil(model.reviewedPreview)
        XCTAssertFalse(model.loading)
        XCTAssertNotNil(model.error, "Current caller cancellation requires cleanup even if its receiver ignores cancellation.")
        await assertNoProbeTimeout(probe)
    }

    func testDocumentEscapesMetadataIsInertAndClippingDoesNotRewriteDeclaredLosses() throws {
        let selection = cursorReviewSelection(sourceRoot: "/synthetic/source\u{202e}\nhttps://example.invalid",
            sources: [CursorImportReviewSource(kind: "chat_markdown", path: String(repeating: "🧭e\u{0301}", count: 1000) + ".md")])
        let plain = CursorImportReviewDocument(selection: selection)
        XCTAssertTrue(plain.bounded)
        XCTAssertLessThanOrEqual(plain.text.string.utf8.count, CursorImportReviewDocument.byteLimit)
        XCTAssertTrue(plain.text.string.contains("\\u{202e}"))
        XCTAssertFalse(plain.text.string.unicodeScalars.contains { $0.value == 0x202e })
        XCTAssertFalse(plain.text.string.contains("source\u{202e}"))
        assertNoLinks(plain.text)
        let ordinary = cursorReviewSelection()
        let preview = try CursorImportReviewModel.decodePreview(cursorReviewResponseData(), selection: ordinary)
        let document = CursorImportReviewDocument(selection: ordinary, preview: preview)
        XCTAssertTrue(document.text.string.contains("Declared loss"))
        XCTAssertTrue(document.text.string.contains("unknown"))
        XCTAssertTrue(document.text.string.contains("inactive"))
        XCTAssertTrue(document.text.string.contains("not a fidelity certificate") || document.text.string.contains("unqualified"))
        assertNoLinks(document.text)
    }

    func testDocumentDirectionalAndC1ControlMetadataMustEscapeNotRenderLive() throws {
        let ordinary = CursorImportReviewDocument(selection: cursorReviewSelection(sourceRoot: "/synthetic/plain-source"))
        XCTAssertTrue(ordinary.text.string.contains("/synthetic/plain-source"))
        assertNoLinks(ordinary.text)
        for value in [UInt32(0x200e), 0x200f, 0x061c, 0x009b] {
            let scalar = try XCTUnwrap(UnicodeScalar(value))
            let selection = cursorReviewSelection(sourceRoot: "/synthetic/" + String(scalar) + "source")
            let document = CursorImportReviewDocument(selection: selection)
            XCTAssertTrue(document.text.string.contains("\\u{\(String(value, radix: 16))}"), "Control metadata must be explicit inert notation.")
            XCTAssertFalse(document.text.string.unicodeScalars.contains { $0.value == value }, "A direction or C1 control must not remain a live document glyph.")
            assertNoLinks(document.text)
            XCTAssertFalse(document.bounded, "Escaping these short metadata values is not clipping or a stored-fidelity change.")
        }
    }

    func testAdditionalPositiveAliasGroupsAllowSameHashConflictsAndNonadjacentDuplicate() async throws {
        let pairKinds = ["conversation", "conversation"]
        for reason in ["foreign_destination", "identity_content"] {
            let response = try cursorReviewAliasResponseData(kinds: pairKinds,
                dispositions: ["conflict", "conflict"], conflicts: [0: reason, 1: reason])
            let probe = CursorReviewCommandProbe(results: [cursorReviewSuccess(response)])
            let model = makeModel(probe)
            admit(model, cursorReviewAliasSelection(kinds: pairKinds))
            await model.preview()
            let reviewed = try XCTUnwrap(model.reviewedPreview, "Same-hash all-conflict aliases are valid core observations.")
            XCTAssertEqual(reviewed.envelope.preview.summary.conflicts, 2)
            XCTAssertEqual(reviewed.envelope.preview.items.map(\.conflict), [reason, reason])
            XCTAssertEqual(Set(reviewed.envelope.preview.items.map(\.contentSHA256)).count, 1)
            XCTAssertNil(model.error)
            await assertCommandCount(probe, 1)
        }
        let kinds = ["conversation", "conversation", "conversation"]
        let response = try cursorReviewAliasResponseData(kinds: kinds,
            dispositions: ["create", "create", "duplicate"], sharedIdentity: false, sameHash: false)
        var object = try XCTUnwrap(JSONSerialization.jsonObject(with: response) as? [String: Any])
        var preview = try XCTUnwrap(object["preview"] as? [String: Any])
        var items = try XCTUnwrap(preview["items"] as? [[String: Any]])
        for field in ["archive_id", "destination", "content_sha256"] { items[2][field] = items[0][field] }
        preview["items"] = items
        object["preview"] = preview
        let probe = CursorReviewCommandProbe(results: [cursorReviewSuccess(try cursorReviewEncode(object))])
        let model = makeModel(probe)
        admit(model, cursorReviewAliasSelection(kinds: kinds))
        await model.preview()
        let admitted = try XCTUnwrap(model.reviewedPreview).envelope.preview
        XCTAssertEqual(admitted.items.map(\.disposition), ["create", "create", "duplicate"])
        XCTAssertEqual(admitted.items[0].archiveID, admitted.items[2].archiveID)
        XCTAssertNotEqual(admitted.items[0].archiveID, admitted.items[1].archiveID)
        XCTAssertEqual(admitted.summary.creates, 2)
        XCTAssertEqual(admitted.summary.duplicates, 1)
        XCTAssertNil(model.error)
        await assertCommandCount(probe, 1)
    }

    func testMountedSheetRendersOneReadonlyDocumentAndLaunchesNothingOnAppearance() async throws {
        let foreground = try CursorReviewForegroundObservation()
        defer { foreground.finish() }
        let probe = CursorReviewCommandProbe(results: [cursorReviewSuccess(try cursorReviewResponseData(conflict: "foreign_destination"))])
        let model = makeModel(probe)
        admit(model, cursorReviewSelection())
        await model.preview()
        let hosted = NSHostingView(rootView: CursorImportReviewSheet(model: model, close: {})
            .environment(\.accessibilityEnabled, true))
        let window = CursorReviewOffscreenWindow(contentRect: NSRect(x: -10000, y: -10000, width: 820, height: 720),
                                                styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = hosted
        window.initialFirstResponder = nil
        defer { window.orderOut(nil); window.contentView = nil; window.close(); model.cancel() }
        window.setIsVisible(true)
        window.makeFirstResponder(nil)
        settle(hosted)
        let readers = allViews(NSTextView.self, in: hosted).filter { $0.enclosingScrollView != nil }
        XCTAssertEqual(readers.count, 1, "The selected list and result are one document, not hundreds of composed row views.")
        let reader = try XCTUnwrap(readers.first)
        XCTAssertTrue(reader.isSelectable)
        XCTAssertFalse(reader.isEditable)
        XCTAssertTrue(reader.string.contains("proposal is blocked"))
        XCTAssertTrue(reader.string.contains("inactive"))
        XCTAssertTrue(reader.string.contains("not zipped to proposal indices"))
        assertNoLinks(reader.attributedString())
        await assertCommandCount(probe, 1)
        _ = try accessibilityNode("cursor-review.preview", in: hosted)
        let titles = accessibilityObjects(hosted).flatMap { object in
            [publicValue(object, "accessibilityTitle") as? String,
             publicValue(object, "accessibilityLabel") as? String].compactMap { $0 }
        }
        XCTAssertFalse(titles.contains("Apply"))
        XCTAssertFalse(titles.contains("Setup"))
        XCTAssertFalse(titles.contains("Resume"))
        XCTAssertEqual(window.frame.origin.x, -10000)
        XCTAssertEqual(window.frame.origin.y, -10000)
    }

    func testMountedFieldsAcknowledgementAndPreviewDeliverOneExactRequest() async throws {
        let foreground = try CursorReviewForegroundObservation()
        defer { foreground.finish() }
        let sources: [CursorImportReviewSource] = [
            .init(kind: "project_rule", path: ".cursor/rules/a.mdc"),
            .init(kind: "chat_markdown", path: "exports/b.md")
        ]
        let probe = CursorReviewCommandProbe(results: [cursorReviewSuccess(try cursorReviewResponseData())])
        let model = makeModel(probe)
        // File panels are outside this control. Only the exact synthetic list
        // is seeded; every editable declaration and review action is delivered.
        model.setSelection(.init(sourceRoot: "", archiveRoot: "", ownerID: "", workspaceID: "", projectID: "",
                                 reviewedAssociation: false, sources: sources, privacyContext: .unknown))
        let hosted = NSHostingView(rootView: CursorImportReviewSheet(model: model, close: {})
            .environment(\.accessibilityEnabled, true))
        let window = CursorReviewOffscreenWindow(contentRect: NSRect(x: -10000, y: -10000, width: 820, height: 720),
                                                styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = hosted
        window.initialFirstResponder = nil
        defer { window.orderOut(nil); window.contentView = nil; window.close(); model.cancel() }
        window.setIsVisible(true)
        window.makeFirstResponder(nil)
        settle(hosted)
        XCTAssertNil(model.reviewedPreview)
        XCTAssertFalse(model.associationReviewed)
        await assertCommandCount(probe, 0)
        let initialPreview = try accessibilityNode("cursor-review.preview", in: hosted)
        XCTAssertFalse(accessibilityEnabled(initialPreview))
        let fields: [(String, String, KeyPath<CursorImportReviewSelection, String>)] = [
            ("Explicit source directory", "/synthetic/mounted-source", \.sourceRoot),
            ("Existing private archive directory", "/synthetic/mounted-archive", \.archiveRoot),
            ("Source owner label", "mounted-owner", \.ownerID),
            ("Workspace label", "mounted-workspace", \.workspaceID),
            ("Project association", "mounted-project", \.projectID)
        ]
        for (placeholder, value, key) in fields {
            try editField(placeholder, value: value, in: hosted)
            XCTAssertEqual(Data(model.selection[keyPath: key].utf8), Data(value.utf8),
                           "Each actual native callback must update its own production binding.")
            XCTAssertNil(model.reviewedPreview)
            XCTAssertFalse(model.associationReviewed)
            await assertCommandCount(probe, 0)
        }
        let association = try accessibilityNode("cursor-review.association", in: hosted)
        XCTAssertEqual(try XCTUnwrap(publicValue(association, "accessibilityValue") as? NSNumber).intValue, 0)
        try press(association, in: hosted)
        XCTAssertTrue(model.associationReviewed, "The mounted acknowledgement must deliver its production action.")
        let acknowledged = try accessibilityNode("cursor-review.association", in: hosted)
        XCTAssertEqual(try XCTUnwrap(publicValue(acknowledged, "accessibilityValue") as? NSNumber).intValue, 1)
        XCTAssertNil(model.reviewedPreview)
        await assertCommandCount(probe, 0)
        let preview = try accessibilityNode("cursor-review.preview", in: hosted)
        XCTAssertEqual(publicValue(preview, "accessibilityRole") as? String, "AXButton")
        try press(preview, in: hosted)
        let deadline = ContinuousClock.now + .seconds(3)
        while (model.loading || model.reviewedPreview == nil), ContinuousClock.now < deadline {
            try? await Task.sleep(for: .milliseconds(10))
        }
        XCTAssertFalse(model.loading)
        XCTAssertNil(model.error)
        let reviewed = try XCTUnwrap(model.reviewedPreview, "The mounted Preview must actually reach its receiving runner.")
        let commands = await probe.snapshot()
        XCTAssertEqual(commands.count, 1)
        let received = try XCTUnwrap(commands.first)
        XCTAssertEqual(received.arguments, ["import", "--preview-cursor", "-", "--json"])
        let expected = CursorImportReviewSelection(sourceRoot: "/synthetic/mounted-source", archiveRoot: "/synthetic/mounted-archive",
            ownerID: "mounted-owner", workspaceID: "mounted-workspace", projectID: "mounted-project",
            reviewedAssociation: true, sources: sources, privacyContext: .unknown)
        let request = CursorImportReviewRequest(format: "commandem.cursor-import-preview-request", schemaVersion: 1,
            sourceRoot: expected.sourceRoot, archiveRoot: expected.archiveRoot, ownerID: expected.ownerID,
            workspaceID: expected.workspaceID, projectID: expected.projectID, reviewed: true, sources: sources)
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys, .withoutEscapingSlashes]
        let expectedBytes = try encoder.encode(request)
        XCTAssertEqual(received.input, expectedBytes, "The real mounted declarations must arrive as one exact immutable stdin request.")
        XCTAssertEqual(reviewed.requestBytes, expectedBytes)
        XCTAssertEqual(reviewed.request, request)
        XCTAssertEqual(reviewed.capturedSelection, expected)
        let object = try XCTUnwrap(JSONSerialization.jsonObject(with: received.input) as? [String: Any])
        XCTAssertEqual(Set(object.keys), Set(["format", "schema_version", "source_root", "archive_root", "owner_id", "workspace_id", "project_id", "reviewed", "sources"]))
        XCTAssertNil(object["privacy"])
        XCTAssertNil(object["apply"])
        settle(hosted)
        let readers = allViews(NSTextView.self, in: hosted).filter { $0.enclosingScrollView != nil }
        XCTAssertEqual(readers.count, 1)
        let reader = try XCTUnwrap(readers.first)
        XCTAssertTrue(reader.isSelectable)
        XCTAssertFalse(reader.isEditable)
        XCTAssertTrue(reader.string.contains("Read-only Cursor import preview"))
        XCTAssertTrue(reader.string.contains("Go-observed proposal"))
        XCTAssertTrue(reader.string.contains("rules stay inactive"))
        assertNoLinks(reader.attributedString())
        await assertCommandCount(probe, 1)
        XCTAssertEqual(window.frame.origin.x, -10000)
        XCTAssertEqual(window.frame.origin.y, -10000)
    }

    func testRetainedPixelsControlShowsActualInertProposalAndScrolledConflict() throws {
        // One pure Content window is owned by this XCTest. It never enters
        // CommandemApp.init, reads standard preferences, opens a source file,
        // starts a CLI, or observes an owner application's windows.
        let foreground = try CursorReviewForegroundObservation()
        defer { foreground.finish() }
        let selection = cursorReviewSelection(sources: [
            .init(kind: "project_rule", path: ".cursor/rules/a.mdc"),
            .init(kind: "chat_markdown", path: "exports/b.md"),
            .init(kind: "project_rule", path: ".cursor/rules/c.mdc"),
            .init(kind: "chat_markdown", path: "exports/d.md")
        ])
        let envelope = try CursorImportReviewModel.decodePreview(
            cursorReviewResponseData(kinds: ["conversation", "conversation", "rule", "rule"], conflict: "foreign_destination"),
            selection: selection)
        let request = try CursorImportReviewModel.makeRequest(for: selection)
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys, .withoutEscapingSlashes]
        let reviewed = CursorImportReviewedPreview(capturedSelection: selection, request: request,
            requestBytes: try encoder.encode(request), envelope: envelope)
        var actions = 0
        let size = NSSize(width: 820, height: 720)
        let content = CursorImportReviewContent(selection: selection, reviewedPreview: reviewed,
            loading: false, error: nil, connected: true, change: { _ in actions += 1 },
            acknowledge: { _ in actions += 1 }, chooseSourceRoot: { actions += 1 },
            chooseArchiveRoot: { actions += 1 }, chooseFiles: { actions += 1 },
            preview: { actions += 1 }, close: { actions += 1 })
            .frame(width: size.width, height: size.height)
            .background(Color(nsColor: .windowBackgroundColor))
        let hosted = NSHostingView(rootView: content)
        hosted.frame = NSRect(origin: .zero, size: size)
        let window = CursorReviewOffscreenWindow(contentRect: NSRect(x: -10000, y: -10000, width: size.width, height: size.height),
                                                styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = hosted
        window.initialFirstResponder = nil
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        window.setIsVisible(true)
        window.makeFirstResponder(nil)
        RunLoop.current.run(until: Date().addingTimeInterval(0.8))
        window.makeFirstResponder(nil)
        hosted.layoutSubtreeIfNeeded()
        let readers = allViews(NSTextView.self, in: hosted).filter { $0.enclosingScrollView != nil }
        XCTAssertEqual(readers.count, 1)
        let reader = try XCTUnwrap(readers.first)
        XCTAssertFalse(reader.isEditable)
        XCTAssertTrue(reader.isSelectable)
        XCTAssertTrue(reader.string.contains("unqualified"))
        XCTAssertTrue(reader.string.contains("rules stay inactive"))
        XCTAssertTrue(reader.string.contains("proposal is blocked"))
        XCTAssertTrue(reader.string.contains("not zipped to proposal indices"))
        assertNoLinks(reader.attributedString())
        XCTAssertEqual(actions, 0)
        XCTAssertEqual(window.frame.origin.x, -10000)
        XCTAssertEqual(window.frame.origin.y, -10000)

        func pixels() throws -> Data {
            let bitmap = try XCTUnwrap(hosted.bitmapImageRepForCachingDisplay(in: hosted.bounds))
            hosted.cacheDisplay(in: hosted.bounds, to: bitmap)
            let png = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
            XCTAssertGreaterThan(png.count, 5000, "A blank or uniform viewport cannot qualify the document.")
            return png
        }
        var exportDirectory: URL?
        if let selected = ProcessInfo.processInfo.environment["COMMANDEM_CURSOR_REVIEW_TEST_PIXELS"] {
            guard selected.hasPrefix("/"), (selected as NSString).standardizingPath == selected else {
                throw CocoaError(.fileWriteInvalidFileName)
            }
            let directory = URL(fileURLWithPath: selected, isDirectory: true)
            let values = try directory.resourceValues(forKeys: [.isDirectoryKey, .isSymbolicLinkKey])
            let attributes = try FileManager.default.attributesOfItem(atPath: directory.path)
            let permissions = try XCTUnwrap(attributes[.posixPermissions] as? NSNumber).intValue
            guard values.isDirectory == true, values.isSymbolicLink != true, permissions & 0o077 == 0 else {
                throw CocoaError(.fileWriteNoPermission)
            }
            exportDirectory = directory
        }
        func export(_ data: Data, name: String) throws {
            guard let exportDirectory else { return }
            let output = exportDirectory.appendingPathComponent(name)
            guard !FileManager.default.fileExists(atPath: output.path) else { throw CocoaError(.fileWriteFileExists) }
            try data.write(to: output, options: .atomic)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: output.path)
            XCTAssertEqual(try Data(contentsOf: output), data)
        }
        let initialPNG = try pixels()
        try export(initialPNG, name: "64-cursor-preview-review.png")

        let scroll = try XCTUnwrap(reader.enclosingScrollView)
        let initialOrigin = scroll.contentView.bounds.origin
        let conflictRange = (reader.string as NSString).range(of: "Conflict: foreign_destination")
        XCTAssertNotEqual(conflictRange.location, NSNotFound)
        guard conflictRange.location != NSNotFound else { return }
        reader.scrollRangeToVisible(conflictRange)
        RunLoop.current.run(until: Date().addingTimeInterval(0.2))
        hosted.layoutSubtreeIfNeeded()
        scroll.reflectScrolledClipView(scroll.contentView)
        XCTAssertGreaterThan(scroll.contentView.bounds.origin.y, initialOrigin.y,
            "The native document clip must move to the below-fold per-item conflict evidence.")
        let layout = try XCTUnwrap(reader.layoutManager)
        let container = try XCTUnwrap(reader.textContainer)
        layout.ensureLayout(for: container)
        let glyphs = layout.glyphRange(forCharacterRange: conflictRange, actualCharacterRange: nil)
        let rect = layout.boundingRect(forGlyphRange: glyphs, in: container)
            .offsetBy(dx: reader.textContainerOrigin.x, dy: reader.textContainerOrigin.y)
        XCTAssertGreaterThan(rect.height, 0)
        XCTAssertTrue(rect.intersects(scroll.documentVisibleRect), "The actual conflict glyphs must intersect the native visible document bounds.")
        let scrolledPNG = try pixels()
        XCTAssertNotEqual(scrolledPNG, initialPNG)
        XCTAssertEqual(actions, 0, "Scrolling and bitmap capture never dispatch a command or resolve a conflict.")
        try export(scrolledPNG, name: "64-cursor-preview-review-scrolled.png")
    }

    /// Poll for the rendered bitmap to actually stop changing, instead of a
    /// fixed 0.15s guess. The SwiftUI re-render each call site here waits on
    /// (an editField's delegate callback, or an AX press) lands on the main
    /// run loop asynchronously relative to this call; under heavy host load
    /// that re-render can still be in flight once a fixed duration elapses,
    /// while on a quiet host the fixed duration was pure dead time that only
    /// widened this test's exposure window to unrelated ambient interference
    /// (see CursorReviewForegroundObservation, which watches system-wide
    /// foreground-app identity for the whole test's real duration). Caps
    /// generously so a genuinely wedged render still fails instead of
    /// hanging.
    /// `floor` guards a race pure stability cannot see on its own: if the
    /// re-render this call is waiting on has not been scheduled on the main
    /// run loop YET, the first poll or two reads the OLD, already-settled
    /// bitmap as "unchanged" -- indistinguishable, from in here, from
    /// "already caught up". Requiring at least the original nominal
    /// duration to elapse before stability can end the wait gives the
    /// re-render a real floor to have STARTED in (the AppKitTranscriptView
    /// settle() helper hit exactly this, confirmed in a combined-file run:
    /// a sibling test's identity-change hop was read as already-settled
    /// before it had even been dispatched).
    private func settle(_ host: NSView, timeout: TimeInterval = 5.0, floor: TimeInterval = 0.15) {
        host.layoutSubtreeIfNeeded()
        let start = Date()
        let deadline = start.addingTimeInterval(timeout)
        var last: Data?
        var stableTicks = 0
        var finalBitmap: NSBitmapImageRep?
        while Date() < deadline {
            RunLoop.main.run(until: Date().addingTimeInterval(0.05))
            host.layoutSubtreeIfNeeded()
            guard let bitmap = host.bitmapImageRepForCachingDisplay(in: host.bounds) else {
                XCTFail("INVALID_CURSOR_UI_INSTRUMENT: owned bitmap unavailable")
                return
            }
            host.cacheDisplay(in: host.bounds, to: bitmap)
            finalBitmap = bitmap
            let current = bitmap.bitmapData.map { Data(bytes: $0, count: bitmap.bytesPerRow * bitmap.pixelsHigh) }
            if current == last {
                stableTicks += 1
                if stableTicks >= 2, Date().timeIntervalSince(start) >= floor { break }
            } else {
                stableTicks = 0
            }
            last = current
        }
        guard let bitmap = finalBitmap else {
            XCTFail("INVALID_CURSOR_UI_INSTRUMENT: owned bitmap unavailable")
            return
        }
        XCTAssertGreaterThan(bitmap.pixelsWide, 0)
        XCTAssertGreaterThan(bitmap.pixelsHigh, 0)
    }

    private func editField(_ placeholder: String, value: String, in host: NSView) throws {
        let matches = allViews(NSTextField.self, in: host).filter {
            $0.isEditable && $0.placeholderString == placeholder
        }
        XCTAssertEqual(matches.count, 1, "Each mounted input must be uniquely observed before editing.")
        guard matches.count == 1 else { throw CocoaError(.featureUnsupported) }
        let field = try XCTUnwrap(matches.first)
        let delegate = try XCTUnwrap(field.delegate, "The real editable field must have its production delegate.")
        field.stringValue = value
        delegate.controlTextDidChange?(Notification(name: NSControl.textDidChangeNotification, object: field))
        settle(host)
    }

    private func publicValue(_ object: NSObject, _ method: String) -> Any? {
        let selector = NSSelectorFromString(method)
        guard object.responds(to: selector) else { return nil }
        // These callers name only public zero-argument object-returning getters.
        return object.perform(selector)?.takeUnretainedValue()
    }

    private func accessibilityObjects(_ host: NSView) -> [NSObject] {
        var queue: [Any] = [host], seen = Set<ObjectIdentifier>(), result: [NSObject] = []
        while !queue.isEmpty, seen.count < 1000 {
            guard let object = queue.removeFirst() as? NSObject,
                  seen.insert(ObjectIdentifier(object)).inserted else { continue }
            result.append(object)
            if let ax = object as? any NSAccessibilityProtocol {
                queue += ax.accessibilityChildren() ?? []
                queue += ax.accessibilityContents() ?? []
            } else { queue += (object as AnyObject).accessibilityChildren?() ?? [] }
            queue += object.accessibilityAttributeValue(.children) as? [Any] ?? []
            if let view = object as? NSView { queue += view.subviews }
        }
        XCTAssertLessThan(seen.count, 1000, "INVALID_CURSOR_UI_INSTRUMENT: bounded own-host AX walk reached its cap")
        return result
    }

    private func accessibilityNode(_ identifier: String, in host: NSView) throws -> NSObject {
        let matches = accessibilityObjects(host).filter {
            publicValue($0, "accessibilityIdentifier") as? String == identifier
        }
        XCTAssertEqual(matches.count, 1, "The exact mounted accessibility identifier must exist uniquely.")
        guard matches.count == 1 else { throw CocoaError(.featureUnsupported) }
        return try XCTUnwrap(matches.first)
    }

    private func accessibilityEnabled(_ object: NSObject) -> Bool {
        let dynamic: AnyObject = object
        guard let enabled = dynamic.isAccessibilityEnabled?() else {
            XCTFail("INVALID_CURSOR_UI_INSTRUMENT: enabled getter unavailable")
            return false
        }
        return enabled
    }

    private func press(_ object: NSObject, in host: NSView) throws {
        let dynamic: AnyObject = object
        guard accessibilityEnabled(object),
              dynamic.isAccessibilitySelectorAllowed?(NSSelectorFromString("accessibilityPerformPress")) == true else {
            XCTFail("INVALID_CURSOR_UI_INSTRUMENT: explicit control press is unavailable or disabled")
            throw CocoaError(.featureUnsupported)
        }
        guard dynamic.accessibilityPerformPress?() == true else {
            XCTFail("INVALID_CURSOR_UI_INSTRUMENT: explicit control press was not delivered")
            throw CocoaError(.featureUnsupported)
        }
        settle(host)
    }

    private func makeModel(_ probe: CursorReviewCommandProbe) -> CursorImportReviewModel {
        CursorImportReviewModel(commandemPath: "/synthetic/pinned-commandem", runner: { arguments, input in
            await probe.run(arguments: arguments, input: input)
        })
    }

    private func admit(_ model: CursorImportReviewModel, _ selection: CursorImportReviewSelection) {
        model.setSelection(selection)
        model.setAssociationReviewed(true)
    }

    private func assertCommandCount(_ probe: CursorReviewCommandProbe, _ expected: Int,
                                    file: StaticString = #filePath, line: UInt = #line) async {
        let count = await probe.count()
        XCTAssertEqual(count, expected, file: file, line: line)
    }

    private func assertNoProbeTimeout(_ probe: CursorReviewCommandProbe,
                                      file: StaticString = #filePath, line: UInt = #line) async {
        let timedOut = await probe.didTimeout()
        XCTAssertFalse(timedOut, "Explicit fixture delivery/release must occur before its emergency deadline", file: file, line: line)
    }

    private func assertRefusal(_ model: CursorImportReviewModel, file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertNil(model.reviewedPreview, file: file, line: line)
        XCTAssertFalse(model.loading, file: file, line: line)
        XCTAssertNotNil(model.error, file: file, line: line)
    }

    private func waitForHeld(_ probe: CursorReviewCommandProbe, file: StaticString = #filePath, line: UInt = #line) async -> Bool {
        let deadline = ContinuousClock.now + .seconds(3)
        while ContinuousClock.now < deadline {
            if await probe.isHeld() { return true }
            try? await Task.sleep(for: .milliseconds(10))
        }
        await probe.release()
        XCTFail("Expected synthetic request did not reach its bounded held-completion probe", file: file, line: line)
        return false
    }

    private func assertNoLinks(_ text: NSAttributedString, file: StaticString = #filePath, line: UInt = #line) {
        text.enumerateAttributes(in: NSRange(location: 0, length: text.length)) { attributes, _, _ in
            XCTAssertNil(attributes[.link], file: file, line: line)
            XCTAssertNil(attributes[.attachment], file: file, line: line)
        }
    }

    private func allViews<T: NSView>(_ type: T.Type, in root: NSView) -> [T] {
        var result: [T] = [], pending = [root]
        while let view = pending.popLast() {
            if let match = view as? T { result.append(match) }
            pending += view.subviews
        }
        return result
    }
}

private final class CursorReviewOffscreenWindow: NSWindow {
    override var canBecomeKey: Bool { false }
    override var canBecomeMain: Bool { false }
    override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
        NSRect(origin: NSPoint(x: -10000, y: -10000), size: frameRect.size)
    }
}

@MainActor
private final class CursorReviewForegroundObservation {
    private let foregroundPID: Int32
    private var changedForeground = false
    private var becameKey = false
    private var activated: NSObjectProtocol?
    private var keyed: NSObjectProtocol?

    init() throws {
        _ = NSApplication.shared
        // Settle any already-in-flight foreground transition before
        // latching the baseline, mirroring finish()'s own drain below.
        // Capturing a baseline mid-transition would make this observation
        // see a "change" the instant that transition completes, even
        // though nothing this test does caused it.
        let settleDeadline = Date().addingTimeInterval(1.0)
        var lastSeen = NSWorkspace.shared.frontmostApplication?.processIdentifier
        var stableTicks = 0
        while Date() < settleDeadline {
            RunLoop.main.run(until: Date().addingTimeInterval(0.02))
            let current = NSWorkspace.shared.frontmostApplication?.processIdentifier
            if current == lastSeen {
                stableTicks += 1
                if stableTicks >= 2 { break }
            } else {
                stableTicks = 0
            }
            lastSeen = current
        }
        foregroundPID = try XCTUnwrap(lastSeen)
        guard foregroundPID != ProcessInfo.processInfo.processIdentifier,
              NSApp.activationPolicy() == .prohibited, !NSApp.isActive, NSApp.keyWindow == nil else {
            XCTFail("INVALID_CURSOR_UI_INSTRUMENT: require an already prohibited inactive keyless test process")
            throw CocoaError(.featureUnsupported)
        }
        activated = NSWorkspace.shared.notificationCenter.addObserver(forName: NSWorkspace.didActivateApplicationNotification,
            object: nil, queue: .main) { [weak self] note in
                MainActor.assumeIsolated {
                    guard let self,
                          let app = note.userInfo?[NSWorkspace.applicationUserInfoKey] as? NSRunningApplication else { return }
                    if app.processIdentifier != self.foregroundPID { self.changedForeground = true }
                }
            }
        keyed = NotificationCenter.default.addObserver(forName: NSWindow.didBecomeKeyNotification,
            object: nil, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.becameKey = true }
            }
    }

    func finish(file: StaticString = #filePath, line: UInt = #line) {
        defer {
            if let activated { NSWorkspace.shared.notificationCenter.removeObserver(activated) }
            if let keyed { NotificationCenter.default.removeObserver(keyed) }
            activated = nil
            keyed = nil
        }
        // Callers close and detach their owned window before this final drain.
        RunLoop.main.run(until: Date().addingTimeInterval(0.05))
        XCTAssertFalse(changedForeground, "The fixture must never change the foreground application.", file: file, line: line)
        XCTAssertFalse(becameKey, "No owned window may become key.", file: file, line: line)
        XCTAssertEqual(NSWorkspace.shared.frontmostApplication?.processIdentifier, foregroundPID, file: file, line: line)
        XCTAssertEqual(NSApp.activationPolicy(), .prohibited, file: file, line: line)
        XCTAssertFalse(NSApp.isActive, file: file, line: line)
        XCTAssertNil(NSApp.keyWindow, file: file, line: line)
    }
}

func cursorReviewSelection(sourceRoot: String = "/synthetic/source", archiveRoot: String = "/synthetic/private-archive",
                           owner: String = "declared-owner", workspace: String = "declared-workspace",
                           project: String = "declared-project", sources: [CursorImportReviewSource]? = nil,
                           privacy: CursorImportReviewPrivacyContext = .unknown) -> CursorImportReviewSelection {
    .init(sourceRoot: sourceRoot, archiveRoot: archiveRoot, ownerID: owner, workspaceID: workspace,
          projectID: project, reviewedAssociation: true, sources: sources ?? [
            .init(kind: "project_rule", path: ".cursor/rules/a.mdc"),
            .init(kind: "chat_markdown", path: "exports/b.md")
          ], privacyContext: privacy)
}

func cursorReviewRequestData(sources: [[String: String]]? = nil) throws -> Data {
    try cursorReviewEncode([
        "format": "commandem.cursor-import-preview-request", "schema_version": 1,
        "source_root": "/synthetic/source", "archive_root": "/synthetic/private-archive",
        "owner_id": "declared-owner", "workspace_id": "declared-workspace", "project_id": "declared-project",
        "reviewed": true, "sources": sources ?? [["kind": "project_rule", "path": ".cursor/rules/a.mdc"], ["kind": "chat_markdown", "path": "exports/b.md"]]
    ])
}

func cursorReviewResponseData(kinds: [String] = ["conversation", "rule"], conflict: String? = nil,
                              digestCharacter: Character = "a") throws -> Data {
    try cursorReviewEncode(cursorReviewResponseObject(kinds: kinds, conflict: conflict, digestCharacter: digestCharacter))
}

func cursorReviewResponseObject(kinds: [String] = ["conversation", "rule"], conflict: String? = nil,
                                digestCharacter: Character = "a") throws -> [String: Any] {
    var aggregate: [String: [String: Any]] = [:]
    var items = [[String: Any]]()
    let projectHash = String(repeating: "d", count: 64)
    for (index, kind) in kinds.enumerated() {
        let archiveID = String(format: "%064x", index + 1)
        let contentHash = String(format: "%064x", index + 1024)
        let fields = kind == "conversation"
            ? ["attachments", "order", "role", "source_ids", "timestamps", "tool_history"]
            : ["activation", "scope"]
        let losses: [[String: Any]] = fields.map { field in
            let grade = field == "activation" ? "partial" : "unknown"
            let code = kind == "conversation" ? "unverified" : "unsupported"
            return ["field": field, "grade": grade, "code": code, "count": 1]
        }
        for loss in losses {
            let key = (loss["field"] as! String) + ":" + (loss["grade"] as! String) + ":" + (loss["code"] as! String)
            var combined = aggregate[key] ?? loss
            combined["count"] = (aggregate[key]?["count"] as? Int ?? 0) + 1
            aggregate[key] = combined
        }
        var item: [String: Any] = ["index": index, "kind": kind, "archive_id": archiveID,
            "destination": "imports/external-archive/v1/\(projectHash)/\(archiveID).json",
            "content_sha256": contentHash, "disposition": index == 0 && conflict != nil ? "conflict" : "create", "losses": losses]
        if index == 0, let conflict { item["conflict"] = conflict }
        items.append(item)
    }
    return ["format": "commandem.cursor-import-preview", "schema_version": 1, "mode": "read_only",
            "review_digest": String(repeating: String(digestCharacter), count: 64),
            "qualification": ["chat_schema": "unqualified_opaque_markdown", "rule_activation": "inactive"],
            "preview": ["items": items, "summary": ["items": kinds.count, "creates": kinds.count - (conflict == nil ? 0 : 1),
                "already_present": 0, "duplicates": 0, "conflicts": conflict == nil ? 0 : 1,
                "sources": kinds.count, "source_bytes": max(1, kinds.count * 64),
                "losses": aggregate.keys.sorted().map { aggregate[$0]! }]]]
}

func cursorReviewEncode(_ object: [String: Any]) throws -> Data {
    try JSONSerialization.data(withJSONObject: object, options: [.sortedKeys, .withoutEscapingSlashes])
}

private func cursorReviewAliasSelection(kinds: [String]) -> CursorImportReviewSelection {
    cursorReviewSelection(sources: kinds.enumerated().map { index, kind in
        kind == "conversation" ? CursorImportReviewSource(kind: "chat_markdown", path: "exports/\(index).md")
            : CursorImportReviewSource(kind: "project_rule", path: ".cursor/rules/\(index).mdc")
    })
}

private enum CursorReviewAliasFixtureError: Error { case invalid }

private func cursorReviewAliasResponseData(kinds: [String], dispositions: [String],
    sharedIdentity: Bool = true, sameHash: Bool = true, lastHashDiffers: Bool = false,
    conflicts: [Int: String] = [:]) throws -> Data {
    guard !kinds.isEmpty, kinds.count == dispositions.count else { throw CursorReviewAliasFixtureError.invalid }
    var object = try cursorReviewResponseObject(kinds: kinds)
    var preview = object["preview"] as! [String: Any]
    var items = preview["items"] as! [[String: Any]]
    let first = items[0]
    for index in items.indices {
        let originalHash = items[index]["content_sha256"]
        if sharedIdentity {
            items[index]["archive_id"] = first["archive_id"]
            items[index]["destination"] = first["destination"]
        }
        if sameHash { items[index]["content_sha256"] = first["content_sha256"] }
        // The late-conflict control keeps the first create/duplicate pair
        // valid. Only the final disagreement demands Go's rewrite of all
        // earlier aliases, so a preceding-alias-only guard cannot mask it.
        if lastHashDiffers && index == items.count - 1 { items[index]["content_sha256"] = originalHash }
        items[index]["disposition"] = dispositions[index]
        if let conflict = conflicts[index] { items[index]["conflict"] = conflict }
        else { items[index].removeValue(forKey: "conflict") }
    }
    preview["items"] = items
    object["preview"] = preview
    mutateSummary(&object) { summary in
        summary["creates"] = dispositions.filter { $0 == "create" }.count
        summary["already_present"] = dispositions.filter { $0 == "already_present" }.count
        summary["duplicates"] = dispositions.filter { $0 == "duplicate" }.count
        summary["conflicts"] = dispositions.filter { $0 == "conflict" }.count
    }
    return try cursorReviewEncode(object)
}

private func cursorReviewSuccess(_ data: Data) -> CursorImportReviewTransport.Result {
    .init(ok: true, output: data, exitCode: 0)
}

private func mutateSummary(_ object: inout [String: Any], _ change: (inout [String: Any]) -> Void) {
    var preview = object["preview"] as! [String: Any]
    var summary = preview["summary"] as! [String: Any]
    change(&summary)
    preview["summary"] = summary
    object["preview"] = preview
}

private func mutateItem(_ object: inout [String: Any], _ change: (inout [String: Any]) -> Void) {
    var preview = object["preview"] as! [String: Any]
    var items = preview["items"] as! [[String: Any]]
    change(&items[0])
    preview["items"] = items
    object["preview"] = preview
}

private actor CursorReviewCommandProbe {
    struct Command: Sendable { let arguments: [String]; let input: Data }
    private let results: [CursorImportReviewTransport.Result]
    private let holdAt: Int?
    private var commands = [Command]()
    private var pending: CheckedContinuation<CursorImportReviewTransport.Result, Never>?
    private var released = false
    private var timeout = false
    private var watchdog: Task<Void, Never>?

    init(results: [CursorImportReviewTransport.Result], holdAt: Int? = nil) {
        self.results = results
        self.holdAt = holdAt
    }

    func run(arguments: [String], input: Data) async -> CursorImportReviewTransport.Result {
        commands.append(Command(arguments: arguments, input: input))
        let result = results.isEmpty ? CursorImportReviewTransport.Result(ok: false, output: Data(), exitCode: 1)
            : results[min(commands.count - 1, results.count - 1)]
        guard commands.count == holdAt, !released else { return result }
        // The bounded watchdog is diagnostic fixture admission, not a product
        // timing assertion. A missed explicit release can never strand a gate.
        watchdog = Task {
            try? await Task.sleep(for: .seconds(4))
            if !Task.isCancelled { self.expire(result) }
        }
        return await withCheckedContinuation { pending = $0 }
    }

    func isHeld() -> Bool { pending != nil }
    func count() -> Int { commands.count }
    func snapshot() -> [Command] { commands }
    func didTimeout() -> Bool { timeout }
    func release() {
        released = true
        watchdog?.cancel()
        let result = results.isEmpty ? CursorImportReviewTransport.Result(ok: false, output: Data(), exitCode: 1)
            : results[min((holdAt ?? 1) - 1, results.count - 1)]
        pending?.resume(returning: result)
        pending = nil
    }
    private func expire(_ result: CursorImportReviewTransport.Result) {
        guard pending != nil else { return }
        timeout = true
        released = true
        pending?.resume(returning: result)
        pending = nil
    }
}
