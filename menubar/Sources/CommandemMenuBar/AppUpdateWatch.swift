import AppKit
import CommandemRelaunch
import Foundation
import Observation

/// Commandem's binding to the repository-owned, independent relaunch helper.
///
/// This binding retains the behaviors pinned by Commandem's incident tests: read the
/// bundle by PATH so an atomic install swap is visible, never let an install
/// force-restart a running app, and surface the result PERSISTENTLY because a
/// transient notification is exactly what went unnoticed for nine hours.
///
/// This file keeps only what is commandem-specific: the app name in logs and
/// the snapshot-harness env vars that must suppress the nag.
enum AppUpdateWatch {
    private static var config: CommandemRelaunch.Config {
        .init(interval: 30,
              suppressWhenEnvSet: ["COMMANDEM_SNAPSHOT", "POLARIS_SNAPSHOT",
                                   "COMMANDEM_LIVE_SNAPSHOT", "POLARIS_LIVE_SNAPSHOT"])
    }

    /// A packaged build lets Sparkle own install-and-relaunch. While Sparkle is
    /// installing, the bundle on disk changes under this process; that is the
    /// update in progress, not a developer rebuild, so the "Relaunch to update"
    /// banner must not announce it a second time.
    static func shouldSurfaceBundleChange(sparkleInstalling: Bool) -> Bool { !sparkleInstalling }

    /// Fires at most once per process, on the main actor.
    @MainActor
    static func start(onStale: @escaping @MainActor () -> Void) {
        // Packaged builds only (the controller is inert without both Sparkle
        // keys): start Sparkle once, here, at app launch and never from a view.
        // Its own consent prompt decides whether automatic checks ever run.
        UpdaterController.shared.relaunchGuard = AppUpdateRelaunchGuard.shared
        if UpdaterController.shared.start() == false,
           let why = UpdaterController.shared.configuration.diagnostic {
            note("updater not started: \(why)")
        }
        // Breadcrumb to a readable file. The user reported "there is no update
        // option" while running an 84-minute-stale build, and the detection
        // logic verifies CORRECT in isolation -- so the failure is somewhere
        // between the poll firing and the menu showing it, and reading the
        // code did not settle which. NSLog does not reach a launched app's
        // stderr, so this writes where it can actually be read.
        note("watch armed (launch=\(ISO8601DateFormatter().string(from: Date())))")
        CommandemRelaunch.watch(config) { info in
            note("STALE detected: installed=\(ISO8601DateFormatter().string(from: info.installedAt)) " +
                 "launched=\(ISO8601DateFormatter().string(from: info.launchedAt))")
            guard shouldSurfaceBundleChange(sparkleInstalling: UpdaterController.shared.installInProgress) else {
                note("STALE ignored: Sparkle is installing an update")
                return
            }
            onStale()
            note("onStale delivered -- model.updateAvailable should now be true")
        }
    }

    /// Append one line to <support>/update_watch.log (size-capped by rewrite).
    static func note(_ msg: String) {
        writeNote(msg, to: noteLogURL())
    }

    /// The log's location. Under XCTest with no explicit support override it is a private temp file, never the
    /// owner's real support directory (relaunch tests once appended 101 "refused or failed" lines to the real
    /// log, which then read as a real relaunch failure).
    static func noteLogURL(environment: [String: String] = ProcessInfo.processInfo.environment,
                           underTests: Bool = NSClassFromString("XCTestCase") != nil,
                           realSupport: URL = CommandemSupportDir.resolved) -> URL {
        let overrides = ["COMMANDEM_SUPPORT_DIR", "COMMANDEM_HOME", "POLARIS_SUPPORT_DIR", "POLARIS_HOME"]
        let explicit = overrides.contains { !(environment[$0]?.trimmingCharacters(in: .whitespaces).isEmpty ?? true) }
        if underTests, !explicit {
            let dir = FileManager.default.temporaryDirectory
                .appendingPathComponent("commandem-update-watch-test-\(getpid())", isDirectory: true)
            try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            return dir.appendingPathComponent("update_watch.log")
        }
        return (explicit ? CommandemSupportDir.resolve(environment: environment) : realSupport)
            .appendingPathComponent("update_watch.log")
    }

    static func writeNote(_ msg: String, to url: URL) {
        let path = url.path
        let line = "\(ISO8601DateFormatter().string(from: Date()))  \(msg)\n"
        if let h = FileHandle(forWritingAtPath: path) {
            h.seekToEndOfFile(); h.write(Data(line.utf8)); try? h.close()
        } else {
            try? line.write(toFile: path, atomically: false, encoding: .utf8)
        }
    }

    /// Quits and reopens the installed bundle -- after the graceful chat pause.
    ///
    /// Keep the graceful pause FIRST. The independent helper additionally waits
    /// for this PID to exit (bounded, no forced kill), instead of guessing that
    /// a one-second sleep is enough for the termination delegate.
    ///
    /// The wait used to be silent: with a chat mid-turn the first press sat
    /// out the full 8s quit bound showing nothing, and a second press
    /// "worked" only because the first had already emptied the chat registry
    /// (owner, 2026-10-08: "sometimes i need to press relaunch twice").
    /// Now the wait is capped at `relaunchWaitSeconds`, `RelaunchProgress`
    /// names it in the banner and menu, and a second press means "now".
    ///
    /// MECHANISM (2026-10-15, owner force-quit after three Relaunch presses
    /// did nothing for ~16 minutes): when a chat was still BUSY, this
    /// completion fires from `pauseForQuit`'s bounded-wait `DispatchWorkItem`
    /// -- i.e. from INSIDE a currently-executing GCD main-queue callback
    /// (`_dispatch_main_queue_drain` on the stack of the resulting hang
    /// sample). Calling `CommandemRelaunch.relaunch()` (which calls
    /// `NSApplication.terminate(nil)`) synchronously from there is a
    /// deadlock: `terminate(nil)` blocks in a nested run loop once the
    /// delegate replies `.terminateLater`, and libdispatch's main-queue
    /// drain is NOT re-entrant, so `applicationShouldTerminate`'s own later
    /// `DispatchQueue.main.async` reply can never run while nested inside
    /// this same GCD frame -- the app parks in `mach_msg` forever (further
    /// presses are accepted as events but can't make progress either).
    /// Hopping through a `RunLoop.main.perform` block first breaks out of
    /// the GCD frame before `terminate()` is ever called, so the nested
    /// loop AppKit spins afterward is never itself nested inside a GCD
    /// drain. See MainQueueReentrancyTests (menubar/RelaunchSupport) for the
    /// isolated proof.
    #if DEBUG
    @MainActor static var guardEffectsForTesting: RelaunchGuardEffects?
    @MainActor static func resetGuardForTesting() {
        AppRelaunchWorkAdmission.resetForTesting()
        relaunchAdmissionGranted = false
    }
    #endif
    @MainActor private static var relaunchAdmissionGranted = false
    @MainActor static var relaunchGuardEffects: RelaunchGuardEffects {
        #if DEBUG
        if let effects = guardEffectsForTesting { return effects }
        #endif
        return .init(descendants: { await sampleRelaunchWork(pids: $0) },
                     confirm: { chats, done in
                         presentRelaunchConfirmation(chats: chats, completion: done)
                     },
                     launch: { CommandemRelaunch.relaunch(notify: note) },
                     log: { note($0); ChatTrace.note($0) },
                     refuse: { presentRelaunchRefusal(reason: $0) },
                     preflight: { RelaunchPreflight.production() },
                     failed: { failure, stopped, retry in presentRelaunchFailure(failure, chatsStopped: stopped, retry: retry) },
                     restartChats: { LiveChatRelaunchRecovery.active?.recoverAfterFailedRelaunch() })
    }
    /// Compare each exact chat/process owner's recorded idle cohort with a
    /// fresh native identity tree. Missing or changed evidence remains unknown.
    @MainActor static func sampleRelaunchWork(pids: [Int32]) async -> [Int32: Int] {
        guard !Task.isCancelled else { return [:] }
        let requested = Set(pids.filter { $0 > 1 })
        let owners = ChatRegistry.shared.relaunchGuardChats().compactMap { chat -> (Int32, RelaunchGuardChat)? in
            guard let pid = chat.pid, requested.contains(pid) else { return nil }
            return (pid, chat)
        }
        let grouped = Dictionary(grouping: owners, by: { $0.0 })
        var receipts: [(pid: Int32, chat: RelaunchGuardChat, baseline: RelaunchIdleBaseline.Baseline)] = []
        for (pid, entries) in grouped {
            // A shared PID with multiple owners cannot pick one owner's cohort.
            guard entries.count == 1, let chat = entries.first?.1,
                  let baseline = RelaunchChatInventory.idleBaseline(chatID: chat.id) else { continue }
            receipts.append((pid, chat, baseline))
        }
        guard !receipts.isEmpty else { return [:] }
        let observations = await RelaunchProcessCensus.observations(of: receipts.map(\.pid))
        guard !Task.isCancelled else { return [:] }
        let current = ChatRegistry.shared.relaunchGuardChats().compactMap { chat -> (Int32, RelaunchGuardChat)? in
            guard let pid = chat.pid, requested.contains(pid) else { return nil }
            return (pid, chat)
        }
        let currentByPID = Dictionary(grouping: current, by: { $0.0 })
        var result: [Int32: Int] = [:]
        for receipt in receipts {
            guard let owners = currentByPID[receipt.pid], owners.count == 1,
                  owners.first?.1 == receipt.chat,
                  RelaunchChatInventory.idleBaseline(chatID: receipt.chat.id) == receipt.baseline,
                  let count = RelaunchIdleBaseline.workCount(baseline: receipt.baseline,
                      current: observations[receipt.pid]) else { continue }
            result[receipt.pid] = count
        }
        return result
    }
    @MainActor private static var retainedRelaunchConfirmation: NSAlert?
    @MainActor private static var confirmationCompletion: (@MainActor (Bool) -> Void)?
    @MainActor private static var retainedRelaunchRefusal: NSAlert?
    @MainActor private static var runningRelaunchModal: NSAlert?
    #if DEBUG
    // Explicit owned test parent only; the alert and presenter remain real.
    @MainActor static var relaunchPresentationParentForTesting: NSWindow?
    @MainActor static var activeRelaunchConfirmationForTesting: NSAlert? { retainedRelaunchConfirmation }
    @MainActor static var activeRelaunchRefusalForTesting: NSAlert? { retainedRelaunchRefusal }
    #endif

    /// Keep a real onscreen decision open while its reader is deciding. An
    /// offscreen/hidden lost completion remains eligible for the watchdog.
    @MainActor static var isRelaunchConfirmationPresented: Bool {
        guard let window = retainedRelaunchConfirmation?.window, window.isVisible,
              window.sheetParent?.isMiniaturized != true else { return false }
        return NSScreen.screens.contains { $0.frame.intersects(window.frame) }
    }

    /// Reveal only our already-presented alert; do not activate the app, change
    /// its key/main window, or prematurely show a queued modal session.
    @MainActor @discardableResult static func bringRelaunchConfirmationForward() -> Bool {
        guard let alert = retainedRelaunchConfirmation, alert.window.isVisible,
              alert.window.sheetParent != nil ||
                (runningRelaunchModal === alert && NSApp.modalWindow === alert.window) else { return false }
        alert.window.sheetParent?.requestFocus(.orderFront, because: "raise-relaunch-dialog")
        alert.window.requestFocus(.orderFront, because: "raise-relaunch-dialog")
        return true
    }

    @MainActor static func presentRelaunchConfirmation(chats: [RelaunchGuardChat],
                                                      parent: NSWindow? = nil,
                                                      completion: @escaping @MainActor (Bool) -> Void) {
        guard retainedRelaunchConfirmation == nil else { completion(false); return }
        #if DEBUG
        let presentationParent = parent ?? relaunchPresentationParentForTesting
        #else
        let presentationParent = parent
        #endif
        let alert = relaunchConfirmationAlert(chats: chats)
        retainedRelaunchConfirmation = alert
        confirmationCompletion = completion
        showRelaunchAlert(alert, parent: presentationParent) { response in
            finishRelaunchConfirmation(alert, accepted: response == .alertSecondButtonReturn)
        }
    }

    @MainActor private static func finishRelaunchConfirmation(_ alert: NSAlert, accepted: Bool) {
        guard retainedRelaunchConfirmation === alert else { return }
        let completion = confirmationCompletion
        retainedRelaunchConfirmation = nil
        confirmationCompletion = nil
        completion?(accepted)
    }

    /// Retire only our retained alert. Admission invalidates its generation
    /// before calling this, so a synchronous false response cannot revive it.
    @MainActor static func dismissRelaunchConfirmation() {
        guard let alert = retainedRelaunchConfirmation else { return }
        dismissRelaunchAlert(alert)
        finishRelaunchConfirmation(alert, accepted: false)
    }

    /// Retire retention before AppKit can synchronously complete a sheet or
    /// unwind our modal session. Queued presentation blocks then become stale.
    @MainActor static func dismissRelaunchRefusal() {
        guard let alert = retainedRelaunchRefusal else { return }
        retainedRelaunchRefusal = nil
        dismissRelaunchAlert(alert)
    }

    @MainActor private static func dismissRelaunchAlert(_ alert: NSAlert) {
        if alert.window.sheetParent != nil {
            NSApp.endSheet(alert.window, returnCode: NSApplication.ModalResponse.abort.rawValue)
        } else if runningRelaunchModal === alert && NSApp.modalWindow === alert.window {
            NSApp.abortModal()
        }
        alert.window.orderOut(nil)
    }

    /// The window the relaunch confirmation attaches to as a sheet: the given
    /// parent, else the key or main window, else any other usable window.
    /// `isUsable` says whether a window can host a sheet (visible, not
    /// miniaturized); it is a parameter so tests need no on-screen windows.
    @MainActor static func relaunchSheetOwner(parent: NSWindow?, key: NSWindow?, main: NSWindow?,
                                              others: [NSWindow], excluding: [NSWindow],
                                              isUsable: (NSWindow) -> Bool) -> NSWindow? {
        if let parent { return parent }
        return ([key, main].compactMap { $0 } + others).first { w in
            !excluding.contains { $0 === w } && isUsable(w)
        }
    }

    @MainActor private static func showRelaunchAlert(_ alert: NSAlert, parent: NSWindow?,
                                                    completion: @escaping @MainActor (NSApplication.ModalResponse) -> Void) {
        let excluded = [alert.window, retainedRelaunchRefusal?.window, runningRelaunchModal?.window]
            .compactMap { $0 }
        let owner = relaunchSheetOwner(parent: parent, key: NSApp.keyWindow, main: NSApp.mainWindow,
                                       others: NSApp.windows, excluding: excluded,
                                       isUsable: { $0.isVisible && !$0.isMiniaturized })
        if let window = owner {
            alert.beginSheetModal(for: window) { completion($0) }
        } else {
            RunLoop.main.perform(inModes: [.common]) {
                guard retainedRelaunchConfirmation === alert || retainedRelaunchRefusal === alert else { return }
                runningRelaunchModal = alert
                let response = alert.runModal()
                if runningRelaunchModal === alert { runningRelaunchModal = nil }
                completion(response)
            }
        }
    }

    /// The one plain notice for a relaunch that did not start: the reason, whether chats were stopped, and Retry.
    @MainActor static func relaunchFailureAlert(_ failure: RelaunchFailure, chatsStopped: Bool) -> NSAlert {
        let alert = NSAlert()
        alert.alertStyle = .warning
        alert.messageText = "Relaunch did not start"
        alert.informativeText = failure.reason + "\n" + (chatsStopped
            ? "Some chats were stopped. Commandem is reopening them. Retry tries the relaunch again."
            : "No chats were stopped.")
        alert.addButton(withTitle: "Retry").keyEquivalent = "\r"
        alert.addButton(withTitle: "Not now")
        return alert
    }

    @MainActor static func presentRelaunchFailure(_ failure: RelaunchFailure, chatsStopped: Bool,
                                                  retry: @escaping @MainActor () -> Void) {
        guard retainedRelaunchRefusal == nil else { return }
        let alert = relaunchFailureAlert(failure, chatsStopped: chatsStopped)
        retainedRelaunchRefusal = alert
        RunLoop.main.perform(inModes: [.common]) {
            guard retainedRelaunchRefusal === alert else { return }
            showRelaunchAlert(alert, parent: nil) { response in
                if retainedRelaunchRefusal === alert { retainedRelaunchRefusal = nil }
                if response == .alertFirstButtonReturn { retry() }
            }
        }
    }

    /// A refusal is visible even after a pending confirmation was retired.
    /// These reasons are fixed admission copy, never chat text or a namespace.
    @MainActor static func presentRelaunchRefusal(reason: String, parent: NSWindow? = nil) {
        #if DEBUG
        let presentationParent = parent ?? relaunchPresentationParentForTesting
        #else
        let presentationParent = parent
        #endif
        let confirmationWindow = retainedRelaunchConfirmation?.window
        let owner = presentationParent ?? confirmationWindow?.sheetParent
            ?? [NSApp.keyWindow, NSApp.mainWindow].compactMap { $0 }.first {
                $0 !== confirmationWindow && $0 !== retainedRelaunchRefusal?.window
                    && $0 !== runningRelaunchModal?.window && $0.isVisible
            }
        dismissRelaunchConfirmation()
        if let current = retainedRelaunchRefusal {
            current.informativeText = reason
            return
        }
        let alert = NSAlert()
        alert.alertStyle = .warning
        alert.messageText = "Relaunch paused"
        alert.informativeText = reason
        alert.addButton(withTitle: "OK").keyEquivalent = "\r"
        retainedRelaunchRefusal = alert
        // End-sheet callbacks and removal retire on the run loop. Present the
        // refusal after that turn, never as a second sheet on the old parent.
        RunLoop.main.perform(inModes: [.common]) {
            guard retainedRelaunchRefusal === alert else { return }
            showRelaunchAlert(alert, parent: owner) { _ in
                if retainedRelaunchRefusal === alert { retainedRelaunchRefusal = nil }
            }
        }
    }

    /// A button has one key equivalent: assigning Escape to the native
    /// Return button clears its default cell. Keep Return native and route
    /// only this alert's Escape through its existing accessory view.
    @MainActor private final class RelaunchConfirmationList: NSScrollView {
        weak var notNowButton: NSButton?
        override func performKeyEquivalent(with event: NSEvent) -> Bool {
            guard event.type == .keyDown,
                  event.charactersIgnoringModifiers == "\u{1b}",
                  event.modifierFlags.intersection([.command, .option, .control, .shift]).isEmpty,
                  let window, window.isVisible, event.windowNumber == window.windowNumber,
                  let button = notNowButton, button.window === window,
                  button.isEnabled, !button.isHiddenOrHasHiddenAncestor else {
                return super.performKeyEquivalent(with: event)
            }
            button.performClick(nil)
            return true
        }
    }

    @MainActor static func relaunchConfirmationAlert(chats: [RelaunchGuardChat]) -> NSAlert {
        let alert = NSAlert()
        alert.alertStyle = .warning
        let content = RelaunchConfirmationContent.make(chats: chats)
        alert.messageText = content.title
        alert.informativeText = content.body
        let height = min(240, CGFloat(content.lineCount) * 20 + 8)
        let list = RelaunchConfirmationList(frame: NSRect(x: 0, y: 0, width: 400, height: height))
        list.hasVerticalScroller = true
        list.autohidesScrollers = true
        list.borderType = .bezelBorder
        list.setAccessibilityLabel(content.listLabel)
        let text = NSTextView(frame: NSRect(x: 0, y: 0, width: 400, height: height))
        text.isEditable = false
        text.isRichText = false
        text.isVerticallyResizable = true
        text.isHorizontallyResizable = false
        text.drawsBackground = false
        text.textColor = .labelColor
        text.font = .systemFont(ofSize: 13)
        text.textContainerInset = NSSize(width: 4, height: 4)
        text.maxSize = NSSize(width: 400, height: CGFloat.greatestFiniteMagnitude)
        text.textContainer?.widthTracksTextView = true
        text.textContainer?.containerSize = NSSize(width: 400, height: CGFloat.greatestFiniteMagnitude)
        text.string = content.document
        if let container = text.textContainer, let layout = text.layoutManager {
            layout.ensureLayout(for: container)
            text.setFrameSize(NSSize(width: 400, height: max(height, layout.usedRect(for: container).height + 8)))
        }
        list.documentView = text
        alert.accessoryView = list
        let notNow = alert.addButton(withTitle: "Not now")
        alert.addButton(withTitle: content.relaunchButton).keyEquivalent = ""
        list.notNowButton = notNow
        notNow.keyEquivalent = "\r"
        alert.window.defaultButtonCell = notNow.cell as? NSButtonCell
        return alert
    }
    /// `commandem://relaunch`. The receipt's request half is written only once the relaunch is
    /// admitted (see beginAdmittedRelaunch), never here: a refused or declined request must
    /// leave nothing for a later unrelated launch to complete.
    @MainActor static func relaunchFromURL() {
        ChatTrace.note("RELAUNCH-STEP url-route requester=url")
        relaunch(requester: .url)
    }
    @MainActor static func relaunch(requester: RelaunchRequester = .unknown) {
        if RelaunchProgress.shared.inProgress {
            guard relaunchAdmissionGranted else { return }
            ChatRegistry.shared.forceFinishQuit()
            return
        }
        AppRelaunchWorkAdmission.request(requester: requester) { beginAdmittedRelaunch(requester: requester) }
    }
    /// Sparkle's install-and-relaunch goes through the SAME admission and chat
    /// pause as the "Relaunch to update" button; only the final step differs:
    /// instead of the relaunch helper, `proceed` lets Sparkle continue.
    @MainActor static func relaunchForUpdate(proceed: @escaping @MainActor () -> Void) {
        AppRelaunchWorkAdmission.request(requester: .autoUpdate) {
            beginAdmittedRelaunch(launch: { proceed(); return true }, requester: .autoUpdate)
        }
    }

    @MainActor private static func beginAdmittedRelaunch(launch: (@MainActor () -> Bool)? = nil,
                                                         requester: RelaunchRequester = .unknown) {
        relaunchAdmissionGranted = true
        let progress = RelaunchProgress.shared
        let effects = relaunchGuardEffects
        let admitted = AppRelaunchWorkAdmission.admittedContext
        let journalContext = admitted?.context ?? RelaunchJournal.Context(requester: requester)
        effects.log("relaunch requested by \(requester.rawValue)")
        if progress.inProgress {
            note("relaunch pressed again; not waiting for \(progress.waitingChats) running chat(s)")
            ChatRegistry.shared.forceFinishQuit()
            return
        }
        // The helper's preconditions are checked BEFORE any chat is stopped: a relaunch that cannot start must
        // leave every chat running (chats-unreadable diagnosis). Sparkle's own launch path has no helper.
        if launch == nil, let failure = effects.preflight() {
            effects.log("relaunch refused before stopping any chat (\(failure.code), requester=\(requester.rawValue))")
            relaunchAdmissionGranted = false
            RelaunchJournal.record(.refused, journalContext, chats: admitted?.chats ?? [], reason: failure.code)
            effects.failed(failure, false) { relaunch(requester: requester) }
            return
        }
        // Admitted and preflighted: only now is there a relaunch for the receipt to prove.
        let receiptPid = ProcessInfo.processInfo.processIdentifier
        RelaunchJournal.record(.admitted, journalContext, chats: admitted?.chats ?? [])
        if requester == .url {
            RelaunchReceipt.request(supportDir: ThemeStore.supportDir, pid: receiptPid, requester: .url)
        }
        progress.inProgress = true
        // Mission m-60289f3a, task 768.9: forRelaunch: true is what makes
        // this teardown DETACH a transport-capable chat instead of fully
        // stopping it (ChatTransportAdoption.reserveAdoptableEntries then
        // reattaches it at the relaunched instance's next launch) -- see
        // CommandemChat.detachForRelaunchIfTransportCapable's doc comment for
        // why this is the one caller that opts in, and docs/design-chat-
        // survive-app-recovery.md's "Swift follow-up" item 7 for the trigger.
        ChatTrace.note("RELAUNCH-STEP stopping-chats requester=\(requester.rawValue)")
        ChatRegistry.shared.stopAllForQuit(boundSeconds: relaunchWaitSeconds,
                                           forRelaunch: true,
                                           onWaiting: { progress.waitingChats = $0; ChatTrace.note("RELAUNCH-STEP waiting-for-chats n=\($0)") }) {
            progress.waitingChats = 0
            ChatTrace.note("RELAUNCH-STEP chats-stopped")
            RunLoop.main.perform(inModes: [.common]) {
                ChatTrace.note("RELAUNCH-STEP launch-called")
                if !(launch ?? effects.launch)() {
                    progress.inProgress = false
                    relaunchAdmissionGranted = false
                    // The helper never started, so nothing will relaunch: drop the pending request.
                    RelaunchReceipt.clearPending(supportDir: ThemeStore.supportDir, pid: receiptPid)
                    RelaunchJournal.record(.failed, journalContext, chats: admitted?.chats ?? [], reason: "helper_launch_failed")
                    let failure = RelaunchFailure(code: "helper_launch_failed",
                        reason: "The relaunch helper could not be started, so Commandem stayed open.")
                    effects.log("relaunch helper refused or failed (\(failure.code), requester=\(requester.rawValue)); application remains open; chats were stopped")
                    // The chats this attempt stopped were journaled; reopen them through the same reattach path.
                    effects.restartChats()
                    effects.failed(failure, true) { relaunch(requester: requester) }
                }
            }
        }
    }

    /// A relaunch is a deliberate click, so it waits less than Quit's 8s for a
    /// running turn to reach a clean stop. The turn's unsent/held text is
    /// persisted either way.
    static let relaunchWaitSeconds: TimeInterval = 3

    /// Re-checks staleness on demand, independent of the background poll.
    ///
    /// The poll fires at most once per process by design (staleness cannot
    /// un-happen), which makes it a single point of failure: if that one
    /// firing is missed for any reason, the app NEVER tells the user again
    /// and they keep running old code -- exactly the nine-hour incident this
    /// was built to prevent, and what happened again today across several
    /// installs. Calling this when the window activates makes the answer
    /// cheap and repeatable: one stat, and the user finds out the next time
    /// they look at the app rather than never.
    /// The durable failure record the post-commit hook copies to
    /// <support>/hook_build_failed when a background app build dies (and
    /// removes on the next success). The key=value header up to "---";
    /// the build-log tail below it is for humans.
    struct HookBuildFailure: Equatable {
        var sha = ""
        var at = ""
        var reason = ""
        var log = ""
        var shortSHA: String { String(sha.prefix(8)) }
    }

    static var hookBuildFailurePath: String {
        ThemeStore.supportDir.appendingPathComponent("hook_build_failed").path
    }

    /// Pure; unit-tested. nil for an empty/unparseable file (no sha).
    static func parseHookBuildFailure(_ text: String) -> HookBuildFailure? {
        var f = HookBuildFailure()
        for line in text.split(separator: "\n", omittingEmptySubsequences: false) {
            if line.trimmingCharacters(in: .whitespaces) == "---" { break }
            guard let eq = line.firstIndex(of: "=") else { continue }
            let k = line[..<eq].trimmingCharacters(in: .whitespaces)
            let v = line[line.index(after: eq)...].trimmingCharacters(in: .whitespaces)
            switch k {
            case "sha": f.sha = v
            case "at": f.at = v
            case "reason": f.reason = v
            case "log": f.log = v
            default: break
            }
        }
        return f.sha.isEmpty ? nil : f
    }

    /// The commit stamped in the installed bundle, or nil.
    nonisolated static func installedBundleCommit(
        plist: String = "/Applications/Commandem.app/Contents/Info.plist"
    ) -> String? {
        guard let d = NSDictionary(contentsOfFile: plist),
              let c = d["CommandemGitCommit"] as? String, !c.isEmpty else { return nil }
        return c
    }

    /// Pure; unit-tested. True when a recorded build failure no longer means
    /// "installed app is behind": the installed commit equals the failed sha
    /// (either may be abbreviated) or the failed sha is an ancestor of it.
    nonisolated static func hookFailureSuperseded(
        failedSHA: String, installedCommit: String?, isAncestor: (String, String) -> Bool
    ) -> Bool {
        guard let installed = installedCommit, !installed.isEmpty, !failedSHA.isEmpty else { return false }
        if installed.hasPrefix(failedSHA) || failedSHA.hasPrefix(installed) { return true }
        return isAncestor(failedSHA, installed)
    }

    /// `git merge-base --is-ancestor`; spawns a subprocess, so call off the main actor only.
    nonisolated static func gitIsAncestor(_ a: String, _ b: String) -> Bool {
        let env = ProcessInfo.processInfo.environment
        let home = NSHomeDirectory()
        for dir in [env["COMMANDEM_REPO_DIR"], home + "/Code/Commandem"].compactMap({ $0 }) {
            guard FileManager.default.fileExists(atPath: dir + "/.git") else { continue }
            let p = Process()
            p.executableURL = URL(fileURLWithPath: "/usr/bin/git")
            p.arguments = ["-C", dir, "merge-base", "--is-ancestor", a, b]
            p.standardOutput = FileHandle.nullDevice
            p.standardError = FileHandle.nullDevice
            do { try p.run() } catch { continue }
            p.waitUntilExit()
            return p.terminationStatus == 0
        }
        return false
    }

    /// Reads the failure marker and drops it when the installed bundle already
    /// carries (or descends from) the failed sha. Not for the main thread.
    nonisolated static func loadActiveHookFailure(
        path: String, installedCommit: String?,
        isAncestor: (String, String) -> Bool = gitIsAncestor
    ) -> HookBuildFailure? {
        guard let f = (try? String(contentsOfFile: path, encoding: .utf8)).flatMap(parseHookBuildFailure)
        else { return nil }
        return hookFailureSuperseded(failedSHA: f.sha, installedCommit: installedCommit,
                                     isAncestor: isAncestor) ? nil : f
    }

    /// Off-main read (file, plist, git), result applied on the main actor
    /// (called on activate + at start).
    @MainActor
    static func recheckHookBuild(_ model: CommandemModel) {
        let path = hookBuildFailurePath
        Task.detached(priority: .utility) {
            let current = loadActiveHookFailure(path: path, installedCommit: installedBundleCommit())
            await MainActor.run {
                guard current != model.hookBuildFailure else { return }
                if let current { note("hook build FAILED at \(current.shortSHA): \(current.reason)") }
                model.hookBuildFailure = current
            }
        }
    }

    @MainActor
    static func recheck(_ model: CommandemModel) {
        recheckHookBuild(model)
        let launched = ProcessInfo.processInfo.systemUptime
        _ = launched  // (uptime unused; kept for future logging)
        guard shouldSurfaceBundleChange(sparkleInstalling: UpdaterController.shared.installInProgress),
              let installed = CommandemRelaunch.installedBuildDate(),
              installed > processStart else { return }
        let revision = observationRevision(installed)
        guard !model.updateAvailable || model.updateObservationRevision != revision else { return }
        note("recheck found a newer build: installed=" +
             ISO8601DateFormatter().string(from: installed))
        model.updateObservationRevision = revision
        model.updateAvailable = true
        model.flash("\u{2191} New build installed. Relaunch to update.")
    }

    /// This process's start time, for the on-demand recheck.
    static let processStart = Date()

    /// Exposed for the existing unit tests, which pin the policy here.
    static func isStale(installed: Date?, launched: Date) -> Bool {
        CommandemRelaunch.isStale(installed: installed, launched: launched)
    }

    static func installedBuildDate() -> Date? { CommandemRelaunch.installedBuildDate() }

    static func observationRevision() -> String {
        observationRevision(installedBuildDate())
    }

    static func observationRevision(_ installed: Date?) -> String {
        guard let installed else { return "installed-build" }
        return String(Int(installed.timeIntervalSince1970))
    }
}

/// Observable relaunch state for the banner and menu: whether a relaunch is
/// under way and how many mid-turn chats it is waiting on.
@MainActor @Observable final class RelaunchProgress {
    static let shared = RelaunchProgress()
    var inProgress = false
    var waitingChats = 0

    /// The footer menu's update row. It states how many chats are mid-turn and
    /// nothing about their fate: a relaunch waits up to relaunchWaitSeconds for
    /// each, detaches the ones that can reattach and stops the rest.
    nonisolated static func menuTitle(midTurn: Int) -> String {
        guard midTurn > 0 else { return "Update installed. Relaunch" }
        return "Update installed. Relaunch (\(midTurn) chat\(midTurn == 1 ? "" : "s") mid-turn)"
    }
    nonisolated static func menuSpoken(midTurn: Int) -> String {
        guard midTurn > 0 else { return "Update installed. Relaunch." }
        return "Update installed. Relaunch. \(midTurn) chat\(midTurn == 1 ? " is" : "s are") mid-turn."
    }

    /// Pure label, so the copy is testable without rendering.
    static func buttonTitle(inProgress: Bool, waiting: Int) -> String {
        guard inProgress else { return "Relaunch to Update" }
        guard waiting > 0 else { return "Relaunching…" }
        return "Waiting for \(waiting) running chat\(waiting == 1 ? "" : "s")… Relaunch Now"
    }
}

/// Production adapter for `UpdateRelaunchGuard`.
@MainActor final class AppUpdateRelaunchGuard: UpdateRelaunchGuard {
    static let shared = AppUpdateRelaunchGuard()
    func prepareForRelaunch(proceed: @escaping @MainActor () -> Void) {
        AppUpdateWatch.relaunchForUpdate(proceed: proceed)
    }
}
