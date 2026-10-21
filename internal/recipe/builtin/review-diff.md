+++
title   = "Review Uncommitted Changes"
tags  = ["review", "git", "diff"]
level = "intermediate"
+++
<!-- Review the uncommitted changes for correctness, risk, and missing tests. -->
You are reviewing uncommitted changes in the project **{{project}}** (`{{cwd}}`).

Changed files:
{{files}}

Diff:
```diff
{{diff}}
```

Review for, in priority order:
1. Correctness and edge cases (off-by-one, nil/empty, error paths).
2. Security (injection, path traversal, secrets, unsafe egress).
3. Missing or weak tests for the new behavior.
4. Consistency with the surrounding code's idioms and naming.

Be specific: cite the file and line, explain the risk, and propose the fix.
Skip praise; report only what should change.
