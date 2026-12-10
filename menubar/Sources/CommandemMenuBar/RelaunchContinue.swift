import Foundation

// Auto-continue after an app-initiated relaunch (owner approval 2026-12-09, Mission "Resume chats interrupted
// by a relaunch").
//
// Trigger: after two relaunches the app did itself, only the Admiral resumed. Evidence: chat_events.log shows
// `CHAT-RELAUNCH-JOURNAL taken=1` at both (19:39:15Z, 20:08:17Z). Mechanism: the journal held only live chats
// and the plan resumed only `now.isAdmiral || tab.live`; every other lane went through the interrupted-lane
// sweep, which hands off to `UnplannedResumePolicy`, and that skipped a finished or unknown-transcript lane
// (idle lane never re-prompted, or the "previous chat may have been interrupted" banner waiting on a click).
// Change: journal every open lane, decide "work in flight" from facts the lane already carries, continue those
// lanes on their own, reattach the rest quietly, and keep the banner for crash recovery only.
// Pure and testable: nothing here starts a process or touches a render path.

/// What counts as work in flight for one lane at relaunch. Any one is enough.
enum RelaunchWorkInFlight {
    struct Signals: Equatable, Sendable {
        /// A turn was cut off (busy, a provider turn open, or a quota hold that stopped mid-turn).
        var turnCutOff = false
        /// A live squadron member or claim is bound to this lane.
        var squadronWorkRunning = false
        /// An operator note was staged for this lane and not yet delivered.
        var undeliveredNote = false
        /// A queued send or a composer draft is waiting.
        var queuedDraft = false

        var any: Bool { reason != nil }
        /// The first signal that holds, named for the log line ("why did this lane continue").
        var reason: String? {
            if turnCutOff { return "turn_cut_off" }
            if squadronWorkRunning { return "squadron_work_running" }
            if undeliveredNote { return "undelivered_note" }
            if queuedDraft { return "queued_draft" }
            return nil
        }
    }
}

/// When the "A previous chat may have been interrupted" banner (with its Continue click) may show.
enum RelaunchBannerPolicy {
    enum Cause: Equatable {
        /// The app quit and reopened itself: the journal knows the lane and says why it stopped.
        case appRelaunch
        /// A crash, force quit or OS kill: nothing recorded why the lane stopped.
        case crash
    }

    /// An app relaunch never shows the banner for a lane the journal knows. The only exception is the owner's
    /// opt-out of auto-continue, where the manual Continue is the whole point. A crash always shows it.
    static func showsBanner(cause: Cause, laneKnown: Bool, autoContinueEnabled: Bool) -> Bool {
        switch cause {
        case .crash: return true
        case .appRelaunch: return !laneKnown || !autoContinueEnabled
        }
    }

    /// The cause of a marked lane at this launch: an orderly quit stamps `quitAt` on every journaled record.
    static func cause(journaled: LiveChatRelaunchPlan.Observed?) -> Cause {
        journaled?.quitAt != nil ? .appRelaunch : .crash
    }
}

/// One record per lane and one per saved session. A second record for the same conversation (another tab
/// pointing at it, or an idle record shadowing an observed one) would reattach and continue it twice.
enum RelaunchJournalDedupe {
    private static func lane(_ tab: LiveChatRelaunchPlan.Observed) -> [Data] { Array(tab.identity.prefix(2)) }
    private static func session(_ tab: LiveChatRelaunchPlan.Observed) -> [Data]? {
        tab.sessionID.map { [Data(tab.agent.utf8), Data(tab.account.utf8), Data($0.utf8)] }
    }

    /// `candidates` without any lane or session already held by `existing`, and without repeats among themselves.
    static func unique(_ candidates: [LiveChatRelaunchPlan.Observed],
                       excluding existing: [LiveChatRelaunchPlan.Observed]) -> [LiveChatRelaunchPlan.Observed] {
        var lanes = Set(existing.map(lane))
        var sessions = Set(existing.compactMap(session))
        var out: [LiveChatRelaunchPlan.Observed] = []
        for tab in candidates {
            guard !lanes.contains(lane(tab)), session(tab).map({ !sessions.contains($0) }) ?? true else { continue }
            lanes.insert(lane(tab)); if let key = session(tab) { sessions.insert(key) }
            out.append(tab)
        }
        return out
    }
}

/// Staged operator notes that were never delivered. Read off the main thread (a directory listing and JSON
/// decode), never from a render path or from the quit callback.
enum RelaunchUndeliveredNotes {
    /// One staged note's target: the project and, when it names one, the agent or exact lane address.
    struct Target: Equatable, Sendable {
        let project: String
        let to: String?
    }

    static func read(directory: URL, now: Date = Date()) -> [Target] {
        guard let entries = try? FileManager.default.contentsOfDirectory(at: directory, includingPropertiesForKeys: nil)
        else { return [] }
        let iso = ISO8601DateFormatter()
        var targets: [Target] = []
        for url in entries.prefix(256) where url.pathExtension == "json" {
            guard let data = try? Data(contentsOf: url),
                  let rec = try? JSONDecoder().decode(AnnounceRecord.self, from: data), !rec.id.isEmpty,
                  rec.draft != true else { continue }
            // Past the delivery TTL the watcher drops the note instead of sending it: not work in flight.
            if let stamp = rec.created_at, let at = iso.date(from: stamp),
               now.timeIntervalSince(at) > AnnounceWatch.ttl { continue }
            targets.append(Target(project: rec.project, to: rec.to))
        }
        return targets
    }

    /// A note with no `to` reaches every lane of the project; one with a `to` reaches that agent or address.
    static func matches(_ note: Target, project: String, agent: String) -> Bool {
        guard Data(note.project.utf8) == Data(project.utf8) else { return false }
        guard let to = note.to?.trimmingCharacters(in: .whitespaces), !to.isEmpty else { return true }
        return to == agent || to.hasPrefix(agent + "@")
    }

    static func pending(_ notes: [Target], project: String, agent: String) -> Bool {
        notes.contains { matches($0, project: project, agent: agent) }
    }
}

extension LiveChatRelaunchPlan.Observed {
    /// The journaled record with the facts only known at relaunch merged in.
    func merging(undeliveredNote: Bool) -> Self {
        guard undeliveredNote, workInFlight != true else { return self }
        var copy = self
        copy.workInFlight = true
        return copy
    }
}

@MainActor extension CommandemChat {
    /// Work in flight as of this relaunch: the journal's bit for this lane, or a live squadron binding.
    var relaunchWorkInFlightAtLaunch: Bool {
        LiveChatRelaunchRecovery.active?.knownRelaunchLane(namespace: registryPreferenceKey)?.workInFlight == true
            || relaunchWorkSignals.squadronWorkRunning
    }

    /// The work-in-flight facts this chat carries now. In memory only, so the quit callback can read it.
    var relaunchWorkSignals: RelaunchWorkInFlight.Signals {
        let identity = SquadronChatIdentity(address: announceAddress, session: sessionID, workbench: nil)
        return RelaunchWorkInFlight.Signals(
            turnCutOff: busy || relaunchProviderTurnOpen || quotaHold?.midTurn == true,
            squadronWorkRunning: !SquadronChatMatch.resolveAll(identity, in: SquadronStore.shared.openSquadrons).isEmpty,
            undeliveredNote: false,
            queuedDraft: !heldSends.isEmpty || !(pendingResend ?? "").isEmpty || !(pendingDraft ?? "").isEmpty)
    }
}
