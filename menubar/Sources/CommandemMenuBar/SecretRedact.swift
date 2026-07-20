import Foundation

// SecretRedact is the in-process Swift port of the Go `internal/secrets`
// masker (what `commandem redact` runs). It exists so display surfaces (the
// Diff pane, log tails) can mask credentials WITHOUT spawning a `commandem
// redact` subprocess per refresh -- the measured hot path: the FSEvents-driven
// diff refresh was fork+exec'ing `commandem redact` every few seconds during
// active work. The rules + mask token are kept byte-identical to secrets.go so
// the two never drift (SecretRedactTests asserts the shared corpus).
enum SecretRedact {
    private struct Rule { let kind: String; let re: NSRegularExpression; let maskValue: Bool }

    // Same detectors, order, and mask label as internal/secrets/secrets.go.
    // maskValue=true keeps capture group 1 (the "api_key="/"bearer " context)
    // and masks the rest; false replaces the whole match.
    private static let rules: [Rule] = {
        let specs: [(String, String, Bool)] = [
            ("private-key", #"(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?-----END [A-Z ]*PRIVATE KEY-----"#, false),
            ("aws-access-key", #"\b(?:AKIA|ASIA|AGPA|AIDA|AROA|ANPA)[0-9A-Z]{16}\b"#, false),
            ("github-token", #"\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{36}\b"#, false),
            ("github-pat", #"\bgithub_pat_[A-Za-z0-9_]{60,}\b"#, false),
            ("anthropic-key", #"\bsk-ant-[A-Za-z0-9_-]{20,}"#, false),
            ("openai-key", #"\bsk-(?:proj-)?[A-Za-z0-9_-]{20,}"#, false),
            ("google-key", #"\bAIza[0-9A-Za-z_-]{35}\b"#, false),
            ("slack-token", #"\bxox[baprs]-[A-Za-z0-9-]{10,}"#, false),
            ("stripe-key", #"\b(?:sk|rk)_live_[A-Za-z0-9]{20,}\b"#, false),
            ("jwt", #"\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}"#, false),
            ("bearer", #"(?i)(bearer\s+)[A-Za-z0-9._~+/=-]{16,}"#, true),
            ("assignment", #"(?i)((?:api[_-]?key|secret|token|password|passwd|pwd|access[_-]?key|auth[_-]?token|client[_-]?secret)["']?\s*[:=]\s*["']?)([^\s"'`]{8,})"#, true),
        ]
        return specs.compactMap { kind, pat, mv in
            (try? NSRegularExpression(pattern: pat)).map { Rule(kind: kind, re: $0, maskValue: mv) }
        }
    }()

    private static let maskLabel = "[redacted"

    /// apply masks likely credentials. Deterministic and idempotent (a
    /// `[redacted:...]` token contains no further matches). Applied per-rule
    /// sequentially, mirroring the Go ReplaceAllStringFunc chain.
    static func apply(_ text: String) -> String {
        // Honor the same opt-out env as the Go side.
        if ProcessInfo.processInfo.environment["COMMANDEM_NO_REDACT"] == "1"
            || ProcessInfo.processInfo.environment["POLARIS_NO_REDACT"] == "1" { return text }
        var out = text
        for rule in rules {
            let mask = "\(maskLabel):\(rule.kind)]"
            let ns = out as NSString
            let matches = rule.re.matches(in: out, range: NSRange(location: 0, length: ns.length))
            guard !matches.isEmpty else { continue }
            var result = ""
            var last = 0
            for m in matches {
                result += ns.substring(with: NSRange(location: last, length: m.range.location - last))
                if rule.maskValue, m.numberOfRanges >= 2, m.range(at: 1).location != NSNotFound {
                    result += ns.substring(with: m.range(at: 1)) + mask
                } else {
                    result += mask
                }
                last = m.range.location + m.range.length
            }
            result += ns.substring(from: last)
            out = result
        }
        return out
    }
}
