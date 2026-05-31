# Polaris Plugins

Example plugins for the polaris plugin system.

## Installation

Copy any plugin to `~/.config/polaris/plugins/` and make it executable:

    cp polaris-deploy ~/.config/polaris/plugins/
    chmod +x ~/.config/polaris/plugins/polaris-deploy

Then use it:

    polaris deploy my-project

## Writing your own

A plugin is any executable named `polaris-<name>`. Polaris sets these env vars:
- `POLARIS_PLUGIN=1`
- `POLARIS_SUPPORT_DIR` -- path to polaris state
- `POLARIS_REGISTRY_DIR` -- path to project registry
- `POLARIS_BIN` -- path to the polaris binary (for callbacks)

Plugins receive CLI args after the command name. Exit 0 for success.

## Examples

- **polaris-deploy** -- push the current branch to origin for a project
- **polaris-lint-all** -- run linters across all registered projects
- **polaris-pr-create** -- create a GitHub PR from the current branch
- **polaris-clean** -- remove build artifacts (.build/, node_modules/) across projects
- **polaris-standup** -- generate a standup summary from yesterday's commits
