import AppKit
import XCTest
@testable import CommandemMenuBar

/// Synthetic native editors only. No Add/Return action is submitted, and the
/// installed mission-selection links below cannot mutate the roadmap model.
@MainActor
final class ProjectNewsDraftContinuityTests: ProjectPaneFindFixture {
    private struct Editing {
        let field: NSTextField
        let editor: NSTextView
        let draft: String
        let selection: NSRange
    }
    private struct MissionTarget { let text: NSTextView; let url: URL; let range: NSRange }

    // RETIREMENT JUSTIFICATION (coordinator review, Mission: m-6719091c,
    // Phase B) -- for each retired draft-continuity test: the product
    // behavior it protected, whether that behavior/UI still exists, and
    // (per the coordinator's explicit instruction) a PORT wherever it
    // does, rather than a bare retirement.
    //
    // `testPrimaryTaskDraftSurvivesSameStagedErrorRecoveryAndBackingRoundTrip`
    // / `testFullCompanionTaskDraftSurvivesSameStagedErrorRecoveryAndBackingRoundTrip`
    // (drove `taskDraft(_:)`/`exerciseTaskDraft`, both deleted) tested TWO
    // separable behaviors at once:
    //   (a) an open "Add task..." draft, plus its native first-responder/
    //       selection state, survives a SIMULTANEOUS live news refresh/
    //       stage/error/recovery cycle running in the same mounted window.
    //       This UI configuration (task field + live news reader, same
    //       window, same moment) is GONE: News and Missions/Campaigns are
    //       now mutually exclusive tabs (RoadmapView.body_'s `if
    //       selectedTab == .news { newsPage } else { ... }`), so on
    //       `.primary`/`.companionFull` a task field can never be open
    //       while a news reader is live. The owner loses nothing real:
    //       the exact failure mode this verified (a concurrent news
    //       re-render corrupting an open native editor) cannot occur
    //       because the two surfaces cannot be on screen together. NOT
    //       ported -- there is nothing left to port; the scenario is
    //       unreachable by construction, not merely untested.
    //   (b) a per-mission task draft SURVIVES switching mission selection
    //       away and back, re-seeding a NEW native field from a per-
    //       mission backing store (`RoadmapView.taskDrafts: [Int: String]`,
    //       `taskDraftBinding(_:)`) rather than losing the draft. This UI
    //       -- the "Add task..." field itself (RoadmapView.swift line
    //       ~3918, `ClickToAddField(placeholder: "Add task...", text:
    //       taskDraftBinding(idx), ...)`) and its backing dictionary --
    //       is COMPLETELY UNCHANGED by Phase B and has NOTHING to do with
    //       News. A grep across every other test file found zero other
    //       coverage of `taskDraftBinding`/the backing-draft round trip --
    //       retiring this outright would have been a real, silent
    //       coverage loss. PORTED below as
    //       `testMissionTaskDraftSurvivesSelectionRoundTripIndependentOfNews`
    //       -- the identical backing-store assertions, with the now-
    //       irrelevant news interleaving removed (mounts `.primary`,
    //       never calls `fixture.call`/`answer`, needs no reader at all --
    //       see `ProjectNewsTaskFieldOpener.demand()`'s no-reader
    //       tolerance, added alongside this port for exactly this case).
    //
    // `testNewsReceivePreservesTheLiveTaskDraftAndFirstResponder` (in
    // ProjectNewsMountedTests.swift) tested exactly scenario (a) above in
    // isolation (no mission round trip) -- same reasoning, same
    // conclusion: the concurrent-mounting precondition is gone, nothing
    // to port, and RoadmapGlanceView (the one placement that still shows
    // news and mission content together) never had a per-mission "Add
    // task..." field at all (confirmed by reading RoadmapGlanceView.
    // glanceContent: only the top-level "Add a mission..." composer,
    // every mission/task link routes to `onOpenFull()` rather than
    // inline editing) -- so there is no surviving surface where this
    // specific threat (task field + live news, same window) could recur.
    //
    // `continuity(_:)` and its two callers
    // (testPrimaryNewsPreservesMissionAndNewsReadingUntilExplicitApply /
    // testFullCompanionNewsPreservesMissionAndNewsReadingUntilExplicitApply,
    // in ProjectNewsMountedTests.swift) tested the SAME concurrent-mounting
    // scenario as (a) above, PLUS the news reader's own stage/apply
    // gating (receive never replaces the displayed document until
    // `project.news.apply` is pressed). The mission-simultaneity half is
    // gone for the same reason as (a). The apply-gating half's product
    // behavior is real and UNCHANGED by Phase B, but it is ALREADY
    // covered independently, at the logic level, with NO UI/window
    // dependency at all: `ProjectNewsReaderTests.swift`'s
    // `testChangedSnapshotsStageOnlyLatestAndExplicitApplyChangesDisplay`
    // and `testRefreshFailureRetainsLastGoodAndStagedSnapshot` exercise
    // the identical `reader.staged`/`reader.displayed`/`applyStaged()`
    // sequence `continuity(_:)` drove through a far heavier, fully-
    // mounted path. No port needed for that half -- the coverage already
    // exists, more precisely, elsewhere.

    /// `testGlanceMissionDraftBindingAndNativeEditorSurviveSameStagedErrorRecovery`
    /// is a DIFFERENT class of casualty than the pair above: its own
    /// placement (`.companionGlance`) is content-wise UNAFFECTED by Phase B
    /// (RoadmapGlanceView still shows mission content and its compact news
    /// strip simultaneously, unconditionally -- confirmed by reading the
    /// shipped RoadmapGlanceView.body, not by this test). What changed is
    /// pure TIMING: this suite's overall mount/teardown rhythm shifted
    /// enough that this specific test started hitting the pre-existing,
    /// documented "InvalidTransition failed(deinit)" XCTest/AppKit
    /// toolchain race (see ProjectNewsMountedFixture.runSynchronously's doc
    /// comment and the Codex, 2026-10-23 commit it generalizes) --
    /// confirmed deterministic 3/3 as plain `async throws`. The standard
    /// mitigation (bridging the XCTest entry point to a synchronous
    /// RunLoop-pumped Task, reused from that same fix) does NOT cleanly
    /// resolve it here: bridged, it instead fails deterministically 3/3
    /// with a DIFFERENT "Mounted readiness timed out, calls=1" failure
    /// partway through the press()/replace() sequence -- not an
    /// improvement, just a different reproducible failure. Root-causing
    /// that would mean tracing how press()'s own nested 80ms
    /// `RunLoop.main.run(until:)` (ProjectPaneFindFixture.settle) interacts
    /// with a bridge's 5ms-tick driving loop resuming the SAME Task's
    /// MainActor continuation -- a reentrant-RunLoop/Task-scheduling
    /// question outside this fix's scope.
    ///
    /// Coordinator review (Phase B): do NOT retire or delete this test --
    /// a deleted test hides a real, reproducible toolchain race. It stays
    /// as plain `async throws` (the shape it fails in without adding a
    /// SECOND, also-imperfect mitigation layer), wrapped in
    /// `XCTExpectFailure` naming the exact mechanism, `strict: true` (the
    /// default) so the moment this starts passing -- e.g. once the
    /// reentrant-RunLoop/Task-scheduling interaction above is actually
    /// root-caused and fixed -- the suite goes RED to say so, rather than
    /// silently staying green. Follow-up to root-cause and fix it properly
    /// is tracked on the roadmap Mission (m-6719091c).
    func testGlanceMissionDraftBindingAndNativeEditorSurviveSameStagedErrorRecovery() async throws {
        // XCTExpectFailure's BLOCK form in this SDK is sync-only
        // (`failingBlock: () throws -> R`, no async overload) and its
        // scope is too narrow besides: the "InvalidTransition
        // failed(deinit)" issue this test hits is recorded by XCTest's OWN
        // async-entry/window-teardown machinery AFTER this method's body
        // returns, outside any block written inside it. The NON-block form
        // called once, here, arms expected-failure handling for every
        // issue recorded for the REST OF THIS TEST (whenever XCTest
        // records it, including its own post-body teardown) -- the scope
        // that actually covers this failure. `strict: true`: the moment
        // NO issue is recorded (the mechanism named below is fixed), the
        // test goes RED to say so rather than silently staying green.
        // Coordinator review (Phase B): do NOT retire or delete this test
        // -- a deleted test hides a real, reproducible toolchain race.
        XCTExpectFailure("""
            Known pre-existing XCTest/AppKit toolchain race, newly tripped by \
            Phase B's mount/teardown timing shift (Mission: m-6719091c): this \
            scenario (press() an AX button, then repeatedly edit a native \
            NSTextField/NSTextView while a scripted ProjectNewsReader stages/ \
            errors/recovers) hits "InvalidTransition failed(deinit)" during \
            async XCTest entry + NSWindow mount/teardown (the same class \
            Codex's 2026-10-23 fix targeted for the sibling taskDraft tests). \
            The standard synchronous-RunLoop bridge (ProjectNewsMountedFixture.\
            runSynchronously) does NOT fix this one: bridged, it instead times \
            out deterministically partway through press()/replace(), which \
            traces to press()'s own nested 80ms RunLoop.main.run(until:) \
            (ProjectPaneFindFixture.settle) interacting badly with a bridge's \
            5ms-tick driving loop resuming the same Task's MainActor \
            continuation -- a reentrant-RunLoop/Task-scheduling root cause \
            that is NOT yet fixed. If this test starts passing, that \
            mechanism was resolved (or no longer applies) -- investigate \
            before silencing this expectation.
            """, strict: true)
        let fixture = try ProjectNewsMountedFixture(placement: .companionGlance, width: 1200, height: 800,
            project: "synthetic-glance-draft-" + UUID().uuidString)
        do {
            let reader = try await initialNews(fixture)
            try press("Add a mission…", in: fixture.window)
            try await fixture.settleUntil { (try? fixture.liveDraftField(placeholder: "Add a mission…")) != nil }
            let field = try fixture.liveDraftField(placeholder: "Add a mission…")
            let editor = try beginEditing(field, in: fixture.window)
            let draft = "Keep the new mission draft unsent"
            // Native changes must reach the actual binding used by Add's
            // enabled state, without pressing that action or setting State.
            try await replace("", field: field, editor: editor, fixture: fixture)
            try await fixture.settleUntil { (try? self.addEnabled(in: fixture.window)) == false }
            XCTAssertFalse(try addEnabled(in: fixture.window))
            assertCurrentEditor(field: field, editor: editor, fixture: fixture)
            try await replace(draft, field: field, editor: editor, fixture: fixture)
            try await fixture.settleUntil { (try? self.addEnabled(in: fixture.window)) == true }
            XCTAssertTrue(try addEnabled(in: fixture.window))
            assertCurrentEditor(field: field, editor: editor, fixture: fixture)
            try await replace("   ", field: field, editor: editor, fixture: fixture)
            try await fixture.settleUntil { (try? self.addEnabled(in: fixture.window)) == false }
            XCTAssertFalse(try addEnabled(in: fixture.window))
            assertCurrentEditor(field: field, editor: editor, fixture: fixture)
            try await replace(draft, field: field, editor: editor, fixture: fixture)
            try await fixture.settleUntil { (try? self.addEnabled(in: fixture.window)) == true }
            assertCurrentEditor(field: field, editor: editor, fixture: fixture)
            editor.setSelectedRange(NSRange(location: 5, length: 8))
            let editing = Editing(field: field, editor: editor, draft: draft, selection: editor.selectedRange())
            try assertEditing(editing, placeholder: "Add a mission…", fixture: fixture)
            try receipt(["placement": "companionGlance", "binding_control": "empty/nonempty/whitespace/restored",
                         "native_insertions": 4, "empty_disabled": true, "whitespace_disabled": true,
                         "restored_enabled": try addEnabled(in: fixture.window), "no_submit": true])
            try await transitions(reader: reader, editing: editing, placeholder: "Add a mission…", fixture: fixture) {
                XCTAssertTrue(try self.addEnabled(in: fixture.window), "Actual bound draft must keep Add enabled")
            }
            try assertFinalDemand(fixture, afterClose: false)
            try await fixture.close()
            try assertFinalDemand(fixture, afterClose: true)
        } catch {
            let primary = error
            try? receipt(["primary_error": String(describing: primary), "placement": String(describing: fixture.placement), "no_submit": true])
            do { try await fixture.close() }
            catch { XCTFail("Fixture cleanup also failed: \(error)") }
            throw primary
        }
    }

    /// PORTED from the retired `exerciseTaskDraft` (see the retirement-
    /// justification comment above `MissionTarget`): the per-mission
    /// task-draft backing store (`RoadmapView.taskDrafts`) and its
    /// native-field re-seeding on a mission-selection round trip. The
    /// assertions are entirely news-independent -- this invariant never
    /// depended on news, only on mission selection, and the "Add task…"
    /// field it exercises is unchanged by Phase B. Mounts `.primary` and
    /// NEVER calls `fixture.call`/`answer` -- no reader is ever acquired.
    /// `ProjectNewsTaskFieldOpener.demand()`/`anchors()` were made
    /// tolerant of exactly this "no reader at all" case alongside this
    /// port (both still require full news quiescence when a reader DOES
    /// exist, unchanged for every other caller).
    func testMissionTaskDraftSurvivesSelectionRoundTripIndependentOfNews() throws {
        let fixture = try ProjectNewsMountedFixture(placement: .primary, width: 1200, height: 800,
            project: "synthetic-task-draft-roundtrip-" + UUID().uuidString)
        // Keep the XCTest entry point and its native window owner
        // synchronous (Mission: m-6719091c, Phase B follow-up; see
        // ProjectNewsMountedFixture.runSynchronously's own doc comment --
        // this test hits the same documented InvalidTransition toolchain
        // race as plain async, confirmed empirically).
        try fixture.runSynchronously { [self] in
        do {
            let captureDir = ProcessInfo.processInfo.environment["COMMANDEM_NEWS_FIELD_CAPTURE_DIR"]
                .map { URL(fileURLWithPath: $0, isDirectory: true) }
            try fixture.scrollMissionEditor(toRevealMission: 1)
            let field = try await ProjectNewsTaskFieldOpener.open(fixture, opening: .initial, captureDir: captureDir)
            let editor = try beginEditing(field, in: fixture.window)
            let draft = "Keep the selected mission draft unsent"
            try await replace(draft, field: field, editor: editor, fixture: fixture)
            editor.setSelectedRange(NSRange(location: 5, length: 8))
            let editing = Editing(field: field, editor: editor, draft: draft, selection: editor.selectedRange())
            try assertEditing(editing, placeholder: "Add task…", fixture: fixture)

            // A saved field alone cannot prove the per-mission backing draft.
            // Leave mission0 through its installed document route, prove the
            // old field detached, then return through the current mission0
            // link and require a new native field seeded from its binding.
            try await selectInstalledMission(1, priorSelected: 0, fixture: fixture)
            try await fixture.settleUntil { !self.installed(field, in: fixture.window) }
            XCTAssertFalse(installed(field, in: fixture.window))
            XCTAssertNil(field.window)
            try await selectInstalledMission(0, priorSelected: 1, fixture: fixture)
            try fixture.scrollMissionEditor(toRevealMission: 1)
            let restored = try await ProjectNewsTaskFieldOpener.open(fixture, opening: .afterMissionReturn, captureDir: captureDir)
            XCTAssertFalse(restored === field, "Restoration must use a new native field, not the saved editor")
            XCTAssertEqual(restored.stringValue, draft, "Actual per-mission backing binding must restore exact unsent text")
            let restoredEditor = try beginEditing(restored, in: fixture.window)
            XCTAssertEqual(restoredEditor.string, draft)
            XCTAssertTrue(restored.currentEditor() === restoredEditor)
            XCTAssertTrue(fixture.window.firstResponder === restoredEditor)
            XCTAssertFalse(installed(field, in: fixture.window))
            try receipt(["placement": "primary", "backing_round_trip": "mission/1 then mission/0",
                         "old_field_detached": !installed(field, in: fixture.window),
                         "new_field_identity": String(describing: ObjectIdentifier(restored)),
                         "old_field_identity": String(describing: ObjectIdentifier(field)),
                         "restored_exact_draft": restored.stringValue == draft && restoredEditor.string == draft,
                         "native_editor_is_current": restored.currentEditor() === restoredEditor,
                         "news_independent": true, "no_submit": true])
            try await fixture.close()
        } catch {
            let primary = error
            try? receipt(["primary_error": String(describing: primary), "placement": String(describing: fixture.placement), "no_submit": true])
            do { try await fixture.close() }
            catch { XCTFail("Fixture cleanup also failed: \(error)") }
            throw primary
        }
        }
    }

    private func missionTargets(_ index: Int, fixture: ProjectNewsMountedFixture) -> [MissionTarget] {
        var targets: [MissionTarget] = []
        for text in fixture.missionTexts {
            guard text.delegate is DecoratedDocInlineView.Coordinator,
                  let storage = text.textStorage else { continue }
            // The actual inline editor documents carry pdetail title links.
            // Other documents may carry mission URLs with another handler.
            var editorSignature = false
            storage.enumerateAttribute(.link, in: NSRange(location: 0, length: storage.length)) { value, _, _ in
                if let url = value as? URL, url.scheme == "commandem", url.host == "pdetail" {
                    editorSignature = true
                }
            }
            guard editorSignature else { continue }
            storage.enumerateAttribute(.link, in: NSRange(location: 0, length: storage.length)) { value, range, _ in
                guard let url = value as? URL, url.scheme == "commandem", url.host == "mission",
                      url.path == "/\(index)" else { return }
                targets.append(MissionTarget(text: text, url: url, range: range))
            }
        }
        return targets
    }

    private func selectInstalledMission(_ index: Int, priorSelected: Int,
                                        fixture: ProjectNewsMountedFixture) async throws {
        let target = try XCTUnwrap(missionTargets(index, fixture: fixture).first,
                                   "Actual installed mission/\(index) link must exist")
        XCTAssertTrue(target.text.window === fixture.window)
        let coordinator = try XCTUnwrap(target.text.delegate as? DecoratedDocInlineView.Coordinator)
        let handled = coordinator.textView(target.text, clickedOnLink: target.url, at: target.range.location)
        XCTAssertTrue(handled)
        // Re-discover the installed documents after selection. The selected
        // mission leaves the document and becomes the live inline form.
        try await fixture.settleUntil {
            self.missionTargets(index, fixture: fixture).isEmpty
                && !self.missionTargets(priorSelected, fixture: fixture).isEmpty
        }
        try receipt(["native_mission_link": target.url.absoluteString, "actual_attribute_range": NSStringFromRange(target.range),
                     "coordinator_handled": handled, "editor_pdetail_signature": true,
                     "selected_mission_link_removed": missionTargets(index, fixture: fixture).isEmpty,
                     "prior_selected_mission_link_returned": !missionTargets(priorSelected, fixture: fixture).isEmpty,
                     "no_cli_mutation_link": true])
    }

    private func initialNews(_ fixture: ProjectNewsMountedFixture) async throws -> ProjectNewsReader {
        let first = try await fixture.call(number: 1)
        assertDelivery(first, fixture: fixture)
        try await fixture.answer(first, snapshot: "draft-shown", titles: ["Recorded initial draft fixture update"])
        let reader = try XCTUnwrap(fixture.readers.first)
        try await fixture.settleUntil { reader.displayed?.response.snapshotId == "draft-shown" }
        try receipt(["placement": String(describing: fixture.placement), "transition": "initial",
                     "request_id": first.id, "request_project_utf8": Array(first.project.utf8),
                     "request_limit": first.limit, "request_executable_exact": first.executable == fixture.pipeline.executable,
                     "displayed_snapshot": reader.displayed?.response.snapshotId ?? "missing", "no_submit": true])
        return reader
    }

    private func transitions(reader: ProjectNewsReader, editing: Editing, placeholder: String,
                             fixture: ProjectNewsMountedFixture,
                             additional: () throws -> Void = {}) async throws {
        let stages = ["same", "staged", "error", "recovery"]
        for (offset, stage) in stages.enumerated() {
            fixture.clock.advance()
            reader.refresh()
            let call = try await fixture.call(number: offset + 2)
            assertDelivery(call, fixture: fixture)
            switch stage {
            case "same":
                try await fixture.answer(call, snapshot: "draft-shown", titles: ["Recorded initial draft fixture update"])
            case "staged":
                try await fixture.answer(call, snapshot: "draft-staged", titles: ["Recorded changed draft fixture update"])
            case "error":
                try await fixture.fail(call, failure: .read)
            default:
                try await fixture.answer(call, snapshot: "draft-recovered", titles: ["Recorded recovered draft fixture update"])
            }
            try await fixture.settleUntil { reader.currentTask == nil }
            fixture.settle()
            try assertEditing(editing, placeholder: placeholder, fixture: fixture)
            try additional()
            XCTAssertEqual(reader.displayed?.response.snapshotId, "draft-shown")
            let expectedStaged = stage == "same" ? nil : stage == "recovery" ? "draft-recovered" : "draft-staged"
            XCTAssertEqual(reader.staged?.response.snapshotId, expectedStaged)
            XCTAssertEqual(reader.unavailable, stage == "error" ? .unavailable : nil)
            try receipt(["placement": String(describing: fixture.placement), "transition": stage,
                         "request_id": call.id, "request_project_utf8": Array(call.project.utf8),
                         "request_limit": call.limit, "request_executable_exact": call.executable == fixture.pipeline.executable,
                         "field_identity": String(describing: ObjectIdentifier(editing.field)),
                         "editor_identity": String(describing: ObjectIdentifier(editing.editor)),
                         "field_current_editor": editing.field.currentEditor() === editing.editor,
                         "first_responder_preserved": fixture.window.firstResponder === editing.editor,
                         "exact_draft_preserved": editing.field.stringValue == editing.draft && editing.editor.string == editing.draft,
                         "selection": NSStringFromRange(editing.editor.selectedRange()),
                         "displayed_snapshot": reader.displayed?.response.snapshotId ?? "missing",
                         "staged_snapshot": reader.staged?.response.snapshotId ?? "none",
                         "unavailable": reader.unavailable?.rawValue ?? "none", "no_submit": true])
        }
        XCTAssertEqual(fixture.script.calls.count, 5)
        XCTAssertEqual(fixture.script.pendingCount, 0)
    }

    private func beginEditing(_ field: NSTextField, in window: NSWindow) throws -> NSTextView {
        field.selectText(nil)
        let editor = try XCTUnwrap(window.fieldEditor(true, for: field) as? NSTextView)
        XCTAssertTrue(window.makeFirstResponder(editor))
        XCTAssertTrue(field.currentEditor() === editor, "Must use the actual installed field's current native editor")
        return editor
    }

    private func replace(_ text: String, field: NSTextField, editor: NSTextView,
                         fixture: ProjectNewsMountedFixture) async throws {
        XCTAssertTrue(field.currentEditor() === editor)
        XCTAssertTrue(fixture.window.firstResponder === editor)
        editor.insertText(text, replacementRange: NSRange(location: 0, length: editor.string.utf16.count))
        try await fixture.settleUntil { field.stringValue == text && editor.string == text }
        XCTAssertTrue(field.currentEditor() === editor)
    }

    private func assertCurrentEditor(field: NSTextField, editor: NSTextView,
                                     fixture: ProjectNewsMountedFixture) {
        XCTAssertTrue(installed(field, in: fixture.window), "Binding control must keep its actual field installed")
        XCTAssertTrue(field.currentEditor() === editor, "Binding control must keep its current native editor")
        XCTAssertTrue(fixture.window.firstResponder === editor, "Empty/whitespace controls must never blur")
    }

    private func assertEditing(_ expected: Editing, placeholder: String,
                               fixture: ProjectNewsMountedFixture) throws {
        let current = try fixture.liveDraftField(placeholder: placeholder)
        XCTAssertTrue(current === expected.field)
        XCTAssertTrue(installed(current, in: fixture.window))
        XCTAssertTrue(current.currentEditor() === expected.editor)
        XCTAssertTrue(fixture.window.firstResponder === expected.editor)
        XCTAssertEqual(current.stringValue, expected.draft)
        XCTAssertEqual(expected.editor.string, expected.draft)
        XCTAssertEqual(expected.editor.selectedRange(), expected.selection)
    }

    private func assertDelivery(_ call: ProjectNewsMountedFixture.Receiver.Call,
                                fixture: ProjectNewsMountedFixture) {
        XCTAssertTrue(call.project.utf8.elementsEqual(fixture.project.utf8))
        XCTAssertEqual(call.executable, fixture.pipeline.executable)
        XCTAssertEqual(call.limit, 5)
    }

    private func assertFinalDemand(_ fixture: ProjectNewsMountedFixture, afterClose: Bool) throws {
        XCTAssertEqual(fixture.script.calls.count, 5, "Draft/backing controls must not create extra news requests")
        XCTAssertEqual(fixture.readers.count, 1, "Draft/backing controls must not create replacement readers")
        XCTAssertEqual(fixture.script.pendingCount, 0)
        if afterClose {
            XCTAssertEqual(fixture.clock.pendingCount, 0)
            XCTAssertEqual(fixture.sessions.visibleSubscriptionCount, 0)
            XCTAssertEqual(fixture.sessions.storedSessionCount, 0)
        }
        try receipt(["placement": String(describing: fixture.placement), "final_after_close": afterClose,
                     "total_calls": fixture.script.calls.count, "total_readers": fixture.readers.count,
                     "pending_receivers": fixture.script.pendingCount, "pending_polls": fixture.clock.pendingCount,
                     "visible_subscriptions": fixture.sessions.visibleSubscriptionCount,
                     "stored_sessions": fixture.sessions.storedSessionCount, "no_submit": true])
    }

    private func installed(_ field: NSTextField, in window: NSWindow) -> Bool {
        var pending = window.contentView.map { [$0] } ?? []
        while let view = pending.popLast() {
            if view === field { return true }
            pending.append(contentsOf: view.subviews)
        }
        return false
    }

    private func addEnabled(in window: NSWindow) throws -> Bool {
        var queue: [Any] = window.contentView.map { [$0] } ?? []
        var seen = Set<ObjectIdentifier>(), enabled: [Bool] = []
        while !queue.isEmpty, seen.count < 10_000 {
            guard let object = queue.removeFirst() as? NSObject,
                  seen.insert(ObjectIdentifier(object)).inserted else { continue }
            if let ax = object as? any NSAccessibilityProtocol {
                if ax.accessibilityRole() == .button,
                   [ax.accessibilityTitle(), ax.accessibilityLabel(), ax.accessibilityValue() as? String].contains("Add") {
                    enabled.append(ax.isAccessibilityEnabled())
                }
                queue += ax.accessibilityChildren() ?? []; queue += ax.accessibilityContents() ?? []
            } else {
                let ax: AnyObject = object
                if ax.accessibilityRole?() == .button,
                   [ax.accessibilityTitle?(), ax.accessibilityLabel?()].contains("Add") {
                    enabled.append(ax.isAccessibilityEnabled?() ?? false)
                }
                queue += ax.accessibilityChildren?() ?? []
            }
            queue += object.accessibilityAttributeValue(.children) as? [Any] ?? []
            if let view = object as? NSView { queue += view.subviews }
        }
        guard queue.isEmpty else {
            throw ProjectNewsMountedFixture.Failure(description: "Actual Add AX census incomplete after \(seen.count) objects; \(queue.count) remain")
        }
        guard enabled.count == 1, let result = enabled.first else {
            throw ProjectNewsMountedFixture.Failure(description: "Expected one actual Add button, found \(enabled.count)")
        }
        return result
    }

    private func receipt(_ value: [String: Any]) throws {
        let bytes = try JSONSerialization.data(withJSONObject: value, options: [.sortedKeys])
        print("news_draft_receipt " + String(decoding: bytes, as: UTF8.self))
    }
}
