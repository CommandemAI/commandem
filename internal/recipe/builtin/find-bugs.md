+++
title   = "Find Real Bugs"
tags  = ["review", "bugs", "quality"]
level = "intermediate"
+++
<!-- Hunt for real, reproducible bugs in the project. -->
Audit the project **{{project}}** (`{{cwd}}`) for real, reproducible bugs.

Prioritize: data loss, concurrency races, resource leaks, unhandled errors,
and incorrect edge-case handling. For each finding give: the file and line,
a concrete repro or trigger condition, why it is wrong, and the minimal fix.

Default to skepticism: if you cannot construct a concrete trigger, say so and
lower your confidence rather than reporting a speculative issue.
