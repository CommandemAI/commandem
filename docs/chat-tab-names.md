# Chat tab names

Chat tab permanent names are assigned by `announce name ensure <project> <agent> <preference-key>` when the app creates or restores an open tab in a project pane, even if its chat process has never started. Registration also runs when another project section is selected; file tabs are excluded. Naming does not start a chat or spend a provider turn. Assignment is idempotent under the name-store lock. `announce name rename <old> <new>` makes the new name canonical and retains the old delivery alias; names never silently move to a different tab. Invalid or occupied names are refused. Existing manual names take precedence over automatic allocation.

Inspect bindings with `commandem announce name ls --json`. Send to a named tab with `commandem announce --to @name`.

The tab context menu offers **Rename @name…**. An unnamed tab opens a **Name this tab** editor; saving allocates its automatic binding and then applies the chosen name through the same locked CLI operations. Cancel does not allocate or rename. The old delivery alias remains reachable after a rename. Unreadable directory results refuse the action, and invalid or occupied choices show the CLI refusal.

The initial automatic-name integration used `ChatProcessLedger.record`, but current startup uses `bind`; that unused call left even running tabs unnamed. The registration view now follows the open-tab lifecycle, and the existing passive hover reader remains read-only.
