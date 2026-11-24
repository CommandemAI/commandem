import Foundation

// Safe, non-secret metadata for one paired Commandem host. The bearer token is
// stored under this profile's id in Keychain; it is deliberately absent here.
struct MacConnectionProfile: Codable, Identifiable, Equatable, Hashable {
    let id: String
    var name: String
    var baseURL: String
    var lastUsedAt: Date
    // `sha256/<base64>` of the Mac's certificate key, from the pairing QR.
    // Absent on profiles paired before pins existed and on plain-HTTP Macs.
    var pin: String? = nil
}

struct ConnectionProfileCatalog: Equatable {
    var profiles: [MacConnectionProfile]
    var activeID: String?

    static func normalizedURL(_ raw: String) -> String {
        var value = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        while value.hasSuffix("/") { value.removeLast() }
        return value
    }

    static func suggestedName(for rawURL: String) -> String {
        let normalized = normalizedURL(rawURL)
        if let host = URL(string: normalized)?.host, !host.isEmpty {
            return host
        }
        return "Mac"
    }

    // Re-pairing the same endpoint refreshes its credential and metadata
    // rather than leaving two indistinguishable rows. Different URLs remain
    // independent even when their display names match.
    // A pin is replaced only by a new pin: pairing the same Mac again without
    // one (manual entry) must not quietly unpin it.
    mutating func upsert(url rawURL: String, name rawName: String, pin: String? = nil,
                         now: Date = Date(), id: String = UUID().uuidString) -> MacConnectionProfile {
        let url = Self.normalizedURL(rawURL)
        let name = rawName.trimmingCharacters(in: .whitespacesAndNewlines)
        let resolvedName = name.isEmpty ? Self.suggestedName(for: url) : name
        if let index = profiles.firstIndex(where: {
            Self.normalizedURL($0.baseURL).caseInsensitiveCompare(url) == .orderedSame
        }) {
            profiles[index].name = resolvedName
            profiles[index].baseURL = url
            profiles[index].lastUsedAt = now
            if let pin { profiles[index].pin = pin }
            activeID = profiles[index].id
            return profiles[index]
        }
        let profile = MacConnectionProfile(id: id, name: resolvedName,
                                           baseURL: url, lastUsedAt: now, pin: pin)
        profiles.append(profile)
        activeID = profile.id
        return profile
    }

    mutating func activate(_ id: String, now: Date = Date()) -> MacConnectionProfile? {
        guard let index = profiles.firstIndex(where: { $0.id == id }) else { return nil }
        profiles[index].lastUsedAt = now
        activeID = id
        return profiles[index]
    }

    @discardableResult
    mutating func remove(_ id: String) -> MacConnectionProfile? {
        guard let index = profiles.firstIndex(where: { $0.id == id }) else { return nil }
        let removed = profiles.remove(at: index)
        if activeID == id {
            activeID = profiles.max(by: { $0.lastUsedAt < $1.lastUsedAt })?.id
        }
        return removed
    }
}

enum ConnectionProfileStorage {
    static let profilesKey = "commandem.connectionProfiles.v1"
    static let activeKey = "commandem.activeConnectionProfile.v1"
    static let legacyURLKey = "commandem.baseURL"

    static func load(defaults: UserDefaults = .standard) -> ConnectionProfileCatalog {
        let profiles: [MacConnectionProfile]
        if let data = defaults.data(forKey: profilesKey),
           let decoded = try? JSONDecoder().decode([MacConnectionProfile].self, from: data) {
            profiles = decoded
        } else {
            profiles = []
        }
        let requested = defaults.string(forKey: activeKey)
        let active = profiles.contains(where: { $0.id == requested })
            ? requested
            : profiles.max(by: { $0.lastUsedAt < $1.lastUsedAt })?.id
        return ConnectionProfileCatalog(profiles: profiles, activeID: active)
    }

    static func save(_ catalog: ConnectionProfileCatalog, defaults: UserDefaults = .standard) {
        if let data = try? JSONEncoder().encode(catalog.profiles) {
            defaults.set(data, forKey: profilesKey)
        }
        defaults.set(catalog.activeID, forKey: activeKey)
    }
}
