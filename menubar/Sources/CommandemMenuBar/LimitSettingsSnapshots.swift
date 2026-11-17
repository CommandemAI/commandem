#if DEBUG
import AppKit
import SwiftUI

enum LimitSettingsSnapshotCatalog {
    static let cases = ["failover", "failover-narrow", "wait-preset", "wait-custom", "windows"]
    static var names: [String] {
        cases.flatMap { name in ["light", "dark"].map { "limit-settings-\(name)-\($0).png" } }
    }
}

extension Snapshot {
    /// Synthetic rule and menu data only: nothing reads the real CLI, accounts
    /// or preferences. `COMMANDEM_SNAPSHOT_ONLY=limit-settings` renders just these.
    static func renderLimitSettingsSamples(into dir: String) {
        let choices = FallbackChoices(
            models: [
                .init(agent: "claude", title: "Claude", models: [
                    .init(value: "opus", label: "Opus (latest)"),
                    .init(value: "sonnet", label: "Sonnet (latest)"),
                    .init(value: "haiku", label: "Haiku (latest)")]),
                .init(agent: "codex", title: "Codex", models: [
                    .init(value: "gpt-5.5", label: "gpt-5.5")]),
            ],
            accounts: [.init(value: "default", label: "default"), .init(value: "work", label: "work")],
            agents: [.init(value: "claude", label: "Claude"), .init(value: "codex", label: "Codex"),
                     .init(value: "codex@work", label: "Codex (work)")])
        let windows = ["five_hour", "seven_day", "daily", "unknown"]
        func rule(_ action: String, wait: String = "6h", then: String = "stop", chain: [String] = [],
                  windows: [String: String] = [:]) -> LimitSettingsSection.Rule {
            var r = LimitSettingsSection.Rule()
            r.on_exhausted = action; r.wait_max = wait; r.then = then; r.failover = chain; r.windows = windows
            return r
        }
        let cases: [(String, LimitSettingsSection.Rule, CGFloat)] = [
            ("failover", rule("failover", then: "queue",
                              chain: ["model:opus", "model:sonnet", "account:work"]), 560),
            ("failover-narrow", rule("failover", chain: ["model:opus", "agent:codex@work", "future:thing"]), 440),
            ("wait-preset", rule("wait", wait: "12h"), 560),
            ("wait-custom", rule("wait", wait: "90m"), 560),
            ("windows", rule("wait", windows: ["five_hour": "wait", "seven_day": "stop", "monthly": "pause"]), 560),
        ]
        for (name, value, width) in cases {
            for dark in [false, true] {
                shot("limit-settings-\(name)-\(dark ? "dark" : "light")", into: dir,
                     size: CGSize(width: width, height: 520)) {
                    Form {
                        Section("Quota limits") {
                            LimitSettingsSection(commandemPath: nil, fixtureRule: value,
                                                 fixtureChoices: choices, fixtureWindows: windows)
                        }
                    }
                    .formStyle(.grouped)
                    .preferredColorScheme(dark ? .dark : .light)
                }
            }
        }
    }
}
#endif
