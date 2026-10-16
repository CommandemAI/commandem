import AppKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ImportedArchiveSearchTests: XCTestCase {
    func testProbeCleanupReleaseCannotBeLostBeforeDelayedRunnerStarts() async {
        let expected = success(Data("fixture-response".utf8))
        let probe = SearchCommandProbe(results: [expected], holdAt: 1)
        await probe.release()
        let late = Task { await probe.run(["synthetic-delayed-call"]) }
        let heldAfterCleanup = await probe.waitForHeld()
        // Always release again and reap before asserting: even the broken
        // fixture must close, so its RED cannot strand this test process.
        await probe.release()
        let returned = await late.value
        XCTAssertFalse(heldAfterCleanup, "An earlier cleanup release must latch before a delayed runner installs its continuation.")
        XCTAssertEqual(returned.output, expected.output)
        let commands = await probe.recorded()
        XCTAssertEqual(commands, [["synthetic-delayed-call"]])
    }

    func testCompleteSearchAdmitsHitsZeroHitsAndDistinctSkippedCounts() throws {
        let inspection = try searchInspection()
        let result = try ImportedArchiveSearch.decode(searchEnvelope(), inspection: inspection)
        XCTAssertEqual(result.operationID, importedOperation)
        XCTAssertEqual(result.matches.map(\.index), [0])
        XCTAssertEqual(result.matches.first?.archiveID, importedArchiveID)
        XCTAssertEqual(result.summary.totalItems, 4)
        XCTAssertEqual(result.summary.searchedItems, 2)
        XCTAssertEqual(result.summary.skippedAbsent, 1)
        XCTAssertEqual(result.summary.skippedUnverified, 1)
        XCTAssertEqual(result.summary.matchedItems, 1)
        let zero = try ImportedArchiveSearch.decode(searchEnvelope(indices: []), inspection: inspection)
        XCTAssertTrue(zero.matches.isEmpty)
        XCTAssertEqual(zero.summary.searchedItems, 2, "Zero matches is not zero searched items.")
        XCTAssertEqual(zero.summary.matchedItems, 0)
        let two = try ImportedArchiveSearch.decode(searchEnvelope(indices: [0, 1]), inspection: inspection)
        XCTAssertEqual(two.matches.map(\.index), [0, 1])
        for kind in ["turns", "rule"] {
            let value = try ImportedArchiveSearch.decode(searchEnvelope(kind: kind), inspection: inspection)
            XCTAssertEqual(value.matches.first?.kind, kind == "rule" ? "rule" : "conversation")
        }
    }

    func testLocatorJoinOmissionControlRefusesDeliveredWrongArchiveAndOwner() async throws {
        // Named A1 omission control: remove only the two inspection identity
        // joins. All schema/hash/state checks remain valid in both negatives.
        for field in ["archive_id", "ownership_operation_id"] {
            var match = try searchMatch(index: 0)
            match[field] = String(repeating: "f", count: 64)
            let bad = try searchEnvelope(matches: [match])
            let probe = SearchCommandProbe(results: [success(try searchInspectionData()),
                success(try searchEnvelope()), success(bad)])
            let model = makeModel(probe)
            await model.inspect()
            model.setSearchQuery("literal")
            await model.searchOperation()
            XCTAssertEqual(model.searchResult?.matches.count, 1, "Healthy search calibration must publish before the negative.")
            await model.searchOperation()
            XCTAssertNil(model.searchResult, "Wrong \(field) must refuse the WHOLE result, never leave a partial locator.")
            XCTAssertNil(model.inspection, "Rejected identity asks for an explicit reload.")
            XCTAssertEqual(model.error, ImportedArchiveBrowserModel.contractFailure)
            let delivered = await probe.recorded()
            XCTAssertEqual(delivered.count, 3)
            XCTAssertEqual(delivered[2], searchArguments("literal"))
            print("ARCHIVE_SEARCH A1 delivered_negative=\(field) calls=3 whole_refusal=\(model.searchResult == nil && model.inspection == nil)")
        }
    }

    func testMalformedSearchCountsAndCompleteLocatorAdmissionRefuseWholeResult() throws {
        let inspection = try searchInspection()
        let healthy = try searchEnvelope()
        XCTAssertNoThrow(try ImportedArchiveSearch.decode(healthy, inspection: inspection))
        for mutation in ["format", "schema", "mode", "operation", "total", "negative", "oversum", "match-count",
                         "matched-over-searched", "fraction", "null-matches", "unknown-root", "unknown-search",
                         "unknown-summary", "unknown-match", "parser-extra", "fidelity-extra", "bad-platform",
                         "out-of-range", "unverified-index", "absent-index", "duplicate-index", "unordered-index",
                         "representation", "kind", "fidelity-missing", "fidelity-duplicate", "fidelity-contradiction"] {
            XCTAssertThrowsError(try ImportedArchiveSearch.decode(searchBadEnvelope(mutation), inspection: inspection), mutation)
        }
        let text = try XCTUnwrap(String(data: healthy, encoding: .utf8))
        let duplicate = text.replacingOccurrences(of: "\"mode\":\"read_only\"", with: "\"mode\":\"write\",\"mode\":\"read_only\"")
        XCTAssertNotEqual(duplicate, text, "The duplicate-key negative must actually be delivered.")
        for raw in [duplicate, text + "{}", text.replacingOccurrences(of: "\"searched_items\":2", with: "\"searched_items\":2.0") ] {
            XCTAssertThrowsError(try ImportedArchiveSearch.decode(Data(raw.utf8), inspection: inspection))
        }
        XCTAssertThrowsError(try ImportedArchiveSearch.decode(Data(repeating: 32,
            count: ImportedArchiveBrowserTransport.stdoutLimit + 1), inspection: inspection))
        XCTAssertThrowsError(try ImportedArchiveSearch.decode(Data([0xff]), inspection: inspection))
    }

    func testLiteralQueryAdmissionAndLocalEditsNeverInvokeRunner() async throws {
        let maximum = String(repeating: "🛰", count: 128)
        XCTAssertEqual(maximum.utf8.count, 512)
        for query in ["", String(repeating: "x", count: 513), "prefix\0suffix"] {
            let probe = SearchCommandProbe(results: [success(try searchInspectionData())])
            let model = makeModel(probe)
            await model.inspect()
            model.setSearchQuery(query)
            await model.searchOperation()
            XCTAssertEqual(model.error, ImportedArchiveBrowserModel.invalidQuery)
            XCTAssertNil(model.searchResult)
            let commands = await probe.recorded()
            XCTAssertEqual(commands.count, 1, "Invalid query must stop before the POSIX argv receiver.")
        }
        for query in [maximum, "  --query=雪;$(never-run)\n--json  ", "\u{00e9}"] {
            let probe = SearchCommandProbe(results: [success(try searchInspectionData()), success(try searchEnvelope())])
            let model = makeModel(probe)
            await model.inspect()
            model.setSearchQuery(query)
            let before = await probe.recorded()
            XCTAssertEqual(before.count, 1, "Editing never searches.")
            await model.searchOperation()
            let delivered = await probe.recorded()
            XCTAssertEqual(delivered, [inspectionArguments(), searchArguments(query)])
            XCTAssertEqual(Data(delivered[1][6].utf8), Data(query.utf8), "Query bytes must not be trimmed or normalized.")
            XCTAssertNotNil(model.searchResult)
            model.clearSearch()
            XCTAssertEqual(model.visibleItems.count, 4)
            XCTAssertNil(model.searchResult)
            XCTAssertNil(model.selectedIndex)
            let after = await probe.recorded()
            XCTAssertEqual(after.count, 2, "Clear is local, not another search or inspection.")
        }
        let noInspection = makeModel(SearchCommandProbe(results: []))
        noInspection.setSearchQuery("literal")
        await noInspection.searchOperation()
        XCTAssertEqual(noInspection.error, ImportedArchiveBrowserModel.invalidQuery)
    }

    func testRealPinnedReceiverPreservesDelimiterLookingUnicodeQueryAndNULNeverCalls() async throws {
        let fixture = try SearchReceiverFixture()
        defer { fixture.remove() }
        let inspection = try fixture.write("inspection.json", data: searchInspectionData())
        let response = try fixture.write("search.json", data: searchEnvelope())
        let receipt = fixture.directory.appendingPathComponent("argv.bin")
        let calls = fixture.directory.appendingPathComponent("calls.txt")
        let executable = try fixture.script("""
        printf '%s\\n' 'call' >> \(fixture.quote(calls.path))
        if [ "$2" = '--inspect-archive' ]; then
            exec /bin/cat \(fixture.quote(inspection.path))
        fi
        printf '%s\\000' "$@" > \(fixture.quote(receipt.path))
        exec /bin/cat \(fixture.quote(response.path))
        """)
        let pinned = try Data(contentsOf: executable)
        let model = ImportedArchiveBrowserModel(commandemPath: executable.path)
        model.setSelection(root: importedRoot, operationID: importedOperation)
        await model.inspect()
        XCTAssertNotNil(model.inspection, "Real receiving executable must calibrate the original inspection path first.")
        let query = "  --query=雪;$(never-run)\n--json '🙂'  "
        model.setSearchQuery(query)
        await model.searchOperation()
        XCTAssertEqual(model.searchResult?.matches.count, 1)
        let received = try Data(contentsOf: receipt).split(separator: 0, omittingEmptySubsequences: false).dropLast().map { Data($0) }
        XCTAssertEqual(received, searchArguments(query).map { Data($0.utf8) }, "Direct argv must preserve delimiter-looking Unicode as one operand.")
        let before = try Data(contentsOf: calls)
        XCTAssertEqual(String(data: before, encoding: .utf8), "call\ncall\n")
        model.setSearchQuery("nul\0query")
        await model.searchOperation()
        XCTAssertEqual(model.error, ImportedArchiveBrowserModel.invalidQuery)
        XCTAssertEqual(try Data(contentsOf: calls), before, "Native NUL refusal must make no receiving-process call.")
        XCTAssertEqual(try Data(contentsOf: executable), pinned, "The exact temporary receiver must remain unchanged.")
        print("ARCHIVE_SEARCH A2 real_receiver_calls=2 query_utf8_bytes=\(query.utf8.count) nul_calls=0 pin_unchanged=true")
    }

    func testSearchClearsPriorReadAndRequiresExplicitHitSelectionThenRead() async throws {
        let probe = SearchCommandProbe(results: [success(try searchInspectionData()), success(try importedReadFixture()),
            success(try searchEnvelope()), success(try importedReadFixture())])
        let model = makeModel(probe)
        await model.inspect()
        model.selectItem(0)
        await model.read()
        XCTAssertNotNil(model.item, "Original explicit inspect/read must calibrate before Search.")
        model.setSearchQuery("literal")
        XCTAssertNil(model.item)
        await model.searchOperation()
        XCTAssertEqual(model.visibleItems.map(\.index), [0])
        XCTAssertNil(model.item, "Search does not read its hit.")
        XCTAssertNil(model.selectedIndex, "Search does not automatically select its hit.")
        var commands = await probe.recorded()
        XCTAssertEqual(commands.count, 3)
        model.selectItem(1)
        XCTAssertNil(model.selectedIndex, "Nonmatching owned entries are not the current filtered selection.")
        model.selectItem(0)
        XCTAssertNil(model.item, "Choosing a hit is still not reading it.")
        await model.read()
        XCTAssertEqual(model.item?.record.id, importedArchiveID)
        commands = await probe.recorded()
        XCTAssertEqual(commands.last, ["import", "--read-archive", importedRoot, "--operation-id", importedOperation,
                                      "--item-index", "0", "--json"])
        XCTAssertEqual(commands.count, 4)
    }

    func testFailedAndMalformedNewSearchClearOldSuccessAndNeverEchoRawDiagnostics() async throws {
        for failed in [ImportedArchiveBrowserTransport.Result(ok: false, output: Data("private-query-diagnostic".utf8), exitCode: 17),
                       success(Data("private-query-diagnostic".utf8))] {
            let probe = SearchCommandProbe(results: [success(try searchInspectionData()), success(try searchEnvelope()), failed])
            let model = makeModel(probe)
            await model.inspect()
            model.setSearchQuery("private-query-canary")
            await model.searchOperation()
            XCTAssertNotNil(model.searchResult)
            await model.searchOperation()
            XCTAssertNil(model.searchResult)
            XCTAssertNil(model.inspection)
            XCTAssertNil(model.item)
            XCTAssertNil(model.selectedIndex)
            XCTAssertFalse(model.loading)
            XCTAssertEqual(model.error, failed.ok ? ImportedArchiveBrowserModel.contractFailure : ImportedArchiveBrowserModel.searchFailure)
            XCTAssertFalse(model.error?.contains("private-query") ?? true)
            let delivered = await probe.recorded()
            XCTAssertEqual(delivered.count, 3)
        }
    }

    func testHeldSearchStaleGuardOmissionControlCannotPublishAfterQueryEdit() async throws {
        try await assertHeldSearchRefused(edit: "query")
    }

    func testHeldSearchCannotPublishAfterByteDistinctQueryRootOperationClearOrClose() async throws {
        for edit in ["canonical-query", "root", "operation", "clear", "close"] {
            try await assertHeldSearchRefused(edit: edit)
        }
    }

    func testCallerCancellationAndNewRequestCannotPublishHeldSearch() async throws {
        try await assertHeldSearchRefused(edit: "caller-cancel")
        let probe = SearchCommandProbe(results: [success(try searchInspectionData()), success(try searchEnvelope()),
            success(try searchEnvelope(indices: []))], holdAt: 2)
        let model = makeModel(probe)
        await model.inspect()
        model.setSearchQuery("literal")
        let old = Task { await model.searchOperation() }
        let delivered = await probe.waitForHeld()
        XCTAssertTrue(delivered)
        guard delivered else { old.cancel(); await probe.release(); await old.value; return }
        await model.searchOperation()
        XCTAssertEqual(model.searchResult?.matches.count, 0, "New exact request must publish its own zero result.")
        await probe.release()
        await old.value
        XCTAssertEqual(model.searchResult?.matches.count, 0, "The older hit must not replace a newer zero result.")
        XCTAssertFalse(model.loading)
        let commands = await probe.recorded()
        XCTAssertEqual(commands.count, 3)
    }

    func testInspectionReloadRemovesFilterWithoutSearchingOrReading() async throws {
        let probe = SearchCommandProbe(results: [success(try searchInspectionData()), success(try searchEnvelope(indices: [])),
            success(try searchInspectionData())])
        let model = makeModel(probe)
        await model.inspect()
        model.setSearchQuery("literal")
        await model.searchOperation()
        XCTAssertEqual(model.visibleItems.count, 0)
        await model.inspect()
        XCTAssertNil(model.searchResult)
        XCTAssertEqual(model.visibleItems.count, 4)
        XCTAssertNil(model.item)
        let commands = await probe.recorded()
        XCTAssertEqual(commands, [inspectionArguments(), searchArguments("literal"), inspectionArguments()])
    }

    func testMountedSearchFilterOmissionControlDeliversQuerySearchAndLocalClear() async throws {
        _ = NSApplication.shared
        let probe = SearchCommandProbe(results: [success(try searchInspectionData()), success(try searchEnvelope())])
        let model = makeModel(probe)
        await model.inspect()
        let host = NSHostingView(rootView: ImportedArchiveBrowserSheet(model: model, close: {})
            .environment(\.accessibilityEnabled, true))
        let window = SearchOffscreenWindow(contentRect: NSRect(x: -10000, y: -10000, width: 760, height: 640),
            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        defer { window.orderOut(nil); window.contentView = nil; window.close(); model.cancel() }
        window.setIsVisible(true)
        settle(host)
        let initial = try searchPickerTitles(host)
        XCTAssertEqual(initial.filter { $0.contains(" · ") }.count, 4, "Mounted picker calibration must expose all inspected entries.")
        let field = try XCTUnwrap(allViews(host).compactMap { $0 as? NSTextField }.first {
            $0.isEditable && $0.placeholderString == "Literal text in this operation"
        })
        field.stringValue = "literal"
        field.delegate?.controlTextDidChange?(Notification(name: NSControl.textDidChangeNotification, object: field))
        settle(host)
        XCTAssertEqual(model.searchQuery, "literal", "Mounted query field must deliver through its production binding.")
        try press("Search operation", in: host)
        let finished = await waitUntil { !model.loading && model.searchResult != nil }
        XCTAssertTrue(finished, "The actual mounted Search action must deliver to the runner, not merely exist in the source.")
        settle(host)
        XCTAssertNil(model.selectedIndex)
        XCTAssertNil(model.item)
        let filtered = try searchPickerTitles(host)
        XCTAssertEqual(filtered.filter { $0.contains(" · ") }.count, 1,
            "A5 omitted view filter must leave four mounted entries and fail this delivered picker assertion.")
        XCTAssertTrue(filtered.contains { $0.hasPrefix("0:") })
        XCTAssertFalse(filtered.contains { $0.hasPrefix("1:") })
        let summary = accessibilityStrings(host)
        XCTAssertTrue(summary.contains { $0.contains("Search observed 2 owned items: 1 match.") && $0.contains("Skipped 1 absent and 1 unverified.") && $0.contains("Inspection listed 4 items.") },
            "The mounted count labels must separate searched, skipped and inspected evidence.")
        try press("Clear search", in: host)
        XCTAssertEqual(model.searchQuery, "")
        XCTAssertNil(model.searchResult)
        settle(host)
        let cleared = try searchPickerTitles(host)
        XCTAssertEqual(cleared.filter { $0.contains(" · ") }.count, 4)
        let commands = await probe.recorded()
        XCTAssertEqual(commands, [inspectionArguments(), searchArguments("literal")])
        XCTAssertEqual(window.frame.origin.x, -10000)
        XCTAssertEqual(window.frame.origin.y, -10000)
        print("ARCHIVE_SEARCH A5 query_delivered=true search_calls=1 mounted_picker=\(initial.filter { $0.contains(" · ") }.count)_to_\(filtered.filter { $0.contains(" · ") }.count)_to_\(cleared.filter { $0.contains(" · ") }.count) clear_calls=\(commands.count - 2)")
    }

    func testOffscreenSearchSnapshotRetainsOneInertDocumentAndCountedSearchState() throws {
        _ = NSApplication.shared
        let (inspection, item, search) = try XCTUnwrap(ImportedArchiveBrowserFixture.search())
        let host = NSHostingView(rootView: ImportedArchiveBrowserContent(root: .constant("/fixture/private-archive"),
            operationID: .constant(item.operationID), inspection: inspection, selectedIndex: 0, item: item,
            loading: false, error: nil, connected: true, chooseRoot: {}, inspect: {}, read: {}, select: { _ in }, close: {},
            searchQuery: .constant("source-labelled"), searchResult: search, search: {}, clearSearch: {})
            .environment(\.accessibilityEnabled, true)
            .background(Color(nsColor: .windowBackgroundColor)))
        let window = SearchOffscreenWindow(contentRect: NSRect(x: -10000, y: -10000, width: 760, height: 640),
            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        window.setIsVisible(true)
        settle(host)
        let readers = allViews(host).compactMap { $0 as? NSTextView }.filter { $0.enclosingScrollView != nil }
        XCTAssertEqual(readers.count, 1, "Search must retain the existing one-document rendering doctrine.")
        let reader = try XCTUnwrap(readers.first)
        XCTAssertFalse(reader.isEditable)
        XCTAssertTrue(reader.isSelectable)
        XCTAssertTrue(reader.string.contains("source-labelled external content"))
        reader.textStorage?.enumerateAttribute(.link, in: NSRange(location: 0, length: reader.textStorage?.length ?? 0)) { value, _, _ in XCTAssertNil(value) }
        XCTAssertTrue(accessibilityStrings(host).contains { $0.contains("Search observed 1 owned item: 1 match.") })
        let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
        host.cacheDisplay(in: host.bounds, to: bitmap)
        let png = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
        XCTAssertGreaterThan(png.count, 5000)
        if let path = ProcessInfo.processInfo.environment["COMMANDEM_IMPORTED_SEARCH_TEST_PIXELS"] {
            guard path.hasPrefix("/"), (path as NSString).standardizingPath == path else { throw CocoaError(.fileWriteInvalidFileName) }
            let directory = URL(fileURLWithPath: path, isDirectory: true)
            let values = try directory.resourceValues(forKeys: [.isDirectoryKey, .isSymbolicLinkKey])
            let attributes = try FileManager.default.attributesOfItem(atPath: path)
            let permissions = try XCTUnwrap(attributes[.posixPermissions] as? NSNumber).intValue
            guard values.isDirectory == true, values.isSymbolicLink != true, permissions & 0o077 == 0 else { throw CocoaError(.fileWriteNoPermission) }
            let destination = directory.appendingPathComponent("63-imported-archive-search.png")
            guard !FileManager.default.fileExists(atPath: destination.path) else { throw CocoaError(.fileWriteFileExists) }
            try png.write(to: destination, options: .atomic)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: destination.path)
            XCTAssertEqual(try Data(contentsOf: destination), png)
        }
        XCTAssertEqual(window.frame.origin.x, -10000)
        XCTAssertEqual(window.frame.origin.y, -10000)
    }

    private func assertHeldSearchRefused(edit: String) async throws {
        let probe = SearchCommandProbe(results: [success(try searchInspectionData()), success(try searchEnvelope())], holdAt: 2)
        let model = makeModel(probe)
        await model.inspect()
        model.setSearchQuery(edit == "canonical-query" ? "\u{00e9}" : "literal")
        let task = Task { await model.searchOperation() }
        let held = await probe.waitForHeld()
        XCTAssertTrue(held, "The stale-result negative must reach the actual search await before its edit.")
        guard held else { task.cancel(); await probe.release(); await task.value; return }
        XCTAssertTrue(model.loading)
        switch edit {
        case "query": model.setSearchQuery("replacement")
        case "canonical-query":
            XCTAssertEqual("\u{00e9}", "e\u{0301}", "Calibrate Swift's canonical equality.")
            model.setSearchQuery("e\u{0301}")
        case "root": model.setSelection(root: importedRoot + "-other", operationID: importedOperation)
        case "operation": model.setSelection(root: importedRoot, operationID: importedOtherOperation)
        case "clear": model.clearSearch()
        case "close": model.cancel()
        case "caller-cancel": task.cancel()
        default: XCTFail("Unregistered held-result control")
        }
        await probe.release()
        await task.value
        XCTAssertNil(model.searchResult, "A3 held stale result must not publish after \(edit).")
        XCTAssertNil(model.item)
        XCTAssertNil(model.selectedIndex)
        XCTAssertFalse(model.loading)
        let commands = await probe.recorded()
        XCTAssertEqual(commands.count, 2)
        XCTAssertEqual(commands[1][1], "--search-archive")
        print("ARCHIVE_SEARCH A3 held_delivered=true edit=\(edit) calls=2 stale_published=\(model.searchResult != nil)")
    }

    private func makeModel(_ probe: SearchCommandProbe) -> ImportedArchiveBrowserModel {
        let model = ImportedArchiveBrowserModel(commandemPath: "/fixture/commandem", runner: { await probe.run($0) })
        model.setSelection(root: importedRoot, operationID: importedOperation)
        return model
    }

    private func waitUntil(_ condition: @MainActor () -> Bool) async -> Bool {
        let deadline = ContinuousClock.now + .seconds(2)
        while !condition(), ContinuousClock.now < deadline { try? await Task.sleep(for: .milliseconds(10)) }
        return condition()
    }

    private func settle(_ host: NSView) {
        host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.1))
        host.layoutSubtreeIfNeeded()
        // Match the existing MenuLazinessProbe calibration: layout alone does
        // not materialize native menu adaptors. Render only this owned host.
        if let bitmap = host.bitmapImageRepForCachingDisplay(in: host.bounds) {
            host.cacheDisplay(in: host.bounds, to: bitmap)
            XCTAssertGreaterThan(bitmap.pixelsWide, 0)
            XCTAssertGreaterThan(bitmap.pixelsHigh, 0)
        } else { XCTFail("INVALID_RENDER_INSTRUMENT: owned bitmap unavailable") }
        RunLoop.main.run(until: Date().addingTimeInterval(0.05))
        host.layoutSubtreeIfNeeded()
    }

    private func allViews(_ root: NSView) -> [NSView] { [root] + root.subviews.flatMap(allViews) }

    private func publicValue(_ object: NSObject, _ method: String) -> Any? {
        let selector = NSSelectorFromString(method)
        guard object.responds(to: selector) else { return nil }
        return object.perform(selector)?.takeUnretainedValue()
    }

    private func searchPickerTitles(_ host: NSView) throws -> [String] {
        let pickers = accessibleObjects(host).filter {
            publicValue($0, "accessibilityIdentifier") as? String == "imported-archive.item"
                && publicValue($0, "accessibilityRole") as? String == "AXPopUpButton"
        }
        XCTAssertEqual(pickers.count, 1, "The observed popup role and identifier must belong to one exact mounted node.")
        guard pickers.count == 1 else { throw CocoaError(.featureUnsupported) }
        let picker = try XCTUnwrap(pickers.first)
        let ownerPID = try XCTUnwrap(NSWorkspace.shared.frontmostApplication?.processIdentifier)
        guard ownerPID != ProcessInfo.processInfo.processIdentifier else {
            XCTFail("INVALID_MENU_INSTRUMENT: test process was foreground before the probe")
            throw CocoaError(.featureUnsupported)
        }
        let policy = NSApp.activationPolicy()
        var eventFile: FileHandle?
        if let path = ProcessInfo.processInfo.environment["COMMANDEM_IMPORTED_SEARCH_TEST_PIXELS"] {
            guard path.hasPrefix("/"), (path as NSString).standardizingPath == path else { throw CocoaError(.fileWriteInvalidFileName) }
            let attributes = try FileManager.default.attributesOfItem(atPath: path)
            guard (attributes[.posixPermissions] as? NSNumber)?.intValue == 0o700 else { throw CocoaError(.fileWriteNoPermission) }
            let url = URL(fileURLWithPath: path).appendingPathComponent("menu-events-\(UUID().uuidString).log")
            let descriptor = open(url.path, O_CREAT | O_EXCL | O_NOFOLLOW | O_WRONLY, 0o600)
            guard descriptor >= 0 else { throw CocoaError(.fileWriteUnknown) }
            eventFile = FileHandle(fileDescriptor: descriptor, closeOnDealloc: true)
        }
        defer { try? eventFile?.close() }
        func fact(_ value: String) {
            let bytes = Data(("ARCHIVE_SEARCH MENU " + value + "\n").utf8)
            FileHandle.standardOutput.write(bytes)
            eventFile?.write(bytes)
        }
        fact("baseline_policy=\(policy.rawValue) active=\(NSApp.isActive) key=\(NSApp.keyWindow != nil)")
        guard policy == .prohibited, !NSApp.isActive, NSApp.keyWindow == nil else {
            XCTFail("INVALID_MENU_INSTRUMENT: require an already prohibited inactive keyless test process")
            throw CocoaError(.featureUnsupported)
        }
        let probe = SearchMenuObservation()
        let began = NotificationCenter.default.addObserver(forName: NSMenu.didBeginTrackingNotification,
            object: nil, queue: nil) { note in
                MainActor.assumeIsolated {
                    guard let menu = note.object as? NSMenu else { return }
                    fact("tracking_began")
                    probe.menus.append(menu)
                    if probe.menus.count == 1, menu.items.count <= 257 {
                        probe.titles = menu.items.map(\.title)
                    }
                    // Begin notification precedes the tracking loop. Only
                    // cancel once that loop services its event-tracking mode.
                    RunLoop.current.perform(inModes: [.eventTracking]) {
                        MainActor.assumeIsolated {
                            fact("tracking_mode_cancel")
                            menu.cancelTrackingWithoutAnimation()
                        }
                    }
                }
            }
        let ended = NotificationCenter.default.addObserver(forName: NSMenu.didEndTrackingNotification,
            object: nil, queue: nil) { note in
                MainActor.assumeIsolated {
                    if let menu = note.object as? NSMenu { probe.ended.insert(ObjectIdentifier(menu)); fact("tracking_ended") }
                }
            }
        let activated = NSWorkspace.shared.notificationCenter.addObserver(forName: NSWorkspace.didActivateApplicationNotification,
            object: nil, queue: .main) { note in
                MainActor.assumeIsolated {
                    if let app = note.userInfo?[NSWorkspace.applicationUserInfoKey] as? NSRunningApplication,
                       app.processIdentifier != ownerPID { probe.activated = true }
                }
            }
        let keyed = NotificationCenter.default.addObserver(forName: NSWindow.didBecomeKeyNotification,
            object: nil, queue: .main) { _ in MainActor.assumeIsolated { probe.keyed = true } }
        defer {
            for menu in probe.menus where !probe.ended.contains(ObjectIdentifier(menu)) { menu.cancelTrackingWithoutAnimation() }
            NotificationCenter.default.removeObserver(began)
            NotificationCenter.default.removeObserver(ended)
            NotificationCenter.default.removeObserver(keyed)
            NSWorkspace.shared.notificationCenter.removeObserver(activated)
        }
        let cancelTimer = Timer(timeInterval: 0.1, repeats: true) { _ in
            MainActor.assumeIsolated {
                for menu in probe.menus where !probe.ended.contains(ObjectIdentifier(menu)) {
                    fact("tracking_timer_cancel")
                    menu.cancelTrackingWithoutAnimation()
                }
            }
        }
        RunLoop.main.add(cancelTimer, forMode: .eventTracking)
        defer { cancelTimer.invalidate() }
        let dynamic: AnyObject = picker
        guard dynamic.isAccessibilitySelectorAllowed?(NSSelectorFromString("accessibilityPerformPress")) == true else {
            XCTFail("INVALID_MENU_INSTRUMENT: popup press unavailable")
            throw CocoaError(.featureUnsupported)
        }
        fact("press_attempt")
        let delivered = dynamic.accessibilityPerformPress?() == true
        fact("press_returned=\(delivered)")
        guard delivered else { XCTFail("INVALID_MENU_INSTRUMENT: popup press not delivered"); throw CocoaError(.featureUnsupported) }
        settle(host)
        XCTAssertEqual(probe.menus.count, 1, "Exactly one actual menu must be observed; no synthetic roster fallback.")
        XCTAssertFalse(probe.titles.isEmpty, "Missing menu is INVALID calibration, not a filter failure.")
        XCTAssertTrue(probe.menus.allSatisfy { probe.ended.contains(ObjectIdentifier($0)) }, "Every observed menu must end tracking.")
        XCTAssertFalse(probe.activated)
        XCTAssertFalse(probe.keyed)
        XCTAssertEqual(NSWorkspace.shared.frontmostApplication?.processIdentifier, ownerPID)
        XCTAssertEqual(NSApp.activationPolicy(), policy)
        XCTAssertFalse(NSApp.isActive)
        XCTAssertNil(NSApp.keyWindow)
        print("ARCHIVE_SEARCH actual_menu_count=\(probe.menus.count) ended=\(probe.ended.count) activation=\(probe.activated) key=\(probe.keyed)")
        return probe.titles
    }

    private func accessibleObjects(_ host: NSView) -> [NSObject] {
        var queue: [Any] = [host], seen = Set<ObjectIdentifier>(), result: [NSObject] = []
        while !queue.isEmpty, seen.count < 1000 {
            guard let object = queue.removeFirst() as? NSObject, seen.insert(ObjectIdentifier(object)).inserted else { continue }
            result.append(object)
            if let ax = object as? any NSAccessibilityProtocol {
                queue += ax.accessibilityChildren() ?? []
                queue += ax.accessibilityContents() ?? []
            } else {
                queue += (object as AnyObject).accessibilityChildren?() ?? []
            }
            queue += object.accessibilityAttributeValue(.children) as? [Any] ?? []
            if let view = object as? NSView { queue += view.subviews }
        }
        return result
    }

    private func accessibilityStrings(_ host: NSView) -> [String] {
        accessibleObjects(host).flatMap { object -> [String] in
            if let ax = object as? any NSAccessibilityProtocol {
                return [ax.accessibilityLabel(), ax.accessibilityTitle(), ax.accessibilityValue() as? String].compactMap { $0 }
            }
            let ax: AnyObject = object
            let value = publicValue(object, "accessibilityValue")
            return [ax.accessibilityLabel?(), ax.accessibilityTitle?(),
                    (value as? String) ?? (value as? NSAttributedString)?.string].compactMap { $0 }
        }
    }

    private func press(_ label: String, in host: NSView) throws {
        let matches = accessibleObjects(host).filter { object in
            if let ax = object as? any NSAccessibilityProtocol {
                return ax.accessibilityRole() == .button && [ax.accessibilityLabel(), ax.accessibilityTitle()].contains(label)
            }
            let ax: AnyObject = object
            return ax.accessibilityRole?() == .button && [ax.accessibilityLabel?(), ax.accessibilityTitle?()].contains(label)
        }
        XCTAssertEqual(matches.count, 1, "Mounted explicit button must exist uniquely.")
        let button = try XCTUnwrap(matches.first)
        if let ax = button as? any NSAccessibilityProtocol {
            XCTAssertTrue(ax.isAccessibilityEnabled())
            XCTAssertTrue(ax.accessibilityPerformPress(), "Mounted AX press must actually be delivered.")
        } else { XCTAssertTrue((button as AnyObject).accessibilityPerformPress?() == true) }
        settle(host)
    }
}

@MainActor
private final class SearchMenuObservation {
    var menus: [NSMenu] = []
    var ended = Set<ObjectIdentifier>()
    var titles: [String] = []
    var activated = false
    var keyed = false
}

private final class SearchOffscreenWindow: NSWindow {
    override var canBecomeKey: Bool { false }
    override var canBecomeMain: Bool { false }
    override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
        NSRect(origin: NSPoint(x: -10000, y: -10000), size: frameRect.size)
    }
}

private actor SearchCommandProbe {
    let results: [ImportedArchiveBrowserTransport.Result]
    let holdAt: Int?
    private var commands: [[String]] = []
    private var completion: CheckedContinuation<ImportedArchiveBrowserTransport.Result, Never>?
    private var released = false
    init(results: [ImportedArchiveBrowserTransport.Result], holdAt: Int? = nil) { self.results = results; self.holdAt = holdAt }
    func run(_ arguments: [String]) async -> ImportedArchiveBrowserTransport.Result {
        commands.append(arguments)
        let index = commands.count - 1
        if commands.count == holdAt, !released { return await withCheckedContinuation { completion = $0 } }
        guard !results.isEmpty else { return .init(ok: false, output: Data(), exitCode: 99) }
        return results[min(index, results.count - 1)]
    }
    func recorded() -> [[String]] { commands }
    func waitForHeld() async -> Bool {
        let deadline = ContinuousClock.now + .seconds(2)
        while completion == nil, ContinuousClock.now < deadline { try? await Task.sleep(for: .milliseconds(5)) }
        return completion != nil
    }
    func release() { released = true; completion?.resume(returning: results[(holdAt ?? 1) - 1]); completion = nil }
}

private func success(_ data: Data) -> ImportedArchiveBrowserTransport.Result { .init(ok: true, output: data, exitCode: 0) }
private func inspectionArguments() -> [String] { ["import", "--inspect-archive", importedRoot, "--operation-id", importedOperation, "--json"] }
private func searchArguments(_ query: String) -> [String] { ["import", "--search-archive", importedRoot, "--operation-id", importedOperation, "--query", query, "--json"] }

private func searchInspectionData() throws -> Data {
    let items: [[String: Any]] = (0..<4).map { index in
        var value: [String: Any] = ["index": index, "archive_id": index == 0 ? importedArchiveID : String(repeating: String(index + 3), count: 64),
            "disposition": "create", "state": index < 2 ? "owned_matching" : index == 2 ? "unverified_present" : "absent"]
        if index < 2 { value["ownership_operation_id"] = importedOperation }
        return value
    }
    return try importedEncode(["format": "commandem.archive-operation-inspection", "schema_version": 1, "mode": "read_only",
        "inspection": ["operation_id": importedOperation, "completion_recorded": true, "items": items]])
}
private func searchInspection() throws -> ImportedArchiveInspection { try ImportedArchiveInspection.decode(searchInspectionData(), operationID: importedOperation) }

private func searchMatch(index: Int, kind: String = "document") throws -> [String: Any] {
    let read = try importedReadObject(kind: kind)
    let item = try XCTUnwrap(read["item"] as? [String: Any])
    let record = try XCTUnwrap(item["record"] as? [String: Any])
    let content = try XCTUnwrap(record[kind == "rule" ? "rule" : "conversation"] as? [String: Any])
    var value: [String: Any] = ["index": index, "archive_id": index == 0 ? importedArchiveID : String(repeating: String(index + 3), count: 64),
        "ownership_operation_id": importedOperation, "platform": "cursor", "parser": record["parser"]!,
        "kind": kind == "rule" ? "rule" : "conversation", "fidelity": content["fidelity"]!]
    if kind != "rule" { value["representation"] = kind }
    return value
}
private func searchEnvelope(indices: [Int] = [0], kind: String = "document") throws -> Data { try searchEnvelope(matches: indices.map { try searchMatch(index: $0, kind: kind) }) }
private func searchEnvelope(matches: [[String: Any]]) throws -> Data {
    try importedEncode(["format": "commandem.external-archive-search", "schema_version": 1, "mode": "read_only",
        "search": ["operation_id": importedOperation, "matches": matches,
            "summary": ["total_items": 4, "searched_items": 2, "skipped_absent": 1, "skipped_unverified": 1, "matched_items": matches.count]]])
}

private func searchBadEnvelope(_ mutation: String) throws -> Data {
    var object = try XCTUnwrap(JSONSerialization.jsonObject(with: searchEnvelope()) as? [String: Any])
    var search = try XCTUnwrap(object["search"] as? [String: Any])
    var summary = try XCTUnwrap(search["summary"] as? [String: Any])
    var matches = try XCTUnwrap(search["matches"] as? [[String: Any]])
    switch mutation {
    case "format": object["format"] = "native.session"
    case "schema": object["schema_version"] = 2
    case "mode": object["mode"] = "write"
    case "operation": search["operation_id"] = importedOtherOperation
    case "total": summary["total_items"] = 5
    case "negative": summary["searched_items"] = -1
    case "oversum": summary["skipped_absent"] = 2
    case "match-count": summary["matched_items"] = 0
    case "matched-over-searched": summary["searched_items"] = 0; summary["skipped_absent"] = 3
    case "fraction": summary["total_items"] = 4.5
    case "unknown-root": object["body"] = "private-unknown-field"
    case "unknown-search": search["query"] = "private-unknown-field"
    case "unknown-summary": summary["unclassified"] = 1
    case "unknown-match": matches[0]["body"] = "private-unknown-field"
    case "parser-extra": matches[0]["parser"] = ["id": "synthetic-parser", "version": "v1", "owner": "unadmitted"]
    case "fidelity-extra":
        var fields = try XCTUnwrap(matches[0]["fidelity"] as? [[String: Any]]); fields[0]["evidence"] = "unadmitted"; matches[0]["fidelity"] = fields
    case "bad-platform": matches[0]["platform"] = "invalid platform"
    case "out-of-range": matches[0]["index"] = 4
    case "unverified-index": matches[0] = try searchMatch(index: 2)
    case "absent-index": matches[0] = try searchMatch(index: 3)
    case "duplicate-index": matches.append(matches[0]); summary["matched_items"] = 2
    case "unordered-index": matches = [try searchMatch(index: 1), try searchMatch(index: 0)]; summary["matched_items"] = 2
    case "representation": matches[0]["representation"] = "native-session"
    case "kind": matches[0]["kind"] = "native-session"
    case "fidelity-missing": matches[0]["fidelity"] = []
    case "fidelity-duplicate":
        var fields = try XCTUnwrap(matches[0]["fidelity"] as? [[String: Any]]); fields[1] = fields[0]; matches[0]["fidelity"] = fields
    case "fidelity-contradiction":
        var fields = try XCTUnwrap(matches[0]["fidelity"] as? [[String: Any]]); fields[0]["grade"] = "preserved"; fields[0]["losses"] = []; matches[0]["fidelity"] = fields
    case "null-matches": break
    default: XCTFail("Unregistered envelope mutation")
    }
    search["summary"] = summary
    if mutation == "null-matches" { search["matches"] = NSNull() }
    else { search["matches"] = matches }
    object["search"] = search
    return try importedEncode(object)
}

private struct SearchReceiverFixture {
    let directory: URL
    init() throws {
        directory = FileManager.default.temporaryDirectory.appendingPathComponent("imported-search-receiver-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
    }
    func write(_ name: String, data: Data) throws -> URL {
        let path = directory.appendingPathComponent(name)
        try data.write(to: path, options: .atomic)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: path.path)
        return path
    }
    func script(_ body: String) throws -> URL {
        let binary = try write("receiver", data: Data(("#!/bin/sh\n" + body + "\n").utf8))
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: binary.path)
        return binary
    }
    func quote(_ value: String) -> String { "'" + value.replacingOccurrences(of: "'", with: "'\\''") + "'" }
    func remove() { try? FileManager.default.removeItem(at: directory) }
}
