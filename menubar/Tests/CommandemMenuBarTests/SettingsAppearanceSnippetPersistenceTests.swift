import Combine
import Foundation
import XCTest
@testable import CommandemMenuBar

// Supplied clocks/stores qualify the adapters, not native field delivery or
// UserDefaults disk durability. Native binding delivery has separate controls.
@MainActor
final class SettingsAppearanceSnippetPersistenceTests: XCTestCase {
    @MainActor
    private final class Clock: SettingsAutosaveScheduling {
        @MainActor final class Job {
            let due: Int64; let action: @MainActor () -> Void; var cancelled = false
            init(_ due: Int64, _ action: @escaping @MainActor () -> Void) { self.due = due; self.action = action }
        }
        var now: Int64 = 0
        var jobs: [Job] = []
        func schedule(after delay: TimeInterval, _ action: @escaping @MainActor () -> Void) -> SettingsAutosaveCancellation {
            let job = Job(now + Int64((delay * 1_000_000_000).rounded()), action)
            jobs.append(job)
            return SettingsAutosaveCancellation { [weak job] in job?.cancelled = true }
        }
        func advance(_ seconds: TimeInterval) {
            now += Int64((seconds * 1_000_000_000).rounded())
            while let i = jobs.firstIndex(where: { !$0.cancelled && $0.due <= now }) {
                jobs.remove(at: i).action()
            }
        }
        func deliverCancelled() {
            let stale = jobs.filter { $0.cancelled }; jobs.removeAll { $0.cancelled }
            stale.forEach { $0.action() }
        }
    }
    private enum Failure: LocalizedError {
        case scripted
        var errorDescription: String? { "Scripted settings failure" }
    }
    @MainActor
    private final class Gate {
        var continuation: CheckedContinuation<Void, Never>?
        var entered: (() -> Void)?
        func wait() async {
            await withCheckedContinuation { continuation in
                self.continuation = continuation; entered?()
            }
        }
        func release() { let held = continuation; continuation = nil; held?.resume() }
    }
    private func suite(_ check: @MainActor (UserDefaults) async throws -> Void) async throws {
        let name = "commandem-settings-adapter-test-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: name))
        defaults.removePersistentDomain(forName: name)
        defer { defaults.removePersistentDomain(forName: name) }
        try await check(defaults)
    }
    private func phase<V>(_ c: SettingsAutosaveController<V>, _ target: SettingsAutosavePhase) async where V: Equatable {
        if c.phase == target { return }
        let arrival = expectation(description: "Adapter terminal phase")
        var done = false
        let token = c.$phase.sink { value in
            if value == target && !done { done = true; arrival.fulfill() }
        }
        await fulfillment(of: [arrival], timeout: 5)
        token.cancel()
    }
    private var rows: [PromptSnippet] {
        [.init(id: "fixture-one", title: "First", body: "First body"),
         .init(id: "fixture-two", title: "Second", body: "Second body")]
    }

    func testAppearanceTextCoalescesAndPreservesUnknownTemplateTokens() async throws {
        try await suite { defaults in
            let clock = Clock(); var writes: [(String, String)] = []
            let model = SettingsAppearanceTextPersistence(defaults: defaults, scheduler: clock,
                writer: { key, value in writes.append((key, value)); defaults.set(value, forKey: key) })
            XCTAssertTrue(writes.isEmpty)
            model.icon.edit("custom", kind: .text)
            model.thinkingWords.edit("one\ntwo", kind: .text)
            model.replyingLabel.edit("Working", kind: .text)
            model.rowTemplate.edit("{name} {unknown-token}", kind: .text)
            clock.advance(0.399); XCTAssertTrue(writes.isEmpty)
            clock.advance(0.001)
            await self.phase(model.icon, .saved); await self.phase(model.thinkingWords, .saved)
            await self.phase(model.replyingLabel, .saved); await self.phase(model.rowTemplate, .saved)
            XCTAssertEqual(writes.count, 4)
            XCTAssertEqual(defaults.string(forKey: SettingsAppearanceTextPersistence.rowTemplateKey), "{name} {unknown-token}")
            XCTAssertEqual(model.thinkingWords.draft, "one\ntwo")
        }
    }

    func testLocalResetInvalidatesTextAndIconDiscreteDoesNotWaitForClock() async throws {
        try await suite { defaults in
            let clock = Clock(); var writes: [String] = []
            let model = SettingsAppearanceTextPersistence(defaults: defaults, scheduler: clock,
                writer: { key, value in writes.append(key); defaults.set(value, forKey: key) })
            model.thinkingWords.edit("pending words", kind: .text)
            model.replyingLabel.edit("pending label", kind: .text)
            XCTAssertFalse(model.thinkingWords.draft.isEmpty)
            XCTAssertFalse(model.replyingLabel.draft.isEmpty)
            model.thinkingWords.reset(""); model.replyingLabel.reset("")
            model.icon.edit("icon", kind: .discrete)
            await self.phase(model.icon, .saved)
            XCTAssertEqual(clock.now, 0)
            clock.deliverCancelled(); clock.advance(10)
            XCTAssertEqual(writes, [ChatAppearancePrefs.thinkingIconKey])
            XCTAssertTrue(model.thinkingWords.draft.isEmpty); XCTAssertTrue(model.replyingLabel.draft.isEmpty)
        }
    }

    func testIconClickOnSamePendingTextStillPublishesImmediately() async throws {
        try await suite { defaults in
            let clock = Clock(); var writes = 0
            let model = SettingsAppearanceTextPersistence(defaults: defaults, scheduler: clock,
                writer: { key, value in defaults.set(value, forKey: key); writes += 1 })
            model.icon.edit("icon", kind: .text)
            XCTAssertEqual(writes, 0)
            SettingsThinkingIconControl(controller: model.icon).selectIcon("icon")
            await self.phase(model.icon, .saved)
            XCTAssertEqual(clock.now, 0); XCTAssertEqual(writes, 1)
            XCTAssertEqual(defaults.string(forKey: ChatAppearancePrefs.thinkingIconKey), "icon")
        }
    }

    func testGlobalResetRemovesOnlyExistingTwoKeysAfterHeldWrite() async throws {
        try await suite { defaults in
            defaults.set("words kept", forKey: CustomMessages.thinkingWordsKey)
            defaults.set("label kept", forKey: CustomMessages.replyingLabelKey)
            defaults.set("icon initial", forKey: ChatAppearancePrefs.thinkingIconKey)
            defaults.set("{name}", forKey: SettingsAppearanceTextPersistence.rowTemplateKey)
            defaults.set("snippets kept", forKey: PromptSnippetStore.key)
            let gate = Gate(); let started = self.expectation(description: "Held appearance write")
            gate.entered = { started.fulfill() }
            var active = 0, maximum = 0
            let model = SettingsAppearanceTextPersistence(defaults: defaults, scheduler: Clock(), writer: { key, value in
                active += 1; maximum = max(maximum, active); defer { active -= 1 }
                if value == "old icon" { await gate.wait() }
                defaults.set(value, forKey: key)
            })
            model.icon.edit("old icon", kind: .discrete)
            await self.fulfillment(of: [started], timeout: 5)
            model.rowTemplate.edit("old template", kind: .text)
            model.resetGlobal(); gate.release()
            await self.phase(model.icon, .saved); await self.phase(model.rowTemplate, .saved)
            XCTAssertNil(defaults.object(forKey: ChatAppearancePrefs.thinkingIconKey))
            XCTAssertNil(defaults.object(forKey: SettingsAppearanceTextPersistence.rowTemplateKey))
            XCTAssertEqual(defaults.string(forKey: CustomMessages.thinkingWordsKey), "words kept")
            XCTAssertEqual(defaults.string(forKey: CustomMessages.replyingLabelKey), "label kept")
            XCTAssertEqual(defaults.string(forKey: PromptSnippetStore.key), "snippets kept")
            XCTAssertEqual(SettingsAppearanceTextPersistence.globallyResetKeys,
                Set([ChatAppearancePrefs.thinkingIconKey, SettingsAppearanceTextPersistence.rowTemplateKey]))
            XCTAssertTrue(SettingsAppearanceTextPersistence.globallyResetKeys.isSubset(of: Set(SettingsWindowView.resettableKeys)))
            XCTAssertEqual(maximum, 1)
        }
    }

    func testExplicitPresetWinsAfterHeldCustomIconWrite() async throws {
        try await suite { defaults in
            let gate = Gate(); let started = self.expectation(description: "Held custom icon")
            gate.entered = { started.fulfill() }
            var active = 0, maximum = 0
            let model = SettingsAppearanceTextPersistence(defaults: defaults, scheduler: Clock(), writer: { key, value in
                active += 1; maximum = max(maximum, active); defer { active -= 1 }
                if value == "old custom" { await gate.wait() }
                defaults.set(value, forKey: key)
            })
            model.icon.edit("old custom", kind: .discrete)
            await self.fulfillment(of: [started], timeout: 5)
            model.apply(.compact)
            XCTAssertEqual(model.icon.draft, ChatStylePreset.compact.values.thinkingIcon)
            gate.release(); await self.phase(model.icon, .saved)
            XCTAssertEqual(ChatStylePreset.current(in: defaults), .compact)
            XCTAssertEqual(maximum, 1)
        }
    }

    func testPresetDefaultRouteAndSuppliedCallbackRemainDistinct() async throws {
        try await suite { defaults in
            let old = TestPrefsOverride.active; TestPrefsOverride.active = defaults
            defer { TestPrefsOverride.active = old }
            ChatStylePresetControls(current: nil).applyPreset(.vsCode)
            XCTAssertEqual(ChatStylePreset.current(in: defaults), .vsCode)
            var callbacks: [ChatStylePreset] = []
            let controls = ChatStylePresetControls(current: nil, onApply: { callbacks.append($0) })
            controls.applyPreset(.compact)
            XCTAssertEqual(callbacks, [.compact])
            XCTAssertEqual(ChatStylePreset.current(in: defaults), .vsCode)
        }
    }

    func testSnippetDeleteAndAddInvalidatePendingTextWithoutResurrection() async {
        let clock = Clock(); var saved = rows; var writes = 0
        let model = PromptSnippetPersistence(scheduler: clock, load: { saved }, save: { saved = $0; writes += 1 })
        model.editTitle(id: "fixture-one", value: "Pending title")
        model.editBody(id: "fixture-one", value: "Pending body")
        clock.advance(0.399); XCTAssertEqual(writes, 0)
        model.delete(id: "fixture-one")
        await phase(model.controller, .saved)
        XCTAssertEqual(saved.map(\.id), ["fixture-two"]); XCTAssertEqual(writes, 1)
        clock.deliverCancelled(); clock.advance(10)
        model.editTitle(id: "fixture-one", value: "Stale setter")
        XCTAssertEqual(model.controller.draft.map(\.id), ["fixture-two"])
        XCTAssertEqual(writes, 1)
        model.add(); await phase(model.controller, .saved)
        XCTAssertEqual(writes, 2); XCTAssertEqual(saved.count, 2)
        XCTAssertEqual(saved.first, rows[1]); XCTAssertEqual(saved.last?.title, "New snippet")
    }

    func testChangedSnippetListRefusesUntilExplicitReload() async {
        let clock = Clock(); var saved = rows; var writes = 0
        let model = PromptSnippetPersistence(scheduler: clock, load: { saved }, save: { saved = $0; writes += 1 })
        model.editTitle(id: "fixture-one", value: "Local draft")
        saved.append(.init(id: "external-three", title: "External", body: "External body"))
        let external = saved
        model.flush(); await phase(model.controller, .failed)
        XCTAssertEqual(saved, external); XCTAssertEqual(writes, 0)
        XCTAssertEqual(model.controller.draft.first?.title, "Local draft")
        XCTAssertNotNil(model.controller.errorMessage)
        model.controller.retry(); await phase(model.controller, .failed)
        XCTAssertEqual(writes, 0); XCTAssertEqual(saved, external)
        XCTAssertTrue(model.canReloadSaved)
        let retired = model.controller
        XCTAssertTrue(model.reloadSaved())
        await phase(retired, .saved) // Join the retired non-publishing reset.
        XCTAssertEqual(model.controller.draft, external)
        clock.deliverCancelled(); clock.advance(10)
        XCTAssertEqual(writes, 0); XCTAssertEqual(saved, external)
        model.editTitle(id: "fixture-one", value: "Reviewed draft"); model.flush()
        await phase(model.controller, .saved)
        XCTAssertEqual(saved.first?.title, "Reviewed draft"); XCTAssertEqual(writes, 1)
    }

    func testSemanticReencodingAndUnrelatedPreferenceWriteAreHealthy() async throws {
        try await suite { defaults in
            let seed = self.rows
            defaults.set(try JSONEncoder().encode(seed), forKey: PromptSnippetStore.key)
            var writes = 0
            let model = PromptSnippetPersistence(scheduler: Clock(), load: {
                guard let data = defaults.data(forKey: PromptSnippetStore.key),
                      let rows = try? JSONDecoder().decode([PromptSnippet].self, from: data) else { return [] }
                return rows
            }, save: { value in defaults.set(try JSONEncoder().encode(value), forKey: PromptSnippetStore.key); writes += 1 })
            let encoder = JSONEncoder(); encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
            defaults.set(try encoder.encode(seed), forKey: PromptSnippetStore.key)
            defaults.set("unrelated", forKey: "commandem.syntheticUnrelated")
            model.editBody(id: "fixture-one", value: "Allowed body"); model.flush()
            await self.phase(model.controller, .saved)
            XCTAssertEqual(writes, 1); XCTAssertNil(model.controller.errorMessage)
            XCTAssertFalse(model.canReloadSaved)
        }
    }

    func testReloadRefusesWhileOwnedWriterHeldAndCannotResurrectDiscardedDraft() async {
        let clock = Clock(); let gate = Gate(); var saved = rows; var writes = 0
        let entered = expectation(description: "Held snippet writer"); gate.entered = { entered.fulfill() }
        let model = PromptSnippetPersistence(scheduler: clock, load: { saved }, save: { saved = $0; writes += 1 },
            beforeCommit: { await gate.wait() })
        model.editTitle(id: "fixture-one", value: "Old local"); model.flush()
        await fulfillment(of: [entered], timeout: 5)
        saved[0].title = "External choice"
        XCTAssertTrue(model.controller.isWriterInFlight)
        XCTAssertFalse(model.canReloadSaved); XCTAssertFalse(model.reloadSaved())
        gate.release(); await phase(model.controller, .failed)
        // A newer draft after refusal is still explicitly discardable, but a
        // cancelled late timer must never publish it after Reload.
        model.editBody(id: "fixture-one", value: "New pending")
        XCTAssertTrue(model.canReloadSaved)
        let retired = model.controller
        XCTAssertTrue(model.reloadSaved())
        await phase(retired, .saved) // No stale owned task remains unjoined.
        clock.deliverCancelled(); clock.advance(10)
        XCTAssertEqual(saved[0].title, "External choice"); XCTAssertEqual(writes, 0)
        XCTAssertEqual(model.controller.draft, saved)
    }

    func testSnippetFailureRetainsDraftAndRetryIsExplicit() async {
        var saved = rows; var attempts = 0
        let model = PromptSnippetPersistence(scheduler: Clock(), load: { saved }, save: { value in
            attempts += 1
            if attempts == 1 { throw Failure.scripted }
            saved = value
        })
        model.editTitle(id: "fixture-one", value: "Retry draft"); model.flush()
        await phase(model.controller, .failed)
        XCTAssertEqual(model.controller.draft[0].title, "Retry draft")
        XCTAssertEqual(saved, rows); XCTAssertEqual(attempts, 1)
        model.flush(); model.flush(); XCTAssertEqual(attempts, 1)
        model.controller.retry(); await phase(model.controller, .saved)
        XCTAssertEqual(attempts, 2); XCTAssertEqual(saved[0].title, "Retry draft")
    }

    func testAppearanceParentOwnsNoDraftSubscriptionAndLeavesOwnObservers() throws {
        let sourceRoot = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar")
        let parent = try String(contentsOf: sourceRoot.appendingPathComponent("SettingsWindow.swift"), encoding: .utf8)
        let leaves = try String(contentsOf: sourceRoot.appendingPathComponent("SettingsAppearanceTextPersistence.swift"), encoding: .utf8)
        XCTAssertTrue(parent.contains("@State private var appearanceText: SettingsAppearanceTextPersistence"))
        XCTAssertFalse(parent.contains("appearanceText.objectWillChange"))
        let owner = leaves.components(separatedBy: "struct SettingsChatStyleDraftControls")[0]
        XCTAssertFalse(owner.contains("ObservableObject")); XCTAssertFalse(owner.contains("objectWillChange"))
        XCTAssertTrue(leaves.contains("@ObservedObject var icon: SettingsAutosaveController<String>"))
        XCTAssertTrue(leaves.contains(".disabled(controller.draft.isEmpty)"))
        XCTAssertTrue(parent.contains("!SettingsAppearanceTextPersistence.globallyResetKeys.contains(key)"))
    }
}
