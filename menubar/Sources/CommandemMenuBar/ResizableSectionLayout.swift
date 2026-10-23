import Foundation

struct ResizableSectionSpec: Equatable {
    let id: String
    let minHeight: CGFloat
    let collapsedHeight: CGFloat
    let defaultFraction: Double
    let collapsible: Bool

    init(id: String, minHeight: CGFloat = 80, collapsedHeight: CGFloat = 28,
         defaultFraction: Double = 1, collapsible: Bool = false) {
        self.id = id; self.minHeight = minHeight; self.collapsedHeight = collapsedHeight
        self.defaultFraction = defaultFraction; self.collapsible = collapsible
    }
}

/// Fractions describe expanded intent, including while a section is collapsed.
/// A temporary small window changes allocations, never these persisted values.
struct ResizableSectionState: Codable, Equatable, Sendable {
    let id: String
    var fraction: Double
    var collapsed: Bool
    var restoreFraction: Double

    init(id: String, fraction: Double, collapsed: Bool = false, restoreFraction: Double? = nil) {
        self.id = id; self.fraction = fraction; self.collapsed = collapsed
        self.restoreFraction = restoreFraction ?? fraction
    }
}

enum ResizableSectionLayout {
    private static func positive(_ value: Double, fallback: Double = 1) -> Double {
        value.isFinite && value > 0 && value <= 1 ? max(value, Double.leastNormalMagnitude) : fallback
    }
    private static func length(_ value: CGFloat) -> CGFloat { value.isFinite ? max(0, value) : 0 }

    static func normalized(specs: [ResizableSectionSpec], saved: [ResizableSectionState]) -> [ResizableSectionState] {
        guard !specs.isEmpty else { return [] }
        var byID: [String: ResizableSectionState] = [:]
        for state in saved where byID[state.id] == nil { byID[state.id] = state }
        let defaults = specs.map { positive($0.defaultFraction) }
        let defaultTotal = defaults.reduce(0, +)
        var result = specs.enumerated().map { index, spec -> ResizableSectionState in
            let fallback = defaults[index] / defaultTotal
            let old = byID[spec.id]
            return .init(id: spec.id, fraction: positive(old?.fraction ?? fallback, fallback: fallback),
                         collapsed: spec.collapsible && (old?.collapsed ?? false),
                         restoreFraction: positive(old?.restoreFraction ?? fallback, fallback: fallback))
        }
        let total = result.reduce(0) { $0 + $1.fraction }
        for index in result.indices { result[index].fraction /= total }
        // Always leave one viewport owning the remaining space. Malformed saved
        // all-collapsed states deterministically restore the last section.
        if result.allSatisfy(\.collapsed) { result[result.count - 1].collapsed = false }
        return result
    }

    static func sizes(available: CGFloat, divider: CGFloat, specs: [ResizableSectionSpec],
                      states: [ResizableSectionState]) -> [CGFloat] {
        guard !specs.isEmpty else { return [] }
        let values = normalized(specs: specs, saved: states)
        let budget = max(0, length(available) - length(divider) * CGFloat(max(0, specs.count - 1)))
        let minima = specs.enumerated().map { index, spec in
            length(values[index].collapsed ? spec.collapsedHeight : spec.minHeight)
        }
        let minimumTotal = minima.reduce(0, +)
        if minimumTotal > budget {
            // Infeasible minima temporarily share the available budget. Do not
            // return a mutated state or persist these squeezed allocations.
            let largest = minima.max() ?? 0
            let weights = minima.map { largest > 0 ? $0 / largest : 0 }
            let weightTotal = weights.reduce(0, +)
            return weights.map { weightTotal > 0 ? budget * ($0 / weightTotal) : 0 }
        }
        var result = Array(repeating: CGFloat.zero, count: specs.count)
        var remaining = budget
        var flexible: [Int] = []
        for index in specs.indices {
            if values[index].collapsed { result[index] = minima[index]; remaining -= minima[index] }
            else { flexible.append(index) }
        }
        // Weighted water filling: pin violated minima, then redistribute only
        // the remainder. This respects every minimum whenever they can fit.
        while !flexible.isEmpty {
            let total = flexible.reduce(0) { $0 + values[$1].fraction }
            let pinned = flexible.filter { remaining * CGFloat(values[$0].fraction / total) < minima[$0] }
            if pinned.isEmpty {
                for index in flexible { result[index] = remaining * CGFloat(values[index].fraction / total) }
                break
            }
            for index in pinned { result[index] = minima[index]; remaining -= minima[index] }
            flexible.removeAll { pinned.contains($0) }
        }
        return result
    }

    /// `to` is the divider's absolute leading edge from the top, including all
    /// preceding divider thicknesses. Only the adjacent pair changes actual
    /// heights. If minima were binding, rebase expanded intent weights to the
    /// desired actual heights so a global reallocation cannot move other frames.
    static func movingDivider(index: Int, to: CGFloat, available: CGFloat, divider: CGFloat,
                              specs: [ResizableSectionSpec], states: [ResizableSectionState]) -> [ResizableSectionState] {
        let values = normalized(specs: specs, saved: states)
        guard index >= 0, index + 1 < specs.count, to.isFinite else { return values }
        let heights = sizes(available: available, divider: divider, specs: specs, states: values)
        let pairHeight = heights[index] + heights[index + 1]
        guard pairHeight > 0 else { return values }
        let origin = heights.prefix(index).reduce(0, +) + CGFloat(index) * length(divider)
        var first = min(max(0, to - origin), pairHeight)
        let minimumFirst = length(specs[index].minHeight)
        let minimumSecond = length(specs[index + 1].minHeight)
        if first < minimumFirst, specs[index].collapsible {
            if !values[index].collapsed {
                return togglingCollapse(index: index, available: available, divider: divider, specs: specs, states: values)
            }
            return values
        }
        if pairHeight - first < minimumSecond, specs[index + 1].collapsible {
            if !values[index + 1].collapsed {
                return togglingCollapse(index: index + 1, available: available, divider: divider, specs: specs, states: values)
            }
            return values
        }
        guard pairHeight >= minimumFirst + minimumSecond else { return values }
        first = min(max(first, minimumFirst), pairHeight - minimumSecond)
        guard abs(first - heights[index]) > 0.000001 || values[index].collapsed || values[index + 1].collapsed else {
            return values
        }
        return rebasedPair(index: index, first: first, heights: heights, specs: specs, states: values)
    }

    /// A manual move/reset may rebase expanded weights to actual frame shares
    /// when minima bind. Window sizing never calls this and retains user intent.
    private static func rebasedPair(index: Int, first: CGFloat, heights: [CGFloat],
                                    specs: [ResizableSectionSpec], states: [ResizableSectionState]) -> [ResizableSectionState] {
        var values = states
        let pairHeight = heights[index] + heights[index + 1]
        var desired = heights
        desired[index] = first; desired[index + 1] = pairHeight - first
        for item in [index, index + 1] {
            values[item].collapsed = false
        }
        let expanded = values.indices.filter { !values[$0].collapsed }
        let expandedHeight = expanded.reduce(CGFloat.zero) { $0 + desired[$1] }
        let expandedShare = expanded.reduce(0.0) { $0 + values[$1].fraction }
        guard expandedHeight > 0 else { return states }
        for item in expanded {
            values[item].fraction = expandedShare * Double(desired[item] / expandedHeight)
            values[item].restoreFraction = values[item].fraction
        }
        return normalized(specs: specs, saved: values)
    }

    static func resetDivider(index: Int, available: CGFloat, divider: CGFloat,
                             specs: [ResizableSectionSpec], states: [ResizableSectionState]) -> [ResizableSectionState] {
        let values = normalized(specs: specs, saved: states)
        guard index >= 0, index + 1 < specs.count else { return values }
        let heights = sizes(available: available, divider: divider, specs: specs, states: values)
        let pairHeight = heights[index] + heights[index + 1]
        let minimumFirst = length(specs[index].minHeight)
        let minimumSecond = length(specs[index + 1].minHeight)
        // Reset cannot steal a third section's space to expand an infeasible
        // pair. Collapse/restore remains a separate deliberate interaction.
        guard pairHeight > 0, pairHeight >= minimumFirst + minimumSecond else { return values }
        let first = positive(specs[index].defaultFraction)
        let second = positive(specs[index + 1].defaultFraction)
        let desired = min(max(pairHeight * CGFloat(first / (first + second)), minimumFirst), pairHeight - minimumSecond)
        guard abs(desired - heights[index]) > 0.000001 || values[index].collapsed || values[index + 1].collapsed else {
            return values
        }
        return rebasedPair(index: index, first: desired, heights: heights, specs: specs, states: values)
    }

    static func togglingCollapse(index: Int, available: CGFloat, divider: CGFloat,
                                specs: [ResizableSectionSpec], states: [ResizableSectionState]) -> [ResizableSectionState] {
        var values = normalized(specs: specs, saved: states)
        guard values.indices.contains(index), specs[index].collapsible else { return values }
        if values[index].collapsed {
            values[index].collapsed = false
            values[index].fraction = positive(values[index].restoreFraction, fallback: values[index].fraction)
        } else {
            guard values.filter({ !$0.collapsed }).count > 1 else { return values }
            values[index].restoreFraction = values[index].fraction
            values[index].collapsed = true
        }
        return normalized(specs: specs, saved: values)
    }
}
