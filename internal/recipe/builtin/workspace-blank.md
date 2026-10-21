+++
title   = "Blank Workspace"
tags = ["workspace", "blank", "minimal"]
stack = "none"
level = "beginner"
+++
<!-- Starter: an empty local workspace with only a Commandem manifest and local git metadata. -->
Use a blank workspace for **{{project}}** in `{{cwd}}`.

The user's request: {{input}}

## Blank workspace contract

The New Project flow uses `commandem new <name> --template blank`. Its
initial content is only commandem.toml plus local git initialization metadata.
It does not create README files, agent instructions, code, hooks, dependency
files, commits, remotes, or check commands. It starts no automated agent task.

If this recipe is explicitly invoked later, do only the requested task.
Do not fill an empty workspace with example files or unsolicited scaffolding.
Preserve anything the user has already added. Ask before introducing tooling,
background execution, remote services, publication, or a materially larger task.
