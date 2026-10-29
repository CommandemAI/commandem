//go:build darwin || linux

package agents

import (
	"bytes"
	"io"
	"testing"
)

// Existing dispatch, grant and checked-writer fixtures; marker text supplies
// no authority. The exact origin still decides whether this override applies.
func TestPrivacyOverrideAutomaticEnvelopeCompositionAndOrigin(t *testing.T) {
	for _, origin := range []string{"owner", "automatic"} {
		t.Run(origin, func(t *testing.T) {
			opts, _ := runtimeOverrideFixture(t, "categories = [\"customer_data\"]\n", true)
			var notices bytes.Buffer
			opts.privacyOverrideStderr = io.Discard
			opts, _ = preparePrivacyOverrideOutput(opts, &notices)
			const prefix = "⟳ commandem automatic v1: operator_note\n\n"
			const seed = "synthetic carried context\n"
			const body = "Genuine synthetic instruction."
			holder := &reseedHolder{seed: seed}
			opts.privacyClaudeDispatch = &privacyClaudeDispatch{reseed: holder}
			pipe := &runtimePrivacyPipe{}
			events := runtimeDispatch(t, opts, [][]byte{runtimeQueued(t, origin, "envelope-message", prefix+body)}, pipe)
			if origin == "owner" {
				if pipe.writes != 1 || extractUserText(bytes.TrimSpace(pipe.Bytes())) != prefix+seed+body || holder.seed != "" || notices.Len() == 0 {
					t.Fatal("authorized dispatch did not preserve exact reason/seed/body with checked disclosure")
				}
			} else {
				if pipe.writes != 0 || holder.seed != seed || notices.Len() != 0 || len(events) == 0 || events[0].Privacy == nil {
					t.Fatal("reason marker incorrectly supplied owner authority to automatic input")
				}
			}
		})
	}
}
