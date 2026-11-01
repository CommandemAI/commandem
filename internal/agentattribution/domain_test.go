package agentattribution

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func domainObservation(raw string, version string) Observation {
	var l LocationID
	var token SnapshotToken
	l.nonce[0], token.nonce[0] = 1, 2
	return NewObservation(Claude, User, Installed, ParseVersion([]byte(version)), Snapshot{location: l, token: token, state: FilePresent, document: []byte(raw)})
}
func domainApplyRequest() ApplyRequest {
	return ApplyRequest{Agent: Claude, Scope: User, AgentExplicit: true, ScopeExplicit: true}
}
func TestDomainParseVersion(t *testing.T) {
	for _, raw := range []string{"2.1.281 (Claude Code)\n", "claude 2.1.281", "v2.1.281"} {
		got := ParseVersion([]byte(raw))
		if got.State != Known || got.Version != (Version{2, 1, 281}) || got.Support != SupportUnknown {
			t.Fatalf("valid version classification: %+v", got)
		}
	}
	for _, raw := range []string{"", "secret 2.1.281", "2.1.281\n3.0.0", strings.Repeat("9", 257), "99999999999999999999999.1.1"} {
		if got := ParseVersion([]byte(raw)); got.State != Unknown {
			t.Fatalf("invalid version accepted: %+v", got)
		}
	}
}
func TestDomainClaudeConfiguredStates(t *testing.T) {
	cases := []struct {
		name, raw  string
		commit, pr ConfiguredState
	}{
		{"defaults", `{}`, ConfigDefault, ConfigDefault},
		{"legacy", `{"includeCoAuthoredBy":false}`, ConfigDisabled, ConfigDisabled},
		{"empty", `{"attribution":{"commit":"","pr":""}}`, ConfigDisabled, ConfigDisabled},
		{"custom", `{"attribution":{"commit":"custom","pr":"custom"}}`, ConfigCustom, ConfigCustom},
		{"partial-modern-ignores-legacy", `{"includeCoAuthoredBy":false,"attribution":{"commit":""}}`, ConfigDisabled, ConfigDefault},
		{"nontext-modern-does-not-ignore-legacy", `{"includeCoAuthoredBy":false,"attribution":{"sessionUrl":true}}`, ConfigDisabled, ConfigDisabled},
		{"whole-false", `{"attribution":false}`, ConfigDisabled, ConfigDisabled},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			r, err := NewService().Observe(context.Background(), Request{Agents: []Agent{Claude}, Scope: User}, []Observation{domainObservation(tt.raw, "2.1.281")})
			if err != nil || len(r.Items) != 1 {
				t.Fatalf("observe err=%v report=%+v", err, r)
			}
			item := r.Items[0]
			if item.Commit.Configured != tt.commit || item.PR.Configured != tt.pr || item.Commit.Effective != EffectiveUnknown || item.PR.Effective != EffectiveUnknown {
				t.Fatalf("states: %+v", item)
			}
		})
	}
}
func TestDomainPlanSpanEditsAndNoop(t *testing.T) {
	raw := "{\n \"opaque\":90071992547409931234,\"attribution\":{\"sessionUrl\":false,\"commit\":\"custom\"}, \"end\": [1,2]\n}\n"
	plan, err := NewService().Plan(context.Background(), domainApplyRequest(), domainObservation(raw, "2.1.281"))
	if err != nil || plan.Disposition != WouldChange {
		t.Fatalf("plan err=%v disposition=%s", err, plan.Disposition)
	}
	want := strings.Replace(raw, `"commit":"custom"`, `"commit":"","pr":""`, 1)
	if !bytes.Equal(plan.plan.replacement, []byte(want)) {
		t.Fatalf("unexpected span edit\nwant %q\ngot %q", want, plan.plan.replacement)
	}
	if err := validatePlanReplacement([]byte(raw), plan.plan); err != nil {
		t.Fatalf("matching edit refused: %v", err)
	}
	for _, raw := range []string{`{"attribution":false}`, `{"includeCoAuthoredBy":false}`, "{\"attribution\":{\"commit\":\"\",\"pr\":\"\"}}\n"} {
		plan, err := NewService().Plan(context.Background(), domainApplyRequest(), domainObservation(raw, "2.1.281"))
		if err != nil || plan.Disposition != AlreadyDisabled || len(plan.ChangedKeys) != 0 || !bytes.Equal(plan.plan.replacement, []byte(raw)) {
			t.Fatalf("no-op changed raw: disposition=%s err=%v", plan.Disposition, err)
		}
	}
}
func TestDomainInsertMissingAttribution(t *testing.T) {
	for _, raw := range []string{`{}`, "{ \"n\":1 \n}", `{"attribution":{}}`, "{\"attribution\": {\"sessionUrl\":true \n}}"} {
		p, err := NewService().Plan(context.Background(), domainApplyRequest(), domainObservation(raw, "2.1.281"))
		if err != nil || p.Disposition != WouldChange {
			t.Fatalf("plan err=%v", err)
		}
		var got struct{ Attribution struct{ Commit, PR string } }
		if err := json.Unmarshal(p.plan.replacement, &got); err != nil {
			t.Fatalf("invalid output: %v", err)
		}
		if !bytes.Contains(p.plan.replacement, []byte(`"commit":""`)) || !bytes.Contains(p.plan.replacement, []byte(`"pr":""`)) {
			t.Fatal("missing requested leaves")
		}
	}
}
func TestDomainRefuseMalformedSettings(t *testing.T) {
	cases := []string{`[]`, `{"x":1,"x":2}`, `{"attribution":{"commit":1}}`, `{"attribution":null}`, `{"includeCoAuthoredBy":"false"}`, `{"a":{"x":1,"\u0078":2}}`, strings.Repeat("[", 65) + strings.Repeat("]", 65), `{"x":"` + strings.Repeat("x", int(MaxSettingsBytes)) + `"}`}
	for _, raw := range cases {
		if _, err := NewService().Plan(context.Background(), domainApplyRequest(), domainObservation(raw, "2.1.281")); err == nil {
			t.Fatal("malformed/bounded input admitted")
		}
	}
}
func TestDomainReportAllAgentOrder(t *testing.T) {
	r, err := NewService().Observe(context.Background(), Request{Scope: Effective}, nil)
	if err != nil || len(r.Items) != 6 {
		t.Fatalf("report err=%v count=%d", err, len(r.Items))
	}
	for i, a := range agentOrder {
		if r.Items[i].Agent != a || r.Items[i].Commit.Effective != EffectiveUnknown {
			t.Fatalf("order/state %d: %+v", i, r.Items[i])
		}
	}
}

func TestDomainEffectiveReportNeverAdmitsApply(t *testing.T) {
	r, err := NewService().Observe(context.Background(), Request{Agents: []Agent{Claude}, Scope: Effective}, []Observation{domainObservation("{}", "2.1.281")})
	if err != nil {
		t.Fatal(err)
	}
	if r.Items[0].ApplySupported {
		t.Fatal("effective report scope advertised write admission")
	}
}

func TestDomainInvalidUTF8Refused(t *testing.T) {
	raw := []byte{'{', '"', 'x', '"', ':', '"', 0xff, '"', '}'}
	_, err := NewService().Plan(context.Background(), domainApplyRequest(), domainObservation(string(raw), "2.1.281"))
	if err == nil {
		t.Fatal("invalid UTF-8 admitted as JSON settings")
	}
}

func TestDomainSettingsReadAdmission(t *testing.T) {
	cases := []struct {
		agent   Agent
		scope   Scope
		version string
		want    bool
	}{
		{Claude, User, "2.0.62", true},
		{Claude, Project, "2.1.281", true},
		{Claude, ProjectLocal, "3.0.0", true},
		{Claude, Effective, "2.1.281", false},
		{Claude, User, "2.0.61", false},
		{Claude, User, "2.1.281-beta", false},
		{Copilot, User, "0.0.411", false},
		{Copilot, User, "1.0.9", false},
		{Copilot, User, "1.0.10", true},
		{Copilot, Project, "1.0.10", false},
		{Copilot, ProjectLocal, "2.0.0", false},
		{Copilot, User, "", false},
		{Codex, User, "2.1.281", false},
		{Gemini, User, "2.1.281", false},
		{Aider, User, "2.1.281", false},
		{Grok, User, "2.1.281", false},
	}
	for _, tt := range cases {
		v := ParseVersion([]byte(tt.version))
		v.Support = Supported // Untrusted caller flag must not admit an old version.
		if got := SettingsReadSupported(tt.agent, tt.scope, v); got != tt.want {
			t.Fatalf("agent=%s scope=%s version=%q got=%v want=%v", tt.agent, tt.scope, tt.version, got, tt.want)
		}
	}
}
