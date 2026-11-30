import Foundation
import SwiftUI

// The chat side of Probes (Probes.swift holds the pure rules). One probe at a time per chat: it opens a short
// undo window (the same window as the restart continue, or the retry backoff), rechecks every rule when the
// window ends, sends one note, logs one line to chat_events.log and shows one line with Undo. Needs-you is
// raised only when a probe gives up.

@MainActor extension CommandemChat {
    static let retryProbePrompt = "Continue where you left off; the last reply stopped on a temporary error."

    var probeChatKey: String? { unsentStorageKey }
    func probeEnabled(_ kind: ProbeKind) -> Bool {
        ProbePrefs.enabled(kind, chatKey: probeChatKey, TestPrefsOverride.defaults)
    }

    func probeFacts(_ kind: ProbeKind, turnFinished: Bool = false, attempt: Int = 1, now: Date = Date()) -> ProbeFacts {
        let mark = probeChatKey.flatMap { ChatTurnGuardPrefs.mark(for: $0) }
        return ProbeFacts(
            enabled: probeEnabled(kind), busy: busy, turnFinished: turnFinished,
            approvalPending: pendingConfirm != nil || pendingPlan != nil || flaggedTurn != nil || mark == .approval,
            ownerStopped: mark == .stopped, quotaHold: quotaHold != nil, privacyReview: privacyIssue != nil,
            killSwitch: KillSentinel.active, ownerSentSince: probeOwnerSends != probeEpisodeOwnerSends,
            probesInLastHour: probeLedger.inLastHour(now: now),
            maxPerHour: ProbePrefs.maxPerHour(TestPrefsOverride.defaults), attempt: attempt)
    }

    /// One line per probe event, with the facts a later reader needs to see why it acted or did not.
    func probeLog(_ action: String, _ kind: ProbeKind, _ detail: String = "") {
        ChatTrace.note("PROBE \(traceProject) kind=\(kind.rawValue) action=\(action)" + (detail.isEmpty ? "" : " " + detail))
    }

    // MARK: Opening, firing, undoing

    /// Opens the undo window. Returns false (and logs why) when a rule says not to.
    @discardableResult
    func scheduleProbe(_ kind: ProbeKind, text: String, reason: ChatAutomaticReason, delay: TimeInterval,
                       attempt: Int = 1, turnFinished: Bool = false, now: Date = Date()) -> Bool {
        probeEpisodeOwnerSends = probeOwnerSends // the episode starts now; only a LATER owner send cancels it
        let decision = ProbePolicy.decide(kind, probeFacts(kind, turnFinished: turnFinished, attempt: attempt, now: now))
        if case .skip(let why) = decision { probeLog("skipped", kind, "why=\(why.rawValue)"); return false }
        if case .pending? = probeNotice?.state { probeLog("skipped", kind, "why=probe_in_flight"); return false }
        let deadline = now.addingTimeInterval(delay)
        let notice = ProbeNotice(kind: kind, state: .pending(deadline: deadline), attempt: attempt)
        probeNotice = notice
        probePending = (text, reason, notice.id)
        probeLog("scheduled", kind, "in=\(Int(delay))s attempt=\(attempt)")
        let id = notice.id
        probeTask?.cancel()
        probeTask = Task { @MainActor [weak self] in
            if delay > 0 { try? await Task.sleep(for: .seconds(delay)) }
            guard !Task.isCancelled else { return }
            self?.firePendingProbe(id: id)
        }
        return true
    }

    /// The window ended: recheck every rule as it is now, then send once.
    func firePendingProbe(id: UUID, now: Date = Date()) {
        guard let pending = probePending, pending.id == id, var notice = probeNotice, notice.id == id,
              case .pending = notice.state else { return }
        probePending = nil
        let kind = notice.kind
        var facts = probeFacts(kind, attempt: notice.attempt, now: now)
        facts.turnFinished = kind == .transientRetry ? probeErrorSettled : false
        if case .skip(let why) = ProbePolicy.decide(kind, facts) {
            probeNotice = nil
            probeLog("skipped", kind, "why=\(why.rawValue) at=fire")
            return
        }
        guard probeSend(pending.text, pending.reason) else {
            probeNotice = nil
            probeLog("skipped", kind, "why=cannot_send")
            return
        }
        probeLedger.recordSent(now: now)
        notice.state = .sent
        probeNotice = notice
        probeLog("sent", kind, "attempt=\(notice.attempt)")
        scheduleProbeNoticeClear(id: id)
    }

    /// Sends the probe's note as an automatic turn. Tests replace this to observe the send.
    private func probeSend(_ text: String, _ reason: ChatAutomaticReason) -> Bool {
        if let hook = probeSendForTesting { hook(text, reason); return true }
        guard !busy, canAcceptNamedAnnounce else { return false }
        send(text, auto: true, automaticReason: reason)
        return true
    }

    private func scheduleProbeNoticeClear(id: UUID) {
        Task { @MainActor [weak self] in
            try? await Task.sleep(for: .seconds(20))
            guard let self, self.probeNotice?.id == id, self.probeNotice?.state != .gaveUp else { return }
            self.probeNotice = nil
        }
    }

    /// Undo: cancels a pending probe, or stops the turn a sent one started. `turnOff` also remembers the choice.
    func undoProbe(turnOff: ProbeTurnOff? = nil) {
        guard let notice = probeNotice, notice.canUndo else { return }
        probeTask?.cancel(); probePending = nil
        switch notice.state {
        case .pending: probeLog("undone", notice.kind, "was=pending")
        case .sent: probeLog("undone", notice.kind, "was=sent"); interrupt()
        default: break
        }
        probeNotice = nil
        if notice.kind == .transientRetry { probeLedger.resetRetryEpisode() }
        switch turnOff {
        case .thisChat: if let key = probeChatKey { ProbePrefs.setChatOverride(.off, for: key, TestPrefsOverride.defaults); probeOverride = .off }
        case .everywhere: TestPrefsOverride.defaults.set(false, forKey: ProbePrefs.kindKey(notice.kind))
        case nil: break
        }
    }

    func dismissProbeNotice() { if probeNotice?.canUndo != true { probeNotice = nil } }

    /// The owner sent something: any waiting probe is moot and the next quiet spell may be nudged again.
    func probeOwnerSent() {
        probeOwnerSends &+= 1
        probeLedger.resetRetryEpisode()
        probeErrorSettled = false
        if case .pending? = probeNotice?.state {
            probeTask?.cancel(); probePending = nil
            if let kind = probeNotice?.kind { probeLog("skipped", kind, "why=owner_sent") }
            probeNotice = nil
        }
    }

    func setProbeOverride(_ value: ProbePrefs.ChatOverride?) {
        guard let key = probeChatKey else { return }
        ProbePrefs.setChatOverride(value, for: key, TestPrefsOverride.defaults)
        probeOverride = value
    }

    // MARK: Transient-error retry

    /// A turn ended on a provider or network error. Retries with backoff, at most three times, then gives up
    /// and tells the owner. Never retries a turn that has since completed or one the owner stopped.
    func probeOnTurnError(_ raw: String, now: Date = Date()) {
        guard ProbeTransient.isTransient(raw) else { return }
        probeErrorSettled = false
        let attempt = probeLedger.nextRetryAttempt()
        if attempt > ProbeBackoff.maxAttempts {
            probeGiveUp(.transientRetry, why: "retries_exhausted raw=\(raw.prefix(80))")
            return
        }
        if !scheduleProbe(.transientRetry, text: Self.retryProbePrompt, reason: .providerRetry,
                          delay: ProbeBackoff.delay(attempt: attempt), attempt: attempt, now: now) {
            // A skip for a reason the owner caused (stop, approval, a send, probes off) is not a failure.
            let f = probeFacts(.transientRetry, attempt: attempt, now: now)
            if ProbePolicy.decide(.transientRetry, f) == .skip(.capReached) { probeGiveUp(.transientRetry, why: "cap_reached") }
        }
    }

    /// A turn completed cleanly: the error episode is over.
    func probeOnTurnCompleted() {
        probeLedger.resetRetryEpisode()
        probeErrorSettled = true
    }

    func probeGiveUp(_ kind: ProbeKind, why: String) {
        probeTask?.cancel(); probePending = nil
        probeNotice = ProbeNotice(kind: kind, state: .gaveUp)
        probeLog("gave_up", kind, "why=\(why)")
        NotificationManager.shared.post(kind: .attention, title: AgentIdentityPrefs.name,
                                        body: "\(traceProject) needs you: a probe gave up. See the chat.",
                                        destination: NotificationDestination.project, project: traceProject)
    }

    // MARK: Idle nudge (presents the existing auto-continue loop; it owns the scheduling)

    /// Asked by the auto-continue loop just before it sends an idle nudge. The loop keeps its own timer,
    /// budget, halt and dry-twice rules; this adds the Probes rules (chat override, master switch, owner Stop,
    /// approvals, the hourly cap) so one set of safeguards covers every kind.
    func probeAllowsIdleNudge(now: Date = Date()) -> Bool {
        // The loop's own arm is the idle kind's setting, so only the master switch and a chat override apply here.
        var f = probeFacts(.idleNudge, now: now)
        f.enabled = ProbePrefs.enabled(.idleNudge, chatKey: probeChatKey, TestPrefsOverride.defaults, kindBase: true)
        f.ownerSentSince = false
        if case .skip(let why) = ProbePolicy.decide(.idleNudge, f) {
            probeLog("skipped", .idleNudge, "why=\(why.rawValue)")
            return false
        }
        return true
    }

    /// The loop just sent its nudge: record it and show the one line (Undo stops the turn it started).
    func probeNoteIdleSent(now: Date = Date()) {
        probeLedger.recordSent(now: now)
        probeLog("sent", .idleNudge, "remaining=\(autoContinueRemaining)")
        let notice = ProbeNotice(kind: .idleNudge, state: .sent)
        probeNotice = notice
        scheduleProbeNoticeClear(id: notice.id)
    }

    // MARK: Stuck-turn recovery and the limit reset (branded, already built)

    func probeNoteStuckRecovered() {
        probeLog("recovered", .stuckTurn)
        probeNotice = ProbeNotice(kind: .stuckTurn, state: .done)
        if let id = probeNotice?.id { scheduleProbeNoticeClear(id: id) }
    }

    /// The limit reset on a turn it cut off. Returns whether the probe may continue it.
    func probeAllowsLimitResetContinue(now: Date = Date()) -> Bool {
        var f = probeFacts(.limitReset, now: now)
        f.quotaHold = false // the hold is what just ended
        f.busy = false
        if case .skip(let why) = ProbePolicy.decide(.limitReset, f) {
            probeLog("skipped", .limitReset, "why=\(why.rawValue)")
            return false
        }
        probeLedger.recordSent(now: now)
        probeLog("sent", .limitReset)
        let notice = ProbeNotice(kind: .limitReset, state: .sent)
        probeNotice = notice
        scheduleProbeNoticeClear(id: notice.id)
        return true
    }
}

enum ProbeTurnOff { case thisChat, everywhere }

// MARK: - The badge (tab bar) and the notice row (pane)

/// What the tab-bar badge shows, decided in one pure place so the tint, the words and the tests agree.
struct ProbeBadgeState: Equatable {
    enum Tint: Equatable { case active, dimmed }
    let on: Bool
    let tint: Tint
    let tooltip: String
    let accessibilityLabel: String

    static func resolve(override: ProbePrefs.ChatOverride?, masterOn: Bool) -> ProbeBadgeState {
        let on = override == .on || (override != .off && masterOn)
        let words: String
        switch override {
        case .on?: words = "on for this chat"
        case .off?: words = "off for this chat"
        case nil: words = on ? "on, following Settings" : "off, following Settings"
        }
        return ProbeBadgeState(on: on, tint: on ? .active : .dimmed, tooltip: ProbeVocab.feature,
                               accessibilityLabel: "\(ProbeVocab.feature), \(words)")
    }
}

/// The Probes glyph. One tint rule for the composer row's icon buttons:
/// neutral gray, with the accent (and a filled pill) reserved for an ACTIVE
/// state. Probes on = accent glyph in an accent pill; off = bare gray glyph.
struct ProbeBadgeGlyph: View {
    let on: Bool
    var body: some View {
        Image(systemName: "scope")
            .font(.system(size: 13))
            .foregroundStyle(on ? Color.accentColor : Color.secondary)
            .padding(.horizontal, ControlDensityPrefs.scaled(7, for: ControlDensityPrefs.current))
            .padding(.vertical, ControlDensityPrefs.scaled(3, for: ControlDensityPrefs.current))
            .background(on ? Color.accentColor.opacity(0.18) : Color.clear, in: Capsule())
    }
}

/// The icon-only Probes control that sits with "+" in the chat tab bar. A leaf: it reads only the chat's
/// probe override (Observation tracks per property, so streaming flushes never invalidate it).
struct ChatProbeBadge: View {
    let chat: CommandemChat
    @AppStorage(ProbePrefs.enabledKey) private var masterOn = true

    var body: some View {
        let state = ProbeBadgeState.resolve(override: chat.probeOverride, masterOn: masterOn)
        Menu {
            Button(chat.probeOverride == .off ? "Turn Probes on for this chat" : "Turn Probes off for this chat") {
                chat.setProbeOverride(chat.probeOverride == .off ? .on : .off)
            }
            if chat.probeOverride != nil { Button("Follow Settings") { chat.setProbeOverride(nil) } }
        } label: {
            ProbeBadgeGlyph(on: state.tint == .active)
        }
        .menuStyle(.borderlessButton)
        .buttonStyle(.plain)
        .menuIndicator(.hidden)
        .fixedSize()
        // Tooltip and VoiceOver both say the state, not just the feature name.
        .help(state.accessibilityLabel)
        .accessibilityLabel(state.accessibilityLabel)
        .accessibilityIdentifier("chat.probes.badge")
    }
}

/// The notice row: present only while a probe has something to act on (pending, just sent, or gave up).
/// With no notice it is an empty view and takes no height.
struct ChatProbeStrip: View {
    let chat: CommandemChat

    static func showsRow(notice: ProbeNotice?) -> Bool { notice != nil }

    var body: some View {
        if let notice = chat.probeNotice {
            HStack(spacing: Space.sm) {
                ProbeLineView(notice: notice,
                              onUndo: { chat.undoProbe() },
                              onUndoAndOffChat: { chat.undoProbe(turnOff: .thisChat) },
                              onUndoAndOffAlways: { chat.undoProbe(turnOff: .everywhere) },
                              onDismiss: { chat.dismissProbeNotice() })
                Spacer(minLength: 0)
            }
            .padding(.horizontal, Space.md).padding(.vertical, 3)
        }
    }
}

/// The one line. Words only; the countdown ticks inside the clock text, nowhere else.
struct ProbeLineView: View {
    let notice: ProbeNotice
    var onUndo: () -> Void = {}
    var onUndoAndOffChat: () -> Void = {}
    var onUndoAndOffAlways: () -> Void = {}
    var onDismiss: () -> Void = {}

    var body: some View {
        HStack(spacing: Space.sm) {
            if case .pending(let deadline) = notice.state {
                RelaunchBannerClockText(anchor: deadline) { now in notice.line(now: now) }
                    .font(.caption).lineLimit(1)
            } else {
                Text(notice.line(now: Date())).font(.caption).lineLimit(1)
            }
            if notice.canUndo {
                Button(notice.state == .sent ? "Undo" : "Undo", action: onUndo)
                    .help(notice.state == .sent ? "Stop the turn this probe started" : "Cancel this probe. Nothing is sent.")
                Menu("More") {
                    Button("Undo and turn off \(notice.kind.label) for this chat", action: onUndoAndOffChat)
                    Button("Undo and always turn off \(notice.kind.label)", action: onUndoAndOffAlways)
                }
                .menuStyle(.borderlessButton).menuIndicator(.hidden).fixedSize()
            } else {
                Button("Dismiss", action: onDismiss)
            }
        }
        .font(.caption)
        .foregroundStyle(.secondary)
        .accessibilityElement(children: .contain)
    }
}
