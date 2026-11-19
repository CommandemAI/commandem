package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
)

// A fresh install used to fail every marketplace call with "no registry set".
// Unset means the official marketplace; the flag and env still override it.
func TestResolveRegistryURLDefaultsToOfficialMarketplace(t *testing.T) {
	mk := func() *cobra.Command {
		c := &cobra.Command{Use: "x"}
		c.Flags().String("registry", "", "")
		return c
	}
	t.Setenv("COMMANDEM_RECIPE_REGISTRY", "")
	if u, err := resolveRegistryURL(mk()); err != nil || u != "https://registry.commandem.app" {
		t.Fatalf("unset: got %q, %v; want the official marketplace", u, err)
	}
	t.Setenv("COMMANDEM_RECIPE_REGISTRY", "https://env.example/ ")
	if u, _ := resolveRegistryURL(mk()); u != "https://env.example" {
		t.Fatalf("env override: got %q", u)
	}
	c := mk()
	_ = c.Flags().Set("registry", "http://127.0.0.1:9/")
	if u, _ := resolveRegistryURL(c); u != "http://127.0.0.1:9" {
		t.Fatalf("flag override: got %q", u)
	}
}

// Installed apps call registry.commandem.app forever. The site moved to
// commandem.ai (2026-11-19); the registry did not. Neither the Go default nor
// the wire vocabulary may follow the site.
func TestRegistryDefaultStaysOnRegistryHost(t *testing.T) {
	const want = "https://registry.commandem.app"
	if defaultRegistryURL != want {
		t.Fatalf("defaultRegistryURL = %q; installed apps need %q", defaultRegistryURL, want)
	}
	raw, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		DefaultRegistryURL string `json:"default_registry_url"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	if v.DefaultRegistryURL != want {
		t.Fatalf("contract/vocab.json default_registry_url = %q; want %q", v.DefaultRegistryURL, want)
	}
}
