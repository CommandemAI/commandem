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

    func testPrimaryTaskDraftSurvivesSameStagedErrorRecoveryAndBackingRoundTrip() throws {
        try taskDraft(.primary)
    }

    func testFullCompanionTaskDraftSurvivesSameStagedErrorRecoveryAndBackingRoundTrip() throws {
        try taskDraft(.companionFull)
    }

    func testGlanceMissionDraftBindingAndNativeEditorSurviveSameStagedErrorRecovery() async throws {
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

    /// Keep the XCTest entry point and its native window owner synchronous.
    /// The unchanged async scenario still drives the receiver and native action;
    /// this isolates the XCTest/window ownership boundary implicated by the
    /// observed idle -> failed(deinit) transition during native event tracking.
    private func taskDraft(_ placement: ProjectNewsMountedFixture.Placement) throws {
        let fixture = try ProjectNewsMountedFixture(placement: placement, width: 1200, height: 800,
            project: "synthetic-task-draft-" + UUID().uuidString)
        var result: Result<Void, Error>?
        let operation = Task { @MainActor in
            do {
                try await self.exerciseTaskDraft(fixture, placement: placement)
                result = .success(())
            } catch {
                result = .failure(error)
            }
        }
        let deadline = ProcessInfo.processInfo.systemUptime + 30
        while result == nil, ProcessInfo.processInfo.systemUptime < deadline {
            RunLoop.main.run(until: Date().addingTimeInterval(0.005))
        }
        if result == nil {
            // The outer bound qualifies this instrument, not product readiness.
            // Release only this fixture's continuations and retain its native
            // owner while the async scenario runs its existing catch/close.
            operation.cancel()
            fixture.readers.forEach { $0.deactivate() }
            fixture.script.close()
            fixture.clock.close()
            let joinDeadline = ProcessInfo.processInfo.systemUptime + 5
            while result == nil, ProcessInfo.processInfo.systemUptime < joinDeadline {
                RunLoop.main.run(until: Date().addingTimeInterval(0.005))
            }
            withExtendedLifetime((fixture, operation)) {}
            throw ProjectNewsMountedFixture.Failure(description:
                "INSTRUMENT_INVALID synchronous draft scenario exceeded 30s; owned task joined=\(result != nil). Run this arm in an isolated test process; do not continue a suite after nonjoin.")
        }
        let completed = try XCTUnwrap(result, "Synchronous draft scenario must have a terminal result")
        withExtendedLifetime((fixture, operation)) {}
        try completed.get()
    }

    private func exerciseTaskDraft(_ fixture: ProjectNewsMountedFixture,
                                   placement: ProjectNewsMountedFixture.Placement) async throws {
        do {
            let reader = try await initialNews(fixture)
            let captureDir = ProcessInfo.processInfo.environment["COMMANDEM_NEWS_FIELD_CAPTURE_DIR"]
                .map { URL(fileURLWithPath: $0, isDirectory: true) }
            // The owner-approved half-pane news allocation can push the
            // selected mission's own controls below the fold at a typical
            // window size; the Roadmap pane is a normal ScrollView, so a
            // real user reaches them by scrolling, same as any other list
            // content -- scroll here the same way before locating the
            // field (see scrollMissionEditor's own doc comment).
            try fixture.scrollMissionEditor(toRevealMission: 1)
            let field = try await ProjectNewsTaskFieldOpener.open(fixture, opening: .initial, captureDir: captureDir)
            let editor = try beginEditing(field, in: fixture.window)
            let draft = "Keep the selected mission draft unsent"
            try await replace(draft, field: field, editor: editor, fixture: fixture)
            editor.setSelectedRange(NSRange(location: 5, length: 8))
            let editing = Editing(field: field, editor: editor, draft: draft, selection: editor.selectedRange())
            try assertEditing(editing, placeholder: "Add task…", fixture: fixture)
            try await transitions(reader: reader, editing: editing, placeholder: "Add task…", fixture: fixture)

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
            try receipt(["placement": String(describing: placement), "backing_round_trip": "mission/1 then mission/0",
                         "old_field_detached": !installed(field, in: fixture.window),
                         "new_field_identity": String(describing: ObjectIdentifier(restored)),
                         "old_field_identity": String(describing: ObjectIdentifier(field)),
                         "restored_exact_draft": restored.stringValue == draft && restoredEditor.string == draft,
                         "native_editor_is_current": restored.currentEditor() === restoredEditor, "no_submit": true])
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
