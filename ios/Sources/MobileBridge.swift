import Foundation

// The Bridge root tab: GET /api/bridge (cmd/commandem/web_bridge.go), the same
// four counts and capped project cards the web Bridge draws. Counts are
// computed in Go; this file only decodes and words them. The one rule that
// matters is shared with web/src/format/bridge.ts: unknown is never zero, and
// a failed read never looks like an empty one.

struct BridgeTile: Codable, Equatable {
    var id: String
    var label: String
    /// "ok" is exact, "partial" a lower bound, "unknown" a failed read.
    var state: String
    /// nil when unknown.
    var value: Int?
    var detail: String
    var help: String
    var reason: String?
}

struct BridgeRow: Codable, Equatable {
    var kind: String
    var itemKind: String?
    var title: String
    var detail: String?
    var age: String?
    var runID: String?
    var node: String?

    enum CodingKeys: String, CodingKey {
        case kind, title, detail, age, node
        case itemKind = "item_kind"
        case runID = "run_id"
    }
}

struct BridgeCard: Codable, Equatable {
    var project: String
    var waiting: Int?
    var running: Int?
    var queued: Int?
    var failed: Int?
    var rows: [BridgeRow]
    var rowsTotal: Int

    enum CodingKeys: String, CodingKey {
        case project, waiting, running, queued, failed, rows
        case rowsTotal = "rows_total"
    }
}

struct BridgeSource: Codable, Equatable {
    var status: String
    var error: String?
}

struct BridgeResponse: Codable, Equatable {
    var generatedAt: String
    var tiles: [BridgeTile]
    var cards: [BridgeCard]
    var cardsTotal: Int
    var cardCap: Int
    var rowCap: Int
    var sources: [String: BridgeSource]
    var stale: Bool?

    enum CodingKeys: String, CodingKey {
        case tiles, cards, sources, stale
        case generatedAt = "generated_at"
        case cardsTotal = "cards_total"
        case cardCap = "card_cap"
        case rowCap = "row_cap"
    }
}

// Go writes a nil slice as null and may add fields later; decode leniently.
extension BridgeCard {
    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        project = try c.decode(String.self, forKey: .project)
        waiting = try c.decodeIfPresent(Int.self, forKey: .waiting)
        running = try c.decodeIfPresent(Int.self, forKey: .running)
        queued = try c.decodeIfPresent(Int.self, forKey: .queued)
        failed = try c.decodeIfPresent(Int.self, forKey: .failed)
        rows = try c.decodeIfPresent([BridgeRow].self, forKey: .rows) ?? []
        rowsTotal = try c.decodeIfPresent(Int.self, forKey: .rowsTotal) ?? rows.count
    }
}

extension BridgeResponse {
    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        generatedAt = try c.decodeIfPresent(String.self, forKey: .generatedAt) ?? ""
        tiles = try c.decodeIfPresent([BridgeTile].self, forKey: .tiles) ?? []
        cards = try c.decodeIfPresent([BridgeCard].self, forKey: .cards) ?? []
        cardsTotal = try c.decodeIfPresent(Int.self, forKey: .cardsTotal) ?? cards.count
        cardCap = try c.decodeIfPresent(Int.self, forKey: .cardCap) ?? 6
        rowCap = try c.decodeIfPresent(Int.self, forKey: .rowCap) ?? 3
        sources = try c.decodeIfPresent([String: BridgeSource].self, forKey: .sources) ?? [:]
        stale = try c.decodeIfPresent(Bool.self, forKey: .stale)
    }
}

/// Where the read stands. `stale` is a failed poll over older data.
enum MobileBridgeReadPhase: Equatable {
    case loading, failed, ok, stale

    init(hasData: Bool, hasError: Bool) {
        if hasData { self = hasError ? .stale : .ok } else { self = hasError ? .failed : .loading }
    }
}

enum MobileBridgeTone: Equatable { case needs, failed, neutral, quiet, unknown, loading }

struct MobileBridgeTileView: Equatable {
    var id: String
    var label: String
    var value: String
    var detail: String
    var help: String
    var tone: MobileBridgeTone
}

struct MobileBridgeChip: Equatable {
    var text: String
    var tone: MobileBridgeTone
}

struct MobileBridgeRowView: Equatable {
    var kindLabel: String
    var title: String
    var meta: String
}

struct MobileBridgeCardView: Equatable {
    var project: String
    var chips: [MobileBridgeChip]
    var rows: [MobileBridgeRowView]
    var hiddenRows: Int
    var hasWaiting: Bool
    /// A nil count is unknown, so the Fleet link stays: it may have runs.
    var hasRuns: Bool
}

/// Everything the Bridge screen draws, derived from one read.
struct MobileBridgeScreen: Equatable {
    static let tileDefs: [(id: String, label: String)] = [
        ("waiting", "Decisions"), ("running", "Running"),
        ("queued", "Queued"), ("failed", "Failed, last 24h"),
    ]
    static let unknownText = "Unknown"
    static let loadingText = "..."

    let tiles: [MobileBridgeTileView]
    let notes: [String]
    let cards: [MobileBridgeCardView]
    let failureMessage: String?
    let staleMessage: String?
    let emptyMessage: String?
    let moreMessage: String?
    let hasData: Bool

    init(data: BridgeResponse?, phase: MobileBridgeReadPhase, error: String?, filter: String) {
        hasData = data != nil
        tiles = Self.tileDefs.map { def in
            Self.tileView(id: def.id, label: def.label, tile: data?.tiles.first { $0.id == def.id },
                          phase: phase, error: error)
        }
        let notes = Self.notes(data)
        self.notes = notes
        failureMessage = phase == .failed
            ? "The Bridge could not be read: \(error ?? "no reason given"). The counts above are unknown, not zero." : nil
        staleMessage = phase == .stale && error != nil
            ? "The last read failed (\(error ?? "")). Showing the last counts that were read." : nil

        let q = filter.trimmingCharacters(in: .whitespaces).lowercased()
        let all = data?.cards ?? []
        let shown = all.filter { q.isEmpty || $0.project.lowercased().contains(q) }
        cards = shown.map(Self.cardView)
        let total = data?.cardsTotal ?? all.count
        if data == nil {
            emptyMessage = nil
        } else if total == 0 {
            emptyMessage = notes.isEmpty ? "Nothing is running or waiting."
                : "No active project was found in what could be read."
        } else if shown.isEmpty {
            emptyMessage = "No active project matches \"\(filter.trimmingCharacters(in: .whitespaces))\"."
        } else {
            emptyMessage = nil
        }
        moreMessage = total > all.count ? "Showing \(all.count) of \(total) active projects." : nil
    }

    /// A count the server vouched for, or nil. A nil value is unknown whatever
    /// `state` says, and state "unknown" is unknown whatever `value` says.
    static func knownCount(_ tile: BridgeTile?) -> Int? {
        guard let tile, tile.state == "ok" || tile.state == "partial",
              let v = tile.value, v >= 0 else { return nil }
        return v
    }

    static func tileView(id: String, label defaultLabel: String, tile: BridgeTile?,
                         phase: MobileBridgeReadPhase, error: String?) -> MobileBridgeTileView {
        let label = (tile?.label.isEmpty == false ? tile?.label : nil) ?? defaultLabel
        guard let tile else {
            if phase == .loading {
                return .init(id: id, label: label, value: loadingText, detail: "Reading",
                             help: "Not read yet.", tone: .loading)
            }
            return .init(id: id, label: label, value: unknownText, detail: "Could not be read",
                         help: error.map { "The Bridge could not be read: \($0)" } ?? "The server did not report this count.",
                         tone: .unknown)
        }
        guard let n = knownCount(tile) else {
            let why = tile.reason.map { " \($0)" } ?? ""
            let help = (tile.help + why).trimmingCharacters(in: .whitespaces)
            return .init(id: id, label: label, value: unknownText,
                         detail: tile.state == "unknown" && !tile.detail.isEmpty ? tile.detail : "Could not be read",
                         help: help.isEmpty ? "The count is unknown, not zero." : help, tone: .unknown)
        }
        let partial = tile.state == "partial"
        let tone: MobileBridgeTone = n == 0 && !partial ? .quiet : id == "waiting" ? .needs : id == "failed" ? .failed : .neutral
        let extra = partial ? tile.reason.map { " \($0)" } ?? "" : ""
        return .init(id: id, label: label, value: partial ? "\(n)+" : "\(n)", detail: tile.detail,
                     help: (tile.help + extra).trimmingCharacters(in: .whitespaces), tone: tone)
    }

    /// Every tile that is not an exact count says why, once. Running and
    /// Queued share a source, so their reason is merged.
    static func notes(_ data: BridgeResponse?) -> [String] {
        var out: [String] = []
        var seen = Set<String>()
        for tile in data?.tiles ?? [] {
            guard tile.state != "ok", let reason = tile.reason, !reason.isEmpty else { continue }
            let shared = tile.id == "running" || tile.id == "queued"
            let key = shared ? "runs" : tile.id
            guard seen.insert(key).inserted else { continue }
            let subject = shared ? "Running and Queued" : tile.label
            out.append(tile.state == "partial"
                ? "\(subject) may be incomplete. \(reason)"
                : "\(subject) \(shared ? "are" : "is") unknown, not zero. \(reason)")
        }
        return out
    }

    /// A card's count chip: nil count is unknown, a zero is left off.
    static func chip(_ noun: String, _ count: Int?, singular: String? = nil, tone: MobileBridgeTone) -> MobileBridgeChip? {
        guard let count else { return .init(text: "\(noun): unknown", tone: .unknown) }
        return count == 0 ? nil : .init(text: "\(count) \(count == 1 ? (singular ?? noun) : noun)", tone: tone)
    }

    static func cardView(_ card: BridgeCard) -> MobileBridgeCardView {
        let kinds = ["waiting": "Decisions", "running": "Running", "queued": "Queued", "failed": "Failed"]
        let chips = [
            chip("decisions", card.waiting, singular: "decision", tone: .needs), chip("running", card.running, tone: .neutral),
            chip("queued", card.queued, tone: .neutral), chip("failed in 24h", card.failed, tone: .failed),
        ].compactMap { $0 }
        let rows = card.rows.map { row in
            MobileBridgeRowView(
                kindLabel: kinds[row.kind] ?? row.kind,
                title: MobilePreviewText.plain(row.title).isEmpty ? "Untitled run" : MobilePreviewText.plain(row.title),
                meta: [row.detail.map(MobilePreviewText.plain), row.age, row.node.map { "on \($0)" }]
                    .compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " \u{00B7} "))
        }
        return MobileBridgeCardView(
            project: card.project, chips: chips, rows: rows,
            hiddenRows: max(0, card.rowsTotal - card.rows.count),
            hasWaiting: (card.waiting ?? 0) > 0,
            hasRuns: card.running != 0 || card.queued != 0 || card.failed != 0)
    }
}

/// One poll owner for the screen. The fetch is injected so the load rules
/// are testable without a server.
@MainActor
final class MobileBridgeModel: ObservableObject {
    @Published private(set) var data: BridgeResponse?
    @Published private(set) var error: String?

    var phase: MobileBridgeReadPhase { .init(hasData: data != nil, hasError: error != nil) }

    func reset() { data = nil; error = nil }

    func refresh(_ fetch: () async throws -> BridgeResponse) async {
        do {
            let next = try await fetch()
            guard !Task.isCancelled else { return }
            data = next
            error = nil
        } catch {
            guard !Task.isCancelled, !(error is CancellationError) else { return }
            self.error = MobileReadFailure.reason(for: error)
        }
    }
}
