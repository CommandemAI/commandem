# Commandem Example Plugins

Example plugins for the Commandem plugin system. Each one is covered by an
end-to-end test (`test/e2e/example_plugins_test.go`) that installs it and runs
it through the real dispatcher.

## Installation

Copy any plugin to `~/.config/commandem/plugins/` and make it executable:

    cp commandem-push-branch ~/.config/commandem/plugins/
    chmod +x ~/.config/commandem/plugins/commandem-push-branch

Then use it:

    commandem push-branch my-project

The examples read `commandem projects --json` with `jq`, so install `jq` first.

## Writing your own

A plugin is any executable named `commandem-<name>`. Do not name it after a
built-in verb (`deploy`, `status`, ...): the built-in wins and the plugin never
runs. `commandem plugins ls` flags such a file, and install and publish refuse
it. Commandem sets these env vars for a plugin:
- `COMMANDEM_PLUGIN=1`
- `COMMANDEM_SUPPORT_DIR` -- path to commandem state
- `COMMANDEM_REGISTRY_DIR` -- path to project registry
- `COMMANDEM_BIN` -- path to the commandem binary (for callbacks)

Plugins receive CLI args after the command name. Exit 0 for success.

A commandem process started by a plugin (through `$COMMANDEM_BIN`) can read
status and stage work, but it is refused the verbs that dispatch or spend:
`deploy`, `autopilot`, `nudge`, `runner`, `web`, `control`, `node` and the
`--execute` forms of `conduct`, `orchestrate` and `recipe`. See
`docs/plugin-security.md` for the full list and what it does and does not
guarantee.

## Examples

- **commandem-push-branch** -- push the current branch to origin for a project
  (a plain `git push`; it does not call the `deploy` verb)
- **commandem-lint-all** -- run linters across all registered projects
- **commandem-pr-create** -- create a GitHub PR from the current branch
- **commandem-clean** -- remove build artifacts (.build/, node_modules/) across projects
- **commandem-standup** -- generate a standup summary from yesterday's commits
