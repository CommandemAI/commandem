import SwiftUI
import UIKit

// SetupView is first-run config. The PRIMARY path is scan-to-pair: open Home >
// Connect your phone on the Mac, scan its QR, and the phone gets its OWN
// revocable token in one step (no 64-char paste). Manual URL+token stays as the
// advanced fallback. Connect/pair both validate before saving.
struct SetupView: View {
    @EnvironmentObject var api: CommandemAPI
    let addingProfile: Bool
    var onConnected: (() -> Void)?
    @State private var url = ""
    @State private var token = ""
    @State private var testing = false
    @State private var error: String?
    @State private var scanning = false
    @State private var pairing = false

    init(addingProfile: Bool = false, onConnected: (() -> Void)? = nil) {
        self.addingProfile = addingProfile
        self.onConnected = onConnected
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    Button {
                        error = nil
                        scanning = true
                    } label: {
                        Label(pairing || api.pairingInProgress ? "Pairing…" : "Scan to pair",
                              systemImage: "qrcode.viewfinder")
                            .frame(maxWidth: .infinity)
                    }
                    .disabled(pairing || api.pairingInProgress)
                    .buttonStyle(.borderedProminent)
                    .accessibilityIdentifier("setup.scan")
                } header: {
                    Text("Pair this device")
                } footer: {
                    Text("On your Mac, open Commandem and choose Connect your phone, then scan the QR. This device gets its own token you can revoke any time. Nothing leaves your machine.")
                }

                if let error {
                    Text(error).foregroundStyle(.red).font(.callout)
                }
                if let error = api.pairingError {
                    Text(error).foregroundStyle(.red).font(.callout)
                        .accessibilityIdentifier("setup.pairing.error")
                }

                Section {
                    TextField("https://100.x.y.z:7375", text: $url)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .keyboardType(.URL)
                        .accessibilityIdentifier("setup.url")
                    SecureField("Bearer token", text: $token)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .accessibilityIdentifier("setup.token")
                    Button {
                        Task { await connect() }
                    } label: {
                        HStack {
                            Text("Connect")
                            if testing { Spacer(); ProgressView() }
                        }
                    }
                    .disabled(testing || url.trimmingCharacters(in: .whitespaces).isEmpty
                              || token.trimmingCharacters(in: .whitespaces).isEmpty)
                    .accessibilityIdentifier("setup.connect")
                } header: {
                    Text("Advanced: manual token")
                } footer: {
                    Text("Or point this at `commandem web` and paste the static token from your token file.")
                }

                Section {
                    Button("Try the demo", systemImage: "sparkles") { api.enterDemo() }
                        .accessibilityIdentifier("setup.demo")
                } footer: {
                    Text("Explore the app with sample data. No server, nothing leaves the phone.")
                }
            }
            .mobileThemedScrollableBackground()
            .accessibilityIdentifier("setup.screen")
            .navigationTitle(addingProfile ? "Add a Mac" : "Commandem")
            .sheet(isPresented: $scanning) {
                NavigationStack {
                    QRScannerView(
                        onScan: { scanned in
                            scanning = false
                            Task { await handleScan(scanned) }
                        },
                        onError: { msg in scanning = false; error = msg }
                    )
                    .ignoresSafeArea()
                    .navigationTitle("Scan the QR")
                    .navigationBarTitleDisplayMode(.inline)
                    .toolbar {
                        ToolbarItem(placement: .cancellationAction) {
                            Button("Cancel") { scanning = false }
                        }
                    }
                }
            }
        }
        .onAppear { if !addingProfile { url = api.baseURL } }
    }

    private func handleScan(_ scanned: String) async {
        guard PairingPayload(scanned) != nil, let scannedURL = URL(string: scanned) else {
            error = "That QR isn't a Commandem pairing code."
            return
        }
        pairing = true
        error = nil
        await api.handlePairingURL(scannedURL, deviceName: UIDevice.current.name)
        // api.pair sets configured = true on success -> RootView switches.
        if api.configured { onConnected?() }
        pairing = false
    }

    private func connect() async {
        testing = true; error = nil
        do {
            try await api.connect(url: url, token: token)
            onConnected?()
        } catch {
            self.error = MobileReadFailure.reason(for: error, pairing: true)
        }
        testing = false
    }
}
