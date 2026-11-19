import Darwin
import Foundation

/// Opt-in test setup only. No UI/render work, persistent state, or signal path.
enum MediaFixtureProcessHandshake {
    enum Failure: Error, CustomStringConvertible {
        case invalid(String)
        var description: String {
            switch self { case .invalid(let why): return "INSTRUMENT_INVALID: media XCTest handshake: " + why }
        }
    }

    // Swift's static initialization supplies once-per-process synchronization.
    private static let once: Result<Void, Failure> = Result { () throws(Failure) -> Void in try registerIfRequested() }
    static func requireIfRequested() throws { try once.get() }

    private static func registerIfRequested() throws(Failure) {
        let env = ProcessInfo.processInfo.environment
        let directory = env["COMMANDEM_MEDIA_HANDSHAKE_DIR"]
        let nonce = env["COMMANDEM_MEDIA_HANDSHAKE_NONCE"]
        if directory == nil && nonce == nil { return } // Existing tests remain unchanged.
        guard let directory, directory.hasPrefix("/"), let nonce, nonce.utf8.count == 64,
              nonce.utf8.allSatisfy({ (48...57).contains($0) || (97...102).contains($0) }) else {
            throw .invalid("incomplete opt-in configuration")
        }
        var info = stat()
        guard lstat(directory, &info) == 0, (info.st_mode & S_IFMT) == S_IFDIR,
              info.st_uid == getuid(), (info.st_mode & 0o777) == 0o700 else {
            throw .invalid("runtime directory is not owned mode 0700")
        }
        var slot = stat()
        guard fstat(3, &slot) == 0, (slot.st_mode & S_IFMT) == S_IFREG else {
            throw .invalid("inherited global slot FD 3 missing")
        }
        let pid = getpid()
        let record: [String: Any] = ["schema_version": 1, "nonce": nonce,
            "pid": pid, "pgid": getpgrp(), "ppid": getppid(),
            "test_bundle": Bundle(for: TranscriptMediaTests.self).bundleURL.resolvingSymlinksInPath().path,
            "slot_fd3": ["device": UInt64(slot.st_dev), "inode": UInt64(slot.st_ino)]]
        let bytes: Data
        do { bytes = try JSONSerialization.data(withJSONObject: record, options: [.sortedKeys]) }
        catch { throw .invalid("ready encoding failed") }
        let pending = directory + "/ready.pending"
        let ready = directory + "/ready.json"
        let fd = open(pending, O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW, 0o600)
        guard fd >= 0 else { throw .invalid("exclusive ready creation failed") }
        defer { close(fd) }
        var written = 0
        let accepted = bytes.withUnsafeBytes { buffer -> Bool in
            while written < buffer.count {
                let n = write(fd, buffer.baseAddress!.advanced(by: written), buffer.count - written)
                if n < 0 && errno == EINTR { continue }
                guard n > 0 else { return false }
                written += n
            }
            return true
        }
        // Link publication is exclusive and exposes only the complete 0600 file.
        guard accepted, fsync(fd) == 0, link(pending, ready) == 0 else {
            throw .invalid("exclusive complete ready publication failed")
        }
        guard unlink(pending) == 0 else { throw .invalid("ready staging retirement failed") }
        let fifoPath = directory + "/ack.fifo"
        var fifoInfo = stat()
        guard lstat(fifoPath, &fifoInfo) == 0, (fifoInfo.st_mode & S_IFMT) == S_IFIFO,
              fifoInfo.st_uid == getuid(), (fifoInfo.st_mode & 0o777) == 0o600 else {
            throw .invalid("ACK FIFO is not owned mode 0600")
        }
        let fifo = open(fifoPath, O_RDONLY | O_NONBLOCK | O_NOFOLLOW)
        guard fifo >= 0 else { throw .invalid("ACK FIFO open failed") }
        defer { close(fifo) }
        var opened = stat()
        guard fstat(fifo, &opened) == 0, opened.st_dev == fifoInfo.st_dev,
              opened.st_ino == fifoInfo.st_ino else { throw .invalid("ACK FIFO changed") }
        let deadline = ProcessInfo.processInfo.systemUptime + 20
        while true {
            let remaining = deadline - ProcessInfo.processInfo.systemUptime
            guard remaining > 0 else { throw .invalid("nonce ACK deadline expired") }
            var descriptor = pollfd(fd: fifo, events: Int16(POLLIN), revents: 0)
            let result = poll(&descriptor, 1, Int32(min(20_000, ceil(remaining * 1000))))
            if result < 0 && errno == EINTR { continue }
            guard result > 0, descriptor.revents & Int16(POLLIN) != 0 else {
                throw .invalid("nonce ACK absent or FIFO closed")
            }
            var ack = [UInt8](repeating: 0, count: 128)
            let count = read(fifo, &ack, ack.count)
            guard count > 0, Data(ack.prefix(count)) == Data((nonce + "\n").utf8) else {
                throw .invalid("nonce ACK mismatch")
            }
            return
        }
    }
}
