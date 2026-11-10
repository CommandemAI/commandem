# MCP input requests

Mission: m-0195dde5

The owner could not approve a tool request: the transcript showed an unsupported
interaction notice and no buttons. The watched Codex adapter admitted only
command and file approvals. The initial real-adapter control reproduced JSON-RPC
method-not-found for Accept, Decline, Cancel and Full autonomy, while an ordinary
command approval passed. The production request's schema was not retained; an
empty approval form is not evidence of its contents.

The contract is pinned to the installed Codex 0.160.0 offline-generated schema
and the [App Server protocol](https://learn.chatgpt.com/docs/app-server).
`mcpServer/elicitation/request` has a thread, optional turn, server and mode;
it does not require an item identifier. Its response uses `action` and `content`,
unlike the command approval's `decision`.

The adapter retains a bounded typed projection of the server's request. It
supports flat forms with strings, booleans, finite numbers, integers and listed
string choices, including the installed titled-choice encodings. Required
fields, types, formats, limits and choices are checked again in Go against the
retained request. Defaults are displayed, never treated as implicit consent.
The native card offers Accept, Decline and Cancel. Decline and Cancel send null
content. Invalid replies leave the request pending. Typed responses reject all
retained permission scopes and patterns, including in Full autonomy.

URL requests display their address and an explicit browser link. Opening it is
separate from Accept; Accept acknowledges the request with null content and
does not prove that an external workflow completed. Unsupported schemas and
`openai/userVerification` remain visible with an explanation and with Accept
disabled. Commandem does not fabricate a device proof or retain the challenge.
The observed production request's mode and successful recovery remain unverified
until a future request reaches the implemented handler.

The parser limits request parameters to 64 KiB, schemas and answers to 32 KiB,
forms to sixteen fields, and choices to sixty-four in aggregate. It rejects
duplicate JSON keys and unsupported constraints. This is a supported subset:
extra answer fields remain forbidden even when the schema permits additional
properties, and repeated multiple-choice answers remain forbidden even without
`uniqueItems`. Numeric constraints that cannot survive the typed wire without
rounding are unsupported. Native numeric input also rejects silent rounding.

The existing sixteen-request queue and provider timeout pause are shared with
command approvals. Request IDs are checked before any method-specific reply.
User responses, expiry and provider resolution balance the owned pause and
retire the card. Session teardown attempts only a deadline-bounded cancellation
on its own pipe; delivery is unknown if that write cannot be bounded or fails.
No answer values enter the approval journal. The journal records lifecycle only.
The generic cross-process command-grant registry is deliberately excluded: it
cannot safely represent form content or Cancel. The native chat retains its
pending-input lifecycle; a remote typed-form surface is a separate follow-up.

Validation retains the untreated failures separately. Matching controls cover
typed answers, Full autonomy, foreign routing, malformed input, unsupported proof,
stale IDs, standing scopes, duplicate request IDs, timeout, provider resolution,
mixed command/MCP queues and queue limits. Native checks cover actual event
decoding, response bytes, request lifetime and rendered cards. Focused results
do not constitute full release qualification or a live tool recovery claim.
