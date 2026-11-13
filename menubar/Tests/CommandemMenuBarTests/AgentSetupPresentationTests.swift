import AppKit
import CryptoKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// External source proposal only. The runner must deliver a private Foundation
/// HOME before this test process starts. Normal suites skip unless explicitly
/// opted in; every opted-in admission failure remains INVALID.
@MainActor
final class AgentSetupPresentationTests: XCTestCase {
    private enum Invalid: Error { case admission(String) }

    private final class OwnedWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: frameRect.size)
        }
    }

    // Capture mode is separate from the original offscreen control. It never
    // activates this app or makes an owned window key/main.
    private final class CaptureWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
    }

    private func validFrame(_ frame: NSRect, inside bounds: NSRect) -> Bool {
        [frame.minX, frame.minY, frame.width, frame.height].allSatisfy { $0.isFinite }
            && frame.width > 0 && frame.height > 0 && bounds.contains(frame)
    }

    /// URL directory flags can retain a trailing slash differently. Compare
    /// standardized paths, while separately rejecting every symlink resolution
    /// change on each owned directory; no outside alias becomes an admission.
    private func directoryPath(_ url: URL) -> String {
        var path = url.standardizedFileURL.path
        while path.count > 1, path.hasSuffix("/") { path.removeLast() }
        return path
    }

    /// Failure-only calibration: fixed keys, booleans/counts and a bounded
    /// owned-root-relative suffix. No outside path or environment value.
    private func runtimeDiagnostic(_ fields: [String: Any]) {
        if let data = try? JSONSerialization.data(withJSONObject: fields, options: [.sortedKeys]) {
            print("SETUP_PRESENTATION_RUNTIME_DIAGNOSTIC " + String(decoding: data, as: UTF8.self))
        }
    }

    private func admitPrivateRuntime() throws -> URL {
        let environment = ProcessInfo.processInfo.environment
        guard let supplied = environment["COMMANDEM_AGENT_SETUP_PRESENTATION_ROOT"], supplied.hasPrefix("/") else {
            runtimeDiagnostic(["explicit_owned_root_present": environment["COMMANDEM_AGENT_SETUP_PRESENTATION_ROOT"] != nil,
                               "explicit_owned_root_absolute": false])
            throw Invalid.admission("INSTRUMENT_INVALID_SETUP_PRESENTATION: explicit owned runtime root missing")
        }
        let root = URL(fileURLWithPath: supplied, isDirectory: true).standardizedFileURL
        let home = root.appendingPathComponent("home", isDirectory: true)
        let state = root.appendingPathComponent("state/commandem", isDirectory: true)
        let temporary = root.appendingPathComponent("tmp", isDirectory: true)
        func environmentPath(_ key: String) -> String? {
            environment[key].map { directoryPath(URL(fileURLWithPath: $0, isDirectory: true)) }
        }
        // This includes both canonical and legacy support override precedence.
        // Verify actual resolution before constructing any model, Chat or body.
        let foundationHome = URL(fileURLWithPath: NSHomeDirectory(), isDirectory: true)
        let actualTemporary = FileManager.default.temporaryDirectory
        let actualState = CommandemSupportDir.resolved
        let support = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first
        let expectedSupport = home.appendingPathComponent("Library/Application Support", isDirectory: true)
        let foundationHomeMatches = directoryPath(foundationHome) == directoryPath(home)
        let environmentHomeMatches = environmentPath("HOME") == directoryPath(home)
        let environmentStateMatches = environmentPath("COMMANDEM_HOME") == directoryPath(state)
        let temporaryMatches = directoryPath(actualTemporary) == directoryPath(temporary)
        let environmentTemporaryMatches = environment["TMPDIR"]?.hasPrefix("/") == true
            && environmentPath("TMPDIR") == directoryPath(temporary)
        let supportOverrideMatches = environment["COMMANDEM_SUPPORT_DIR"] == nil || environmentPath("COMMANDEM_SUPPORT_DIR") == directoryPath(state)
        let resolvedStateMatches = directoryPath(actualState) == directoryPath(state)
        let applicationSupportMatches = support.map { directoryPath($0) == directoryPath(expectedSupport) } ?? false
        guard foundationHomeMatches, environmentHomeMatches, environmentStateMatches,
              environmentTemporaryMatches, supportOverrideMatches, resolvedStateMatches, applicationSupportMatches else {
            let actualTemporaryPath = directoryPath(actualTemporary)
            let rootPath = directoryPath(root)
            let expectedTemporaryPath = directoryPath(temporary)
            let temporaryInsideRoot = actualTemporaryPath == rootPath || actualTemporaryPath.hasPrefix(rootPath + "/")
            let temporaryInsideExpected = actualTemporaryPath == expectedTemporaryPath || actualTemporaryPath.hasPrefix(expectedTemporaryPath + "/")
            var diagnostic: [String: Any] = [
                "foundation_home_matches": foundationHomeMatches,
                "environment_home_matches": environmentHomeMatches,
                "environment_commandem_home_matches": environmentStateMatches,
                "foundation_temporary_matches": temporaryMatches,
                "canonical_support_override_absent_or_matches": supportOverrideMatches,
                "actual_support_resolver_matches": resolvedStateMatches,
                "foundation_application_support_present": support != nil,
                "foundation_application_support_matches": applicationSupportMatches,
                "canonical_support_override_present": environment["COMMANDEM_SUPPORT_DIR"] != nil,
                "legacy_support_override_present": environment["POLARIS_SUPPORT_DIR"] != nil,
                "canonical_home_override_present": environment["COMMANDEM_HOME"] != nil,
                "legacy_home_override_present": environment["POLARIS_HOME"] != nil,
                "fixed_user_home_present": environment["CFFIXED_USER_HOME"] != nil,
                "fixed_user_home_matches": environmentPath("CFFIXED_USER_HOME") == directoryPath(home),
                "environment_tmpdir_matches": environmentTemporaryMatches,
                "foundation_temporary_inside_expected_tmp": temporaryInsideExpected,
                "foundation_temporary_inside_owned_root": temporaryInsideRoot,
                "foundation_temporary_outside_component_count": temporaryInsideRoot ? 0 : actualTemporary.standardizedFileURL.pathComponents.count,
                "foundation_temporary_canonical_comparison_performed": temporaryInsideRoot,
            ]
            if temporaryInsideRoot {
                let suffix = String(actualTemporaryPath.dropFirst(rootPath.count))
                diagnostic["foundation_temporary_owned_relative_suffix"] = String(suffix.prefix(256))
                diagnostic["foundation_temporary_owned_suffix_truncated"] = suffix.count > 256
                diagnostic["foundation_temporary_canonical_matches"] = directoryPath(actualTemporary.resolvingSymlinksInPath()) == directoryPath(temporary.resolvingSymlinksInPath())
            }
            runtimeDiagnostic(diagnostic)
            throw Invalid.admission("INSTRUMENT_INVALID_SETUP_PRESENTATION: private Foundation/support/TMP runtime not delivered")
        }
        for (name, directory) in [("root", root), ("home", home), ("state", state), ("temporary", temporary)] {
            let values: URLResourceValues
            let attributes: [FileAttributeKey: Any]
            do {
                values = try directory.resourceValues(forKeys: [.isDirectoryKey, .isSymbolicLinkKey])
                attributes = try FileManager.default.attributesOfItem(atPath: directory.path)
            } catch {
                runtimeDiagnostic(["directory_" + name: true, "metadata_read_succeeded": false])
                throw Invalid.admission("INSTRUMENT_INVALID_SETUP_PRESENTATION: owned directory missing or unreadable")
            }
            guard values.isDirectory == true, values.isSymbolicLink != true,
                  directoryPath(directory.resolvingSymlinksInPath()) == directoryPath(directory),
                  FileManager.default.isReadableFile(atPath: directory.path),
                  FileManager.default.isWritableFile(atPath: directory.path),
                  (attributes[.posixPermissions] as? NSNumber)?.intValue == 0o700 else {
                runtimeDiagnostic([
                    "directory_" + name: true, "metadata_read_succeeded": true,
                    "is_directory": values.isDirectory == true,
                    "is_not_symbolic_link": values.isSymbolicLink != true,
                    "canonical_path_unchanged": directoryPath(directory.resolvingSymlinksInPath()) == directoryPath(directory),
                    "is_readable": FileManager.default.isReadableFile(atPath: directory.path),
                    "is_writable": FileManager.default.isWritableFile(atPath: directory.path),
                    "mode_is_0700": (attributes[.posixPermissions] as? NSNumber)?.intValue == 0o700,
                ])
                throw Invalid.admission("INSTRUMENT_INVALID_SETUP_PRESENTATION: owned directory is not private, readable, writable and canonical")
            }
        }
        print("SETUP_PRESENTATION_RUNTIME_ADMITTED env_tmpdir_matches=true foundation_temporary_matches=\(temporaryMatches)")
        print("SETUP_PRESENTATION_RUNTIME_LIMITATION: System and framework temporary-directory isolation is not claimed.")
        return root
    }

    private func descendants(_ view: NSView) -> [NSView] {
        [view] + view.subviews.flatMap(descendants)
    }

    private func nodes(_ root: NSObject) throws -> [NSObject] {
        var pending: [NSObject] = [root], seen = Set<ObjectIdentifier>(), result: [NSObject] = []
        while !pending.isEmpty, seen.count < 4096 {
            let node = pending.removeFirst()
            guard seen.insert(ObjectIdentifier(node)).inserted else { continue }
            result.append(node)
            if NSStringFromClass(type(of: node)).contains("NSAccessibilityTextLink") { continue }
            let children: NSArray?
            if let accessible = node as? any NSAccessibilityProtocol {
                children = accessible.accessibilityChildren() as NSArray?
            } else { children = (node as AnyObject).accessibilityChildren?() as NSArray? }
            if let children {
                for child in children { if let child = child as? NSObject { pending.append(child) } }
            }
            if let view = node as? NSView { pending.append(contentsOf: view.subviews) }
        }
        guard pending.isEmpty else { throw Invalid.admission("INSTRUMENT_INVALID_SETUP_PRESENTATION: bounded AX traversal exceeded") }
        return result
    }

    private func text(_ node: NSObject, _ name: String) -> String {
        let selector = NSSelectorFromString(name)
        guard node.responds(to: selector) else { return "" }
        return node.perform(selector)?.takeUnretainedValue() as? String ?? ""
    }

    private func wait(until deadline: Date, host: NSView, predicate: () throws -> Bool) rethrows -> Bool {
        while Date() < deadline {
            host.layoutSubtreeIfNeeded()
            if try predicate() { return true }
            RunLoop.main.run(until: min(deadline, Date().addingTimeInterval(0.01)))
        }
        return false
    }

    /// The initial draft legitimately schedules the existing local prompt review.
    /// Admit only its actual nil-CLI terminal pair before measuring navigation.
    private func completedInitialHintJournal(_ journal: URL, project: String, provider: String) -> Data? {
        InteractionEventJournal.flushForTesting()
        guard let data = try? Data(contentsOf: journal), data.last == 0x0A,
              let rows = try? data.split(separator: 0x0A).map({
                  try JSONDecoder().decode(InteractionEventRecord.self, from: Data($0))
              }), rows.count == 2 else { return nil }
        guard rows.allSatisfy({
            $0.family == "suggestion" && $0.suggestion_family == "prompt_quality"
                && $0.source == "specificity_estimate" && $0.provider == provider
                && $0.project_id == ChatSuggestionEvidence.projectToken(project)
                && $0.turn_id == nil && $0.run_id == nil
        }), !rows[0].event_id.isEmpty, rows[0].event_id == rows[1].event_id,
              rows[0].stage == "eligible", rows[0].outcome == nil, rows[0].failure_class == nil,
              rows[1].stage == "generated", rows[1].outcome == "failed",
              rows[1].failure_class == "classification", rows[1].candidate_count == 0 else { return nil }
        return data
    }

    func testActualProfileMenuPresentsAndDismissesSetupWithoutSendingOrLosingDraft() throws {
        guard ProcessInfo.processInfo.environment["COMMANDEM_TEST_AGENT_SETUP_PRESENTATION"] == "1" else {
            throw XCTSkip("Actual setup presentation requires explicit opt-in and a private Foundation runtime.")
        }
        let runtimeRoot = try admitPrivateRuntime()
        let captureRequested = ProcessInfo.processInfo.environment["COMMANDEM_TEST_AGENT_SETUP_PRESENTATION_CAPTURE"] == "1"
        let deadline = Date().addingTimeInterval(3)
        // Noncapture keeps its original shared three-second control deadline.
        // Capture has separately preregistered, fixed three-second phases.
        func phaseDeadline() -> Date { captureRequested ? Date().addingTimeInterval(3) : deadline }
        var captureDirectory: URL?
        var captureVisibleFrame: NSRect?
        var captureReceipt: [String: Any]?
        if captureRequested {
            let directory = runtimeRoot.appendingPathComponent("presentation-sheet-capture", isDirectory: true)
            guard !FileManager.default.fileExists(atPath: directory.path) else {
                throw Invalid.admission("INSTRUMENT_INVALID_SETUP_CAPTURE: fresh owned output required")
            }
            try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false,
                                                   attributes: [.posixPermissions: 0o700])
            captureDirectory = directory
        }
        let project = "setup-presentation-" + UUID().uuidString
        let provider = "claude"
        let draft = "Unsent fixture draft"
        let suite = "commandem-setup-presentation-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let prior = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = prior; defaults.removePersistentDomain(forName: suite) }
        ChatDraftPrefs.setDraft(draft, for: project)
        let journal = runtimeRoot.appendingPathComponent("state/commandem/setup-presentation-" + UUID().uuidString + ".jsonl")
        guard !FileManager.default.fileExists(atPath: journal.path) else {
            throw Invalid.admission("INSTRUMENT_INVALID_SETUP_PRESENTATION: fresh owned journal already exists")
        }
        let priorJournal = InteractionEventJournal.pathOverride
        var journalBaseline: Data?
        InteractionEventJournal.flushForTesting()
        InteractionEventJournal.pathOverride = journal
        defer {
            InteractionEventJournal.flushForTesting()
            if let journalBaseline {
                XCTAssertEqual(try? Data(contentsOf: journal), journalBaseline,
                               "Setup navigation and teardown must preserve the completed initial hint journal")
            }
            InteractionEventJournal.pathOverride = priorJournal
        }
        let model = CommandemModel(
            notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
            synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        model.commandemPath = nil
        let chat = CommandemChat()
        let terminalKeys = [project, "commandem-account:\(provider):default"]
        let terminalsBefore = terminalKeys.map { TerminalRegistry.shared.ids(for: $0) }
        _ = NSApplication.shared
        let pane = ChatPaneView(project: project, model: model, chat: chat,
            mode: .constant("default"), chatModel: .constant("default"),
            chatEffort: .constant("default"), chatAgent: .constant(provider),
            chatWorkbench: .constant(false), pick: .constant(.fresh),
            reloadNonce: .constant(0), findRequest: .constant(0))
        let host = NSHostingView(rootView: AnyView(pane.defaultAppStorage(defaults)
            .environment(\.accessibilityEnabled, true)))
        host.frame = NSRect(x: 0, y: 0, width: 900, height: 900)
        let activeBefore = NSApp.isActive
        let window: NSWindow
        if captureRequested {
            guard let screen = NSScreen.main ?? NSScreen.screens.first else {
                throw Invalid.admission("INSTRUMENT_INVALID_SETUP_CAPTURE: actual screen required")
            }
            let visible = screen.visibleFrame
            let offered = NSSize(width: min(900, visible.width - 32), height: min(900, visible.height - 32))
            guard offered.width >= 900, offered.height >= 700 else {
                throw Invalid.admission("INSTRUMENT_INVALID_SETUP_CAPTURE: screen cannot fit offered pane")
            }
            let rect = NSRect(x: visible.midX - offered.width / 2, y: visible.midY - offered.height / 2,
                              width: offered.width, height: offered.height)
            captureVisibleFrame = visible
            host.sizingOptions = []
            host.frame = NSRect(origin: .zero, size: offered)
            window = CaptureWindow(contentRect: rect, styleMask: .borderless, backing: .buffered, defer: false)
            window.contentMinSize = offered
            window.contentMaxSize = offered
        } else {
            window = OwnedWindow(contentRect: NSRect(x: -10000, y: -10000, width: 900, height: 900),
                                 styleMask: .borderless, backing: .buffered, defer: false)
        }
        window.isReleasedWhenClosed = false
        window.animationBehavior = .none
        window.contentView = host
        if captureRequested { window.setContentSize(host.frame.size) }
        window.orderFront(nil)
        defer {
            if let sheet = window.attachedSheet { window.endSheet(sheet) }
            host.rootView = AnyView(EmptyView())
            if !captureRequested { host.layoutSubtreeIfNeeded() }
            RunLoop.main.run(until: Date().addingTimeInterval(0.01))
            window.contentView = nil
            window.orderOut(nil)
            window.close()
        }
        if captureRequested, let visible = captureVisibleFrame {
            let geometryDeadline = Date().addingTimeInterval(3)
            guard wait(until: geometryDeadline, host: host, predicate: {
                window.isVisible && !window.isKeyWindow && !window.isMainWindow
                    && NSApp.isActive == activeBefore && validFrame(window.frame, inside: visible)
                    && host.frame.size == window.contentLayoutRect.size
                    && host.bounds.size == window.contentLayoutRect.size
            }) else {
                throw Invalid.admission("INSTRUMENT_INVALID_SETUP_CAPTURE: owned on-screen geometry not delivered")
            }
            print("SETUP_CAPTURE_GEOMETRY_ADMITTED parent_nonkey_nonmain=true no_activation=true")
        }
        guard wait(until: phaseDeadline(), host: host, predicate: {
            chat.everStarted && !chat.isRunning && !chat.connected && !chat.busy &&
                descendants(host).compactMap { $0 as? NSTextView }.contains { $0.string == draft }
        }) else {
            throw Invalid.admission("INSTRUMENT_INVALID_SETUP_PRESENTATION: nil-CLI startup and actual draft view did not settle")
        }
        guard model.commandemPath == nil, model.projects.isEmpty,
              !window.isKeyWindow, !window.isMainWindow,
              chat.messages.isEmpty, chat.pendingResend == nil, chat.pendingDraft == nil,
              chat.pendingImages.isEmpty, chat.restoredUnsent.isEmpty else {
            throw Invalid.admission("INSTRUMENT_INVALID_SETUP_PRESENTATION: isolated owner admission failed")
        }
        let generation = chat.generation
        let owner = chat.contextOwnerID
        guard wait(until: phaseDeadline(), host: host, predicate: {
            guard !chat.busy,
                  let baseline = completedInitialHintJournal(journal, project: project, provider: provider) else { return false }
            journalBaseline = baseline
            return true
        }) else {
            throw Invalid.admission("INSTRUMENT_INVALID_SETUP_PRESENTATION: initial nil-CLI hint terminal journal did not settle")
        }
        let completedJournal = try XCTUnwrap(journalBaseline)
        let buttons = descendants(host).compactMap { $0 as? NSButton }.filter {
            ($0.accessibilityLabel()?.hasPrefix("Agent, ") ?? false) && $0.target is DeferredMenu.Coordinator
        }
        guard buttons.count == 1, let button = buttons.first,
              let coordinator = button.target as? DeferredMenu.Coordinator else {
            throw Invalid.admission("INSTRUMENT_INVALID_SETUP_PRESENTATION: exactly one actual merged menu required")
        }
        if captureRequested {
            let buttonFrame = window.convertToScreen(button.convert(button.bounds, to: nil))
            let hostFrame = window.convertToScreen(host.convert(host.bounds, to: nil))
            guard let visible = captureVisibleFrame, button.window === window, button.isEnabled,
                  !button.isHiddenOrHasHiddenAncestor, validFrame(buttonFrame, inside: hostFrame),
                  validFrame(buttonFrame, inside: visible) else {
                throw Invalid.admission("INSTRUMENT_INVALID_SETUP_CAPTURE: actual menu control is not reachable in owned window")
            }
        }
        let menu = coordinator.makePrimaryMenu()
        guard let section = menu.items.firstIndex(where: { $0.isSectionHeader && $0.title == "Profile" }) else {
            throw Invalid.admission("INSTRUMENT_INVALID_SETUP_PRESENTATION: Profile section missing")
        }
        let entries = menu.items.dropFirst(section + 1).prefix { !$0.isSectionHeader }
            .filter { $0.title == "Account & sign-in…" }
        guard entries.count == 1, let row = entries.first, row.isEnabled, row.submenu == nil,
              let action = row.action, let target = row.target,
              NSApp.sendAction(action, to: target, from: row) else {
            throw Invalid.admission("INSTRUMENT_INVALID_SETUP_PRESENTATION: actual direct menu action unavailable")
        }
        // sendAction's Bool is not delivery proof: the actual sheet/title is.
        let expectedTitle = "Set up \(ChatAgentPrefs.label(provider))"
        guard try wait(until: phaseDeadline(), host: host, predicate: {
            guard let sheet = window.attachedSheet, sheet.isVisible, let content = sheet.contentView else { return false }
            return try nodes(content).contains { node in
                ["accessibilityValue", "accessibilityLabel", "accessibilityTitle"].contains { text(node, $0) == expectedTitle }
            }
        }), let sheet = window.attachedSheet, let content = sheet.contentView else {
            throw Invalid.admission("INSTRUMENT_INVALID_SETUP_PRESENTATION: real attached setup sheet/title not delivered")
        }
        XCTAssertFalse(chat.isRunning)
        XCTAssertFalse(chat.connected)
        XCTAssertEqual(chat.generation, generation)
        XCTAssertEqual(chat.contextOwnerID, owner)
        XCTAssertTrue(chat.messages.isEmpty)
        XCTAssertNil(chat.pendingResend)
        XCTAssertNil(chat.pendingDraft)
        XCTAssertTrue(chat.pendingImages.isEmpty)
        XCTAssertTrue(chat.restoredUnsent.isEmpty)
        XCTAssertEqual(ChatDraftPrefs.draft(for: project), draft)
        XCTAssertEqual(terminalKeys.map { TerminalRegistry.shared.ids(for: $0) }, terminalsBefore)
        InteractionEventJournal.flushForTesting()
        XCTAssertEqual(try? Data(contentsOf: journal), completedJournal,
                       "Opening setup must not add journal evidence after the completed initial hint")
        if captureRequested {
            guard let visible = captureVisibleFrame, let directory = captureDirectory,
                  sheet.sheetParent === window, sheet.isVisible,
                  !window.isKeyWindow, !window.isMainWindow, NSApp.isActive == activeBefore,
                  validFrame(window.frame, inside: visible), validFrame(sheet.frame, inside: visible) else {
                throw Invalid.admission("INSTRUMENT_INVALID_SETUP_CAPTURE: exact on-screen parent/sheet ownership required")
            }
            content.layoutSubtreeIfNeeded()
            sheet.display()
            let captured = try WindowSelfCapture.captureLatest(window: sheet, supportDirectory: directory)
            guard WindowSelfCapture.completenessFloor == 0.80,
                  captured.opaqueFraction >= WindowSelfCapture.completenessFloor else {
                throw Invalid.admission("INSTRUMENT_INVALID_SETUP_CAPTURE: original completeness floor not met")
            }
            let png = try Data(contentsOf: captured.url)
            let bitmap = try XCTUnwrap(NSBitmapImageRep(data: png))
            guard bitmap.pixelsWide > 1, bitmap.pixelsHigh > 1 else {
                throw Invalid.admission("INSTRUMENT_INVALID_SETUP_CAPTURE: drawable PNG required")
            }
            func rect(_ value: NSRect) -> [Double] {
                [Double(value.minX), Double(value.minY), Double(value.width), Double(value.height)]
            }
            captureReceipt = [
                "scope": "actual Profile-menu assembled setup sheet; Settings button not exercised; not whole LiveSnapshot",
                "capture_source": captured.source.description, "opaque_fraction": captured.opaqueFraction,
                "required_floor": WindowSelfCapture.completenessFloor,
                "png_sha256": SHA256.hash(data: png).map { String(format: "%02x", $0) }.joined(),
                "png_pixels": [bitmap.pixelsWide, bitmap.pixelsHigh],
                "parent_frame": rect(window.frame), "sheet_frame": rect(sheet.frame), "screen_visible_frame": rect(visible),
                "actual_profile_menu_action_delivered": true, "exact_attached_sheet_title": true,
                "expected_target_profile": "default",
                "profile_rendering_review": "required_from_original_png", "parent_nonkey_nonmain": true,
                "no_app_activation_at_capture": NSApp.isActive == activeBefore,
                "limitation": "Bounded nil-CLI synthetic state; no Settings-button action, provider readiness, global transient-process or system-temp claim"
            ]
            print("SETUP_ACTUAL_SHEET_CAPTURED source=\(captured.source.description) opaque=\(captured.opaqueFraction)")
            // Original PNG review must verify the expected Profile separately.
            // This observation does not grant Done/state or pixel acceptance.
            var observation = try XCTUnwrap(captureReceipt)
            observation["event_acceptance"] = "NOT_GRANTED_PENDING_DONE_AND_ORIGINAL_PIXEL_REVIEW"
            let observationURL = directory.appendingPathComponent("CAPTURE_OBSERVATION.json")
            try JSONSerialization.data(withJSONObject: observation, options: [.sortedKeys, .prettyPrinted])
                .write(to: observationURL, options: .atomic)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: observationURL.path)

        }
        let done = try nodes(content).filter { text($0, "accessibilityIdentifier") == "agent.setup.done" }
        guard done.count == 1, let control = done.first,
              control.responds(to: NSSelectorFromString("accessibilityPerformPress")) else {
            throw Invalid.admission("INSTRUMENT_INVALID_SETUP_PRESENTATION: actual Done control unavailable")
        }
        let accessible = control as? any NSAccessibilityProtocol
        let isEnabled: Bool
        if let accessible { isEnabled = accessible.isAccessibilityEnabled() }
        else { isEnabled = (control as AnyObject).isAccessibilityEnabled?() ?? false }
        guard isEnabled else {
            throw Invalid.admission("INSTRUMENT_INVALID_SETUP_PRESENTATION: actual Done control is disabled")
        }
        if captureRequested {
            let doneFrame: NSRect?
            if let view = control as? NSView {
                guard view.window === sheet, !view.isHiddenOrHasHiddenAncestor else {
                    throw Invalid.admission("INSTRUMENT_INVALID_SETUP_CAPTURE: actual Done view is not owned by the sheet")
                }
                doneFrame = sheet.convertToScreen(view.convert(view.bounds, to: nil))
            }
            else if let accessible { doneFrame = accessible.accessibilityFrame() }
            else { doneFrame = (control as AnyObject).accessibilityFrame?() }
            let sheetBounds = sheet.convertToScreen(content.convert(content.bounds, to: nil))
            guard let visible = captureVisibleFrame, let doneFrame,
                  sheet.sheetParent === window, sheet.isVisible,
                  validFrame(doneFrame, inside: sheetBounds), validFrame(doneFrame, inside: visible) else {
                throw Invalid.admission("INSTRUMENT_INVALID_SETUP_CAPTURE: actual Done control is outside the owned sheet")
            }
        }
        // SwiftUI AXNodes need not declare the accessibility protocol. Scalar
        // Bool methods use typed dispatch; only actual dismissal proves delivery.
        if let accessible { _ = accessible.accessibilityPerformPress() }
        else { _ = (control as AnyObject).accessibilityPerformPress?() }
        guard wait(until: phaseDeadline(), host: host, predicate: { window.attachedSheet == nil }) else {
            throw Invalid.admission("INSTRUMENT_INVALID_SETUP_PRESENTATION: actual Done action did not dismiss")
        }
        XCTAssertFalse(chat.isRunning)
        XCTAssertFalse(chat.connected)
        XCTAssertEqual(chat.generation, generation)
        XCTAssertEqual(chat.contextOwnerID, owner)
        XCTAssertTrue(chat.messages.isEmpty)
        XCTAssertNil(chat.pendingResend)
        XCTAssertNil(chat.pendingDraft)
        XCTAssertTrue(chat.pendingImages.isEmpty)
        XCTAssertTrue(chat.restoredUnsent.isEmpty)
        XCTAssertEqual(ChatDraftPrefs.draft(for: project), draft)
        XCTAssertTrue(descendants(host).compactMap { $0 as? NSTextView }.contains { $0.string == draft })
        XCTAssertEqual(terminalKeys.map { TerminalRegistry.shared.ids(for: $0) }, terminalsBefore)
        XCTAssertNil(model.commandemPath)
        XCTAssertTrue(model.projects.isEmpty)
        InteractionEventJournal.flushForTesting()
        XCTAssertEqual(try? Data(contentsOf: journal), completedJournal,
                       "Dismissing setup must not add journal evidence after the completed initial hint")
        if captureRequested {
            guard let directory = captureDirectory, var receipt = captureReceipt,
                  !window.isKeyWindow, !window.isMainWindow, NSApp.isActive == activeBefore,
                  window.attachedSheet == nil, !sheet.isVisible else {
                throw Invalid.admission("INSTRUMENT_INVALID_SETUP_CAPTURE: actual Done/activation capture closure failed")
            }
            receipt["actual_done_dismissed"] = true
            receipt["draft_preserved_after_done"] = ChatDraftPrefs.draft(for: project) == draft
                && descendants(host).compactMap { $0 as? NSTextView }.contains { $0.string == draft }
            receipt["journal_preserved_after_done"] = (try? Data(contentsOf: journal)) == completedJournal
            receipt["terminal_ids_preserved_after_done"] = terminalKeys.map { TerminalRegistry.shared.ids(for: $0) } == terminalsBefore
            receipt["chat_state_preserved_after_done"] = !chat.isRunning && !chat.connected
                && chat.generation == generation && chat.contextOwnerID == owner && chat.messages.isEmpty
                && chat.pendingResend == nil && chat.pendingDraft == nil && chat.pendingImages.isEmpty && chat.restoredUnsent.isEmpty
            receipt["nil_cli_empty_projects_after_done"] = model.commandemPath == nil && model.projects.isEmpty
            receipt["no_app_activation_after_done"] = NSApp.isActive == activeBefore
            let destination = directory.appendingPathComponent("RESULT.json")
            try JSONSerialization.data(withJSONObject: receipt, options: [.sortedKeys, .prettyPrinted])
                .write(to: destination, options: .atomic)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: destination.path)
            print("SETUP_ACTUAL_SHEET_DONE captured=true actual_done=true")
        }
    }
}
