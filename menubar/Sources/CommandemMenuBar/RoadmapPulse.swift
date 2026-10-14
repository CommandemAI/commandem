import SwiftUI

/// The roadmap read the way a PROJECT MANAGER reads one.
///
/// The pane used to answer "what missions exist?" -- a list, in status order,
/// with edit affordances. That is a task inventory, not a roadmap. A PM opens
/// a roadmap to answer four different questions, in this order: what is in
/// flight right now, is any of it at risk, are we actually moving, and how far
/// is the goal. None of those were on the page, though every input for them
/// already was.
///
/// Deliberately PURE and deliberately DERIVED -- no new CLI verb, no new
/// stored state, nothing for a user to maintain. A number a PM has to keep
/// up to date by hand is a number that is wrong by Thursday.
struct RoadmapPulse: Equatable {
    /// Missions in `now`. The single most useful number on a roadmap and the one
    /// most consistently missing.
    var inFlight: Int = 0
    var queued: Int = 0
    var shipped: Int = 0
    var later: Int = 0
    /// Campaigns past their due date and not done.
    var overdue: [String] = []
    /// Campaigns due inside dueSoonDays and not done.
    var dueSoon: [String] = []
    /// Open missions with no campaign: work that supports no stated goal. A PM
    /// treats this as a question, not an error -- sometimes the goal is just
    /// unstated, and sometimes the work genuinely should not be happening.
    var unanchored: Int = 0
    /// Tasks across in-flight missions, so progress reads inside a mission and not
    /// only between missions.
    var taskDone: Int = 0
    var taskTotal: Int = 0

    /// Above this, "in flight" is a warning rather than a fact.
    ///
    /// Not arbitrary and not a rule imported from a methodology: with more
    /// things open than a person can hold, a roadmap stops describing work and
    /// starts describing intentions. Five is the widely used ceiling for a
    /// single owner; this project sat at seven while nothing on the page said
    /// so, which is precisely the blindness worth fixing.
    static let wipSoftLimit = 5
    static let dueSoonDays = 7

    var wipOver: Bool { inFlight > Self.wipSoftLimit }
    var atRisk: Int { overdue.count + dueSoon.count }
    var openTotal: Int { inFlight + queued + later }

    /// Fraction of all missions that are done. Coarse on purpose: mission counts
    /// are not effort estimates, and dressing them up as a percentage complete
    /// would be the kind of false precision a PM learns to distrust.
    var shippedFraction: Double {
        let all = shipped + openTotal
        return all == 0 ? 0 : Double(shipped) / Double(all)
    }

    /// The one line worth saying out loud, chosen by severity: risk first,
    /// then overload, then anchoring, then plain progress. Nil when there is
    /// genuinely nothing to say, because an always-on banner that sometimes
    /// says nothing teaches people to stop reading it.
    var headline: String? {
        if !overdue.isEmpty {
            let names = overdue.prefix(2).joined(separator: ", ")
            return overdue.count == 1
                ? "\(names) is past its due date"
                : "\(overdue.count) campaigns past due (\(names)…)"
        }
        if wipOver {
            return "\(inFlight) missions in flight — more than one person can carry"
        }
        if !dueSoon.isEmpty {
            return "\(dueSoon.joined(separator: ", ")) due within \(Self.dueSoonDays) days"
        }
        if inFlight == 0 && queued > 0 {
            return "Nothing in flight — \(queued) queued and ready to start"
        }
        if inFlight == 0 && queued == 0 && openTotal == 0 && shipped > 0 {
            return "Everything on the roadmap is shipped"
        }
        return nil
    }

    /// Derive from what the roadmap already carries.
    ///
    /// `today` is injected so the date arithmetic is testable -- an overdue
    /// calculation that can only be checked by waiting for Tuesday is not
    /// checked at all.
    static func compute(missions: [RoadmapMission],
                        campaigns: [RoadmapCampaign],
                        today: Date = Date()) -> RoadmapPulse {
        var p = RoadmapPulse()
        for mission in missions {
            switch mission.status {
            case "now":
                p.inFlight += 1
                for t in mission.tasks ?? [] {
                    p.taskTotal += 1
                    if t.effectiveState == "done" { p.taskDone += 1 }
                }
            case "next": p.queued += 1
            case "done": p.shipped += 1
            default: p.later += 1
            }
            if mission.status != "done",
               (mission.campaign ?? "").trimmingCharacters(in: .whitespaces).isEmpty {
                p.unanchored += 1
            }
        }
        // PHASE due dates count too. This was campaign-only, which made the
        // at-risk number quietly narrower than it looked: a mission can carry
        // `roadmap --set N --due` and RoadmapMission has always decoded it, so a
        // roadmap could have overdue WORK while the strip read "0 at risk".
        // Missions are named as "#N title" so the headline can point at one.
        for (i, mission) in missions.enumerated() {
            guard mission.status != "done", let due = mission.due, !due.isEmpty,
                  let d = isoDay(due) else { continue }
            let days = Calendar.current.dateComponents([.day],
                                                       from: startOfDay(today),
                                                       to: startOfDay(d)).day ?? 0
            let label = "#\(i + 1) " + String(mission.title.prefix(40))
            if days < 0 { p.overdue.append(label) }
            else if days <= dueSoonDays { p.dueSoon.append(label) }
        }
        for m in campaigns {
            guard (m.status ?? "") != "done",
                  let due = m.due, !due.isEmpty,
                  let d = isoDay(due) else { continue }
            let days = Calendar.current.dateComponents([.day],
                                                       from: startOfDay(today),
                                                       to: startOfDay(d)).day ?? 0
            if days < 0 { p.overdue.append(m.title) }
            else if days <= dueSoonDays { p.dueSoon.append(m.title) }
        }
        return p
    }

    private static func startOfDay(_ d: Date) -> Date { Calendar.current.startOfDay(for: d) }

    /// The same day parser the at-risk tally uses, exposed so the pulse
    /// strip's JUMP resolves risk identically to the number it shows.
    static func isoDayForJump(_ s: String) -> Date? { isoDay(s) }

    /// "2026-08-01" -> Date. Hand-parsed rather than DateFormatter: the format
    /// is fixed by the manifest, and a formatter would drag locale and time
    /// zone into a pure date comparison.
    ///
    /// Guarded by the SAME `GoTime.hasRealYear` check ISODateCache's
    /// RFC3339 parser uses (ISODateCache.swift): a mission's `due` is a
    /// plain Go string (not a `time.Time`), so it can't carry the
    /// JSON-serialized zero stamp -- but a hand-typed `--due 0001-01-01`,
    /// or any other year-1-shaped placeholder, should read as "no due
    /// date" here too, not a real (and wildly overdue) one. One shared
    /// predicate, two different timestamp shapes.
    static func isoDay(_ s: String) -> Date? {
        guard GoTime.hasRealYear(s) else { return nil }
        let parts = s.split(separator: "-")
        guard parts.count == 3, let y = Int(parts[0]), let m = Int(parts[1]),
              let d = Int(parts[2]), (1...12).contains(m), (1...31).contains(d)
        else { return nil }
        var c = DateComponents()
        c.year = y; c.month = m; c.day = d
        return Calendar.current.date(from: c)
    }
}

/// The status strip: four numbers and, when it matters, one sentence.
///
/// Reads as a dashboard rather than a list header because that is the job --
/// a PM should get the state of the project before reading a single mission
/// title. Attention is spent, not sprayed: exactly one stat can be tinted at
/// a time (the one that needs you), and the headline appears only when there
/// is genuinely something to say.
/// EQUATABLE: its only input is a value-type RoadmapPulse, so SwiftUI can skip
/// it outright when the roadmap has not moved. Without the conformance it
/// re-laid out on every published change to the pane that hosts it.
struct RoadmapPulseStrip: View, Equatable {
    let pulse: RoadmapPulse
    var onFilter: ((String) -> Void)?

    /// Compares the VALUE only. `onFilter` is a fresh capturing closure on
    /// every parent body evaluation, so including it would make equality
    /// always false and the conformance decorative -- the exact way this
    /// optimization fails silently. The closure is a dispatch channel, not
    /// state: a stale one still calls the same handler.
    #if DEBUG
    nonisolated(unsafe) static var eqCallsForTesting = 0
    #endif

    static func == (a: Self, b: Self) -> Bool {
        #if DEBUG
        eqCallsForTesting += 1
        #endif
        return a.pulse == b.pulse
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 0) {
                stat("In flight", pulse.inFlight,
                     tint: pulse.wipOver ? StatusPalette.warn : nil,
                     hint: pulse.wipOver
                        ? "Over the soft limit of \(RoadmapPulse.wipSoftLimit) — finishing beats starting"
                        : "Missions marked now",
                     key: "now")
                divider
                stat("Queued", pulse.queued, tint: nil,
                     hint: "Missions marked next", key: "next")
                divider
                stat("At risk", pulse.atRisk,
                     tint: pulse.atRisk > 0 ? StatusPalette.bad : nil,
                     hint: pulse.atRisk > 0
                        ? "Campaigns overdue or due within \(RoadmapPulse.dueSoonDays) days"
                        : "No campaign is overdue",
                     key: "risk")
                divider
                stat("Shipped", pulse.shipped, tint: nil,
                     hint: "Missions marked done", key: "done")
            }
            progress
            if let h = pulse.headline {
                Label(h, systemImage: pulse.overdue.isEmpty && !pulse.wipOver
                      ? "info.circle" : "exclamationmark.triangle.fill")
                    .font(.caption)
                    .foregroundStyle(pulse.overdue.isEmpty && !pulse.wipOver
                                     ? Color.secondary : StatusPalette.warn)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .themedSurface(.elevated,
                       fallback: Color(nsColor: .textBackgroundColor).opacity(0.5),
                       in: RoundedRectangle(cornerRadius: Radius.md))
        .overlay(
            RoundedRectangle(cornerRadius: Radius.md)
                .strokeBorder(Color.secondary.opacity(0.18), lineWidth: 1)
        )
    }

    private var divider: some View {
        Rectangle().fill(Color.secondary.opacity(0.18))
            .frame(width: 1, height: 26)
    }

    private func stat(_ label: String, _ n: Int, tint: Color?,
                      hint: String, key: String) -> some View {
        Button { onFilter?(key) } label: {
            VStack(alignment: .leading, spacing: 1) {
                Text("\(n)")
                    .font(.title3.weight(.semibold).monospacedDigit())
                    .foregroundStyle(tint ?? .primary)
                Text(label.uppercased())
                    .font(.system(size: 9, weight: .semibold))
                    .tracking(0.6)
                    .foregroundStyle(.secondary)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal, 10)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(hint)
    }

    /// Shipped vs everything, as one quiet bar. Deliberately unlabelled with a
    /// percentage: mission counts are not effort, and a "62% complete" would be
    /// read as a schedule when it is really a tally.
    @ViewBuilder private var progress: some View {
        let total = pulse.shipped + pulse.openTotal
        if total > 0 {
            // NO GeometryReader. This bar is four pixels tall and it sat at the
            // TOP of the roadmap pane -- the default second pane, mounted
            // beside chat all day -- so it joined the layout chain of the
            // busiest window in the app. Reading width through a
            // GeometryReader is the documented cause of the detail pane's
            // alignment recursion, and a decorative progress bar is nowhere
            // near worth that risk.
            //
            // scaleEffect is a RENDER transform: it draws the capsule scaled
            // from its leading edge and never asks the layout system how wide
            // anything is. Same picture, no measurement.
            ZStack(alignment: .leading) {
                Capsule().fill(Color.secondary.opacity(0.20))
                Capsule().fill(StatusPalette.good.opacity(0.85))
                    .scaleEffect(x: max(0.01, pulse.shippedFraction), y: 1, anchor: .leading)
            }
            .frame(height: 4)
            .help("\(pulse.shipped) of \(total) missions shipped")
        }
    }
}
