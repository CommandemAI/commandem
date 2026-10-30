import SwiftUI

/// The per-project Roadmap pane's top-level tab (owner, 2026-10-29: "should we
/// change the roadmap to have tabs like for campaigns and missions with a
/// preference for the default tab"). A raw-String enum so the per-project map
/// (RoadmapTabPrefs) and the global default store plain, forward-compatible
/// strings -- adding a future tab (a "News" tab is already planned by a
/// follow-up lane) is a one-case addition here; an older build reading a
/// newer value it doesn't recognize falls back to the global default
/// (RoadmapTabPrefs.resolve), never crashes or silently picks the wrong tab.
enum RoadmapTab: String, CaseIterable, Identifiable, Equatable {
    case missions, campaigns
    // The follow-up this file's own doc comment anticipated (Mission:
    // m-6719091c, "Project news" committee audit): News is now the third
    // top-level tab rather than its own ResizableSections split, so the
    // roadmap gets the full pane regardless of which tab is active.
    case news

    var id: String { rawValue }

    var label: String {
        switch self {
        case .missions: return "Missions"
        case .campaigns: return "Campaigns"
        case .news: return "News"
        }
    }

    var systemImage: String {
        switch self {
        case .missions: return "checklist"
        case .campaigns: return "flag.checkered"
        case .news: return "newspaper"
        }
    }
}

/// Per-project "last tab used" memory, plus the global default a project with
/// no remembered choice falls back to.
///
/// ONE @AppStorage entry for every project's choice (not one key per
/// project): CLAUDE.md's render-performance doctrine notes that every
/// @AppStorage property in a view subscribes to ALL UserDefaults writes, so a
/// per-project key family multiplies that subscription surface for no
/// benefit when a single small JSON map says the same thing. The shape and
/// the memoized parse mirror HiddenProjects.parse (CommandemWindow.swift) --
/// the established precedent for "one raw string, parsed on read, cached by
/// the raw string itself so repeated body evaluations don't re-parse."
enum RoadmapTabPrefs {
    /// `{"<project>":"<tab rawValue>", ...}`, sorted-key JSON (deterministic,
    /// and project names can contain characters a "k=v;k2=v2" scheme would
    /// have to escape -- JSON already handles that for free, the same choice
    /// AgentModelPreferences made for its own per-provider map).
    static let perProjectKey = "commandem.roadmapTabByProject"
    /// The global fallback for a project with no remembered choice.
    static let defaultTabKey = "commandem.roadmapDefaultTab"

    // Memoized PER RAW STRING, same cache shape as HiddenProjects.parse:
    // bounded, cleared past a small size so stale raws can't accumulate.
    // Main-thread only (body + action paths).
    private static var parsedCache: [String: [String: RoadmapTab]] = [:]

    /// Parses the per-project map. A malformed string (not valid JSON, or
    /// valid JSON that isn't a `[String: String]` object) decodes to an empty
    /// map rather than throwing or crashing -- callers fall back to the
    /// global default, the same leniency every other preference value here
    /// gets. An individual entry whose stored value is not a known
    /// `RoadmapTab` rawValue (a future tab's value read by an older build) is
    /// dropped from the result, which is equivalent to "no stored choice for
    /// that project" and so falls through to the global default too.
    static func parse(_ raw: String) -> [String: RoadmapTab] {
        if let hit = parsedCache[raw] { return hit }
        var parsed: [String: RoadmapTab] = [:]
        if !raw.isEmpty, let data = raw.data(using: .utf8),
           let decoded = try? JSONDecoder().decode([String: String].self, from: data) {
            for (project, rawTab) in decoded {
                if let tab = RoadmapTab(rawValue: rawTab) { parsed[project] = tab }
            }
        }
        if parsedCache.count > 8 { parsedCache.removeAll(keepingCapacity: true) }
        parsedCache[raw] = parsed
        return parsed
    }

    static func serialize(_ map: [String: RoadmapTab]) -> String {
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys]
        let strMap = map.mapValues { $0.rawValue }
        guard let data = try? encoder.encode(strMap) else { return "" }
        return String(decoding: data, as: UTF8.self)
    }

    /// Resolves the effective tab for `project`: its own remembered choice if
    /// one exists and is recognized, else the global default (itself
    /// defaulting to `.missions` if that preference is empty/unrecognized --
    /// a stale/invalid preference value never hard-fails this, matching the
    /// `recall_scope` precedent in CLAUDE.md: "a hand-edited, invalid
    /// preference value degrades to the default rather than erroring").
    static func resolve(project: String, mapRaw: String, defaultRaw: String) -> RoadmapTab {
        if let tab = parse(mapRaw)[project] { return tab }
        return RoadmapTab(rawValue: defaultRaw) ?? .missions
    }

    /// Returns the map with `project` set to `tab`, serialized. Callers write
    /// this back to the @AppStorage-backed raw string ONLY when the user
    /// actually switches tabs (never on render) -- see RoadmapView.selectTab.
    static func updating(_ mapRaw: String, project: String, tab: RoadmapTab) -> String {
        var map = parse(mapRaw)
        map[project] = tab
        return serialize(map)
    }
}

// MARK: - Campaigns tab row model

/// One row the Campaigns tab renders: title/status/why/theater/progress, plus
/// the campaign's own in-flight ("now") missions so the row can link straight
/// to them -- the same "goal, then the work supporting it" shape
/// `campaignsDoc`'s card already proved out for the combined view.
///
/// Deliberately a plain value type decoupled from any View: CampaignTabRow.rows
/// below is a pure function of (campaigns, display, missions) that a test can
/// call with no SwiftUI involved (CampaignTabRowModelTests), and the Equatable
/// conformance is what lets CampaignTabRowView skip its body when nothing this
/// row renders actually changed (CLAUDE.md: "equatable row structs ... not
/// methods on the pane").
struct CampaignTabRow: Identifiable, Equatable {
    struct MissionRef: Identifiable, Equatable {
        let index: Int
        let title: String
        var id: Int { index }
    }

    /// Stable across reorders when the manifest has an id; a positional
    /// fallback (index + title) otherwise, matching RoadmapCampaign's own
    /// "stableID may be absent on an older manifest" reality.
    var id: String
    /// The campaign's STORED index into the live `campaigns` array -- not its
    /// display position -- so actions (status cycle, pin, remove, open
    /// detail) address the same campaign `--set-campaign N` would.
    var index: Int
    var title: String
    /// Raw status string ("now"/"next"/"later"/"done"); unset campaigns
    /// default to "next", matching campaignsDoc's own default.
    var status: String
    var why: String?
    var theater: String?
    var missionsDone: Int
    var missionsTotal: Int
    var pinned: Bool
    /// Up to 3 in-flight ("now") missions aligned to this campaign, same cap
    /// campaignsDoc uses.
    var inFlight: [MissionRef]
    /// Remaining aligned, not-done, not-"now" missions -- shown as a count,
    /// not named (campaignsDoc's "N queued" line).
    var queuedCount: Int

    /// Pure mapping from the decoded manifest campaigns (in `display` order)
    /// to the rows this tab renders. Out-of-range display indices are
    /// skipped rather than crashing -- `display` is computed separately from
    /// `campaigns` (campaignDisplay sorts by status), so a stale ordering
    /// must degrade the same way campaignsDoc's own `testStaleDisplayIndicesAreSkipped`
    /// pins.
    static func rows(_ campaigns: [RoadmapCampaign], display: [Int],
                      missions: [RoadmapMission]) -> [CampaignTabRow] {
        display.compactMap { i -> CampaignTabRow? in
            guard campaigns.indices.contains(i) else { return nil }
            let c = campaigns[i]
            let mine = missions.enumerated().filter {
                ($0.element.campaign ?? "") == c.title && $0.element.status != "done"
            }
            let now = mine.filter { $0.element.status == "now" }
            let inFlight = now.prefix(3).map { MissionRef(index: $0.offset, title: $0.element.title) }
            let queued = max(0, mine.count - now.count)
            return CampaignTabRow(
                id: c.stableID ?? "\(i)#\(c.title)", index: i, title: c.title,
                status: c.status ?? "next", why: c.why, theater: c.theater,
                missionsDone: c.missions_done ?? 0, missionsTotal: c.missions_total ?? 0,
                pinned: c.pinned ?? false, inFlight: Array(inFlight), queuedCount: queued)
        }
    }
}

/// A small, reusable status pill for a campaign row -- the Campaigns tab's
/// own copy of RoadmapView.statusBadge, which is an instance method (it reads
/// the density pref) and so isn't reachable from a standalone row View. Not
/// density-scaled: the Campaigns tab's list is short by construction (the
/// render-performance doctrine's own "a short, shallow list does not need
/// converting" exception already covers it), so this stays the simple,
/// fixed-size spelling the pre-port `campaignRow` used.
private func campaignStatusPill(_ status: String) -> some View {
    let color = MissionStatusPalette.color(status)
    let text = (status == "later" ? "LATER" : status.uppercased())
    return Text(text)
        .font(.system(size: 10, weight: .bold))
        .padding(.horizontal, 6).padding(.vertical, 3)
        .background(color.opacity(0.16), in: Capsule())
        .foregroundStyle(color)
}

/// One Campaigns-tab row. Equatable over `row` + `busy` alone (== over value
/// data, closures excluded by design -- CLAUDE.md's render-performance
/// doctrine, the ChatMessageRow/MissionStageRow precedent).
struct CampaignTabRowView: View, Equatable {
    let row: CampaignTabRow
    var busy: Bool = false
    let onCycleStatus: () -> Void
    let onSetStatus: (String) -> Void
    let onOpenMission: (Int) -> Void
    let onOpenDetail: () -> Void
    let onTogglePin: () -> Void
    let onRemove: () -> Void
    let onWorkInChat: () -> Void
    let onViewInMissions: () -> Void

    static func == (a: CampaignTabRowView, b: CampaignTabRowView) -> Bool {
        a.row == b.row && a.busy == b.busy
    }

    private static let statuses = ["now", "next", "later", "done"]

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: Space.sm) {
                Button(action: onCycleStatus) { campaignStatusPill(row.status) }
                    .buttonStyle(.plain)
                    .help("Click to cycle now → next → later → done; right-click to pick directly")
                    .contextMenu {
                        ForEach(Self.statuses, id: \.self) { s in
                            Button { onSetStatus(s) } label: {
                                menuCheck(s.capitalized, selected: row.status == s)
                            }
                        }
                    }
                Text("C\(row.index + 1)").font(.caption.monospacedDigit().weight(.bold))
                    .foregroundStyle(Color.accentColor)
                Button(action: onOpenDetail) {
                    Text(row.title).font(.callout.weight(.semibold)).lineLimit(1)
                }
                .buttonStyle(.plain)
                .help("Open campaign detail")
                if row.pinned {
                    Image(systemName: "star.fill").font(.caption2).foregroundStyle(.orange)
                }
                Spacer(minLength: 4)
                if row.missionsTotal > 0 {
                    Text("\(row.missionsDone)/\(row.missionsTotal)")
                        .font(.caption2.monospacedDigit()).foregroundStyle(.secondary)
                }
                Button(action: onTogglePin) {
                    Image(systemName: row.pinned ? "pin.fill" : "pin")
                }
                .buttonStyle(.borderless)
                .help(row.pinned ? "Unpin" : "Pin")
                Button(action: onWorkInChat) {
                    Image(systemName: ConversationLanguage.workInChatIcon)
                }
                .buttonStyle(.borderless)
                .help(ConversationLanguage.workInChat)
                Button(action: onRemove) {
                    Image(systemName: "trash")
                }
                .buttonStyle(.borderless)
                .foregroundStyle(.red)
                .disabled(busy)
                .help("Remove this campaign (its missions become unaligned, not deleted)")
            }
            if row.missionsTotal > 0 {
                ProgressView(value: Double(row.missionsDone), total: Double(max(row.missionsTotal, 1)))
                    .tint(StatusPalette.good)
            }
            if let theater = row.theater, !theater.isEmpty {
                Text("Theater: \(theater)").font(.caption2).foregroundStyle(.secondary)
            }
            if let why = row.why, !why.isEmpty {
                Text(why).font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if !row.inFlight.isEmpty || row.queuedCount > 0 {
                VStack(alignment: .leading, spacing: 3) {
                    ForEach(row.inFlight) { m in
                        Button { onOpenMission(m.index) } label: {
                            HStack(spacing: 5) {
                                Circle().fill(StatusPalette.info).frame(width: 5, height: 5)
                                Text(m.title).font(.caption).lineLimit(1).foregroundStyle(.primary)
                                Spacer(minLength: 0)
                            }
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .help("In flight — click to edit this mission")
                    }
                    if row.queuedCount > 0 {
                        Text("\(row.queuedCount) queued").font(.caption2).foregroundStyle(.tertiary)
                    }
                }
            }
            // The explicit "jump to Missions, filtered to this campaign"
            // affordance the spec asks for -- distinct from the in-flight
            // links above (which open ONE mission's detail sheet regardless
            // of tab): this switches the pane to the Missions tab and filters
            // its list to every mission aligned to this campaign, via the
            // mission search field's existing campaign-aware match
            // (RoadmapView.missionMatches already matches a query against
            // `m.campaign`), so no new filter machinery was needed.
            Button(action: onViewInMissions) {
                Label("View in Missions", systemImage: "arrow.right.circle")
            }
            .buttonStyle(.borderless)
            .font(.caption2)
        }
        .padding(Space.sm)
        .themedSurface(.elevated, fallback: Color.secondary.opacity(0.06),
                       in: RoundedRectangle(cornerRadius: Radius.sm))
    }
}
