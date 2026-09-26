# Model-capacity recovery

Mission: `m-1a90564b`

Status: implementation

## Trigger and evidence

Codex refused a turn with `Selected model is at capacity. Please try a
different model.` Commandem rendered the diagnostic as a generic red error and
offered only **Reconnect**, which starts the same model again.

The source boundary confirms the mechanism: `ChatCapacityError` recognizes
account quota and credit exhaustion, while the ordinary error row has no
provider/model recovery state. Temporary model saturation is distinct from an
account quota window, so it must not enter the quota hold or wait-for-reset
flow.

## Product contract

- Match only explicit provider model-capacity diagnostics. Conversational uses
  of “capacity” and account quota failures remain unchanged.
- Keep the provider diagnostic available as evidence, but present one concise
  state: **Model temporarily at capacity**.
- Offer every visible model except the saturated selection. Choosing one
  resumes the same conversation and retries the failed user prompt once.
- If the model catalog has no alternative, retain Reconnect and direct the user
  to the Model control; never invent a model id.
- A model-capacity refusal does not create a quota hold, reset timer, or claim
  that the Profile is exhausted.

## Verification

- Pin the exact observed Codex diagnostic and near-miss ordinary errors.
- Prove the chat stops its busy state without entering quota hold.
- Prove the retry transition retains one pending prompt and applies the chosen
  model through the existing resume/restart path.
- Render the recovery row in the deterministic snapshot harness and inspect it
  for clipping and clear action hierarchy.
