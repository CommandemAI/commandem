import Foundation

// PolarisDispatch fires polaris CLI verbs in response to menubar
// clicks. Every action shells out to the Go binary - the shell
// owns no business logic, just translates user clicks into
// `polaris <verb>` calls. stdout/stderr are dropped because the
// menubar reflects state changes via the stream feed, not via
// direct stdout capture.
enum PolarisDispatch {
    static func open(polarisPath: String?, project: String) {
        run(polarisPath, ["open", project, "--claude"])
    }

    static func openCode(polarisPath: String?, project: String) {
        run(polarisPath, ["open", project, "--code"])
    }

    static func openTerminal(polarisPath: String?, project: String) {
        run(polarisPath, ["open", project, "--terminal"])
    }

    // The argv for the highest-stakes dispatches are pulled into pure
    // builders so they're table-tested (PolarisDispatchArgsTests): a
    // typo'd verb or a reordered flag (snooze's `--for` MUST precede the
    // positional for the stdlib flag parser; approve-tool's decision
    // likewise) would otherwise silently no-op or do the wrong thing,
    // since dispatch is fire-and-forget with no stdout capture.
    static func ackArgs(project: String, clear: Bool) -> [String] {
        clear ? ["ack", project, "--clear"] : ["ack", project]
    }
    static func snoozeArgs(project: String, duration: String, clear: Bool) -> [String] {
        clear ? ["snooze", project, "--clear"] : ["snooze", "--for", duration, project]
    }
    static func approveToolArgs(id: String, allow: Bool) -> [String] {
        ["approve-tool", allow ? "--allow" : "--deny", id]
    }
    static func groupArgs(add: Bool, group: String, project: String) -> [String] {
        ["group", add ? "add" : "rm", group, project]
    }

    static func ack(polarisPath: String?, project: String) {
        run(polarisPath, ackArgs(project: project, clear: false))
    }

    static func ackClear(polarisPath: String?, project: String) {
        run(polarisPath, ackArgs(project: project, clear: true))
    }

    static func snooze(polarisPath: String?, project: String, duration: String) {
        run(polarisPath, snoozeArgs(project: project, duration: duration, clear: false))
    }

    static func snoozeClear(polarisPath: String?, project: String) {
        run(polarisPath, snoozeArgs(project: project, duration: "", clear: true))
    }

    // approveTool answers a pending tool approval from the cross-project
    // inbox. The decision flag precedes the id (stdlib `flag` quirk); the
    // proxy reflects the result back through the stream's `approvals`
    // event, so no stdout capture is needed.
    static func approveTool(polarisPath: String?, id: String, allow: Bool) {
        run(polarisPath, approveToolArgs(id: id, allow: allow))
    }

    // Group membership edits from the sidebar. The stream re-materializes
    // each project's group on its next tick, so the sidebar regroups
    // shortly after; the flash gives immediate confirmation.
    static func groupAdd(polarisPath: String?, group: String, project: String) {
        run(polarisPath, groupArgs(add: true, group: group, project: project))
    }

    static func groupRemove(polarisPath: String?, group: String, project: String) {
        run(polarisPath, groupArgs(add: false, group: group, project: project))
    }

    // groupAddMany adds several projects to an existing group in ONE
    // invocation (the CLI loops sequentially inside the process, so the
    // members can't clobber each other on the shared group file).
    static func groupAddMany(polarisPath: String?, group: String, projects: [String]) {
        guard !projects.isEmpty else { return }
        run(polarisPath, ["group", "add", group] + projects)
    }

    // enqueue queues a cross-project agent task (state-only; the runner,
    // when started, drains it). Used by the bulk "Queue task" action.
    static func enqueue(polarisPath: String?, project: String, task: String) {
        run(polarisPath, ["enqueue", project, task])
    }

    // Group management (Manage Groups view).
    static func groupRename(polarisPath: String?, old: String, new: String) {
        run(polarisPath, ["group", "rename", old, new])
    }

    static func groupEdit(polarisPath: String?, name: String, emoji: String, desc: String) {
        run(polarisPath, ["group", "edit", name, "--emoji", emoji, "--desc", desc])
    }

    static func groupDelete(polarisPath: String?, name: String) {
        run(polarisPath, ["group", "delete", name])
    }

    // tagSet replaces a project's tag set (empty clears it).
    static func tagSet(polarisPath: String?, project: String, tags: [String]) {
        run(polarisPath, ["tag", "set", project] + tags)
    }

    // groupCreateAndAdd makes a new group, then adds the project to it.
    // Chained so "New group…" from a row both creates and assigns in one
    // gesture. Sequential (create must land before add resolves the name).
    static func groupCreateAndAdd(polarisPath: String?, group: String, project: String) {
        groupCreateWith(polarisPath: polarisPath, name: group, emoji: "", desc: "", projects: [project])
    }

    // groupCreateWith creates a group (with optional emoji/description)
    // and adds any selected projects in ONE `group add` invocation -
    // the CLI adds them sequentially inside that single process, so the
    // members can't clobber each other (no concurrent writes to the same
    // group file). The add is chained off create's exit so the group
    // exists first.
    static func groupCreateWith(polarisPath: String?, name: String, emoji: String, desc: String, projects: [String]) {
        guard let polarisPath, !name.isEmpty else { return }
        var createArgs = ["group", "create", name]
        if !emoji.isEmpty { createArgs += ["--emoji", emoji] }
        if !desc.isEmpty { createArgs += ["--desc", desc] }
        let p = Process()
        p.executableURL = URL(fileURLWithPath: polarisPath)
        p.arguments = createArgs
        p.standardOutput = FileHandle.nullDevice
        p.standardError = FileHandle.nullDevice
        p.terminationHandler = { _ in
            if !projects.isEmpty {
                run(polarisPath, ["group", "add", name] + projects)
            }
        }
        do {
            try p.run()
        } catch {
            // A silent spawn failure here also means terminationHandler
            // never fires, so the chained `group add` is silently lost
            // too. Log it like the run()/setup() siblings.
            NSLog("polaris menubar: group create '\(name)' failed to spawn: \(error.localizedDescription)")
        }
    }

    // setup scaffolds an in-repo polaris.toml (`polaris init`). It
    // deliberately writes a template (you pick mode A/B and fill the
    // command - only you know that), so this is init only, NOT init
    // -> blind add (which would fail SPEC validation with no mode
    // set). It does NOT open the file - you open/edit it on your own
    // terms; Register is the separate explicit step once filled.
    static func setup(polarisPath: String?, workingDir: String) {
        guard let polarisPath else {
            NSLog("polaris menubar: setup skipped - polaris path not resolved yet")
            return
        }
        let p = Process()
        p.executableURL = URL(fileURLWithPath: polarisPath)
        p.arguments = ["init", workingDir]
        p.standardOutput = FileHandle.nullDevice
        p.standardError = FileHandle.nullDevice
        // Reap asynchronously (same pattern as the other dispatch methods)
        // to avoid blocking the calling thread (SwiftUI button action on
        // MainActor).
        p.terminationHandler = { _ in }
        do {
            try p.run()
        } catch {
            NSLog("polaris menubar: setup init failed: \(error.localizedDescription)")
        }
    }

    // register validates + registers the (now filled-in) in-repo
    // manifest. State reflects via the stream feed, like every other
    // dispatch - fire and forget.
    static func register(polarisPath: String?, workingDir: String) {
        run(polarisPath, ["add", workingDir])
    }

    // remove un-tracks a project (deletes its registry entry). The
    // in-repo polaris.toml is kept by the Go side, so this is
    // reversible via register(). The sidebar updates via the stream.
    static func remove(polarisPath: String?, project: String) {
        run(polarisPath, ["remove", project])
    }

    // runJob / stopJob are phase-15a process control: start the
    // project's run_command (detached) / SIGTERM its process_pattern.
    // Explicit verbs, fire-and-forget; the stream reflects the state
    // change (running pid -> idle and back).
    static func runJob(polarisPath: String?, project: String) {
        run(polarisPath, ["run", project])
    }

    static func stopJob(polarisPath: String?, project: String) {
        run(polarisPath, ["stop", project])
    }

    // Claude (CLI) account: login opens a Terminal running
    // `claude auth login` (interactive sign-in / switch account);
    // logout runs `claude auth logout`. polaris only dispatches the
    // official flow - it never touches the token.
    static func accountLogin(polarisPath: String?) {
        run(polarisPath, ["account", "login"])
    }

    static func accountLogout(polarisPath: String?) {
        run(polarisPath, ["account", "logout"])
    }

    private static func run(_ path: String?, _ args: [String]) {
        guard let path else {
            NSLog("polaris menubar: dispatch \(args.joined(separator: " ")) skipped - polaris path not resolved yet")
            return
        }
        let process = Process()
        process.executableURL = URL(fileURLWithPath: path)
        process.arguments = args
        process.standardOutput = FileHandle.nullDevice
        process.standardError = FileHandle.nullDevice
        // Reap the process asynchronously to avoid zombie accumulation.
        // A no-op terminationHandler is sufficient: Foundation calls it
        // on a background queue when the process exits, which collects
        // the exit status and releases the pid entry.
        process.terminationHandler = { _ in }
        do {
            try process.run()
            // Fire and forget - stream events will reflect any state
            // change. open spawns a child the menubar doesn't track.
        } catch {
            NSLog("polaris menubar: dispatch \(args.joined(separator: " ")) failed: \(error.localizedDescription)")
        }
    }
}
