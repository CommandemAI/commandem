package main

import (
	"github.com/CommandemAI/commandem/internal/llm"
	"testing"
)

func TestModelInfoRecoveredTierScope(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	const server = "http://configured.invalid/v1"
	if err := llm.SaveGrade(&llm.Grade{Server: server, Model: "graded:7b", Tier: "high", Score: 8, Total: 8}); err != nil {
		t.Fatal(err)
	}
	rows := modelInfo(server, []string{"graded:7b", "plain:3b", "current:32b"}, "current:32b", "low")
	if rows[0].Tier != "high" || rows[0].TierSource != "measured" || rows[0].Grade == nil || rows[0].IsDefault {
		t.Fatalf("graded=%+v", rows[0])
	}
	if rows[1].TierSource != "inferred" || rows[1].Grade != nil || rows[1].IsDefault {
		t.Fatalf("plain=%+v", rows[1])
	}
	if rows[2].Tier != "low" || rows[2].TierSource != "override" || !rows[2].IsDefault {
		t.Fatalf("current=%+v", rows[2])
	}
	alias := modelInfo(server, []string{"custom-alias"}, "", "")[0]
	if alias.ParamB != 0 || alias.Quant != "" || alias.EstWeightsGB != 0 {
		t.Fatalf("fabricated alias metadata=%+v", alias)
	}
}
