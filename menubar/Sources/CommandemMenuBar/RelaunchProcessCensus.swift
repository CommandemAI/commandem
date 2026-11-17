import Darwin
import Foundation

/// Missing keys are unknown, not zero. Native PID/birth/parent and effective-UID metadata only.
/// No executable path, argv, environment, transcript, persistence or signals.
enum RelaunchProcessCensus {
    struct Row: Equatable, Sendable {
        let pid: Int32
        let ppid: Int32
        let startSeconds: Int64
        let startMicroseconds: Int64
        let state: Int32

        var live: Bool { state != Int32(SZOMB) }
        func sameProcess(as other: Row) -> Bool {
            pid == other.pid && startSeconds == other.startSeconds
                && startMicroseconds == other.startMicroseconds
        }
    }
    private static let maximumRows = 16_384
    private static let maximumRoots = 128

    /// Pure tree evaluation. A partial/invalid census cannot prove an empty tree.
    static func counts(roots: [Int32], rows: [Row]?, before: [Int32: Row],
                       after: [Int32: Row]) -> [Int32: Int] {
        let roots = Set(roots.filter { $0 > 0 })
        guard roots.count <= maximumRoots, let rows, rows.count <= maximumRows else { return [:] }
        var byPID: [Int32: Row] = [:], children: [Int32: [Int32]] = [:]
        for row in rows {
            guard row.pid >= 0, row.ppid >= 0, row.startSeconds >= 0,
                  (0..<1_000_000).contains(row.startMicroseconds), byPID[row.pid] == nil else { return [:] }
            byPID[row.pid] = row
            children[row.ppid, default: []].append(row.pid)
        }
        var result: [Int32: Int] = [:]
        for pid in roots {
            guard let first = before[pid], let root = byPID[pid], let last = after[pid],
                  first.live, root.live, last.live,
                  root.sameProcess(as: first), root.sameProcess(as: last) else { continue }
            var seen: Set<Int32> = [pid], pending = children[pid] ?? []
            var count = 0, valid = true
            while let child = pending.popLast() {
                guard seen.insert(child).inserted, let row = byPID[child] else { valid = false; break }
                if row.live { count += 1 }
                // A zombie intermediate never hides a still-live descendant.
                pending.append(contentsOf: children[child] ?? [])
            }
            if valid { result[pid] = count }
        }
        return result
    }

    /// Synchronous seam for an already-background caller. Caps calls, memory
    /// and cooperative elapsed time; a kernel sysctl itself is not preempted.
    static func sample(roots: [Int32]) -> [Int32: Int] {
        guard !Thread.isMainThread, !Task.isCancelled else { return [:] }
        let roots = Array(Set(roots.filter { $0 > 0 }))
        guard !roots.isEmpty, roots.count <= maximumRoots else { return [:] }
        let deadline = ProcessInfo.processInfo.systemUptime + 1
        func eligible() -> Bool { !Task.isCancelled && ProcessInfo.processInfo.systemUptime < deadline }
        var before: [Int32: Row] = [:], after: [Int32: Row] = [:]
        for pid in roots {
            guard eligible() else { return [:] }
            before[pid] = identity(pid)
        }
        guard eligible(), let rows = census() else { return [:] }
        for pid in roots {
            guard eligible() else { return [:] }
            after[pid] = identity(pid)
        }
        guard eligible() else { return [:] }
        let result = counts(roots: roots, rows: rows, before: before, after: after)
        return eligible() ? result : [:]
    }

    static func descendants(of roots: [Int32]) async -> [Int32: Int] {
        guard !Task.isCancelled else { return [:] }
        let worker = Task.detached(priority: .utility) { sample(roots: roots) }
        return await withTaskCancellationHandler(operation: {
            let result = await worker.value
            return Task.isCancelled ? [:] : result
        }, onCancel: { worker.cancel() })
    }

    private static func metadata(_ info: kinfo_proc) -> Row {
        let start = info.kp_proc.p_un.__p_starttime
        return Row(pid: info.kp_proc.p_pid, ppid: info.kp_eproc.e_ppid,
                   startSeconds: Int64(start.tv_sec), startMicroseconds: Int64(start.tv_usec),
                   state: Int32(info.kp_proc.p_stat))
    }

    struct SignalIdentity: Equatable, Sendable {
        let process: Row
        let uid: UInt32
        func matches(_ other: SignalIdentity, expectedUID: UInt32) -> Bool {
            process.pid > 1 && process.startSeconds > 0
                && (0..<1_000_000).contains(process.startMicroseconds)
                && uid == expectedUID && other.uid == expectedUID && process.live && other.process.live
                && process.sameProcess(as: other.process)
        }
    }

    /// Same native PID/birth read as the census, with effective UID for an
    /// owned diagnostic child's final pre-signal observation. No argv or path.
    static func signalIdentity(_ pid: Int32) -> SignalIdentity? {
        guard let info = processMetadata(pid) else { return nil }
        return SignalIdentity(process: metadata(info), uid: info.kp_eproc.e_ucred.cr_uid)
    }

    private static func identity(_ pid: Int32) -> Row? {
        processMetadata(pid).map(metadata)
    }

    private static func processMetadata(_ pid: Int32) -> kinfo_proc? {
        var info = kinfo_proc(), size = MemoryLayout<kinfo_proc>.stride
        var mib: [Int32] = [CTL_KERN, KERN_PROC, KERN_PROC_PID, pid]
        let code = mib.withUnsafeMutableBufferPointer {
            sysctl($0.baseAddress, UInt32($0.count), &info, &size, nil, 0)
        }
        guard code == 0, size == MemoryLayout<kinfo_proc>.stride else { return nil }
        return info.kp_proc.p_pid == pid ? info : nil
    }

    private static func census() -> [Row]? {
        let stride = MemoryLayout<kinfo_proc>.stride
        let maximumBytes = maximumRows * stride
        // Apple QA1123's KERN_PROC_ALL query; finite retry on a growing table.
        var mib: [Int32] = [CTL_KERN, KERN_PROC, KERN_PROC_ALL]
        for _ in 0..<2 {
            guard !Task.isCancelled else { return nil }
            var needed = 0
            let sized = mib.withUnsafeMutableBufferPointer {
                sysctl($0.baseAddress, UInt32($0.count), nil, &needed, nil, 0)
            }
            guard sized == 0, needed > 0, needed <= maximumBytes else { return nil }
            let capacity = min(maximumRows, (needed + stride - 1) / stride + 64)
            var buffer = [kinfo_proc](repeating: kinfo_proc(), count: capacity)
            var size = capacity * stride
            let code = mib.withUnsafeMutableBufferPointer { names in
                buffer.withUnsafeMutableBufferPointer {
                    sysctl(names.baseAddress, UInt32(names.count), $0.baseAddress, &size, nil, 0)
                }
            }
            if code != 0 {
                if errno == ENOMEM { continue }
                return nil
            }
            guard size > 0, size <= capacity * stride, size % stride == 0 else { return nil }
            return buffer.prefix(size / stride).map(metadata)
        }
        return nil
    }
}


// Runtime-only identity rowsets for the idle-cohort guard. No executable paths.
extension RelaunchProcessCensus {
    struct Identity: Hashable, Sendable {
        let pid: Int32
        let startSeconds: Int64
        let startMicroseconds: Int64
        var valid: Bool { pid > 1 && startSeconds >= 0 && (0..<1_000_000).contains(startMicroseconds) }
    }
    struct Observation: Equatable, Sendable {
        let proxy: Identity
        // Includes zombie intermediates so no still-live descendant is hidden.
        let descendants: [Row]
    }

    /// Two complete tables must attest the same descendant PID/birth/parent
    /// cohort. Runnable/sleeping state transitions are not identity changes.
    static func observations(roots: [Int32], first: [Row]?, second: [Row]?,
                             before: [Int32: Row], after: [Int32: Row]) -> [Int32: Observation] {
        guard Set(roots).count == roots.count else { return [:] }
        let roots = Set(roots)
        guard !roots.isEmpty, roots.count <= maximumRoots, roots.allSatisfy({ $0 > 1 }),
              let first, let second, let a = indexed(first), let b = indexed(second) else { return [:] }
        var result: [Int32: Observation] = [:]
        for pid in roots {
            guard let start = before[pid], let end = after[pid], let ar = a[pid], let br = b[pid],
                  start.live, end.live, ar.live, br.live, start.identity.valid,
                  start.sameProcess(as: ar), start.sameProcess(as: br), start.sameProcess(as: end),
                  let left = tree(pid, rows: a), let right = tree(pid, rows: b),
                  left.count == right.count else { continue }
            let rightByPID = Dictionary(uniqueKeysWithValues: right.map { ($0.pid, $0) })
            guard left.allSatisfy({ row in
                guard let other = rightByPID[row.pid] else { return false }
                return row.sameProcess(as: other) && row.ppid == other.ppid && row.live == other.live
            }) else { continue }
            result[pid] = Observation(proxy: br.identity, descendants: right.sorted { $0.pid < $1.pid })
        }
        return result
    }

    static func sampleObservations(roots: [Int32]) -> [Int32: Observation] {
        guard !Thread.isMainThread, !Task.isCancelled, !roots.isEmpty,
              roots.count <= maximumRoots, roots.allSatisfy({ $0 > 1 }),
              Set(roots).count == roots.count else { return [:] }
        let deadline = ProcessInfo.processInfo.systemUptime + 1
        func eligible() -> Bool { !Task.isCancelled && ProcessInfo.processInfo.systemUptime < deadline }
        var before: [Int32: Row] = [:], after: [Int32: Row] = [:]
        for pid in roots {
            guard eligible() else { return [:] }
            before[pid] = identity(pid)
        }
        guard eligible(), let first = census(), eligible(), let second = census() else { return [:] }
        for pid in roots {
            guard eligible() else { return [:] }
            after[pid] = identity(pid)
        }
        guard eligible() else { return [:] }
        let value = observations(roots: roots, first: first, second: second, before: before, after: after)
        return eligible() ? value : [:]
    }

    static func observations(of roots: [Int32]) async -> [Int32: Observation] {
        guard !Task.isCancelled else { return [:] }
        let worker = Task.detached(priority: .utility) { sampleObservations(roots: roots) }
        return await withTaskCancellationHandler(operation: {
            let result = await worker.value
            return Task.isCancelled ? [:] : result
        }, onCancel: { worker.cancel() })
    }

    private static func indexed(_ rows: [Row]) -> [Int32: Row]? {
        guard rows.count <= maximumRows else { return nil }
        var result: [Int32: Row] = [:]
        for row in rows {
            guard row.pid >= 0, row.ppid >= 0, row.startSeconds >= 0,
                  (0..<1_000_000).contains(row.startMicroseconds), result.updateValue(row, forKey: row.pid) == nil else {
                return nil
            }
        }
        return result
    }
    private static func tree(_ pid: Int32, rows: [Int32: Row]) -> [Row]? {
        var children: [Int32: [Int32]] = [:]
        for row in rows.values { children[row.ppid, default: []].append(row.pid) }
        var seen: Set<Int32> = [pid], pending = children[pid] ?? [], result: [Row] = []
        while let child = pending.popLast() {
            guard seen.insert(child).inserted, let row = rows[child] else { return nil }
            result.append(row)
            pending.append(contentsOf: children[child] ?? [])
        }
        return result
    }
}

extension RelaunchProcessCensus.Row {
    var identity: RelaunchProcessCensus.Identity {
        .init(pid: pid, startSeconds: startSeconds, startMicroseconds: startMicroseconds)
    }
}
