import SwiftUI

// Auto-continue (autopilot / runner) DEFAULTS. The unattended runtime is the
// app's richest surface (max-turns, budget, verify, seed, model, effort,
// worktree, the honest-failure clause) but had no GUI home -- every launch used
// hard defaults. This section persists the defaults the app's autopilot/conduct
// launches read, and the progress-update CADENCE (owner: "5 min is too
// frequent; make the frequency a preference"). Stored as @AppStorage so the CLI
// bridge and the launch paths read one source.
//
// Keys are namespaced commandem.autocontinue.* so a future `commandem prefs`
// mirror can adopt them.
enum AutoContinuePrefs {
    static let maxTurnsKey = "commandem.autocontinue.maxTurns"
    static let maxBudgetKey = "commandem.autocontinue.maxBudgetUSD"
    static let modelKey = "commandem.autocontinue.model"
    static let effortKey = "commandem.autocontinue.effort"
    static let verifyGuardKey = "commandem.autocontinue.verifyGuard"
    static let seedKey = "commandem.autocontinue.seed"
    static let worktreeKey = "commandem.autocontinue.worktree"
    static let honestClauseKey = "commandem.autocontinue.honestFailure"
    // Progress-update cadence in MINUTES; 0 = only on completion.
    static let progressCadenceKey = "commandem.autocontinue.progressCadenceMinutes"
    // Progress detail: "status" (deterministic, ZERO tokens -- read from the run's
    // receipt + log) or "summary" (a natural-language gloss).
    static let progressDetailKey = "commandem.autocontinue.progressDetail"
    // The model for the OPTIONAL summary -- cost-first by default (on-device
    // apple / local / haiku), NEVER the run's expensive model, since a status
    // ping fires repeatedly and must not spend real quota.
    static let progressModelKey = "commandem.autocontinue.progressModel"
}

struct AutoContinueSettingsSection: View {
    @AppStorage(AutoContinuePrefs.maxTurnsKey) private var maxTurns = 25
    @AppStorage(AutoContinuePrefs.maxBudgetKey) private var maxBudget = 10.0
    @AppStorage(AutoContinuePrefs.modelKey) private var model = "default"
    @AppStorage(AutoContinuePrefs.effortKey) private var effort = "default"
    @AppStorage(AutoContinuePrefs.verifyGuardKey) private var verifyGuard = true
    @AppStorage(AutoContinuePrefs.seedKey) private var seed = true
    @AppStorage(AutoContinuePrefs.worktreeKey) private var worktree = false
    @AppStorage(AutoContinuePrefs.honestClauseKey) private var honestClause = true
    @AppStorage(AutoContinuePrefs.progressCadenceKey) private var cadence = 30
    @AppStorage(AutoContinuePrefs.progressDetailKey) private var progressDetail = "status"
    @AppStorage(AutoContinuePrefs.progressModelKey) private var progressModel = "cheap"

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Text("Max turns")
                Spacer()
                Stepper("\(maxTurns)", value: $maxTurns, in: 1...200).frame(width: 130)
            }
            HStack {
                Text("Max budget (USD)")
                Spacer()
                TextField("", value: $maxBudget, format: .number).frame(width: 70)
                    .textFieldStyle(.roundedBorder).multilineTextAlignment(.trailing)
            }
            HStack {
                Text("Model")
                Spacer()
                Picker("", selection: $model) {
                    Text("Default").tag("default")
                    Text("Haiku").tag("haiku"); Text("Sonnet").tag("sonnet"); Text("Opus").tag("opus")
                }.labelsHidden().frame(width: 130)
            }
            HStack {
                Text("Effort")
                Spacer()
                Picker("", selection: $effort) {
                    Text("Default").tag("default")
                    Text("Low").tag("low"); Text("Medium").tag("medium"); Text("High").tag("high")
                }.labelsHidden().frame(width: 130)
            }
            Divider()
            Toggle("Reject a gamed verify pass (verify-guard)", isOn: $verifyGuard)
            Toggle("Seed turn 1 with project state + cross-project memory", isOn: $seed)
            Toggle("Honest-failure clause in the continuation prompt", isOn: $honestClause)
            Toggle("Isolate runs in a throwaway git worktree by default", isOn: $worktree)
            Divider()
            HStack {
                Text("Progress updates")
                Spacer()
                Picker("", selection: $cadence) {
                    Text("On completion only").tag(0)
                    Text("Every 15 min").tag(15)
                    Text("Every 30 min").tag(30)
                    Text("Every hour").tag(60)
                    Text("Every 2 hours").tag(120)
                }.labelsHidden().frame(width: 170)
            }
            HStack {
                Text("Progress detail")
                Spacer()
                Picker("", selection: $progressDetail) {
                    Text("Status only (free)").tag("status")
                    Text("AI summary").tag("summary")
                }.labelsHidden().frame(width: 170)
            }
            if progressDetail == "summary" {
                HStack {
                    Text("Summary model")
                    Spacer()
                    Picker("", selection: $progressModel) {
                        Text("Cheapest / on-device (free)").tag("cheap")
                        Text("Haiku").tag("haiku")
                    }.labelsHidden().frame(width: 210)
                }
            }
            Text(progressDetail == "status"
                 ? "Status-only is FREE -- turns, cost, and last action are read from the run's own receipt + log, no model call."
                 : "The summary routes cost-first to the cheapest available model (on-device apple / local / Haiku) -- never the run's own model, since a ping fires repeatedly.")
                .font(.caption).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
        }
    }
}
