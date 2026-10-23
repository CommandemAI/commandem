import Foundation

/// A presentation of the selected target, not evidence of a resolved provider
/// effort. Versions are rendered only when the supplied model actually has one.
/// No settings reads or alias-version table are involved in this projection.
enum ChatTargetCaption {
    static func label(agent: String, model: String?, effort: String = "default") -> String {
        let provider = providerLabel(agent)
        let supplied = compact(model ?? "")
        let knownDefault = supplied == "default" || supplied == "Default" || supplied == "Profile default"
            || supplied == provider + "'s default" || supplied == provider + "’s default"
        let projected = knownDefault ? "Default" : canonicalModel(supplied, agent: agent)
        var result = provider
        if !projected.isEmpty {
            result += " " + projected
        }
        return result
    }

    /// The composer keeps the full known model ID; tab captions can stay short.
    /// Unknown aliases stay literal and no version is inferred for a family.
    static func composerLabel(agent: String, model: String?) -> String {
        let supplied = compact(model ?? "")
        if agent == "codex" {
            let parts = supplied.lowercased().split(separator: "-", omittingEmptySubsequences: false)
            if parts.count == 3, parts[0] == "gpt", dottedVersion(parts[1]),
               let family = ["sol": "Sol", "astra": "Astra", "luna": "Luna", "codex": "Codex"][String(parts[2])] {
                return "Codex GPT-" + String(parts[1]) + "-" + family
            }
            let words = supplied.split(separator: " ")
            if words.count == 2, words[0].hasPrefix("GPT-"), words[1] == "Codex",
               dottedVersion(words[0].dropFirst(4)) {
                return "Codex " + String(words[0]) + "-Codex"
            }
        }
        return label(agent: agent, model: model)
    }

    static func effortBadge(agent: String, effort: String) -> String? {
        let allowed: Set<String>
        switch agent {
        case "claude": allowed = ["low", "medium", "high", "xhigh", "max"]
        case "codex": allowed = ["minimal", "low", "medium", "high", "xhigh", "max", "ultra"]
        case "antigravity": allowed = ["low", "medium", "high"]
        default: return nil
        }
        guard allowed.contains(effort) else { return nil }
        switch effort {
        case "minimal": return "Min"
        case "low": return "L"
        case "medium": return "M"
        case "high": return "H"
        case "xhigh": return "XH"
        case "max": return "Max"
        case "ultra": return "Ultra"
        default: return nil
        }
    }

    /// Generous shaping admission, distinct from the ordinary pixel width.
    /// The caller keeps the full caption/model for hover and accessibility.
    /// A UTF-16 ceiling also prevents one combining-mark grapheme from admitting
    /// an arbitrarily large native string despite the character budget.
    static func nativeLabel(_ label: String, effortBadge badge: String? = nil) -> String {
        let characterLimit = 128
        let utf16Limit = 256
        var characters = 0
        var units = 0
        var fits = true
        for character in label {
            let size = String(character).utf16.count
            if characters == characterLimit || size > utf16Limit - units { fits = false; break }
            characters += 1
            units += size
        }
        guard !fits else { return label }
        let expectedSuffix = badge.flatMap {
            ["Min", "L", "M", "H", "XH", "Max", "Ultra"].contains($0) ? " (" + $0 + ")" : nil
        } ?? ""
        let suffix = !expectedSuffix.isEmpty && label.hasSuffix(expectedSuffix) ? expectedSuffix : ""
        let body = String(label.dropLast(suffix.count))
        let remainingCharacters = characterLimit - suffix.count - 1
        let remainingUnits = utf16Limit - suffix.utf16.count - 1
        let head = admittedCharacters(body, count: remainingCharacters / 2,
                                      units: remainingUnits / 2, fromEnd: false)
        let tail = admittedCharacters(body, count: remainingCharacters - head.count,
                                      units: remainingUnits - head.utf16.count, fromEnd: true)
        return head + "…" + tail + suffix
    }

    private static func admittedCharacters(_ value: String, count limit: Int,
                                            units unitLimit: Int, fromEnd: Bool) -> String {
        var admitted: [Character] = []
        var units = 0
        func admit(_ character: Character) -> Bool {
            let size = String(character).utf16.count
            guard admitted.count < limit, size <= unitLimit - units else { return false }
            admitted.append(character); units += size
            return true
        }
        if fromEnd {
            for character in value.reversed() { if !admit(character) { break } }
            return String(admitted.reversed())
        }
        for character in value { if !admit(character) { break } }
        return String(admitted)
    }

    private static func compact(_ value: String) -> String {
        value.split(whereSeparator: \.isWhitespace).joined(separator: " ")
    }

    private static func providerLabel(_ agent: String) -> String {
        if agent.hasPrefix("api:") { return compact(String(agent.dropFirst(4))) + " API" }
        return agent.isEmpty ? "Agent" : agent.prefix(1).uppercased() + agent.dropFirst()
    }

    private static func numeric(_ value: Substring, maximum: Int = 3) -> Bool {
        !value.isEmpty && value.count <= maximum && value.utf8.allSatisfy { (48...57).contains($0) }
    }

    private static func dottedVersion(_ value: Substring) -> Bool {
        let components = value.split(separator: ".", omittingEmptySubsequences: false)
        return (1...2).contains(components.count) && components.allSatisfy { numeric($0) }
    }

    private static func canonicalModel(_ model: String, agent: String) -> String {
        if agent == "claude" {
            let families = ["fable": "Fable", "opus": "Opus", "sonnet": "Sonnet", "haiku": "Haiku"]
            if let family = families[model] { return family }
            if model.hasPrefix("claude-") {
                var parts = model.dropFirst(7).split(separator: "-", omittingEmptySubsequences: false)
                if parts.count >= 3, let stamp = parts.last, stamp.count == 8, numeric(stamp, maximum: 8) {
                    parts.removeLast()
                }
                if (2...3).contains(parts.count), let family = families[String(parts[0])],
                   parts.dropFirst().allSatisfy({ numeric($0) }) {
                    return family + " " + parts.dropFirst().joined(separator: ".")
                }
            }
            // A preformatted canonical model may come from modelCaption.
            // Do not erase arbitrary aliases that happen to mention a provider.
            let canonicalPrefix = providerLabel(agent) + " "
            if model.hasPrefix(canonicalPrefix) {
                let tail = model.dropFirst(canonicalPrefix.count).split(separator: " ", omittingEmptySubsequences: false)
                if tail.count == 2, families.values.contains(String(tail[0])), dottedVersion(tail[1]) {
                    return tail.joined(separator: " ")
                }
            }
        }
        if agent == "codex" {
            let parts = model.split(separator: "-", omittingEmptySubsequences: false)
            if parts.count == 3, parts[0] == "gpt", dottedVersion(parts[1]),
               let family = ["sol": "Sol", "astra": "Astra", "luna": "Luna"][String(parts[2])] {
                return family
            }
            if parts.count == 3, parts[0] == "gpt", parts[2] == "codex", dottedVersion(parts[1]) {
                return "GPT-" + String(parts[1])
            }
            if model.hasPrefix("GPT-"), model.hasSuffix(" Codex") {
                let version = model.dropFirst(4).dropLast(6)
                if dottedVersion(version) { return "GPT-" + String(version) }
            }
        }
        return model
    }
}
