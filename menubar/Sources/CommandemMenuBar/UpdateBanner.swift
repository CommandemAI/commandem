import SwiftUI

/// "A newer build is installed" — shown across the FULL window width.
///
/// This used to be a `.safeAreaInset` on the sidebar, which put it in a narrow
/// left column the user does not look at. Its own comment conceded the
/// consequence ("the sidebar column is too narrow for a text label"), and the
/// result was exactly the failure the staleness watch exists to prevent: the
/// user ran hours-old code while the notice sat somewhere they never saw.
/// Three freezes in one day were diagnosed against already-fixed builds
/// because of it.
///
/// Extracted as its own view rather than inlined, because the window body
/// already exceeds SwiftUI's type-check budget — adding a modifier there
/// fails to compile outright.
///
/// Relaunching is always the USER's click. An install must never restart a
/// running app (the no-kill doctrine): it would kill a session mid-thought,
/// and with parallel agent sessions committing, at random moments.
struct UpdateBanner: View {
    let model: CommandemModel
    let onShowChangelog: () -> Void

    var body: some View {
        let _ = RenderWatch.tick("UpdateBanner")
        if model.updateAvailable {
            HStack(spacing: Space.sm) {
                Image(systemName: "arrow.down.circle.fill")
                    .foregroundStyle(Color.accentColor)
                    .accessibilityHidden(true)
                // Full width now, so the notice can actually say what it is
                // instead of being an unlabelled icon.
                Text("A new build is installed")
                    .font(.callout)
                Spacer(minLength: Space.sm)
                Button(action: onShowChangelog) {
                    Label("What's new", systemImage: "sparkles")
                }
                .controlSize(.small).fixedSize()
                Button("Relaunch to Update") { AppUpdateWatch.relaunch() }
                    .buttonStyle(.borderedProminent).controlSize(.small)
                    .fixedSize()
                    .keyboardShortcut("r", modifiers: [.command, .shift])
            }
            .padding(EdgeInsets(top: 5, leading: Space.md, bottom: 5, trailing: Space.md))
            .frame(maxWidth: .infinity)
            .background(.thinMaterial)
            .overlay(alignment: .bottom) { Divider() }
            .accessibilityElement(children: .contain)
            .accessibilityLabel("A new build is installed. Relaunch to update.")
        }
    }
}
