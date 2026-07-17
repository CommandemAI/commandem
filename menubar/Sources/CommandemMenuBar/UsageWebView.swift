import SwiftUI
import WebKit

// UsageWebView embeds claude.ai/settings/usage in a real browser
// engine (WKWebView — a system framework, zero added dependency).
// This is the user-chosen "crawler": it renders the AUTHENTICATED
// subscription dashboard inside commandem. Login happens in the panel
// once; the persistent default data store keeps the session across
// launches. Lives ONLY in the Swift shell — the Go core stays
// zero-dep / local-first / credential-free (doctrine intact).
//
// Caveat: Google SSO is blocked by Google inside embedded webviews
// ("disallowed_useragent"); email + login-code works in-panel, and
// an "Open in Safari" fallback covers the SSO path.
struct UsageWebView: NSViewRepresentable {
    let url: URL
    @Binding var reloadToken: Int

    func makeNSView(context: Context) -> WKWebView {
        let cfg = WKWebViewConfiguration()
        // Persistent (not ephemeral) so the claude.ai login survives
        // app relaunch — sign in once.
        cfg.websiteDataStore = .default()
        let wv = WKWebView(frame: .zero, configuration: cfg)
        wv.customUserAgent =
            "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) " +
            "AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Safari/605.1.15"
        wv.load(URLRequest(url: url))
        context.coordinator.lastReload = reloadToken
        return wv
    }

    func updateNSView(_ wv: WKWebView, context: Context) {
        if reloadToken != context.coordinator.lastReload {
            context.coordinator.lastReload = reloadToken
            wv.load(URLRequest(url: url))
        }
    }

    func makeCoordinator() -> Coordinator { Coordinator() }
    final class Coordinator { var lastReload = -1 }
}

// ClaudeUsagePane is the window surface hosting the embedded
// dashboard, with reload + an Open-in-Safari fallback.
struct ClaudeUsagePane: View {
    private let usageURL = URL(string: "https://claude.ai/settings/usage")!
    @State private var reloadToken = 0

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: Space.sm) {
                Text("claude.ai · subscription usage")
                    .font(.caption).foregroundStyle(.secondary)
                Spacer()
                Button("Reload") { reloadToken += 1 }
                Button("Log out / switch account") { clearClaudeSession() }
                    .help("Clears the embedded claude.ai session so you can sign into a different account")
                Button("Open in Safari") {
                    NSWorkspace.shared.open(usageURL)
                }
                .help("Use if login needs Google SSO (blocked in embedded webviews)")
            }
            .padding(Space.sm)
            Divider()
            UsageWebView(url: usageURL, reloadToken: $reloadToken)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            Divider()
            Text("Live, authenticated claude.ai page rendered in-app. Sign in once here; the session persists. commandem's Go core never sees these credentials.")
                .font(.caption2).foregroundStyle(.secondary)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(Space.sm)
        }
    }

    // Clear only claude.ai/anthropic site data from the shared store
    // so a different account can sign in, then reload to the login.
    private func clearClaudeSession() {
        let store = WKWebsiteDataStore.default()
        let types = WKWebsiteDataStore.allWebsiteDataTypes()
        store.fetchDataRecords(ofTypes: types) { records in
            let targets = records.filter {
                $0.displayName.contains("claude.ai")
                    || $0.displayName.contains("anthropic")
            }
            store.removeData(ofTypes: types, for: targets) {
                DispatchQueue.main.async {
                    reloadToken += 1
                }
            }
        }
    }
}
