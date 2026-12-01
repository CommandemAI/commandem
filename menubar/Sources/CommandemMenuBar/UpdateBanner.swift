import SwiftUI

/// A newer build is installed: sidebar actions adapt to the 58 pt rail.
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
    @Environment(\.renderContext) private var renderContext
    let model: CommandemModel
    var compact: Bool = false
    let onShowChangelog: () -> Void
    // Control density: the banner's two bordered buttons ride the standard
    // control-size ladder (Compact = the old .small, Regular/Large step up)
    // so the one thing this bar asks you to click is an easy target.
    @AppStorage(ControlDensityPrefs.key) private var densityRaw = ControlDensityPrefs.defaultName

    var body: some View {
        let _ = RenderWatch.tick("UpdateBanner", context: renderContext)
        if model.updateAvailable {
            if compact {
                Button { AppUpdateWatch.relaunch(requester: .button) } label: {
                    Image(systemName: "arrow.clockwise")
                        .font(.system(size: 16, weight: .medium))
                        .frame(width: 16, height: 16)
                        .overlay(alignment: .bottomTrailing) {
                            IconStatusBadge(
                                colour: IconStatusBadgeAppearance.statusColour(signal: .attention,
                                    style: StatusPalette.style, theme: ThemeStore.current),
                                ground: Surface.sidebar.color ?? Color(nsColor: .windowBackgroundColor),
                                iconSide: 16, state: .needsYou)
                        }
                        .frame(width: 40, height: 32)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .foregroundStyle(Color.accentColor)
                .help("Relaunch to update")
                .accessibilityLabel("Relaunch to update")
                .keyboardShortcut("r", modifiers: [.command, .shift])
                .frame(maxWidth: .infinity)
                .padding(.vertical, 5)
                .background(.thinMaterial)
                .overlay(alignment: .bottom) { Divider() }
            } else {
                // Layout: the two ACTIONS own the bar. "What's new" sits before
                // Relaunch (read the change, then take it), and Relaunch fills the
                // remaining width -- it is the only thing the banner is asking you
                // to do, so it should be the easiest target in the window rather
                // than a small control tucked at one edge.
                HStack(spacing: Space.sm) {
                    // No status icon: in a sidebar-width bar the prominent
                    // Relaunch button IS the signal, and an arrow beside it only
                    // spends width the button needs (owner: "isn't that
                    // redundant"). The sparkles button carries the secondary
                    // action; nothing else earns the pixels.
                    // Icon-only: this rides the SIDEBAR column, which is too
                    // narrow for a second text label without truncating the one
                    // that matters.
                    Button(action: onShowChangelog) {
                        Image(systemName: "sparkles")
                    }
                    .controlSize(bannerControlSize).fixedSize()
                    .help("See what changed in the installed update")
                    Button { AppUpdateWatch.relaunch(requester: .button) } label: {
                        Text(RelaunchProgress.buttonTitle(
                            inProgress: RelaunchProgress.shared.inProgress,
                            waiting: RelaunchProgress.shared.waitingChats))
                            .frame(maxWidth: .infinity)
                    }
                    .buttonStyle(.borderedProminent).controlSize(bannerControlSize)
                    .keyboardShortcut("r", modifiers: [.command, .shift])
                }
                .padding(EdgeInsets(top: 5, leading: Space.md, bottom: 5, trailing: Space.md))
                .frame(maxWidth: .infinity)
                .background(.thinMaterial)
                .overlay(alignment: .bottom) { Divider() }
                .accessibilityElement(children: .contain)
                .accessibilityLabel("A new build is installed. Relaunch to update.")
            }
        } else if let f = model.hookBuildFailure {
            // The other stale-code case: the hook's background build DIED,
            // so nothing newer than the running app was installed at all.
            // Persistent until a later build succeeds (the hook clears the
            // marker) or the user dismisses it for this process.
            HStack(spacing: Space.sm) {
                Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(.orange)
                Text("App build failed at \(f.shortSHA): \(f.reason). Installed app is behind.")
                    .lineLimit(1).truncationMode(.middle)
                    .frame(maxWidth: .infinity, alignment: .leading)
                Button("Open Log") {
                    LinkOpen.open(URL(fileURLWithPath: f.log), flash: { model.flash($0) })
                }
                .controlSize(bannerControlSize).fixedSize()
                .disabled(f.log.isEmpty)
                Button("Dismiss") { model.hookBuildFailure = nil }
                    .controlSize(bannerControlSize).fixedSize()
            }
            .padding(EdgeInsets(top: 5, leading: Space.md, bottom: 5, trailing: Space.md))
            .frame(maxWidth: .infinity)
            .background(.thinMaterial)
            .overlay(alignment: .bottom) { Divider() }
            .accessibilityElement(children: .contain)
            .accessibilityLabel("The background app build failed. The installed app is behind the commit.")
        }
    }

    private var bannerControlSize: ControlSize {
        ControlDensityPrefs.controlSize(ControlDensityPrefs.effective(densityRaw))
    }
}
