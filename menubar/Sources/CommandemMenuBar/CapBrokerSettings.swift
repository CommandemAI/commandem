import SwiftUI

// The GUI half of the CapBroker enrollment (phase 136), so a public/OSS user can
// enroll the un-forgeable Touch ID factor (and the passphrase fallback) without
// the CLI -- a security feature that only exists at the command line won't get
// used. It shells the SAME verbs the terminal does: status via `cap touchid
// --check` / `cap passphrase --check` (no prompt), enrollment via `cap touchid`
// (the helper shows the system biometric sheet) and `cap passphrase --stdin`
// (the passphrase is piped from the SecureField, never echoed).
//
// This is a STATIC settings surface -- no streaming/live state, so it is off the
// transcript perf path; the only work is on-appear status reads and on-tap
// enrollment, both async off the main actor. It refuses nothing the CLI allows
// and grants nothing the CLI doesn't: enrollment still refuses an agent context
// and requires the current passphrase to replace one, all enforced Go-side.
struct CapBrokerSettingsSection: View {
    let commandemPath: String?
    var fixture: Bool = false

    @State private var touchIDEnrolled = false
    @State private var passphraseEnrolled = false
    @State private var busy = false
    @State private var note = ""
    @State private var noteIsError = false
    @State private var currentPass = ""
    @State private var newPass = ""

    private let minPassphrase = 12

    var body: some View {
        GroupBox {
            VStack(alignment: .leading, spacing: 12) {
                Text("Let an unattended run reach a hard-floor command (push, cloud CLIs, ssh) through a live human approval at spawn -- the wall stays whole, this is a door beside it. Enroll a factor here, then authorize commands with `commandem autopilot --cap`.")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)

                touchIDRow
                Divider()
                passphraseRow

                if !note.isEmpty {
                    Text(note)
                        .font(.caption)
                        .foregroundStyle(noteIsError ? StatusPalette.bad : .secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            .padding(8)
        } label: {
            Label("Hard-floor authorization (CapBroker)", systemImage: "lock.shield")
                .font(.callout.weight(.semibold))
        }
        .padding(.horizontal, Space.md)
        .padding(.bottom, Space.sm)
        .task { if !fixture { await refresh() } }
    }

    // MARK: Touch ID -- the preferred, un-forgeable factor.
    private var touchIDRow: some View {
        HStack(alignment: .top, spacing: 10) {
            statusDot(touchIDEnrolled)
            VStack(alignment: .leading, spacing: 2) {
                Text("Touch ID  (recommended)").font(.callout.weight(.medium))
                Text(touchIDEnrolled
                     ? "Enrolled. Every authorization needs your fingerprint; the key never leaves the Secure Enclave, so an agent can't forge it."
                     : "The un-forgeable factor: a Secure Enclave key that requires your fingerprint to authorize. An agent can't produce one.")
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            Spacer()
            Button(touchIDEnrolled ? "Re-enroll" : "Enroll Touch ID") { Task { await enrollTouchID() } }
                .disabled(busy)
        }
    }

    // MARK: Passphrase -- the fallback factor.
    private var passphraseRow: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 10) {
                statusDot(passphraseEnrolled)
                VStack(alignment: .leading, spacing: 2) {
                    Text("Passphrase  (fallback)").font(.callout.weight(.medium))
                    Text("Used only when Touch ID isn't enrolled. Weaker: a passphrase file can be deleted by a local process, so prefer Touch ID.")
                        .font(.caption).foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
                Spacer()
            }
            HStack(spacing: 8) {
                if passphraseEnrolled {
                    SecureField("Current passphrase", text: $currentPass)
                        .textFieldStyle(.roundedBorder).frame(maxWidth: 180)
                }
                SecureField("New passphrase (\(minPassphrase)+ chars)", text: $newPass)
                    .textFieldStyle(.roundedBorder).frame(maxWidth: 220)
                Button(passphraseEnrolled ? "Replace" : "Set passphrase") { Task { await setPassphrase() } }
                    .disabled(busy || newPass.count < minPassphrase
                              || (passphraseEnrolled && currentPass.isEmpty))
            }
        }
    }

    private func statusDot(_ on: Bool) -> some View {
        Image(systemName: on ? "checkmark.circle.fill" : "circle")
            .foregroundStyle(on ? StatusPalette.good : Color.secondary)
            .help(on ? "Enrolled" : "Not enrolled")
    }

    // MARK: Actions

    private func refresh() async {
        let t = await CommandemExec.capture(commandemPath: commandemPath, ["cap", "touchid", "--check"])
        let p = await CommandemExec.capture(commandemPath: commandemPath, ["cap", "passphrase", "--check"])
        touchIDEnrolled = t.exitCode == 0
        passphraseEnrolled = p.exitCode == 0
    }

    private func enrollTouchID() async {
        busy = true; defer { busy = false }
        note = "Confirm the Touch ID prompt…"; noteIsError = false
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["cap", "touchid"])
        if r.exitCode == 0 {
            note = "Touch ID enrolled. It's now the preferred factor for hard-floor grants."
            noteIsError = false
        } else {
            // Surface the real reason (helper not installed / biometrics off / declined).
            note = r.stderr.isEmpty ? "Touch ID enrollment failed." : r.stderr
            noteIsError = true
        }
        await refresh()
    }

    private func setPassphrase() async {
        busy = true; defer { busy = false }
        // [new] to enroll, [current, new] to replace -- the CLI's --stdin contract.
        let stdin = passphraseEnrolled ? "\(currentPass)\n\(newPass)" : newPass
        let r = await CommandemExec.capture(commandemPath: commandemPath,
                                            ["cap", "passphrase", "--stdin"], stdin: stdin)
        if r.exitCode == 0 {
            note = "Passphrase enrolled." + (touchIDEnrolled ? " (Touch ID stays the preferred factor.)" : "")
            noteIsError = false
            currentPass = ""; newPass = ""
        } else {
            note = r.stderr.isEmpty ? "Enrollment failed." : r.stderr
            noteIsError = true
        }
        await refresh()
    }
}
