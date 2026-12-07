package chatmodel

import (
	"strings"
	"testing"
)

func TestClaudeStartDropsForeignModel(t *testing.T) {
	loaded := Catalog{Loaded: true, IDs: []string{"opus", "sonnet", "haiku", "fable", "claude-sonnet-5-5", "mythos"}}
	missing := Catalog{}
	laundered := Catalog{Loaded: true, IDs: []string{"gemini-4-neon-low"}}

	cases := []struct {
		name, agent, requested string
		catalog                Catalog
		want                   string
		rejected               bool
	}{
		{name: "foreign gemini on claude", agent: "claude", requested: "gemini-4-neon-low", catalog: loaded, want: "", rejected: true},
		{name: "foreign gemini without catalog", agent: "claude", requested: "gemini-4-neon-low", catalog: missing, want: "", rejected: true},
		{name: "catalog cannot launder gemini", agent: "claude", requested: "gemini-4-neon-low", catalog: laundered, want: "", rejected: true},
		{name: "opus kept", agent: "claude", requested: "opus", catalog: missing, want: "opus", rejected: false},
		{name: "sonnet kept", agent: "claude", requested: "sonnet", catalog: missing, want: "sonnet", rejected: false},
		{name: "haiku kept", agent: "claude", requested: "haiku", catalog: missing, want: "haiku", rejected: false},
		{name: "fable kept", agent: "claude", requested: "fable", catalog: missing, want: "fable", rejected: false},
		{name: "best kept", agent: "claude", requested: "best", catalog: missing, want: "best", rejected: false},
		{name: "opusplan kept", agent: "claude", requested: "opusplan", catalog: missing, want: "opusplan", rejected: false},
		{name: "one million alias kept", agent: "claude", requested: "sonnet[1m]", catalog: missing, want: "sonnet[1m]", rejected: false},
		{name: "exact claude id kept", agent: "claude", requested: "claude-sonnet-5-5", catalog: missing, want: "claude-sonnet-5-5", rejected: false},
		{name: "empty kept", agent: "claude", requested: "", catalog: loaded, want: "", rejected: false},
		{name: "default kept", agent: "claude", requested: "default", catalog: loaded, want: "default", rejected: false},
		{name: "catalog alias kept", agent: "claude", requested: "mythos", catalog: loaded, want: "mythos", rejected: false},
		{name: "unknown dropped when catalog loaded", agent: "claude", requested: "not-a-model", catalog: loaded, want: "", rejected: true},
		{name: "gpt dropped for claude", agent: "claude", requested: "gpt-5.4", catalog: missing, want: "", rejected: true},
		{name: "grok dropped for claude", agent: "claude", requested: "grok-4", catalog: missing, want: "", rejected: true},
		{name: "codex id dropped for claude", agent: "claude", requested: "codex-mini", catalog: missing, want: "", rejected: true},
		{name: "empty agent is claude", agent: "", requested: "gemini-4-neon-low", catalog: missing, want: "", rejected: true},
		{name: "codex keeps gpt", agent: "codex", requested: "gpt-5.4", catalog: missing, want: "gpt-5.4", rejected: false},
		{name: "gemini agent keeps its model", agent: "gemini", requested: "gemini-4-neon-low", catalog: missing, want: "gemini-4-neon-low", rejected: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, notice := StartModel(tc.agent, tc.requested, tc.catalog)
			if got != tc.want {
				t.Fatalf("model = %q, want %q (notice %q)", got, tc.want, notice)
			}
			if !tc.rejected {
				if notice != "" {
					t.Fatalf("notice = %q, want empty", notice)
				}
				return
			}
			wantNotice := `commandem: model "` + tc.requested + `" is not a Claude model; the Claude default is used.`
			if notice != wantNotice {
				t.Fatalf("notice = %q, want %q", notice, wantNotice)
			}
			if strings.Contains(notice, "\n") || strings.ContainsRune(notice, '\u2014') || strings.ContainsRune(notice, '\u2013') {
				t.Fatalf("notice must be one line and must not use an em dash: %q", notice)
			}
		})
	}
}
