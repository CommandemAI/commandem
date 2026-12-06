package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentaccount"
)

func fakeAntigravityModelCatalog(t *testing.T, stdout, stderr, exit string) {
	t.Helper()
	parent := os.TempDir()
	if runtime.GOOS == "darwin" {
		parent = "/private/var/tmp"
	}
	dir, err := os.MkdirTemp(parent, "cm-agy-fake-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	for name, text := range map[string]string{"catalog": stdout, "diagnostic": stderr} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const script = "#!/bin/sh\nif [ \"$#\" -ne 1 ] || [ \"$1\" != models ]; then exit 91; fi\n/bin/cat \"$CM_AGY_FAKE_STDERR\" >&2\n/bin/cat \"$CM_AGY_FAKE_STDOUT\"\nexit \"$CM_AGY_FAKE_EXIT\"\n"
	bin := filepath.Join(dir, "agy")
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_ANTIGRAVITY_BIN", bin)
	t.Setenv("CM_AGY_FAKE_STDOUT", filepath.Join(dir, "catalog"))
	t.Setenv("CM_AGY_FAKE_STDERR", filepath.Join(dir, "diagnostic"))
	t.Setenv("CM_AGY_FAKE_EXIT", exit)
	t.Setenv("HOME", dir)
}

func runAntigravityModelCatalog(t *testing.T, jsonOut bool) (int, string, string) {
	t.Helper()
	return runModelAgentWith(t, jsonOut, agentaccount.Profile{})
}

func runModelAgentWithAccount(t *testing.T, account agentaccount.Profile) (int, string, string) {
	t.Helper()
	return runModelAgentWith(t, true, account)
}

func runModelAgentWith(t *testing.T, jsonOut bool, account agentaccount.Profile) (int, string, string) {
	return runModelAgentNamed(t, "antigravity", jsonOut, account)
}

func runModelAgentNamed(t *testing.T, agent string, jsonOut bool, account agentaccount.Profile) (int, string, string) {
	t.Helper()
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	originalOut, originalErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = outW, errW
	defer func() { os.Stdout, os.Stderr = originalOut, originalErr }()
	outDone, errDone := make(chan []byte, 1), make(chan []byte, 1)
	go func() { data, _ := io.ReadAll(outR); _ = outR.Close(); outDone <- data }()
	go func() { data, _ := io.ReadAll(errR); _ = errR.Close(); errDone <- data }()
	code := cmdModelAgent(agent, jsonOut, account, false)
	_ = outW.Close()
	_ = errW.Close()
	return code, string(<-outDone), string(<-errDone)
}

func TestAntigravityModelCatalogSelectorsReachJSON(t *testing.T) {
	const catalog = "synthetic-model-high\tSynthetic Model (High)\nsynthetic-model-low\tSynthetic Model (Low)\n"
	fakeAntigravityModelCatalog(t, catalog, "", "0")
	code, out, stderr := runAntigravityModelCatalog(t, true)
	if code != 0 || stderr != "" {
		t.Fatalf("healthy vendor catalog refused: %d/%q", code, stderr)
	}
	var wire struct {
		Agent       string   `json:"agent"`
		CatalogText string   `json:"catalog_text"`
		Models      []string `json:"models"`
	}
	if err := json.Unmarshal([]byte(out), &wire); err != nil {
		t.Fatal(err)
	}
	if wire.Agent != "antigravity" || wire.CatalogText != "synthetic-model-high\tSynthetic Model (High)\nsynthetic-model-low\tSynthetic Model (Low)" {
		t.Fatal("existing catalog wire changed")
	}
	if len(wire.Models) != 2 || wire.Models[0] != "synthetic-model-high" || wire.Models[1] != "synthetic-model-low" {
		t.Errorf("ANTIGRAVITY_MODEL_SELECTORS_MISSING: got=%v", wire.Models)
	}
}

func TestAntigravityModelCatalogPlainCompatibility(t *testing.T) {
	const catalog = "synthetic-model\tSynthetic Model\n"
	fakeAntigravityModelCatalog(t, catalog, "", "0")
	code, out, stderr := runAntigravityModelCatalog(t, false)
	if code != 0 || out != catalog || stderr != "" {
		t.Fatalf("plain compatibility changed: code=%d out=%q stderr=%q", code, out, stderr)
	}
}

func TestAntigravityModelCatalogVendorFailureCleanStdout(t *testing.T) {
	fakeAntigravityModelCatalog(t, "", "synthetic sign-in required\n", "3")
	code, out, stderr := runAntigravityModelCatalog(t, true)
	if code != 1 || out != "" || stderr == "" {
		t.Fatalf("vendor failure contract: code=%d out=%q stderr=%q", code, out, stderr)
	}
}

func TestAntigravityModelFailureKeepsProviderDiagnosticsPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake agy")
	}
	for _, tc := range []struct {
		name, diagnostic, hint string
	}{
		{"sign-in", "sign-in required", "commandem account --agent antigravity login"},
		{"generic", "request rejected", "Check the Antigravity CLI setup and try again"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
			t.Setenv("COMMANDEM_NO_REDACT", "1")
			fakeAntigravityModelCatalog(t, "fixture-private-stdout\n", tc.diagnostic+" fixture-private-stderr\n", "3")
			code, out, stderr := runAntigravityModelCatalog(t, true)
			if code != 1 || out != "" {
				t.Fatal("failed model check must exit 1 with empty stdout")
			}
			if strings.Contains(stderr, "fixture-private-") || !strings.Contains(stderr, tc.hint) {
				t.Error("model failure exposed raw provider diagnostics or omitted its next step")
			}
		})
	}
}

func TestAntigravityModelCatalogMetadataAndSeparatedWarning(t *testing.T) {
	const catalog = "synthetic-high\tSynthetic Model (High)\nsynthetic-low\tSynthetic Model (Low)\n"
	fakeAntigravityModelCatalog(t, catalog, "synthetic provider warning\n", "0")
	code, out, stderr := runAntigravityModelCatalog(t, true)
	if code != 0 || !strings.Contains(stderr, "Antigravity reported a model catalog warning") || strings.Contains(stderr, "synthetic provider warning") {
		t.Fatalf("warning handling %d/%q", code, stderr)
	}
	var wire antigravityModelCatalog
	if err := json.Unmarshal([]byte(out), &wire); err != nil {
		t.Fatal(err)
	}
	if wire.CatalogStatus != "available" || len(wire.Models) != 2 || wire.ModelLabels["synthetic-high"] != "Synthetic Model (High)" || wire.CatalogText != strings.TrimSpace(catalog) {
		t.Fatalf("catalog metadata %+v", wire)
	}
	if strings.Contains(wire.CatalogText, "warning") {
		t.Fatal("stderr was parsed as catalog")
	}
}

func TestAntigravityModelCatalogUnrecognizedIsWholeCatalogFailure(t *testing.T) {
	for name, raw := range map[string]string{
		"space_table":    "synthetic-high Synthetic High\n",
		"header":         "ID\tModel\nsynthetic-high\tSynthetic High\n",
		"duplicate":      "synthetic-high\tSynthetic High\nsynthetic-high\tAnother Label\n",
		"blank_label":    "synthetic-high\t\n",
		"extra_tab":      "synthetic-high\tSynthetic\tHigh\n",
		"trailing_blank": "synthetic-high\tSynthetic High\n\n",
		"invalid_slug":   "../synthetic\tSynthetic Model\n",
		"label_control":  "synthetic-high\tSynthetic\x00High\n",
		"invalid_utf8":   "synthetic-high\tSynthetic\xffHigh\n",
	} {
		t.Run(name, func(t *testing.T) {
			fakeAntigravityModelCatalog(t, raw, "", "0")
			code, out, stderr := runAntigravityModelCatalog(t, true)
			var wire antigravityModelCatalog
			if code != 0 || stderr != "" || json.Unmarshal([]byte(out), &wire) != nil {
				t.Fatalf("unrecognized result %d/%q/%q", code, out, stderr)
			}
			if wire.CatalogStatus != "unrecognized" || wire.Models == nil || len(wire.Models) != 0 || wire.ModelLabels == nil || len(wire.ModelLabels) != 0 {
				t.Fatalf("partial or guessed selectors admitted: %+v", wire)
			}
		})
	}
}

func TestAntigravityModelCatalogEmptyIsExplicit(t *testing.T) {
	fakeAntigravityModelCatalog(t, "", "", "0")
	code, out, stderr := runAntigravityModelCatalog(t, true)
	var wire antigravityModelCatalog
	if code != 0 || stderr != "" || json.Unmarshal([]byte(out), &wire) != nil {
		t.Fatalf("empty result %d/%q/%q", code, out, stderr)
	}
	if wire.CatalogStatus != "empty" || wire.Models == nil || len(wire.Models) != 0 || wire.ModelLabels == nil || len(wire.ModelLabels) != 0 {
		t.Fatalf("empty catalog %+v", wire)
	}
}

func TestAntigravityModelCatalogOversizedHasCleanStdout(t *testing.T) {
	fakeAntigravityModelCatalog(t, strings.Repeat("x", antigravityCatalogMaxBytes+1), "", "0")
	code, out, stderr := runAntigravityModelCatalog(t, true)
	if code != 1 || out != "" || !strings.Contains(stderr, "128 KiB") {
		t.Fatalf("oversized catalog result %d/outlen%d/%q", code, len(out), stderr)
	}
}

func TestAntigravityModelCatalogBoundsAndCRLF(t *testing.T) {
	var rows []string
	for i := 0; i < antigravityCatalogMaxRows; i++ {
		rows = append(rows, fmt.Sprintf("synthetic-%d\tSynthetic %d", i, i))
	}
	if got := parseAntigravityModelCatalog(strings.Join(rows, "\n") + "\n"); got.CatalogStatus != "available" || len(got.Models) != antigravityCatalogMaxRows {
		t.Fatal("valid row bound refused")
	}
	rows = append(rows, "overflow\tOverflow")
	if got := parseAntigravityModelCatalog(strings.Join(rows, "\n")); got.CatalogStatus != "unrecognized" || len(got.Models) != 0 {
		t.Fatal("row overflow admitted partial selectors")
	}
	for _, tc := range []struct{ slug, label, status string }{
		{strings.Repeat("a", 128), strings.Repeat("L", 256), "available"},
		{strings.Repeat("a", 129), "Label", "unrecognized"},
		{"synthetic", strings.Repeat("L", 257), "unrecognized"},
	} {
		if got := parseAntigravityModelCatalog(tc.slug + "\t" + tc.label + "\n"); got.CatalogStatus != tc.status {
			t.Errorf("bound status %q want %q", got.CatalogStatus, tc.status)
		}
	}
	if got := parseAntigravityModelCatalog("synthetic-high\tSynthetic High\r\nsynthetic-low\tSynthetic Low\r\n"); got.CatalogStatus != "available" || len(got.Models) != 2 {
		t.Fatal("exact CRLF TSV refused")
	}
}

func TestAntigravityModelCatalogPlainUnknownFormatPreserved(t *testing.T) {
	const raw = "Future human-readable format: synthetic-model\n"
	fakeAntigravityModelCatalog(t, raw, "", "0")
	code, out, stderr := runAntigravityModelCatalog(t, false)
	if code != 0 || out != raw || stderr != "" {
		t.Fatalf("human catalog changed %d/%q/%q", code, out, stderr)
	}
}

func TestAntigravityModelCatalogVendorErrorOutputNotJSON(t *testing.T) {
	fakeAntigravityModelCatalog(t, "synthetic vendor stdout diagnostic\n", "synthetic vendor stderr diagnostic\n", "3")
	code, out, stderr := runAntigravityModelCatalog(t, true)
	const want = "Antigravity model check failed. Check the Antigravity CLI setup and try again.\n"
	if code != 1 || out != "" || stderr != want {
		t.Fatalf("vendor failure split %d/%q/%q", code, out, stderr)
	}
}

func TestAntigravityModelCatalogProjectsOneBaseWithExactEffortVariants(t *testing.T) {
	const catalog = "synthetic-model-high\tSynthetic Model (High)\nsynthetic-model-medium\tSynthetic Model (Medium)\nsynthetic-other\tSynthetic Other\n"
	fakeAntigravityModelCatalog(t, catalog, "", "0")
	code, out, stderr := runAntigravityModelCatalog(t, true)
	if code != 0 || stderr != "" {
		t.Fatalf("healthy vendor catalog refused: %d/%q", code, stderr)
	}
	var wire struct {
		ModelFamilies []struct {
			ID       string            `json:"id"`
			Label    string            `json:"label"`
			Variants map[string]string `json:"variants"`
		} `json:"model_families"`
	}
	if err := json.Unmarshal([]byte(out), &wire); err != nil {
		t.Fatal(err)
	}
	if len(wire.ModelFamilies) != 2 {
		t.Fatalf("want two distinct picker models, got %+v", wire.ModelFamilies)
	}
	first, second := wire.ModelFamilies[0], wire.ModelFamilies[1]
	if first.ID != "synthetic-model" || first.Label != "Synthetic Model" ||
		first.Variants["medium"] != "synthetic-model-medium" || first.Variants["high"] != "synthetic-model-high" || len(first.Variants) != 2 {
		t.Fatalf("want base model and exact effort variants, got %+v", first)
	}
	if second.ID != "synthetic-other" || second.Label != "Synthetic Other" || second.Variants[""] != "synthetic-other" || len(second.Variants) != 1 {
		t.Fatalf("want plain selector preserved, got %+v", second)
	}
}
