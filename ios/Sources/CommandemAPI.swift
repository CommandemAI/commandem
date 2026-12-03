import Foundation
import PlanningSyncContract

// CommandemAPI is the HTTP client + connection config. Non-secret Mac profile
// metadata lives in UserDefaults; each profile's bearer token has an isolated
// Keychain account. Every screen talks to the Go core through this.
@MainActor
final class CommandemAPI: ObservableObject {
    @Published private(set) var baseURL: String
    @Published private(set) var token: String
    @Published var configured: Bool
    @Published private(set) var profiles: [MacConnectionProfile] {
        // The transport pins exactly the Macs that are saved.
        didSet { MobileTransport.pins.replaceAll(with: profiles) }
    }
    @Published private(set) var activeProfileID: String?
    @Published var profileReachability: [String: Reachability] = [:]
    private let persistsConnections: Bool
    let interactions: MobileInteractionRecorder?
    // Cached so a chosen palette survives a temporarily unreachable Mac. A
    // successful authenticated refresh replaces the cache atomically.
    @Published private(set) var themeCatalog: MobileThemesResponse
    @Published private(set) var themeLoadError: String?
    // Shared by the in-app scanner and the system Camera deep-link route so a
    // scan never disappears silently while the one-time exchange is running.
    @Published private(set) var pairingInProgress = false
    @Published var pairingError: String?
    // demo serves DemoData fixtures instead of the network: the whole app is
    // explorable with no server (the App Review path for a self-hosted-server
    // client, and a zero-friction first-run tour). Dispatch/conduct simulate
    // success; nothing leaves the phone.
    @Published var demo: Bool {
        didSet { UserDefaults.standard.set(demo, forKey: "commandem.demoMode") }
    }

    // Explicit values are a test/preview seam: Mac-hosted SwiftPM tests must
    // not query a user's login Keychain or mutate their saved connection.
    // Production callers omit them and retain the persisted configuration.
    init(baseURL suppliedURL: String? = nil, token suppliedToken: String? = nil,
         demo suppliedDemo: Bool? = nil,
         interactions suppliedInteractions: MobileInteractionRecorder? = nil) {
        #if DEBUG
        let environmentDemo = ProcessInfo.processInfo.environment["COMMANDEM_IOS_DEMO"] == "1"
        let forceSetup = ProcessInfo.processInfo.environment["COMMANDEM_IOS_FORCE_SETUP"] == "1"
        let previewProfiles = ProcessInfo.processInfo.environment["COMMANDEM_IOS_PROFILES"] == "1"
        #else
        let environmentDemo = false
        let forceSetup = false
        let previewProfiles = false
        #endif
        let shouldPersist = suppliedURL == nil && suppliedToken == nil
        interactions = suppliedInteractions ?? (shouldPersist ? MobileInteractionRecorder.live() : nil)
        var catalog = shouldPersist ? ConnectionProfileStorage.load() : ConnectionProfileCatalog(profiles: [], activeID: nil)
        var resolvedURL = suppliedURL ?? ""
        var resolvedToken = suppliedToken ?? ""

        if shouldPersist && !forceSetup {
            // One-time, lossless migration from the original single URL/token.
            // Copy the credential first, persist the catalog, then remove the
            // legacy accounts so a later deletion cannot resurrect the host.
            if catalog.profiles.isEmpty,
               let legacyURL = UserDefaults.standard.string(forKey: ConnectionProfileStorage.legacyURLKey),
               !ConnectionProfileCatalog.normalizedURL(legacyURL).isEmpty,
               let legacyToken = Keychain.load(), !legacyToken.isEmpty {
                let migrated = catalog.upsert(
                    url: legacyURL,
                    name: ConnectionProfileCatalog.suggestedName(for: legacyURL))
                if Keychain.save(legacyToken, profileID: migrated.id) {
                    ConnectionProfileStorage.save(catalog)
                    UserDefaults.standard.removeObject(forKey: ConnectionProfileStorage.legacyURLKey)
                    Keychain.clearLegacyBearerAccounts()
                } else {
                    _ = catalog.remove(migrated.id)
                }
            }

            // Prefer the recorded active profile, then the most recently used
            // profile whose credential still exists. A missing Keychain item
            // never borrows another profile's token.
            let ordered = catalog.profiles.sorted { lhs, rhs in
                if lhs.id == catalog.activeID { return true }
                if rhs.id == catalog.activeID { return false }
                return lhs.lastUsedAt > rhs.lastUsedAt
            }
            if let pair = ordered.lazy.compactMap({ profile -> (MacConnectionProfile, String)? in
                guard let stored = Keychain.load(profileID: profile.id), !stored.isEmpty else { return nil }
                return (profile, stored)
            }).first {
                resolvedURL = pair.0.baseURL
                resolvedToken = pair.1
                catalog.activeID = pair.0.id
            }
        }
        if previewProfiles {
            let now = Date()
            catalog = ConnectionProfileCatalog(profiles: [
                MacConnectionProfile(id: "preview-studio", name: "Studio Mac",
                                     baseURL: "https://studio-mac.local:7375", lastUsedAt: now),
                MacConnectionProfile(id: "preview-travel", name: "Travel MacBook",
                                     baseURL: "https://travel.tailnet.ts.net", lastUsedAt: now.addingTimeInterval(-5400)),
            ], activeID: "preview-studio")
            resolvedURL = catalog.profiles[0].baseURL
            resolvedToken = "preview-token-preview-token-preview"
        }
        let url = forceSetup ? "" : resolvedURL
        let tok = forceSetup ? "" : resolvedToken
        // An explicit value is authoritative for tests and previews. Keep the
        // environment/persisted fallback grouped so a previously saved demo
        // choice cannot turn `demo: false` back on.
        let persistedDemo = suppliedDemo ?? (environmentDemo || UserDefaults.standard.bool(forKey: "commandem.demoMode"))
        let dm = forceSetup ? false : persistedDemo
        persistsConnections = shouldPersist
        baseURL = url
        token = tok
        profiles = forceSetup ? [] : catalog.profiles
        activeProfileID = forceSetup ? nil : catalog.activeID
        demo = dm
        configured = dm || (!url.isEmpty && !tok.isEmpty)
        themeCatalog = previewProfiles ? DemoData.themes : MobileThemeSelection.cached()
        themeLoadError = nil
        pairingError = nil
        MobileTransport.pins.replaceAll(with: profiles) // didSet does not run in init
    }

    func enterDemo() {
        demo = true
        configured = true
    }

    /// Receive the same commandem://pair payload emitted in the QR when iOS
    /// opens it from Camera. The in-app scanner calls this too, keeping parsing,
    /// exchange, persistence, and visible failure behavior on one path.
    func handlePairingURL(_ url: URL, deviceName: String) async {
        guard url.scheme?.lowercased() == "commandem" else { return }
        let scan = MobileInteractionRecorder.lifecycle("mobile")
        await interactions?.record(scan, stage: "pair_payload_received")
        guard let payload = PairingPayload(url.absoluteString) else {
            await interactions?.record(scan, stage: "pair_payload_rejected", outcome: "failed",
                                       failureClass: "request_rejected", reason: "invalid_pair_payload")
            pairingError = "That pairing link isn't valid. Create a new QR on your Mac and try again."
            return
        }
        guard !pairingInProgress else { return }
        pairingInProgress = true
        pairingError = nil
        defer { pairingInProgress = false }
        do {
            try await pair(url: payload.url, code: payload.code, name: deviceName,
                           pin: payload.pin, parentID: scan.id)
        } catch {
            pairingError = MobileReadFailure.reason(for: error, pairing: true)
        }
    }

    var activeProfile: MacConnectionProfile? {
        guard let activeProfileID else { return nil }
        return profiles.first(where: { $0.id == activeProfileID })
    }

    func adoptConnection(url rawURL: String, token newToken: String, name: String = "",
                         pin: TransportPin? = nil) throws {
        var catalog = ConnectionProfileCatalog(profiles: profiles, activeID: activeProfileID)
        let profile = catalog.upsert(url: rawURL, name: name, pin: pin?.canonical)
        if persistsConnections && !Keychain.save(newToken, profileID: profile.id) {
            throw APIError.message("Could not save this Mac's credential in Keychain.")
        }
        baseURL = profile.baseURL
        token = newToken
        profiles = catalog.profiles
        activeProfileID = profile.id
        demo = false
        configured = !baseURL.isEmpty && !token.isEmpty
        guard persistsConnections else { return }
        ConnectionProfileStorage.save(catalog)
    }

    @discardableResult
    func switchProfile(_ id: String) -> Bool {
        guard let storedToken = Keychain.load(profileID: id), !storedToken.isEmpty else { return false }
        var catalog = ConnectionProfileCatalog(profiles: profiles, activeID: activeProfileID)
        guard let profile = catalog.activate(id) else { return false }
        profiles = catalog.profiles
        activeProfileID = id
        baseURL = profile.baseURL
        token = storedToken
        demo = false
        configured = true
        if persistsConnections { ConnectionProfileStorage.save(catalog) }
        return true
    }

    func removeProfileLocally(_ id: String) {
        var catalog = ConnectionProfileCatalog(profiles: profiles, activeID: activeProfileID)
        guard catalog.remove(id) != nil else { return }
        if persistsConnections {
            Keychain.clear(profileID: id)
            ConnectionProfileStorage.save(catalog)
        }
        profileReachability.removeValue(forKey: id)
        profiles = catalog.profiles
        activeProfileID = catalog.activeID
        let candidates = profiles.sorted { lhs, rhs in
            if lhs.id == catalog.activeID { return true }
            if rhs.id == catalog.activeID { return false }
            return lhs.lastUsedAt > rhs.lastUsedAt
        }
        for candidate in candidates where switchProfile(candidate.id) { return }
        baseURL = ""
        token = ""
        demo = false
        configured = false
    }

    // normalizedBase trims a trailing slash so path concatenation is clean.
    private var normalizedBase: String {
        var b = baseURL.trimmingCharacters(in: .whitespaces)
        if b.hasSuffix("/") { b.removeLast() }
        return b
    }

    func status() async throws -> StatusResponse {
        if demo { return DemoData.status }
        return try await get("/api/status")
    }

    func project(name: String) async throws -> ProjectDetail {
        if demo { return DemoData.projectDetail(name: name) }
        var components = URLComponents(string: normalizedBase + "/api/project")
        components?.queryItems = [URLQueryItem(name: "name", value: name)]
        guard let path = components?.url?.absoluteString else { throw APIError.badURL }
        return try await getAbsolute(path)
    }

    func roadmap() async throws -> RoadmapResponse {
        if demo { return DemoData.roadmap }
        return try await get("/api/roadmap")
    }

    func localComments(kind: String, projectID: String, objectID: String) async throws -> LocalCommentsResponse {
        if demo { return DemoData.localComments(kind: kind, projectID: projectID, objectID: objectID) }
        var components = URLComponents(string: normalizedBase + "/api/comments")
        components?.queryItems = [
            URLQueryItem(name: "kind", value: kind),
            URLQueryItem(name: "project_id", value: projectID),
            URLQueryItem(name: "object_id", value: objectID),
        ]
        guard let address = components?.url?.absoluteString else { throw APIError.badURL }
        return try await getAbsolute(address)
    }

    func addLocalComment(kind: String, projectID: String, objectID: String,
                         body: String) async throws -> LocalCommentsResponse {
        if demo { return DemoData.localComments(kind: kind, projectID: projectID, objectID: objectID) }
        guard let url = URL(string: normalizedBase + "/api/comments") else { throw APIError.badURL }
        var request = URLRequest(url: url)
        request.httpMethod = "POST"
        request.timeoutInterval = 15
        request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        request.httpBody = try JSONSerialization.data(withJSONObject: [
            "kind": kind, "project_id": projectID, "object_id": objectID, "body": body,
        ])
        let (data, response) = try await MobileTransport.data(for: request)
        guard let http = response as? HTTPURLResponse else {
            throw APIError.message("No response from the server.")
        }
        guard http.statusCode == 201 else {
            if let object = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
               let message = object["error"] as? String {
                throw APIError.message(message)
            }
            throw APIError.status(http.statusCode)
        }
        return try JSONDecoder().decode(LocalCommentsResponse.self, from: data)
    }

    func planningSync() async throws -> PlanningSyncEnvelope {
        if demo { return try PlanningSyncEnvelope.decode(Data(DemoData.planningSyncJSON.utf8)) }
        return try await get("/api/planning-sync")
    }

    func themes() async throws -> MobileThemesResponse {
        if demo { return DemoData.themes }
        return try await get("/api/themes")
    }

    func refreshThemes() async {
        guard configured else { return }
        #if DEBUG
        if ProcessInfo.processInfo.environment["COMMANDEM_IOS_PROFILES"] == "1" { return }
        #endif
        do {
            let fresh = try await themes()
            themeCatalog = fresh
            MobileThemeSelection.cache(fresh)
            themeLoadError = nil
        } catch {
            // Keep the last good palette active offline; the Settings footer
            // names the refresh failure without making the app unskinned.
            themeLoadError = MobileReadFailure.reason(for: error)
        }
    }

    func mobileTheme(selection: String) -> MobileTheme? {
        MobileThemeSelection.resolve(selection, in: themeCatalog)
    }

    // queue lists agent runs + recent receipts (GET /api/queue) -- the fleet view.
    func queue() async throws -> QueueResponse {
        if demo { return DemoData.queue }
        return try await get("/api/queue")
    }

    // runDiff reviews the persisted branch from a completed agent receipt.
    // The server computes the merge-base diff, redacts secrets, and caps it.
    func runDiff(project: String, branch: String) async throws -> RunDiffResponse {
        if demo { return DemoData.runDiff(project: project, branch: branch) }
        var components = URLComponents(string: normalizedBase + "/api/run/diff")
        components?.queryItems = [
            URLQueryItem(name: "project", value: project),
            URLQueryItem(name: "branch", value: branch),
        ]
        guard let url = components?.url else { throw APIError.badURL }
        var request = URLRequest(url: url)
        request.timeoutInterval = 15
        request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        let (data, response) = try await MobileTransport.data(for: request)
        guard let http = response as? HTTPURLResponse else {
            throw APIError.message("No response from the server.")
        }
        guard http.statusCode == 200 else {
            if let object = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
               let message = object["error"] as? String {
                throw APIError.message(message)
            }
            throw APIError.status(http.statusCode)
        }
        return try JSONDecoder().decode(RunDiffResponse.self, from: data)
    }

    // groups lists the registry's project groups (GET /api/groups) -- the
    // conduct scope picker.
    func groups() async throws -> [GroupInfo] {
        if demo { return DemoData.groups }
        let r: GroupsResponse = try await get("/api/groups")
        return r.groups ?? []
    }

    // testConnection validates the URL + token (used by the setup screen).
    func testConnection() async throws { _ = try await status() }

    // Validate a candidate without disturbing the currently active Mac. This
    // matters when Settings is adding a second host while work on the first is
    // still visible: no in-flight request can observe the candidate token.
    func connect(url rawURL: String, token candidateToken: String,
                 name: String = "") async throws {
        let candidateURL = ConnectionProfileCatalog.normalizedURL(rawURL)
        guard let url = URL(string: candidateURL + "/api/status") else { throw APIError.badURL }
        var request = URLRequest(url: url)
        request.timeoutInterval = 15
        request.setValue("Bearer \(candidateToken)", forHTTPHeaderField: "Authorization")
        let (data, response) = try await MobileTransport.data(for: request)
        guard let http = response as? HTTPURLResponse else {
            throw APIError.message("No response from the server.")
        }
        guard http.statusCode == 200 else { throw APIError.status(http.statusCode) }
        _ = try JSONDecoder().decode(StatusResponse.self, from: data)
        try adoptConnection(url: candidateURL, token: candidateToken, name: name)
    }

    // dispatch POSTs an ack/snooze/open/run/stop/kill (requires the server to
    // be started with --allow-dispatch; otherwise the core returns 403).
    // project may be empty for kill (flags.run / flags.all target instead) and
    // is then omitted from the body per the wire contract.
    func dispatch(action: String, project: String = "", flags: [String: String]? = nil) async throws {
        if demo { return } // simulated success; nothing leaves the phone
        guard let url = URL(string: normalizedBase + "/api/dispatch") else { throw APIError.badURL }
        var req = URLRequest(url: url)
        req.httpMethod = "POST"
        req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        var body: [String: Any] = ["action": action]
        if !project.isEmpty { body["project"] = project }
        if let flags { body["flags"] = flags }
        req.httpBody = try JSONSerialization.data(withJSONObject: body)

        let (data, resp) = try await MobileTransport.data(for: req)
        if let http = resp as? HTTPURLResponse, http.statusCode == 401 { throw APIError.status(401) }
        // 403 = a config state (dispatch not enabled), not a network failure.
        if let http = resp as? HTTPURLResponse, http.statusCode == 403 {
            throw APIError.message("dispatch is disabled on the server (start commandem web with --allow-dispatch)")
        }
        if let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any] {
            if let ok = obj["ok"] as? Bool, !ok {
                throw APIError.message((obj["error"] as? String) ?? "Dispatch failed (is the server started with --allow-dispatch?)")
            }
        }
    }

    // conductPlan runs the conductor's DRY-RUN decompose on the Mac and
    // returns the tailored per-project plan (one small LLM call server-side;
    // gated behind --allow-dispatch). Generous timeout: the plan IS a model
    // call.
    func conductPlan(goal: String, group: String = "") async throws -> [ConductAssign] {
        if demo {
            try? await Task.sleep(for: .seconds(1))
            return DemoData.conductPlan(goal: goal)
        }
        var body: [String: Any] = ["goal": goal]
        if !group.isEmpty { body["group"] = group }
        let obj = try await postJSON("/api/conduct/plan", body: body, timeout: 120)
        if let err = obj["error"] as? String, !err.isEmpty { throw APIError.message(err) }
        guard let raw = obj["plan"] as? [[String: Any]] else {
            throw APIError.message("Conductor returned no plan.")
        }
        return raw.compactMap { d in
            guard let p = d["project"] as? String, let t = d["task"] as? String else { return nil }
            return ConductAssign(project: p, task: t)
        }
    }

    // conductExecute dispatches the PREVIEWED plan verbatim (plan-binding:
    // the server refuses a bare goal). Returns immediately; the fleet is then
    // visible in the queue.
    func conductExecute(goal: String, group: String = "", assigns: [ConductAssign]) async throws {
        if demo { return } // simulated dispatch
        var body: [String: Any] = [
            "goal": goal,
            "assigns": assigns.map { ["project": $0.project, "task": $0.task] },
        ]
        if !group.isEmpty { body["group"] = group }
        let obj = try await postJSON("/api/conduct/execute", body: body, timeout: 30)
        if let ok = obj["ok"] as? Bool, !ok {
            throw APIError.message((obj["error"] as? String) ?? "Dispatch failed.")
        }
    }

    // postJSON is the shared authed JSON POST with the dispatch-disabled 403
    // mapping (a config state, not a network failure).
    private func postJSON(_ path: String, body: [String: Any], timeout: TimeInterval) async throws -> [String: Any] {
        guard let url = URL(string: normalizedBase + path) else { throw APIError.badURL }
        var req = URLRequest(url: url)
        req.httpMethod = "POST"
        req.timeoutInterval = timeout
        req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.httpBody = try JSONSerialization.data(withJSONObject: body)
        let (data, resp) = try await MobileTransport.data(for: req)
        if let http = resp as? HTTPURLResponse, http.statusCode == 401 { throw APIError.status(401) }
        if let http = resp as? HTTPURLResponse, http.statusCode == 403 {
            throw APIError.message("dispatch is disabled on the server (start commandem web with --allow-dispatch)")
        }
        guard let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else {
            throw APIError.message("Unexpected response from the server.")
        }
        if let http = resp as? HTTPURLResponse, http.statusCode != 200 {
            throw APIError.message((obj["error"] as? String) ?? "Request failed (\(http.statusCode)).")
        }
        return obj
    }

    func signOut() {
        if demo {
            demo = false
            configured = activeProfile != nil && !token.isEmpty
            return
        }
        if let activeProfileID {
            removeProfileLocally(activeProfileID)
        } else {
            token = ""
            configured = false
        }
    }

    // get is the shared authed JSON GET.
    internal func get<T: Decodable>(_ path: String) async throws -> T {
        try await getAbsolute(normalizedBase + path)
    }

    private func getAbsolute<T: Decodable>(_ address: String) async throws -> T {
        try JSONDecoder().decode(T.self, from: await getDataAbsolute(address))
    }

    // Some shared contracts validate more than Decodable. Preserve the same
    // authenticated transport, but let those callers run their static decoder.
    internal func getData(_ path: String) async throws -> Data {
        try await getDataAbsolute(normalizedBase + path)
    }

    private func getDataAbsolute(_ address: String) async throws -> Data {
        guard let url = URL(string: address) else { throw APIError.badURL }
        var req = URLRequest(url: url)
        req.timeoutInterval = 15
        req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        let (data, resp) = try await MobileTransport.data(for: req)
        guard let http = resp as? HTTPURLResponse else { throw APIError.message("No response from the server.") }
        guard http.statusCode == 200 else { throw APIError.status(http.statusCode) }
        return data
    }
}
