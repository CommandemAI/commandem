import Combine
import Foundation
import XCTest
@testable import CommandemMenuBar

/// Controller tests use a fake repository with exact lease ownership. Production
/// ThemeStore/.active/UserDefaults persistence is covered by separate integration
/// controls; these tests never mutate any of those global surfaces.
@MainActor
final class ThemePreviewSessionTests: XCTestCase {
    @MainActor
    private final class Repository {
        let palettes: [String: LoadedTheme]
        var catalogChoices: [ThemeStore.Choice]
        var catalogError: Error?
        var durableID: String
        var durablePalette: LoadedTheme?
        var owner: UUID?
        var previewIsActive = false
        var previewPalette: LoadedTheme?
        var previewIDs: [String?] = []
        var persistIDs: [String] = []
        var releaseIDs: [UUID] = []
        var persistError: Error?
        var paletteErrors: [String: Error] = [:]
        var heldPalettes = Set<String>()
        var paletteWaiters: [String: CheckedContinuation<LoadedTheme, Error>] = [:]
        var paletteArrived: [String: XCTestExpectation] = [:]
        var holdCatalog = false
        var catalogWaiter: CheckedContinuation<ThemePreviewSession.Catalog, Error>?
        var catalogArrived: XCTestExpectation?
        var holdPersist = false
        var persistWaiter: CheckedContinuation<Void, Error>?
        var persistArrived: XCTestExpectation?

        var current: LoadedTheme? { previewIsActive ? previewPalette : durablePalette }

        init(activeID: String = "") {
            let values = ["a": Self.palette("A", background: "#152031", appearance: "dark"),
                        "b": Self.palette("B", background: "#F8F1E2", appearance: "light"),
                        "c": Self.palette("C", background: "#38223F", appearance: "dark")]
            palettes = values
            catalogChoices = ["a", "b", "c"].map { id in
                let palette = values[id]!
                return ThemeStore.Choice(id: id, name: palette.name,
                    appearance: palette.appearance, accent: palette.accent,
                    source: "commandem:builtin")
            }
            durableID = activeID
            durablePalette = values[activeID]
        }

        private static func palette(_ name: String, background: String, appearance: String) -> LoadedTheme {
            LoadedTheme(name: name, appearance: appearance, background: background,
                foreground: "#808080", accent: "#387CBA", editorBackground: background,
                editorForeground: "#808080", terminalBackground: background,
                terminalForeground: "#808080", ansi: Array(repeating: "#808080", count: 16),
                status: nil, syntax: SyntaxColors(comment: "#808080", string: "#808080",
                    keyword: "#808080", number: "#808080", function: "#808080", type: "#808080",
                    variable: "#808080", constant: "#808080"),
                surfaces: ThemeSurfaces(base: background, surface: background,
                    elevated: background, sidebar: background, inset: background), chrome: nil)
        }

        func dependencies() -> ThemePreviewSession.Dependencies {
            ThemePreviewSession.Dependencies(
                catalog: { [self] in
                    catalogArrived?.fulfill()
                    if holdCatalog {
                        return try await withCheckedThrowingContinuation { catalogWaiter = $0 }
                    }
                    if let catalogError { throw catalogError }
                    return .init(choices: catalogChoices, activeID: durableID)
                },
                palette: { [self] id in
                    paletteArrived[id]?.fulfill()
                    if heldPalettes.contains(id) {
                        return try await withCheckedThrowingContinuation { paletteWaiters[id] = $0 }
                    }
                    if let error = paletteErrors[id] { throw error }
                    guard let palette = palettes[id] else { throw ThemePreviewSession.Failure("Missing palette") }
                    return palette
                },
                acquire: { [self] in
                    let token = UUID()
                    owner = token
                    previewIsActive = false
                    previewPalette = nil
                    return token
                },
                owns: { [self] token in owner == token },
                preview: { [self] token, palette in
                    guard owner == token else { return false }
                    previewIsActive = true
                    previewPalette = palette
                    previewIDs.append(palette?.name)
                    return true
                },
                release: { [self] token in
                    releaseIDs.append(token)
                    guard owner == token else { return }
                    owner = nil
                    previewIsActive = false
                    previewPalette = nil
                },
                persist: { [self] token, id in
                    persistIDs.append(id)
                    persistArrived?.fulfill()
                    if holdPersist {
                        try await withCheckedThrowingContinuation { persistWaiter = $0 }
                    }
                    if let persistError { throw persistError }
                    guard owner == token else { throw ThemePreviewSession.Failure("Lease no longer owned") }
                    durableID = id
                    durablePalette = palettes[id]
                    previewIsActive = false
                    previewPalette = nil
                    owner = nil
                })
        }

        func completePalette(_ id: String) throws {
            let waiter = try XCTUnwrap(paletteWaiters.removeValue(forKey: id), "palette input must actually arrive")
            let palette = try XCTUnwrap(palettes[id])
            waiter.resume(returning: palette)
        }

        /// Never abandon a continuation on a failed assertion. Cancelling a Task
        /// does not resume a deliberately cancellation-oblivious fake transport.
        func releaseAll() {
            let abandoned = ThemePreviewSession.Failure("Fixture teardown")
            let waiters = Array(paletteWaiters.values)
            paletteWaiters.removeAll()
            waiters.forEach { $0.resume(throwing: abandoned) }
            catalogWaiter?.resume(throwing: abandoned); catalogWaiter = nil
            persistWaiter?.resume(throwing: abandoned); persistWaiter = nil
        }
    }

    private func awaitReady(_ session: ThemePreviewSession,
                            file: StaticString = #filePath, line: UInt = #line) async {
        let ready = expectation(description: "selected production session publishes ready")
        let observation = session.$previewReady.filter { $0 }.prefix(1).sink { _ in ready.fulfill() }
        await fulfillment(of: [ready], timeout: 2)
        withExtendedLifetime(observation) {}
        XCTAssertTrue(session.previewReady, file: file, line: line)
        XCTAssertFalse(session.loading, file: file, line: line)
    }

    private func awaitError(_ session: ThemePreviewSession) async {
        let failed = expectation(description: "selected production session publishes error")
        let observation = session.$error.compactMap { $0 }.prefix(1).sink { _ in failed.fulfill() }
        await fulfillment(of: [failed], timeout: 2)
        withExtendedLifetime(observation) {}
        XCTAssertNotNil(session.error)
    }

    func testPreviewDoesNotPersistAndCancelRestoresAuthoredTheme() async {
        let repository = Repository(activeID: "a")
        let session = ThemePreviewSession(dependencies: repository.dependencies())
        defer { repository.releaseAll(); _ = session.cancel() }
        await session.begin(); await awaitReady(session)
        session.select("b"); await awaitReady(session)
        XCTAssertEqual(repository.current, repository.palettes["b"])
        XCTAssertEqual(repository.durableID, "a")
        XCTAssertEqual(repository.durablePalette, repository.palettes["a"])
        XCTAssertEqual(repository.persistIDs, [])
        XCTAssertTrue(session.cancel())
        XCTAssertEqual(repository.current, repository.palettes["a"])
        XCTAssertEqual(repository.persistIDs, [])
        XCTAssertTrue(session.closed)
        XCTAssertNil(repository.owner)
    }

    func testSystemDefaultPreviewIsExplicitNilAndCancelRestoresAuthoredTheme() async {
        let repository = Repository(activeID: "a")
        let session = ThemePreviewSession(dependencies: repository.dependencies())
        defer { repository.releaseAll(); _ = session.cancel() }
        await session.begin(); await awaitReady(session)
        session.select("")
        XCTAssertTrue(repository.previewIsActive)
        XCTAssertNil(repository.current, "explicit preset preview must not fall through to durable A")
        XCTAssertTrue(session.canKeep)
        XCTAssertEqual(repository.durableID, "a")
        XCTAssertTrue(session.cancel())
        XCTAssertEqual(repository.current, repository.palettes["a"])
    }

    func testCancelFromAuthoredPreviewRestoresOriginalSystemDefault() async {
        let repository = Repository()
        let session = ThemePreviewSession(dependencies: repository.dependencies())
        defer { repository.releaseAll(); _ = session.cancel() }
        await session.begin()
        XCTAssertNil(repository.current)
        session.select("b"); await awaitReady(session)
        XCTAssertEqual(repository.current, repository.palettes["b"])
        XCTAssertTrue(session.cancel())
        XCTAssertFalse(repository.previewIsActive)
        XCTAssertNil(repository.current)
        XCTAssertEqual(repository.durableID, "")
        XCTAssertEqual(repository.persistIDs, [])
    }

    func testKeepPersistsExactlyOneSelectedIDAndReopenUsesDurableChoice() async {
        let repository = Repository()
        let session = ThemePreviewSession(dependencies: repository.dependencies())
        defer { repository.releaseAll(); _ = session.cancel() }
        await session.begin()
        session.select("b"); await awaitReady(session)
        let kept = await session.keep()
        XCTAssertTrue(kept)
        XCTAssertEqual(repository.persistIDs, ["b"])
        XCTAssertEqual(repository.durableID, "b")
        XCTAssertNil(repository.owner)
        XCTAssertFalse(repository.previewIsActive)
        XCTAssertTrue(session.closed)
        let repeatedKeep = await session.keep()
        XCTAssertFalse(repeatedKeep)
        XCTAssertEqual(repository.persistIDs, ["b"])
        let reopened = ThemePreviewSession(dependencies: repository.dependencies())
        defer { _ = reopened.cancel() }
        await reopened.begin(); await awaitReady(reopened)
        XCTAssertEqual(reopened.selectedID, "b")
        XCTAssertEqual(repository.current, repository.palettes["b"])
    }

    func testKeepSystemDefaultPersistsEmptyIDAndDoesNotPersistDuringPreview() async {
        let repository = Repository(activeID: "a")
        let session = ThemePreviewSession(dependencies: repository.dependencies())
        defer { repository.releaseAll(); _ = session.cancel() }
        await session.begin(); await awaitReady(session)
        session.select("")
        XCTAssertEqual(repository.persistIDs, [])
        let kept = await session.keep()
        XCTAssertTrue(kept)
        XCTAssertEqual(repository.persistIDs, [""])
        XCTAssertEqual(repository.durableID, "")
        XCTAssertNil(repository.current)
    }

    func testFailedKeepRemainsPreviewedAndSupportsRetry() async {
        let repository = Repository(activeID: "a")
        let session = ThemePreviewSession(dependencies: repository.dependencies())
        defer { repository.releaseAll(); _ = session.cancel() }
        await session.begin(); await awaitReady(session)
        session.select("b"); await awaitReady(session)
        repository.persistError = ThemePreviewSession.Failure("Synthetic write refused")
        let failedKeep = await session.keep()
        XCTAssertFalse(failedKeep)
        XCTAssertEqual(repository.durableID, "a")
        XCTAssertEqual(repository.current, repository.palettes["b"])
        XCTAssertEqual(session.error, "Synthetic write refused")
        XCTAssertFalse(session.closed)
        XCTAssertFalse(session.saving)
        XCTAssertTrue(session.canKeep)
        repository.persistError = nil
        let retry = await session.keep()
        XCTAssertTrue(retry)
        XCTAssertEqual(repository.persistIDs, ["b", "b"])
        XCTAssertEqual(repository.durableID, "b")
        XCTAssertNil(session.error)
    }

    func testCancelAfterFailedKeepStillRestoresOriginalTheme() async {
        let repository = Repository(activeID: "a")
        let session = ThemePreviewSession(dependencies: repository.dependencies())
        defer { repository.releaseAll(); _ = session.cancel() }
        await session.begin(); await awaitReady(session)
        session.select("b"); await awaitReady(session)
        repository.persistError = ThemePreviewSession.Failure("Synthetic write refused")
        let kept = await session.keep()
        XCTAssertFalse(kept)
        XCTAssertTrue(session.cancel())
        XCTAssertEqual(repository.current, repository.palettes["a"])
        XCTAssertEqual(repository.durableID, "a")
    }

    func testInFlightKeepRejectsDuplicateKeepSelectionAndCancellation() async throws {
        let repository = Repository()
        let session = ThemePreviewSession(dependencies: repository.dependencies())
        defer { repository.releaseAll(); _ = session.cancel() }
        await session.begin()
        session.select("b"); await awaitReady(session)
        repository.holdPersist = true
        let arrived = expectation(description: "real session persistence request arrived")
        repository.persistArrived = arrived
        let saving = Task { await session.keep() }
        await fulfillment(of: [arrived], timeout: 2)
        let waiter = try XCTUnwrap(repository.persistWaiter)
        XCTAssertTrue(session.saving)
        XCTAssertFalse(session.canKeep)
        XCTAssertFalse(session.cancel(), "an in-flight external mutation cannot honestly be cancelled")
        session.select("c"); session.cycle(1)
        XCTAssertEqual(session.selectedID, "b")
        let repeatedKeep = await session.keep()
        XCTAssertFalse(repeatedKeep)
        XCTAssertEqual(repository.persistIDs, ["b"])
        repository.persistWaiter = nil
        waiter.resume()
        let kept = await saving.value
        XCTAssertTrue(kept)
        XCTAssertTrue(session.closed)
        XCTAssertFalse(session.saving)
        XCTAssertEqual(repository.durableID, "b")
    }

    func testLastSelectionWinsWhenOlderPaletteCompletesAfterNewerPalette() async throws {
        let repository = Repository()
        let session = ThemePreviewSession(dependencies: repository.dependencies())
        defer { repository.releaseAll(); _ = session.cancel() }
        await session.begin()
        repository.heldPalettes = ["b", "c"]
        let b = expectation(description: "B palette input delivered")
        let c = expectation(description: "C palette input delivered")
        repository.paletteArrived = ["b": b, "c": c]
        let oldLoad = try XCTUnwrap(session.select("b"))
        await fulfillment(of: [b], timeout: 2)
        let newLoad = try XCTUnwrap(session.select("c"))
        await fulfillment(of: [c], timeout: 2)
        try repository.completePalette("c"); await newLoad.value
        await awaitReady(session)
        XCTAssertEqual(session.selectedID, "c")
        XCTAssertEqual(repository.current, repository.palettes["c"])
        let previewsBeforeOldCompletion = repository.previewIDs
        try repository.completePalette("b")
        // Await the exact production Task, proving its late-result guard ran.
        await oldLoad.value
        XCTAssertEqual(session.selectedID, "c")
        XCTAssertEqual(repository.current, repository.palettes["c"])
        XCTAssertEqual(repository.previewIDs, previewsBeforeOldCompletion)
        XCTAssertEqual(repository.persistIDs, [])
    }

    func testCancellationRejectsLatePaletteEvenWhenTransportIgnoresTaskCancellation() async throws {
        let repository = Repository(activeID: "a")
        let session = ThemePreviewSession(dependencies: repository.dependencies())
        defer { repository.releaseAll(); _ = session.cancel() }
        await session.begin(); await awaitReady(session)
        repository.heldPalettes = ["b"]
        let b = expectation(description: "B palette input delivered")
        repository.paletteArrived["b"] = b
        let load = try XCTUnwrap(session.select("b"))
        await fulfillment(of: [b], timeout: 2)
        XCTAssertTrue(session.cancel())
        let previewCount = repository.previewIDs.count
        try repository.completePalette("b")
        await load.value
        XCTAssertTrue(session.closed)
        XCTAssertEqual(repository.current, repository.palettes["a"])
        XCTAssertEqual(repository.previewIDs.count, previewCount)
        XCTAssertNil(repository.owner)
    }

    func testCancelledCatalogueCannotPublishChoicesOrPreviewAfterArrival() async throws {
        let repository = Repository()
        repository.holdCatalog = true
        let arrived = expectation(description: "catalogue input delivered")
        repository.catalogArrived = arrived
        let session = ThemePreviewSession(dependencies: repository.dependencies())
        defer { repository.releaseAll(); _ = session.cancel() }
        let begin = Task { await session.begin() }
        await fulfillment(of: [arrived], timeout: 2)
        let waiter = try XCTUnwrap(repository.catalogWaiter)
        XCTAssertTrue(session.cancel())
        repository.catalogWaiter = nil
        waiter.resume(returning: .init(choices: repository.catalogChoices, activeID: "b"))
        await begin.value
        XCTAssertFalse(session.hasCatalog)
        XCTAssertEqual(session.choices, [])
        XCTAssertEqual(repository.previewIDs.count, 0)
        XCTAssertNil(repository.owner)
    }

    func testOldSessionCannotReleaseOrOverwriteNewSessionLease() async throws {
        let repository = Repository()
        let old = ThemePreviewSession(dependencies: repository.dependencies())
        defer { repository.releaseAll(); _ = old.cancel() }
        await old.begin()
        repository.heldPalettes = ["b"]
        let arrived = expectation(description: "old B input delivered")
        repository.paletteArrived["b"] = arrived
        let load = try XCTUnwrap(old.select("b"))
        await fulfillment(of: [arrived], timeout: 2)
        let fresh = ThemePreviewSession(dependencies: repository.dependencies())
        defer { _ = fresh.cancel() }
        await fresh.begin()
        fresh.select("c"); await awaitReady(fresh)
        let owner = repository.owner
        XCTAssertNotNil(owner)
        XCTAssertTrue(old.cancel())
        try repository.completePalette("b")
        await load.value
        XCTAssertEqual(repository.owner, owner)
        XCTAssertEqual(repository.current, repository.palettes["c"])
        XCTAssertEqual(fresh.selectedID, "c")
        XCTAssertTrue(fresh.canKeep)
    }

    func testUnavailablePaletteKeepsLastValidPreviewAndCannotBeSaved() async {
        let repository = Repository(activeID: "a")
        let session = ThemePreviewSession(dependencies: repository.dependencies())
        defer { repository.releaseAll(); _ = session.cancel() }
        await session.begin(); await awaitReady(session)
        repository.paletteErrors["b"] = ThemePreviewSession.Failure("Synthetic palette malformed")
        session.select("b"); await awaitError(session)
        XCTAssertEqual(session.selectedID, "b")
        XCTAssertFalse(session.previewReady)
        XCTAssertFalse(session.canKeep)
        XCTAssertFalse(session.loading)
        XCTAssertEqual(repository.current, repository.palettes["a"])
        let kept = await session.keep()
        XCTAssertFalse(kept)
        XCTAssertEqual(repository.persistIDs, [])
        repository.paletteErrors["b"] = nil
        session.select("b"); await awaitReady(session)
        XCTAssertNil(session.error)
        XCTAssertEqual(repository.current, repository.palettes["b"])
    }

    func testCatalogueFailureIsNotSuccessfulEmptyCatalogue() async {
        let repository = Repository()
        repository.catalogError = ThemePreviewSession.Failure("Synthetic catalogue unavailable")
        let session = ThemePreviewSession(dependencies: repository.dependencies())
        defer { repository.releaseAll(); _ = session.cancel() }
        await session.begin()
        XCTAssertEqual(session.error, "Synthetic catalogue unavailable")
        XCTAssertFalse(session.hasCatalog)
        XCTAssertFalse(session.canKeep)
        XCTAssertFalse(session.loading)
        session.cycle(1)
        XCTAssertEqual(repository.previewIDs.count, 0)
        XCTAssertTrue(session.cancel())
    }

    func testCatalogueRetryRecoversWithoutPersistingOrRetainingFailedLease() async {
        let repository = Repository()
        repository.catalogError = ThemePreviewSession.Failure("Synthetic catalogue unavailable")
        let session = ThemePreviewSession(dependencies: repository.dependencies())
        defer { repository.releaseAll(); _ = session.cancel() }
        await session.begin()
        let failedOwner = repository.owner
        XCTAssertNotNil(failedOwner)
        XCTAssertFalse(session.hasCatalog)
        XCTAssertNotNil(session.error)
        repository.catalogError = nil
        await session.retryCatalog()
        XCTAssertTrue(session.hasCatalog)
        XCTAssertTrue(session.canKeep)
        XCTAssertNil(session.error)
        XCTAssertNotEqual(repository.owner, failedOwner)
        XCTAssertTrue(repository.releaseIDs.contains { $0 == failedOwner })
        XCTAssertEqual(repository.persistIDs, [])
        XCTAssertEqual(session.orderedIDs, ["", "a", "b", "c"])
    }

    func testEmptyCatalogueAllowsOnlyExplicitDefaultWithoutIndexFailure() async {
        let repository = Repository()
        repository.catalogChoices = []
        let session = ThemePreviewSession(dependencies: repository.dependencies())
        defer { repository.releaseAll(); _ = session.cancel() }
        await session.begin()
        XCTAssertTrue(session.hasCatalog)
        XCTAssertEqual(session.orderedIDs, [""])
        session.cycle(1); session.cycle(-1)
        XCTAssertEqual(session.selectedID, "")
        XCTAssertTrue(session.canKeep)
        XCTAssertNil(session.error)
        XCTAssertEqual(repository.persistIDs, [])
    }

    func testCycleWrapIncludesDefaultAndUnknownSelectionIsIgnored() async {
        let repository = Repository()
        let session = ThemePreviewSession(dependencies: repository.dependencies())
        defer { repository.releaseAll(); _ = session.cancel() }
        await session.begin()
        XCTAssertEqual(session.orderedIDs, ["", "a", "b", "c"])
        session.cycle(-1); await awaitReady(session)
        XCTAssertEqual(session.selectedID, "c")
        session.cycle(1)
        XCTAssertEqual(session.selectedID, "")
        XCTAssertNil(repository.current)
        session.cycle(2); await awaitReady(session)
        XCTAssertEqual(session.selectedID, "b")
        let current = repository.current
        session.select("not-a-catalogue-id")
        XCTAssertEqual(session.selectedID, "b")
        XCTAssertEqual(repository.current, current)
        XCTAssertEqual(repository.persistIDs, [])
    }

    func testDuplicateStableIDsAreRemovedWithoutCollapsingDistinctNames() async {
        let repository = Repository()
        repository.catalogChoices = [
            .init(id: "a", name: "Same display name", appearance: "dark", accent: "#387CBA", source: "import:one"),
            .init(id: "b", name: "Same display name", appearance: "light", accent: "#387CBA", source: "import:two"),
            .init(id: "a", name: "Duplicate a", appearance: "dark", accent: "#387CBA", source: "import:one"),
            .init(id: "", name: "Invalid default impostor", appearance: "dark", accent: "#387CBA", source: "")]
        let session = ThemePreviewSession(dependencies: repository.dependencies())
        defer { repository.releaseAll(); _ = session.cancel() }
        await session.begin()
        XCTAssertEqual(session.orderedIDs, ["", "a", "b"])
        XCTAssertEqual(session.choices.map(\.name), ["Same display name", "Same display name"])
        session.select("b"); await awaitReady(session)
        let kept = await session.keep()
        XCTAssertTrue(kept)
        XCTAssertEqual(repository.persistIDs, ["b"])
    }

    func testMissingActivePaletteIsReportedRatherThanResetToDefault() async {
        let repository = Repository(activeID: "a")
        repository.catalogChoices.removeAll { $0.id == "a" }
        let session = ThemePreviewSession(dependencies: repository.dependencies())
        defer { repository.releaseAll(); _ = session.cancel() }
        await session.begin()
        XCTAssertFalse(session.hasCatalog)
        XCTAssertFalse(session.canKeep)
        XCTAssertNotNil(session.error)
        XCTAssertEqual(repository.current, repository.palettes["a"])
        XCTAssertEqual(repository.previewIDs.count, 0)
        XCTAssertEqual(repository.persistIDs, [])
    }

    func testLostLeaseCannotPersistAndCannotReleaseNewOwner() async {
        let repository = Repository()
        let session = ThemePreviewSession(dependencies: repository.dependencies())
        defer { repository.releaseAll(); _ = session.cancel() }
        await session.begin()
        session.select("b"); await awaitReady(session)
        let replacement = UUID()
        repository.owner = replacement
        let kept = await session.keep()
        XCTAssertFalse(kept)
        XCTAssertFalse(session.canKeep)
        XCTAssertNotNil(session.error)
        XCTAssertEqual(repository.persistIDs, [])
        XCTAssertTrue(session.cancel())
        XCTAssertEqual(repository.owner, replacement)
    }

    func testInitialCatalogIsSynchronousDisplayOnlyAndCannotKeep() async throws {
        final class Calls { var values: [String] = [] }
        let calls = Calls()
        let choices = (0..<8).map { index in
            ThemeStore.Choice(id: "fixture-\(index)", name: "Synthetic theme \(index)",
                              appearance: index.isMultiple(of: 2) ? "dark" : "light",
                              accent: "#4C8DEA", source: "commandem:builtin")
        }
        let session = ThemePreviewSession(dependencies: .init(
            catalog: { calls.values.append("catalog"); throw ThemePreviewSession.Failure("Unexpected catalogue call") },
            palette: { _ in calls.values.append("palette"); throw ThemePreviewSession.Failure("Unexpected palette call") },
            acquire: { calls.values.append("acquire"); return UUID() },
            owns: { _ in calls.values.append("owns"); return false },
            preview: { _, _ in calls.values.append("preview"); return false },
            release: { _ in calls.values.append("release") },
            persist: { _, _ in calls.values.append("persist") }),
            initialCatalog: .init(choices: choices, activeID: "fixture-3"))
        XCTAssertEqual(session.choices, choices)
        XCTAssertEqual(session.orderedIDs.count, 9)
        XCTAssertEqual(session.selectedID, "fixture-3")
        XCTAssertTrue(session.hasCatalog)
        XCTAssertFalse(session.loading)
        XCTAssertFalse(session.previewReady)
        XCTAssertFalse(session.canKeep)
        session.select("fixture-4")
        session.cycle(1)
        let kept = await session.keep()
        XCTAssertFalse(kept)
        XCTAssertEqual(session.selectedID, "fixture-3", "Display fixture has no preview lease")
        XCTAssertEqual(calls.values, [], "Rendering static catalogue must not start any async or side-effect dependency")
    }
    
    func testInitialCatalogRejectsMissingSelectedDisplayTheme() {
        let session = ThemePreviewSession(dependencies: .init(
            catalog: { throw ThemePreviewSession.Failure("Not used") },
            palette: { _ in throw ThemePreviewSession.Failure("Not used") },
            acquire: { UUID() }, owns: { _ in false }, preview: { _, _ in false },
            release: { _ in }, persist: { _, _ in }),
            initialCatalog: .init(choices: [], activeID: "missing"))
        XCTAssertFalse(session.hasCatalog)
        XCTAssertFalse(session.canKeep)
        XCTAssertNotNil(session.error)
    }

}
