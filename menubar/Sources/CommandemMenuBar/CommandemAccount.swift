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
/// A saved session token and the service origin that issued it.
struct CommandemAccountStoredSession: Equatable {
    let token: String
    let origin: String
}

@MainActor
protocol CommandemAccountTokenStore {
    func load() -> CommandemAccountStoredSession?
    func save(_ token: String, origin: String) -> Bool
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
    /// Whether the environment and preference may name the service. Release
    /// builds ignore both: any process running as the user could set them and
    /// collect the token (2026-11-24 review, M2).
    static var overridesAllowed: Bool {
        #if DEBUG
        return true
        #else
        return false
        #endif
    }

    static func serviceURL(environment: [String: String], stored: String?,
                           allowOverrides: Bool = overridesAllowed, production: String? = productionURL) -> URL? {
        let candidates = allowOverrides ? [environment[environmentKey], stored, production] : [production]
        for candidate in candidates {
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
    /// What the owner just did that succeeded and should be said out loud (a
    /// deleted account). Cleared by the next action.
    @Published private(set) var confirmation: String?

    /// The web account page says the same (78f65a108).
    static let deletedConfirmation = "Your Commandem account is deleted. Its sign-in links no longer work."

    let service: URL?
    /// Called when this Mac stops being signed in (sign-out, deletion, a session the service forgot).
    var onSignedOut: (@MainActor () -> Void)?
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
    convenience init(fixture: State, problem: String? = nil, confirmation: String? = nil) {
        self.init(service: URL(string: "https://account.example.test"), web: UnavailableAccountPieces(),
                  tokens: UnavailableAccountPieces(), transport: UnavailableAccountPieces())
        state = fixture
        self.problem = problem
        self.confirmation = confirmation
    }

    var isAvailable: Bool { service != nil }

    /// The origin tokens are bound to: scheme, host and port of the service.
    var serviceOrigin: String? { origin }

    private var origin: String? {
        guard let service, let scheme = service.scheme, let host = service.host else { return nil }
        return "\(scheme)://\(host)" + (service.port.map { ":\($0)" } ?? "")
    }

    /// The saved token, only if this service issued it.
    private func savedToken() -> String? {
        guard let origin, let saved = tokens.load(), saved.origin == origin else { return nil }
        return saved.token
    }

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
        guard isAvailable, let token = savedToken(), let request = request("/v1/me", token: token) else { return }
        struct Me: Decodable { let account: AccountPayload }
        do {
            let (data, status) = try await transport.send(request)
            if status == 401 {
                tokens.delete()
                state = .signedOut
                onSignedOut?()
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
        confirmation = nil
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
            guard let origin, tokens.save(granted.token, origin: origin) else {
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
        confirmation = nil
        let token = savedToken()
        tokens.delete()
        state = .signedOut
        onSignedOut?()
        if let token, let request = request("/auth/logout", method: "POST", token: token) {
            if ((try? await transport.send(request))?.1 ?? 0) != 204 {
                problem = "Signed out on this Mac. The account service could not be told; that session ends on its own."
            }
        }
    }

    /// Registers a device public key for device linking and returns its id.
    /// The key and its proof of possession come from `commandem link keygen`;
    /// no private key is ever here.
    func registerDevice(role: String, name: String, publicKey: String, proof: String) async -> String? {
        guard case .signedIn = state, let token = savedToken(),
              let request = request("/v1/devices", method: "POST", token: token,
                                    json: ["role": role, "name": name, "public_key": publicKey, "proof": proof]),
              let (data, status) = try? await transport.send(request), status == 201 || status == 200 else { return nil }
        struct Registered: Decodable {
            struct Device: Decodable { let id: String }
            let device: Device
        }
        return (try? JSONDecoder().decode(Registered.self, from: data))?.device.id
    }

    /// Removes a registered device key. Best effort: the local setting is
    /// already off, so a failure here only leaves an unused key at the service.
    func removeDevice(id: String) async {
        guard case .signedIn = state, let token = savedToken(), let request = request("/v1/devices/\(id)", method: "DELETE", token: token) else { return }
        _ = try? await transport.send(request)
    }

    /// Deletes the account at the service. The account stays signed in here
    /// unless the service confirms it is gone. Deletion is irreversible, so the
    /// caller must pass `confirmed: true` after the owner agreed in a dialog
    /// that names the account; without it nothing is sent.
    func deleteAccount(confirmed: Bool = false) async {
        guard confirmed, case .signedIn(let identity) = state, let token = savedToken(),
              let request = request("/v1/account/delete", method: "POST", token: token, json: ["confirm": "delete"]) else { return }
        problem = nil
        confirmation = nil
        state = .working("Deleting your account…")
        let status = (try? await transport.send(request))?.1 ?? 0
        if status == 204 {
            tokens.delete()
            state = .signedOut
            confirmation = Self.deletedConfirmation
            onSignedOut?()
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
    func load() -> CommandemAccountStoredSession? { nil }
    func save(_ token: String, origin: String) -> Bool { false }
    func delete() {}
    func send(_ request: URLRequest) async throws -> (Data, Int) { throw URLError(.unsupportedURL) }
}

/// The session token in the Keychain, with the origin that issued it. This
/// device only: the data protection keychain, ThisDeviceOnly, never synced.
/// Builds without the keychain entitlement (unsigned development builds) fall
/// back to the login keychain. Either way a save deletes whatever item is
/// already there first, so an item another app planted under the same name is
/// never reused or written into (2026-11-24 review, L1).
struct KeychainAccountTokenStore: CommandemAccountTokenStore {
    private struct Saved: Codable {
        let origin: String
        let token: String
    }

    private func identity(dataProtection: Bool) -> [String: Any] {
        var query: [String: Any] = [kSecClass as String: kSecClassGenericPassword,
                                    kSecAttrService as String: "ai.commandem.account",
                                    kSecAttrAccount as String: "session"]
        if dataProtection { query[kSecUseDataProtectionKeychain as String] = true }
        return query
    }

    func load() -> CommandemAccountStoredSession? {
        for dataProtection in [true, false] {
            var query = identity(dataProtection: dataProtection)
            query[kSecReturnData as String] = true
            query[kSecMatchLimit as String] = kSecMatchLimitOne
            var out: CFTypeRef?
            if SecItemCopyMatching(query as CFDictionary, &out) == errSecSuccess, let data = out as? Data,
               let saved = try? JSONDecoder().decode(Saved.self, from: data) {
                return CommandemAccountStoredSession(token: saved.token, origin: saved.origin)
            }
        }
        return nil
    }

    func save(_ token: String, origin: String) -> Bool {
        guard let data = try? JSONEncoder().encode(Saved(origin: origin, token: token)) else { return false }
        delete()
        for dataProtection in [true, false] {
            var add = identity(dataProtection: dataProtection)
            add[kSecValueData as String] = data
            add[kSecAttrAccessible as String] = kSecAttrAccessibleWhenUnlockedThisDeviceOnly
            if !dataProtection { add[kSecAttrSynchronizable as String] = false }
            let status = SecItemAdd(add as CFDictionary, nil)
            if status == errSecSuccess { return true }
            // Only a missing entitlement sends us to the login keychain.
            if dataProtection && status != errSecMissingEntitlement { return false }
        }
        return false
    }

    func delete() {
        for dataProtection in [true, false] { SecItemDelete(identity(dataProtection: dataProtection) as CFDictionary) }
    }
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
