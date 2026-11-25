# Privacy


Commandem is honest about this because the whole product is a trust argument.

**What Commandem itself does:** nothing sneaky. No account is required, and
there is no telemetry, no analytics, and no hosted backend or relay by default.
Commandem is a single binary on your
machine. Your registry, chat transcripts, cross-project memory, and agent state
live on **your disk** (`~/Library/Application Support/commandem/`) and are never
sent anywhere by us. We do not proxy, intercept, or store your code.

**What Commandem itself contacts:**

- **Update check (packaged app):** automatic checks start only after you agree
  when the app asks; "Check for Updates" works any time.
- **`commandem version --check`:** asks GitHub for the list of release tags,
  only when you run it.
- **Marketplace:** the registry at `registry.commandem.app` is contacted when you
  open Discover, search or install. Set your own registry URL to change that.

**What does leave your machine:** whatever you send to a model. Frontier models
run in the provider's cloud, that is unavoidable, and we will not pretend
otherwise. Commandem talks to the provider you configured (Anthropic, OpenAI,
Google, or a local server) **directly, with your own credentials**, under *their*
terms. There is no Commandem middleman, but there is still a provider.

**Check the data-use setting on consumer Claude accounts.** Anthropic's current
[consumer policy](https://privacy.claude.com/en/articles/10023580-is-my-data-used-for-model-training)
says chats and coding sessions from Free/Pro/**Max** accounts, including Claude
Code, may be used to improve Claude when you choose to allow it, when a
conversation is flagged for safety review, or when you otherwise explicitly
opt in. Commandem cannot read the account-level Model Improvement setting, so it
reports this posture as **unknown** until you confirm it. If improvement is
enabled, Anthropic says eligible data may be retained in de-identified form for
up to **5 years** in model-training pipelines.

- `CLAUDE_CODE_OAUTH_TOKEN` (a Pro/Max **subscription**, what `commandem node`
  and Claude Code use) = **consumer terms** -> posture **unknown** because
  Commandem cannot inspect your Model Improvement setting.
- `ANTHROPIC_API_KEY` (**API/commercial** terms) = **not** used for training by
  default, subject to explicit feedback or opt-in exceptions.

**If you care, do one of these:**
1. Check Model Improvement at
   [claude.ai/settings/data-privacy-controls](https://claude.ai/settings/data-privacy-controls), or
2. Use an `ANTHROPIC_API_KEY` (commercial terms) instead of a subscription token -
   you pay per token instead of using your plan's quota, or
3. Route trivial work to the on-device/`local` providers (see `commandem route`),
   which never leave the machine at all.

Commandem cannot verify or change that provider-owned setting. It can name the
unknown, link you to the control, and avoid claiming an unread account setting
is either on or off.
