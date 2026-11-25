import Foundation

// PlanDeadline is the pure accountability rule behind Plan's Timeline
// (Mission m-3dcd3ddc, owner decision 2026-11-19): keep planned and deadline
// dates, because deadlines from management or a business goal are real, and
// show them next to what actually happened and whether it was checked.
//
// Inputs are only what Go already reports: the Mission's own `due`, its
// Campaign's `due` (board `campaign_due`), `step.landed_at` (the landing
// commit's time), `step.checked_at` and `step.trust_state`. Only
// `trust_state == "verified"` counts as checked. `reason`, `outcome` and the
// coarse `trust` word are never read here, so a claimed or project-test pass
// can never make a Mission look on track.
enum PlanDeadline {
    /// The at-risk window: a deadline this many days away or closer.
    static let defaultRiskDays = policyRiskDays

    enum State: String, CaseIterable, Equatable {
        /// Landed and checked, both by the deadline.
        case onTrack
        /// Deadline within the risk window; not landed, or landed but not checked.
        case atRisk
        /// Deadline passed and the work is not landed and checked.
        case late
        /// Landed and checked, but after the deadline.
        case doneLate
        /// Deadline further out than the risk window; not finished yet.
        case upcoming
        /// No deadline: excluded from every deadline state and count.
        case noDeadline

        var label: String {
            switch self {
            case .onTrack: return "On track"
            case .atRisk: return "At risk"
            case .late: return "Late"
            case .doneLate: return "Done late"
            case .upcoming: return "Not due yet"
            case .noDeadline: return "No deadline"
            }
        }
    }

    /// The facts one deadline state is decided from.
    struct Facts: Equatable {
        var deadline: String?
        var landed: Bool
        var landedAt: Date?
        var checked: Bool
        var checkedAt: Date?
    }

    // MARK: Inheritance

    /// A Mission's effective deadline: its own due if set, else its Campaign's.
    /// Blank strings count as unset.
    static func effectiveDue(own: String?, campaign: String?) -> String? {
        if let own = own?.trimmingCharacters(in: .whitespaces), !own.isEmpty { return own }
        if let campaign = campaign?.trimmingCharacters(in: .whitespaces), !campaign.isEmpty { return campaign }
        return nil
    }

    static func effectiveDue(_ mission: CommandemRoadmapBoard.Mission) -> String? {
        effectiveDue(own: mission.due, campaign: mission.campaignDue)
    }

    // MARK: Facts from the wire

    static func facts(_ mission: CommandemRoadmapBoard.Mission) -> Facts {
        let step = mission.step
        let landedAt = timestamp(step?.landed_at)
        let landed = landedAt != nil
            || !(step?.landed_sha ?? "").isEmpty
            || step?.step == "land" || step?.step == "done"
        let checked = step?.trust_state == "verified"
        return Facts(deadline: effectiveDue(mission), landed: landed, landedAt: landedAt,
                     checked: checked, checkedAt: checked ? timestamp(step?.checked_at) : nil)
    }

    /// A Campaign is finished when every Mission supporting it is landed and
    /// checked; its finish time is the latest of theirs. A Campaign with no
    /// Missions is not finished, since nothing shows its goal was met.
    static func campaignFacts(_ campaign: CommandemRoadmapBoard.Campaign,
                              missions: [CommandemRoadmapBoard.Mission]) -> Facts {
        let members = missions.filter { $0.project == campaign.project && $0.campaign == campaign.title }
        let memberFacts = members.map(facts)
        let landed = !memberFacts.isEmpty && memberFacts.allSatisfy(\.landed)
        let checked = !memberFacts.isEmpty && memberFacts.allSatisfy(\.checked)
        func latest(_ dates: [Date?]) -> Date? {
            dates.contains(where: { $0 == nil }) ? nil : dates.compactMap { $0 }.max()
        }
        return Facts(deadline: campaign.due, landed: landed,
                     landedAt: landed ? latest(memberFacts.map(\.landedAt)) : nil,
                     checked: checked,
                     checkedAt: checked ? latest(memberFacts.map(\.checkedAt)) : nil)
    }

    // MARK: The rule

    /// The deadline state. `deadline` is a calendar day; work is "by the
    /// deadline" when it happened before the end of that day in `calendar`.
    /// A landing or check with no recorded time is never counted late: no
    /// record shows it came after the deadline.
    static func state(_ facts: Facts, now: Date, riskDays: Int = defaultRiskDays,
                      calendar: Calendar = .current) -> State {
        guard let raw = facts.deadline, let end = dayEnd(raw, calendar: calendar) else { return .noDeadline }
        let finished = facts.landed && facts.checked
        let completion = [facts.landedAt, facts.checkedAt].compactMap { $0 }.max()
        let finishedAfterEnd = completion.map { $0 >= end } ?? false
        let riskStart = calendar.date(byAdding: .day, value: -max(0, riskDays), to: end) ?? end
        let key = (finished ? 8 : 0) | (finishedAfterEnd ? 4 : 0)
            | (now >= end ? 2 : 0) | (now >= riskStart ? 1 : 0)
        return policyStates[key]
    }

    static func state(_ mission: CommandemRoadmapBoard.Mission, now: Date,
                      riskDays: Int = defaultRiskDays, calendar: Calendar = .current) -> State {
        state(facts(mission), now: now, riskDays: riskDays, calendar: calendar)
    }

    // MARK: Plan strip counts

    struct Counts: Equatable {
        var atRisk = 0
        var late = 0
        var onTrack = 0
        var doneLate = 0
        var upcoming = 0
        /// Missions with any deadline (own or inherited).
        var withDeadline = 0
    }

    /// At risk and Late counts for the Plan tile strip. Pure; call it on the
    /// same `cards` the strip already derives from (memoize on its reload
    /// token). Missions without a deadline join no bucket.
    static func counts(_ missions: [CommandemRoadmapBoard.Mission], now: Date,
                       riskDays: Int = defaultRiskDays, calendar: Calendar = .current) -> Counts {
        var counts = Counts()
        for mission in missions {
            switch state(mission, now: now, riskDays: riskDays, calendar: calendar) {
            case .atRisk: counts.atRisk += 1
            case .late: counts.late += 1
            case .onTrack: counts.onTrack += 1
            case .doneLate: counts.doneLate += 1
            case .upcoming: counts.upcoming += 1
            case .noDeadline: continue
            }
            counts.withDeadline += 1
        }
        return counts
    }

    // MARK: Dates

    /// The first instant of a YYYY-MM-DD day in `calendar`, or nil when the
    /// text is not a real date.
    static func dayStart(_ raw: String, calendar: Calendar) -> Date? {
        let parts = raw.trimmingCharacters(in: .whitespaces).split(separator: "-", omittingEmptySubsequences: false)
        guard parts.count == 3, let y = Int(parts[0]), let m = Int(parts[1]), let d = Int(parts[2]) else { return nil }
        guard let date = calendar.date(from: DateComponents(year: y, month: m, day: d)) else { return nil }
        let back = calendar.dateComponents([.year, .month, .day], from: date)
        guard back.year == y, back.month == m, back.day == d else { return nil }
        return date
    }

    static func dayEnd(_ raw: String, calendar: Calendar) -> Date? {
        dayStart(raw, calendar: calendar).flatMap { calendar.date(byAdding: .day, value: 1, to: $0) }
    }

    static func timestamp(_ raw: String?) -> Date? {
        guard let raw, !raw.isEmpty else { return nil }
        return isoFormatter.date(from: raw) ?? isoFractional.date(from: raw)
    }

    private static let isoFormatter: ISO8601DateFormatter = {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime]
        return f
    }()

    private static let isoFractional: ISO8601DateFormatter = {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return f
    }()
}

// MARK: Timeline projection

extension PlanDeadline {
    /// One dated line on the Timeline: a Mission or a Campaign with a
    /// deadline or planned dates. Dates are day starts in the calendar used.
    struct Row: Identifiable, Equatable {
        enum Kind: Equatable { case mission, campaign }
        let id: String
        let kind: Kind
        let title: String
        let ref: String
        /// The board card id to select, for a Mission row.
        let missionKey: String?
        let plannedStart: Date?
        let plannedEnd: Date?
        let deadline: Date?
        /// The deadline came from the Mission's Campaign, not its own due.
        let deadlineInherited: Bool
        let landedAt: Date?
        let checkedAt: Date?
        let landed: Bool
        let checked: Bool
        let state: State

        /// The date the row sorts by: deadline, else planned end, else start.
        var anchor: Date? { deadline ?? plannedEnd ?? plannedStart }
    }

    /// A Mission with no dates that landed: the "Recently landed" lane.
    struct Landing: Identifiable, Equatable {
        let id: String
        let missionKey: String
        let title: String
        let ref: String
        let landedAt: Date
        let checked: Bool
    }

    struct Timeline: Equatable {
        var rows: [Row] = []
        /// Dated rows beyond `rowCap`, counted, not drawn.
        var hiddenRows = 0
        var recentlyLanded: [Landing] = []
        var hiddenLandings = 0
        /// Missions with no deadline, no planned dates and no landing time.
        var undatedCount = 0
        var counts = Counts()
        var windowStart: Date?
        var windowEnd: Date?
        var now: Date = .distantPast

        var isEmpty: Bool { rows.isEmpty && recentlyLanded.isEmpty }
    }

    /// Drawn-row caps: the Timeline is a bounded view, never one row per
    /// Mission of a 1,800-Mission fleet.
    static let rowCap = 300
    static let landingCap = 20

    /// The Timeline snapshot. Pure; the view memoizes it on card change.
    static func timeline(cards: [CommandemRoadmapBoard.Mission],
                         campaigns: [CommandemRoadmapBoard.Campaign],
                         now: Date, riskDays: Int = defaultRiskDays,
                         calendar: Calendar = .current,
                         rowCap: Int = rowCap, landingCap: Int = landingCap) -> Timeline {
        var out = Timeline(now: now)
        var rows: [Row] = []
        var landings: [Landing] = []
        func day(_ raw: String?) -> Date? { raw.flatMap { dayStart($0, calendar: calendar) } }

        let scopedProjects = Set(cards.map(\.project))
        for campaign in campaigns where scopedProjects.contains(campaign.project) {
            guard let deadline = day(campaign.due) else { continue }
            let f = campaignFacts(campaign, missions: cards)
            rows.append(Row(
                id: campaign.id, kind: .campaign, title: campaign.title,
                ref: "\(campaign.project) C\(campaign.index)", missionKey: nil,
                plannedStart: nil, plannedEnd: nil, deadline: deadline, deadlineInherited: false,
                landedAt: f.landedAt, checkedAt: f.checkedAt, landed: f.landed, checked: f.checked,
                state: state(f, now: now, riskDays: riskDays, calendar: calendar)))
        }

        for card in cards {
            let f = facts(card)
            let deadline = day(f.deadline)
            let start = day(card.plannedStart), end = day(card.plannedEnd)
            let s = state(f, now: now, riskDays: riskDays, calendar: calendar)
            switch s {
            case .atRisk: out.counts.atRisk += 1
            case .late: out.counts.late += 1
            case .onTrack: out.counts.onTrack += 1
            case .doneLate: out.counts.doneLate += 1
            case .upcoming: out.counts.upcoming += 1
            case .noDeadline: break
            }
            if s != .noDeadline { out.counts.withDeadline += 1 }
            if deadline != nil || start != nil || end != nil {
                let own = card.due?.trimmingCharacters(in: .whitespaces).isEmpty == false
                rows.append(Row(
                    id: card.id, kind: .mission, title: card.title,
                    ref: "\(card.project)#\(card.index)", missionKey: card.id,
                    plannedStart: start, plannedEnd: end, deadline: deadline,
                    deadlineInherited: deadline != nil && !own,
                    landedAt: f.landedAt, checkedAt: f.checkedAt, landed: f.landed, checked: f.checked,
                    state: s))
            } else if let landedAt = f.landedAt {
                landings.append(Landing(id: card.id, missionKey: card.id, title: card.title,
                                        ref: "\(card.project)#\(card.index)", landedAt: landedAt,
                                        checked: f.checked))
            } else {
                out.undatedCount += 1
            }
        }

        rows.sort {
            switch ($0.anchor, $1.anchor) {
            case let (a?, b?) where a != b: return a < b
            case (.some, nil): return true
            case (nil, .some): return false
            default:
                if $0.kind != $1.kind { return $0.kind == .campaign }
                return $0.ref.localizedStandardCompare($1.ref) == .orderedAscending
            }
        }
        landings.sort { $0.landedAt != $1.landedAt ? $0.landedAt > $1.landedAt : $0.ref < $1.ref }

        out.hiddenRows = max(0, rows.count - rowCap)
        out.rows = Array(rows.prefix(rowCap))
        out.hiddenLandings = max(0, landings.count - landingCap)
        out.recentlyLanded = Array(landings.prefix(landingCap))

        // The window spans every drawn date plus today, so the today line and
        // every marker are always on the axis.
        var dates: [Date] = out.rows.isEmpty ? [] : [calendar.startOfDay(for: now)]
        for row in out.rows {
            dates += [row.plannedStart, row.plannedEnd, row.deadline, row.landedAt, row.checkedAt].compactMap { $0 }
        }
        if let lo = dates.min(), let hi = dates.max() {
            out.windowStart = calendar.startOfDay(for: lo)
            out.windowEnd = calendar.date(byAdding: .day, value: 1, to: calendar.startOfDay(for: hi))
        }
        return out
    }
}
