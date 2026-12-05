import Foundation

/// App-lifetime policy. The app owns the process and runs the returned actions.
struct AdmiralBootstrap {
    enum Unavailability: Equatable {
        case quota(reset: Date?)
        case signInRequired
        case sessionOwned
        case exited
        case readinessTimeout
        case crashLoop
    }

    enum Action: Equatable {
        case start(attempt: Int)
        case showUnavailable(Unavailability)
        case restoreFallback
        case retry(at: Date)
    }

    private enum Phase {
        case idle
        case active(attempt: Int, readyAt: Date?)
        case waiting(until: Date)
        case stopped
    }

    private var phase = Phase.idle
    private var lastAttempt = 0
    private var consecutiveFailures = 0
    private var fallbackStarted = false

    mutating func start(at _: Date) -> [Action] {
        guard case .idle = phase else { return [] }
        return beginAttempt()
    }

    @discardableResult
    mutating func processReady(attempt: Int, at now: Date) -> Bool {
        guard case let .active(current, readyAt) = phase,
              current == attempt, readyAt == nil else { return false }
        phase = .active(attempt: attempt, readyAt: now)
        return true
    }

    /// Report failure only after the process generation has exited or been retired.
    mutating func processFailed(attempt: Int, reason: Unavailability, at now: Date) -> [Action] {
        guard case let .active(current, readyAt) = phase, current == attempt else { return [] }

        var unavailable = reason
        var nextAttempt: Date?
        switch reason {
        case .quota(let reset):
            if let reset, reset > now { nextAttempt = reset }
            consecutiveFailures = 0
        case .exited, .readinessTimeout:
            // A ready signal alone cannot clear the failure count. Rapid
            // ready-then-exit loops must still terminate.
            if let readyAt, now.timeIntervalSince(readyAt) >= 60 {
                consecutiveFailures = 0
            }
            consecutiveFailures += 1
            switch consecutiveFailures {
            case 1: nextAttempt = now.addingTimeInterval(1)
            case 2: nextAttempt = now.addingTimeInterval(2)
            default: unavailable = .crashLoop
            }
        case .signInRequired, .sessionOwned, .crashLoop:
            break
        }

        var actions: [Action] = [.showUnavailable(unavailable)]
        if !fallbackStarted {
            fallbackStarted = true
            actions.append(.restoreFallback)
        }
        if let nextAttempt {
            phase = .waiting(until: nextAttempt)
            actions.append(.retry(at: nextAttempt))
        } else {
            phase = .stopped
        }
        return actions
    }

    mutating func advance(to now: Date) -> [Action] {
        guard case let .waiting(until) = phase, now >= until else { return [] }
        return beginAttempt()
    }

    mutating func stop() {
        phase = .stopped
    }

    private mutating func beginAttempt() -> [Action] {
        lastAttempt += 1
        phase = .active(attempt: lastAttempt, readyAt: nil)
        return [.start(attempt: lastAttempt)]
    }
}
