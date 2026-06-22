import AppKit
import SwiftTerm
import SwiftUI

// PolarisTerminal embeds a REAL interactive terminal -- SwiftTerm's
// LocalProcessTerminalView, a PTY running the user's $SHELL in the project
// working dir. Unlike the quick-command runner (PolarisShell) it runs
// vim/htop/claude, keeps `cd` state, does line editing, and renders ANSI
// colors. It honors polaris's theme: background/foreground follow the
// appearance mode, caret + selection follow the accent, the font follows the
// chat font-size pref, and a color-blind-safe ANSI palette rides the same
// `polaris.colorBlindSafe` toggle the rest of the app uses.

// 8-bit RGB (0-255) -> SwiftTerm.Color (0-65535). 257 == 65535/255.
private func stColor(_ r: Int, _ g: Int, _ b: Int) -> SwiftTerm.Color {
    SwiftTerm.Color(red: UInt16(r * 257), green: UInt16(g * 257), blue: UInt16(b * 257))
}

// ansiPalette returns the 16 ANSI colors. The CB-safe variant swaps the
// red/green pair -- the red-green-confusion problem in test/diff/`ls` output
// -- for the Okabe-Ito vermilion / bluish-green, which stay distinguishable
// across the common CVD types; the other 14 are a standard Tango-ish set.
private func ansiPalette(cbSafe: Bool) -> [SwiftTerm.Color] {
    let red    = cbSafe ? stColor(213, 94, 0)   : stColor(204, 0, 0)
    let green  = cbSafe ? stColor(0, 158, 115)  : stColor(78, 154, 6)
    let bRed   = cbSafe ? stColor(230, 159, 0)  : stColor(239, 41, 41)
    let bGreen = cbSafe ? stColor(86, 180, 233) : stColor(138, 226, 52)
    return [
        stColor(46, 52, 54),    red,   green, stColor(196, 160, 0),
        stColor(52, 101, 164),  stColor(117, 80, 123), stColor(6, 152, 154), stColor(211, 215, 207),
        stColor(85, 87, 83),    bRed,  bGreen, stColor(252, 233, 79),
        stColor(114, 159, 207), stColor(173, 127, 168), stColor(52, 226, 226), stColor(238, 238, 236),
    ]
}

struct PolarisTerminal: NSViewRepresentable {
    let workingDir: String
    let isDark: Bool
    let accent: NSColor
    let cbSafe: Bool
    let fontSize: CGFloat

    func makeNSView(context: Context) -> LocalProcessTerminalView {
        let tv = LocalProcessTerminalView(frame: CGRect(x: 0, y: 0, width: 640, height: 420))
        applyTheme(to: tv)
        // Never spawn a shell under the snapshot harness (render-then-exit).
        if !isSnapshotting {
            let shell = ProcessInfo.processInfo.environment["SHELL"] ?? "/bin/zsh"
            var env = ProcessInfo.processInfo.environment
            env["TERM"] = "xterm-256color"
            let envArray = env.map { "\($0.key)=\($0.value)" }
            // -l (login) so the user's full PATH/env loads, like Terminal.app.
            tv.startProcess(executable: shell, args: ["-l"], environment: envArray,
                            execName: nil,
                            currentDirectory: workingDir.isEmpty ? nil : workingDir)
        }
        return tv
    }

    func updateNSView(_ tv: LocalProcessTerminalView, context: Context) {
        // Re-apply on any theme change (mode/accent/cbSafe/font). The process
        // is NOT respawned here -- only makeNSView spawns, so a theme tweak
        // recolors the live shell in place.
        applyTheme(to: tv)
    }

    private func applyTheme(to tv: LocalProcessTerminalView) {
        tv.font = NSFont.monospacedSystemFont(ofSize: fontSize, weight: .regular)
        tv.nativeBackgroundColor = isDark ? NSColor(white: 0.11, alpha: 1) : NSColor(white: 0.99, alpha: 1)
        tv.nativeForegroundColor = isDark ? NSColor(white: 0.90, alpha: 1) : NSColor(white: 0.15, alpha: 1)
        tv.caretColor = accent
        tv.selectedTextBackgroundColor = accent.withAlphaComponent(0.30)
        tv.installColors(ansiPalette(cbSafe: cbSafe))
    }
}

// TerminalTabView is the themed SwiftUI wrapper: it reads the app theme prefs,
// resolves them to concrete values, and feeds PolarisTerminal. A header shows
// the working dir + a Restart button (bumps an id so the PTY is recreated).
struct TerminalTabView: View {
    let workingDir: String

    @AppStorage(ThemePrefs.modeKey) private var appearanceMode = "system"
    @AppStorage(ThemePrefs.accentKey) private var accentName = "system"
    @AppStorage(StatusPalette.cbSafeKey) private var colorBlindSafe = false
    @AppStorage(ChatAppearancePrefs.sizeKey) private var chatFontSize = "Medium"
    @State private var restartToken = 0

    private var isDark: Bool {
        switch AppearanceMode(rawValue: appearanceMode) {
        case .dark: return true
        case .light: return false
        default:
            return NSApp.effectiveAppearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua
        }
    }
    private var accentNS: NSColor {
        if let c = AccentChoice(rawValue: accentName)?.color { return NSColor(c) }
        return .controlAccentColor
    }
    private var fontSize: CGFloat {
        switch chatFontSize {
        case "Small": return 12
        case "Large": return 15
        default: return 13
        }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 8) {
                Image(systemName: "terminal").foregroundStyle(.secondary).accessibilityHidden(true)
                Text(workingDir.isEmpty ? "(no working dir)" : workingDir)
                    .font(.caption).foregroundStyle(.secondary)
                    .lineLimit(1).truncationMode(.middle)
                Spacer()
                Button { restartToken += 1 } label: {
                    Image(systemName: "arrow.clockwise")
                }
                .buttonStyle(.borderless)
                .help("Restart the terminal (new shell)")
                .accessibilityLabel("Restart terminal")
            }
            .padding(.horizontal).padding(.top, 8)

            PolarisTerminal(workingDir: workingDir, isDark: isDark,
                            accent: accentNS, cbSafe: colorBlindSafe, fontSize: fontSize)
                .id(restartToken)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }
}

// ShellTab is the Shell-tab container: a real interactive Terminal (default)
// or the fast quick-command runner, switchable. The runner stays because it's
// a different tool -- one-shot commands with copyable, selectable output and
// shell history -- not a worse terminal.
struct ShellTab: View {
    let project: String
    let workingDir: String
    @ObservedObject var model: PolarisModel
    @AppStorage("polaris.shellMode") private var mode = "terminal"

    var body: some View {
        VStack(spacing: 0) {
            Picker("", selection: $mode) {
                Text("Terminal").tag("terminal")
                Text("Quick command").tag("quick")
            }
            .pickerStyle(.segmented).labelsHidden()
            .fixedSize()
            .padding(.horizontal).padding(.top, 8)

            if mode == "terminal" {
                TerminalTabView(workingDir: workingDir)
            } else {
                ShellPaneView(project: project, workingDir: workingDir, model: model)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }
}
