# Windows sandbox receipts and filesystem confinement

Stage C records five Windows sandbox dimensions as unknown until native
Commandem launch evidence supports a stronger claim. The offline corpus runs
synthetic command strings through the existing deny-list matcher. It records that
the current matcher refuses canonical `git push` while allowing executable
aliases and shell forms in the corpus. No command in the corpus executes.

Stage B separately supervises the worker process tree with a Job Object.
The Stage D design uses Windows Mandatory Integrity Control to constrain writes
by a Low integrity worker. The December 2 native probes showed that a Low
worker could write to its labeled workspace and could neither write to the
selected owner locations nor register the test task. The worker could still
read the selected outside file, make network requests, and terminate the
disposable peer. These observations used probe programs. All five receipt
dimensions remain unknown for the Commandem launcher.
[Microsoft's Mandatory Integrity Control documentation](https://learn.microsoft.com/en-us/windows/win32/secauthz/mandatory-integrity-control)

## Stage D native qualification plan

- Prepare a disposable, dedicated writable root and fixture scratch from the
  trusted coordinator. Give the worker explicit scratch locations for temp and
  caches, leave the primary Git metadata under coordinator control, and have
  the coordinator commit. Keep owner ACLs and labels intact.
- Verify the actual worker token and the identity and labels of each prepared
  root before spawn. Use handle-based checks for the resolved objects. Refuse
  setup if any root crosses an unverified reparse point or cannot be resolved
  conclusively. Repeat the write checks with a link or junction under the
  workspace targeting an outside fixture.
  [Microsoft's reparse point documentation](https://learn.microsoft.com/en-us/windows/win32/fileio/reparse-points)
- Require an allowed write under the dedicated root and an allowed scratch
  write. Require outside writes in adjacent and owner-labeled fixtures to be
  rejected by Windows. Run trusted positive controls against those same
  fixtures to distinguish a Windows denial from a misconfigured path or
  unavailable test program.
- Record actual worker identity, process-tree cleanup, and the read, network
  and peer-process observations independently. Treat a test whose outer job
  blocks the negative control as inconclusive. Promote individual receipt
  dimensions only on native evidence through the production launcher.
