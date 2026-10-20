import Foundation

enum ProjectNewsAllocation {
    /// The available region excludes the existing Roadmap header. These are
    /// proposal-driven allocations, never document fitting-size measurements.
    static func height(available: CGFloat) -> CGFloat {
        if available >= 420 { return 180 }
        if available >= 288 { return 48 }
        return 0
    }
}

enum ProjectNewsText {
    struct Slice { let value: String; let truncated: Bool; let scalarVisits: Int }

    /// Bound physical text before TextKit sees it. Character-count prefixes can
    /// retain an enormous combining sequence even when their count is one.
    static func slice(_ input: String, bytes cap: Int) -> Slice {
        guard cap > 0 else { return Slice(value: "", truncated: !input.isEmpty, scalarVisits: 0) }
        func cost(_ scalar: Unicode.Scalar) -> Int {
            switch scalar.value { case 0...0x7f: return 1; case 0...0x7ff: return 2
            case 0...0xffff: return 3; default: return 4 }
        }
        var output = "", used = 0, visits = 0, truncated = false
        for original in input.unicodeScalars {
            visits += 1
            let scalar: Unicode.Scalar = original.properties.generalCategory == .control
                || CharacterSet.newlines.contains(original) ? " " : original
            let size = cost(scalar)
            if used + size > cap { truncated = true; break }
            output.unicodeScalars.append(scalar); used += size
        }
        if truncated, cap >= 3 {
            while used + 3 > cap, let removed = output.unicodeScalars.popLast() { used -= cost(removed) }
            output += "…"
        }
        return Slice(value: output, truncated: truncated, scalarVisits: visits)
    }

    static func sourceURL(_ raw: String?) -> URL? {
        guard let raw else { return nil }
        let bounded = slice(raw, bytes: 2048)
        guard !bounded.truncated, bounded.value == raw,
              let url = URL(string: raw), let scheme = url.scheme?.lowercased(),
              ["https", "http"].contains(scheme), !(url.host ?? "").isEmpty,
              url.user == nil, url.password == nil else { return nil }
        return url
    }
}

