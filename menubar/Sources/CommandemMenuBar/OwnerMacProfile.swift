import AppKit

/// The signed-in macOS user's profile picture, for owner operator-note cards.
/// Read ONCE, off the main thread, via the directory service; a render path
/// only ever reads the cached result (`cached`), never fetches. Until the load
/// lands (or when the user has no picture) the card uses its initials / person
/// fallbacks, and the next transcript render after the load shows the picture.
enum OwnerMacProfile {
    private static let lock = NSLock()
    private nonisolated(unsafe) static var image: NSImage?
    private nonisolated(unsafe) static var started = false

    /// Cached picture, or nil. Kicks off the one-time background load.
    static var cached: NSImage? {
        lock.lock()
        defer { lock.unlock() }
        if !started {
            started = true
            DispatchQueue.global(qos: .utility).async {
                let loaded = load()
                lock.lock(); image = loaded; lock.unlock()
            }
        }
        return image
    }

    /// The macOS full name (e.g. "Alex Rivera"); empty when unknown.
    static var fullName: String { nameOverride ?? NSFullUserName().trimmingCharacters(in: .whitespaces) }
    nonisolated(unsafe) static var nameOverride: String?

    /// Test/snapshot seam: install a picture and mark the load done.
    static func setForTesting(_ img: NSImage?) {
        lock.lock(); image = img; started = true; lock.unlock()
    }

    private static func load() -> NSImage? {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/usr/bin/dscl")
        p.arguments = [".", "-read", "/Users/" + NSUserName(), "JPEGPhoto"]
        let out = Pipe()
        p.standardOutput = out
        p.standardError = FileHandle.nullDevice
        guard (try? p.run()) != nil else { return nil }
        let data = out.fileHandleForReading.readDataToEndOfFile()
        p.waitUntilExit()
        guard let text = String(data: data, encoding: .utf8) else { return nil }
        let hex = text.split(separator: "\n").dropFirst().joined()
            .filter { $0.isHexDigit }
        guard hex.count > 16 else { return nil }
        var bytes = [UInt8](); bytes.reserveCapacity(hex.count / 2)
        var it = hex.makeIterator()
        while let a = it.next(), let b = it.next(), let v = UInt8(String([a, b]), radix: 16) { bytes.append(v) }
        return NSImage(data: Data(bytes))
    }
}
