import Foundation

/// Where a chat can go when one model refuses with a per-model limit. The
/// candidates come from the provider's model catalogue (hidden models already
/// removed by `ChatProviderModels.models`); this file only adds the order of
/// capability, which the catalogue does not carry: Fable, Opus, Sonnet, Haiku.
/// Pure and provider-scoped: Claude only, never another provider or account.
enum ChatModelFallback {
    /// Higher is stronger. A model id belongs to a family when it contains the
    /// family word ("claude-opus-4-1" is Opus). Unknown ids have no rank.
    private static let families: [(word: String, rank: Int)] = [
        ("fable", 4), ("opus", 3), ("sonnet", 2), ("haiku", 1),
    ]

    /// The family word a model id or window name carries ("fable", "opus",
    /// "sonnet", "haiku"), or nil.
    static func familyWord(of model: String) -> String? {
        let lower = model.lowercased()
        return families.first(where: { lower.contains($0.word) })?.word
    }

    static func rank(of model: String) -> Int? {
        let lower = model.lowercased()
        return families.first(where: { lower.contains($0.word) })?.rank
    }

    struct Plan: Equatable {
        /// The next model down the ladder, or nil when none is left.
        var primary: String?
        /// Every other choice the owner may pick by hand, strongest first.
        var others: [String]
    }

    /// `limited` is the model word the provider named ("Fable") or, failing
    /// that, the model the chat is on. `catalogue` is the visible model list.
    ///
    /// `chain` is the model names from the effective quota rule's fallback
    /// chain (`model:` links only; account: and agent: links are the rule's
    /// business and never reach here). Usable chain entries, in the rule's
    /// order, replace the default ladder; with none usable the default ladder
    /// applies.
    static func plan(limited: String, current: String, catalogue: [String], chain: [String] = []) -> Plan {
        let base = defaultPlan(limited: limited, current: current, catalogue: catalogue)
        let limitedRank = rank(of: limited) ?? rank(of: current)
        var seen = Set<String>()
        let usable = chain.filter { model in
            catalogue.contains(model) && model != "default" && model != current
                && (limitedRank == nil || rank(of: model) != limitedRank)
                && seen.insert(model).inserted
        }
        guard let first = usable.first else { return base }
        let rest = usable.dropFirst() + base.others.filter { !usable.contains($0) } + (base.primary.map { [$0] } ?? []).filter { !usable.contains($0) }
        return Plan(primary: first, others: Array(rest))
    }

    static func defaultPlan(limited: String, current: String, catalogue: [String]) -> Plan {
        let limitedRank = rank(of: limited) ?? rank(of: current)
        let candidates = catalogue.filter { $0 != "default" && $0 != current }
        func order(_ a: String, _ b: String) -> Bool { (rank(of: a) ?? 0) > (rank(of: b) ?? 0) }
        // Unknown tier: no safe "next down", so offer everything by hand.
        guard let limitedRank else {
            return Plan(primary: nil, others: candidates)
        }
        // A model of the limited family is limited too; it is not a way out.
        let usable = candidates.filter { (rank(of: $0) ?? 0) != limitedRank }
        let lower = usable.filter { (rank(of: $0) ?? 0) < limitedRank && rank(of: $0) != nil }
            .sorted(by: order)
        let primary = lower.first
        let others = usable.filter { $0 != primary }.sorted(by: order)
        return Plan(primary: primary, others: others)
    }

    static func closestModel(for requested: String, in catalogue: [String],
                             labels: [String: String] = [:]) -> String {
        let want = requested.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let candidates = catalogue.filter {
            $0 != "default" && $0.lowercased() != want && (labels[$0]?.lowercased() != want)
        }
        guard !candidates.isEmpty else { return "default" }
        let efforts: Set<String> = ["minimal", "low", "medium", "high", "xhigh", "max", "ultra"]
        let subfamilies: Set<String> = [
            "argon", "neon", "hydrogen", "flash", "pro",
            "fable", "opus", "sonnet", "haiku",
            "sol", "astra", "luna", "codex", "oss", "mini",
        ]
        let vendors: Set<String> = ["gemini", "claude", "gpt", "o3", "o4", "grok"]
        func tokens(_ text: String) -> Set<String> {
            Set(text.lowercased()
                .components(separatedBy: CharacterSet.alphanumerics.inverted)
                .filter { !$0.isEmpty })
        }
        let reqTokens = tokens(requested).union(labels[requested].map(tokens) ?? [])
        let reqEfforts = reqTokens.intersection(efforts)
        let reqSubfamilies = reqTokens.intersection(subfamilies)
        let reqVendors = reqTokens.intersection(vendors)

        var bestModel: String?
        var bestScore = 0
        for candidate in candidates {
            let candTokens = tokens(candidate).union(labels[candidate].map(tokens) ?? [])
            var score = 0
            if !reqSubfamilies.isEmpty, !candTokens.isDisjoint(with: reqSubfamilies) {
                score += 8
            }
            if !reqVendors.isEmpty, !candTokens.isDisjoint(with: reqVendors) {
                score += 4
            }
            if !reqEfforts.isEmpty, !candTokens.isDisjoint(with: reqEfforts) {
                score += 2
            }
            if score > bestScore {
                bestScore = score
                bestModel = candidate
            }
        }
        return bestModel ?? "default"
    }
}
