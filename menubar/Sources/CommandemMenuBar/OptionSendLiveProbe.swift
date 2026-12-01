import AppKit
import SwiftUI

/// Real-window verification of the options-multi "Use N selected" click path
/// (owner report 2026-10-13: tapping "Use N selected" renders fine, ticking a
/// box checks it, but the composer never receives the checked option's text).
///
/// WHY THIS EXISTS, NOT JUST A HEADLESS UNIT TEST: a synthetic-click
/// `swift test` harness (OptionSendRealClickProbeTests) reproduced a RED on
/// "Use N selected" -- but its OWN CALIBRATION check (clicking the checkbox
/// marker, which the owner confirms physically works) ALSO failed to fire
/// under the identical technique (NSWindow.sendEvent in a headless,
/// non-active, non-key `swift test` process). A link the owner confirms
/// works failing too means that RED is not trustworthy evidence of a real
/// app bug -- it is equally explained by the synthetic-event technique never
/// engaging AppKit's real link-click dispatch at all in that environment.
///
/// This harness instead drives the REAL assembled window: same isolated-
/// throwaway-bundle doctrine as ChatTabClickLiveProbe / verify-tab-click.sh
/// (own support dir, defaults domain, bundle id -- never the shared, actively
/// used `/Applications/Commandem.app`), a REAL `CommandemChat` holding a REAL
/// options-multi message rendered through `AppKitTranscriptView` (the owner's
/// actual `commandem.appkitChat=1` renderer), and REAL `NSEvent` clicks via
/// `window.sendEvent` at the live-laid-out link rects -- the same `press`
/// technique ChatTabClickLiveProbe already proved reliable in a REAL,
/// on-screen, activated window (unlike the headless test host).
///
/// CALIBRATES FIRST, same discipline as the owner's own instruction: clicks
/// the checkbox marker (known-working) before trusting any verdict on "Use N
/// selected". If checkbox calibration fails even here, this reports BLOCKED
/// rather than asserting a fix is needed -- an unconvicted RED must not ship.
@MainActor
enum OptionSendLiveProbe {
    nonisolated static let enabled: Bool = {
        let env = ProcessInfo.processInfo.environment
        return LiveSnapshot.enabled && LiveSoak.enabled
            && env["COMMANDEM_OPTIONSEND_ONLY"] == "1"
            && !(env["COMMANDEM_SUPPORT_DIR"] ?? "").isEmpty
    }()

    static let projectName = "OptionSend Probe"

    private struct Verdict: Codable {
        let schema = "commandem.optionsend-verification/1"
        var status: String
        var detail: String
        var checkboxCalibrationPassed: Bool
        var optionsendFired: Bool
        var composerDraft: String
    }

    private enum Failure: Error {
        case blocked(String)
        case failed(String)
        var detail: String {
            switch self {
            case .blocked(let m), .failed(let m): return m
            }
        }
        var status: String {
            switch self {
            case .blocked: return "BLOCKED"
            case .failed: return "FAIL"
            }
        }
    }

    static func run(model: CommandemModel) async {
        guard enabled, let directory = LiveSnapshot.dir else { return }
        let output = URL(fileURLWithPath: directory, isDirectory: true)
        var checkboxOK = false
        var sendFired = false
        var draftOut = ""
        do {
            try FileManager.default.createDirectory(at: output, withIntermediateDirectories: true)
            seedProject(model: model)
            model.navigate(to: projectName)
            await settle(0.5)

            let chat = ChatRegistry.shared.chat(for: projectName)
            chat.messages.append(CommandemChat.ChatMessage(
                role: "assistant", text: "Pick:\n\n```options-multi\nAlpha\nBeta\n```\n"))
            // FOLLOWED-BY-TEXT reproduction (owner report 2026-10-15): more
            // messages arrived BELOW the options block before the owner
            // interacted with it. Seed one now (before the window even
            // loads) so the options message is never the newest message.
            chat.messages.append(CommandemChat.ChatMessage(
                role: "assistant", text: "A later message after the options block."))
            await settle(1.0)

            guard let window = mainWindow() else { throw Failure.blocked("No fixture document window.") }
            window.requestFocus(.makeKeyAndOrderFront, because: "option-send-probe")
            NSApp.requestActivation(because: "option-send-probe")
            await settle(0.5)
            capture("optionsend-00-loaded")

            let tv = try transcriptTextView(window)
            guard let lm = tv.layoutManager, let tc = tv.textContainer else {
                throw Failure.blocked("The real transcript view has no layout manager/container.")
            }

            // CALIBRATION: click the checkbox marker first (owner-confirmed
            // working in the field). If THIS fails under the real window
            // too, the harness itself is untrustworthy -- report BLOCKED,
            // never a FAIL, so a bad harness can't masquerade as a real bug.
            guard let storage1 = tv.textStorage, let toggle = firstLink(host: "optiontoggle", in: storage1) else {
                throw Failure.blocked("No optiontoggle link rendered in the real transcript.")
            }
            let toggleID = Int(toggle.url.pathComponents.filter { $0 != "/" }.first ?? "") ?? -1
            try click(at: toggle.range, lm: lm, tc: tc, tv: tv, window: window)
            await settle(0.4)
            checkboxOK = TranscriptDoc.optionIsChecked(toggleID)
            capture("optionsend-01-checkbox-\(checkboxOK ? "checked" : "unchecked")")
            guard checkboxOK else {
                throw Failure.blocked("Checkbox calibration failed under the REAL window too "
                    + "(optionIsChecked=\(checkboxOK) after a real click on its marker) -- the "
                    + "harness cannot be trusted to deliver a verdict on optionsend.")
            }

            // A MORE message lands WHILE the owner is mid-interaction (the
            // subagent-flood amplifier from bug 2): this appends AFTER the
            // checkbox was ticked but BEFORE "Use N selected" is pressed --
            // the exact window the owner's report describes.
            chat.messages.append(CommandemChat.ChatMessage(
                role: "assistant", text: "Yet another message, arriving mid-interaction."))
            await settle(0.4)

            // Re-locate "Use N selected" in the REBUILT document (checking
            // the box triggers a Coordinator rebuild of the text storage).
            guard let storage2 = tv.textStorage, let send = firstLink(host: "optionsend", in: storage2) else {
                throw Failure.blocked("No optionsend link rendered after checking the box.")
            }
            // DIAGNOSTIC: log the exact geometry this click will use, and an
            // INDEPENDENT hit-test (same glyph-index basis AppKit's own link
            // dispatch uses) at that exact point, so a geometry mismatch
            // between "where we computed the click" and "what's really there
            // right now" is directly visible instead of inferred.
            do {
                let glyphs = lm.glyphRange(forCharacterRange: send.range, actualCharacterRange: nil)
                let rect = lm.boundingRect(forGlyphRange: glyphs, in: tc)
                let pointInView = NSPoint(x: rect.midX + tv.textContainerOrigin.x,
                                          y: rect.midY + tv.textContainerOrigin.y)
                let windowPoint = tv.convert(pointInView, to: nil)
                // glyphIndex(for:in:) wants TEXT CONTAINER coordinates (no
                // textContainerOrigin inset), unlike pointInView above.
                var frac: CGFloat = 0
                let hitGlyph = lm.glyphIndex(for: NSPoint(x: rect.midX, y: rect.midY), in: tc,
                                             fractionOfDistanceThroughGlyph: &frac)
                let hitChar = lm.characterIndexForGlyph(at: hitGlyph)
                let linkAtHit = (hitChar >= 0 && hitChar < storage2.length)
                    ? storage2.attribute(.link, at: hitChar, effectiveRange: nil) as? URL : nil
                let hitView = window.contentView?.hitTest(windowPoint)
                log("DIAG send.range=\(send.range) rect=\(rect) tvFrame=\(tv.frame) "
                    + "scrollY=\(try? transcriptScrollY(window)) pointInView=\(pointInView) "
                    + "windowPoint=\(windowPoint) hitChar=\(hitChar) linkAtHit=\(String(describing: linkAtHit)) "
                    + "firstResponder=\(String(describing: window.firstResponder)) "
                    + "isKey=\(window.isKeyWindow) isAppActive=\(NSApp.isActive) "
                    + "hitTestView=\(String(describing: hitView)) hitTestIsTV=\(hitView === tv)")
            }
            try click(at: send.range, lm: lm, tc: tc, tv: tv, window: window)
            await settle(0.4)
            capture("optionsend-02-after-send-click")

            draftOut = try composerText(window)
            sendFired = !draftOut.isEmpty

            let verdict = Verdict(
                status: sendFired ? "PASS" : "FAIL",
                detail: sendFired
                    ? "A real NSEvent click on 'Use N selected', in the real assembled window's "
                      + "AppKitTranscriptView, loaded the checked option's text into the composer."
                    : "A real NSEvent click on 'Use N selected' did NOT load the composer, even "
                      + "though the SAME-mechanism calibration click on the checkbox DID check it. "
                      + "This isolates the gap to something specific to optionsend/the trailer line, "
                      + "not the click-delivery mechanism in general.",
                checkboxCalibrationPassed: checkboxOK, optionsendFired: sendFired, composerDraft: draftOut)
            try write(verdict, to: output.appendingPathComponent("optionsend-verification.json"))
            log("\(verdict.status); draft=\(draftOut.isEmpty ? "<empty>" : draftOut); evidence: \(output.path)")
            exit(sendFired ? 0 : 1)
        } catch {
            let failure = error as? Failure ?? .blocked("Harness error: \(error.localizedDescription)")
            try? write(Verdict(status: failure.status, detail: failure.detail,
                checkboxCalibrationPassed: checkboxOK, optionsendFired: sendFired, composerDraft: draftOut),
                to: output.appendingPathComponent("optionsend-verification.json"))
            log("\(failure.status): \(failure.detail); evidence: \(output.path)")
            exit(failure.status == "BLOCKED" ? 2 : 1)
        }
    }

    private static func seedProject(model: CommandemModel) {
        guard let support = ProcessInfo.processInfo.environment["COMMANDEM_SUPPORT_DIR"] else { return }
        LiveSoak.claimOptionSendFixtureProjects()
        let dir = URL(fileURLWithPath: support, isDirectory: true)
            .appendingPathComponent("optionsend-fixture", isDirectory: true)
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        try? "name = \"\(projectName)\"\n".write(
            to: dir.appendingPathComponent("commandem.toml"), atomically: true, encoding: .utf8)
        let projects: [[String: Any]] = [[
            "name": projectName, "working_dir": dir.path, "bucket": "active", "check_ok": true,
        ]]
        guard let data = try? JSONSerialization.data(withJSONObject: projects),
              let decoded = try? JSONDecoder().decode([CommandemProject].self, from: data) else { return }
        model.commandemPath = "/usr/bin/false"
        model.projects = decoded
    }

    private static func firstLink(host: String, in storage: NSTextStorage) -> (url: URL, range: NSRange)? {
        var found: (URL, NSRange)?
        storage.enumerateAttribute(.link, in: NSRange(location: 0, length: storage.length)) { v, r, stop in
            if let u = v as? URL, u.host == host { found = (u, r); stop.pointee = true }
        }
        return found
    }

    /// Finds `AppKitTranscriptView`'s live document view by walking the real
    /// window's hierarchy -- it does not register with AutoScrollLiveProbe's
    /// reader-document table (only TranscriptDocView, the other renderer,
    /// does), so this is its own narrow, type-checked search.
    private static func transcriptTextView(_ window: NSWindow) throws -> NSTextView {
        func visit(_ view: NSView) -> [HoverTextView] {
            if let tv = view as? HoverTextView { return [tv] }
            return view.subviews.flatMap(visit)
        }
        guard let root = window.contentView, let tv = visit(root).first else {
            throw Failure.blocked("No HoverTextView (AppKitTranscriptView's document view) "
                + "found in the real window -- commandem.appkitChat may not be armed for this "
                + "isolated bundle's defaults domain.")
        }
        return tv
    }

    /// Finds the composer's real `ComposerTextView` (NSTextView-backed, not
    /// SwiftUI @State) and reads its string directly -- an in-process view
    /// walk, not Accessibility, so it needs no TCC permission for the
    /// throwaway bundle id this harness launches under.
    private static func composerText(_ window: NSWindow) throws -> String {
        func visit(_ view: NSView) -> [ComposerTextView] {
            if let tv = view as? ComposerTextView { return [tv] }
            return view.subviews.flatMap(visit)
        }
        guard let root = window.contentView, let tv = visit(root).first else {
            throw Failure.blocked("No ComposerTextView found in the real window.")
        }
        return tv.string
    }

    private static func click(at range: NSRange, lm: NSLayoutManager, tc: NSTextContainer,
                              tv: NSTextView, window: NSWindow) throws {
        let glyphs = lm.glyphRange(forCharacterRange: range, actualCharacterRange: nil)
        let rect = lm.boundingRect(forGlyphRange: glyphs, in: tc)
        let pointInView = NSPoint(x: rect.midX + tv.textContainerOrigin.x,
                                  y: rect.midY + tv.textContainerOrigin.y)
        let point = tv.convert(pointInView, to: nil)
        let timestamp = ProcessInfo.processInfo.systemUptime
        func event(_ type: NSEvent.EventType) throws -> NSEvent {
            guard let e = NSEvent.mouseEvent(with: type, location: point, modifierFlags: [],
                timestamp: timestamp + (type == .leftMouseUp ? 0.01 : 0),
                windowNumber: window.windowNumber, context: nil, eventNumber: 1,
                clickCount: 1, pressure: type == .leftMouseDown ? 1 : 0)
            else { throw Failure.blocked("Could not construct the real click events.") }
            return e
        }
        let up = try event(.leftMouseUp)
        // Queued in THIS process only -- no CGEvent, no desktop input.
        NSApplication.shared.postEvent(up, atStart: true)
        window.sendEvent(try event(.leftMouseDown))
        if let pending = NSApplication.shared.nextEvent(matching: .leftMouseUp,
                until: Date(), inMode: .eventTracking, dequeue: true) {
            window.sendEvent(pending)
        }
    }

    /// DIAGNOSTIC-only: the scroll view's current documentVisibleRect origin,
    /// so a scroll-position shift between the checkbox rebuild and the
    /// optionsend click is directly visible in the trace rather than inferred.
    private static func transcriptScrollY(_ window: NSWindow) throws -> CGFloat {
        func visit(_ view: NSView) -> [NSScrollView] {
            (view as? NSScrollView).map { [$0] } ?? view.subviews.flatMap(visit)
        }
        guard let root = window.contentView,
              let scroll = visit(root).first(where: { $0.documentView is HoverTextView })
        else { throw Failure.blocked("No transcript NSScrollView found.") }
        return scroll.contentView.bounds.origin.y
    }

    private static func mainWindow() -> NSWindow? {
        NSApp.windows.first { $0.isVisible && !($0 is NSPanel)
            && ($0.contentView?.bounds.width ?? 0) > 500
            && ($0.contentView?.bounds.height ?? 0) > 300 }
    }

    /// Best-effort visual evidence only -- the PASS/FAIL verdict is decided
    /// from the real ComposerTextView string, never from pixels.
    private static func capture(_ name: String) { LiveSnapshot.capture(name) }

    private static func write<T: Encodable>(_ value: T, to path: URL) throws {
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
        try encoder.encode(value).write(to: path, options: .atomic)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: path.path)
    }

    private static func settle(_ seconds: Double) async {
        try? await Task.sleep(nanoseconds: UInt64(seconds * 1_000_000_000))
    }

    private static func log(_ message: String) {
        FileHandle.standardError.write(Data("commandem-optionsend: \(message)\n".utf8))
    }
}
