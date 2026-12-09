---
mission_id: m-5ff993a5
status: design (2026-12-09)
---
# Owner steps and the Admiral on iOS, Android and web

Mission m-5ff993a5 ("Admiral on iOS, Android and web"). This is the design pass
(task t-a827af61) the builders work from. Most of the server side already
exists, so the work left is mostly clients and push.

## Why

Owner decisions are filed as roadmap owner steps and asked by the Admiral in its
Mac chat tab (CLAUDE.md, "Route owner decisions through the Admiral"). The
owner is often away from the Mac and mid-task on a phone. A decision that waits
for the Mac holds a lane for hours. The phone and web clients must show the
same steps, answer them with one tap, and say that a new one arrived.

## What exists today (verified on main, 2026-12-09)

| Piece | Where | State |
|---|---|---|
| `GET /api/steps` | `cmd/commandem/web_steps.go` | Built. `contract.OwnerStepsResponse{count, awaiting, next_id, steps[]}`; each row has id, project, task_id, mission_id, mission_title, title, note, options, options_hash, kind, status, age, asked_by, answered_at |
| `POST /api/steps/answer` | same | Built. Body `{id, option_index, options_hash}`; never free text. A changed option list answers 409 "the options changed; reload the step and choose again". Converges on `recordOwnerStepAnswer`, the same path `owner-steps --answer` uses, so the relay to the raising lane is unchanged |
| `POST /api/steps/done` | same | Built. Closes a task-kind step |
| `GET /api/admiral`, `POST /api/admiral/say` | `cmd/commandem/web_admiral.go` | Built. The Admiral transcript (with project, dcecc7b6b) and a bounded send |
| Android client | `android/.../CommandemApi.kt`, `OwnerStepModels.kt` | Built, with `OwnerStepsApiTest` and `AdmiralTranscriptTest` |
| iOS client | `ios/Sources` | Missing: nothing calls `/api/steps` or `/api/admiral` |
| Web client | `web/src` | Missing: nothing calls `/api/steps` or `/api/admiral` |
| Push for a new step | `internal/pushrelay` (APNs sender config), `/api/push/*` (web push) | Transport exists; no notification is sent when a step is filed |

Write actions (`answer`, `done`, `admiral/say`) are refused unless the server
runs with `commandem web --allow-dispatch`, and the per-device dispatch scope
gate applies.

## How a step reaches each client

1. A lane files an owner step (`commandem roadmap --add-task ... --task-state
   ask`). The step lives in the project's roadmap file; nothing new is stored
   for mobile.
2. The paired server reads steps on request (`GET /api/steps`), in the same
   order and with the same `next_id` the Admiral's Mac queue uses, so the phone
   and the Mac never disagree on which step is next.
3. Clients poll `GET /api/steps` when foregrounded and when a push arrives. No
   streaming channel is added: the architecture order forbids a new event
   stream before its stage (CLAUDE.md, "No SQLite, socket, or run-event stream
   before its stage").
4. Push (new, below) only says "a step is waiting"; the client then reads the
   list over the paired, authenticated API.

## How an answer returns to the lane

The client posts `{id, option_index, options_hash}`. The server re-derives the
options from the step's current note, refuses a stale hash, and calls
`recordOwnerStepAnswer`. From there the existing relay sends the answer to the
lane that raised the step (`admiral relay`, run every Lookout tick), records
`delivered_at`, and retries a stranded note. Nothing new is needed on the
return path; the client shows "answered" from `answered_at` on the next read.

A task-kind step has no options; the client offers **Done**, which posts
`/api/steps/done`.

## Auth and privacy

- **Pairing only.** Every route is behind the existing device pairing (HTTPS
  with a pinned certificate by default; plain HTTP only over Tailscale, owner
  decision 2026-11-24). No new auth.
- **Dispatch gate.** Answering and Done are dispatch: they require
  `--allow-dispatch` and the device's dispatch scope. Reading steps does not.
- **No free text.** Answers are an index plus a hash, so a stolen session
  cannot inject instructions into a lane through an answer.
- **Logs.** The server logs step ids only, never notes, options or bodies
  (already true in `web_steps.go`).
- **Push payload is content-free.** It carries no title, note, project or
  option text: only `{"kind": "owner_step", "id": "<step id>"}`. The lock
  screen shows a fixed string ("A decision is waiting"). The client fetches the
  content over the paired API after unlock.

## Push (new)

- **Trigger.** When the Admiral's owner-step queue gains a new pending step
  (the `next_id` or the pending count changes), send one push per paired device
  that opted in. Debounce: at most one push per step id, and none for a step
  already answered.
- **Where it runs.** In the Lookout tick that already runs `admiral relay`, so
  no new daemon. It reads the same queue `admiral steps` reads.
- **Transports.** APNs for iOS through `internal/pushrelay`; Web Push (VAPID)
  for web through the existing `/api/push/subscribe` records; Android through
  the same Web Push or its existing channel, whichever its client already uses.
- **Admiral replies (t-b16cd612).** There is no server-side "Admiral replied"
  signal yet. Do not infer one from transcript polling; leave that task blocked
  until the app records a reply event.

## Client UI (iOS and web; Android exists)

- An **Admiral** entry opens the Admiral transcript (`GET /api/admiral`) with a
  send box (`POST /api/admiral/say`).
- A **Your steps** list shows pending steps oldest first: title, project,
  waiting time, and the options as tappable chips (the same `options` chips the
  chat already renders on iOS, `ios/Sources/ChatView.swift`).
- Tapping a chip answers immediately and shows "Answered"; a 409 reloads the
  step and says the options changed.
- Task steps show **Done**.
- One document per scrolled list (the render rule applies to iOS too).

## Builder task list

1. **Push trigger (Go, Codex).** Owner-step push from the Lookout tick:
   content-free payload, per-step debounce, opt-in per device. Red first: a new
   pending step sends exactly one push; an answered step sends none; the
   payload contains no title or note. Owns `internal/pushrelay` callers and the
   Lookout tick.
2. **iOS client (Swift).** Steps list, chip answer with the 409 reload, Done,
   Admiral transcript and send. Tests against a fake server: index and hash
   sent, never text; 409 reloads; dispatch-refused 403 shows the server's
   message. Snapshot cases light and dark.
3. **Web client (TypeScript).** The same flows in `web/src`, with the existing
   client tests; rebuild `web/dist` and keep its sync test.
4. **Pin the answer-path guard (t-f47e3ade, Swift).** A test that the announce
   wire prefix keeps an Admiral announce from counting as an owner answer.
5. **Live check (owner).** Answer one decision from a real phone and confirm
   the raising lane receives it (`announce --receipt` shows delivered).

## Out of scope

Free-text answers, editing a step's options from a phone, a streaming event
channel, and the Admiral-reply push (blocked until a reply event exists).
