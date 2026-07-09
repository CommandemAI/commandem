+++
tags = ["api", "reliability", "review"]
stack = "any"
level = "intermediate"
+++
<!-- Audit an API's error handling: unhandled paths, leaked internals, wrong status codes. -->
Audit the error handling in **{{project}}** (`{{cwd}}`).

Focus on the changed surface first:

```
{{diff}}
```

Check for, in priority order:

- **Unhandled error paths** — ignored return values, empty `catch`/`except`,
  errors swallowed without logging or propagation.
- **Leaked internals** — stack traces, database errors, file paths, or secrets
  returned to the client instead of a safe, generic message.
- **Wrong or missing status codes** — a 200 on failure, a 500 where a 4xx
  belongs, or no status set at all.
- **Inconsistent error shapes** — endpoints that return different JSON shapes
  for the same class of error.

For each finding, give: `file:line`, one sentence on why it's a problem, and the
minimal fix. If the changed surface is clean, say so and note the strongest
existing pattern worth copying elsewhere.
