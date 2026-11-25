import AppKit
import AuthenticationServices
import CryptoKit
import Foundation
import Security

// The optional Commandem account, as the Mac app sees it.
//
// This is an identity only. Nothing here sends prompts, code, agent output or
// approvals anywhere, and agent sign-ins (AgentAccountProfiles) are a separate
// thing that stays where it is. The app keeps exactly one value: the account
// session token, in the Keychain, on this device only.

enum CommandemAccountProvider: String, CaseIterable, Identifiable {
    case apple, google, github
    var id: String { rawValue }
    var label: String {
        switch self {
        case .apple: return "Apple"
        case .google: return "Google"
        case .github: return "GitHub"
        }
    }
}

struct CommandemAccountIdentity: Equatable {
    let id: String
    let email: String
}

/// Opens the system browser sheet and returns the URL it came back to.
@MainActor
protocol CommandemAccountWebSession {
    func authenticate(url: URL, callbackScheme: String) async throws -> URL
}

/// Holds the session token. The real one is the Keychain.
@MainActor
protocol CommandemAccountTokenStore {
    func load() -> String?
    func save(_ token: String) -> Bool
    func delete()
}

@MainActor
protocol CommandemAccountTransport {
    func send(_ request: URLRequest) async throws -> (Data, Int)
}

enum CommandemAccountConfig {
    /// Set when the hosted account service is live. Until then the account
    /// section is not shown unless a service is named explicitly.
    static let productionURL: String? = nil
    static let defaultsKey = "commandem.accountServiceURL"
    static let environmentKey = "COMMANDEM_ACCOUNT_URL"
    static let callbackScheme = "commandem"
    static let callbackHost = "account"
    static let callbackPath = "/callback"

    /// The account service origin, or nil when none is configured. Only an
    /// https origin with no path is accepted.
    static func serviceURL(environment: [String: String], stored: String?) -> URL? {
        for candidate in [environment[environmentKey], stored, productionURL] {
            guard let raw = candidate, !raw.isEmpty else { continue }
            guard let url = URL(string: raw), url.scheme == "https", let host = url.host, !host.isEmpty,
                  url.path.isEmpty || url.path == "/", url.query == nil, url.fragment == nil,
                  url.user == nil else { return nil }
            return url
        }
        return nil
    }
}

@MainActor
final class CommandemAccountModel: ObservableObject {
    enum State: Equatable {
        case signedOut
        case working(String)
        case signedIn(CommandemAccountIdentity)
    }

    @Published private(set) var state: State = .signedOut
    /// The last thing that went wrong, in words for the owner. Cleared by the next action.
    @Published private(set) var problem: String?

    let service: URL?
    private let web: CommandemAccountWebSession
    private let tokens: CommandemAccountTokenStore
    private let transport: CommandemAccountTransport
    private let random: () -> String

    static let shared = CommandemAccountModel(
        service: CommandemAccountConfig.serviceURL(
            environment: ProcessInfo.processInfo.environment,
            stored: TestPrefsOverride.defaults.string(forKey: CommandemAccountConfig.defaultsKey)),
        web: SystemAccountWebSession(), tokens: KeychainAccountTokenStore(), transport: URLSessionAccountTransport())

    init(service: URL?, web: CommandemAccountWebSession, tokens: CommandemAccountTokenStore,
         transport: CommandemAccountTransport, random: @escaping () -> String = CommandemAccountModel.randomToken) {
        self.service = service
        self.web = web
        self.tokens = tokens
        self.transport = transport
        self.random = random
    }

    /// Snapshot fixtures: a fixed state, no browser, Keychain or network.
    convenience init(fixture: State, problem: String? = nil) {
        self.init(service: URL(string: "https://account.example.test"), web: UnavailableAccountPieces(),
                  tokens: UnavailableAccountPieces(), transport: UnavailableAccountPieces())
        state = fixture
        self.problem = problem
    }

    var isAvailable: Bool { service != nil }

    nonisolated static func randomToken() -> String {
        var bytes = [UInt8](repeating: 0, count: 32)
        guard SecRandomCopyBytes(kSecRandomDefault, bytes.count, &bytes) == errSecSuccess else {
            fatalError("the system random source failed")
        }
        return base64URL(Data(bytes))
    }

    nonisolated static func base64URL(_ data: Data) -> String {
        data.base64EncodedString().replacingOccurrences(of: "+", with: "-")
            .replacingOccurrences(of: "/", with: "_").replacingOccurrences(of: "=", with: "")
    }

    nonisolated static func challenge(for verifier: String) -> String {
        base64URL(Data(SHA256.hash(data: Data(verifier.utf8))))
    }

    private func request(_ path: String, method: String = "GET", token: String? = nil, json: [String: String]? = nil) -> URLRequest? {
        guard let service, let url = URL(string: path, relativeTo: service) else { return nil }
        var request = URLRequest(url: url)
        request.httpMethod = method
        request.timeoutInterval = 15
        request.cachePolicy = .reloadIgnoringLocalAndRemoteCacheData
        if let token { request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization") }
        if let json {
            request.setValue("application/json", forHTTPHeaderField: "Content-Type")
            request.httpBody = try? JSONSerialization.data(withJSONObject: json)
        }
        return request
    }

    private struct AccountPayload: Decodable {
        let id: String
        let email: String
    }

    /// Reads the saved session, if any, and asks the service who it is. A
    /// session the service no longer knows is forgotten here too.
    func restore() async {
        guard isAvailable, let token = tokens.load(), let request = request("/v1/me", token: token) else { return }
        struct Me: Decodable { let account: AccountPayload }
        do {
            let (data, status) = try await transport.send(request)
            if status == 401 {
                tokens.delete()
                state = .signedOut
            } else if status == 200, let me = try? JSONDecoder().decode(Me.self, from: data) {
                state = .signedIn(.init(id: me.account.id, email: me.account.email))
            } else {
                problem = "The account service answered unexpectedly. Your sign-in is kept."
            }
        } catch {
            problem = "Could not reach the account service. Your sign-in is kept."
        }
    }

    func signIn(with provider: CommandemAccountProvider) async {
        guard isAvailable, case .signedOut = state else { return }
        problem = nil
        let verifier = random(), appState = random()
        var components = URLComponents()
        components.path = "/auth/login/\(provider.rawValue)"
        components.queryItems = [.init(name: "app_challenge", value: Self.challenge(for: verifier)),
                                 .init(name: "app_state", value: appState)]
        guard let service, let start = components.url(relativeTo: service) else { return }
        state = .working("Waiting for \(provider.label) in your browser…")
        defer { if case .working = state { state = .signedOut } }
        let returned: URL
        do {
            returned = try await web.authenticate(url: start.absoluteURL, callbackScheme: CommandemAccountConfig.callbackScheme)
        } catch {
            // Closing the browser sheet is a choice, not a failure.
            if (error as? ASWebAuthenticationSessionError)?.code != .canceledLogin {
                problem = "Sign-in did not finish. Try again."
            }
            return
        }
        // Only the fixed return address counts, and only with the state this
        // sign-in started with.
        let parts = URLComponents(url: returned, resolvingAgainstBaseURL: false)
        let query = Dictionary((parts?.queryItems ?? []).map { ($0.name, $0.value ?? "") }, uniquingKeysWith: { first, _ in first })
        guard parts?.scheme == CommandemAccountConfig.callbackScheme, parts?.host == CommandemAccountConfig.callbackHost,
              parts?.path == CommandemAccountConfig.callbackPath, query["state"] == appState,
              let code = query["code"], !code.isEmpty,
              let exchange = request("/auth/app/token", method: "POST", json: ["code": code, "code_verifier": verifier]) else {
            problem = "Sign-in did not finish. Try again."
            return
        }
        struct Granted: Decodable {
            let token: String
            let account: AccountPayload
        }
        do {
            let (data, status) = try await transport.send(exchange)
            guard status == 200, let granted = try? JSONDecoder().decode(Granted.self, from: data), !granted.token.isEmpty else {
                problem = "Sign-in did not finish. Try again."
                return
            }
            guard tokens.save(granted.token) else {
                problem = "The Keychain did not accept the sign-in, so you are not signed in."
                return
            }
            state = .signedIn(.init(id: granted.account.id, email: granted.account.email))
        } catch {
            problem = "Could not reach the account service. Try again."
        }
    }

    /// Forgets the session here whatever the service says, and asks the
    /// service to end it too.
    func signOut() async {
        guard case .signedIn = state else { return }
        problem = nil
        let token = tokens.load()
        tokens.delete()
        state = .signedOut
        if let token, let request = request("/auth/logout", method: "POST", token: token) {
            if ((try? await transport.send(request))?.1 ?? 0) != 204 {
                problem = "Signed out on this Mac. The account service could not be told; that session ends on its own."
            }
        }
    }

    /// Deletes the account at the service. The account stays signed in here
    /// unless the service confirms it is gone.
    func deleteAccount() async {
        guard case .signedIn(let identity) = state, let token = tokens.load(),
              let request = request("/v1/account/delete", method: "POST", token: token, json: ["confirm": "delete"]) else { return }
        problem = nil
        state = .working("Deleting your account…")
        let status = (try? await transport.send(request))?.1 ?? 0
        if status == 204 {
            tokens.delete()
            state = .signedOut
        } else {
            state = .signedIn(identity)
            problem = status == 409
                ? "You are the only Owner of an organization. Make someone else an Owner or delete it first."
                : "The account was not deleted. Try again."
        }
    }
}

/// Fixture stand-in: every operation is unavailable.
private struct UnavailableAccountPieces: CommandemAccountWebSession, CommandemAccountTokenStore, CommandemAccountTransport {
    func authenticate(url: URL, callbackScheme: String) async throws -> URL { throw URLError(.unsupportedURL) }
    func load() -> String? { nil }
    func save(_ token: String) -> Bool { false }
    func delete() {}
    func send(_ request: URLRequest) async throws -> (Data, Int) { throw URLError(.unsupportedURL) }
}

/// The session token in the login Keychain: this device only, never synced.
struct KeychainAccountTokenStore: CommandemAccountTokenStore {
    private var identity: [String: Any] {
        [kSecClass as String: kSecClassGenericPassword,
         kSecAttrService as String: "ai.commandem.account",
         kSecAttrAccount as String: "session"]
    }

    func load() -> String? {
        var query = identity
        query[kSecReturnData as String] = true
        query[kSecMatchLimit as String] = kSecMatchLimitOne
        var out: CFTypeRef?
        guard SecItemCopyMatching(query as CFDictionary, &out) == errSecSuccess, let data = out as? Data else { return nil }
        return String(data: data, encoding: .utf8)
    }

    func save(_ token: String) -> Bool {
        let data = Data(token.utf8)
        var status = SecItemUpdate(identity as CFDictionary, [kSecValueData as String: data] as CFDictionary)
        if status == errSecItemNotFound {
            var add = identity
            add[kSecValueData as String] = data
            add[kSecAttrAccessible as String] = kSecAttrAccessibleWhenUnlockedThisDeviceOnly
            add[kSecAttrSynchronizable as String] = false
            status = SecItemAdd(add as CFDictionary, nil)
        }
        return status == errSecSuccess
    }

    func delete() { SecItemDelete(identity as CFDictionary) }
}

/// An ephemeral session: no cookies, no cache, nothing written to disk.
struct URLSessionAccountTransport: CommandemAccountTransport {
    func send(_ request: URLRequest) async throws -> (Data, Int) {
        let session = URLSession(configuration: .ephemeral)
        defer { session.finishTasksAndInvalidate() }
        let (data, response) = try await session.data(for: request)
        return (data, (response as? HTTPURLResponse)?.statusCode ?? 0)
    }
}

/// The system browser sheet. It shares the browser's provider sign-ins, so
/// someone already signed in to their provider is not asked again.
final class SystemAccountWebSession: NSObject, CommandemAccountWebSession, ASWebAuthenticationPresentationContextProviding {
    private var current: ASWebAuthenticationSession?

    func authenticate(url: URL, callbackScheme: String) async throws -> URL {
        try await withCheckedThrowingContinuation { continuation in
            let session = ASWebAuthenticationSession(url: url, callbackURLScheme: callbackScheme) { [weak self] returned, error in
                self?.current = nil
                if let returned {
                    continuation.resume(returning: returned)
                } else {
                    continuation.resume(throwing: error ?? URLError(.cancelled))
                }
            }
            session.presentationContextProvider = self
            current = session
            if !session.start() {
                current = nil
                continuation.resume(throwing: URLError(.cannotOpenFile))
            }
        }
    }

    func presentationAnchor(for session: ASWebAuthenticationSession) -> ASPresentationAnchor {
        NSApp.keyWindow ?? NSApp.mainWindow ?? ASPresentationAnchor()
    }
}
