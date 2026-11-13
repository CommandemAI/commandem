import Foundation

// CommandemDispatch fires commandem CLI verbs in response to menubar
// clicks. Every action shells out to the Go binary - the shell
// owns no business logic, just translates user clicks into
// `commandem <verb>` calls. stdout/stderr are dropped because the
// menubar reflects state changes via the stream feed, not via
// direct stdout capture.
enum CommandemDispatch {
    static func open(commandemPath: String?, project: String, agent: String? = nil,
                     privacyMode: PrivacyMode = .standard) {
        run(commandemPath, openArgs(project: project, agent: agent),
            environment: CommandemDispatchPrivacy.environment(privacyMode: privacyMode))
    }

    static func openArgs(project: String, agent: String? = nil) -> [String] {
        ["open", project, "--agent", agent ?? ChatAgentPrefs.agent(for: project)]
    }

    /// User-defined chat actions keep their captured origin through async launch.
    static func chatAction(commandemPath: String?, arguments: [String],
                           privacyMode: PrivacyMode) async -> CommandemExec.Result {
        await CommandemExec.capture(commandemPath: commandemPath, arguments,
            environment: CommandemDispatchPrivacy.environment(privacyMode: privacyMode))
    }

    static func openCode(commandemPath: String?, project: String) {
        run(commandemPath, ["open", project, "--code"])
    }

    static func openTerminal(commandemPath: String?, project: String) {
        run(commandemPath, ["open", project, "--terminal"])
    }

    static func openPathem(commandemPath: String?, project: String) {
        run(commandemPath, ["open", project, "--pathem"])
    }

    // The argv for the highest-stakes dispatches are pulled into pure
    // builders so they're table-tested (CommandemDispatchArgsTests): a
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
    static func approveToolArgs(id: String, allow: Bool, source: String = "macos_app") -> [String] {
        ["approve-tool", allow ? "--allow" : "--deny", "--source", source, id]
    }
    static func approveRunArgs(runID: String) -> [String] {
        ["approve", "--run", runID]
    }
    // Standing always-allow from the inbox (no dead ends): scope session|
    // project|global. Empty pattern lets the CLI default to the approval's
    // own gate-authored pattern.
    static func approveToolAlwaysArgs(id: String, scope: String, pattern: String,
                                      source: String = "macos_app") -> [String] {
        var a = ["approve-tool", "--allow", "--scope", scope, "--source", source]
        if !pattern.isEmpty { a += ["--pattern", pattern] }
        a.append(id)
        return a
    }
    static func groupArgs(add: Bool, group: String, project: String) -> [String] {
        ["group", add ? "add" : "rm", group, project]
    }

    static func ack(commandemPath: String?, project: String) {
        run(commandemPath, ackArgs(project: project, clear: false))
    }

    static func ackClear(commandemPath: String?, project: String) {
        run(commandemPath, ackArgs(project: project, clear: true))
    }

    static func snooze(commandemPath: String?, project: String, duration: String) {
        run(commandemPath, snoozeArgs(project: project, duration: duration, clear: false))
    }

    static func snoozeClear(commandemPath: String?, project: String) {
        run(commandemPath, snoozeArgs(project: project, duration: "", clear: true))
    }

    // approveTool answers a pending tool approval from the cross-project
    // inbox. The decision flag precedes the id (stdlib `flag` quirk); the
    // proxy reflects the result back through the stream's `approvals`
    // event, so no stdout capture is needed.
    static func approveTool(commandemPath: String?, id: String, allow: Bool,
                            source: String = "macos_app") {
        run(commandemPath, approveToolArgs(id: id, allow: allow, source: source))
    }

    // approveToolAlways records a standing always-allow (scope session|project|
    // global) for a pending approval, straight from the inbox.
    static func approveToolAlways(commandemPath: String?, id: String, scope: String, pattern: String,
                                  source: String = "macos_app") {
        run(commandemPath, approveToolAlwaysArgs(id: id, scope: scope, pattern: pattern, source: source))
    }

    // Group membership edits from the sidebar. The stream re-materializes
    // each project's group on its next tick, so the sidebar regroups
    // shortly after; the flash gives immediate confirmation.
    static func groupAdd(commandemPath: String?, group: String, project: String) {
        run(commandemPath, groupArgs(add: true, group: group, project: project))
    }

    static func groupRemove(commandemPath: String?, group: String, project: String) {
        run(commandemPath, groupArgs(add: false, group: group, project: project))
    }

    // groupAddMany adds several projects to an existing group in ONE
    // invocation (the CLI loops sequentially inside the process, so the
    // members can't clobber each other on the shared group file).
    static func groupAddMany(commandemPath: String?, group: String, projects: [String]) {
        guard !projects.isEmpty else { return }
        run(commandemPath, ["group", "add", group] + projects)
    }

    // enqueue queues a cross-project agent task (state-only; the runner,
    // when started, drains it). Used by the bulk "Queue task" action.
    static func enqueue(commandemPath: String?, project: String, task: String,
                        privacyMode: PrivacyMode) {
        run(commandemPath, ["enqueue", project, task],
            environment: CommandemDispatchPrivacy.environment(privacyMode: privacyMode))
    }

    // tell posts a note to the cross-project message board (pull-based; the
    // recipient reads it via the Board tab, it never starts a run). Used by the
    // Board pane's composer.
    static func tell(commandemPath: String?, from: String, to: String,
                     kind: String, message: String) {
        run(commandemPath, ["tell", to, message, "--from", from, "--kind", kind])
    }

    // markBoardRead clears a project's unread board messages (fire-and-forget;
    // the Board pane fires it after loading, like opening a chat).
    static func markBoardRead(commandemPath: String?, project: String) {
        run(commandemPath, ["board", project, "--unread", "--mark-read"])
    }

    // Group management (Manage Groups view).
    static func groupRename(commandemPath: String?, old: String, new: String) {
        run(commandemPath, ["group", "rename", old, new])
    }

    static func groupEdit(commandemPath: String?, name: String, emoji: String, desc: String) {
        run(commandemPath, ["group", "edit", name, "--emoji", emoji, "--desc", desc])
    }

    static func groupDelete(commandemPath: String?, name: String) {
        run(commandemPath, ["group", "delete", name])
    }

    // handoff hands a task from one project to another: stages an unattended run
    // on the target with the origin's context attached + posts a board note
    // (pull-based, nothing runs until the runner). `task` is a single arg (no
    // shell splitting -- run() passes argv directly).
    static func handoff(commandemPath: String?, from: String, to: String, task: String,
                        privacyMode: PrivacyMode) {
        run(commandemPath, ["handoff", to, task, "--from", from],
            environment: CommandemDispatchPrivacy.environment(privacyMode: privacyMode))
    }

    // workspaceUse activates a workspace (empty name clears it -> all projects).
    // The scoped stream re-renders on the next tick; no app restart needed.
    static func workspaceUse(commandemPath: String?, name: String) {
        if name.isEmpty {
            run(commandemPath, ["workspace", "use", "--clear"])
        } else {
            run(commandemPath, ["workspace", "use", name])
        }
    }

    // workspaceCreate makes a workspace from an explicit project set (and
    // optionally activates it).
    static func workspaceCreate(commandemPath: String?, name: String, projects: [String], activate: Bool) {
        run(commandemPath, ["workspace", "new", name] + projects)
        if activate { run(commandemPath, ["workspace", "use", name]) }
    }

    // tagSet replaces a project's tag set (empty clears it).
    static func tagSet(commandemPath: String?, project: String, tags: [String]) {
        run(commandemPath, ["tag", "set", project] + tags)
    }

    // groupCreateAndAdd makes a new group, then adds the project to it.
    // Chained so "New group…" from a row both creates and assigns in one
    // gesture. Sequential (create must land before add resolves the name).
    static func groupCreateAndAdd(commandemPath: String?, group: String, project: String) {
        groupCreateWith(commandemPath: commandemPath, name: group, emoji: "", desc: "", projects: [project])
    }

    // groupCreateWith creates a group (with optional emoji/description)
    // and adds any selected projects in ONE `group add` invocation -
    // the CLI adds them sequentially inside that single process, so the
    // members can't clobber each other (no concurrent writes to the same
    // group file). The add is chained off create's exit so the group
    // exists first.
    static func groupCreateWith(commandemPath: String?, name: String, emoji: String, desc: String, projects: [String]) {
        guard let commandemPath, !name.isEmpty else { return }
        var createArgs = ["group", "create", name]
        if !emoji.isEmpty { createArgs += ["--emoji", emoji] }
        if !desc.isEmpty { createArgs += ["--desc", desc] }
        // A silent spawn failure here also means onExit never fires, so
        // the chained `group add` is silently lost too. runAsync logs it.
        runAsync(path: commandemPath, args: createArgs) {
            if !projects.isEmpty {
                run(commandemPath, ["group", "add", name] + projects)
            }
        }
    }

    // setup scaffolds an in-repo polaris.toml (`commandem init`). It
    // deliberately writes a template (you pick mode A/B and fill the
    // command - only you know that), so this is init only, NOT init
    // -> blind add (which would fail SPEC validation with no mode
    // set). It does NOT open the file - you open/edit it on your own
    // terms; Register is the separate explicit step once filled.
    static func setup(commandemPath: String?, workingDir: String) {
        guard let commandemPath else {
            NSLog("commandem menubar: setup skipped - commandem path not resolved yet")
            return
        }
        // Reap asynchronously (same pattern as the other dispatch methods)
        // to avoid blocking the calling thread (SwiftUI button action on
        // MainActor).
        runAsync(path: commandemPath, args: ["init", workingDir])
    }

    // register validates + registers the (now filled-in) in-repo
    // manifest. State reflects via the stream feed, like every other
    // dispatch - fire and forget.
    static func register(commandemPath: String?, workingDir: String) {
        run(commandemPath, ["add", workingDir])
    }

    // remove un-tracks a project (deletes its registry entry). The
    // in-repo polaris.toml is kept by the Go side, so this is
    // reversible via register(). The sidebar updates via the stream.
    static func remove(commandemPath: String?, project: String) {
        run(commandemPath, ["remove", project])
    }

    // runJob / stopJob are phase-15a process control: start the
    // project's run_command (detached) / SIGTERM its process_pattern.
    // Explicit verbs, fire-and-forget; the stream reflects the state
    // change (running pid -> idle and back).
    static func runJob(commandemPath: String?, project: String,
                       privacyMode: PrivacyMode = .standard) {
        run(commandemPath, ["run", project],
            environment: CommandemDispatchPrivacy.environment(privacyMode: privacyMode))
    }

    static func stopJob(commandemPath: String?, project: String) {
        run(commandemPath, ["stop", project])
    }

    // Claude (CLI) account: login opens a Terminal running
    // `claude auth login` (interactive sign-in / switch account);
    // logout runs `claude auth logout`. commandem only dispatches the
    // official flow - it never touches the token.
    static func accountLogin(commandemPath: String?) {
        run(commandemPath, ["account", "login"])
    }

    static func accountLogout(commandemPath: String?) {
        run(commandemPath, ["account", "logout"])
    }

    /// Home document links use the same argv-only process path as other actions.
    static func homeWidgetAction(commandemPath: String?, arguments: [String],
                                 privacyMode: PrivacyMode) {
        guard !arguments.isEmpty else { return }
        run(commandemPath, arguments,
            environment: CommandemDispatchPrivacy.environment(privacyMode: privacyMode))
    }

    private static func run(_ path: String?, _ args: [String],
                            environment: [String: String]? = nil) {
        guard let path else {
            NSLog("commandem menubar: dispatch \(args.joined(separator: " ")) skipped - commandem path not resolved yet")
            return
        }
        runAsync(path: path, args: args, environment: environment)
    }

    // runAsync is the single Process-construction + launch + error-logging
    // primitive. Every dispatch path funnels through here so the boilerplate
    // (executableURL, null stdio, async reap, NSLog on failure) has one home.
    // onExit is called by Foundation on a background queue when the process
    // exits; default is a no-op (fire-and-forget). Callers that chain a
    // second dispatch (e.g. groupCreateWith) supply a real closure.
    private static func runAsync(path: String, args: [String], environment: [String: String]? = nil,
                                 onExit: @escaping () -> Void = {}) {
        let process = Process()
        process.executableURL = URL(fileURLWithPath: path)
        process.arguments = args
        // Dispatches without a captured origin use Standard, never inherited
        // privacy flags from the application's launch environment.
        process.environment = environment ?? CommandemDispatchPrivacy.environment(privacyMode: .standard)
        process.standardOutput = FileHandle.nullDevice
        process.standardError = FileHandle.nullDevice
        // Reap the process asynchronously to avoid zombie accumulation.
        // A no-op terminationHandler is sufficient: Foundation calls it
        // on a background queue when the process exits, which collects
        // the exit status and releases the pid entry.
        process.terminationHandler = { _ in onExit() }
        do {
            try process.run()
            // Fire and forget - stream events will reflect any state
            // change. open spawns a child the menubar doesn't track.
        } catch {
            NSLog("commandem menubar: dispatch \(args.joined(separator: " ")) failed: \(error.localizedDescription)")
        }
    }
}
