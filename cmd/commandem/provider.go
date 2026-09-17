package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/provider"
	"github.com/spf13/cobra"
)

func cmdProvider(cmd *cobra.Command, args []string) int {
	fail := func(err error) int { fmt.Fprintf(os.Stderr, "commandem: %v\n", err); return 1 }
	jsonOut, _ := cmd.Flags().GetBool("json")
	emit := func(key string, value any) int {
		if jsonOut {
			if err := json.NewEncoder(os.Stdout).Encode(map[string]any{key: value}); err != nil {
				return fail(err)
			}
		} else {
			b, _ := json.MarshalIndent(value, "", "  ")
			fmt.Println(string(b))
		}
		return 0
	}
	if len(args) == 0 {
		args = []string{"ls"}
	}
	action := args[0]
	if action == "ls" {
		if len(args) != 1 {
			return fail(fmt.Errorf("usage: commandem provider ls"))
		}
		ps, err := provider.List()
		if err != nil {
			return fail(err)
		}
		return emit("profiles", ps)
	}
	if len(args) != 2 {
		return fail(fmt.Errorf("usage: commandem provider add|rm|discover|test <name>"))
	}
	name := args[1]
	switch action {
	case "add":
		family, _ := cmd.Flags().GetString("family")
		base, _ := cmd.Flags().GetString("url")
		ref, _ := cmd.Flags().GetString("credential-ref")
		model, _ := cmd.Flags().GetString("default-model")
		headers, _ := cmd.Flags().GetStringArray("header")
		p := provider.Profile{Name: name, Family: family, BaseURL: base, CredentialRef: ref, DefaultModel: model, Headers: map[string]string{}, Models: []string{}}
		for _, h := range headers {
			k, v, ok := strings.Cut(h, "=")
			if !ok {
				return fail(fmt.Errorf("--header requires k=v"))
			}
			p.Headers[k] = v
		}
		if err := provider.Save(p); err != nil {
			return fail(err)
		}
		return emit("profile", p)
	case "rm":
		if err := provider.Remove(name); err != nil {
			return fail(err)
		}
		return emit("removed", name)
	case "discover", "test":
		p, err := provider.Get(name)
		if err != nil {
			return fail(err)
		}
		if action == "discover" {
			p, err = provider.Discover(p)
			if err != nil {
				return fail(err)
			}
			if err = provider.Save(p); err != nil {
				return fail(err)
			}
			return emit("profile", p)
		}
		r := provider.Test(p)
		// Failed invocations preserve the CLI's clean-stdout error contract.
		if !r.OK {
			return fail(fmt.Errorf("provider test failed after %d ms: %s", r.LatencyMS, r.Error))
		}
		return emit("test", r)
	default:
		return fail(fmt.Errorf("unknown provider action %q", action))
	}
}
