import Foundation

/// Runtime-only PID/birth cohort. No executable, argv, transcript or task text.
/// Each successful idle turn-end recording replaces the entire prior cohort.
enum RelaunchIdleBaseline {
    typealias Identity = RelaunchProcessCensus.Identity
    typealias Observation = RelaunchProcessCensus.Observation
    static let maximumDescendants = 4096
    struct Baseline: Equatable, Sendable {
        let proxy: Identity
        let primary: Identity
        let descendants: Set<Identity>
    }

    static func capture(_ observation: Observation) -> Baseline? {
        guard let rows = checkedRows(observation) else { return nil }
        let direct = rows.values.filter { $0.live && $0.ppid == observation.proxy.pid }
        guard direct.count == 1, let primary = direct.first else { return nil }
        return Baseline(proxy: observation.proxy, primary: primary.identity,
            descendants: Set(rows.values.filter(\.live).map(\.identity)))
    }

    /// nil means unknown and requires a decision. A new PID OR a reused PID
    /// with a different birth counts as new work; resident runtime helpers
    /// present in this exact process's last idle cohort do not count as new.
    static func workCount(baseline: Baseline?, current: Observation?) -> Int? {
        guard let baseline, let current, baseline.proxy == current.proxy,
              baseline.proxy.valid, baseline.primary.valid,
              baseline.primary.pid != baseline.proxy.pid,
              baseline.descendants.count <= maximumDescendants,
              baseline.descendants.contains(baseline.primary),
              let rows = checkedRows(current), let primary = rows[baseline.primary.pid],
              primary.live, primary.ppid == current.proxy.pid,
              primary.identity == baseline.primary else { return nil }
        let live = Set(rows.values.filter(\.live).map(\.identity))
        return live.subtracting(baseline.descendants).count
    }

    private static func checkedRows(_ observation: Observation) -> [Int32: RelaunchProcessCensus.Row]? {
        guard observation.proxy.valid, observation.descendants.count <= maximumDescendants else { return nil }
        var rows: [Int32: RelaunchProcessCensus.Row] = [:], children: [Int32: [Int32]] = [:]
        for row in observation.descendants {
            guard row.identity.valid, row.ppid >= 0, row.pid != observation.proxy.pid,
                  rows.updateValue(row, forKey: row.pid) == nil else { return nil }
            children[row.ppid, default: []].append(row.pid)
        }
        var seen: Set<Int32> = [], pending = children[observation.proxy.pid] ?? []
        while let pid = pending.popLast() {
            guard seen.insert(pid).inserted else { return nil }
            pending.append(contentsOf: children[pid] ?? [])
        }
        return seen.count == rows.count ? rows : nil
    }
}
