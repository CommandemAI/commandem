#if DEBUG
import SwiftUI

// Snapshot case for the member messages view: fixed fixture covering several
// kinds, plus the private-chat reason. Midnight only (the document uses
// system colors; the theme is the surface).
enum SquadronMemberMessagesSnapshotCatalog {
    static let names = ["squadron-member-messages.png", "squadron-member-messages-private.png"]
    static let fixture = #"""
    {"messages":[
    {"at":"2026-12-09T07:00:00Z","kind":"brief","from":"coordinator","text":"Build the member messages view. Run the verb off the main thread."},
    {"at":"2026-12-09T07:02:10Z","kind":"text","text":"Reading the squadron views before changing anything."},
    {"at":"2026-12-09T07:02:40Z","kind":"tool_call","tool":"Bash","text":"commandem squadron messages Commandem sq-a6c541c1 --json"},
    {"at":"2026-12-09T07:02:42Z","kind":"tool_result","tool":"Bash","text":"{\"messages\":[]}"},
    {"at":"2026-12-09T07:10:00Z","kind":"note_in","from":"admiral","text":"Keep the diff to the member row small."},
    {"at":"2026-12-09T07:11:00Z","kind":"note_out","to":"coordinator","text":"Acknowledged."},
    {"at":"2026-12-09T07:20:00Z","kind":"beat","text":"running: wiring the sheet"},
    {"at":"2026-12-09T07:30:00Z","kind":"commit","text":"feat(squadron): member messages view","truncated":true},
    {"at":"2026-12-09T07:40:00Z","kind":"landing","text":"landed on main"}
    ]}
    """#
    static let privateFixture = #"{"messages":[],"reason":"private chat"}"#
}

extension Snapshot {
    static func renderSquadronMemberMessagesSamples(into dir: String) {
        let prior = ThemeStore.verificationOverride
        defer { ThemeStore.verificationOverride = prior }
        let theme = toolbarFixtureThemeForBar(dark: true)
        ThemeStore.verificationOverride = theme
        withAppearancePref(dark: true) {
            for (name, json) in [(SquadronMemberMessagesSnapshotCatalog.names[0], SquadronMemberMessagesSnapshotCatalog.fixture),
                                 (SquadronMemberMessagesSnapshotCatalog.names[1], SquadronMemberMessagesSnapshotCatalog.privateFixture)] {
                let model = SquadronMemberMessagesModel()
                model.apply(output: json)
                shot(name.replacingOccurrences(of: ".png", with: ""), into: dir, size: CGSize(width: 560, height: 460)) {
                    SquadronMemberMessagesView(model: model, title: "swift-member-view")
                        .themedSurface(.base, fallback: Color.clear)
                        .themedForeground()
                        .preferredColorScheme(.dark)
                }
            }
        }
    }
}
#endif
