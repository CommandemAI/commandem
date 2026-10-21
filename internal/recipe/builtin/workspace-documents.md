+++
title   = "Documents Workspace"
tags = ["documents", "writing", "notes", "workspace"]
stack = "none"
level = "beginner"
+++
<!-- Starter: a local documents workspace with drafts, notes, and references. No build setup. -->
Help organize documents for **{{project}}** in `{{cwd}}`.

The user's request: {{input}}

## Workspace scope

This is a documents workspace, not an application scaffold. The New Project
flow creates it locally with `commandem new <name> --template documents`.
Creation starts no automated agent task. If this recipe is invoked later,
follow only the user's requested writing or organization task.

- Use documents/ for drafts and finished files, notes/ for working material,
  and references/ for sources and links. Preserve existing content.
- Use formats the user asks for. Do not install a package manager, language
  environment, build system, hooks, or automated checks just to write documents.
- Keep sources attached to supported claims. Distinguish inferences and
  unknowns; do not invent citations or report unperformed verification.
- Keep agent guidance neutral and shared in AGENTS.md. Existing instructions
  take precedence over this starter.
- No publication, upload, remote repository, commit, or background execution
  is authorized by creating the workspace. Ask before expanding its scope.
- Review requested content for accuracy and formatting before reporting it
  complete. Do not claim coding-health checks pass in a writing workspace.
