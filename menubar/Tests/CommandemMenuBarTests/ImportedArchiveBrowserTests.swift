import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ImportedArchiveBrowserTests: XCTestCase {
    func testPresentationIsInertAndExplicitActionsCaptureExactSelectors() async throws {
        let probe = ImportedBrowserCommandProbe(results: [
            .init(ok: true, output: try importedInspectionFixture(), exitCode: 0),
            .init(ok: true, output: try importedReadFixture(), exitCode: 0),
        ])
        let model = ImportedArchiveBrowserModel(commandemPath: "/fixture/commandem", runner: { await probe.run($0) })
        model.setSelection(root: importedRoot, operationID: importedOperation)
        let initialCommands = await probe.recorded()
        XCTAssertTrue(initialCommands.isEmpty, "Setting up the sheet must not launch an inspection or a read.")
        XCTAssertNil(model.item)
        await model.inspect()
        XCTAssertEqual(model.inspection?.items.count, 1)
        XCTAssertNil(model.item, "Inspection must not silently load private content.")
        model.selectItem(0)
        await model.read()
        XCTAssertEqual(model.item?.record.id, importedArchiveID)
        XCTAssertNil(model.error)
        let commands = await probe.recorded()
        XCTAssertEqual(commands, [
            ["import", "--inspect-archive", importedRoot, "--operation-id", importedOperation, "--json"],
            ["import", "--read-archive", importedRoot, "--operation-id", importedOperation, "--item-index", "0", "--json"],
        ])
        XCTAssertFalse(commands.flatMap { $0 }.contains("--privacy"), "A read must not request a retention or activation mutation.")
    }

    func testByteDistinctCanonicalRootsInvalidateContentAndCaptureNewSelector() async throws {
        let original = "/fixture/archive/\u{00e9}"
        let replacement = "/fixture/archive/e\u{0301}"
        XCTAssertEqual(original, replacement, "Calibrate Swift's canonical equality, not filesystem identity.")
        XCTAssertNotEqual(Data(original.utf8), Data(replacement.utf8))
        let probe = ImportedBrowserCommandProbe(results: [
            .init(ok: true, output: try importedInspectionFixture(), exitCode: 0),
            .init(ok: true, output: try importedReadFixture(), exitCode: 0),
            .init(ok: true, output: try importedInspectionFixture(), exitCode: 0),
        ])
        let model = ImportedArchiveBrowserModel(commandemPath: "/fixture/commandem", runner: { await probe.run($0) })
        model.setSelection(root: original, operationID: importedOperation)
        await model.inspect()
        model.selectItem(0)
        await model.read()
        XCTAssertNotNil(model.inspection)
        XCTAssertNotNil(model.item)
        model.setSelection(root: replacement, operationID: importedOperation)
        XCTAssertEqual(Data(model.archiveRoot.utf8), Data(replacement.utf8), "Store the user's exact replacement selector.")
        XCTAssertNil(model.inspection, "A byte-distinct root edit invalidates previously admitted ownership evidence.")
        XCTAssertNil(model.item, "Private content from the former root must clear even when Swift considers the path canonically equal.")
        XCTAssertNil(model.selectedIndex)
        let before = await probe.recorded()
        XCTAssertEqual(before.count, 2, "Changing a selector launches nothing.")
        await model.inspect()
        let after = await probe.recorded()
        XCTAssertEqual(after.count, 3)
        let delivered = try XCTUnwrap(after.last)
        XCTAssertEqual(Data(delivered[2].utf8), Data(replacement.utf8), "The explicit next action delivers the new root bytes, not the old alias.")
    }

    func testInvalidSelectorsAndDisconnectedModelRefuseBeforeDelivery() async throws {
        let probe = ImportedBrowserCommandProbe(results: [.init(ok: true, output: try importedInspectionFixture(), exitCode: 0)])
        for (root, operation) in [
            ("", importedOperation), ("relative/archive", importedOperation),
            (importedRoot + "/.", importedOperation), (importedRoot + "\n", importedOperation),
            (importedRoot, ""), (importedRoot, String(repeating: "A", count: 64)),
            (importedRoot, String(repeating: "a", count: 63)),
        ] {
            let model = ImportedArchiveBrowserModel(commandemPath: "/fixture/commandem", runner: { await probe.run($0) })
            model.setSelection(root: root, operationID: operation)
            await model.inspect()
            XCTAssertNil(model.inspection)
            XCTAssertNil(model.item)
            XCTAssertNotNil(model.error)
        }
        let disconnected = ImportedArchiveBrowserModel(commandemPath: "", runner: { await probe.run($0) })
        disconnected.setSelection(root: importedRoot, operationID: importedOperation)
        await disconnected.inspect()
        XCTAssertNil(disconnected.inspection)
        XCTAssertNotNil(disconnected.error)
        let recorded = await probe.recorded()
        XCTAssertTrue(recorded.isEmpty)
    }

    func testUnavailableItemsNeverBecomeContentReadRequests() async throws {
        for state in ["absent", "unverified_present"] {
            let probe = ImportedBrowserCommandProbe(results: [.init(ok: true,
                output: try importedInspectionFixture(state: state), exitCode: 0)])
            let model = ImportedArchiveBrowserModel(commandemPath: "/fixture/commandem", runner: { await probe.run($0) })
            model.setSelection(root: importedRoot, operationID: importedOperation)
            await model.inspect()
            XCTAssertEqual(model.inspection?.items.first?.canRead, false)
            model.selectItem(0)
            await model.read()
            XCTAssertNil(model.item)
            let commands = await probe.recorded()
            XCTAssertEqual(commands.count, 1, state)
        }
    }

    func testInspectionContextAndSchemaRefusalsClearExistingContent() async throws {
        for mutation in ["format", "version", "mode", "foreign-operation", "bad-state", "duplicate-index", "bad-archive", "oversized"] {
            let bad = try importedBadInspection(mutation)
            let probe = ImportedBrowserCommandProbe(results: [
                .init(ok: true, output: try importedInspectionFixture(), exitCode: 0),
                .init(ok: true, output: try importedReadFixture(), exitCode: 0),
                .init(ok: true, output: bad, exitCode: 0),
            ])
            let model = ImportedArchiveBrowserModel(commandemPath: "/fixture/commandem", runner: { await probe.run($0) })
            model.setSelection(root: importedRoot, operationID: importedOperation)
            await model.inspect()
            model.selectItem(0)
            await model.read()
            XCTAssertNotNil(model.item, "Healthy calibration before \(mutation)")
            await model.inspect()
            XCTAssertNil(model.inspection, mutation)
            XCTAssertNil(model.item, mutation)
            XCTAssertNotNil(model.error, mutation)
            XCTAssertFalse(model.error?.contains("private-contract-canary") ?? true, mutation)
        }
    }

    func testExternalAdmissionControlRejectsNativeActiveForeignAndUnboundContent() async throws {
        // Root uses this named real decode/model control for a compiled admission
        // omission. The healthy response first proves the harness can publish.
        for mutation in ["format", "version", "mode", "foreign-operation", "foreign-index", "foreign-owner-operation",
                         "record-format", "record-version", "record-owner", "foreign-archive", "native-kind",
                         "native-conversation", "both-content-kinds", "active-rule", "oversized", "malformed"] {
            let probe = ImportedBrowserCommandProbe(results: [
                .init(ok: true, output: try importedInspectionFixture(), exitCode: 0),
                .init(ok: true, output: try importedReadFixture(), exitCode: 0),
                .init(ok: true, output: try importedBadRead(mutation), exitCode: 0),
            ])
            let model = ImportedArchiveBrowserModel(commandemPath: "/fixture/commandem", runner: { await probe.run($0) })
            model.setSelection(root: importedRoot, operationID: importedOperation)
            await model.inspect()
            model.selectItem(0)
            await model.read()
            XCTAssertNotNil(model.item, "Healthy calibration before \(mutation)")
            await model.read()
            XCTAssertNil(model.item, mutation)
            XCTAssertNotNil(model.error, mutation)
            XCTAssertFalse(model.error?.contains("private-contract-canary") ?? true, mutation)
        }
    }

    func testSourceIDFidelityControlRejectsDocumentContradiction() async throws {
        var object = try importedReadObject()
        var item = try XCTUnwrap(object["item"] as? [String: Any])
        var record = try XCTUnwrap(item["record"] as? [String: Any])
        var conversation = try XCTUnwrap(record["conversation"] as? [String: Any])
        let source = try XCTUnwrap(conversation["source"] as? [String: Any])
        XCTAssertEqual(source["original_id"] as? String, "original-conversation", "The contradictory original ID must actually be delivered.")
        var fidelity = try XCTUnwrap(conversation["fidelity"] as? [[String: Any]])
        let index = try XCTUnwrap(fidelity.firstIndex { $0["field"] as? String == "source_ids" })
        fidelity[index]["grade"] = "missing"
        fidelity[index]["losses"] = ["not_exported"]
        conversation["fidelity"] = fidelity
        record["conversation"] = conversation
        item["record"] = record
        object["item"] = item
        let probe = ImportedBrowserCommandProbe(results: [
            .init(ok: true, output: try importedInspectionFixture(), exitCode: 0),
            .init(ok: true, output: try importedReadFixture(), exitCode: 0),
            .init(ok: true, output: try importedEncode(object), exitCode: 0),
        ])
        let model = ImportedArchiveBrowserModel(commandemPath: "/fixture/commandem", runner: { await probe.run($0) })
        model.setSelection(root: importedRoot, operationID: importedOperation)
        await model.inspect()
        model.selectItem(0)
        await model.read()
        XCTAssertNotNil(model.item, "Calibrate healthy source-labelled document before the contradiction.")
        await model.read()
        XCTAssertNil(model.item, "A declared missing source ID cannot coexist with a retained original ID, even in document representation.")
        XCTAssertNotNil(model.error)
        let commands = await probe.recorded()
        XCTAssertEqual(commands.count, 3)
    }

    func testEmptyURLDelimiterCompatibilityControl() async throws {
        let cases: [(reference: String, admitted: Bool)] = [
            ("https://example.invalid/resource?", true),
            ("https://example.invalid/resource#", true),
            ("https://example.invalid/resource?query=value", false),
            ("https://example.invalid/resource#fragment", false),
            ("https://synthetic-user@example.invalid/resource", false),
            ("https://synthetic-user:synthetic-password@example.invalid/resource", false),
        ]
        for (reference, admitted) in cases {
            var object = try importedReadObject(kind: "turns")
            var item = try XCTUnwrap(object["item"] as? [String: Any])
            var record = try XCTUnwrap(item["record"] as? [String: Any])
            var conversation = try XCTUnwrap(record["conversation"] as? [String: Any])
            var turns = try XCTUnwrap(conversation["turns"] as? [[String: Any]])
            var attachments = try XCTUnwrap(turns[0]["attachments"] as? [[String: Any]])
            attachments[0]["reference"] = reference
            turns[0]["attachments"] = attachments
            conversation["turns"] = turns
            record["conversation"] = conversation
            item["record"] = record
            object["item"] = item
            let probe = ImportedBrowserCommandProbe(results: [
                .init(ok: true, output: try importedInspectionFixture(), exitCode: 0),
                .init(ok: true, output: try importedEncode(object), exitCode: 0),
            ])
            let model = ImportedArchiveBrowserModel(commandemPath: "/fixture/commandem", runner: { await probe.run($0) })
            model.setSelection(root: importedRoot, operationID: importedOperation)
            await model.inspect()
            model.selectItem(0)
            await model.read()
            if admitted {
                XCTAssertNotNil(model.item, "Empty URL delimiters retain an empty query/fragment and must remain compatible with the Go record validator.")
                XCTAssertNil(model.error)
                XCTAssertEqual(model.item?.record.conversation?.turns?.first?.attachments?.first?.reference, reference)
            } else {
                XCTAssertNil(model.item, "Nonempty query/fragment and credential-bearing references must remain refused.")
                XCTAssertNotNil(model.error)
            }
            let commands = await probe.recorded()
            XCTAssertEqual(commands.count, 2)
        }
    }

    func testPortOnlyAuthorityCompatibilityControl() async throws {
        // The retained Go URL contract admits a nonempty raw authority whose
        // hostname is empty but whose optional port delimiter is present.
        // This does not turn references into fetches or clickable links.
        let cases: [(reference: String, admitted: Bool)] = [
            ("https://example.invalid/asset", true),
            ("https://:80/asset", true),
            ("https://:/asset", true),
            ("https:///asset", false),
        ]
        for (reference, admitted) in cases {
            var object = try importedReadObject(kind: "turns")
            var item = try XCTUnwrap(object["item"] as? [String: Any])
            var record = try XCTUnwrap(item["record"] as? [String: Any])
            var conversation = try XCTUnwrap(record["conversation"] as? [String: Any])
            var turns = try XCTUnwrap(conversation["turns"] as? [[String: Any]])
            var attachments = try XCTUnwrap(turns[0]["attachments"] as? [[String: Any]])
            attachments[0]["reference"] = reference
            turns[0]["attachments"] = attachments
            conversation["turns"] = turns
            record["conversation"] = conversation
            item["record"] = record
            object["item"] = item
            let probe = ImportedBrowserCommandProbe(results: [
                .init(ok: true, output: try importedInspectionFixture(), exitCode: 0),
                .init(ok: true, output: try importedReadFixture(), exitCode: 0),
                .init(ok: true, output: try importedEncode(object), exitCode: 0),
            ])
            let model = ImportedArchiveBrowserModel(commandemPath: "/fixture/commandem", runner: { await probe.run($0) })
            model.setSelection(root: importedRoot, operationID: importedOperation)
            await model.inspect()
            model.selectItem(0)
            await model.read()
            XCTAssertNotNil(model.item, "Calibrate healthy source-labelled document before the authority case.")
            await model.read()
            if admitted {
                XCTAssertNotNil(model.item, "A nonempty port-only authority must retain compatibility with the Go validator.")
                XCTAssertNil(model.error)
                XCTAssertEqual(model.item?.record.conversation?.turns?.first?.attachments?.first?.reference, reference)
            } else {
                XCTAssertNil(model.item, "An actually empty authority must remain refused.")
                XCTAssertNotNil(model.error)
            }
            let commands = await probe.recorded()
            XCTAssertEqual(commands.count, 3)
        }
    }

    func testUnicodePathDelimitersControl() async throws {
        // Go validates byte delimiters. A combining mark must neither conceal
        // a colon nor merge a slash with the following parent-path component.
        let cases: [(target: String, value: String, admitted: Bool)] = [
            ("source", "exports/na\u{0301}me.md", true),
            ("source", "exports/name:\u{0301}.md", false),
            ("source", "../\u{0301}outside.md", false),
            ("scope", "pkg/na\u{0301}me", true),
            ("scope", "pkg/name:\u{0301}", false),
            ("scope", "../\u{0301}outside", false),
            ("attachment", "attachments/na\u{0301}me.png", true),
            ("attachment", "attachments/name:\u{0301}.png", false),
            ("attachment", "../\u{0301}outside.png", false),
        ]
        for (target, value, admitted) in cases {
            var object = try importedReadObject(kind: target == "scope" ? "rule" : target == "attachment" ? "turns" : "document")
            var item = try XCTUnwrap(object["item"] as? [String: Any])
            var record = try XCTUnwrap(item["record"] as? [String: Any])
            if target == "scope" {
                var rule = try XCTUnwrap(record["rule"] as? [String: Any])
                var scope = try XCTUnwrap(rule["scope"] as? [String: Any])
                scope["path"] = value
                rule["scope"] = scope
                record["rule"] = rule
            } else {
                var conversation = try XCTUnwrap(record["conversation"] as? [String: Any])
                if target == "source" {
                    var source = try XCTUnwrap(conversation["source"] as? [String: Any])
                    source["path"] = value
                    conversation["source"] = source
                } else {
                    var turns = try XCTUnwrap(conversation["turns"] as? [[String: Any]])
                    var attachments = try XCTUnwrap(turns[0]["attachments"] as? [[String: Any]])
                    attachments[0]["reference"] = value
                    turns[0]["attachments"] = attachments
                    conversation["turns"] = turns
                }
                record["conversation"] = conversation
            }
            item["record"] = record
            object["item"] = item
            let probe = ImportedBrowserCommandProbe(results: [
                .init(ok: true, output: try importedInspectionFixture(), exitCode: 0),
                .init(ok: true, output: try importedReadFixture(), exitCode: 0),
                .init(ok: true, output: try importedEncode(object), exitCode: 0),
            ])
            let model = ImportedArchiveBrowserModel(commandemPath: "/fixture/commandem", runner: { await probe.run($0) })
            model.setSelection(root: importedRoot, operationID: importedOperation)
            await model.inspect()
            model.selectItem(0)
            await model.read()
            XCTAssertNotNil(model.item, "Healthy document calibration before the \(target) Unicode case.")
            await model.read()
            if admitted {
                XCTAssertNotNil(model.item, "A healthy combining mark must remain accepted in \(target).")
                XCTAssertNil(model.error)
            } else {
                XCTAssertNil(model.item, "Unicode grapheme clustering must not conceal unsafe \(target) byte delimiters.")
                XCTAssertNotNil(model.error)
            }
            let commands = await probe.recorded()
            XCTAssertEqual(commands.count, 3)
        }
    }

    func testFailedTransportNeverLeaksPrivateOutputAndClearsPriorRecord() async throws {
        for failure in [ImportedArchiveBrowserTransport.Failure.launch, .timeout, .outputLimit, .stderrLimit, .cancelled] {
            let probe = ImportedBrowserCommandProbe(results: [
                .init(ok: true, output: try importedInspectionFixture(), exitCode: 0),
                .init(ok: true, output: try importedReadFixture(), exitCode: 0),
                .init(ok: false, output: Data("private-stdout-canary".utf8), exitCode: 1, failure: failure),
            ])
            let model = ImportedArchiveBrowserModel(commandemPath: "/fixture/commandem", runner: { await probe.run($0) })
            model.setSelection(root: importedRoot, operationID: importedOperation)
            await model.inspect()
            model.selectItem(0)
            await model.read()
            XCTAssertNotNil(model.item)
            await model.read()
            XCTAssertNil(model.item)
            XCTAssertNotNil(model.error)
            XCTAssertFalse(model.error?.contains("private-stdout-canary") ?? true)
        }
    }

    func testCallerCancellationClearsCurrentInspectAndReadLoading() async throws {
        for action in ["inspect", "read"] {
            let probe = ImportedBrowserCommandProbe(results: [
                .init(ok: true, output: try importedInspectionFixture(), exitCode: 0),
                .init(ok: true, output: try importedReadFixture(), exitCode: 0),
            ], holdAt: action == "inspect" ? 1 : 2)
            let model = ImportedArchiveBrowserModel(commandemPath: "/fixture/commandem", runner: { await probe.run($0) })
            model.setSelection(root: importedRoot, operationID: importedOperation)
            if action == "read" {
                await model.inspect()
                model.selectItem(0)
            }
            let caller = Task {
                if action == "inspect" { await model.inspect() }
                else { await model.read() }
            }
            await probe.waitForHeldCommand()
            XCTAssertTrue(model.loading, "The current \(action) must actually be in flight before cancellation.")
            // Cancel only the live caller. No selection/cancel API call changes
            // the model epoch, so a stale-generation return cannot mask cleanup.
            caller.cancel()
            XCTAssertTrue(caller.isCancelled)
            XCTAssertEqual(model.archiveRoot, importedRoot)
            XCTAssertEqual(model.operationID, importedOperation)
            await probe.release()
            await caller.value
            XCTAssertNil(model.item, action)
            XCTAssertNil(model.inspection, "Current caller cancellation must clear retained inspection state.")
            XCTAssertFalse(model.loading, "The current cancelled \(action) must not leave a permanent spinner.")
            XCTAssertEqual(model.error, ImportedArchiveBrowserModel.readFailure,
                "Caller cancellation uses the same fixed failure message, never private completed output.")
            let commands = await probe.recorded()
            XCTAssertEqual(commands.count, action == "inspect" ? 1 : 2)
        }
    }

    func testHeldInspectionCannotRepopulateChangedOrClosedSheet() async throws {
        for action in ["change", "close"] {
            let probe = ImportedBrowserCommandProbe(results: [.init(ok: true,
                output: try importedInspectionFixture(), exitCode: 0)], holdAt: 1)
            let model = ImportedArchiveBrowserModel(commandemPath: "/fixture/commandem", runner: { await probe.run($0) })
            model.setSelection(root: importedRoot, operationID: importedOperation)
            let old = Task { await model.inspect() }
            await probe.waitForHeldCommand()
            if action == "change" {
                model.setSelection(root: "/synthetic/other-private-archive", operationID: importedOtherOperation)
            } else { model.cancel() }
            await probe.release()
            await old.value
            XCTAssertNil(model.inspection, action)
            XCTAssertNil(model.item, action)
            XCTAssertFalse(model.loading, action)
            let commands = await probe.recorded()
            XCTAssertEqual(commands.count, 1)
            XCTAssertTrue(commands[0].contains(importedOperation))
            XCTAssertFalse(commands[0].contains(importedOtherOperation))
        }
    }

    func testGenerationControlHeldReadCannotPublishAfterSelectionChanges() async throws {
        // Removing the production generation/captured-selector admission must
        // make this control RED after a real held completion is released.
        let probe = ImportedBrowserCommandProbe(results: [
            .init(ok: true, output: try importedInspectionFixture(), exitCode: 0),
            .init(ok: true, output: try importedReadFixture(), exitCode: 0),
        ], holdAt: 2)
        let model = ImportedArchiveBrowserModel(commandemPath: "/fixture/commandem", runner: { await probe.run($0) })
        model.setSelection(root: importedRoot, operationID: importedOperation)
        await model.inspect()
        model.selectItem(0)
        let read = Task { await model.read() }
        await probe.waitForHeldCommand()
        model.setSelection(root: "/synthetic/other-private-archive", operationID: importedOtherOperation)
        await probe.release()
        await read.value
        XCTAssertNil(model.item, "A completed old read must not paint private text under new selectors.")
        XCTAssertNil(model.inspection)
        XCTAssertFalse(model.loading)
        let commands = await probe.recorded()
        XCTAssertEqual(commands.count, 2)
        XCTAssertEqual(commands[1], ["import", "--read-archive", importedRoot,
            "--operation-id", importedOperation, "--item-index", "0", "--json"])
    }

    func testGenerationEpochControlHeldReadCannotPublishAfterSelectionRoundTrip() async throws {
        // Restore the original root/operation/item after invalidating the read.
        // The selectors therefore cannot mask an omitted generation guard.
        // This runner deliberately delivers its held result after cancellation;
        // the caller Task stays live, just as a late private process can finish.
        let probe = ImportedBrowserCommandProbe(results: [
            .init(ok: true, output: try importedInspectionFixture(), exitCode: 0),
            .init(ok: true, output: try importedReadFixture(), exitCode: 0),
        ], holdAt: 2)
        let model = ImportedArchiveBrowserModel(commandemPath: "/fixture/commandem", runner: { await probe.run($0) })
        model.setSelection(root: importedRoot, operationID: importedOperation)
        await model.inspect()
        model.selectItem(0)
        let read = Task { await model.read() }
        await probe.waitForHeldCommand()
        model.selectItem(1)
        XCTAssertNil(model.selectedIndex, "The absent item invalidates the pending epoch.")
        model.selectItem(0)
        XCTAssertEqual(model.selectedIndex, 0)
        XCTAssertEqual(model.archiveRoot, importedRoot)
        XCTAssertEqual(model.operationID, importedOperation)
        XCTAssertFalse(read.isCancelled)
        await probe.release()
        await read.value
        XCTAssertFalse(read.isCancelled, "Caller cancellation must not serve as the admission control.")
        XCTAssertNil(model.item, "Only the epoch guard can reject an old read whose selectors match again.")
        XCTAssertEqual(model.selectedIndex, 0)
        XCTAssertFalse(model.loading)
        let commands = await probe.recorded()
        XCTAssertEqual(commands.count, 2)
        XCTAssertEqual(commands[1], ["import", "--read-archive", importedRoot,
            "--operation-id", importedOperation, "--item-index", "0", "--json"])
    }

    func testHeldReadItemChangeOrCloseClearsAndRejectsLatePrivateContent() async throws {
        for action in ["item", "close"] {
            let probe = ImportedBrowserCommandProbe(results: [
                .init(ok: true, output: try importedInspectionFixture(), exitCode: 0),
                .init(ok: true, output: try importedReadFixture(), exitCode: 0),
            ], holdAt: 2)
            let model = ImportedArchiveBrowserModel(commandemPath: "/fixture/commandem", runner: { await probe.run($0) })
            model.setSelection(root: importedRoot, operationID: importedOperation)
            await model.inspect()
            model.selectItem(0)
            let read = Task { await model.read() }
            await probe.waitForHeldCommand()
            if action == "item" { model.selectItem(1) } else { model.cancel() }
            XCTAssertNil(model.item)
            await probe.release()
            await read.value
            XCTAssertNil(model.item, action)
            XCTAssertFalse(model.loading, action)
            let commands = await probe.recorded()
            XCTAssertEqual(commands.count, 2)
        }
    }

    func testDocumentPreservesSourceLabelsLossesAndInactiveRuleAsInertText() throws {
        for kind in ["document", "turns", "rule"] {
            let item = try decodeRead(importedReadFixture(kind: kind))
            let document = ImportedArchiveBrowserDocument(item)
            let text = document.text.string
            for expected in ["cursor", "synthetic-owner", "synthetic-workspace", "synthetic-parser", "source/export.md"] {
                XCTAssertTrue(text.contains(expected), "\(kind): \(expected)")
            }
            if kind == "document" {
                XCTAssertTrue(text.contains("private-body-canary"))
                XCTAssertTrue(text.contains("unknown"))
                XCTAssertTrue(text.contains("unverified"))
            } else if kind == "turns" {
                XCTAssertTrue(text.contains("unfetched image"))
                XCTAssertTrue(text.contains("attachments/unfetched.png"))
                XCTAssertTrue(text.contains("declared assistant text"))
            } else {
                XCTAssertTrue(text.localizedCaseInsensitiveContains("inactive"))
                XCTAssertTrue(text.contains("nested"))
                XCTAssertTrue(text.contains("pkg"))
                XCTAssertTrue(text.contains("private-rule-canary"))
            }
            var links = 0
            document.text.enumerateAttribute(.link, in: NSRange(location: 0, length: document.text.length)) { value, _, _ in
                if value != nil { links += 1 }
            }
            XCTAssertEqual(links, 0, "Imported command and attachment text must remain inert.")
        }
    }

    func testDocumentEscapesMetadataAndBoundsUnicodeWithoutReclassifyingFidelity() throws {
        var object = try importedReadObject()
        var item = try XCTUnwrap(object["item"] as? [String: Any])
        var record = try XCTUnwrap(item["record"] as? [String: Any])
        var conversation = try XCTUnwrap(record["conversation"] as? [String: Any])
        conversation["title"] = "title\nState: native\u{202e}"
        conversation["document"] = String(repeating: "a\u{0301}🙂", count: 16_000)
        record["conversation"] = conversation
        item["record"] = record
        object["item"] = item
        let decoded = try decodeRead(importedEncode(object))
        let document = ImportedArchiveBrowserDocument(decoded)
        XCTAssertTrue(document.bounded)
        XCTAssertLessThanOrEqual(document.text.string.utf8.count, ImportedArchiveBrowserDocument.byteLimit)
        XCTAssertFalse(document.text.string.contains("�"))
        XCTAssertFalse(document.text.string.contains("title\nState: native\u{202e}"))
        XCTAssertTrue(document.text.string.contains("\\n"))
        XCTAssertTrue(document.text.string.contains("\\u{202e}"))
        XCTAssertEqual(decoded.record.conversation?.fidelity.first?.grade, "unknown", "Display clipping must not alter stored fidelity.")
    }

    func testMountedSheetPaintsOneSelectableInertDocumentWithoutImplicitActions() async throws {
        let probe = ImportedBrowserCommandProbe(results: [
            .init(ok: true, output: try importedInspectionFixture(), exitCode: 0),
            .init(ok: true, output: try importedReadFixture(), exitCode: 0),
        ])
        let model = ImportedArchiveBrowserModel(commandemPath: "/fixture/commandem", runner: { await probe.run($0) })
        model.setSelection(root: importedRoot, operationID: importedOperation)
        await model.inspect()
        model.selectItem(0)
        await model.read()
        let hosting = NSHostingView(rootView: ImportedArchiveBrowserSheet(model: model, close: {}))
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 820, height: 720),
            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = hosting
        defer { window.close(); model.cancel() }
        hosting.layoutSubtreeIfNeeded()
        func documents(_ view: NSView) -> [NSTextView] {
            (view as? NSTextView).map { [$0] } ?? view.subviews.flatMap(documents)
        }
        let readers = documents(hosting).filter { $0.enclosingScrollView != nil }
        XCTAssertEqual(readers.count, 1, "The reader must be one document, never composed scrolled rows.")
        let reader = try XCTUnwrap(readers.first)
        XCTAssertTrue(reader.isSelectable)
        XCTAssertFalse(reader.isEditable)
        XCTAssertTrue(reader.string.contains("private-body-canary"))
        XCTAssertTrue(reader.string.contains("source/export.md"))
        XCTAssertTrue(reader.string.contains("synthetic-parser"))
        reader.textStorage?.enumerateAttribute(.link, in: NSRange(location: 0, length: reader.textStorage?.length ?? 0)) { value, _, _ in
            XCTAssertNil(value, "A mounted imported document must not activate URLs or commands.")
        }
        reader.setSelectedRange(NSRange(location: 0, length: min(30, (reader.string as NSString).length)))
        XCTAssertGreaterThan(reader.selectedRange().length, 0)
        XCTAssertEqual(window.frame.origin.x, -10000)
        XCTAssertEqual(window.frame.origin.y, -10000)
        let commands = await probe.recorded()
        XCTAssertEqual(commands.count, 2, "Mounting and layout must not run another inspect/read request.")
    }

    func testRetainedPixelsControlRendersOnlyImportedArchiveFixture() throws {
        // This owns one off-screen Content window inside the test process. It
        // does not enter CommandemApp.init or the renderAll startup harness,
        // touch standard preferences, spawn a CLI or inspect an owner archive.
        _ = NSApplication.shared
        let (inspection, item) = try XCTUnwrap(ImportedArchiveBrowserFixture.document())
        let size = NSSize(width: 760, height: 640)
        let content = ImportedArchiveBrowserContent(root: .constant("/fixture/private-archive"),
            operationID: .constant(item.operationID), inspection: inspection,
            selectedIndex: 0, item: item, loading: false, error: nil, connected: true,
            chooseRoot: {}, inspect: {}, read: {}, select: { _ in }, close: {})
            .frame(width: size.width, height: size.height)
            .background(Color(nsColor: .windowBackgroundColor))
        let hosting = NSHostingView(rootView: content)
        hosting.frame = NSRect(origin: .zero, size: size)
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: size.width, height: size.height),
            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = hosting
        window.initialFirstResponder = nil
        defer { window.orderOut(nil); window.close() }
        window.setIsVisible(true)
        window.makeFirstResponder(nil)
        RunLoop.current.run(until: Date().addingTimeInterval(0.8))
        window.makeFirstResponder(nil)
        hosting.layoutSubtreeIfNeeded()
        func documents(_ view: NSView) -> [NSTextView] {
            (view as? NSTextView).map { [$0] } ?? view.subviews.flatMap(documents)
        }
        let readers = documents(hosting).filter { $0.enclosingScrollView != nil }
        XCTAssertEqual(readers.count, 1)
        let reader = try XCTUnwrap(readers.first)
        XCTAssertFalse(reader.isEditable)
        XCTAssertTrue(reader.isSelectable)
        XCTAssertTrue(reader.string.contains("source-labelled external content"))
        XCTAssertTrue(reader.string.contains("exports/example.md"))
        reader.textStorage?.enumerateAttribute(.link, in: NSRange(location: 0, length: reader.textStorage?.length ?? 0)) { value, _, _ in
            XCTAssertNil(value)
        }
        XCTAssertEqual(window.frame.origin.x, -10000)
        XCTAssertEqual(window.frame.origin.y, -10000)
        let bitmap = try XCTUnwrap(hosting.bitmapImageRepForCachingDisplay(in: hosting.bounds))
        hosting.cacheDisplay(in: hosting.bounds, to: bitmap)
        let png = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
        XCTAssertGreaterThan(png.count, 5000, "A uniform/blank image must not qualify the actual mounted reader.")
        var exportDirectory: URL?
        if let selectedDirectory = ProcessInfo.processInfo.environment["COMMANDEM_IMPORTED_BROWSER_TEST_PIXELS"] {
            guard selectedDirectory.hasPrefix("/"), (selectedDirectory as NSString).standardizingPath == selectedDirectory else {
                throw CocoaError(.fileWriteInvalidFileName)
            }
            let directory = URL(fileURLWithPath: selectedDirectory, isDirectory: true)
            let values = try directory.resourceValues(forKeys: [.isDirectoryKey, .isSymbolicLinkKey])
            let attributes = try FileManager.default.attributesOfItem(atPath: directory.path)
            let permissions = try XCTUnwrap(attributes[.posixPermissions] as? NSNumber).intValue
            guard values.isDirectory == true, values.isSymbolicLink != true, permissions & 0o077 == 0 else {
                throw CocoaError(.fileWriteNoPermission)
            }
            exportDirectory = directory
        }
        func export(_ data: Data, named name: String) throws {
            guard let directory = exportDirectory else { return }
            let output = directory.appendingPathComponent(name)
            guard !FileManager.default.fileExists(atPath: output.path) else { throw CocoaError(.fileWriteFileExists) }
            try data.write(to: output, options: .atomic)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: output.path)
            XCTAssertEqual(try Data(contentsOf: output), data)
        }
        try export(png, named: "63-imported-archive.png")

        // Metadata must not make the actual imported body unreachable below
        // the initial viewport. Drive the real NSTextView/NSClipView, not a
        // replacement string or an artificial cropped image.
        let scroll = try XCTUnwrap(reader.enclosingScrollView)
        let initialOrigin = scroll.contentView.bounds.origin
        let bodyRange = (reader.string as NSString).range(of: "This is source-labelled external content")
        XCTAssertNotEqual(bodyRange.location, NSNotFound)
        guard bodyRange.location != NSNotFound else { return }
        reader.scrollRangeToVisible(bodyRange)
        RunLoop.current.run(until: Date().addingTimeInterval(0.2))
        hosting.layoutSubtreeIfNeeded()
        scroll.reflectScrolledClipView(scroll.contentView)
        XCTAssertGreaterThan(scroll.contentView.bounds.origin.y, initialOrigin.y,
            "The actual document clip origin must move when the imported body is below the fold.")
        let layout = try XCTUnwrap(reader.layoutManager)
        let container = try XCTUnwrap(reader.textContainer)
        layout.ensureLayout(for: container)
        let glyphs = layout.glyphRange(forCharacterRange: bodyRange, actualCharacterRange: nil)
        let bodyRect = layout.boundingRect(forGlyphRange: glyphs, in: container)
            .offsetBy(dx: reader.textContainerOrigin.x, dy: reader.textContainerOrigin.y)
        XCTAssertGreaterThan(bodyRect.height, 0)
        XCTAssertTrue(bodyRect.intersects(scroll.documentVisibleRect),
            "The selected imported body range must intersect the actual native visible document rectangle.")
        let scrolledBitmap = try XCTUnwrap(hosting.bitmapImageRepForCachingDisplay(in: hosting.bounds))
        hosting.cacheDisplay(in: hosting.bounds, to: scrolledBitmap)
        let scrolledPNG = try XCTUnwrap(scrolledBitmap.representation(using: .png, properties: [:]))
        XCTAssertGreaterThan(scrolledPNG.count, 5000)
        XCTAssertNotEqual(scrolledPNG, png, "Retained body pixels must come from the moved viewport.")
        try export(scrolledPNG, named: "63-imported-archive-scrolled.png")
    }

    private func decodeRead(_ data: Data) throws -> ImportedArchiveItemRead {
        try ImportedArchiveItemRead.decode(data, operationID: importedOperation, index: 0,
            archiveID: importedArchiveID, ownershipOperationID: importedOperation)
    }
}

private actor ImportedBrowserCommandProbe {
    let results: [ImportedArchiveBrowserTransport.Result]
    let holdAt: Int?
    private var commands: [[String]] = []
    private var held = false
    private var waiter: CheckedContinuation<Void, Never>?
    private var completion: CheckedContinuation<ImportedArchiveBrowserTransport.Result, Never>?
    init(results: [ImportedArchiveBrowserTransport.Result], holdAt: Int? = nil) {
        self.results = results
        self.holdAt = holdAt
    }
    func run(_ arguments: [String]) async -> ImportedArchiveBrowserTransport.Result {
        commands.append(arguments)
        let index = commands.count - 1
        if commands.count == holdAt {
            held = true
            waiter?.resume()
            waiter = nil
            return await withCheckedContinuation { completion = $0 }
        }
        return results[min(index, results.count - 1)]
    }
    func recorded() -> [[String]] { commands }
    func waitForHeldCommand() async {
        if held { return }
        await withCheckedContinuation { waiter = $0 }
    }
    func release() {
        completion?.resume(returning: results[(holdAt ?? 1) - 1])
        completion = nil
    }
}

let importedRoot = "/synthetic/private-archive"
let importedOperation = String(repeating: "a", count: 64)
let importedOtherOperation = String(repeating: "b", count: 64)
let importedArchiveID = String(repeating: "c", count: 64)

func importedEncode(_ object: [String: Any]) throws -> Data {
    try JSONSerialization.data(withJSONObject: object, options: [.sortedKeys])
}

func importedInspectionFixture(state: String = "owned_matching") throws -> Data {
    var entry: [String: Any] = ["index": 0, "archive_id": importedArchiveID,
        "disposition": "create", "state": state]
    if state == "owned_matching" { entry["ownership_operation_id"] = importedOperation }
    return try importedEncode(["format": "commandem.archive-operation-inspection", "schema_version": 1,
        "mode": "read_only", "inspection": ["operation_id": importedOperation,
            "completion_recorded": true, "items": [entry]]])
}

func importedReadFixture(kind: String = "document") throws -> Data { try importedEncode(importedReadObject(kind: kind)) }

func importedReadObject(kind: String = "document") throws -> [String: Any] {
    let source: [String: Any] = ["path": "source/export.md", "sha256": String(repeating: "d", count: 64),
        "bytes": 200, "original_id": "original-conversation"]
    let fidelity: [[String: Any]] = ["role", "order", "text", "timestamps", "source_ids", "attachments", "tool_history"].map {
        ["field": $0, "grade": $0 == "text" ? "preserved" : "unknown", "losses": $0 == "text" ? [] : ["unverified"]]
    }
    var record: [String: Any] = ["format": "commandem.external-archive", "schema_version": 1,
        "owner": "commandem.platformimport.v1", "id": importedArchiveID,
        "origin": ["platform": "cursor", "owner_id": "synthetic-owner", "workspace_id": "synthetic-workspace"],
        "parser": ["id": "synthetic-parser", "version": "v1"], "kind": "conversation"]
    if kind == "rule" {
        record["kind"] = "rule"
        record["rule"] = ["id": importedArchiveID, "source": source, "content": "private-rule-canary; do not execute",
            "scope": ["kind": "nested", "path": "pkg"], "source_activation": "on_match", "active": false,
            "fidelity": ["text", "scope", "activation"].map { ["field": $0, "grade": "preserved", "losses": []] }]
    } else {
        var conversation: [String: Any] = ["id": importedArchiveID, "kind": "external_archive",
            "source": source, "title": "Imported synthetic archive", "representation": kind, "fidelity": fidelity]
        if kind == "turns" {
            conversation["turns"] = [["role": "assistant", "text": "declared assistant text; do not execute",
                "attachments": [["label": "unfetched image", "reference": "attachments/unfetched.png"]]]]
            conversation["fidelity"] = fidelity.map { field -> [String: Any] in
                var value = field
                if value["field"] as? String == "role" || value["field"] as? String == "order" { value["grade"] = "preserved"; value["losses"] = [] }
                return value
            }
        } else { conversation["document"] = "private-body-canary\nhttps://example.invalid/path\ncommandem run synthetic-project\n" }
        record["conversation"] = conversation
    }
    return ["format": "commandem.external-archive-read", "schema_version": 1, "mode": "read_only",
        "item": ["operation_id": importedOperation, "index": 0, "ownership_operation_id": importedOperation, "record": record]]
}

func importedBadInspection(_ mutation: String) throws -> Data {
    if mutation == "oversized" { return Data(repeating: 32, count: 10 * 1024 * 1024 + 1) }
    var object = try XCTUnwrap(JSONSerialization.jsonObject(with: importedInspectionFixture()) as? [String: Any])
    var inspection = try XCTUnwrap(object["inspection"] as? [String: Any])
    var items = try XCTUnwrap(inspection["items"] as? [[String: Any]])
    switch mutation {
    case "format": object["format"] = "private-contract-canary"
    case "version": object["schema_version"] = 2
    case "mode": object["mode"] = "write"
    case "foreign-operation": inspection["operation_id"] = importedOtherOperation
    case "bad-state": items[0]["state"] = "native"
    case "duplicate-index": items.append(items[0])
    default: items[0]["archive_id"] = "private-contract-canary"
    }
    inspection["items"] = items
    object["inspection"] = inspection
    return try importedEncode(object)
}

func importedBadRead(_ mutation: String) throws -> Data {
    if mutation == "oversized" { return Data(repeating: 32, count: 10 * 1024 * 1024 + 1) }
    if mutation == "malformed" { return Data("private-contract-canary".utf8) }
    var object = try importedReadObject(kind: mutation == "active-rule" ? "rule" : "document")
    var item = try XCTUnwrap(object["item"] as? [String: Any])
    var record = try XCTUnwrap(item["record"] as? [String: Any])
    switch mutation {
    case "format": object["format"] = "native.session"
    case "version": object["schema_version"] = 2
    case "mode": object["mode"] = "write"
    case "foreign-operation": item["operation_id"] = importedOtherOperation
    case "foreign-index": item["index"] = 1
    case "foreign-owner-operation": item["ownership_operation_id"] = importedOtherOperation
    case "record-format": record["format"] = "native.session"
    case "record-version": record["schema_version"] = 2
    case "record-owner": record["owner"] = "foreign.owner"
    case "foreign-archive": record["id"] = String(repeating: "e", count: 64)
    case "native-kind": record["kind"] = "native_session"
    case "native-conversation":
        var conversation = try XCTUnwrap(record["conversation"] as? [String: Any]); conversation["kind"] = "native_session"; record["conversation"] = conversation
    case "both-content-kinds":
        let ruleItem = try XCTUnwrap(importedReadObject(kind: "rule")["item"] as? [String: Any])
        let ruleRecord = try XCTUnwrap(ruleItem["record"] as? [String: Any])
        record["rule"] = ruleRecord["rule"]
    case "active-rule":
        var rule = try XCTUnwrap(record["rule"] as? [String: Any]); rule["active"] = true; record["rule"] = rule
    default: break
    }
    item["record"] = record
    object["item"] = item
    return try importedEncode(object)
}
