# Credential references and project grants

Owner chose a routed Credentials pane, not a new vault. Store only a named
reference and explicit project/root grants. Secret values stay with Keychain,
Bitwarden or 1Password and are resolved in memory only when the owner requests
an access check or a trusted core consumer requests use. No UI, CLI JSON,
access receipt, parser diagnostic or subprocess error may contain a value.
An access receipt is not a paid AgentRun or a verified task outcome.

Use Keychain's existing fixed com.commandem.provider service, account named by
keychain:item. Bitwarden references identify an exact item UUID; use bw get
password with nointeraction and closed stdin, never login/unlock. 1Password
uses an explicit op://vault/item/field reference and op read --no-newline,
with desktop biometric integration disabled for this noninteractive path.
Do not install tools or enroll accounts. Missing/locked tools report unavailable,
not zero/empty success. Existing provider/logins are not migrated or broadly
authorized by this new store. New integrations must call the scoped resolver;
legacy direct environment/Keychain paths retain their existing behavior.

Sources: [Bitwarden CLI](https://bitwarden.com/help/cli/),
[1Password read](https://developer.1password.com/docs/cli/reference/commands/read/)
and [1Password environment settings](https://developer.1password.com/docs/cli/environment-variables/).
No live vault access is part of implementation validation.

The existing provider verb gains credential-list/add/grant/revoke/check/remove
operations. These are owner operations; list never resolves values, and check
returns a redacted access result only. The pane uses the same core, with a
project picker, reference-only form, explicit Grant/Revoke and Check access.
It renders cached value rows, no hot polling or backend read from a body.
Local mode0600 metadata and reference-only access receipts are not a new OS
security boundary: the same user can alter files, and a permitted consumer
receives the value. Grants are exact project and canonical root, never fuzzy
project patterns or inherited wildcard permissions.

Failure-first criteria: an ungranted or moved project must not invoke a reader;
granted Keychain, Bitwarden and 1Password references must select exact argv;
revoke must block the next read; value-bearing output/error/fmt/JSON must not
escape; malformed/overflow/locked reads remain unavailable; receipts contain
only reference and access status. Use fixed secret stand-ins and temporary
state, no real vault, provider turn, install or publication. UI captures use
synthetic references only.

## Focused implementation verdict

The private implementation includes the routed pane, immutable named
references, exact project/root grants, revocation and explicit access checks.
Trusted core consumers can use WithCredential; the callback receives a value
only after its current grant is rechecked and a reference-only resolution
receipt is saved. The API does not serialize or return that value. An access
check discards the in-memory value. Revoke blocks subsequent requests and a
revocation during reader execution blocks the consumer; it cannot erase a
value already issued to a trusted consumer. Same-user file modification and
consumer behavior are outside this mechanism's OS protection.

Six focused core tests pass: ungranted/moved/revoked requests never reach the
reader; exact no-shell backend arguments; successful bounded reads; private
error and oversized-output refusal; callback error suppression and concurrent
revocation; preservation of credential bytes beyond the one reader-protocol
newline. That last case first failed against the carriage-return trim and
passes after its removal. Four CLI/legacy-profile controls pass. No live
Keychain/vault read or paid provider turn was made.

The pane route first failed before implementation. All 41 selected native
methods pass, and both a synthetic reference document and the full unavailable
pane were rendered and inspected. The first full-pane image exposed a false
empty inventory after fetch failure. Source-qualified text now says Unknown/
unavailable and disables dependent actions; confirmed empty remains distinct.
The original image is retained. Unknown status or a nonzero process exit can
never imply resolved access. Raw tool output is not rendered. The document is
one selectable text region; form typing does not rebuild each reference row.

Initial failures are retained: a redactor return-type compile error, fixtures
without private directory permissions, WorkPaneHost type/closure mismatches,
a combined-stdout/stderr JSON test oracle, and a reference-generator pattern
that expected arguments on the provider heading. None is a passing security
result. The code was corrected against observed APIs or fixtures, with no
permission or assertion relaxation. Help goldens, vet and the exact reference
contract are focused gates; no documentation freshness restamp or full-suite
qualification is claimed.

Existing provider profile and native login paths are unchanged. They are not
automatically bound to new Bitwarden/1Password references or newly scoped by
this store. New production consumers must explicitly call the scoped core
API. Live vault unlock, platform dialogs, other CLI versions, full suites and
installed-app operation remain unverified. No new vault, tool installation,
account enrollment or automatic credential use was performed.
