+++
title   = "Write a Commit Message"
tags  = ["git", "commit", "conventional-commits"]
level = "beginner"
+++
<!-- Write a Conventional Commits message for the staged changes. -->
Write a Conventional Commits 1.0 message for the staged changes in
**{{project}}**.

Staged diff:
```diff
{{staged}}
```

Format: `<type>(<scope>): <subject>` with the subject in imperative mood and
under 72 characters. Add a body wrapped at ~72 chars that explains WHY, not
what. Output only the commit message, nothing else.
