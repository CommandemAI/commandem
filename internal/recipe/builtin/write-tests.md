+++
title   = "Write Tests for Recent Changes"
tags  = ["testing", "quality", "coverage"]
level = "intermediate"
+++
<!-- Generate tests for the most recent changes. -->
Write tests for the recent changes in **{{project}}** (`{{cwd}}`).

Recently changed files:
{{files}}

Cover the new behavior, the error paths, and at least one edge case per
function. Match the project's existing test style and framework (read a
neighboring _test file first). Do not test trivial getters or restate the
implementation; test observable behavior and failure modes.
