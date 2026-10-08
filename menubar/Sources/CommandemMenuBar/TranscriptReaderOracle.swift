import Foundation

/// A reader is a message plus its position in the viewport, not an estimated
/// LazyVStack document offset. Used only by the isolated acceptance instrument.
enum TranscriptReaderOracle {
    struct Row: Codable, Equatable {
        var id: UUID
        var minY: Double
        var maxY: Double
    }

    struct Anchor: Codable, Equatable {
        var id: UUID
        var offset: Double
    }

    enum Invalid: Error { case geometry, missingAnchor }

    static func validate(_ rows: [Row], origin: Double, height: Double) throws {
        guard origin.isFinite, height.isFinite, height > 0,
              (origin + height).isFinite,
              Set(rows.map(\.id)).count == rows.count,
              rows.allSatisfy({ $0.minY.isFinite && $0.maxY.isFinite && $0.maxY > $0.minY })
        else { throw Invalid.geometry }
    }

    static func capture(_ rows: [Row], origin: Double, height: Double) throws -> Anchor {
        try validate(rows, origin: origin, height: height)
        guard let row = rows.filter({ $0.maxY > origin && $0.minY < origin + height })
            .sorted(by: { $0.minY == $1.minY ? $0.id.uuidString < $1.id.uuidString : $0.minY < $1.minY }).first
        else { throw Invalid.missingAnchor }
        return Anchor(id: row.id, offset: row.minY - origin)
    }

    static func preserves(_ anchor: Anchor, rows: [Row], origin: Double,
                          height: Double, tolerance: Double = 2) throws -> Bool {
        try validate(rows, origin: origin, height: height)
        guard anchor.offset.isFinite, tolerance.isFinite, tolerance >= 0,
              let row = rows.first(where: { $0.id == anchor.id })
        else { throw Invalid.missingAnchor }
        return row.maxY > origin && row.minY < origin + height
            && abs(row.minY - origin - anchor.offset) <= tolerance
    }

    static func atLatest(_ id: UUID, rows: [Row], origin: Double,
                         height: Double, tolerance: Double = 24) throws -> Bool {
        try validate(rows, origin: origin, height: height)
        guard tolerance.isFinite, tolerance >= 0,
              let row = rows.first(where: { $0.id == id })
        else { throw Invalid.missingAnchor }
        return row.maxY > origin && row.minY < origin + height
            && row.maxY <= origin + height + tolerance
    }
}
