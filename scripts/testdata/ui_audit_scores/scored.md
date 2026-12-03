<!-- ui-audit-scores schema=1 -->

# UI audit per-surface scored record (fixture)

| Platform | Surface | Status | Usefulness | Rationale | Errors | Polish | Timing |
|---|---|---|---|---|---|---|---|
| Mac | Chat | scored | 5 | The primary workspace: every agent turn and approval starts here, so a stall blocks all work | none found in normal, empty and offline states | transcript inset is 2 pt tighter than the composer; wording is consistent | 0.412 s {run_id=snap-2026-12-03-a; machine=host-mbp16; source=harness} |
| Mac | Plan | provisional | 5 | Primary workspace or action needed to unblock work | Runtime validation pending | Check normal, empty and error states where applicable | none: historical value without run id (max main-thread gap 0.587 s on a historical Tart VM fixture run with 1,522 fixture rows; inventory.md, Existing evidence) |
| iOS | Needs You | provisional | 4 | Core paired workflow or recovery | Runtime validation pending | Check normal, empty and error states where applicable | none: no surface timing verified |
| Android | Inbox \| Queue | provisional | 3 | Common supervision; project detail or access control | Markdown rendered as plain text | Recheck shared fixture when Compose renderer is available | none: no surface timing verified |
| Web | Settings | provisional | 3 | Useful for setup; occasional inspection or customization | Install event may arrive before this screen mounts | Check by navigating to Settings after Bridge settles | none: no surface timing verified |
