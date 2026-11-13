/// Pure caption presentation. Inputs carry explicit automatic/custom provenance.
/// No preferences, I/O, model lookup, mutation of inputs, or persistent counters.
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
    private struct Group {
        var count = 0
        var tokenCounts: [String: Int] = [:]
    }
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

    static func labels(for inputs: [Input]) -> [Label] { resolution(for: inputs).labels }

    /// Work counters observe this exact production resolver; future tests may
    /// prove linear record visits without introducing a timing benchmark.
    static func resolution(for inputs: [Input]) -> Resolution {
        var metrics = Metrics()
        var custom: [String?] = []
        var bases: [String] = []
        var tokens: [[String]] = []
        var groups: [String: Group] = [:]
        custom.reserveCapacity(inputs.count)
        bases.reserveCapacity(inputs.count)
        tokens.reserveCapacity(inputs.count)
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
            let normalizedAgent = input.agent == "local" ? localModel ?? "Local (no model)" : normalize(input.agentLabel)
            bases.append(legacyCaption(normalizedAgent.isEmpty ? "Chat" : normalizedAgent, isFile: input.agent == "local"))
            let rowTokens = name == nil && input.agent != "local"
                ? modelTokens(input.modelLabel, agentLabel: input.agentLabel, metrics: &metrics) : []
            tokens.append(rowTokens)
            if name == nil {
                // Modify dictionary values in place: copying a Group out then
                // mutating its nested token dictionary would trigger COW copies.
                groups[input.agent, default: Group()].count += 1
                for token in Set(rowTokens.map { $0.lowercased() }) {
                    metrics.tokenVisits += 1
                    groups[input.agent, default: Group()].tokenCounts[token, default: 0] += 1
                }
            }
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
            if let group = groups[input.agent], group.count > 1 {
                for token in tokens[index].reversed() {
                    metrics.tokenVisits += 1
                    if group.tokenCounts[token.lowercased()] == 1 {
                        let candidate = appending(" · " + token, to: base)
                        if !used.contains(candidate) { chosen = candidate }
                        break
                    }
                }
            }
            if chosen == nil, !used.contains(base) { chosen = base }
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
    private static func modelTokens(_ value: String?, agentLabel: String, metrics: inout Metrics) -> [String] {
        guard let value else { return [] }
        let inspected = value.utf16.prefix(129).count
        metrics.modelUTF16UnitsInspected += inspected
        guard inspected <= 128 else { return [] }
        let agent = normalize(agentLabel).lowercased()
        return value.split { $0.isWhitespace || $0 == "-" || $0 == "_" || $0 == "/" }
            .map(String.init)
            .filter { !$0.isEmpty && $0.count <= 12 && $0.lowercased() != agent }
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
