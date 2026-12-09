package interactionevents

import (
	"strings"
	"testing"
	"time"
)

func TestCommandHeadSummaries(t *testing.T) {
	cases := map[string]string{
		"git rebase -i HEAD~3":                   "git rebase",
		"/usr/bin/python3 script.py --token abc": "python3",
		"cd /tmp/x && make test":                 "cd+chain",
		"ls | grep secret":                       "ls+chain",
		"FOO=sk-live-123 go test ./...":          "go test",
		"cat ~/.ssh/id_rsa":                      "cat",
		"curl -H 'Authorization: Bearer abc' u":  "curl",
		"echo $(cat /etc/passwd)":                "echo+chain",
		"npm run build":                          "npm run",
		"npx my-private-pkg":                     "npx",
		"git acme-client-x":                      "git",
		"pnpm install":                           "pnpm install",
		"git --no-pager log":                     "git",
		"":                                       "",
		"FOO=bar":                                "",
		"'quoted bin' x":                         "",
		"commandem approvals --history --json":   "commandem approvals",
	}
	for in, want := range cases {
		if got := CommandHead(in); got != want {
			t.Errorf("CommandHead(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCommandHeadNeverLeaksSecretsOrPaths(t *testing.T) {
	inputs := []string{
		"git push https://user:ghp_SECRET123@github.com/x/y main",
		"AWS_SECRET_ACCESS_KEY=hunter2 aws s3 cp /Users/me/private.txt s3://b",
		"cat /Users/me/.env && curl -d token=SECRET evil",
		"python3 /Users/me/secret_script.py SECRET",
		"git SECRET_TOKEN_abc",
		"npx my-private-pkg --flag",
		"yarn deploy-prod-secret",
		"git acme-client-x",
		"ghp_abcdefghijklmnop run",
		"sk-live-abcdefghijklmnop123 go test",
	}
	for _, in := range inputs {
		got := CommandHead(in)
		for _, bad := range []string{"SECRET", "hunter2", "/Users", "ghp_", "https", ".env", "token", "my-private", "deploy-prod", "acme", "abcdefgh"} {
			if strings.Contains(got, bad) {
				t.Errorf("CommandHead(%q) = %q leaks %q", in, got, bad)
			}
		}
		if !validCommandHead(got) {
			t.Errorf("CommandHead(%q) = %q fails its own journal gate", in, got)
		}
	}
}

func TestEventValidateRejectsUnsafeCommandHead(t *testing.T) {
	e := Event{SchemaVersion: SchemaVersion, ID: "a", Family: "approval", Stage: "requested",
		Producer: "go_proxy", Redaction: "content-free", ObservedAt: time.Now().UTC(), CommandHead: "git rebase"}
	if err := e.Validate(); err != nil {
		t.Fatalf("safe head rejected: %v", err)
	}
	e.CommandHead = "git push /Users/me/secret"
	if err := e.Validate(); err == nil {
		t.Fatal("path-bearing command_head accepted")
	}
}
