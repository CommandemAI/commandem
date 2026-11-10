# Chat tab names

Chat tab permanent names are assigned by `announce name ensure <project> <agent> <preference-key>` when the app first records a tab. Assignment is idempotent under the name-store lock. `announce name rename <old> <new>` makes the new name canonical and retains the old delivery alias; names never silently move to a different tab. Invalid or occupied names are refused. Existing manual names take precedence over automatic allocation.

Inspect bindings with `commandem announce name ls --json`. Send to a named tab with `commandem announce --to @name`.
