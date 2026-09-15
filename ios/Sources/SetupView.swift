import SwiftUI
import UIKit

// SetupView is first-run config. The PRIMARY path is scan-to-pair: run
// `commandem pair` on the Mac, scan the QR, and the phone gets its OWN revocable
// token in one step (no 64-char paste). Manual URL+token stays as the advanced
// fallback. Connect/pair both validate against the server before saving.
struct SetupView: View {
    @EnvironmentObject var api: CommandemAPI
    @State private var url = ""
    @State private var token = ""
    @State private var testing = false
    @State private var error: String?
    @State private var scanning = false
    @State private var pairing = false

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    Button {
                        error = nil
                        scanning = true
                    } label: {
                        Label(pairing ? "Pairing…" : "Scan to pair", systemImage: "qrcode.viewfinder")
                            .frame(maxWidth: .infinity)
                    }
                    .disabled(pairing)
                    .buttonStyle(.borderedProminent)
                } header: {
                    Text("Pair this device")
                } footer: {
                    Text("Run `commandem pair` on your Mac and scan the QR. This device gets its own token you can revoke any time — nothing leaves your machine.")
                }

                if let error {
                    Text(error).foregroundStyle(.red).font(.callout)
                }

                Section {
                    TextField("http://100.x.y.z:7375", text: $url)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .keyboardType(.URL)
                    SecureField("Bearer token", text: $token)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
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
                } header: {
                    Text("Advanced: manual token")
                } footer: {
                    Text("Or point this at `commandem web` and paste the static token from your token file.")
                }

                Section {
                    Button("Try the demo", systemImage: "sparkles") { api.enterDemo() }
                } footer: {
                    Text("Explore the app with sample data. No server, nothing leaves the phone.")
                }
            }
            .mobileThemedScrollableBackground()
            .navigationTitle("Commandem")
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
        .onAppear { url = api.baseURL }
    }

    private func handleScan(_ scanned: String) async {
        guard let payload = PairingPayload(scanned) else {
            error = "That QR isn't a Commandem pairing code."
            return
        }
        pairing = true
        error = nil
        do {
            try await api.pair(url: payload.url, code: payload.code, name: UIDevice.current.name)
            // api.pair sets configured = true on success -> RootView switches.
        } catch {
            self.error = error.localizedDescription
        }
        pairing = false
    }

    private func connect() async {
        testing = true; error = nil
        api.baseURL = url
        api.token = token
        do {
            try await api.testConnection()
            api.configured = true
        } catch {
            self.error = error.localizedDescription
            api.configured = false
        }
        testing = false
    }
}
