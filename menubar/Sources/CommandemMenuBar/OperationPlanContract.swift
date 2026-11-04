import AppKit
import CoreFoundation
import Foundation

/// A passive view of the Go planner response. Admission, routing and quota
/// arithmetic remain in the command; this type neither saves nor starts work.
enum OperationPlanContract {
    static let maximumBytes = 2 * 1024 * 1024
    struct Response {
        let staged: Bool
        let operationID: String
        let document: NSAttributedString
        let hiddenCharacters: Int
        init(staged: Bool, operationID: String, document: NSAttributedString, hiddenCharacters: Int = 0) {
            self.staged = staged
            self.operationID = operationID
            self.document = document
            self.hiddenCharacters = hiddenCharacters
        }
    }
    enum Invalid: Error { case response, oversized, selection, schema, authority }

    /// The caller admits the set with OperationPlanSelection.sorted first.
    static func arguments(items: [OperationPlanSelection.Item], stage: Bool) -> [String] {
        var result = ["op", "plan", "--json"]
        for item in items.sorted(by: { $0.ref < $1.ref }) { result += ["--mission", item.ref] }
        if stage { result.append("--stage") }
        return result
    }

    static func decode(_ output: String, expectStaged: Bool,
                       selected: [OperationPlanSelection.Item]) throws -> Response {
        // Check encoded extent before allocating JSON Data or parsing it.
        guard output.utf8.count <= maximumBytes else { throw Invalid.oversized }
        guard Set(selected).count == selected.count,
              let admitted = try? OperationPlanSelection.sorted(Set(selected)) else { throw Invalid.selection }
        let selection = Dictionary(uniqueKeysWithValues: admitted.map { ($0.ref, $0) })
        let root = try object(JSONSerialization.jsonObject(with: Data(output.utf8)))
        let plan = try object(root["plan"])
        let staged = try boolean(plan["staged"])
        guard staged == expectStaged else { throw Invalid.authority }
        let operation = try object(plan["operation"])
        let schema = try integer(operation["schema_version"])
        guard (1...5).contains(schema) else { throw Invalid.schema }
        guard try string(operation["status"]) == "draft",
              (try optionalInteger(operation["route_version"]) ?? 0) == 0,
              (try number(operation["spent_usd"])) == 0 else { throw Invalid.authority }
        for key in ["stop_requested", "kill_requested", "paused_at", "ended_at"] {
            if let value = operation[key], !(value is NSNull) { throw Invalid.authority }
        }
        let operationID = try string(operation["id"])
        guard operationID.utf8.count <= 128,
              operationID.range(of: "^op-[0-9]{10}-[0-9a-f]{12}$", options: .regularExpression) != nil else { throw Invalid.response }
        let sizing = try object(plan["sizing"])
        let runs = try integer(sizing["runs_per_week"])
        let assumption = try nonnegative(sizing["assumed_cost_per_lane_usd"])
        let budget = try nonnegative(sizing["operation_budget_usd"])
        guard runs >= 0 else { throw Invalid.response }
        let caps = try object(operation["caps"])
        let autoIntegrate = try boolean(operation["auto_integrate"])
        let stages = try array(operation["stages"])
        guard stages.count <= 64 else { throw Invalid.response }
        let warnings = try array(plan["warnings"])
        let routes = try array(plan["routing"])
        let excluded = try array(plan["excluded"])
        let deferred = try array(plan["deferred"])
        let budgets = try array(sizing["budgets"])
        var lines: [(String, Bool)] = []
        func line(_ value: String, heading: Bool = false) { lines.append((value + "\n", heading)) }
        func display(_ value: Any?, fallback: String = "Not configured") throws -> String {
            guard let value, !(value is NSNull) else { return fallback }
            let text = try string(value)
            return text.isEmpty ? fallback : escaped(text)
        }
        func subject(_ value: Any?) throws -> String {
            let ref = try string(value)
            guard selection[ref] != nil else { throw Invalid.selection }
            return ref
        }
        func cap(_ value: Any?, integerOnly: Bool = false) throws -> String {
            guard let value, !(value is NSNull) else { return "Not supplied" }
            if integerOnly { let n = try integer(value); guard n >= 0 else { throw Invalid.response }; return String(n) }
            return String(try nonnegative(value))
        }
        line(staged ? "Saved Operation draft" : "Operation preview", heading: true)
        line("\(operationID) · draft")
        line("\(admitted.count) selected Missions. No work is authorized or dispatched.")
        line("This document renders Go's returned plan. Configured hints are not resolved routes or live quota guarantees.")
        line("Saved draft returned by this request: \(staged ? "Yes" : "No")")
        line("\nSizing inputs", heading: true)
        line("Assumed cost per lane: USD \(assumption); runs per week: \(runs).")
        if budget > 0 {
            line("Planning estimate: USD \(String(format: "%.2f", budget)), not enforced. Per-lane limits below still apply.")
        } else {
            line("No planning estimate set. Per-lane limits below still apply.")
        }
        line("Per-lane defaults: turns \(try cap(caps["max_turns"], integerOnly: true)); USD \(try cap(caps["max_budget_usd"])); fanout \(try cap(caps["fanout"], integerOnly: true)).")
        line("Auto-integrate setting on returned draft: \(autoIntegrate ? "On" : "Off"). Authorization is still separate.")
        for raw in budgets {
            let row = try object(raw)
            let headroom = try integer(row["headroom_percent"])
            guard (0...100).contains(headroom), row.keys.contains("max_runs"), row.keys.contains("max_cost_usd") else { throw Invalid.response }
            line("Budget input: account \(try display(row["account"])); provider \(try display(row["provider"])); headroom \(headroom)%; source \(try display(row["source"], fallback: "Unknown")).")
            line("  Run cap: \(try cap(row["max_runs"], integerOnly: true)); cost cap USD: \(try cap(row["max_cost_usd"])). Null caps are not supplied limits.")
        }
        if budgets.isEmpty { line("No account budget inputs returned; missing data is not measured unlimited capacity.") }
        line("\nConfigured route hints", heading: true)
        var seenRoutes = Set<String>()
        for raw in routes {
            let row = try object(raw), ref = try subject(row["mission_ref"])
            guard seenRoutes.insert(ref).inserted,
                  try string(row["resolution"]) == "resolved_at_dispatch" else { throw Invalid.response }
            _ = try boolean(row["editable"])
            // Empty strings are intentional configured hints, never defaults invented here.
            for key in ["configured_agent", "configured_model", "configured_account"] { _ = try string(row[key]) }
            line("\(escaped(ref)): agent \(try display(row["configured_agent"])); model \(try display(row["configured_model"])); Profile \(try display(row["configured_account"])); resolved at dispatch.")
        }
        var laneIDs = Set<String>(), laneRefs = Set<String>()
        for (index, raw) in stages.enumerated() {
            let stage = try object(raw)
            guard try integer(stage["index"]) == index,
                  try string(stage["status"]) == "pending" else { throw Invalid.authority }
            for key in ["swarm_id", "launcher", "integration", "dispatched_at", "ended_at"] {
                if let value = stage[key], !(value is NSNull) { throw Invalid.authority }
            }
            line("\nStage \(index + 1)", heading: true)
            for rawLane in try array(stage["lanes"]) {
                let lane = try object(rawLane), ref = try subject(lane["mission_ref"])
                let id = try string(lane["id"])
                guard !id.isEmpty, id.utf8.count <= 256, laneIDs.insert(id).inserted,
                      laneRefs.insert(ref).inserted, laneIDs.count <= 256,
                      try string(lane["project"]) == selection[ref]?.project,
                      try string(lane["state"]) == "planned" else { throw Invalid.selection }
                if let binding = lane["authorized_route"], !(binding is NSNull) { throw Invalid.authority }
                line("\(escaped(id)) · \(escaped(ref)) · \(try display(lane["title"], fallback: selection[ref]?.title ?? ref))")
                line("  Task: \(try display(lane["task"], fallback: "Not supplied"))")
                line("  Lane limits: turns \(try cap(lane["max_turns"], integerOnly: true)); USD \(try cap(lane["max_budget_usd"])); estimated cost USD \(try cap(lane["est_cost_usd"])). Omitted limits inherit Go's defaults.")
                if let gate = lane["gate_contract"], !(gate is NSNull) {
                    let g = try object(gate)
                    line("  Gate: \(try display(g["id"])); revision \(try display(g["revision"], fallback: "Not supplied")). Gate validity remains Go's check.")
                } else { line("  Gate: none returned. This is not proof of verification.") }
            }
        }
        if stages.isEmpty { line("\nNo admitted lanes returned.") }
        line("\nWarnings and gate findings", heading: true)
        for raw in warnings {
            let row = try object(raw), ref = try subject(row["MissionRef"])
            line("\(escaped(ref)) · \(try display(row["Kind"], fallback: "Unknown")): \(try display(row["Detail"], fallback: "No detail returned"))")
        }
        if warnings.isEmpty { line("No warnings returned; this is not independent verification.") }
        var representedRefs = laneRefs
        func candidates(_ rows: [Any], heading: String) throws {
            line("\n\(heading)", heading: true)
            for raw in rows {
                let row = try object(raw), ref = try subject(row["MissionRef"])
                guard try string(row["Project"]) == selection[ref]?.project,
                      representedRefs.insert(ref).inserted else { throw Invalid.selection }
                line("\(escaped(ref)) · \(try display(row["Title"], fallback: selection[ref]?.title ?? ref))")
                let matching = try warnings.map { try object($0) }.filter { ($0["MissionRef"] as? String) == ref }
                if matching.isEmpty { line("  Reason not returned by CLI; inspect the draft before authorization.") }
                for warning in matching { line("  \(try display(warning["Kind"])): \(try display(warning["Detail"]))") }
            }
            if rows.isEmpty { line("None returned.") }
        }
        try candidates(deferred, heading: "Deferred Missions")
        try candidates(excluded, heading: "Excluded Missions")
        let selectedRefs = Set(selection.keys)
        guard seenRoutes == selectedRefs else { throw Invalid.selection }
        // Every actual invalid_candidate warning also has an excluded row.
        // A warning never substitutes for a complete disposition partition.
        guard representedRefs == selectedRefs else { throw Invalid.selection }
        // Validate every row above before clipping. In particular, an invalid
        // deferred/warning tail must not hide behind the preview layout budget.
        // No full-size attributed string or TextKit layout is ever constructed.
        let fullText = lines.map { $0.0 }.joined()
        let firstSlice = DisplaySlice.head(fullText)
        let truncationNotice = "\n\nPreview truncated. Some returned plan details are hidden. Inspect the full op plan JSON before authorizing.\n"
        let visible = firstSlice.hidden == 0 ? firstSlice
            : DisplaySlice.head(fullText, cap: max(0, DisplaySlice.cap - truncationNotice.count))
        let text = NSMutableAttributedString()
        var remaining = visible.shown.count
        for (value, heading) in lines {
            guard remaining > 0 else { break }
            let portion = String(value.prefix(remaining))
            remaining -= portion.count
            text.append(NSAttributedString(string: portion, attributes: [
                .font: heading ? NSFont.systemFont(ofSize: 13, weight: .semibold)
                    : NSFont.monospacedSystemFont(ofSize: 12, weight: .regular),
                .foregroundColor: NSColor.labelColor,
            ]))
        }
        if visible.hidden > 0 {
            text.append(NSAttributedString(string: truncationNotice, attributes: [
                .font: NSFont.monospacedSystemFont(ofSize: 12, weight: .regular),
                .foregroundColor: NSColor.labelColor,
            ]))
        }
        return Response(staged: staged, operationID: operationID,
                        document: NSAttributedString(attributedString: text), hiddenCharacters: visible.hidden)
    }

    private static func object(_ value: Any?) throws -> [String: Any] {
        guard let result = value as? [String: Any] else { throw Invalid.response }; return result
    }
    private static func array(_ value: Any?) throws -> [Any] {
        guard let value else { throw Invalid.response }
        if value is NSNull { return [] }
        guard let result = value as? [Any] else { throw Invalid.response }; return result
    }
    private static func string(_ value: Any?) throws -> String {
        guard let result = value as? String else { throw Invalid.response }; return result
    }
    private static func boolean(_ value: Any?) throws -> Bool {
        guard let result = value as? NSNumber, CFGetTypeID(result) == CFBooleanGetTypeID() else { throw Invalid.response }
        return result.boolValue
    }
    private static func number(_ value: Any?) throws -> Double {
        guard let result = value as? NSNumber, CFGetTypeID(result) != CFBooleanGetTypeID(), result.doubleValue.isFinite else { throw Invalid.response }
        return result.doubleValue
    }
    private static func nonnegative(_ value: Any?) throws -> Double {
        let value = try number(value); guard value >= 0 else { throw Invalid.response }; return value
    }
    private static func integer(_ value: Any?) throws -> Int {
        let value = try number(value)
        guard value.rounded() == value, value >= Double(Int.min), value < Double(Int.max) else { throw Invalid.response }
        return Int(value)
    }
    private static func optionalInteger(_ value: Any?) throws -> Int? {
        guard let value, !(value is NSNull) else { return nil }; return try integer(value)
    }
    private static func escaped(_ text: String) -> String {
        text.unicodeScalars.map { scalar in
            if CharacterSet.controlCharacters.contains(scalar) || (0x202A...0x202E).contains(scalar.value)
                || (0x2066...0x2069).contains(scalar.value) { return "\\u{\(String(scalar.value, radix: 16))}" }
            return String(scalar)
        }.joined()
    }
}
