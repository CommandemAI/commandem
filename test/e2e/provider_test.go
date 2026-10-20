package e2e

import (
	"encoding/json"
	"testing"
)

func TestProviderVerb(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	run := func(args ...string) map[string]json.RawMessage {
		t.Helper()
		out, stderr, code := c.run(args...)
		if code != 0 {
			t.Fatalf("%v: exit %d: %s", args, code, stderr)
		}
		var v map[string]json.RawMessage
		if err := json.Unmarshal([]byte(out), &v); err != nil || v == nil {
			t.Fatalf("expected object: %q %v", out, err)
		}
		return v
	}
	run("provider", "add", "fixture", "--family", "openai-compatible", "--url", "http://localhost:1234/v1", "--credential-ref", "FIXTURE_API_KEY", "--header", "X-Project=fixture", "--default-model", "tiny", "--json")
	v := run("provider", "ls", "--json")
	var profiles []struct {
		Name    string            `json:"name"`
		Ref     string            `json:"credential_ref"`
		Model   string            `json:"default_model"`
		Headers map[string]string `json:"headers"`
	}
	if err := json.Unmarshal(v["profiles"], &profiles); err != nil {
		t.Fatal(err)
	}
	if len(profiles) != 1 || profiles[0].Name != "fixture" || profiles[0].Ref != "FIXTURE_API_KEY" || profiles[0].Model != "tiny" || profiles[0].Headers["X-Project"] != "fixture" {
		t.Fatalf("bad profiles: %+v", profiles)
	}
	run("provider", "rm", "fixture", "--json")
	v = run("provider", "ls", "--json")
	if string(v["profiles"]) != "[]" {
		t.Fatalf("not empty: %s", v["profiles"])
	}
	out, stderr, code := c.run("provider", "test", "missing", "--json")
	if code == 0 || out != "" || stderr == "" {
		t.Fatalf("error contract: %q %q %d", out, stderr, code)
	}
}
