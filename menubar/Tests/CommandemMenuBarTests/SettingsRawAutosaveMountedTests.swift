// EXTERNAL NEW-API MOUNTED CANDIDATE CONTROLS ONLY. UNCOMPILED / UNRUN.
// These require the original strict private Foundation HOME producer. They are
// not a substitute for admitting the old native editor fixture or real CLI.
import AppKit
import CodeEditTextView
import Combine
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class SettingsRawAutosaveMountedTests: XCTestCase {

    // INACTIVE baseline test-only proposal. The product intentionally has NO ID yet.
    // This predicate is called by the actual walk AND by the pure opposites.
    private enum DoneSelection {
        static let identifier = "settings-file.done"
        struct Candidate {
            let role: NSAccessibility.Role?
            let names: [String]
            let identifier: String?
        }
        static func matches(_ candidate: Candidate) -> Bool {
            candidate.role == .button && candidate.names.contains("Done")
                && candidate.identifier == identifier
        }
        // Selection is counted before enabled admission; disabled duplicates remain ambiguous.
        static func permitsAction(matchingCount: Int, enabled: Bool?) -> Bool {
            matchingCount == 1 && enabled == true
        }
    }


    // INACTIVE R4 DRAFT. Preregistered outside the package; not compiled/run.
    private final class SheetPresentation: ObservableObject {
        @Published var presented = false
        var disappearances = 0
    }
    private struct WholeFlushSheetRoot: View {
        @ObservedObject var presentation: SheetPresentation
        let environment: SettingsFileEditorEnvironment
        let defaults: UserDefaults
        var body: some View {
            Color.clear.frame(width: 720, height: 600)
                .sheet(isPresented: $presentation.presented) {
                    SettingsFileEditor(commandemPath: "/synthetic-cli", environment: environment)
                        .defaultAppStorage(defaults)
                        .environment(\.accessibilityEnabled, true)
                        .onDisappear { presentation.disappearances += 1 }
                }
        }
    }
    // Emitted-value latches; never read willSet-backed phase/presented properties inside their sinks.
    @MainActor
    private final class SheetFlushAdmissionLatch {
        let edit: TimeInterval, armedAt: TimeInterval
        let expectedRevision: UInt64, expectedGeneration: UInt64
        private(set) var armed = true
        private var phaseObservation: AnyCancellable?, dismissalObservation: AnyCancellable?
        private var savingCount = 0, matchingCount = 0, dismissalCount = 0
        private var firstSavingAt: TimeInterval?, matchingAt: TimeInterval?, dismissalAt: TimeInterval?
        private var firstSavingRevision: UInt64?, firstSavingGeneration: UInt64?, firstSavingInFlight = false
        init(controller: SettingsAutosaveController<SettingsFileDraft>, presentation: SheetPresentation,
             edit: TimeInterval) {
            self.edit = edit; expectedRevision = controller.revision
            expectedGeneration = controller.draft.generation
            armedAt = ProcessInfo.processInfo.systemUptime
            phaseObservation = controller.$phase.sink { [weak self, weak controller] emitted in
                guard let self, let controller, self.armed, emitted == .saving else { return }
                let at = ProcessInfo.processInfo.systemUptime
                let revision = controller.revision, generation = controller.draft.generation
                let inFlight = controller.isWriterInFlight
                self.savingCount += 1
                if self.firstSavingAt == nil {
                    self.firstSavingAt = at; self.firstSavingRevision = revision
                    self.firstSavingGeneration = generation; self.firstSavingInFlight = inFlight
                }
                if revision == self.expectedRevision && generation == self.expectedGeneration && inFlight {
                    self.matchingCount += 1
                    if self.matchingAt == nil { self.matchingAt = at }
                }
            }
            dismissalObservation = presentation.$presented.sink { [weak self] emitted in
                guard let self, self.armed, emitted == false else { return }
                self.dismissalCount += 1
                if self.dismissalAt == nil { self.dismissalAt = ProcessInfo.processInfo.systemUptime }
            }
        }
        func stop() {
            armed = false; phaseObservation?.cancel(); dismissalObservation?.cancel()
            phaseObservation = nil; dismissalObservation = nil
        }
        var savingAdmittedBeforeDebounce: Bool {
            matchingAt.map { $0 >= armedAt && $0 < edit + 0.4 } == true
        }
        var dismissalRequestedBeforeDebounce: Bool {
            dismissalAt.map { $0 >= armedAt && $0 < edit + 0.4 } == true
        }
        func receipt() -> [String: Any] {
            func relative(_ at: TimeInterval?) -> TimeInterval { at.map { $0 - edit } ?? -1 }
            return ["latch_armed_seconds_since_edit": armedAt - edit,
                "latch_stopped_before_cleanup": !armed,
                "expected_revision": expectedRevision, "expected_generation": expectedGeneration,
                "saving_emission_count": savingCount, "matching_saving_count": matchingCount,
                "first_saving_known": firstSavingAt != nil, "first_saving_seconds_since_edit": relative(firstSavingAt),
                "first_saving_revision": firstSavingRevision ?? 0,
                "first_saving_generation": firstSavingGeneration ?? 0,
                "first_saving_inflight": firstSavingInFlight,
                "matching_saving_known": matchingAt != nil, "matching_saving_seconds_since_edit": relative(matchingAt),
                "early_saving_admission": savingAdmittedBeforeDebounce,
                "dismissal_request_count": dismissalCount, "dismissal_request_known": dismissalAt != nil,
                "dismissal_request_seconds_since_edit": relative(dismissalAt),
                "early_dismissal_request": dismissalRequestedBeforeDebounce]
        }
    }

    private final class WholeFlushFocusButton: NSButton {
        override var acceptsFirstResponder: Bool { true }
    }
    // Owned sheet-parent fixture only. Preserve size and all original admission guards.
    private final class WholeFlushOffscreenParentWindow: NSWindow {
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -20000, y: -20000), size: frameRect.size)
        }
    }

    private enum Invalid: Error { case home, file, native, focus, action, delivery, earlyObservationTooLate }
    private static let seed = "agent_name = \"Initial\"\n"
    private static let first = "agent_name = \"First\"\n"
    private static let second = "agent_name = \"Second\"\n"
    private static let third = "agent_name = \"Third\"\n"
    private static let invalid = "agent_name = [\n"
    private static let external = "agent_name = \"External\"\n"
    private static let commentExternal = "# comment only\n" + external
    private final class RecordingDefaults: UserDefaults {
        var writes: [String] = []
        override func set(_ value: Any?, forKey key: String) { writes.append(key); super.set(value, forKey: key) }
        override func removeObject(forKey key: String) { writes.append(key); super.removeObject(forKey: key) }
    }
    @MainActor
    private final class Fixture {
        let root: URL, file: URL
        let owner = SettingsFileEditSessions()
        let sync = PrefsSync()
        let suite: String
        let defaults: RecordingDefaults
        let usesLiveTransport: Bool
        private var commandemPath = "/synthetic-cli"
        var transportJournal: URL { root.appendingPathComponent("transport-categories.log") }
        var host: NSHostingView<AnyView>?
        var window: NSWindow?
        // Test fixture composition only; no product state/controller injection.
        var wholeFlushSheet: NSWindow?
        var wholeFlushPresentation: SheetPresentation?
        var wholeFlushButton: WholeFlushFocusButton?
        var wholeFlushRoot: NSView? { wholeFlushSheet?.contentView ?? host }
        var validations: [(text: String, at: TimeInterval)] = []
        var runtimeReads = 0, adoptions = 0, unexpected = 0, failValidations = 0
        private var statusObserverInvalid = false
        enum DiagnosticPhase: String { case initialized, seedWait, doneLookup, runtimeAdmission, mounted, input, earlyObservation, savedWait, finalAssertions, complete }
        enum DiagnosticFailure: String { case none, seedNotAdmitted, doneLookupFailed, doneNotUnique, runtimeReadCount, home, file, native, focus, action, delivery, earlyObservationTooLate, other }
        var diagnosticsEnabled = false
        var diagnosticPhase: DiagnosticPhase = .initialized
        private var diagnosticFailure: DiagnosticFailure = .none
        private var diagnosticDoneCount: Int?, diagnosticDoneTyped: Int?, diagnosticDoneInformal: Int?
        private var diagnosticDoneVisited: Int?, diagnosticDoneTypedVisited: Int?, diagnosticDoneInformalVisited: Int?
        private var diagnosticDoneNameMatches: Int?, diagnosticDoneWalkComplete: Bool?
        private var diagnosticNativeCount = 0, diagnosticNativeVisited = 0
        private var diagnosticNativeComplete = false

        // Facts-only diagnostic: no lookup, admission, wait or cleanup policy changes.
        enum FactsRole: String { case sheetDone, retry, reload }
        var factsRole: FactsRole?
        private var factsStage = "initialized"
        private var factsFirstFailure = false
        private var factsSheetCapture = false
        private var factsSheetSample: [String: Bool] = [:]
        private var factsSheetSampled = false
        private var factsSheetHit: Bool?
        private var factsSheetLate: Bool?
        private func factsEmit(_ values: [String: Any]) {
            guard let role = factsRole else { return }
            var row = values
            row["schema_version"] = 1; row["kind"] = "S3B_THREE_METHOD_FACTS"
            row["role"] = role.rawValue; row["stage"] = factsStage
            guard let data = try? JSONSerialization.data(withJSONObject: row, options: [.sortedKeys]),
                  data.count <= 4096 else { return }
            FileHandle.standardOutput.write(data); FileHandle.standardOutput.write(Data([10]))
        }
        func factsCheckpoint(_ stage: String) {
            guard factsRole != nil else { return }
            factsStage = stage
            factsEmit(["event": "checkpoint", "runtime_reads": runtimeReads,
                       "validation_count": validations.count, "adoption_count": adoptions,
                       "unexpected_count": unexpected])
        }
        func factsResult(_ stage: String, _ value: Bool) -> Bool {
            if factsRole != nil { factsStage = stage; factsEmit(["event": "existing_result", "value": value]) }
            return value
        }
        func factsCaught(_ error: Error, stage: String? = nil) {
            guard factsRole != nil, !factsFirstFailure else { return }
            factsFirstFailure = true
            if let stage { factsStage = stage }
            let category: String
            if let invalid = error as? Invalid {
                switch invalid {
                case .home: category = "home"
                case .file: category = "file"
                case .native: category = "native"
                case .focus: category = "focus"
                case .action: category = "action"
                case .delivery: category = "delivery"
                case .earlyObservationTooLate: category = "earlyObservationTooLate"
                }
            } else { category = "other" }
            factsEmit(["event": "first_swift_failure", "category": category])
        }
        private func factsRoleCategory(_ role: NSAccessibility.Role?) -> String {
            guard let role else { return "unknown" }
            if role == .button { return "button" }
            if role == .link { return "link" }
            if role == .staticText { return "staticText" }
            return "other"
        }
        private func factsFrameCategory(_ frame: NSRect) -> (finite: Bool, positive: Bool, offscreen: Bool) {
            let finite = [frame.origin.x, frame.origin.y, frame.size.width, frame.size.height].allSatisfy(\.isFinite)
            let positive = finite && frame.size.width > 0 && frame.size.height > 0
            return (finite, positive, finite && frame.maxX < 0)
        }

        private func factsSheetValue(_ key: String, _ value: Bool) -> Bool {
            if factsRole == .sheetDone { factsSheetSample[key] = value }
            return value
        }
        private func factsSheetRefused() {
            guard factsRole == .sheetDone else { return }
            let keys = ["attached", "reciprocal", "content", "visible", "sheet_offscreen", "parent_offscreen"]
            var row: [String: Any] = ["event": "sheet_wait_refused", "sampled": factsSheetSampled,
                "hit_known": factsSheetHit != nil, "hit": factsSheetHit == true,
                "deadline_late_known": factsSheetLate != nil, "deadline_late": factsSheetLate == true]
            for key in keys {
                row[key + "_known"] = factsSheetSample[key] != nil
                row[key] = factsSheetSample[key] == true
            }
            let firstFalse = keys.first { factsSheetSample[$0] == false }
            let allTrue = keys.allSatisfy { factsSheetSample[$0] == true }
            row["refusal"] = !factsSheetSampled ? "not_sampled"
                : allTrue && factsSheetLate == true ? "all_true_deadline_late"
                : firstFalse ?? "unknown"
            factsEmit(row)
        }
        // Only objects returned by the two EXISTING press walks are observed. No enabled re-read.
        // Frames/equality are diagnostic observations, never selection or physical-identity proof.
        private func factsTargets(_ targets: [NSObject], sample: String,
                                  retained: NSObject? = nil, retainedFrame: NSRect? = nil) -> [NSRect?] {
            guard factsRole == .retry || factsRole == .reload else { return [] }
            factsEmit(["event": "press_targets", "sample": sample, "count": targets.count,
                       "observed_count": min(4, targets.count), "guard_enabled_known": false])
            let capped = Array(targets.prefix(4))
            var frames: [NSRect?] = []
            for (ordinal, target) in capped.enumerated() {
                let frame: NSRect?
                let category: String
                if target is NSButton { category = "nsbutton" }
                else if target is NSView { category = "nsview" }
                else { category = target is any NSAccessibilityProtocol ? "typed_ax" : "informal_ax" }
                if let accessible = target as? any NSAccessibilityProtocol { frame = accessible.accessibilityFrame() }
                else { frame = (target as AnyObject).accessibilityFrame?() }
                let finite = frame.map { [$0.origin.x, $0.origin.y, $0.size.width, $0.size.height].allSatisfy(\.isFinite) } ?? false
                let positive = frame.map { finite && $0.size.width > 0 && $0.size.height > 0 } ?? false
                let admittedFrame = finite && positive ? frame : nil
                frames.append(admittedFrame)
                var row: [String: Any] = ["event": "press_target", "sample": sample, "ordinal": ordinal,
                    "category": category, "frame_available": frame != nil,
                    "frame_finite": finite, "frame_positive": positive,
                    "retained_known": retained != nil]
                if let retained {
                    row["retained_pointer_equal"] = retained === target
                    row["retained_equal_forward"] = retained.isEqual(target)
                    row["retained_equal_reverse"] = target.isEqual(retained)
                    row["retained_frame_equal_known"] = retainedFrame != nil && admittedFrame != nil
                    row["retained_frame_equal"] = retainedFrame != nil && admittedFrame != nil && retainedFrame == admittedFrame
                }
                factsEmit(row)
            }
            for left in capped.indices {
                for right in capped.indices where right > left {
                    let known = frames[left] != nil && frames[right] != nil
                    factsEmit(["event": "press_pair", "sample": sample, "left": left, "right": right,
                        "pointer_equal": capped[left] === capped[right],
                        "equal_forward": capped[left].isEqual(capped[right]),
                        "equal_reverse": capped[right].isEqual(capped[left]),
                        "frame_equal_known": known, "frame_equal": known && frames[left] == frames[right]])
                }
            }
            return frames
        }

        func emitBeforeCleanup(_ error: Error?) {
            guard diagnosticsEnabled else { return }
            if diagnosticFailure == .none, let error {
                if let invalid = error as? Invalid {
                    switch invalid {
                    case .home: diagnosticFailure = .home
                    case .file: diagnosticFailure = .file
                    case .native: diagnosticFailure = .native
                    case .focus: diagnosticFailure = .focus
                    case .action: diagnosticFailure = .action
                    case .delivery: diagnosticFailure = .delivery
                    case .earlyObservationTooLate: diagnosticFailure = .earlyObservationTooLate
                    }
                } else { diagnosticFailure = .other }
            }
            let seedMatch = nativeText(SettingsRawAutosaveMountedTests.seed.utf16.count) == SettingsRawAutosaveMountedTests.seed
            let sessionPresent = (try? session()) != nil
            let row: [String: Any] = [
                "schema_version": 1, "kind": "S3B_MOUNT_INITIAL_DIAGNOSTIC",
                "phase": diagnosticPhase.rawValue, "failure": diagnosticFailure.rawValue,
                "body_threw": error != nil, "native_count": diagnosticNativeCount,
                "native_views_visited": diagnosticNativeVisited, "native_walk_complete": diagnosticNativeComplete,
                "native_seed_match": seedMatch, "session_present": sessionPresent,
                "retained_source_count": owner.retainedSourceCount, "owner_attachment_count_available": false,
                "runtime_reads": runtimeReads, "validation_count": validations.count,
                "adoption_count": adoptions, "unexpected_count": unexpected,
                "done_count_known": diagnosticDoneCount != nil, "done_count": diagnosticDoneCount ?? -1,
                "done_typed_count": diagnosticDoneTyped ?? -1, "done_informal_count": diagnosticDoneInformal ?? -1,
                "done_visited_count": diagnosticDoneVisited ?? -1,
                "done_typed_visited_count": diagnosticDoneTypedVisited ?? -1,
                "done_informal_visited_count": diagnosticDoneInformalVisited ?? -1,
                "done_name_match_count": diagnosticDoneNameMatches ?? -1,
                "done_walk_complete_known": diagnosticDoneWalkComplete != nil,
                "done_walk_complete": diagnosticDoneWalkComplete == true,
                "host_present": host != nil, "window_visible": window?.isVisible == true,
                "host_attached_to_window": host?.window === window
            ]
            guard let data = try? JSONSerialization.data(withJSONObject: row, options: [.sortedKeys]), data.count <= 4096 else { return }
            FileHandle.standardOutput.write(data); FileHandle.standardOutput.write(Data([10]))
        }

        init(realTransport: Bool = false) throws {
            usesLiveTransport = realTransport
            let env = ProcessInfo.processInfo.environment
            guard let raw = env["COMMANDEM_S3B_SETTINGS_PRIVATE_ROOT"] else {
                throw XCTSkip("explicit private S3b mounted candidate opt-in required")
            }
            func physical(_ path: String?) -> String? {
                path.map { URL(fileURLWithPath: $0).resolvingSymlinksInPath().standardizedFileURL.path }
            }
            let admitted = URL(fileURLWithPath: raw).resolvingSymlinksInPath().standardizedFileURL
            let home = admitted.appendingPathComponent("home", isDirectory: true)
            func entry(_ url: URL, kind: mode_t, mode: mode_t) -> Bool {
                var info = stat()
                return lstat(url.path, &info) == 0 && info.st_uid == geteuid()
                    && info.st_mode & mode_t(S_IFMT) == kind && info.st_mode & 0o777 == mode
            }
            let marker = admitted.appendingPathComponent("S3B_PRIVATE_HOME_ADMISSION")
            guard raw.hasPrefix("/"), admitted.path != "/", physical(env["HOME"]) == home.path,
                  physical(env["CFFIXED_USER_HOME"]) == home.path, physical(NSHomeDirectory()) == home.path,
                  physical(FileManager.default.homeDirectoryForCurrentUser.path) == home.path,
                  entry(admitted, kind: mode_t(S_IFDIR), mode: 0o700),
                  entry(home, kind: mode_t(S_IFDIR), mode: 0o700),
                  entry(marker, kind: mode_t(S_IFREG), mode: 0o600),
                  try String(contentsOf: marker, encoding: .utf8) == "synthetic-raw-settings-only\n" else { throw Invalid.home }
            root = admitted.appendingPathComponent("mounted-autosave-" + UUID().uuidString, isDirectory: true)
            try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                    attributes: [.posixPermissions: 0o700])
            file = root.appendingPathComponent("settings.toml")
            let fd = Darwin.open(file.path, O_CREAT | O_EXCL | O_WRONLY | O_NOFOLLOW, mode_t(0o600))
            guard fd >= 0 else { throw Invalid.file }
            let handle = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
            try handle.write(contentsOf: Data(SettingsRawAutosaveMountedTests.seed.utf8)); try handle.close()
            let suite = "settings-mounted-" + UUID().uuidString
            self.suite = suite
            let defaults = try XCTUnwrap(RecordingDefaults(suiteName: suite))
            self.defaults = defaults
            defaults.set("Initial", forKey: AgentIdentityPrefs.key); defaults.writes.removeAll()
            if realTransport { try makeRealTransport() }
        }
        private func validation(_ valid: Bool, _ code: String, exit: Int32) -> SettingsFileCommandResult {
            let bytes = Data("{\"schema_version\":1,\"validation\":{\"valid\":\(valid ? "true" : "false"),\"code\":\"\(code)\"}}".utf8)
            return SettingsFileCommandResult(exitCode: exit, stdout: bytes)
        }
        func environment() -> SettingsFileEditorEnvironment {
            if usesLiveTransport {
                return .init(sessions: owner, capture: SettingsFileEditorEnvironment.live.capture,
                    adopt: { [self] next, previous in
                        adoptions += 1
                        return try sync.adoptSavedSettingsJSON(next, previousJSON: previous, defaults: defaults)
                    })
            }
            return .init(sessions: owner, capture: { [self] _, args, stdin, timeout in
                XCTAssertEqual(timeout, 15)
                if args == ["prefs", "--validate-stdin", "--json"], let text = stdin {
                    validations.append((text, ProcessInfo.processInfo.systemUptime))
                    if failValidations > 0 { failValidations -= 1; return SettingsFileCommandResult(exitCode: 23, stdout: Data()) }
                    if text == SettingsRawAutosaveMountedTests.invalid { return validation(false, "invalid_toml", exit: 1) }
                    let valid = [SettingsRawAutosaveMountedTests.seed, SettingsRawAutosaveMountedTests.first,
                        SettingsRawAutosaveMountedTests.second, SettingsRawAutosaveMountedTests.third,
                        SettingsRawAutosaveMountedTests.external, SettingsRawAutosaveMountedTests.commentExternal].contains(text)
                    guard valid else { unexpected += 1; return SettingsFileCommandResult(exitCode: 23, stdout: Data()) }
                    return validation(true, "valid", exit: 0)
                }
                guard args == ["prefs", "--json"], stdin == nil else {
                    unexpected += 1; return SettingsFileCommandResult(exitCode: 23, stdout: Data())
                }
                runtimeReads += 1
                do {
                    let raw = try String(contentsOf: file, encoding: .utf8)
                    let name: String
                    switch raw {
                    case SettingsRawAutosaveMountedTests.seed: name = "Initial"
                    case SettingsRawAutosaveMountedTests.first: name = "First"
                    case SettingsRawAutosaveMountedTests.second: name = "Second"
                    case SettingsRawAutosaveMountedTests.third: name = "Third"
                    case SettingsRawAutosaveMountedTests.external, SettingsRawAutosaveMountedTests.commentExternal: name = "External"
                    default: unexpected += 1; return SettingsFileCommandResult(exitCode: 23, stdout: Data())
                    }
                    return SettingsFileCommandResult(exitCode: 0,
                        stdout: try JSONSerialization.data(withJSONObject: ["path": file.path, "settings": ["agent_name": name]], options: [.sortedKeys]))
                } catch { return SettingsFileCommandResult(exitCode: 23, stdout: Data()) }
            }, adopt: { [self] next, previous in
                adoptions += 1
                return try sync.adoptSavedSettingsJSON(next, previousJSON: previous, defaults: defaults)
            })
        }
        private func writeFresh(_ bytes: Data, to path: URL, mode: mode_t) throws {
            let fd = Darwin.open(path.path, O_CREAT | O_EXCL | O_WRONLY | O_NOFOLLOW, mode)
            guard fd >= 0 else { throw Invalid.file }
            let handle = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
            try handle.write(contentsOf: bytes); try handle.close()
        }
        private func quote(_ text: String) -> String { "'" + text.replacingOccurrences(of: "'", with: "'\\''") + "'" }
        private func responseJSON(name: String) throws -> String {
            let data = try JSONSerialization.data(withJSONObject: ["path": file.path, "settings": ["agent_name": name]], options: [.sortedKeys])
            guard let text = String(data: data, encoding: .utf8) else { throw Invalid.file }
            return text
        }
        private func makeRealTransport() throws {
            let seed = root.appendingPathComponent("expected-seed.txt")
            let good = root.appendingPathComponent("expected-healthy.txt")
            let bad = root.appendingPathComponent("expected-invalid.txt")
            try writeFresh(Data(SettingsRawAutosaveMountedTests.seed.utf8), to: seed, mode: 0o600)
            try writeFresh(Data(SettingsRawAutosaveMountedTests.first.utf8), to: good, mode: 0o600)
            try writeFresh(Data(SettingsRawAutosaveMountedTests.invalid.utf8), to: bad, mode: 0o600)
            try writeFresh(Data(), to: transportJournal, mode: 0o600)
            let fake = root.appendingPathComponent("fake-commandem-transport")
            let script = """
            #!/bin/sh
            set -eu
            record() {
                # Evidence only, already-existing leaf in owned0700 UUID root.
                # Do not follow a replaced link or create a new append target.
                [ ! -L \(quote(transportJournal.path)) ] && [ -f \(quote(transportJournal.path)) ] || exit 91
                printf '%s\\n' "$1" >> \(quote(transportJournal.path)) || exit 92
            }
            if [ "$#" -eq 2 ] && [ "$1" = prefs ] && [ "$2" = --json ]; then
                if /usr/bin/cmp -s \(quote(file.path)) \(quote(seed.path)); then
                    record runtime
                    printf '%s\\n' \(quote(try responseJSON(name: "Initial")))
                    exit 0
                elif /usr/bin/cmp -s \(quote(file.path)) \(quote(good.path)); then
                    record runtime
                    printf '%s\\n' \(quote(try responseJSON(name: "First")))
                    exit 0
                fi
                record unexpected-store
                exit 23
            elif [ "$#" -eq 3 ] && [ "$1" = prefs ] && [ "$2" = --validate-stdin ] && [ "$3" = --json ]; then
                if /usr/bin/cmp -s \(quote(file.path)) \(quote(seed.path)); then
                    if /usr/bin/cmp -s - \(quote(good.path)); then
                        record validation-valid-stdin-exact
                        printf '%s\\n' '{"schema_version":1,"validation":{"valid":true,"code":"valid"}}'
                        exit 0
                    fi
                elif /usr/bin/cmp -s \(quote(file.path)) \(quote(good.path)); then
                    if /usr/bin/cmp -s - \(quote(bad.path)); then
                        record validation-invalid-stdin-exact
                        printf '%s\\n' '{"schema_version":1,"validation":{"valid":false,"code":"invalid_toml"}}'
                        exit 1
                    fi
                fi
                record unexpected-stdin-or-store
                exit 23
            fi
            record unexpected-command
            exit 23
            """
            try writeFresh(Data(script.utf8), to: fake, mode: 0o700)
            commandemPath = fake.path
        }
        func transportRows() throws -> [String] {
            let fd = Darwin.open(transportJournal.path, O_RDONLY | O_NOFOLLOW)
            guard fd >= 0 else { throw Invalid.file }
            let handle = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
            let bytes = try handle.readToEnd() ?? Data(); try handle.close()
            guard let text = String(data: bytes, encoding: .utf8) else { throw Invalid.file }
            return text.split(separator: "\n").map(String.init)
        }
        func mount(expected: String, initial: Bool = true) throws {
            guard host == nil, window == nil else { throw Invalid.native }
            _ = NSApplication.shared
            let host = NSHostingView(rootView: AnyView(SettingsFileEditor(commandemPath: commandemPath, environment: environment())
                .defaultAppStorage(defaults).environment(\.accessibilityEnabled, true)))
            let window = NSWindow(contentRect: NSRect(x: -20000, y: -20000, width: 720, height: 600),
                                  styleMask: [.titled], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false; window.contentView = host
            host.frame = NSRect(x: 0, y: 0, width: 720, height: 600)
            self.host = host; self.window = window; window.setIsVisible(true)
            diagnosticPhase = .seedWait
            guard wait({ self.nativeText(expected.utf16.count) == expected && (try? self.session())?.adapter.draft == expected }) else {
                diagnosticFailure = .seedNotAdmitted; throw Invalid.native
            }
            diagnosticPhase = .doneLookup
            let done: [NSObject]
            do { done = try buttonTargets(named: "Done") }
            catch { diagnosticFailure = .doneLookupFailed; throw error }
            if diagnosticsEnabled {
                diagnosticDoneCount = done.count
                diagnosticDoneTyped = done.filter { $0 is any NSAccessibilityProtocol }.count
                diagnosticDoneInformal = done.count - (diagnosticDoneTyped ?? 0)
                emitDoneAliasMetadata(done)
            }
            guard done.count == 1 else { diagnosticFailure = .doneNotUnique; throw Invalid.native }
            diagnosticPhase = .runtimeAdmission
            if initial {
                if usesLiveTransport {
                    guard try transportRows() == ["runtime", "runtime"] else {
                        diagnosticFailure = .runtimeReadCount; throw Invalid.delivery
                    }
                } else { guard runtimeReads == 2 else { diagnosticFailure = .runtimeReadCount; throw Invalid.delivery } }
            }
            diagnosticPhase = .mounted
        }

        // Added fixture APIs are source DRAFTS, not previously qualified helpers.
        func mountWholeFlush(asSheet: Bool) throws {
            let admissionDeadline = ProcessInfo.processInfo.systemUptime + 3
            var factsSheetPositionConsidered = false
            guard host == nil, window == nil else { throw Invalid.native }
            _ = NSApplication.shared
            let content: NSView
            if asSheet {
                let presentation = SheetPresentation()
                wholeFlushPresentation = presentation
                let h = NSHostingView(rootView: AnyView(WholeFlushSheetRoot(
                    presentation: presentation, environment: environment(), defaults: defaults)))
                host = h; content = h
            } else {
                let h = NSHostingView(rootView: AnyView(SettingsFileEditor(
                    commandemPath: "/synthetic-cli", environment: environment())
                    .defaultAppStorage(defaults).environment(\.accessibilityEnabled, true)))
                let button = WholeFlushFocusButton(title: "Owned focus target", target: nil, action: nil)
                let container = NSView(frame: NSRect(x: 0, y: 0, width: 720, height: 650))
                h.frame = NSRect(x: 0, y: 50, width: 720, height: 600)
                button.frame = NSRect(x: 20, y: 10, width: 200, height: 30)
                container.addSubview(h); container.addSubview(button)
                wholeFlushButton = button; host = h; content = container
            }
            let parent: NSWindow
            if asSheet {
                parent = WholeFlushOffscreenParentWindow(
                    contentRect: NSRect(x: -20000, y: -20000, width: 720, height: 650),
                    styleMask: [.titled], backing: .buffered, defer: false)
            } else {
                parent = NSWindow(contentRect: NSRect(x: -20000, y: -20000, width: 720, height: 650),
                                  styleMask: [.titled], backing: .buffered, defer: false)
            }
            parent.isReleasedWhenClosed = false; parent.contentView = content
            if asSheet { host?.frame = NSRect(x: 0, y: 0, width: 720, height: 650) }
            window = parent; parent.setIsVisible(true)
            if asSheet {
                wholeFlushPresentation?.presented = true // Presentation setup precedes admission/input.
                factsSheetCapture = factsRole == .sheetDone
                guard waitBefore(admissionDeadline, {
                    if self.factsRole == .sheetDone {
                        self.factsSheetSample = [:]; self.factsSheetSampled = true
                        self.factsSheetHit = nil; self.factsSheetLate = nil
                    }
                    guard let sheet = parent.attachedSheet else {
                        _ = self.factsSheetValue("attached", false); return false
                    }
                    _ = self.factsSheetValue("attached", true)
                    self.wholeFlushSheet = sheet
                    if self.factsRole == .sheetDone && !factsSheetPositionConsidered {
                        factsSheetPositionConsidered = true // One setup consideration, never a retry.
                        let parentFrame = parent.frame
                        let parentGeometry = self.factsFrameCategory(parentFrame)
                        let before = self.factsFrameCategory(sheet.frame)
                        let reciprocal = sheet.sheetParent === parent
                        let safe = parentGeometry.finite && parentGeometry.positive && parentGeometry.offscreen && reciprocal
                        self.factsEmit(["event": "sheet_position_before", "mutation_attempted": false,
                            "parent_finite": parentGeometry.finite, "parent_positive": parentGeometry.positive,
                            "parent_offscreen": parentGeometry.offscreen, "reciprocal_parent": reciprocal,
                            "sheet_finite": before.finite, "sheet_positive": before.positive,
                            "sheet_offscreen": before.offscreen, "move_admitted": safe])
                        if safe {
                            sheet.setFrameOrigin(parentFrame.origin) // Owned fixture only, before input/admission.
                            let after = self.factsFrameCategory(sheet.frame)
                            self.factsEmit(["event": "sheet_position_after", "mutation_attempted": true,
                                "sheet_finite": after.finite, "sheet_positive": after.positive,
                                "sheet_offscreen": after.offscreen])
                        } else {
                            let cause = !parentGeometry.finite ? "parent_nonfinite"
                                : !parentGeometry.positive ? "parent_nonpositive"
                                : !parentGeometry.offscreen ? "parent_not_offscreen" : "reciprocal_parent_false"
                            self.factsEmit(["event": "sheet_position_not_moved", "mutation_attempted": false,
                                            "cause": cause])
                        }
                    }
                    return self.factsSheetValue("reciprocal", sheet.sheetParent === parent)
                        && self.factsSheetValue("content", sheet.contentView != nil)
                        && self.factsSheetValue("visible", sheet.isVisible)
                        && self.factsSheetValue("sheet_offscreen", sheet.frame.maxX < 0)
                        && self.factsSheetValue("parent_offscreen", parent.frame.maxX < 0)
                }) else {
                    factsSheetCapture = false; factsSheetRefused(); throw Invalid.native
                }
                factsSheetCapture = false
            }
            guard factsResult("seed_native_wait", waitBefore(admissionDeadline, {
                self.nativeText(SettingsRawAutosaveMountedTests.seed.utf16.count) == SettingsRawAutosaveMountedTests.seed
                && (try? self.session())?.adapter.draft == SettingsRawAutosaveMountedTests.seed })),
                  factsResult("runtime_reads_admission", runtimeReads == 2),
                  factsResult("validation_admission", validations.isEmpty),
                  factsResult("adoption_admission", adoptions == 0),
                  factsResult("unexpected_admission", unexpected == 0),
                  factsResult("done_unique_admission", try buttonTargets(named: "Done").count == 1),
                  factsResult("mount_deadline_admission", ProcessInfo.processInfo.systemUptime < admissionDeadline)
                  else { throw Invalid.native }
            // SAME exact-ID predicate and uniqueness gate from the baseline; no name fallback.
            // The shared absolute budget includes both waits AND the final complete Done walk.
        }
        func waitBefore(_ deadline: TimeInterval, _ predicate: () -> Bool) -> Bool {
            while ProcessInfo.processInfo.systemUptime < deadline {
                host?.layoutSubtreeIfNeeded(); wholeFlushSheet?.contentView?.layoutSubtreeIfNeeded()
                let hit = predicate()
                let observed = ProcessInfo.processInfo.systemUptime
                if factsSheetCapture { factsSheetHit = hit; factsSheetLate = observed >= deadline }
                guard observed < deadline else { return false }
                if hit { return true }
                RunLoop.main.run(until: Date().addingTimeInterval(min(0.005, deadline - observed)))
            }
            return false // Never sample/accept a final predicate after the deadline.
        }
        func admitWholeFlushFocus() throws -> NSView {
            guard let editor = nativeEditor(), let nativeWindow = editor.window,
                  nativeWindow === (wholeFlushSheet ?? window) else { throw Invalid.focus }
            let focusDeadline = ProcessInfo.processInfo.systemUptime + 0.2
            guard nativeWindow.makeFirstResponder(editor),
                  waitBefore(focusDeadline, { nativeWindow.firstResponder === editor }),
                  ProcessInfo.processInfo.systemUptime < focusDeadline else { throw Invalid.focus }
            _ = waitBefore(ProcessInfo.processInfo.systemUptime + 0.2, { false }) // Settle BEFORE input only.
            guard nativeEditor() === editor, nativeWindow.firstResponder === editor,
                  validations.isEmpty, adoptions == 0 else { throw Invalid.focus }
            return editor
        }
        func pendingWholeFlushEdit(_ editor: NSView, session: SettingsFileEditorSession) throws -> TimeInterval {
            guard nativeEditor() === editor, let input = editor as? any NSTextInputClient,
                  editor.window?.firstResponder === editor else { throw Invalid.focus }
            let started = ProcessInfo.processInfo.systemUptime
            input.insertText(SettingsRawAutosaveMountedTests.third,
                             replacementRange: NSRange(location: 0, length: SettingsRawAutosaveMountedTests.seed.utf16.count))
            guard waitBefore(started + 0.2, {
                self.nativeEditor() === editor && editor.window?.firstResponder === editor
                    && self.nativeText(SettingsRawAutosaveMountedTests.third.utf16.count) == SettingsRawAutosaveMountedTests.third
                    && session.adapter.draft == SettingsRawAutosaveMountedTests.third
                    && session.adapter.phase == .editing && !session.adapter.isWriterInFlight
                    && self.validations.isEmpty && self.adoptions == 0
                    && (try? Data(contentsOf: self.file)) == Data(SettingsRawAutosaveMountedTests.seed.utf8)
            }) else { throw Invalid.delivery }
            return started
        }
        enum WholeFlushEarlyOutcome: String { case saved, predicateFailed, timingMissed, instrumentInvalid }
        struct WholeFlushEarlyWitness {
            var outcome: WholeFlushEarlyOutcome
            let sampled: Bool
            let at: TimeInterval
            let validationCount: Int
            let validationTextsExact: Bool
            let adoptionCount: Int
            let phase: String
            let disk: String
        }
        func earlyWholeFlushSaved(session: SettingsFileEditorSession, edit: TimeInterval,
                                  action: TimeInterval) -> WholeFlushEarlyWitness {
            let deadline = min(action + 0.2, edit + 0.4)
            var last = WholeFlushEarlyWitness(outcome: .timingMissed, sampled: false,
                at: action, validationCount: 0, validationTextsExact: false,
                adoptionCount: 0, phase: "unobserved", disk: "unobserved")
            while ProcessInfo.processInfo.systemUptime < deadline {
                host?.layoutSubtreeIfNeeded(); wholeFlushSheet?.contentView?.layoutSubtreeIfNeeded()
                let texts = validations.map { $0.text }
                let adoptionCount = adoptions
                let phase: String
                switch session.adapter.phase {
                case .saved: phase = "saved"
                case .editing: phase = "editing"
                case .saving: phase = "saving"
                case .failed: phase = "failed"
                }
                let disk: String
                if let bytes = try? Data(contentsOf: file) {
                    if bytes == Data(SettingsRawAutosaveMountedTests.third.utf8) { disk = "expected" }
                    else if bytes == Data(SettingsRawAutosaveMountedTests.seed.utf8) { disk = "seed" }
                    else { disk = "other" }
                } else { disk = "unreadable" }
                let observed = ProcessInfo.processInfo.systemUptime
                var witness = WholeFlushEarlyWitness(outcome: .timingMissed, sampled: true,
                    at: observed, validationCount: texts.count,
                    validationTextsExact: texts == [SettingsRawAutosaveMountedTests.third],
                    adoptionCount: adoptionCount, phase: phase, disk: disk)
                // No classification from a late predicate can grant a timely result.
                guard observed < deadline else { return witness }
                if disk == "unreadable" {
                    witness.outcome = .instrumentInvalid; return witness
                }
                if texts.count > 1 || (texts.count == 1 && !witness.validationTextsExact)
                    || adoptionCount > 1 || phase == "failed" || disk == "other" {
                    witness.outcome = .predicateFailed; return witness
                }
                if witness.validationTextsExact && adoptionCount == 1 && phase == "saved" && disk == "expected" {
                    witness.outcome = .saved; return witness
                }
                last = witness
                RunLoop.main.run(until: Date().addingTimeInterval(min(0.005, deadline - observed)))
            }
            // Ordinary incomplete state followed by expiry is a missed witness,
            // not a claim that a product contradiction was observed on time.
            return last
        }

        func session() throws -> SettingsFileEditorSession {
            let lease: SettingsFileEditSessions.Lease<SettingsFileEditorSession>? = try owner.resumeRetained()
            guard let lease, let session = lease.session else { throw Invalid.native }
            // Read-only observation of installed session; do not keep an extra
            // owner attachment that could mask close/reopen lifetime behavior.
            lease.release(); return session
        }
        func closeWindow() {
            window?.makeFirstResponder(nil)
            window?.contentView = nil; window?.orderOut(nil); window?.close()
            host = nil; window = nil
            // Never delete private fixture evidence. CodeEdit teardown faults
            // are instrument-invalid and retained, never converted to PASS.
        }
        func finish() {
            // Test-only presented binding mutation is cleanup, never an action witness.
            wholeFlushPresentation?.presented = false
            closeWindow(); defaults.removePersistentDomain(forName: suite)
        }
        func wait(_ predicate: () -> Bool, seconds: TimeInterval = 3) -> Bool {
            let end = ProcessInfo.processInfo.systemUptime + seconds
            repeat {
                host?.layoutSubtreeIfNeeded()
                if predicate() { return true }
                RunLoop.main.run(until: Date().addingTimeInterval(0.005))
            } while ProcessInfo.processInfo.systemUptime < end
            return predicate()
        }
        func nativeEditor() -> NSView? {
            guard let host = wholeFlushRoot else { return nil }
            var pending: [NSView] = [host], candidates: [NSView] = []
            var count = 0
            while !pending.isEmpty, count < 4096 {
                let view = pending.removeFirst(); count += 1
                if NSStringFromClass(type(of: view)).hasSuffix(".SourceEditorTextView"), view is any NSTextInputClient { candidates.append(view) }
                pending.append(contentsOf: view.subviews)
            }
            if diagnosticsEnabled {
                diagnosticNativeCount = candidates.count; diagnosticNativeVisited = count
                diagnosticNativeComplete = pending.isEmpty
            }
            return pending.isEmpty && candidates.count == 1 ? candidates[0] : nil
        }
        func nativeText(_ count: Int) -> String? {
            guard let editor = nativeEditor() as? CodeEditTextView.TextView else { return nil }
            let text = editor.string
            guard text.utf16.count == count else { return nil }
            return text
        }
        func edit(from old: String, to next: String) throws -> NSView {
            guard let editor = nativeEditor(), let input = editor as? any NSTextInputClient,
                  nativeText(old.utf16.count) == old, window?.makeFirstResponder(editor) == true else { throw Invalid.focus }
            input.insertText(next, replacementRange: NSRange(location: 0, length: old.utf16.count))
            guard wait({ self.nativeText(next.utf16.count) == next && (try? self.session())?.adapter.draft == next }, seconds: 0.2) else { throw Invalid.delivery }
            return editor
        }
        func visibleStrings() -> [String] {
            guard let host = wholeFlushRoot, !statusObserverInvalid else { return [] }
            var pending: [NSObject] = [host]
            var seen = Set<ObjectIdentifier>()
            var values = Set<String>()
            func append(_ raw: Any?) {
                guard let children = raw as? NSArray else { return }
                for child in children {
                    if let object = child as? NSObject { pending.append(object) }
                }
            }
            while !pending.isEmpty && seen.count < 4096 {
                let object = pending.removeFirst()
                guard seen.insert(ObjectIdentifier(object)).inserted else { continue }
                let isTextLink = NSStringFromClass(type(of: object)).contains("NSAccessibilityTextLink")
                if let accessible = object as? any NSAccessibilityProtocol {
                    for value in [accessible.accessibilityLabel(), accessible.accessibilityTitle(),
                                  accessible.accessibilityValue() as? String].compactMap({ $0 }) {
                        values.insert(value)
                    }
                    if !isTextLink {
                        append(accessible.accessibilityChildren())
                        append(accessible.accessibilityContents())
                        append(accessible.accessibilityChildrenInNavigationOrder())
                    }
                } else {
                    let dynamic: AnyObject = object
                    for value in [dynamic.accessibilityLabel?(), dynamic.accessibilityTitle?()].compactMap({ $0 }) {
                        values.insert(value)
                    }
                    let selector = NSSelectorFromString("accessibilityValue")
                    if object.responds(to: selector),
                       let value = object.perform(selector)?.takeUnretainedValue() as? String {
                        values.insert(value)
                    }
                    if !isTextLink {
                        append(dynamic.accessibilityChildren?())
                        append(dynamic.accessibilityContents?())
                        append(dynamic.accessibilityChildrenInNavigationOrder?())
                    }
                }
                if let field = object as? NSTextField { values.insert(field.stringValue) }
                if let field = object as? NSTextView { values.insert(field.string) }
                if !isTextLink, let view = object as? NSView { pending.append(contentsOf: view.subviews) }
            }
            guard pending.isEmpty else {
                statusObserverInvalid = true
                return [] // Sticky unknown: the unchanged wait cannot pass.
            }
            return Array(values)
        }

        func buttonTargets(named title: String) throws -> [NSObject] {
            guard let host = wholeFlushRoot else { throw Invalid.action }
            var pending: [NSObject] = [host]
            var seen = Set<ObjectIdentifier>()
            var targets: [NSObject] = []
            var typedVisited = 0, informalVisited = 0, nameMatches = 0, roleNameMatches = 0
            let factsCensus = (factsRole == .retry && title == "Retry")
                || (factsRole == .reload && title == "Reload saved (discard edits)")
            var factsSkipped = 0, factsSkippedSampled = 0
            var factsNameRoles = ["button": 0, "link": 0, "staticText": 0, "other": 0, "unknown": 0]
            func append(_ raw: Any?) {
                guard let children = raw as? NSArray else { return }
                for child in children {
                    if let object = child as? NSObject { pending.append(object) }
                }
            }
            while !pending.isEmpty && seen.count < 4096 {
                let object = pending.removeFirst()
                guard seen.insert(ObjectIdentifier(object)).inserted else { continue }
                if let view = object as? NSView { pending.append(contentsOf: view.subviews) }
                if NSStringFromClass(type(of: object)).contains("NSAccessibilityTextLink") {
                    if factsCensus {
                        factsSkipped += 1
                        if factsSkippedSampled < 4 {
                            let ordinal = factsSkippedSampled; factsSkippedSampled += 1
                            factsEmit(["event": "skipped_link_before_getters", "ordinal": ordinal])
                            let dynamic: AnyObject = object
                            let roleAvailable = object.responds(to: NSSelectorFromString("accessibilityRole"))
                            let labelAvailable = object.responds(to: NSSelectorFromString("accessibilityLabel"))
                            let titleAvailable = object.responds(to: NSSelectorFromString("accessibilityTitle"))
                            let leafRole = dynamic.accessibilityRole?()
                            let leafLabel = dynamic.accessibilityLabel?()
                            let leafTitle = dynamic.accessibilityTitle?()
                            factsEmit(["event": "skipped_link_leaf", "ordinal": ordinal,
                                "role_getter_available": roleAvailable, "label_getter_available": labelAvailable,
                                "title_getter_available": titleAvailable, "role_value_known": leafRole != nil,
                                "label_value_known": leafLabel != nil, "title_value_known": leafTitle != nil,
                                "exact_query_name": leafLabel == title || leafTitle == title,
                                "role_category": factsRoleCategory(leafRole)])
                        }
                    }
                    continue // Original exclusion and selection remain unchanged.
                }
                let role: NSAccessibility.Role?
                let names: [String]
                let identifier: String?
                if let accessible = object as? any NSAccessibilityProtocol {
                    typedVisited += 1
                    role = accessible.accessibilityRole()
                    names = [accessible.accessibilityLabel(), accessible.accessibilityTitle()].compactMap { $0 }
                    identifier = title == "Done" ? accessible.accessibilityIdentifier() : nil
                    append(accessible.accessibilityChildren())
                    append(accessible.accessibilityContents())
                    append(accessible.accessibilityChildrenInNavigationOrder())
                } else {
                    informalVisited += 1
                    let accessible: AnyObject = object
                    role = accessible.accessibilityRole?()
                    names = [accessible.accessibilityLabel?(), accessible.accessibilityTitle?()].compactMap { $0 }
                    identifier = title == "Done" ? accessible.accessibilityIdentifier?() : nil
                    append(accessible.accessibilityChildren?())
                    append(accessible.accessibilityContents?())
                    append(accessible.accessibilityChildrenInNavigationOrder?())
                }
                if factsCensus && names.contains(title) {
                    factsNameRoles[factsRoleCategory(role), default: 0] += 1
                }
                if names.contains(title) { nameMatches += 1 }
                let namedButton = (role == .button || (role == .link
                    && (title == "Retry" || title == "Reload saved (discard edits)"))) && names.contains(title)
                if namedButton { roleNameMatches += 1 }
                if title == "Done" {
                    if DoneSelection.matches(.init(role: role, names: names, identifier: identifier)) {
                        targets.append(object)
                    }
                } else if namedButton { targets.append(object) }
            }
            if factsCensus {
                factsEmit(["event": "walk_census", "walk_complete": pending.isEmpty,
                    "seen_count": seen.count, "selected_count": targets.count,
                    "name_role_button": factsNameRoles["button"] ?? 0,
                    "name_role_link": factsNameRoles["link"] ?? 0,
                    "name_role_staticText": factsNameRoles["staticText"] ?? 0,
                    "name_role_other": factsNameRoles["other"] ?? 0,
                    "name_role_unknown": factsNameRoles["unknown"] ?? 0,
                    "skipped_count": factsSkipped, "skipped_sampled_count": factsSkippedSampled,
                    "skipped_unsampled_count": factsSkipped - factsSkippedSampled,
                    "skip_or_selection_changed": true])
            }
            if diagnosticsEnabled && title == "Done" {
                diagnosticDoneVisited = seen.count
                diagnosticDoneTypedVisited = typedVisited; diagnosticDoneInformalVisited = informalVisited
                diagnosticDoneNameMatches = nameMatches; diagnosticDoneWalkComplete = pending.isEmpty
            }
            guard pending.isEmpty else {
                throw Invalid.action
            }
            if diagnosticsEnabled && title == "Done" {
                // BEFORE the existing mount uniqueness guard and all defer cleanup.
                // nameMatches is role+name before ID, idMatches is the exact predicate.
                let row: [String: Any] = [
                    "schema_version": 1, "kind": "S3B_DONE_IDENTIFIER_SELECTION",
                    "stage": "completed_walk_before_mount_guard", "walk_complete": true,
                    "nameMatches": roleNameMatches, "idMatches": targets.count,
                    "id_selection_unique": targets.count == 1,
                    "enabled_filter_applied_to_selection": false,
                    "dedupe_applied": false
                ]
                guard let data = try? JSONSerialization.data(withJSONObject: row, options: [.sortedKeys]),
                      data.count <= 4096 else { throw Invalid.action }
                FileHandle.standardOutput.write(data); FileHandle.standardOutput.write(Data([10]))
            }
            return targets
        }

        // Read-only metadata from the EXISTING returned target array only.
        // Never participates in lookup, uniqueness, dedupe or action admission.
        private func emitDoneAliasMetadata(_ targets: [NSObject]) {
            func emit(_ row: [String: Any]) {
                guard let data = try? JSONSerialization.data(withJSONObject: row, options: [.sortedKeys]),
                      data.count <= 4096 else {
                    let fallback = Data("{\"schema_version\":1,\"kind\":\"S3B_DONE_ALIAS_METADATA\",\"status\":\"row_cap\",\"targets\":[],\"pairs\":[]}\n".utf8)
                    FileHandle.standardOutput.write(fallback)
                    return
                }
                FileHandle.standardOutput.write(data); FileHandle.standardOutput.write(Data([10]))
            }
            guard targets.count <= 4 else {
                emit(["schema_version": 1, "kind": "S3B_DONE_ALIAS_METADATA", "status": "target_cap",
                      "target_count": targets.count, "targets": [], "pairs": []])
                return
            }
            var rows: [[String: Any]] = []
            var frames: [NSRect?] = []
            for (ordinal, target) in targets.enumerated() {
                let frame: NSRect?
                let enabled: Bool?
                let typed = target is any NSAccessibilityProtocol
                let category: String
                if target is NSButton { category = "nsbutton" }
                else if target is NSView { category = "nsview" }
                else { category = typed ? "typed_ax" : "informal_ax" }
                if let accessible = target as? any NSAccessibilityProtocol {
                    frame = accessible.accessibilityFrame()
                    enabled = accessible.isAccessibilityEnabled()
                } else {
                    let accessible: AnyObject = target
                    frame = accessible.accessibilityFrame?()
                    enabled = accessible.isAccessibilityEnabled?()
                }
                let finite = frame.map { [$0.origin.x, $0.origin.y, $0.size.width, $0.size.height].allSatisfy(\.isFinite) } ?? false
                let positive = frame.map { finite && $0.size.width > 0 && $0.size.height > 0 } ?? false
                frames.append(finite && positive ? frame : nil)
                rows.append(["ordinal": ordinal, "class_category": category, "typed": typed,
                             "enabled_available": enabled != nil, "enabled": enabled == true,
                             "frame_available": frame != nil, "frame_finite": finite, "frame_positive": positive])
            }
            var pairs: [[String: Any]] = []
            for left in targets.indices {
                for right in targets.indices where right > left {
                    let frameKnown = frames[left] != nil && frames[right] != nil
                    let frameEqual = frameKnown && frames[left] == frames[right]
                    pairs.append(["left": left, "right": right,
                                  "pointer_equal": targets[left] === targets[right],
                                  "equal_left_right": targets[left].isEqual(targets[right]),
                                  "equal_right_left": targets[right].isEqual(targets[left]),
                                  "frame_equality_known": frameKnown, "frame_equal": frameEqual])
                }
            }
            emit(["schema_version": 1, "kind": "S3B_DONE_ALIAS_METADATA", "status": "observed",
                  "target_count": targets.count, "targets": rows, "pairs": pairs])
        }

        func pressOnce(_ title: String, beforeAction: () throws -> Void = {}) throws {
            let targets = try buttonTargets(named: title)
            let factsAction = (factsRole == .retry && title == "Retry") || (factsRole == .reload && title == "Reload saved (discard edits)")
            let initialFrames = factsAction ? factsTargets(targets, sample: "initial") : []
            guard targets.count == 1, let action = targets.first else { throw Invalid.action }
            let enabled: Bool?
            if let button = action as? NSButton { enabled = button.isEnabled }
            else if let accessible = action as? any NSAccessibilityProtocol { enabled = accessible.isAccessibilityEnabled() }
            else { enabled = (action as AnyObject).isAccessibilityEnabled?() }
            let enabledAdmission = title == "Done"
                ? DoneSelection.permitsAction(matchingCount: targets.count, enabled: enabled)
                : enabled == true
            if factsAction { factsEmit(["event": "press_enabled", "guard_enabled_known": enabled != nil,
                                        "guard_enabled": enabled == true, "admitted": enabledAdmission]) }
            guard enabledAdmission else { throw Invalid.action }
            // Same qualified immediate unique-identity guard, with no await or
            // RunLoop between retained target admission and the single action.
            let fresh = try buttonTargets(named: title)
            if factsAction { _ = factsTargets(fresh, sample: "fresh", retained: action, retainedFrame: initialFrames.first ?? nil) }
            guard fresh.count == 1, fresh.first === action else { throw Invalid.action }
            try beforeAction() // Test-only timestamp after the unchanged fresh-identity guard.
            if let button = action as? NSButton { button.performClick(nil) }
            else {
                let advisory: Bool?
                if let accessible = action as? any NSAccessibilityProtocol {
                    advisory = accessible.accessibilityPerformPress()
                } else { advisory = (action as AnyObject).accessibilityPerformPress?() }
                guard advisory != nil else { throw Invalid.action }
                // Advisory false is never retried. Actual state/data/status
                // predicates below remain the action-delivery witness.
            }
        }
        func replacePrivateSavedText(_ text: String) throws {
            let fd = Darwin.open(file.path, O_WRONLY | O_TRUNC | O_NOFOLLOW)
            guard fd >= 0 else { throw Invalid.file }
            let h = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
            try h.write(contentsOf: Data(text.utf8)); try h.close()
        }
    }

    func testRealNativeBurstCoalescesAndSavesWithoutSaveButton() throws {
        let f = try Fixture(); f.diagnosticsEnabled = true; defer { f.finish() }
        do {
            try f.mount(expected: Self.seed)
            XCTAssertTrue(try f.buttonTargets(named: "Save").isEmpty); XCTAssertEqual(f.adoptions, 0)
            f.diagnosticPhase = .input
            let start = ProcessInfo.processInfo.systemUptime
            let editor = try f.edit(from: Self.seed, to: Self.first)
            _ = try f.edit(from: Self.first, to: Self.second)
            _ = try f.edit(from: Self.second, to: Self.third)
            let end = ProcessInfo.processInfo.systemUptime
            guard end - start < 0.2, f.validations.isEmpty else { throw Invalid.delivery }
            f.diagnosticPhase = .earlyObservation
            _ = f.wait({ false }, seconds: 0.2)
            guard ProcessInfo.processInfo.systemUptime - start < 0.4 else {
                throw Invalid.earlyObservationTooLate // Instrument missed its pre-debounce window.
            }
            XCTAssertTrue(f.validations.isEmpty, "must not write per keystroke before the400ms text debounce")
            f.diagnosticPhase = .savedWait
            XCTAssertTrue(f.wait({ (try? f.session())?.adapter.phase == .saved && f.validations.count == 1 }))
            f.diagnosticPhase = .finalAssertions
            XCTAssertEqual(f.validations.map { $0.text }, [Self.third]); XCTAssertEqual(f.adoptions, 1)
            XCTAssertEqual(try String(contentsOf: f.file, encoding: .utf8), Self.third)
            XCTAssertTrue(f.wait({ f.visibleStrings().contains("Saved.") }))
            XCTAssertTrue(f.nativeEditor() === editor); XCTAssertEqual(f.unexpected, 0)
            f.diagnosticPhase = .complete
            f.emitBeforeCleanup(nil)
        } catch {
            f.emitBeforeCleanup(error)
            throw error
        }
    }

    func testRealNativeInvalidDraftKeepsPreviouslyAcceptedDiskAndVisibleInput() throws {
        let f = try Fixture(); defer { f.finish() }; try f.mount(expected: Self.seed)
        _ = try f.edit(from: Self.seed, to: Self.invalid)
        XCTAssertTrue(f.wait({ (try? f.session())?.adapter.phase == .failed }))
        let session = try f.session()
        XCTAssertEqual(try String(contentsOf: f.file, encoding: .utf8), Self.seed)
        XCTAssertEqual(session.adapter.draft, Self.invalid)
        XCTAssertEqual(f.nativeText(Self.invalid.utf16.count), Self.invalid)
        XCTAssertTrue(session.hasRecoverableDraft); XCTAssertEqual(f.adoptions, 0)
        XCTAssertEqual(session.adapter.statusMessage, "Draft has invalid TOML or field types.")
        XCTAssertTrue(f.wait({ f.visibleStrings().contains("Draft has invalid TOML or field types.") }))
        XCTAssertEqual(f.validations.map { $0.text }, [Self.invalid]); XCTAssertEqual(f.unexpected, 0)
    }

    func testFailedDraftSurvivesActualWindowCloseReopenAndRealRetry() throws {
        let f = try Fixture(); defer { f.factsCheckpoint("defer_cleanup_before"); f.finish() }
        f.factsRole = .retry
        do {
        f.factsCheckpoint("initial_mount_before")
        try f.mount(expected: Self.seed)
        f.factsCheckpoint("initial_mount_after")
        f.failValidations = 1
        f.factsCheckpoint("initial_edit_before")
        _ = try f.edit(from: Self.seed, to: Self.third)
        f.factsCheckpoint("initial_edit_after")
        f.factsCheckpoint("failed_wait_before")
        XCTAssertTrue(f.wait({ (try? f.session())?.adapter.phase == .failed }))
        f.factsCheckpoint("failed_wait_after")
        let original = try f.session(), requests = f.runtimeReads
        f.factsCheckpoint("retained_close_before")
        f.closeWindow()
        f.factsCheckpoint("retained_close_after")
        f.factsCheckpoint("retained_wait_before")
        guard f.wait({ f.owner.retainedSourceCount == 1 }) else { throw Invalid.delivery }
        f.factsCheckpoint("retained_wait_after")
        f.factsCheckpoint("reopen_mount_before")
        try f.mount(expected: Self.third, initial: false)
        f.factsCheckpoint("reopen_mount_after")
        XCTAssertTrue(try f.session() === original); XCTAssertEqual(f.runtimeReads, requests)
        XCTAssertEqual(try String(contentsOf: f.file, encoding: .utf8), Self.seed)
        XCTAssertTrue(f.wait({ f.visibleStrings().contains("Could not validate. Your draft is kept; Retry.") }))
        f.factsCheckpoint("press_before")
        try f.pressOnce("Retry")
        f.factsCheckpoint("press_after")
        f.factsCheckpoint("saved_wait_before")
        XCTAssertTrue(f.wait({ original.adapter.phase == .saved && f.validations.count == 2 }))
        f.factsCheckpoint("saved_wait_after")
        XCTAssertEqual(try String(contentsOf: f.file, encoding: .utf8), Self.third)
        XCTAssertEqual(f.nativeText(Self.third.utf16.count), Self.third)
        XCTAssertEqual(f.adoptions, 1); XCTAssertEqual(f.unexpected, 0)
        // Healthy opposite proves the old closed view did release its attachment;
        // retaining a phantom mounted lease must not masquerade as draft safety.
        f.factsCheckpoint("healthy_close_before")
        f.closeWindow()
        f.factsCheckpoint("healthy_close_after")
        XCTAssertTrue(f.wait({ f.owner.retainedSourceCount == 0 }))
        f.factsCheckpoint("body_complete")
        } catch {
            f.factsCaught(error)
            throw error
        }
    }

    func testExplicitRealReloadReseedsNativeTextAndTypedBaselineWithoutApplyingMirrors() throws {
        let f = try Fixture(); defer { f.factsCheckpoint("defer_cleanup_before"); f.finish() }
        f.factsRole = .reload
        do {
        f.factsCheckpoint("initial_mount_before")
        try f.mount(expected: Self.seed)
        f.factsCheckpoint("initial_mount_after")
        f.factsCheckpoint("initial_edit_before")
        let before = try f.edit(from: Self.seed, to: Self.invalid)
        f.factsCheckpoint("initial_edit_after")
        f.factsCheckpoint("failed_wait_before")
        XCTAssertTrue(f.wait({ (try? f.session())?.adapter.phase == .failed }))
        f.factsCheckpoint("failed_wait_after")
        try f.replacePrivateSavedText(Self.external)
        f.factsCheckpoint("press_before")
        try f.pressOnce("Reload saved (discard edits)")
        f.factsCheckpoint("press_after")
        f.factsCheckpoint("reload_delivery_wait_before")
        guard f.wait({ f.nativeText(Self.external.utf16.count) == Self.external
            && (try? f.session())?.adapter.draft == Self.external }) else { throw Invalid.delivery }
        f.factsCheckpoint("reload_delivery_wait_after")
        XCTAssertFalse(f.nativeEditor() === before)
        XCTAssertTrue(f.wait({ f.visibleStrings().contains("Loaded saved settings.") }))
        XCTAssertEqual(f.adoptions, 0); XCTAssertTrue(f.defaults.writes.isEmpty)
        XCTAssertEqual(f.defaults.string(forKey: AgentIdentityPrefs.key), "Initial")
        _ = try f.edit(from: Self.external, to: Self.commentExternal)
        XCTAssertTrue(f.wait({ (try? f.session())?.adapter.phase == .saved && f.validations.count == 2 }))
        XCTAssertEqual(try String(contentsOf: f.file, encoding: .utf8), Self.commentExternal)
        XCTAssertEqual(f.adoptions, 1); XCTAssertTrue(f.defaults.writes.isEmpty,
            "Reload must advance only the typed baseline; a later comment-only save must not apply external value drift")
        XCTAssertEqual(f.defaults.string(forKey: AgentIdentityPrefs.key), "Initial")
        XCTAssertEqual(f.unexpected, 0)
        f.factsCheckpoint("body_complete")
        } catch {
            f.factsCaught(error)
            throw error
        }
    }
}


// Same-file pure source controls. No Fixture/HOME/window/native access is needed.
extension SettingsRawAutosaveMountedTests {
    func testDoneIdentifierPredicateRejectsMissingWrongRoleAndWrongName() {
        let cases: [DoneSelection.Candidate] = [
            .init(role: .button, names: ["Done"], identifier: nil),
            .init(role: .button, names: ["Done"], identifier: "unrelated.done"),
            .init(role: .staticText, names: ["Done"], identifier: DoneSelection.identifier),
            .init(role: nil, names: ["Done"], identifier: DoneSelection.identifier),
            .init(role: .button, names: ["Other"], identifier: DoneSelection.identifier),
            .init(role: .button, names: [], identifier: DoneSelection.identifier)
        ]
        for candidate in cases { XCTAssertFalse(DoneSelection.matches(candidate)) }
    }

    func testDoneIdentifierPredicateSelectsIntendedOneAmongNameAndIdentifierDecoys() {
        let candidates: [DoneSelection.Candidate] = [
            .init(role: .button, names: ["Done"], identifier: "unrelated.done"),
            .init(role: .button, names: ["Done"], identifier: DoneSelection.identifier),
            .init(role: .staticText, names: ["Done"], identifier: DoneSelection.identifier),
            .init(role: .button, names: ["Other"], identifier: DoneSelection.identifier)
        ]
        // The actual walk calls this SAME pure predicate, not a copied filter.
        let matches = candidates.indices.filter { DoneSelection.matches(candidates[$0]) }
        XCTAssertEqual(matches, [1])
        XCTAssertTrue(DoneSelection.permitsAction(matchingCount: matches.count, enabled: true))
        XCTAssertFalse(DoneSelection.permitsAction(matchingCount: matches.count, enabled: false))
        XCTAssertFalse(DoneSelection.permitsAction(matchingCount: matches.count, enabled: nil))
    }

    func testDoneIdentifierDuplicateIncludingDisabledExtraRemainsAmbiguous() {
        let correct = DoneSelection.Candidate(role: .button, names: ["Done"], identifier: DoneSelection.identifier)
        let rows = [(candidate: correct, enabled: true), (candidate: correct, enabled: false)]
        // Deliberately do NOT filter enabled before counting predicate matches.
        let matches = rows.filter { DoneSelection.matches($0.candidate) }
        XCTAssertEqual(matches.count, 2)
        for row in matches {
            XCTAssertFalse(DoneSelection.permitsAction(matchingCount: matches.count, enabled: row.enabled))
        }
        XCTAssertFalse(DoneSelection.permitsAction(matchingCount: 0, enabled: true))
    }
}


// INACTIVE DRAFT: append in THIS SAME source file, because Fixture/helpers are private.
// No new separate-file access assumption; no production @StateObject handle exposed.
extension SettingsRawAutosaveMountedTests {
    private enum WholeFlushArm: String { case blur, focusedOpposite, sheetDone }

    private func runWholeFlushDraft(_ arm: WholeFlushArm) throws {
        let f = try Fixture()
        var sheetAdmission: SheetFlushAdmissionLatch?
        var receipt: [String: Any] = ["schema_version": 1, "kind": "S3B_WHOLE_FLUSH_DRAFT",
                                     "arm": arm.rawValue, "body_completed": false, "stage": "mount_admission"]
        // Receipt uses only previously captured scalar facts, never fresh AX/native access.
        defer {
            sheetAdmission?.stop() // Unarm before cleanup can emit presented=false.
            if let sheetAdmission { receipt.merge(sheetAdmission.receipt(), uniquingKeysWith: { _, new in new }) }
            receipt["validation_count"] = f.validations.count
            receipt["adoption_count"] = f.adoptions; receipt["unexpected_count"] = f.unexpected
            if let bytes = try? JSONSerialization.data(withJSONObject: receipt, options: [.sortedKeys]), bytes.count <= 4096 {
                FileHandle.standardOutput.write(bytes); FileHandle.standardOutput.write(Data([10]))
            }
            f.finish() // A producer must independently grade teardown/process-root ESRCH.
        }
        if arm == .sheetDone { f.factsRole = .sheetDone; f.factsCheckpoint("sheet_mount_before") }
        do {
        try f.mountWholeFlush(asSheet: arm == .sheetDone)
        if arm == .sheetDone { f.factsCheckpoint("sheet_mount_after") }
        receipt["stage"] = "focus_admission"
        let session = try f.session() // Real installed session; temporary lease already released.
        let editor = try f.admitWholeFlushFocus()
        receipt["stage"] = "pending_input_admission"
        let edit = try f.pendingWholeFlushEdit(editor, session: session)
        if arm == .sheetDone {
            guard let presentation = f.wholeFlushPresentation else { throw Invalid.native }
            sheetAdmission = SheetFlushAdmissionLatch(controller: session.adapter.controller,
                                                       presentation: presentation, edit: edit)
        }
        receipt["pending_admitted_seconds"] = ProcessInfo.processInfo.systemUptime - edit
        var action = ProcessInfo.processInfo.systemUptime
        guard action - edit < 0.2 else { throw Invalid.earlyObservationTooLate }
        receipt["stage"] = "native_action_or_opposite"
        switch arm {
        case .blur:
            guard let button = f.wholeFlushButton, let window = f.window else { throw Invalid.native }
            action = ProcessInfo.processInfo.systemUptime
            guard action - edit < 0.2, window.makeFirstResponder(button),
                  window.firstResponder === button else { throw Invalid.focus }
            receipt["owned_button_first_responder"] = true
        case .sheetDone:
            try f.pressOnce("Done", beforeAction: {
                action = ProcessInfo.processInfo.systemUptime
                guard action - edit < 0.2, let sheet = f.wholeFlushSheet,
                      f.window?.attachedSheet === sheet, sheet.sheetParent === f.window,
                      f.wholeFlushPresentation?.presented == true,
                      session.adapter.phase == .editing, f.validations.isEmpty,
                      f.adoptions == 0 else { throw Invalid.delivery }
            })
            receipt["single_qualified_done_attempt"] = true
        case .focusedOpposite:
            let target = action + 0.2
            guard target < edit + 0.4 else { throw Invalid.earlyObservationTooLate }
            repeat {
                guard f.validations.isEmpty, f.adoptions == 0,
                      f.nativeEditor() === editor, editor.window?.firstResponder === editor,
                      try Data(contentsOf: f.file) == Data(Self.seed.utf8) else { throw Invalid.delivery }
                let now = ProcessInfo.processInfo.systemUptime
                guard now < edit + 0.4 else { throw Invalid.earlyObservationTooLate }
                if now >= target { break }
                RunLoop.main.run(until: Date().addingTimeInterval(min(0.005, target - now)))
            } while true
            receipt["opposed_early_zero_activity"] = true
        }
        receipt["action_seconds_since_edit"] = action - edit
        if arm == .blur {
            receipt["stage"] = "early_saved_witness"
            var witness = f.earlyWholeFlushSaved(session: session, edit: edit, action: action)
            let returned = ProcessInfo.processInfo.systemUptime
            if witness.outcome == .saved && returned >= min(action + 0.2, edit + 0.4) {
                witness.outcome = .timingMissed
            }
            receipt["early_outcome"] = witness.outcome.rawValue
            receipt["early_sampled"] = witness.sampled
            receipt["early_sample_seconds_since_edit"] = witness.at - edit
            receipt["early_sample_seconds_since_action"] = witness.at - action
            receipt["early_return_seconds_since_edit"] = returned - edit
            receipt["early_validation_count"] = witness.validationCount
            receipt["early_validation_texts_exact"] = witness.validationTextsExact
            receipt["early_adoption_count"] = witness.adoptionCount
            receipt["early_phase"] = witness.phase
            receipt["early_disk_category"] = witness.disk
            switch witness.outcome {
            case .predicateFailed: throw Invalid.delivery
            case .instrumentInvalid: throw Invalid.file
            case .timingMissed: throw Invalid.earlyObservationTooLate
            case .saved: break
            }
            receipt["saved_observed_seconds_since_edit"] = witness.at - edit
            receipt["saved_observed_seconds_since_action"] = witness.at - action
            receipt["early_saved"] = true
        }

        if arm == .sheetDone {
            receipt["stage"] = "sheet_save_and_dismissal_witness"
            guard let sheet = f.wholeFlushSheet,
                  f.waitBefore(action + 3, {
                      session.adapter.phase == .saved && session.adapter.statusMessage == "Saved."
                          && f.validations.map { $0.text } == [Self.third] && f.adoptions == 1
                          && (try? Data(contentsOf: f.file)) == Data(Self.third.utf8)
                          && f.wholeFlushPresentation?.presented == false
                          && f.wholeFlushPresentation?.disappearances == 1
                          && f.window?.attachedSheet == nil && sheet.sheetParent == nil
                  }) else { throw Invalid.delivery }
            receipt["exact_eventual_save_before_cleanup"] = true
            receipt["actual_sheet_dismissed_before_cleanup"] = true
            receipt["fixture_outer_disappearances"] = f.wholeFlushPresentation?.disappearances ?? -1
            // Existing API can lazily retire clean/unmounted state. No fake State detach.
            receipt["stage"] = "owner_release_observation"
            let resumed: SettingsFileEditSessions.Lease<SettingsFileEditorSession>? = try f.owner.resumeRetained()
            let retired = resumed == nil; resumed?.release()
            guard retired, f.owner.retainedSourceCount == 0 else { throw Invalid.delivery }
            receipt["owner_retired_after_explicit_resume_observation"] = true
            receipt["stage"] = "sheet_admission_classification_after_actual_dismissal"
            sheetAdmission?.stop()
            guard let sheetAdmission, sheetAdmission.dismissalRequestedBeforeDebounce else { throw Invalid.delivery }
            XCTAssertTrue(sheetAdmission.savingAdmittedBeforeDebounce,
                "S3_SHEET_FLUSH_ADMISSION_MISSING_OR_LATE: expected current-revision saving/inFlight event before text debounce")
        } else {
            receipt["stage"] = "visible_saved_status"
            guard f.waitBefore(ProcessInfo.processInfo.systemUptime + 3, {
                session.adapter.phase == .saved && f.validations.map { $0.text } == [Self.third]
                    && f.adoptions == 1 && f.visibleStrings().contains("Saved.")
                    && (try? Data(contentsOf: f.file)) == Data(Self.third.utf8)
            }), f.nativeEditor() === editor else { throw Invalid.delivery }
            receipt["actual_saved_status_visible"] = true
        }
        guard f.unexpected == 0 else { throw Invalid.delivery }
        receipt["validation_seconds_since_edit"] = f.validations.map { $0.at - edit }
        receipt["stage"] = "body_complete"
        receipt["body_completed"] = true
        if arm == .sheetDone { f.factsCheckpoint("body_complete") }
        } catch {
            if arm == .sheetDone { f.factsCaught(error, stage: receipt["stage"] as? String) }
            throw error
        }
    }

    func testDraftWholeEditorNativeBlurPublishesBeforeDebounce() throws {
        try runWholeFlushDraft(.blur)
    }
    func testDraftWholeEditorKeptFocusedHasOpposedEarlyOutcome() throws {
        try runWholeFlushDraft(.focusedOpposite)
    }
    func testDraftRealSheetDoneWhilePendingPublishesAndDismisses() throws {
        try runWholeFlushDraft(.sheetDone)
    }
}


// External composition only. ROOT selects the final same-class eleven methods.
extension SettingsRawAutosaveMountedTests {
    func testMountedLiveCaptureTransportsExactHealthyAndInvalidStdinWithoutOwnerEffects() throws {
        let f = try Fixture(realTransport: true); defer { f.finish() }
        try f.mount(expected: Self.seed)
        XCTAssertTrue(try f.buttonTargets(named: "Save").isEmpty)
        XCTAssertEqual(f.adoptions, 0)
        XCTAssertEqual(try f.transportRows(), ["runtime", "runtime"])
        let native = try f.edit(from: Self.seed, to: Self.first)
        guard f.wait({ (try? f.session())?.adapter.phase == .saved && f.adoptions == 1
            && f.visibleStrings().contains("Saved.") }) else { throw Invalid.delivery }
        XCTAssertEqual(try String(contentsOf: f.file, encoding: .utf8), Self.first)
        XCTAssertEqual(f.nativeText(Self.first.utf16.count), Self.first)
        XCTAssertEqual(try f.transportRows(), ["runtime", "runtime", "validation-valid-stdin-exact", "runtime"])
        XCTAssertEqual(f.defaults.string(forKey: AgentIdentityPrefs.key), "First")
        _ = try f.edit(from: Self.first, to: Self.invalid)
        guard f.wait({ (try? f.session())?.adapter.phase == .failed
            && f.visibleStrings().contains("Draft has invalid TOML or field types.") }) else { throw Invalid.delivery }
        XCTAssertEqual(try String(contentsOf: f.file, encoding: .utf8), Self.first)
        XCTAssertEqual(f.nativeText(Self.invalid.utf16.count), Self.invalid)
        XCTAssertEqual(try f.session().adapter.draft, Self.invalid)
        XCTAssertTrue(try f.session().hasRecoverableDraft)
        XCTAssertTrue(f.nativeEditor() === native); XCTAssertEqual(f.adoptions, 1)
        let expected = ["runtime", "runtime", "validation-valid-stdin-exact", "runtime", "validation-invalid-stdin-exact"]
        XCTAssertEqual(try f.transportRows(), expected)
        // Run normal defers BEFORE the final categorical count. The producer
        // must reread this same private journal after process closure as well.
        f.finish()
        let finalRows = try f.transportRows()
        XCTAssertEqual(finalRows, expected)
        let row: [String: Any] = ["schema_version": 1, "kind": "S3B_REAL_CAPTURE_MATCHING",
            "known_runtime_count": finalRows.filter { $0 == "runtime" }.count,
            "known_validation_count": finalRows.filter { $0.hasPrefix("validation-") }.count,
            "adoption_count": f.adoptions,
            "valid_stdin_exact": finalRows.filter { $0 == "validation-valid-stdin-exact" }.count == 1,
            "invalid_stdin_exact": finalRows.filter { $0 == "validation-invalid-stdin-exact" }.count == 1,
            "accepted_bytes_preserved": (try Data(contentsOf: f.file)) == Data(Self.first.utf8),
            "unexpected_count": finalRows.filter { $0.hasPrefix("unexpected-") }.count]
        let data = try JSONSerialization.data(withJSONObject: row, options: [.sortedKeys])
        FileHandle.standardOutput.write(data); FileHandle.standardOutput.write(Data([10]))
    }
}
