# Gemini Full access and owner command rules

Gemini's native Full launch uses `--yolo`. A watched ACP launch is unsuitable as the sole policy boundary. ACP sends a permission request only after the peer's native policy asks for one, so an existing native allow can skip the request. Switching to Commandem's current Gemini ACP launcher would also introduce macOS write confinement and an egress allowlist.

## Proposed delivery

Keep the native Full command and tool posture. For launches with owner command Deny or Ask rules, deliver one Commandem-owned Gemini `BeforeTool` hook through a private per-launch settings layer. Preserve vendor and user configuration and avoid writes to project or owner settings. Resolve the running Commandem binary to an absolute path when building the hook. Start the approval listener before spawning Gemini. The no-rules path retains its argv and environment shape.

Adapt the native `tool_name` and `tool_input` fields into the existing Bash permission request. Verify the final shell arguments, project, and launch identity at the hook boundary. Run the existing candidate-aware owner policy matcher. An owner Deny blocks without a card. A watched Ask emits the existing card and waits for its exact decision. An unwatched Ask blocks with the reason. A command outside those rules runs without a card or new floor restrictions. Do not persist a hook decision into Gemini's own policy.

## Failure handling and proof

Give the hook a launch-bound, read-only snapshot of the applicable owner Deny and Ask rules so it can make the same matching decision if the socket cannot be reached. Refuse a matching Deny or Ask with a plain reason, and allow an unmatched command. Give the bridge a shorter timeout than the vendor hook timeout so it can return structured denial before Gemini times it out. The vendor documents most nonzero hook exits as warnings that continue the tool, so a lost executable, disabled hook, settings rejection, or vendor timeout is a separate admission problem. Prove delivery before enabling the path.

Start with installed-version source and a local no-provider fixture. Demonstrate how Gemini loads the private settings layer and sends the native BeforeTool payload even for a natively allowed shell command. Verify that another hook cannot rewrite the command after approval without a fresh policy check. If the installed peer does not provide enforceable delivery or final-argument visibility, stop at the design and record the gap. Reads, searches, native internal tools and third-party MCP calls are outside the shell-command rule unless a verified native mapping exists. Record concrete uncovered classes in the contract table. Verify watched Ask and both replies, explicit Deny, ordinary Allow, socket loss for matching and unmatched commands, unchanged no-rules launch, and unattended Ask. Keep the outstanding Full-floor ruling separate.

## Installed-version review

**Decision:** Keep the hook unshipped on Gemini CLI 0.66.0. The approved design requires both delivery and a match against the actual command that will execute.

The installed entry point imports the scheduler implementation in `chunk-RZ3ZVTZB.js`. In that scheduler, `evaluateBeforeToolHook` passes the current parameters to the hook system, reads its combined result, and can then build a new invocation from the modified parameters. `executeHooks` collects outputs before this step. A check that reads only its own BeforeTool input therefore cannot certify the final shell arguments while preserving other hook behavior. The vendor also documents that ordinary hook failure can leave the tool running. A socket failure handled inside Commandem's hook is a separate case from the hook never executing.

These are source findings. No authenticated turn ran and no vendor settings changed. Hook delivery in a live Full turn remains unverified. The existing contract-table exception remains open. A future design needs a supported, mandatory decision point over the final shell invocation and a refusal when that decision point is unavailable.

[Gemini CLI Hooks reference](https://geminicli.com/docs/hooks/reference/)


## Policy-file verdict for Gemini CLI 0.66.0

The installed CLI accepts `--policy` in ACP and substitutes its path for the default user policy location. Admin, workspace and bundled policy still load. The native Full policy engine can return Allow for a known-safe command despite a higher-priority generic Ask. On a shell parse error it returns Allow for an unrestricted Ask and Deny for an argument-filtered Ask. Neither produces a request. Direct offline evaluation of the installed engine confirmed these outcomes and confirmed that explicit Plan denies cover the two built-in shell and write controls. This does not qualify Plan as read-only.

For watched Ask and Accept edits, the ACP tool handler sends `session/request_permission` only when the invocation returns confirmation details. Ordinary shell calls without a native allowance generally ask, but the engine also recognizes some commands as safe. A matching native Allow that survives Gemini's own safety checks skips confirmation. In Ask, the bundled write and replace rules normally request confirmation, but matching native Allows can decide them first. In Accept edits, the write and replace invocations can skip confirmation for ordinary edits even without a saved allow. In both modes an allowed call that never reaches Commandem can run without either owner rule being evaluated. On delivered shell requests that map to command actions, Commandem checks owner Deny before grants. An ungranted request can show a card, but Gemini does not use the ACP branch that pins an explicit owner Ask ahead of reusable grants. Delivered file edits use file grants and confinement; the shared command Deny/Ask lookup does not apply to the file path itself. The fake peer tests cover delivery and the ungranted case, not all native policy decisions.

Gemini runs local helper tools through its core scheduler. A native Allow can run there without a Commandem request, whether it originates in a default or a saved rule. The scheduler's own approval response path is separate from the top-level ACP request. A helper call that needs confirmation therefore has no equivalent Commandem card guarantee. The restriction here concerns Commandem's owner rules. Gemini's own safety checks and the existing ACP sandbox are separate boundaries.

Source checked in the installed 0.66.0 bundle: `gemini-22EOGL6O.js` (ACP `handleToolConfirmationRequest` and `runTool`), `chunk-RZ3ZVTZB.js` (`BaseToolInvocation.shouldConfirmExecute`, `PolicyEngine.applyShellHeuristics`, `PolicyEngine.checkShellCommand`, `LocalAgentExecutor`, and `scheduleAgentTools`), and the bundled `policies/write.toml`. No authenticated provider turns were run. The Access menu and handbook disclose the resulting limits in Ask, Accept edits and Full.
