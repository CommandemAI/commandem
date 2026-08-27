# Polaris Plugins

Example plugins for the commandem plugin system.

## Installation

Copy any plugin to `~/.config/commandem/plugins/` and make it executable:

    cp commandem-deploy ~/.config/commandem/plugins/
    chmod +x ~/.config/commandem/plugins/commandem-deploy

Then use it:

    commandem deploy my-project

## Writing your own

A plugin is any executable named `commandem-<name>`. Polaris sets these env vars:
- `COMMANDEM_PLUGIN=1`
- `COMMANDEM_SUPPORT_DIR` -- path to commandem state
- `COMMANDEM_REGISTRY_DIR` -- path to project registry
- `COMMANDEM_BIN` -- path to the commandem binary (for callbacks)

Plugins receive CLI args after the command name. Exit 0 for success.

## Examples

- **commandem-deploy** -- push the current branch to origin for a project
- **commandem-lint-all** -- run linters across all registered projects
- **commandem-pr-create** -- create a GitHub PR from the current branch
- **commandem-clean** -- remove build artifacts (.build/, node_modules/) across projects
- **commandem-standup** -- generate a standup summary from yesterday's commits
