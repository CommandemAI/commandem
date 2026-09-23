package main

import (
	"encoding/json"
	"testing"
)

func TestAccountPrivacyRoundTrip(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if code, out := execVerb(t, "account", "--agent", "codex", "add", "work"); code != 0 {
		t.Fatalf("account add: code=%d out=%s", code, out)
	}
	code, out := execVerb(t, "account", "--agent", "codex", "privacy", "work",
		"--product-family", "consumer", "--attestation", "unknown", "--json")
	if code != 0 {
		t.Fatalf("account privacy: code=%d out=%s", code, out)
	}
	var updated struct {
		Name          string `json:"name"`
		ProductFamily string `json:"product_family"`
		DataUse       struct {
			Status           string `json:"status"`
			RegistryRevision string `json:"registry_revision"`
			Reason           string `json:"reason"`
		} `json:"data_use"`
	}
	if err := json.Unmarshal([]byte(out), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Name != "work" || updated.ProductFamily != "consumer" ||
		updated.DataUse.Status == "" || updated.DataUse.RegistryRevision == "" || updated.DataUse.Reason == "" {
		t.Fatalf("privacy response = %#v", updated)
	}

	code, out = execVerb(t, "account", "--agent", "codex", "list", "--json")
	if code != 0 {
		t.Fatalf("account list: code=%d out=%s", code, out)
	}
	var listed struct {
		Accounts []struct {
			Name          string `json:"name"`
			ProductFamily string `json:"product_family"`
			DataUse       struct {
				Status string `json:"status"`
			} `json:"data_use"`
		} `json:"accounts"`
	}
	if err := json.Unmarshal([]byte(out), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Accounts) != 2 || listed.Accounts[1].Name != "work" ||
		listed.Accounts[1].ProductFamily != "consumer" || listed.Accounts[1].DataUse.Status == "" {
		t.Fatalf("account list = %#v", listed.Accounts)
	}
}

func TestAccountPrivacyRejectsProviderPolicyOverride(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	code, _ := execVerb(t, "account", "--agent", "gemini", "privacy", "default",
		"--product-family", "unpaid_api", "--attestation", "no_training")
	if code != 2 {
		t.Fatalf("unpaid Gemini no-training override code = %d, want 2", code)
	}
}
