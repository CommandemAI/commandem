---
mission_id: m-0f41805e
---
# Mission 472 — Named LLM API provider profiles

## Trigger and evidence

Commandem can drive built-in coding-agent CLIs and one unnamed local
OpenAI-compatible server. The owner wants API-backed models to be reusable and
selectable with the same account, model, and project-default concepts as CLI
agents. The shipped first slice stores named profiles in `providers.toml` and
uses OpenAI-compatible profiles for bounded eval/review/suggest calls.

The remaining gap is observable in the current contract: `Profile.Validate`
accepts `keychain:<item>`, while `Credential` always rejects it. Profiles are
also absent from interactive chat, Settings, per-project routing, streaming,
and the shared tool-permission layer. The profile is therefore configuration
for a sidecar request, not yet a first-class Commandem agent.

## Product boundary

A named profile describes transport and presentation, never authority:

- stable name and protocol family;
- HTTPS or explicitly local HTTP endpoint;
- credential *reference* (environment variable or Keychain item), never a
  credential value in TOML, defaults, argv, logs, errors, or chat state;
- non-secret headers, discovered/manual model IDs, default model, and declared
  streaming/tool capabilities;
- global and per-project selection using the same inheritance rules as agent,
  model, effort, and account settings.

API tools must enter Commandem's shared permission broker. A provider's claim
that it supports tools does not authorize a command. Session continuity is
capability-dependent and must be labeled honestly when the remote API has no
durable session identifier.

## Slices and acceptance

1. **Credential references.** Resolve `keychain:<item>` from the macOS login
   Keychain under Commandem's fixed service name. Reads are bounded and errors
   disclose only the reference name. Unsupported platforms fail explicitly.
   Environment references continue to work unchanged.
2. **Management UI.** Settings can list, add, edit, remove, discover, and test
   profiles. Secret entry writes through Security.framework and never crosses
   command-line arguments or UserDefaults. Destructive replacement is
   confirmed; connection tests report endpoint/auth/model causes without
   response bodies.
3. **First-class chat transport.** A selected profile streams responses into a
   normal pane, keeps provider/profile/model identity in the chat key, supports
   cancel/retry, and never displays a synthetic resumable session when the API
   has none.
4. **Shared tool boundary.** Tool calls use the common approval schema and
   project policy. Unsupported tool schemas remain text-only and are labeled,
   rather than partially executed.
5. **Routing and portability.** Profiles appear in Missions and global/project
   defaults. Export contains redacted references and capabilities; import
   reports missing local Keychain items without erasing existing credentials.
6. **Protocol families.** OpenAI-compatible completes first. Anthropic and
   Gemini profiles ship only with protocol-specific request, streaming, error,
   and tool-loop fixtures; selecting an unimplemented family fails clearly.

## Verification and claim boundary

Each slice needs storage round trips, hostile input/error redaction, and a
loopback HTTP fixture where applicable. Chat and Settings slices also need the
macOS suite and a rendered snapshot. A real paid endpoint is optional evidence,
never a prerequisite for the hermetic contract.

This Mission does not replace vendor CLI accounts. CLI agents retain their own
session history, permissions, subscription quota, and credential directories;
API profiles are an additional transport with explicit capabilities.
