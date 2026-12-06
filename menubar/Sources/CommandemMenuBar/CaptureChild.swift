import Darwin
import Foundation

/// One capture owns a process group and drains all of its pipes on its worker
/// thread. In particular, the parent remains unreaped while a descendant can
/// still hold a pipe, so its group ID cannot be recycled before the deadline.
enum CaptureChild {
    struct Output {
        let stdout: Data
        let stderr: Data
        let status: Int32
    }
    enum Failure: Error {
        case notStarted(Error)
        case timeout
    }

    private final class Channel {
        var reader: Int32 = -1
        var writer: Int32 = -1

        init(parentWrites: Bool = false) throws {
            var pair = [Int32](repeating: -1, count: 2)
            try checked(pipe(&pair) == 0 ? 0 : errno)
            reader = pair[0]
            writer = pair[1]
            do {
                // Keep actions correct even when the GUI parent has a closed
                // standard descriptor: a pipe end must never take its place.
                reader = try protect(reader)
                writer = try protect(writer)
                let parent = parentWrites ? writer : reader
                try checked(fcntl(parent, F_SETFL, O_NONBLOCK) == 0 ? 0 : errno)
                if parentWrites {
                    try checked(fcntl(parent, F_SETNOSIGPIPE, 1) == 0 ? 0 : errno)
                }
            } catch {
                closeReader()
                closeWriter()
                throw error
            }
        }
        private func protect(_ fd: Int32) throws -> Int32 {
            if fd <= STDERR_FILENO {
                let moved = fcntl(fd, F_DUPFD_CLOEXEC, STDERR_FILENO + 1)
                guard moved >= 0 else { throw POSIXError(POSIXErrorCode(rawValue: errno) ?? .EIO) }
                close(fd)
                return moved
            }
            try CaptureChild.checked(fcntl(fd, F_SETFD, FD_CLOEXEC) == 0 ? 0 : errno)
            return fd
        }
        deinit { closeReader(); closeWriter() }
        func closeReader() { if reader >= 0 { close(reader); reader = -1 } }
        func closeWriter() { if writer >= 0 { close(writer); writer = -1 } }
    }

    private static func checked(_ code: Int32) throws {
        guard code == 0 else { throw POSIXError(POSIXErrorCode(rawValue: code) ?? .EIO) }
    }

    static func run(binary: String, args: [String], cwd: String?,
                    stdin: Data?, environment: [String: String], timeout: TimeInterval?) throws -> Output {
        let out: Channel
        let err: Channel
        let input: Channel?
        let pid: pid_t
        do {
            out = try Channel()
            err = try Channel()
            input = try stdin.map { _ in try Channel(parentWrites: true) }
            pid = try spawn(binary: binary, args: args, cwd: cwd, environment: environment,
                            out: out, err: err, input: input)
        } catch {
            throw Failure.notStarted(error)
        }
        out.closeWriter()
        err.closeWriter()
        input?.closeReader()
        let stop = timeout.map { ProcessInfo.processInfo.systemUptime + max(0, $0) }
        var reaped = false
        defer {
            if !reaped {
                // The group was assigned in spawn, before the child executed;
                // never guess descendants from a later global process scan.
                _ = kill(-pid, SIGKILL)
                var ignored: Int32 = 0
                while waitpid(pid, &ignored, 0) < 0 && errno == EINTR {}
            }
        }

        var stdout = Data(), stderr = Data()
        var inputOffset = 0
        if stdin?.isEmpty == true { input?.closeWriter() }
        var buffer = [UInt8](repeating: 0, count: 32 * 1024)
        while true {
            if let stop, ProcessInfo.processInfo.systemUptime >= stop { throw Failure.timeout }
            if out.reader < 0, err.reader < 0 {
                var status: Int32 = 0
                let flags = stop == nil && (input?.writer ?? -1) < 0 ? 0 : WNOHANG
                let waited = waitpid(pid, &status, flags)
                if waited == pid {
                    reaped = true
                    let signal = status & 0x7f
                    return Output(stdout: stdout, stderr: stderr,
                                  status: signal == 0 ? (status >> 8) & 0xff : signal)
                }
                if waited < 0 && errno != EINTR {
                    let failure = errno
                    if failure == ECHILD { reaped = true }
                    try checked(failure)
                }
            }
            let fds = [out.reader, err.reader, input?.writer ?? -1]
            var watch = fds.enumerated().map {
                pollfd(fd: $0.element, events: Int16($0.offset == 2 ? POLLOUT : POLLIN), revents: 0)
            }
            let wait: Int32
            if let stop {
                // A finite poll also observes leader exit after both pipes
                // close. No GCD watchdog or timer must run to enforce it.
                wait = Int32(max(0, min(50, ceil((stop - ProcessInfo.processInfo.systemUptime) * 1000))))
            } else {
                wait = out.reader < 0 && err.reader < 0 ? 50 : -1
            }
            let ready = poll(&watch, nfds_t(watch.count), wait)
            if ready < 0 {
                if errno == EINTR { continue }
                try checked(errno)
            }
            if watch[0].revents != 0 { try read(out, into: &stdout, buffer: &buffer) }
            if watch[1].revents != 0 { try read(err, into: &stderr, buffer: &buffer) }
            if watch[2].revents != 0, let stdin, let input {
                try writeInput(stdin, offset: &inputOffset, to: input)
            }
        }
    }

    private static func read(_ channel: Channel, into result: inout Data, buffer: inout [UInt8]) throws {
        let n = Darwin.read(channel.reader, &buffer, buffer.count)
        if n > 0 { result.append(contentsOf: buffer.prefix(n)) }
        else if n == 0 { channel.closeReader() }
        else if errno != EINTR && errno != EAGAIN { try checked(errno) }
    }

    private static func writeInput(_ source: Data, offset: inout Int, to channel: Channel) throws {
        let n = source.withUnsafeBytes {
            Darwin.write(channel.writer, $0.baseAddress?.advanced(by: offset), min(32 * 1024, source.count - offset))
        }
        if n > 0 { offset += n }
        else if n < 0 && errno == EPIPE { channel.closeWriter() }
        else if n < 0 && errno != EINTR && errno != EAGAIN { try checked(errno) }
        if offset == source.count { channel.closeWriter() }
    }

    private static func spawn(binary: String, args: [String], cwd: String?, environment: [String: String],
                              out: Channel, err: Channel, input: Channel?) throws -> pid_t {
        var actions: posix_spawn_file_actions_t?
        try checked(posix_spawn_file_actions_init(&actions))
        defer { posix_spawn_file_actions_destroy(&actions) }
        var attrs: posix_spawnattr_t?
        try checked(posix_spawnattr_init(&attrs))
        defer { posix_spawnattr_destroy(&attrs) }
        try checked(posix_spawnattr_setpgroup(&attrs, 0))
        try checked(posix_spawnattr_setflags(&attrs, Int16(POSIX_SPAWN_SETPGROUP | POSIX_SPAWN_CLOEXEC_DEFAULT)))
        try checked(posix_spawn_file_actions_adddup2(&actions, out.writer, STDOUT_FILENO))
        try checked(posix_spawn_file_actions_adddup2(&actions, err.writer, STDERR_FILENO))
        if let input {
            try checked(posix_spawn_file_actions_adddup2(&actions, input.reader, STDIN_FILENO))
        } else if fcntl(STDIN_FILENO, F_GETFD) >= 0 {
            try checked(posix_spawn_file_actions_adddup2(&actions, STDIN_FILENO, STDIN_FILENO))
        } else {
            try checked(posix_spawn_file_actions_addopen(&actions, STDIN_FILENO, "/dev/null", O_RDONLY, 0))
        }
        if let cwd, !cwd.isEmpty {
            guard !cwd.utf8.contains(0) else { throw POSIXError(.EINVAL) }
            try checked(posix_spawn_file_actions_addchdir_np(&actions, cwd))
        }
        var argv = try cStrings([binary] + args)
        defer { argv.forEach { free($0) } }
        var envp = try cStrings(environment.map { "\($0.key)=\($0.value)" })
        defer { envp.forEach { free($0) } }
        var pid: pid_t = 0
        try checked(posix_spawn(&pid, binary, &actions, &attrs, &argv, &envp))
        return pid
    }

    private static func cStrings(_ values: [String]) throws -> [UnsafeMutablePointer<CChar>?] {
        var pointers: [UnsafeMutablePointer<CChar>?] = []
        for value in values {
            guard !value.utf8.contains(0), let pointer = strdup(value) else {
                pointers.forEach { free($0) }
                throw POSIXError(value.utf8.contains(0) ? .EINVAL : .ENOMEM)
            }
            pointers.append(pointer)
        }
        pointers.append(nil)
        return pointers
    }
}
