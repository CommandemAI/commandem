package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/provider"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/spf13/cobra"
)

func cmdProvider(cmd *cobra.Command, args []string) int {
	if len(args) > 0 && strings.HasPrefix(args[0], "credential-") {
		return cmdCredentialRoutes(cmd, args)
	}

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
	if action == "export" {
		bundle, err := provider.Export(args[1:])
		if err != nil {
			return fail(err)
		}
		data, err := json.MarshalIndent(bundle, "", "  ")
		if err != nil {
			return fail(err)
		}
		data = append(data, '\n')
		output, _ := cmd.Flags().GetString("output")
		if output == "" || output == "-" {
			if _, err := os.Stdout.Write(data); err != nil {
				return fail(err)
			}
			return 0
		}
		if err := store.WriteAtomic(output, data, 0600); err != nil {
			return fail(err)
		}
		return emit("exported", map[string]any{"profiles": len(bundle.Profiles), "path": output})
	}
	if action == "import" {
		if len(args) != 2 {
			return fail(fmt.Errorf("usage: commandem provider import <bundle.json>"))
		}
		var reader io.Reader
		var closeFile *os.File
		if args[1] == "-" {
			reader = os.Stdin
		} else {
			f, err := os.Open(args[1])
			if err != nil {
				return fail(err)
			}
			closeFile = f
			reader = f
		}
		if closeFile != nil {
			defer closeFile.Close()
		}
		const maxBundleBytes = 1 << 20
		data, err := io.ReadAll(io.LimitReader(reader, maxBundleBytes+1))
		if err != nil {
			return fail(err)
		}
		if len(data) > maxBundleBytes {
			return fail(fmt.Errorf("provider bundle exceeds 1 MiB"))
		}
		var bundle provider.PortableBundle
		decoder := json.NewDecoder(strings.NewReader(string(data)))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&bundle); err != nil {
			return fail(fmt.Errorf("cannot decode provider bundle"))
		}
		var trailing any
		if err := decoder.Decode(&trailing); err != io.EOF {
			return fail(fmt.Errorf("cannot decode provider bundle"))
		}
		result, err := provider.Import(bundle)
		if err != nil {
			return fail(err)
		}
		return emit("import", result)
	}
	if len(args) != 2 {
		return fail(fmt.Errorf("usage: commandem provider add|rm|discover|test <name>; export [name...]; import <bundle.json>"))
	}
	name := args[1]
	switch action {
	case "add":
		family, _ := cmd.Flags().GetString("family")
		base, _ := cmd.Flags().GetString("url")
		ref, _ := cmd.Flags().GetString("credential-ref")
		model, _ := cmd.Flags().GetString("default-model")
		streaming, _ := cmd.Flags().GetBool("streaming")
		tools, _ := cmd.Flags().GetBool("tools")
		headers, _ := cmd.Flags().GetStringArray("header")
		p := provider.Profile{Name: name, Family: family, BaseURL: base, CredentialRef: ref, DefaultModel: model,
			Headers: map[string]string{}, Models: []string{}, Capabilities: provider.Capabilities{Streaming: streaming, Tools: tools}}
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
