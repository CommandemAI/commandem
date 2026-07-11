import SwiftUI

// SetupView is first-run config: the server address (the `commandem web` URL, over
// LAN/Tailscale) + the bearer token. Connect tests /api/status before saving,
// so a bad URL/token is caught here rather than looking like an empty dashboard.
struct SetupView: View {
    @EnvironmentObject var api: CommandemAPI
    @State private var url = ""
    @State private var token = ""
    @State private var testing = false
    @State private var error: String?

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField("http://100.x.y.z:7375", text: $url)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .keyboardType(.URL)
                    SecureField("Bearer token", text: $token)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                } header: {
                    Text("Server")
                } footer: {
                    Text("Point this at `commandem web` on your Mac (LAN or Tailscale). Start it with a token file; paste that token here.")
                }
                if let error {
                    Text(error).foregroundStyle(.red).font(.callout)
                }
                Section {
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
                }
                Section {
                    Button("Try the demo", systemImage: "sparkles") { api.enterDemo() }
                } footer: {
                    Text("Explore the app with sample data. No server, nothing leaves the phone. Exit any time from the menu.")
                }
            }
            .navigationTitle("Commandem")
        }
        .onAppear { url = api.baseURL }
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
