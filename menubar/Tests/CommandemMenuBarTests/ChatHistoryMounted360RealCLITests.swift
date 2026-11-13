import AppKit
import Foundation
import CryptoKit
import Darwin
import Observation
import SwiftUI
import XCTest
@testable import CommandemMenuBar

private struct MountedRealCLIFixture: Decodable {
    let schemaVersion: Int
    let binary: String
    let binarySHA256: String
    let runtimeEnvironment: [String: String]
    let project: String
    let projectCwd: String
    let account: String
    let session: String
    let initialJSON: String
    let initialSHA256: String
    let olderJSON: String
    let olderSHA256: String
    let actualInitialCursor: String
    let initialSourceIDs: [String]
    let olderSourceIDs: [String]
    let selectedTranscript: String
    let selectedSHA256: String
    enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version", binary, binarySHA256 = "binary_sha256"
        case runtimeEnvironment = "runtime_environment", project, projectCwd = "project_cwd", account, session
        case initialJSON = "initial_json", initialSHA256 = "initial_sha256"
        case olderJSON = "older_json", olderSHA256 = "older_sha256"
        case actualInitialCursor = "actual_initial_cursor", initialSourceIDs = "initial_source_ids"
        case olderSourceIDs = "older_source_ids", selectedTranscript = "selected_transcript"
        case selectedSHA256 = "selected_sha256"
    }
}

// EXTERNAL UNCOMPILED REAL-CLI CANDIDATE: actual fixture accepted; core131 gate pending.
// No workbench apply, native compile or existing131 test change.
// One fresh, dedicated XCTest worker; actions below are source actions, NOT HID.
@MainActor
final class ChatHistoryMounted360RealCLITests: XCTestCase {
    @MainActor @Observable fileprivate final class HostState {
        let owner: ChatHistoryOwnerBox
        var presentation: ChatHistoryPresentation?
        init() { owner = ChatHistoryOwnerBox() }
    }
    private struct Host: View {
        let chat: CommandemChat
        let project: String
        @Bindable var state: HostState
        var body: some View {
            ChatTranscriptView(project: project, chat: chat,
                bubbleColorName: "Blue", fontDesignName: "System", fontSizeName: "Default",
                showAllHistory: false, expandedTools: [], findScrollTarget: nil,
                isResume: true, onShowAllHistory: {},
                actions: ChatRowActions(copy: { _ in }, reply: { _ in }, editRewind: { _ in },
                    copyToComposer: { _ in }, resend: { _ in }, retry: {},
                    toggleTool: { _ in }, openFile: { _ in }),
                history: state.presentation, navigation: state.owner.navigation)
                .background(ChatHistoryPaneBinding(chat: chat, project: project, enabled: true,
                    owner: state.owner, presentation: $state.presentation))
        }
    }
    private func invalid(_ reason: String) -> NSError {
        NSError(domain: "HistoryMounted360Fixture", code: 1,
                userInfo: [NSLocalizedDescriptionKey: "INSTRUMENT_INVALID: " + reason])
    }
    private func wait(_ name: String, bound: TimeInterval, _ condition: () -> Bool) throws {
        let end = Date().addingTimeInterval(bound)
        while !condition(), Date() < end {
            RunLoop.main.run(until: min(end, Date().addingTimeInterval(0.01)))
        }
        guard condition() else { throw invalid(name) }
    }
    private func descendants(_ view: NSView) -> [NSView] {
        [view] + view.subviews.flatMap(descendants)
    }
    private func ranges(_ tv: NSTextView) throws -> [UUID: NSRange] {
        guard !tv.isEditable, let storage = tv.textStorage, storage.length > 0 else {
            throw invalid("OWNED_NONEDITABLE_BODY_STORAGE_REQUIRED")
        }
        var result: [UUID: NSRange] = [:]
        var duplicate = false
        storage.enumerateAttribute(TranscriptDoc.bubbleAttr,
            in: NSRange(location: 0, length: storage.length)) { value, range, _ in
            guard let id = (value as? BubbleDecoration)?.messageID else { return }
            if result[id] != nil { duplicate = true }
            result[id] = range
        }
        guard !duplicate, !result.isEmpty else { throw invalid("UNIQUE_BODY_UUID_RANGES_REQUIRED") }
        return result
    }
    private func ownedText(_ host: NSView, exact: Set<UUID>?, within: Set<UUID>) throws -> NSTextView {
        let candidates = descendants(host).compactMap { $0 as? NSTextView }.filter { tv in
            guard let found = try? ranges(tv) else { return false }
            let ids = Set(found.keys)
            return exact.map { ids == $0 } ?? (ids.count >= 20 && ids.isSubset(of: within))
        }
        guard candidates.count == 1, let tv = candidates.first else {
            throw invalid("UNIQUE_ACTUAL_TRANSCRIPT_DOC_REQUIRED")
        }
        return tv
    }
    private func measured(_ tv: NSTextView) throws -> [TranscriptReaderOracle.Row] {
        guard let manager = tv.layoutManager, let container = tv.textContainer,
              let scroll = tv.enclosingScrollView, let doc = scroll.documentView,
              tv.window != nil, scroll.contentView.bounds.width > 0,
              scroll.contentView.bounds.height > 0 else { throw invalid("ATTACHED_TEXTKIT_GEOMETRY_REQUIRED") }
        manager.ensureLayout(for: container)
        return try ranges(tv).map { id, range in
            let glyphs = manager.glyphRange(forCharacterRange: range, actualCharacterRange: nil)
            var rect = manager.boundingRect(forGlyphRange: glyphs, in: container)
            rect.origin.x += tv.textContainerOrigin.x; rect.origin.y += tv.textContainerOrigin.y
            rect = tv.convert(rect, to: doc)
            guard rect.minY.isFinite, rect.maxY.isFinite, rect.height > 0 else {
                throw invalid("FINITE_POSITIVE_BODY_RECT_REQUIRED")
            }
            return TranscriptReaderOracle.Row(id: id, minY: rect.minY, maxY: rect.maxY)
        }.sorted { $0.minY < $1.minY }
    }
    // BEGIN ANCHOR_ADMISSION_DIAGNOSTIC_HELPERS
    private func anchorProbeScalar(_ value: Double) -> [String: Any] {
        let category: String
        if value.isFinite { category = "finite" }
        else if value.isNaN { category = "nan" }
        else { category = value.sign == .minus ? "negative_infinity" : "positive_infinity" }
        return ["value": value.isFinite ? value as Any : NSNull(),
                "finite": value.isFinite, "category": category]
    }
    private func anchorProbeRect(_ rect: NSRect) -> [String: Any] {
        let components = [("x", Double(rect.minX)), ("y", Double(rect.minY)),
                          ("width", Double(rect.width)), ("height", Double(rect.height))]
        var result: [String: Any] = [:]
        for (name, value) in components { result[name] = anchorProbeScalar(value) }
        result["all_finite"] = components.allSatisfy { $0.1.isFinite }
        result["nonfinite_components"] = components.filter { !$0.1.isFinite }.map { $0.0 }
        return result
    }
    private func anchorProbeToken(_ token: HistoryReadingWindow.Token?) -> Any {
        guard let token else { return NSNull() }
        return ["presentation": token.presentation.uuidString, "publication": token.publication,
                "interaction": token.interaction] as [String: Any]
    }
    private func anchorProbeFailure(_ error: Error) -> String {
        if let value = error as? ChatHistoryViewport.Failure {
            switch value {
            case .unavailable: return "viewport.unavailable"
            case .geometry: return "viewport.geometry"
            case .incompleteCoverage: return "viewport.incompleteCoverage"
            case .unknownProtectedID: return "viewport.unknownProtectedID"
            case .staleSnapshot: return "viewport.staleSnapshot"
            case .invalidPublication: return "viewport.invalidPublication"
            case .unpreparedPublication: return "viewport.unpreparedPublication"
            case .anchorChanged: return "viewport.anchorChanged"
            case .anchorNotPreserved: return "viewport.anchorNotPreserved"
            }
        }
        if let value = error as? TranscriptReaderOracle.Invalid {
            switch value { case .geometry: return "oracle.geometry"; case .missingAnchor: return "oracle.missingAnchor" }
        }
        return "other_error"
    }
    private func anchorProbeGeometry(_ tv: NSTextView, scroll: NSScrollView) -> [String: Any] {
        var value: [String: Any] = ["clip_bounds": anchorProbeRect(scroll.contentView.bounds),
            "text_bounds": anchorProbeRect(tv.bounds), "text_frame": anchorProbeRect(tv.frame),
            "text_attached_to_expected_scroll": tv.enclosingScrollView === scroll,
            "text_window_present": tv.window != nil]
        if let document = scroll.documentView {
            value["document_bounds"] = anchorProbeRect(document.bounds)
            value["document_frame"] = anchorProbeRect(document.frame)
            value["text_frame_converted_to_document"] = anchorProbeRect(tv.convert(tv.bounds, to: document))
        } else { value["document_missing"] = true }
        if let coordinator = tv.delegate as? TranscriptDocView.Coordinator {
            value["coordinator_available"] = true
            value["coordinator_dismantled"] = coordinator.dismantled
            value["coordinator_current_ids"] = coordinator.historyMessageIDs.map(\.uuidString)
        } else { value["coordinator_available"] = false }
        return value
    }
    private func anchorProbeCachedFullRows(_ tv: NSTextView, expected: ChatHistoryViewport) -> [String: Any] {
        // The caller has JUST performed the original measured(tv)/ensureLayout.
        // Do not call ensureLayout/docRows/layout again for this instrument.
        guard let coordinator = tv.delegate as? TranscriptDocView.Coordinator,
              let layout = tv.layoutManager, let container = tv.textContainer,
              let storage = tv.textStorage, let document = tv.enclosingScrollView?.documentView else {
            return ["available": false]
        }
        let bodyRanges = try? ranges(tv)
        var rows: [[String: Any]] = []
        for id in coordinator.historyMessageIDs {
            guard let range = coordinator.ranges[id], range.location >= 0, range.length > 0,
                  range.location <= storage.length, range.length <= storage.length - range.location else {
                return ["available": false, "range_refused": true]
            }
            let glyphs = layout.glyphRange(forCharacterRange: range, actualCharacterRange: nil)
            var rect = layout.boundingRect(forGlyphRange: glyphs, in: container)
            rect.origin.x += tv.textContainerOrigin.x; rect.origin.y += tv.textContainerOrigin.y
            rect = tv.convert(rect, to: document)
            var row: [String: Any] = ["id": id.uuidString, "character_location": range.location,
                "character_length": range.length, "rect": anchorProbeRect(rect),
                "min_y": anchorProbeScalar(Double(rect.minY)), "max_y": anchorProbeScalar(Double(rect.maxY))]
            if let body = bodyRanges?[id] {
                let bodyGlyphs = layout.glyphRange(forCharacterRange: body, actualCharacterRange: nil)
                var bodyRect = layout.boundingRect(forGlyphRange: bodyGlyphs, in: container)
                bodyRect.origin.x += tv.textContainerOrigin.x; bodyRect.origin.y += tv.textContainerOrigin.y
                bodyRect = tv.convert(bodyRect, to: document)
                row["body_character_location"] = body.location
                row["body_character_length"] = body.length
                row["body_rect"] = anchorProbeRect(bodyRect)
            } else { row["body_range_missing"] = true }
            rows.append(row)
        }
        return ["available": true, "coordinator_viewport_is_expected": coordinator.historyViewport === expected,
            "coordinator_dismantled": coordinator.dismantled,
            "coordinator_current_ids": coordinator.historyMessageIDs.map(\.uuidString), "full_block_rows": rows,
            "measurement_phase": "existing_body_layout_point_before_scroll_no_new_ensureLayout"]
    }
    // END ANCHOR_ADMISSION_DIAGNOSTIC_HELPERS
    // BEGIN ENTRY_GUARD_MIRROR_DIAGNOSTIC_HELPERS
    // BEGIN GUARD_PROBE_FIXED_FAILURE_TAG_HELPERS
    private func guardProbeFailure(phase: String, field: String, cause: String) -> NSError {
        NSError(domain: "HistoryMountedGuardProbe", code: 1, userInfo: [
            NSLocalizedDescriptionKey: "INSTRUMENT_INVALID: GUARD_MIRROR_TAGGED_FAILURE",
            "guard_probe_phase": phase, "guard_probe_field": field, "guard_probe_cause": cause])
    }
    private func guardProbeFailureTags(_ error: Error) -> [String: Any] {
        let value = error as NSError
        let phases: Set<String> = ["snapshot_after_call", "fresh_nil_disabled",
            "connected_enabled_untrusted", "matching_didReplace_trusted", "wrong_expected_objects",
            "foreign_disconnect_does_not_clear_owner", "owned_disconnect_nil_untrusted",
            "deactivated_disabled", "schema_controls", "calibration_complete"]
        let fields: Set<String> = ["frameTrusted", "enabled", "textView", "scrollView", "rowsNow", "idsNow",
            "frame_trusted", "saved_text_present", "saved_scroll_present", "saved_text_is_actual",
            "saved_scroll_is_expected", "actual_text_enclosing_present", "saved_scroll_is_actual_enclosing",
            "saved_text_enclosing_present", "saved_text_enclosing_is_saved_scroll",
            "saved_text_enclosing_document_present", "rows_provider_present", "ids_provider_present",
            "mutation", "provider_calls"]
        let causes: Set<String> = ["missing", "duplicate", "type", "expected_bool_mismatch",
            "nil_mutation", "bad_schema_admitted", "provider_invoked"]
        guard value.domain == "HistoryMountedGuardProbe", value.code == 1,
              let phase = value.userInfo["guard_probe_phase"] as? String, phases.contains(phase),
              let field = value.userInfo["guard_probe_field"] as? String, fields.contains(field),
              let cause = value.userInfo["guard_probe_cause"] as? String, causes.contains(cause) else {
            return ["tag_schema_valid": false,
                "failure": "INSTRUMENT_INVALID: GUARD_PROBE_UNRECOGNIZED_FAILURE_TAGS"]
        }
        return ["tag_schema_valid": true, "phase": phase, "field": field, "cause": cause,
            "failure": "INSTRUMENT_INVALID: GUARD_MIRROR_TAGGED_FAILURE"]
    }
    // END GUARD_PROBE_FIXED_FAILURE_TAG_HELPERS
    private typealias GuardProbeRows = () -> [TranscriptReaderOracle.Row]
    private typealias GuardProbeIDs = () -> [UUID]
    private func guardProbeTyped<T>(_ children: [Mirror.Child], label: String, as: T.Type,
                                    phase: String) throws -> T {
        let matches = children.filter { $0.label == label }
        guard !matches.isEmpty else { throw guardProbeFailure(phase: phase, field: label, cause: "missing") }
        guard matches.count == 1 else { throw guardProbeFailure(phase: phase, field: label, cause: "duplicate") }
        // Exact metadata rejects even a wrong-typed Optional.none. No pointer or
        // type description is emitted; conditional cast alone could erase nil.
        guard ObjectIdentifier(Swift.type(of: matches[0].value)) == ObjectIdentifier(T.self),
              let value = matches[0].value as? T else { throw guardProbeFailure(phase: phase, field: label, cause: "type") }
        return value
    }
    private func guardProbe(_ viewport: ChatHistoryViewport, actualText: NSTextView,
                            expectedScroll: NSScrollView, phase: String = "snapshot_after_call") throws -> [String: Any] {
        let children = Array(Mirror(reflecting: viewport).children) // exactly one Mirror capture
        let trusted: Bool = try guardProbeTyped(children, label: "frameTrusted", as: Bool.self, phase: phase)
        let enabled: Bool = try guardProbeTyped(children, label: "enabled", as: Bool.self, phase: phase)
        let savedText: NSTextView? = try guardProbeTyped(children, label: "textView", as: NSTextView?.self, phase: phase)
        let savedScroll: NSScrollView? = try guardProbeTyped(children, label: "scrollView", as: NSScrollView?.self, phase: phase)
        let rows: GuardProbeRows? = try guardProbeTyped(children, label: "rowsNow", as: GuardProbeRows?.self, phase: phase)
        let ids: GuardProbeIDs? = try guardProbeTyped(children, label: "idsNow", as: GuardProbeIDs?.self, phase: phase)
        // Read-only loads transiently retain the weak objects. Do not invoke
        // providers/currentToken/snapshot/layout or infer pre-call chronology.
        let savedEnclosing = savedText?.enclosingScrollView
        let actualEnclosing = actualText.enclosingScrollView
        var receipt: [String: Any] = ["schema_valid": true, "frame_trusted": trusted, "enabled": enabled,
            "saved_text_present": savedText != nil, "saved_scroll_present": savedScroll != nil,
            "saved_text_is_actual": savedText != nil && savedText === actualText,
            "saved_scroll_is_expected": savedScroll != nil && savedScroll === expectedScroll,
            "actual_text_enclosing_present": actualEnclosing != nil,
            "saved_scroll_is_actual_enclosing": savedScroll != nil && savedScroll === actualEnclosing,
            "saved_text_enclosing_present": savedEnclosing != nil,
            "saved_text_enclosing_is_saved_scroll": savedEnclosing != nil && savedEnclosing === savedScroll,
            "saved_text_enclosing_document_present": savedEnclosing?.documentView != nil,
            "rows_provider_present": rows != nil, "ids_provider_present": ids != nil]
        if let savedText {
            receipt["stored_text_category"] = "present"
            receipt["stored_text_window_present"] = savedText.window != nil
            receipt["stored_text_has_superview"] = savedText.superview != nil
            receipt["stored_scroll_equals_stored_text_enclosing_scroll"] = savedScroll != nil && savedScroll === savedText.enclosingScrollView
            let coordinator = savedText.delegate as? TranscriptDocView.Coordinator
            receipt["stored_text_delegate_is_coordinator"] = coordinator != nil
            if let coordinator {
                receipt["stored_text_delegate_category"] = "transcript_coordinator"
                receipt["stored_text_coordinator_dismantled"] = coordinator.dismantled
            } else {
                receipt["stored_text_delegate_category"] = savedText.delegate == nil ? "delegate_nil" : "other_delegate"
                receipt["stored_text_coordinator_dismantled"] = NSNull()
            }
        } else {
            receipt["stored_text_category"] = "nil"
            receipt["stored_text_delegate_category"] = "text_nil"
            for key in ["stored_text_window_present", "stored_text_has_superview",
                        "stored_scroll_equals_stored_text_enclosing_scroll",
                        "stored_text_delegate_is_coordinator", "stored_text_coordinator_dismantled"] {
                receipt[key] = NSNull()
            }
        }
        return receipt
    }
    #if DEBUG
    // HISTORY_CHRONOLOGY_DEBUG_ONLY
    private enum ChronologyPhase: String {
        case calibration, beforeBrowse = "before_browse", explicitBrowse = "explicit_browse"
        case anchorAttempt = "anchor_attempt"
    }
    @MainActor private final class ChronologyRecorder {
        struct Entry {
            let sequence: Int
            let phase: ChronologyPhase
            let event: ChatHistoryViewport.ChronologyEvent
        }
        private(set) var entries: [Entry] = []
        private(set) var seen = 0
        private(set) var dropped = 0
        var phase: ChronologyPhase
        var attached = false
        init(phase: ChronologyPhase) { self.phase = phase }
        var complete: Bool { attached && seen > 0 && dropped == 0 }
        func append(_ event: ChatHistoryViewport.ChronologyEvent) {
            seen += 1
            guard entries.count < 256 else { dropped += 1; return }
            entries.append(Entry(sequence: seen, phase: phase, event: event))
        }
        // Fixed enum/Bool encoding only. No descriptions, payloads or identities.
        private func fields(_ event: ChatHistoryViewport.ChronologyEvent) -> [String: Any] {
            switch event {
            case let .activatePresentationReset(before, after):
                return ["event": "activate_presentation_reset", "trusted_before": before, "trusted_after": after]
            case let .activateCompleted(trusted):
                return ["event": "activate_completed", "trusted": trusted]
            case let .connectReplacementReset(before, after):
                return ["event": "connect_replacement_reset", "trusted_before": before, "trusted_after": after]
            case .connectNewOwner: return ["event": "connect_new_owner"]
            case let .connectCompleted(trusted): return ["event": "connect_completed", "trusted": trusted]
            case let .disconnectForeignIgnored(trusted):
                return ["event": "disconnect_foreign_ignored", "trusted": trusted]
            case let .disconnectOwnedReset(before, after):
                return ["event": "disconnect_owned_reset", "trusted_before": before, "trusted_after": after]
            case let .willReplaceEntered(trusted): return ["event": "will_replace_entered", "trusted": trusted]
            case .willReplaceBlocked: return ["event": "will_replace_blocked"]
            case .willReplaceNoTokenReadingRefused: return ["event": "will_replace_no_token_reading_refused"]
            case .willReplaceLegacyNil: return ["event": "will_replace_legacy_nil"]
            case .willReplaceInvalidPublication: return ["event": "will_replace_invalid_publication"]
            case .willReplaceReadingUntrusted: return ["event": "will_replace_reading_untrusted"]
            case let .willReplaceMutationPrepared(trusted):
                return ["event": "will_replace_mutation_prepared", "trusted": trusted]
            case let .didReplaceNil(trusted): return ["event": "did_replace_nil", "trusted": trusted]
            case let .didReplacePresentationMismatch(trusted):
                return ["event": "did_replace_presentation_mismatch", "trusted": trusted]
            case let .didReplaceApplied(before, after, admitted):
                return ["event": "did_replace_applied", "trusted_before": before,
                    "trusted_after": after, "admitted": admitted]
            case let .disconnectCallsite(reason, dismantled):
                return ["event": "disconnect_callsite", "reason": reason.rawValue,
                    "caller_dismantled": dismantled]
            case let .connectCallsite(origin, dismantled, writeSite):
                return ["event": "connect_callsite", "origin": origin.rawValue,
                    "caller_dismantled": dismantled, "write_site_view": writeSite.rawValue]
            case let .transcriptEqualKeyReturn(trusted, dismantled, writeSite):
                return ["event": "transcript_equal_key_return", "trusted": trusted,
                    "caller_dismantled": dismantled, "write_site_view": writeSite.rawValue]
            }
        }
        func receipt() -> [String: Any] {
            ["schema_version": 1, "capacity": 256, "seen": seen, "dropped": dropped,
             "capture_attached": attached, "qualified_complete_capture": complete,
             "initial_default_mount_prefix": "UNKNOWN_NOT_CAPTURED",
             "entries": entries.map { entry -> [String: Any] in
                 var row = fields(entry.event)
                 row["sequence"] = entry.sequence; row["phase"] = entry.phase.rawValue
                 return row
             }]
        }
    }
    // Memory/control encoding only: these calls DO NOT represent native lifecycle.
    private func chronologyCallerMemoryControls(text: NSTextView, otherText: NSTextView) -> [String: Any] {
        let coordinator = TranscriptDocView.Coordinator()
        let initialNone = coordinator.historyWriteSiteViewForTesting(text) == .none
        coordinator.lastHistoryWriteSiteTextForTesting = text
        let same = coordinator.historyWriteSiteViewForTesting(text)
        let different = coordinator.historyWriteSiteViewForTesting(otherText)
        coordinator.lastHistoryWriteSiteTextForTesting = nil
        let cleared = coordinator.historyWriteSiteViewForTesting(text)
        let recorder = ChronologyRecorder(phase: .calibration); recorder.attached = true
        let diagnosticOnly = ChatHistoryViewport()
        diagnosticOnly.chronologyForTesting = { [recorder] event in recorder.append(event) }
        defer { diagnosticOnly.chronologyForTesting = nil }
        diagnosticOnly.recordDisconnectCallsiteForTesting(.coordinatorReassignment, callerDismantled: false)
        diagnosticOnly.recordDisconnectCallsiteForTesting(.representableDismantle, callerDismantled: true)
        diagnosticOnly.recordConnectCallsiteForTesting(.nativeMount, callerDismantled: false, writeSiteView: same)
        diagnosticOnly.recordConnectCallsiteForTesting(.representableUpdate, callerDismantled: true, writeSiteView: different)
        diagnosticOnly.recordConnectCallsiteForTesting(.representableUpdate, callerDismantled: false, writeSiteView: cleared)
        diagnosticOnly.recordTranscriptEqualKeyReturnForTesting(callerDismantled: false, writeSiteView: same)
        diagnosticOnly.recordTranscriptEqualKeyReturnForTesting(callerDismantled: true, writeSiteView: different)
        diagnosticOnly.recordTranscriptEqualKeyReturnForTesting(callerDismantled: false, writeSiteView: cleared)
        let expectedPayloads: [[String: Any]] = [
            ["event": "disconnect_callsite", "reason": "coordinator_reassignment", "caller_dismantled": false],
            ["event": "disconnect_callsite", "reason": "representable_dismantle", "caller_dismantled": true],
            ["event": "connect_callsite", "origin": "native_mount", "caller_dismantled": false, "write_site_view": "SAME"],
            ["event": "connect_callsite", "origin": "representable_update", "caller_dismantled": true, "write_site_view": "DIFFERENT_LIVE"],
            ["event": "connect_callsite", "origin": "representable_update", "caller_dismantled": false, "write_site_view": "NONE"],
            ["event": "transcript_equal_key_return", "trusted": false, "caller_dismantled": false, "write_site_view": "SAME"],
            ["event": "transcript_equal_key_return", "trusted": false, "caller_dismantled": true, "write_site_view": "DIFFERENT_LIVE"],
            ["event": "transcript_equal_key_return", "trusted": false, "caller_dismantled": false, "write_site_view": "NONE"]
        ]
        let expected = expectedPayloads.enumerated().map { index, row -> [String: Any] in
            var result = row; result["sequence"] = index + 1; result["phase"] = "calibration"
            return result
        }
        let actual = recorder.receipt()
        let encodedActual = try? JSONSerialization.data(withJSONObject: actual["entries"] ?? [], options: [.sortedKeys])
        let encodedExpected = try? JSONSerialization.data(withJSONObject: expected, options: [.sortedKeys])
        let checks = ["weak_witness_initial_none": initialNone,
            "weak_witness_same": same == .same,
            "weak_witness_different_live": different == .differentLive,
            "weak_witness_cleared_none": cleared == .none,
            "typed_callsite_and_equality_encoding_exact": encodedActual != nil && encodedExpected != nil
                && encodedActual == encodedExpected,
            "control_capture_bounded_complete": recorder.complete && recorder.seen == 8 && recorder.dropped == 0]
        return ["kind": "PURE_MEMORY_ENCODING_AND_WEAK_EQUALITY_NOT_NATIVE_LIFECYCLE",
            "qualified": checks.values.allSatisfy { $0 }, "checks": checks, "encoding_receipt": actual]
    }
    private func chronologyCalibrationChecks(_ recorder: ChronologyRecorder,
                                             checkpoints: [Int]) -> [String: Bool] {
        let expected: [ChatHistoryViewport.ChronologyEvent] = [
            .connectNewOwner, .connectCompleted(trusted: false),
            .activatePresentationReset(trustedBefore: false, trustedAfter: false),
            .activateCompleted(trusted: false), .willReplaceEntered(trusted: false),
            .willReplaceMutationPrepared(trusted: false),
            .didReplaceApplied(trustedBefore: false, trustedAfter: true, admitted: true),
            .disconnectForeignIgnored(trusted: true),
            .disconnectOwnedReset(trustedBefore: true, trustedAfter: false)]
        // Recorder-only overflow opposite; never calls a viewport/native lifecycle.
        let overflow = ChronologyRecorder(phase: .calibration); overflow.attached = true
        for _ in 0...256 { overflow.append(.connectNewOwner) }
        return ["actual_order_and_values": recorder.entries.map(\.event) == expected,
            "actual_seven_phase_boundaries": checkpoints == [0, 4, 7, 7, 8, 9, 9],
            "actual_complete": recorder.complete && recorder.seen == 9,
            "overflow_refused": !overflow.complete && overflow.entries.count == 256
                && overflow.seen == 257 && overflow.dropped == 1]
    }
    #endif
    private func guardProbeCalibration() throws -> [String: Any] {
        // Flags/identity lifecycle calibration ONLY: no NSWindow, document
        // storage, snapshot, rows measurement, native event or render claim.
        let viewport = ChatHistoryViewport()
        #if DEBUG
        // HISTORY_CHRONOLOGY_DEBUG_ONLY
        let chronology = ChronologyRecorder(phase: .calibration)
        chronology.attached = true
        viewport.chronologyForTesting = { [chronology] event in chronology.append(event) }
        var chronologyCheckpoints: [Int] = []
        #endif
        let scroll = NSScrollView(frame: NSRect(x: 0, y: 0, width: 200, height: 100))
        let text = NSTextView(frame: NSRect(x: 0, y: 0, width: 200, height: 200))
        scroll.documentView = text
        let otherScroll = NSScrollView(frame: NSRect(x: 0, y: 0, width: 200, height: 100))
        let otherText = NSTextView(frame: NSRect(x: 0, y: 0, width: 200, height: 200))
        otherScroll.documentView = otherText
        defer {
            #if DEBUG
            // HISTORY_CHRONOLOGY_DEBUG_ONLY
            viewport.chronologyForTesting = nil
            #endif
            viewport.disconnect(text); viewport.deactivate()
        }
        var phases: [[String: Any]] = []
        var providerCalls = 0
        func observe(_ phase: String, expected: [String: Bool], actualText: NSTextView? = nil,
                     expectedScroll: NSScrollView? = nil) throws {
            var facts = try guardProbe(viewport, actualText: actualText ?? text,
                expectedScroll: expectedScroll ?? scroll, phase: phase)
            if let key = expected.keys.sorted().first(where: { facts[$0] as? Bool != expected[$0] }) {
                throw guardProbeFailure(phase: phase, field: key, cause: "expected_bool_mismatch")
            }
            facts["phase"] = phase
            #if DEBUG
            // HISTORY_CHRONOLOGY_DEBUG_ONLY
            chronologyCheckpoints.append(chronology.seen)
            facts["chronology_sequence"] = chronology.seen
            #endif
            phases.append(facts)
        }
        try observe("fresh_nil_disabled", expected: ["frame_trusted": false, "enabled": false,
            "saved_text_present": false, "saved_scroll_present": false,
            "rows_provider_present": false, "ids_provider_present": false])
        viewport.connect(text, rowsNow: { providerCalls += 1; return [] },
            idsNow: { providerCalls += 1; return [] }, selectionIDsNow: { [] })
        viewport.activate(presentation: UUID(), browsing: false, isPresented: { true }, callbacks: .init())
        try observe("connected_enabled_untrusted", expected: ["frame_trusted": false, "enabled": true,
            "saved_text_present": true, "saved_scroll_present": true, "saved_text_is_actual": true,
            "saved_scroll_is_expected": true, "saved_scroll_is_actual_enclosing": true,
            "saved_text_enclosing_is_saved_scroll": true, "saved_text_enclosing_document_present": true,
            "rows_provider_present": true, "ids_provider_present": true])
        let mutation = try viewport.willReplace(nextIDs: [], nextPublication: 0)
        guard mutation != nil else { throw guardProbeFailure(phase: "matching_didReplace_trusted", field: "mutation", cause: "nil_mutation") }
        viewport.didReplace(mutation, publication: 0)
        try observe("matching_didReplace_trusted", expected: ["frame_trusted": true, "enabled": true,
            "saved_text_is_actual": true, "saved_scroll_is_actual_enclosing": true])
        try observe("wrong_expected_objects", expected: ["frame_trusted": true,
            "saved_text_present": true, "saved_scroll_present": true,
            "saved_text_is_actual": false, "saved_scroll_is_expected": false,
            "saved_scroll_is_actual_enclosing": false, "saved_text_enclosing_is_saved_scroll": true],
            actualText: otherText, expectedScroll: otherScroll)
        viewport.disconnect(otherText)
        try observe("foreign_disconnect_does_not_clear_owner", expected: ["frame_trusted": true,
            "saved_text_is_actual": true, "saved_scroll_is_actual_enclosing": true])
        // Parser negatives derive from this ACTUAL viewport's reflected fields;
        // no fabricated matching-class object stands in for healthy lifecycle.
        let actualChildren = Array(Mirror(reflecting: viewport).children)
        func rejected(_ candidate: [Mirror.Child], cause expectedCause: String,
                      optionalText: Bool = false) throws -> Bool {
            do {
                if optionalText {
                    let _: NSTextView? = try guardProbeTyped(candidate, label: "textView", as: NSTextView?.self, phase: "schema_controls")
                } else {
                    let _: Bool = try guardProbeTyped(candidate, label: "frameTrusted", as: Bool.self, phase: "schema_controls")
                }
            } catch {
                let tags = guardProbeFailureTags(error)
                guard tags["tag_schema_valid"] as? Bool == true,
                      tags["phase"] as? String == "schema_controls",
                      tags["field"] as? String == (optionalText ? "textView" : "frameTrusted"),
                      tags["cause"] as? String == expectedCause else { throw error }
                return true
            }
            throw guardProbeFailure(phase: "schema_controls",
                field: optionalText ? "textView" : "frameTrusted", cause: "bad_schema_admitted")
        }
        let missing = actualChildren.filter { $0.label != "frameTrusted" }
        let trustedChild = actualChildren.filter { $0.label == "frameTrusted" }
        guard trustedChild.count == 1 else { throw guardProbeFailure(phase: "schema_controls",
            field: "frameTrusted", cause: trustedChild.isEmpty ? "missing" : "duplicate") }
        var wrongType = missing
        wrongType.append((label: "frameTrusted", value: "wrong-type"))
        var wrongOptional = actualChildren.filter { $0.label != "textView" }
        wrongOptional.append((label: "textView", value: Optional<NSScrollView>.none as Any))
        let schemaControls = ["missing_refused": try rejected(missing, cause: "missing"),
            "duplicate_refused": try rejected(actualChildren + trustedChild, cause: "duplicate"),
            "wrong_type_refused": try rejected(wrongType, cause: "type"),
            "wrong_optional_nil_type_refused": try rejected(wrongOptional, cause: "type", optionalText: true)]
        viewport.disconnect(text)
        try observe("owned_disconnect_nil_untrusted", expected: ["frame_trusted": false, "enabled": true,
            "saved_text_present": false, "saved_scroll_present": false,
            "saved_text_is_actual": false, "saved_scroll_is_actual_enclosing": false,
            "rows_provider_present": false, "ids_provider_present": false])
        viewport.deactivate()
        try observe("deactivated_disabled", expected: ["frame_trusted": false, "enabled": false])
        guard providerCalls == 0 else { throw guardProbeFailure(phase: "calibration_complete",
            field: "provider_calls", cause: "provider_invoked") }
        #if DEBUG
        // HISTORY_CHRONOLOGY_DEBUG_ONLY
        let chronologyChecks = chronologyCalibrationChecks(chronology, checkpoints: chronologyCheckpoints)
        var chronologyFacts = chronology.receipt()
        chronologyFacts["checks"] = chronologyChecks
        let callerMemoryControls = chronologyCallerMemoryControls(text: text, otherText: otherText)
        let callerMemoryQualified = callerMemoryControls["qualified"] as? Bool == true
        chronologyFacts["caller_memory_controls"] = callerMemoryControls
        chronologyFacts["qualified"] = chronologyChecks.values.allSatisfy { $0 }
            && callerMemoryQualified
        phases[phases.count - 1]["chronology_calibration"] = chronologyFacts
        guard chronologyChecks.values.allSatisfy({ $0 }), callerMemoryQualified else {
            throw NSError(domain: "HistoryChronologyProbe", code: 1, userInfo: [
                NSLocalizedDescriptionKey: "INSTRUMENT_INVALID: CHRONOLOGY_CALIBRATION",
                "chronology_calibration": chronologyFacts])
        }
        #endif
        return ["qualified": true, "kind": "actual_flags_identity_lifecycle_not_storage_render",
            "phases": phases, "schema_controls": schemaControls, "provider_calls": providerCalls]
    }
    // END ENTRY_GUARD_MIRROR_DIAGNOSTIC_HELPERS
    private func send(_ chat: CommandemChat, _ object: [String: Any]) throws {
        let data = try JSONSerialization.data(withJSONObject: object, options: [.sortedKeys])
        _ = try JSONDecoder().decode(ChatEvent.self, from: data)
        chat.handle(data)
    }
    private func writeFacts(_ facts: [String: Any], to url: URL) throws {
        let bytes = try JSONSerialization.data(withJSONObject: facts, options: [.prettyPrinted, .sortedKeys])
        try bytes.write(to: url, options: [.atomic])
        let handle = try FileHandle(forWritingTo: url)
        try handle.synchronize(); try handle.close()
    }

    private func digest(_ data: Data) -> String {
        SHA256.hash(data: data).map { String(format: "%02x", $0) }.joined()
    }
    private func physicalPathMatchesRaw(_ path: String) -> Bool {
        guard let resolved = realpath(path, nil) else { return false }
        defer { free(resolved) }
        return String(cString: resolved) == path
    }
    private func ownedData(_ path: String, root: URL, mode: Int, cap: Int) throws -> Data {
        let url = URL(fileURLWithPath: path)
        guard path.hasPrefix(root.path + "/"), physicalPathMatchesRaw(path) else { throw invalid("OWNED_PHYSICAL_FILE_PATH_REQUIRED") }
        let info = try FileManager.default.attributesOfItem(atPath: path)
        guard info[.type] as? FileAttributeType == .typeRegular,
              (info[.posixPermissions] as? NSNumber)?.intValue == mode,
              (info[.ownerAccountID] as? NSNumber)?.uint32Value == getuid(),
              let bytes = (info[.size] as? NSNumber)?.intValue, bytes > 0, bytes <= cap else {
            throw invalid("OWNED_REGULAR_BOUNDED_FILE_REQUIRED")
        }
        return try Data(contentsOf: url)
    }
    private func loadFixture() throws -> (MountedRealCLIFixture, URL, [String: Any], [String: Any]) {
        let environment = ProcessInfo.processInfo.environment
        // This test requires an external, out-of-process harness to mount a
        // real CLI fixture under /private/var/tmp/c-hc-* and hand its path +
        // digest in via these two env vars; nothing in this repo's own build
        // or test invocation sets them, so an ordinary `swift test` run has
        // no such harness. That is an absent opt-in, not a product defect --
        // skip rather than fail, matching this suite's existing convention
        // for other environment-gated real-CLI/real-permission probes (see
        // AppKitTranscriptProbeTests' XCTSkipUnless(COMMANDEM_PROBES == "1")).
        guard let path = environment["COMMANDEM_HISTORY_MOUNT_FIXTURE"],
              let expected = environment["COMMANDEM_HISTORY_MOUNT_FIXTURE_SHA256"], expected.count == 64 else {
            throw XCTSkip("Requires an external real-CLI fixture mount via COMMANDEM_HISTORY_MOUNT_FIXTURE; not supplied in this run.")
        }
        let url = URL(fileURLWithPath: path), root = url.deletingLastPathComponent()
        let rootInfo = try FileManager.default.attributesOfItem(atPath: root.path)
        guard root.path.hasPrefix("/private/var/tmp/c-hc-"), physicalPathMatchesRaw(root.path),
              rootInfo[.type] as? FileAttributeType == .typeDirectory,
              (rootInfo[.posixPermissions] as? NSNumber)?.intValue == 0o700,
              (rootInfo[.ownerAccountID] as? NSNumber)?.uint32Value == getuid() else {
            throw invalid("EXACT_PRIVATE_SAMPLE_ROOT_REQUIRED")
        }
        let data = try ownedData(path, root: root, mode: 0o600, cap: 128 * 1024)
        guard digest(data) == expected else { throw invalid("REAL_CLI_FIXTURE_HASH_DRIFT") }
        let fixture = try JSONDecoder().decode(MountedRealCLIFixture.self, from: data)
        guard fixture.schemaVersion == 1, fixture.account == "default", fixture.project == "SyntheticMounted",
              fixture.session == "mounted-session", fixture.projectCwd == root.appendingPathComponent("home/project").path,
              fixture.actualInitialCursor.utf8.count > 0, fixture.actualInitialCursor.utf8.count <= 8192 else {
            throw invalid("REAL_CLI_SCOPE_FIXTURE_INVALID")
        }
        let allowed = Set(["HOME", "USERPROFILE", "CFFIXED_USER_HOME", "COMMANDEM_HOME", "POLARIS_HOME",
            "CODEX_HOME", "CLAUDE_CONFIG_DIR", "GEMINI_CLI_HOME", "COMMANDEM_NO_DOTENV", "POLARIS_NO_DOTENV",
            "TMPDIR", "TMP", "TEMP", "PATH", "LANG", "LC_ALL", "TERM", "GOMAXPROCS", "HISTORY_PAGE_VENDOR_MARKER"])
        guard Set(fixture.runtimeEnvironment.keys) == allowed,
              fixture.runtimeEnvironment.allSatisfy({ environment[$0.key] == $0.value }),
              fixture.runtimeEnvironment["HOME"] == root.appendingPathComponent("home").path,
              fixture.runtimeEnvironment["COMMANDEM_HOME"] == root.appendingPathComponent("home/support").path,
              fixture.runtimeEnvironment["POLARIS_HOME"] == fixture.runtimeEnvironment["COMMANDEM_HOME"],
              fixture.runtimeEnvironment["CODEX_HOME"] == root.appendingPathComponent("home/.codex").path,
              fixture.runtimeEnvironment["PATH"] == root.appendingPathComponent("fakebin").path,
              fixture.runtimeEnvironment["COMMANDEM_NO_DOTENV"] == "1",
              fixture.runtimeEnvironment["POLARIS_NO_DOTENV"] == "1" else {
            throw invalid("PARENT_PRIVATE_ENVIRONMENT_NOT_DELIVERED")
        }
        let forbidden = Set(["OPENAI_API_KEY", "ANTHROPIC_API_KEY", "GEMINI_API_KEY", "GOOGLE_API_KEY",
            "GOOGLE_AI_STUDIO_API_KEY", "CLAUDE_CODE_OAUTH_TOKEN", "CODEX_API_KEY"])
        guard forbidden.isDisjoint(with: Set(environment.keys)) else { throw invalid("CREDENTIAL_ENVIRONMENT_NOT_SCRUBBED") }
        let binary = try ownedData(fixture.binary, root: root, mode: 0o700, cap: 64 * 1024 * 1024)
        let selected = try ownedData(fixture.selectedTranscript, root: root, mode: 0o600, cap: 1024 * 1024)
        let initial = try ownedData(fixture.initialJSON, root: root, mode: 0o600, cap: 1024 * 1024)
        let older = try ownedData(fixture.olderJSON, root: root, mode: 0o600, cap: 1024 * 1024)
        guard digest(binary) == fixture.binarySHA256, digest(selected) == fixture.selectedSHA256,
              digest(initial) == fixture.initialSHA256, digest(older) == fixture.olderSHA256 else {
            throw invalid("REAL_BINARY_TRANSCRIPT_OR_JSON_HASH_DRIFT")
        }
        func page(_ bytes: Data) throws -> [String: Any] {
            let envelope = try XCTUnwrap(try JSONSerialization.jsonObject(with: bytes) as? [String: Any])
            guard Set(envelope.keys) == Set(["schema_version", "history_page"]),
                  envelope["schema_version"] as? Int == 1, let value = envelope["history_page"] as? [String: Any],
                  value["schema_version"] as? Int == 1, value["provider"] as? String == "codex",
                  value["account"] as? String == fixture.account, value["session"] as? String == fixture.session,
                  value["representation"] as? String == "response_item", value["source_current"] as? Bool == true,
                  let rows = value["rows"] as? [[String: Any]], rows.count == 40,
                  rows.allSatisfy({ $0["event"] as? String == "message" && $0["role"] as? String == "assistant" && $0["historical"] as? Bool == true }) else {
                throw invalid("ACTUAL_FORTY_ROW_PAGE_ENVELOPE_REQUIRED")
            }
            return value
        }
        let initialPage = try page(initial), olderPage = try page(older)
        let initialRows = try XCTUnwrap(initialPage["rows"] as? [[String: Any]])
        let olderRows = try XCTUnwrap(olderPage["rows"] as? [[String: Any]])
        let firstIDs = initialRows.compactMap { $0["source_id"] as? String }
        let earlierIDs = olderRows.compactMap { $0["source_id"] as? String }
        guard Set(firstIDs).count == 40, Set(earlierIDs).count == 40,
              Set(firstIDs) == Set(fixture.initialSourceIDs), Set(earlierIDs) == Set(fixture.olderSourceIDs),
              Set(firstIDs).isDisjoint(with: Set(earlierIDs)),
              initialPage["next_cursor"] as? String == fixture.actualInitialCursor,
              initialPage["has_more"] as? Bool == true else { throw invalid("ACTUAL_SOURCE_IDS_CURSOR_REQUIRED") }
        return (fixture, root, initialPage, olderPage)
    }

    func testMounted360RealCLIActualOlderPagePreservesAttributedBodyReader() throws {
        guard NSClassFromString("XCTestCase") != nil, !ChatTrace.enabled,
              TestPrefsOverride.active == nil, HistoryPageCapture.Admission.shared.activeCount == 0 else {
            throw invalid("FRESH_DEDICATED_XCTEST_OVERRIDES_AND_CAPTURE_POOL_REQUIRED")
        }
        let (fixture, sampleRoot, initialPage, olderPage) = try loadFixture()
        guard ChatTranscriptCache.get(fixture.session) == nil,
              ChatLastRead.pendingForTesting(fixture.project) == nil else { throw invalid("FRESH_PROCESS_MEMORY_REQUIRED") }
        let root = sampleRoot.appendingPathComponent("ui-evidence-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        let suite = "commandem-history-real360-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        guard defaults.persistentDomain(forName: suite)?.isEmpty != false else { throw invalid("FRESH_SUITE_REQUIRED") }
        let previousDefaults = TestPrefsOverride.active
        let previousJournal = InteractionEventJournal.pathOverride
        InteractionEventJournal.flushForTesting()
        TestPrefsOverride.active = defaults
        InteractionEventJournal.pathOverride = root.appendingPathComponent("interaction.jsonl")
        defaults.set(false, forKey: "commandem.chatSmartReplies")
        defaults.set(ChatLifecyclePrefs.ResumeUnsent.chip.rawValue, forKey: ChatLifecyclePrefs.resumeUnsentKey)
        var ownedChat: CommandemChat?
        var ownedState: HostState?
        var ownedWindow: NSWindow?
        var ownedHost: NSView?
        #if DEBUG
        // HISTORY_CHRONOLOGY_DEBUG_ONLY
        let chronology = ChronologyRecorder(phase: .beforeBrowse)
        weak var chronologyViewport: ChatHistoryViewport?
        #endif
        var facts: [String: Any] = ["phase": "private_setup", "width": 360, "capture_leases_initial": 0,
            "claim": "explicit_controller_action_real_CLI_not_HID", "forced_EOF": false,
            "initial_page_sha256": fixture.initialSHA256, "expected_older_sha256": fixture.olderSHA256,
            "actual_older_has_more": olderPage["has_more"] ?? NSNull()]
        defer {
            #if DEBUG
            // HISTORY_CHRONOLOGY_DEBUG_ONLY
            chronologyViewport?.chronologyForTesting = nil
            facts["frame_trust_chronology"] = chronology.receipt()
            #endif
            // Facts are measured and persisted while UI/overrides still own them.
            facts["capture_leases_before_teardown"] = HistoryPageCapture.Admission.shared.activeCount
            facts["failure"] = ownedState?.presentation?.failure ?? "none"
            facts["current_publication"] = ownedState?.presentation?.publication ?? 0
            facts["current_restore_pending"] = ownedState?.presentation?.batch?.restorePending ?? false
            facts["current_restore_failed"] = ownedState?.presentation?.batch?.restoreFailed ?? false
            facts["current_painted_ids"] = ownedState?.presentation?.batch?.windowIDs.map(\.uuidString) ?? []
            do { try writeFacts(facts, to: root.appendingPathComponent("RAW_FACTS.json")) }
            catch { XCTFail("INSTRUMENT_INVALID: raw facts write failed: \(error)") }
            ownedState?.presentation?.deactivate(); ownedState?.owner.deactivate()
            ownedWindow?.contentView = nil; ownedHost?.removeFromSuperview(); ownedWindow?.close()
            do { try wait("CAPTURE_LEASE_TEARDOWN", bound: 3) { HistoryPageCapture.Admission.shared.activeCount == 0 } }
            catch { XCTFail(String(describing: error)) }
            ownedChat?.stop()
            ChatLastRead.flush(fixture.project); ChatLastRead.resetForTesting()
            InteractionEventJournal.flushForTesting()
            InteractionEventJournal.pathOverride = previousJournal
            TestPrefsOverride.active = previousDefaults
            defaults.removePersistentDomain(forName: suite)
            // No post-teardown UI/geometry acceptance. Retain exact owned facts.
            print("HISTORY_REAL_CLI_MOUNTED360_FACTS " + root.appendingPathComponent("RAW_FACTS.json").path)
        }
        // BEGIN ENTRY_GUARD_MIRROR_CALIBRATION
        do {
            facts["entry_guard_probe_calibration"] = try guardProbeCalibration()
        } catch {
            var failure = guardProbeFailureTags(error)
            #if DEBUG
            // HISTORY_CHRONOLOGY_DEBUG_ONLY
            let chronologyError = error as NSError
            if chronologyError.domain == "HistoryChronologyProbe", chronologyError.code == 1,
               let captured = chronologyError.userInfo["chronology_calibration"] as? [String: Any] {
                failure["chronology_calibration"] = captured
            }
            #endif
            failure["qualified"] = false
            failure["kind"] = "actual_flags_identity_lifecycle_not_storage_render"
            facts["entry_guard_probe_calibration"] = failure
            throw error // existing defer persists controlled tags before teardown
        }
        // END ENTRY_GUARD_MIRROR_CALIBRATION
        let chat = CommandemChat(); ownedChat = chat
        let state = HostState(); ownedState = state
        let originalOwner = state.owner, navigation = state.owner.navigation
        chat.registryProject = fixture.project; chat.registryPreferenceKey = fixture.project; chat.registryAgent = "codex"
        chat.setLastStartArgsForTesting(commandemPath: fixture.binary, project: fixture.project, agent: "codex")
        chat.testPrepareForStart(resume: fixture.session, fork: false, project: fixture.project)
        chat.testSetSessionID(fixture.session)
        try send(chat, ["event": "hello", "provider": "codex", "account": fixture.account,
                        "project": fixture.project, "resumed": fixture.session, "incognito": false])
        for row in try XCTUnwrap(initialPage["rows"] as? [[String: Any]]) { try send(chat, row) }
        var rowFreeMetadata = initialPage
        rowFreeMetadata["rows"] = [[String: Any]]() // The ONLY mutation of actual initial metadata.
        try send(chat, ["event": "history_page", "history_page": rowFreeMetadata])
        try send(chat, ["event": "ready"])
        let saved = try XCTUnwrap(chat.savedHistory)
        let initialIDs = Set(saved.messages.map(\.id))
        guard initialIDs.count == 40, Set(saved.messages.map(\.sourceID)) == Set(fixture.initialSourceIDs),
              chat.processIdentifierForTesting == nil else { throw invalid("EXACT_ACTUAL_INITIAL_REPLAY_REQUIRED") }
        let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 360, height: 620),
                              styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        ownedWindow = window
        let host = NSHostingView(rootView: AnyView(Host(chat: chat, project: fixture.project, state: state)
            .defaultAppStorage(defaults).frame(width: 360, height: 620)))
        ownedHost = host; window.contentView = host
        host.setFrameSize(NSSize(width: 360, height: 620)); host.layoutSubtreeIfNeeded()
        facts["phase"] = "initial_default_doc"
        try wait("INITIAL_DEFAULT_DOC", bound: 3) {
            state.presentation?.isAvailable == true && state.presentation?.viewport.currentToken != nil
                && (try? self.ownedText(host, exact: nil, within: initialIDs)) != nil
        }
        let presentation = try XCTUnwrap(state.presentation)
        #if DEBUG
        // HISTORY_CHRONOLOGY_DEBUG_ONLY
        chronologyViewport = presentation.viewport
        chronology.attached = true
        presentation.viewport.chronologyForTesting = { [chronology] event in chronology.append(event) }
        #endif
        guard state.owner === originalOwner, presentation.navigation === navigation else { throw invalid("SAME_FIRST_MOUNT_OWNER_NAVIGATION_REQUIRED") }
        #if DEBUG
        // HISTORY_CHRONOLOGY_DEBUG_ONLY
        chronology.phase = .explicitBrowse
        #endif
        presentation.browseSavedHistory() // Production source action, not a click/HID claim.
        facts["phase"] = "explicit_browse"
        try wait("BROWSING_ACTUAL_FORTY_BODY_DOC", bound: 3) {
            presentation.isBrowsing && presentation.displayedMessages.count == 40
                && (try? self.ownedText(host, exact: initialIDs, within: initialIDs)) != nil
        }
        let browsingBinding = try XCTUnwrap(presentation.bindingID)
        let text = try ownedText(host, exact: initialIDs, within: initialIDs)
        let scroll = try XCTUnwrap(text.enclosingScrollView), rows = try measured(text)
        guard rows.count == 40, rows[5].minY > 0,
              scroll.documentView!.bounds.height > scroll.contentView.bounds.height else { throw invalid("FORTY_SCROLLABLE_BODY_ROWS_REQUIRED") }
        // BEGIN ANCHOR_ADMISSION_DIAGNOSTIC_INITIAL
        facts["anchor_probe_body_rows_before_scroll"] = rows.map {
            ["id": $0.id.uuidString, "min_y": anchorProbeScalar($0.minY),
             "max_y": anchorProbeScalar($0.maxY)] as [String: Any]
        }
        facts["anchor_probe_target"] = ["id": rows[5].id.uuidString,
            "min_y": anchorProbeScalar(rows[5].minY), "max_y": anchorProbeScalar(rows[5].maxY),
            "requested_origin_y": anchorProbeScalar(rows[5].minY + 5)] as [String: Any]
        facts["anchor_probe_full_rows_before_scroll"] = anchorProbeCachedFullRows(text, expected: presentation.viewport)
        facts["anchor_probe_origin_before_scroll"] = anchorProbeScalar(Double(scroll.contentView.bounds.minY))
        var anchorProbeAttempts = 0
        // END ANCHOR_ADMISSION_DIAGNOSTIC_INITIAL
        scroll.contentView.scroll(to: NSPoint(x: 0, y: rows[5].minY + 5))
        scroll.reflectScrolledClipView(scroll.contentView)
        #if DEBUG
        // HISTORY_CHRONOLOGY_DEBUG_ONLY
        chronology.phase = .anchorAttempt
        #endif
        try wait("NATIVE_BODY_ANCHOR_ADMISSION", bound: 1) {
            // BEGIN ANCHOR_ADMISSION_DIAGNOSTIC_CONDITION
            anchorProbeAttempts += 1
            var receipt: [String: Any]
            let admitted: Bool
            do {
                let native = try presentation.viewport.snapshotForAdoption() // exactly the existing ONE call
                admitted = native.evidence.anchorID == rows[5].id
                receipt = ["result": "success", "native_anchor": native.evidence.anchorID.uuidString,
                    "current_ids": native.evidence.currentIDs.map(\.uuidString),
                    "visible_ids": native.evidence.visibleIDs.map(\.uuidString).sorted(),
                    "returned_token": anchorProbeToken(native.evidence.token)]
            } catch {
                admitted = false
                receipt = ["result": "failure", "failure": anchorProbeFailure(error),
                    "public_token_after_failure": anchorProbeToken(presentation.viewport.currentToken)]
            }
            // BEGIN ENTRY_GUARD_MIRROR_RECEIPT
            do {
                receipt["entry_guard_probe_after_existing_snapshot"] = try guardProbe(
                    presentation.viewport, actualText: text, expectedScroll: scroll)
            } catch {
                var failure = guardProbeFailureTags(error)
                failure["schema_valid"] = false
                receipt["entry_guard_probe_after_existing_snapshot"] = failure
            }
            // END ENTRY_GUARD_MIRROR_RECEIPT
            #if DEBUG
            // HISTORY_CHRONOLOGY_DEBUG_ONLY
            receipt["chronology_sequence"] = chronology.seen
            receipt["chronology_dropped"] = chronology.dropped
            #endif
            receipt["attempt"] = anchorProbeAttempts
            receipt["target_anchor"] = rows[5].id.uuidString
            receipt["condition_result"] = admitted
            receipt["geometry_after_existing_snapshot_attempt"] = anchorProbeGeometry(text, scroll: scroll)
            if facts["anchor_admission_first"] == nil { facts["anchor_admission_first"] = receipt }
            facts["anchor_admission_last"] = receipt
            facts["anchor_admission_attempts"] = anchorProbeAttempts
            return admitted
            // END ANCHOR_ADMISSION_DIAGNOSTIC_CONDITION
        }
        let beforeRows = try measured(text), beforeClip = scroll.contentView.bounds
        let anchor = try TranscriptReaderOracle.capture(beforeRows, origin: beforeClip.minY, height: beforeClip.height)
        let native = try presentation.viewport.snapshotForAdoption()
        guard native.evidence.anchorID == anchor.id, presentation.batch?.loading == false else { throw invalid("ONE_REQUEST_BODY_ANCHOR_ADMISSION") }
        let visible = Set(beforeRows.filter { $0.maxY > beforeClip.minY && $0.minY < beforeClip.maxY }.map(\.id))
        guard visible.isSubset(of: native.evidence.visibleIDs) else { throw invalid("BODY_VISIBILITY_COVERAGE") }
        let publication = presentation.publication
        facts["phase"] = "request_older"
        facts["before_publication"] = publication; facts["before_anchor"] = anchor.id.uuidString
        facts["before_body_offset"] = anchor.offset; facts["before_origin"] = beforeClip.minY; facts["before_height"] = beforeClip.height
        facts["before_visible_ids"] = visible.map(\.uuidString).sorted(); facts["before_ids"] = native.evidence.currentIDs.map(\.uuidString)
        facts["before_body_rows"] = beforeRows.map { ["id": $0.id.uuidString, "min_y": $0.minY, "max_y": $0.maxY] as [String: Any] }
        facts["before_clip_width"] = beforeClip.width
        if let doc = scroll.documentView {
            facts["before_document_frame"] = ["x": doc.frame.minX, "y": doc.frame.minY, "width": doc.frame.width, "height": doc.frame.height]
        }
        try writeFacts(facts, to: root.appendingPathComponent("RAW_FACTS.json"))
        presentation.requestOlder() // Default production fetch runs copied REAL private CLI.
        try wait("CLOSED_REAL_CLI_OLDER_PUBLICATION", bound: 15) {
            guard let batch = presentation.batch, presentation.publication > publication,
                  !batch.loading, !batch.restorePending, !batch.restoreFailed,
                  HistoryPageCapture.Admission.shared.activeCount == 0 else { return false }
            let ids = Set(batch.windowIDs)
            return (try? self.ownedText(host, exact: ids, within: ids)) != nil
        }
        let batch = try XCTUnwrap(presentation.batch)
        let afterText = try ownedText(host, exact: Set(batch.windowIDs), within: Set(batch.windowIDs))
        let afterRows = try measured(afterText), afterScroll = try XCTUnwrap(afterText.enclosingScrollView)
        let afterClip = afterScroll.contentView.bounds
        let actualSourceIDs = Set(presentation.displayedMessages.map(\.sourceID)) // NONOPTIONAL actual provenance.
        let acceptedIDs = Set(fixture.initialSourceIDs + fixture.olderSourceIDs)
        let deliveredOlder = actualSourceIDs.intersection(Set(fixture.olderSourceIDs))
        let preserved = try TranscriptReaderOracle.preserves(anchor, rows: afterRows,
            origin: afterClip.minY, height: afterClip.height, tolerance: 2)
        let copiedBinary = try ownedData(fixture.binary, root: sampleRoot, mode: 0o700, cap: 64 * 1024 * 1024)
        let unchangedTranscript = try ownedData(fixture.selectedTranscript, root: sampleRoot, mode: 0o600, cap: 1024 * 1024)
        guard digest(copiedBinary) == fixture.binarySHA256, digest(unchangedTranscript) == fixture.selectedSHA256 else { throw invalid("POST_FETCH_BINARY_TRANSCRIPT_DRIFT") }
        guard let marker = fixture.runtimeEnvironment["HISTORY_PAGE_VENDOR_MARKER"],
              !FileManager.default.fileExists(atPath: marker) else { throw invalid("UNEXPECTED_VENDOR_SENTINEL_CALL") }
        facts["phase"] = "criteria_delivered"
        facts["after_publication"] = presentation.publication; facts["after_origin"] = afterClip.minY; facts["after_height"] = afterClip.height
        facts["after_ids"] = afterRows.map { $0.id.uuidString }; facts["after_source_ids"] = actualSourceIDs.sorted()
        facts["after_body_rows"] = afterRows.map { ["id": $0.id.uuidString, "min_y": $0.minY, "max_y": $0.maxY] as [String: Any] }
        facts["after_clip_width"] = afterClip.width
        if let doc = afterScroll.documentView {
            facts["after_document_frame"] = ["x": doc.frame.minX, "y": doc.frame.minY, "width": doc.frame.width, "height": doc.frame.height]
        }
        facts["delivered_actual_older_source_ids"] = deliveredOlder.sorted(); facts["painted_count"] = batch.windowIDs.count
        facts["painted_cost"] = presentation.displayedMessages.reduce(0) { $0 + ChatHistoryReadingCost.cost($1) }
        facts["oracle_preserved"] = preserved; facts["capture_leases_final"] = HistoryPageCapture.Admission.shared.activeCount
        if let retained = afterRows.first(where: { $0.id == anchor.id }) { facts["after_body_offset"] = retained.minY - afterClip.minY }
        else { facts["after_body_offset"] = NSNull() }
        XCTAssertTrue(state.owner === originalOwner && state.owner.navigation === navigation && state.presentation === presentation)
        XCTAssertEqual(presentation.bindingID, browsingBinding)
        XCTAssertEqual(Set(presentation.displayedMessages.map(\.id)), Set(batch.windowIDs))
        XCTAssertTrue(actualSourceIDs.isSubset(of: acceptedIDs), "ONLY_ACTUAL_INITIAL_OR_OLDER_SOURCE_IDS_MAY_BE_PAINTED")
        XCTAssertFalse(deliveredOlder.isEmpty, "REAL_OLDER_SOURCE_ROWS_MUST_ACTUALLY_BE_PAINTED")
        XCTAssertEqual(actualSourceIDs.count, presentation.displayedMessages.count)
        XCTAssertLessThanOrEqual(batch.windowIDs.count, 60)
        XCTAssertLessThanOrEqual(presentation.displayedMessages.reduce(0) { $0 + ChatHistoryReadingCost.cost($1) }, 12_000)
        XCTAssertTrue(visible.isSubset(of: Set(afterRows.map(\.id))), "VISIBLE_BODY_IDENTITIES_MUST_SURVIVE")
        XCTAssertTrue(preserved, "ATTRIBUTED_BODY_READER_ANCHOR_WITHIN_TWO_POINTS")
        XCTAssertNil(chat.processIdentifierForTesting, "No Chat/provider process was started; the default page reader owns the only CLI child")
    }
}
