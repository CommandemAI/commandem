package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentdef"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/spf13/cobra"
)

func TestAgentOutcomeGateDraftUsesRenderer(t *testing.T) {
	d := agentdef.New("Exact Bot")
	d.Properties.Outcome = &agentdef.Outcome{Goal: "exact chosen goal", Gate: ".commandem/gates/a\nreadiness=PASS.json"}
	before, _ := json.Marshal(d)
	got, err := renderAgentOutcomeGateDraft(d, "P")
	raw, path, renderErr := agentdef.RenderOutcomeGate(d, "P")
	after, _ := json.Marshal(d)
	if err != nil || renderErr != nil || !bytes.Equal(raw, got.Draft) || got.Path != path || !bytes.Equal(before, after) {
		t.Fatal("not the unchanged real renderer", err, renderErr, got)
	}
	c, err := gatecontract.DecodeContract(got.Draft)
	if err != nil || c.Provenance.Reviewed || c.Provenance.Source != gatecontract.ProvenanceModelSuggested || c.Preflight != nil || c.Claims[0].Checks[0].Kind != gatecontract.CheckManualReview {
		t.Fatal("trust promoted", err, c)
	}
}

func TestAgentOutcomeGateDraftFutureVersionRefuses(t *testing.T) {
	d := agentdef.New("Future Bot")
	d.Version = agentdef.CurrentVersion + 1
	d.Properties.Outcome = &agentdef.Outcome{Goal: "future goal"}
	got, err := renderAgentOutcomeGateDraft(d, "P")
	if err == nil || !strings.Contains(err.Error(), "exceeds") || len(got.Draft) != 0 {
		t.Fatal("future policy interpreted", got, err)
	}
}

func TestAgentOutcomeGateFlagPresenceAdmission(t *testing.T) {
	for _, flag := range []string{"deploy", "execute", "apply", "force", "yaml", "output", "compile", "import", "rename", "templates"} {
		t.Run(flag, func(t *testing.T) {
			c := &cobra.Command{}
			var out, errout bytes.Buffer
			c.SetOut(&out)
			c.SetErr(&errout)
			c.Flags().String("export", "", "")
			c.Flags().String("to", "", "")
			c.Flags().Bool("json", false, "")
			// An empty explicitly-present unsupported flag must refuse before a
			// missing project or source can be resolved. No fixture registry needed.
			c.Flags().String(flag, "", "")
			_ = c.Flags().Set("export", "anything")
			_ = c.Flags().Set("to", "outcome-gate")
			_ = c.Flags().Set(flag, "")
			if code := cmdAgentsOutcomeGateExport(c, []string{"unregistered-no-lookup"}); code != 2 || out.Len() != 0 || !strings.Contains(errout.String(), "does not support --"+flag) {
				t.Fatal("presence guard missing", code, out.String(), errout.String())
			}
		})
	}
}
