// Package ownerproof is the pure verifier for owner-proof tokens (architecture
// spec 15, slice OP0).
//
// A proof is a signature, checkable later from a journal line alone, saying
// that one exact act on one exact subject was requested through a channel that
// holds a key agents are not given. This package only VERIFIES. It holds no
// key, reads no Keychain, starts no process and touches no file: the app signs
// (slice OP4), the helper signs for Touch ID (OP6), and the journal wiring is
// OP2.
//
// Rules the package keeps, each pinned by a test:
//   - A terminal is never a basis, and absence of an agent marker grants
//     nothing. No code here reads the environment, a terminal or a process
//     (source scan in TestNoEnvNoTerminalInPackage).
//   - Every failure is a named error. There is no "could not check, continue"
//     branch.
//   - The action hash is computed by the verifying side from its OWN arguments,
//     never from a description inside the token.
//   - Replay: a token authorises one act for at most 60 seconds (touchid 120)
//     and once. Nonce checking is done by the caller's ledger under the
//     journal lock; MemoryLedger is the reference implementation.
//
// Honest limit (spec 15 section 1.1): this separates the owner from a confused
// or opportunistic agent. It is not a boundary against a hostile process
// running as the same user.
package ownerproof
