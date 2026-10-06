# Deterministic honeypot source-isolation guard

## Trigger and evidence

The Mission 668 full Go gate failed in the unchanged
`TestHoneypotInputsNeverEnterTheRepo`: a randomized expected sum of 2 matched
the generated parser's `!= 2` syntax. The production generator interpolates
the package, environment key, function and witness path, not its input pairs
or expected answers. A numeric substring collision is not proof of leakage.

## Bounded change and acceptance

Keep production randomness, execution witnesses and forgery checks unchanged.
Replace the ambiguous test assertion with an actual source-isolation check:
changing only hidden pairs must change the runtime inputs and expected answers
but must leave generated source byte-identical. Preserve the environment-key
delivery check. Exercise sums of 2 and 0, negatives, conspicuous large values
and the ordinary randomized fixture.

Before the repair, force a sum of 2 through the original assertion and retain
its deterministic RED alongside healthy controls. After the repair, privately
plant actual input and answer leaks through the real source generator; both
must make the revised guard RED. Unchanged source must restore GREEN. Compiler
failures are instrument failures, not privacy detection.

Run the full verifyguard package normally and with the race detector, review
the exact test-only diff, and enforce normal commit/land hooks. The final
integrated full Go suite and platform builds remain a separately recorded
acceptance task. No production honeypot, research fixture, study result,
provider, installed tool or owner settings change is authorized by this unit.
