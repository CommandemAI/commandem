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

The original gap was observable in the storage contract: profiles were absent
from interactive chat, Settings, per-project routing, streaming, and the shared
tool-permission layer. Credentials, Settings, streaming chat, routing,
portable bundles, and protocol-specific Anthropic/Gemini transports now ship.
The remaining product gap is the shared tool-permission boundary.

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

## Shipped status

- Slices 1–3 are complete: Keychain lookup, profile management, and normal-pane
  OpenAI-compatible streaming all use the same stored profile.
- Slice 5 is complete. `api:<profile>` is accepted anywhere Mission roles are
  configured, including global and project role bindings, and resolves through
  the same profile transport with an optional model override. `commandem
  provider export [name...]` writes a versioned JSON bundle containing lookup
  references but no secret values; `provider import <bundle.json>` validates
  the whole file before one atomic upsert, preserves an existing local
  credential when the bundle omits one, and reports unavailable Keychain items
  or environment variables without rejecting the imported profile.
- Slice 4 has shipped for profiles that explicitly declare `tools = true`. A
  watched, non-plan chat advertises the same bounded
  read/search/edit/shell schemas as the local adapter; every mutating proposal
  enters Commandem's project policy, shared grants, hard floor, and live
  confirmation card before execution. OpenAI-compatible, Anthropic Messages,
  and Gemini GenerateContent adapters translate the same declarations and
  return each approved or denied result through their native protocol. Unwatched,
  plan, and undeclared profile turns remain text-only and refuse tool requests.
  The Gemini adapter replays each model part byte-for-byte so current Gemini 3
  `thoughtSignature` values survive stateless function-call rounds, as required
  by Google's GenerateContent contract. Anthropic's streamed placeholder input
  is replaced by the concatenated `input_json_delta` fragments before policy
  validation, matching Anthropic's fine-grained streaming contract.
- Slice 6 is complete. Anthropic Messages and Gemini GenerateContent profiles
  translate system/history roles, stream text and thinking, report usage, use
  their native auth headers, discover models, and support the Settings
  connection probe. Protocol error bodies are never surfaced. Native tool-use
  and function-call events are detected and refused at the same closed shared-
  permission boundary as OpenAI-compatible profiles.

## Verification and claim boundary

Each slice needs storage round trips, hostile input/error redaction, and a
loopback HTTP fixture where applicable. Chat and Settings slices also need the
macOS suite and a rendered snapshot. A real paid endpoint is optional evidence,
never a prerequisite for the hermetic contract.

This Mission does not replace vendor CLI accounts. CLI agents retain their own
session history, permissions, subscription quota, and credential directories;
API profiles are an additional transport with explicit capabilities.
