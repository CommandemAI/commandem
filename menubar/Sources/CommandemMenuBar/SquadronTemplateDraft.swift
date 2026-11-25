import Foundation

// Bots section, template builder: pure editing model. The CLI is the authority:
// `swarm template show --json` supplies the parsed template (`definition`),
// `swarm template save --file` validates and stores a new version. This file
// only holds the edit state, the "one squad leader" display rule, and the TOML
// text the save verb reads. No subprocess, no disk, no preference writes.

/// A number or string the template carries (caps).
enum TemplateScalar: Equatable {
    case int(Int)
    case double(Double)
    case string(String)

    init?(json: Any) {
        if let s = json as? String { self = .string(s); return }
        guard let n = json as? NSNumber, CFGetTypeID(n) != CFBooleanGetTypeID() else { return nil }
        if CFNumberIsFloatType(n), n.doubleValue != n.doubleValue.rounded() { self = .double(n.doubleValue) }
        else { self = .int(n.intValue) }
    }

    var toml: String {
        switch self {
        case .int(let i): return String(i)
        case .double(let d): return String(d)
        case .string(let s): return TemplateTOML.string(s)
        }
    }
}

struct TemplateParamDraft: Equatable, Identifiable {
    var name: String
    var required = false
    var defaultValue = ""
    var description = ""
    var id: String { name }
}

struct TemplateCapDraft: Equatable {
    var key: String
    var value: TemplateScalar
}

struct TemplateWorkerDraft: Equatable, Identifiable {
    var id = UUID()
    var project = ""
    var task = ""
    var role = ""
    var agent = ""
    var model = ""
    var effort = ""
    var account = ""
    var loadout = ""
    var verify = ""
    var definition = ""
    var leader = false
}

struct SquadronTemplateDraft: Equatable {
    var name = ""
    var description = ""
    var params: [TemplateParamDraft] = []
    var caps: [TemplateCapDraft] = []
    /// `[routing]` keys other than a worker's own, kept so a save loses nothing.
    var routing: [String: String] = [:]
    var workers: [TemplateWorkerDraft] = []
    /// Non-nil when the template uses targets and a task instead of worker
    /// tables; the builder then shows it read-only.
    var unsupportedReason: String?

    static let workerKeys = ["project", "task", "role", "agent", "model", "effort", "account", "loadout", "verify", "definition"]
    static let routingKeys = ["role", "agent", "model", "effort", "account", "loadout", "definition"]

    /// A new template: one squad leader and a required `repo` project parameter.
    static func blank(name: String = "") -> SquadronTemplateDraft {
        var d = SquadronTemplateDraft()
        d.name = name
        d.params = [TemplateParamDraft(name: "repo", required: true, description: "Registered project name (exact)"),
                    TemplateParamDraft(name: "goal", required: true, description: "What the squadron should achieve")]
        d.workers = [TemplateWorkerDraft(project: "{{repo}}",
                                         task: "You are the squad leader for {{project}}. Squadron goal: {{goal}}",
                                         role: "super", leader: true)]
        return d
    }

    // MARK: decode (from `swarm template show --json` -> template.definition)

    static func decode(showOutput: String) -> SquadronTemplateDraft? {
        guard let data = showOutput.data(using: .utf8),
              let root = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
              let template = root["template"] as? [String: Any],
              let def = template["definition"] as? [String: Any] else { return nil }
        return decode(definition: def)
    }

    static func decode(definition def: [String: Any]) -> SquadronTemplateDraft {
        var d = SquadronTemplateDraft()
        d.name = def["name"] as? String ?? ""
        d.description = def["description"] as? String ?? ""
        if let params = def["params"] as? [String: Any] {
            d.params = params.keys.sorted().map { key in
                let p = params[key] as? [String: Any] ?? [:]
                return TemplateParamDraft(name: key, required: p["required"] as? Bool ?? false,
                                          defaultValue: p["default"] as? String ?? "",
                                          description: p["description"] as? String ?? "")
            }
        }
        if let caps = def["caps"] as? [String: Any] {
            d.caps = ["max_turns", "max_budget_usd", "fanout", "verify"].compactMap { key in
                caps[key].flatMap(TemplateScalar.init(json:)).map { TemplateCapDraft(key: key, value: $0) }
            }
        }
        if let routing = def["routing"] as? [String: Any] {
            for k in routingKeys { if let v = routing[k] as? String, !v.isEmpty { d.routing[k] = v } }
        }
        if let workers = def["workers"] as? [[String: Any]] {
            d.workers = workers.map { w in
                var x = TemplateWorkerDraft()
                x.project = w["project"] as? String ?? ""
                x.task = w["task"] as? String ?? ""
                x.role = w["role"] as? String ?? ""
                x.agent = w["agent"] as? String ?? ""
                x.model = w["model"] as? String ?? ""
                x.effort = w["effort"] as? String ?? ""
                x.account = w["account"] as? String ?? ""
                x.loadout = w["loadout"] as? String ?? ""
                x.verify = w["verify"] as? String ?? ""
                x.definition = w["definition"] as? String ?? ""
                x.leader = w["leader"] as? Bool ?? false
                return x
            }
        }
        let targets = def["targets"] as? [String: Any] ?? [:]
        let task = def["task"] as? [String: Any] ?? [:]
        let usesTargets = (targets["projects"] as? [Any])?.isEmpty == false
            || !((targets["group"] as? String) ?? "").isEmpty || !((targets["tag"] as? String) ?? "").isEmpty
            || !((task["text"] as? String) ?? "").isEmpty || !((task["recipe"] as? String) ?? "").isEmpty
        if d.workers.isEmpty && usesTargets {
            d.unsupportedReason = "This template runs one task across targets instead of listed roles. Roles can only be edited on templates that list them."
        }
        return d
    }

    // MARK: edit rules

    var leaderCount: Int { workers.filter(\.leader).count }

    /// Display rule: a squadron has exactly one leader. Go only forbids two.
    var leaderProblem: String? {
        if workers.isEmpty { return "Add at least one role." }
        switch leaderCount {
        case 1: return nil
        case 0: return "Choose one squad leader."
        default: return "A squadron has one squad leader; \(leaderCount) are marked."
        }
    }

    /// Why Save is unavailable, or nil. Everything else is the verb's to refuse.
    var saveBlockReason: String? {
        if let r = unsupportedReason { return r }
        if name.trimmingCharacters(in: .whitespaces).isEmpty { return "Name the template." }
        return leaderProblem
    }

    mutating func makeLeader(_ id: UUID) {
        for i in workers.indices { workers[i].leader = workers[i].id == id }
    }

    @discardableResult
    mutating func addWorker() -> UUID {
        var w = TemplateWorkerDraft()
        w.project = workers.first?.project ?? "{{repo}}"
        w.task = "Describe what this worker does and what it reports to the squad leader."
        workers.append(w)
        return w.id
    }

    mutating func removeWorker(_ id: UUID) { workers.removeAll { $0.id == id } }

    private static let placeholder = try! NSRegularExpression(pattern: #"^\s*\{\{\s*([A-Za-z0-9_-]+)\s*\}\}\s*$"#)

    /// The declared parameter a worker's `loadout` is bound to, if any.
    func loadoutParam(of worker: TemplateWorkerDraft) -> String? {
        let v = worker.loadout
        guard let m = Self.placeholder.firstMatch(in: v, range: NSRange(v.startIndex..., in: v)),
              let r = Range(m.range(at: 1), in: v) else { return nil }
        let name = String(v[r])
        return params.contains { $0.name == name } ? name : nil
    }

    /// The Loadout this worker resolves to by default: a literal, or the bound
    /// parameter's default.
    func effectiveLoadout(of worker: TemplateWorkerDraft) -> String {
        if let p = loadoutParam(of: worker) { return params.first { $0.name == p }?.defaultValue ?? "" }
        return worker.loadout
    }

    /// Choose a Loadout. A worker bound to a parameter keeps the binding (so the
    /// launch sheet still offers its picker) and the choice becomes the default.
    mutating func setLoadout(_ value: String, for id: UUID) {
        guard let i = workers.firstIndex(where: { $0.id == id }) else { return }
        if let p = loadoutParam(of: workers[i]), let pi = params.firstIndex(where: { $0.name == p }) {
            params[pi].defaultValue = value
        } else {
            workers[i].loadout = value
        }
    }

    // MARK: save

    /// The TOML the save verb reads. Empty fields are left out.
    var toml: String {
        var out: [String] = []
        out.append("name = \(TemplateTOML.string(name.trimmingCharacters(in: .whitespaces)))")
        if !description.isEmpty { out.append("description = \(TemplateTOML.string(description))") }
        for p in params {
            out.append("")
            out.append("[params.\(TemplateTOML.key(p.name))]")
            if p.required { out.append("required = true") }
            if !p.defaultValue.isEmpty { out.append("default = \(TemplateTOML.string(p.defaultValue))") }
            if !p.description.isEmpty { out.append("description = \(TemplateTOML.string(p.description))") }
        }
        if !caps.isEmpty {
            out.append("")
            out.append("[caps]")
            for c in caps { out.append("\(c.key) = \(c.value.toml)") }
        }
        let routingLines = Self.routingKeys.compactMap { k in routing[k].map { "\(k) = \(TemplateTOML.string($0))" } }
        if !routingLines.isEmpty { out.append(""); out.append("[routing]"); out += routingLines }
        for w in workers {
            out.append("")
            out.append("[[worker]]")
            let fields: [(String, String)] = [("project", w.project), ("task", w.task), ("role", w.role), ("agent", w.agent),
                                              ("model", w.model), ("effort", w.effort), ("account", w.account),
                                              ("loadout", w.loadout), ("verify", w.verify), ("definition", w.definition)]
            for (k, v) in fields where !v.isEmpty { out.append("\(k) = \(TemplateTOML.string(v))") }
            if w.leader { out.append("leader = true") }
        }
        return out.joined(separator: "\n") + "\n"
    }

    /// `swarm template save NAME --file PATH --json`: the verb validates.
    func saveArgv(file: String) -> [String] {
        ["swarm", "template", "save", name.trimmingCharacters(in: .whitespaces), "--file", file, "--json"]
    }
}

enum TemplateTOML {
    private static let bareKey = try! NSRegularExpression(pattern: #"^[A-Za-z0-9_-]+$"#)

    static func key(_ k: String) -> String {
        bareKey.firstMatch(in: k, range: NSRange(k.startIndex..., in: k)) != nil ? k : string(k)
    }

    /// A TOML string. Multi-line text uses a literal block when that is safe, so
    /// a task stays readable in the saved file; everything else is escaped.
    static func string(_ s: String) -> String {
        let hasNewline = s.contains("\n")
        let plainControls = s.unicodeScalars.allSatisfy { $0.value >= 0x20 && $0.value != 0x7f || $0 == "\n" || $0 == "\t" }
        if hasNewline, plainControls, !s.contains("'''"), !s.hasPrefix("\n"), !s.hasSuffix("'") {
            return "'''\n" + s + "'''"
        }
        var out = "\""
        for u in s.unicodeScalars {
            switch u {
            case "\\": out += "\\\\"
            case "\"": out += "\\\""
            case "\n": out += "\\n"
            case "\r": out += "\\r"
            case "\t": out += "\\t"
            default:
                if u.value < 0x20 || u.value == 0x7f { out += String(format: "\\u%04X", u.value) }
                else { out.unicodeScalars.append(u) }
            }
        }
        return out + "\""
    }
}
