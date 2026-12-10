/// Pure caption presentation. Inputs carry explicit automatic/custom provenance.
/// No preferences, I/O, model lookup, mutation of inputs, or persistent counters.
extension OperationalLaneRole {
    /// The label for a working role; a switch over the enum, never string literals
    /// of the vocabulary values.
    var title: String {
        switch self {
        case .admiral: return "Admiral"
        case .coordinator: return "Coordinator"
        case .side: return "Side"
        case .planner: return "Planner"
        case .squadronLead: return "Squadron lead"
        case .worker: return "Worker"
        case .testLane: return "Test lane"
        }
    }
}

enum ChatTabShortLabel {
    enum Name: Equatable { case automatic; case custom(String) }
    struct Input: Equatable {
        let id: Int
        let agent: String
        let agentLabel: String
        var name: Name = .automatic
        var modelLabel: String? = nil
    }
    struct Label: Equatable { let id: Int; let caption: String }
    struct Metrics: Equatable {
        var inputVisits = 0
        var tokenVisits = 0
        var modelUTF16UnitsInspected = 0
        var ordinalPoolVisits = 0
        var ordinalCandidatesExamined = 0
    }
    struct Resolution: Equatable { let labels: [Label]; let metrics: Metrics }
    private struct OrdinalPool: Hashable { let prefix: String; let digits: Int }
    private struct Cursor { let next: Int; let exhausted: Bool }
    private struct Ordinals {
        var cursors: [OrdinalPool: Cursor] = [:]
        mutating func take(for base: String, used: Set<String>, metrics: inout Metrics) -> String? {
            var lower = 2
            var upper = 9
            let maxDigits = String(Int.max).count
            for digits in 1...maxDigits {
                metrics.ordinalPoolVisits += 1
                // Prefix+digit width, not the full original agent label, owns
                // the cursor. Distinct long labels can truncate to the SAME
                // ordinal prefix; sharing its cursor prevents repeated scans.
                let prefix = String(base.prefix(max(0, 20 - 1 - digits)))
                let pool = OrdinalPool(prefix: prefix, digits: digits)
                let cursor = cursors[pool] ?? Cursor(next: lower, exhausted: false)
                if !cursor.exhausted {
                    var ordinal = cursor.next
                    while ordinal <= upper {
                        metrics.ordinalCandidatesExamined += 1
                        let caption = prefix + " " + String(ordinal)
                        cursors[pool] = Cursor(next: ordinal == upper ? upper : ordinal + 1,
                                               exhausted: ordinal == upper)
                        if !used.contains(caption) { return caption }
                        if ordinal == upper { break }
                        ordinal += 1
                    }
                }
                if digits < maxDigits {
                    lower = upper + 1
                    upper = upper > (Int.max - 9) / 10 ? Int.max : upper * 10 + 9
                }
            }
            return nil
        }
    }

    /// A lane's identity as a tab caption: its WORKING role and @name, e.g.
    /// "Coordinator @commandem-coord". The persona role (an agent definition's
    /// Orchestrator, Reviewer) is a different thing and appears only in the
    /// tooltip and accessibility label, labeled "Persona: ...", so the two
    /// kinds of role are never confused. `caption` is nil when the lane has
    /// neither a working role nor an @name (the old caption stays). Pure:
    /// callers pass data already in memory.
    struct Identity: Equatable {
        /// Working role and @name under a 40-character budget.
        let caption: String?
        /// The @name alone (or the working role) under 28, for a cramped chip.
        let compact: String?
        /// The tooltip and accessibility lead, uncapped: "Coordinator @name"
        /// then "Persona: Orchestrator".
        let detail: String
    }

    static func identity(workingRole: OperationalLaneRole?, personaTitle: String?, handle: String?,
                         guardLabel: String? = nil) -> Identity? {
        let working = workingRole?.title ?? ""
        let persona = personaTitle.map(normalize) ?? ""
        var name = handle.map(normalize) ?? ""
        if name.hasPrefix("@") { name.removeFirst() }
        // The address is typed, so it stays "@name" in the tooltip; the tab
        // TITLE never shows the (owner request) (owner 2026-12-10).
        let at = name.isEmpty ? "" : "@" + name
        let seat = guardLabel.map(normalize) ?? ""
        func cap(_ text: String, _ limit: Int) -> String {
            text.count <= limit ? text : String(text.prefix(limit - 1)) + "\u{2026}"
        }
        let title = !seat.isEmpty ? seat : [working, name].filter { !$0.isEmpty }.joined(separator: " ")
        let head = [!seat.isEmpty ? seat : working, at].filter { !$0.isEmpty }.joined(separator: " ")
        let lines = [head, persona.isEmpty ? "" : "Persona: " + persona].filter { !$0.isEmpty }
        guard !lines.isEmpty else { return nil }
        let compact = !seat.isEmpty ? seat : (name.isEmpty ? working : name)
        return Identity(caption: title.isEmpty ? nil : cap(title, 40),
                        compact: compact.isEmpty ? nil : cap(compact, 28),
                        detail: lines.joined(separator: "\n"))
    }

    /// The Admiral's Guard seat label for a lane: its member's role word, then
    /// its short name ("Coordinator"; "Builder: claude-18"). Nil when the lane
    /// holds no live seat on an open standing board. Pure: reads the squadron
    /// data the app already holds; the lane matches by member id or address.
    static func guardLabel(handle: String?, squadrons: [SquadronJSON]) -> String? {
        var name = handle.map(normalize) ?? ""
        if name.hasPrefix("@") { name.removeFirst() }
        guard !name.isEmpty else { return nil }
        for squadron in squadrons where squadron.standing == true && squadron.open != false {
            for member in squadron.members where member.isLive {
                let address = member.chat_address ?? ""
                guard member.id == name || address == name || address.hasSuffix("@" + name) else { continue }
                let role = member.role?.lowercased() ?? ""
                let isCoordinator = member.id == squadron.effectiveCoordinator
                let word = BridgeStaff.rosterLabel(role, isCoordinator: isCoordinator)
                if isCoordinator || role == "coordinator" { return word }
                return word + ": " + member.id
            }
        }
        return nil
    }

    static func labels(for inputs: [Input]) -> [Label] { resolution(for: inputs).labels }

    /// Work counters observe this exact production resolver; future tests may
    /// prove linear record visits without introducing a timing benchmark.
    static func resolution(for inputs: [Input]) -> Resolution {
        var metrics = Metrics()
        var custom: [String?] = []
        var bases: [String] = []
        custom.reserveCapacity(inputs.count)
        bases.reserveCapacity(inputs.count)
        for input in inputs {
            metrics.inputVisits += 1
            let name: String?
            if case let .custom(raw) = input.name {
                let text = normalize(raw)
                name = text.isEmpty ? nil : legacyCaption(text)
            } else { name = nil }
            custom.append(name)
            let localModel = input.agent == "local" && name == nil
                ? localModelName(input.modelLabel, metrics: &metrics) : nil
            // The caption is the friendly model name; the tab icon already
            // names the agent. Without a known model it falls back to the agent.
            let normalizedAgent: String
            if input.agent == "local" { normalizedAgent = localModel.map(prettyLocalModel) ?? "Local (no model)" }
            else if name == nil, let model = friendlyModel(input.modelLabel, metrics: &metrics),
                    let family = brandFamily(agent: input.agent, agentLabel: normalize(input.agentLabel), model: model) {
                normalizedAgent = family
            }
            // The brand without its setup tail ("Grok Build" ->
            // "Grok"); the full label stays in Settings, the picker and the hover.
            else { normalizedAgent = shortBrand(agent: input.agent, label: normalize(input.agentLabel)) }
            bases.append(legacyCaption(normalizedAgent.isEmpty ? "Chat" : normalizedAgent, isFile: false))
        }
        let customCounts = Dictionary(custom.compactMap { $0 }.map { ($0, 1) }, uniquingKeysWith: +)
        var used = Set(custom.compactMap { $0 })
        var ordinals = Ordinals()
        var result: [Label] = []
        result.reserveCapacity(inputs.count)
        for index in inputs.indices {
            metrics.inputVisits += 1
            let input = inputs[index]
            if let name = custom[index] {
                var caption = name
                if (customCounts[name] ?? 0) > 1 {
                    let base = appending(" · " + String(normalize(input.agentLabel).prefix(10)), to: name)
                    caption = used.contains(base) ? (ordinals.take(for: base, used: used, metrics: &metrics) ?? base) : base
                    used.insert(caption)
                }
                result.append(Label(id: input.id, caption: caption))
                continue
            }
            let base = bases[index]
            var chosen: String?
            if !used.contains(base) { chosen = base }
            if chosen == nil { chosen = ordinals.take(for: base, used: used, metrics: &metrics) }
            let caption = chosen ?? base
            used.insert(caption)
            result.append(Label(id: input.id, caption: caption))
        }
        return Resolution(labels: result, metrics: metrics)
    }

    /// Existing explicit-title/file budget. Character slices preserve extended
    /// graphemes; the existing native shaping admission remains a separate guard.
    static func legacyCaption(_ raw: String, isFile: Bool = false) -> String {
        let text = normalize(raw)
        guard text.count > 20 else { return text }
        return isFile ? String(text.prefix(12)) + "…" + String(text.suffix(7))
            : String(text.prefix(19)) + "…"
    }
    private static func normalize(_ value: String) -> String {
        value.split(whereSeparator: \.isWhitespace).joined(separator: " ")
    }
    private static func appending(_ suffix: String, to agent: String) -> String {
        String(agent.prefix(max(1, 20 - suffix.count))) + suffix
    }
    /// The model's friendly name, or nil when the tab only knows "the provider
    /// default" (no real model id), in which case the agent name is shown.
    private static func friendlyModel(_ value: String?, metrics: inout Metrics) -> String? {
        guard let value else { return nil }
        let inspected = value.utf16.prefix(129).count
        metrics.modelUTF16UnitsInspected += inspected
        guard inspected <= 128 else { return nil }
        let model = normalize(value)
        let lower = model.lowercased()
        if model.isEmpty || lower == "default" || lower == "auto" || lower.hasSuffix(" default")
            || lower.hasSuffix("'s default") { return nil }
        return model
    }

    /// Owner decision 2026-11-26: a caption is brand plus family, no version
    /// and no size ("Claude Opus", "Gemini Flash", "Codex"); the hover keeps
    /// the full model id. Nil means the model names no family, so the caller
    /// shows the agent label.
    static func brandFamily(agent: String, agentLabel: String, model: String) -> String? {
        let lower = model.lowercased()
        func has(_ word: String) -> Bool { lower.contains(word) }
        func family(_ keys: [(String, String)]) -> String? {
            for (key, name) in keys where has(key) {
                let full = agentLabel + " " + name
                // A caption holds 20 characters; "Antigravity Flash Lite" would
                // lose its family to the ellipsis, so the longest family
                // word is shortened ("Antigravity Lite").
                return full.count <= 20 ? full : agentLabel + " " + (name.split(separator: " ").last.map(String.init) ?? name)
            }
            return nil
        }
        let claude = [("opus", "Opus"), ("sonnet", "Sonnet"), ("haiku", "Haiku"), ("fable", "Fable")]
        let google = [("flash-lite", "Flash Lite"), ("flash lite", "Flash Lite"), ("flash", "Flash"),
                      ("pro", "Pro"), ("ultra", "Ultra"), ("nano", "Nano")]
        switch agent {
        case "claude": return family(claude)
        case "gemini": return family(google)
        // Antigravity serves Gemini, Claude and open models; its caption keeps
        // the Antigravity name (the label passed in) plus the family word.
        case "antigravity": return family(claude + google)
        // Every other registered agent shows the family of the model it routes
        // to, under its own short brand (owner decision 2026-12-03). Whole-word
        // matching, so "provider" is never "Pro".
        case "local": return nil
        default:
            let brand = shortBrand(agent: agent, label: agentLabel)
            return tokenFamily(brand: brand, model: lower) ?? brand
        }
    }

    /// "Grok Build" -> "Grok", "OpenCode (ACP, preview)" ->
    /// "OpenCode", "Copilot CLI" -> "Copilot": the brand without its setup tail.
    static func shortBrand(agent: String, label: String) -> String {
        var words = label.split(separator: "(").first.map(String.init)?
            .split(whereSeparator: \.isWhitespace).map(String.init) ?? [label]
        while words.count > 1, let last = words.last, last == "CLI" || last == "Build" { words.removeLast() }
        return words.isEmpty ? label : words.joined(separator: " ")
    }

    /// Family words by agent vocabulary: Claude, Google, Codex (Sol, Luna, Terra,
    /// Max, Mini) and Grok. The same 20-character rule as `family` applies.
    private static let tokenFamilies: [(String, String)] = [
        ("opus", "Opus"), ("sonnet", "Sonnet"), ("haiku", "Haiku"), ("fable", "Fable"),
        // Codex families first: "gpt-5.6-sol-ultra" is Sol with an effort suffix.
        ("sol", "Sol"), ("luna", "Luna"), ("terra", "Terra"), ("max", "Max"), ("mini", "Mini"),
        ("heavy", "Heavy"), ("fast", "Fast"),
        ("pro", "Pro"), ("ultra", "Ultra"), ("nano", "Nano"),
    ]

    private static func tokenFamily(brand: String, model: String) -> String? {
        let tokens = Set(model.split(whereSeparator: { !$0.isLetter && !$0.isNumber }).map(String.init))
        var name: String?
        if tokens.contains("flash") { name = tokens.contains("lite") ? "Flash Lite" : "Flash" }
        else if brand == "Grok", tokens.contains("code") { name = "Code" }
        else { name = tokenFamilies.first { tokens.contains($0.0) }?.1 }
        guard let name else { return nil }
        let full = brand + " " + name
        return full.count <= 20 ? full : brand + " " + (name.split(separator: " ").last.map(String.init) ?? name)
    }

    /// "qwen3-coder:30b" -> "Qwen Coder". Splits on - _ : /, capitalizes each
    /// word, drops sizes (30b, 7m), pure versions (3.1, v2), a version glued
    /// to the family word (qwen3, llama3.1) and the implicit "latest" tag.
    /// A one-letter-plus-number name such as "r1" stays. Pure.
    static func prettyLocalModel(_ id: String) -> String {
        let words = id.split(whereSeparator: { "-_:/ ".contains($0) }).map(String.init)
            .filter { !$0.isEmpty && $0.lowercased() != "latest" }
        func numeric(_ t: Substring) -> Bool { t.first?.isNumber == true && t.allSatisfy { $0.isNumber || $0 == "." } }
        let pretty = words.compactMap { word -> String? in
            let lower = word.lowercased()
            if let unit = lower.last, "bmkt".contains(unit), lower.count > 1,
               numeric(lower.dropLast()) { return nil }
            if numeric(Substring(lower)) { return nil }
            if lower.first == "v", lower.count > 1, numeric(lower.dropFirst()) { return nil }
            let letters = word.prefix(while: { $0.isLetter })
            let rest = word.dropFirst(letters.count)
            if letters.count > 1, numeric(rest) { return letters.prefix(1).uppercased() + letters.dropFirst() }
            return word.prefix(1).uppercased() + word.dropFirst()
        }
        return pretty.isEmpty ? id : pretty.joined(separator: " ")
    }

    private static func localModelName(_ value: String?, metrics: inout Metrics) -> String? {
        guard let value else { return nil }
        let inspected = value.utf16.prefix(129).count
        metrics.modelUTF16UnitsInspected += inspected
        // One grapheme may contain thousands of combining scalars. Refuse
        // before normalization or Character slicing, not after shaping it.
        guard value.utf8.prefix(513).count <= 512 else { return nil }
        if inspected == 129 { metrics.modelUTF16UnitsInspected += max(0, value.utf16.count - inspected) }
        let model = normalize(value)
        return model.isEmpty || model == "default" ? nil : model
    }
}
