import SwiftUI

/// Settings for Probes: one master switch, one switch per kind, the idle window and the hourly cap. Every
/// choice is remembered in the app preferences. A chat can override these from its Probes badge.
struct ProbesSettingsSection: View {
    @AppStorage(ProbePrefs.enabledKey) private var master = true
    @AppStorage(ProbePrefs.kindKey(.restartContinue)) private var restart = true
    @AppStorage(ProbePrefs.kindKey(.stuckTurn)) private var stuck = true
    @AppStorage(ProbePrefs.kindKey(.idleNudge)) private var idle = true
    @AppStorage(ProbePrefs.kindKey(.limitReset)) private var limit = true
    @AppStorage(ProbePrefs.kindKey(.transientRetry)) private var retry = true
    @AppStorage(CommandemChat.autoContinueDelayKey) private var idleDelay = 180.0
    @AppStorage(ProbePrefs.maxPerHourKey) private var maxPerHour = ProbePrefs.defaultMaxPerHour

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Toggle("Probes", isOn: $master)
            Text("Probes keep a chat moving on their own and say so in the chat, with Undo. A probe never resends a finished turn, never passes an approval or your Stop, and stops after \(ProbeVocab.count(maxPerHour)) an hour in one chat.")
                .font(.caption).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            Group {
                Toggle("Continue after the app restarts", isOn: $restart)
                Toggle("Recover a finished turn that looks stuck", isOn: $stuck)
                Toggle("Nudge a chat that goes quiet mid-task (auto-continue)", isOn: $idle)
                HStack {
                    Text("Quiet for").foregroundStyle(.secondary)
                    Picker("", selection: $idleDelay) {
                        Text("Default (about 8 minutes)").tag(180.0)
                        Text("10 minutes").tag(600.0)
                        Text("15 minutes").tag(900.0)
                        Text("30 minutes").tag(1800.0)
                        Text("1 hour").tag(3600.0)
                    }.labelsHidden().frame(width: 190).disabled(!idle)
                }.padding(.leading, 20)
                Toggle("Continue when a usage limit resets", isOn: $limit)
                Toggle("Retry after a temporary provider or network error (up to 3 tries)", isOn: $retry)
                HStack {
                    Text("At most")
                    Stepper("\(ProbeVocab.count(maxPerHour)) an hour per chat", value: $maxPerHour, in: 1...30)
                }
            }
            .disabled(!master)
        }
    }
}
