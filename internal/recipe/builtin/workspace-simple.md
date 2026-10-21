+++
title   = "Simple Notes Workspace"
tags = ["workspace", "notes", "planning"]
stack = "none"
level = "beginner"
+++
<!-- Starter: a lightweight local workspace for notes and small tasks. No build setup. -->
Help with a simple workspace for **{{project}}** in `{{cwd}}`.

The user's request: {{input}}

## Workspace scope

The New Project flow creates this workspace locally with
`commandem new <name> --template simple`. A README and notes/ are enough
to begin from Files or Chat. Creation starts no automated agent task.

- Follow the requested task and preserve existing files. Add folders or
  formats only when the user's work needs them.
- Share neutral instructions through AGENTS.md. Do not introduce language
  tooling, dependencies, build steps, hooks, or automated checks by default.
- Do not fabricate facts, sources, or verification. Review the actual
  changed content and disclose uncertainty.
- Keep sensitive information private. Creating the workspace does not
  authorize a commit, remote repository, publication, upload, or background
  execution. Ask before materially expanding the task.
