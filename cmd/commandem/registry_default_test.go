package main

import (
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
