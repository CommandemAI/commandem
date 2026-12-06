package agentspec

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

var (
	helpOptionLine = regexp.MustCompile(`^ {1,8}(?:-[A-Za-z0-9], +)?(--[a-zA-Z][a-zA-Z0-9-]*)(?:[[:space:]=]|$)`)
	helpChoices    = regexp.MustCompile(`\[possible values: ([^\]]+)\]`)
	helpAliases    = regexp.MustCompile(`\[aliases: ([^\]]+)\]`)
)

func checkHelpOption(help string, want HelpOption) error {
	var description strings.Builder
	inOption := false
	for _, line := range strings.Split(help, "\n") {
		if match := helpOptionLine.FindStringSubmatch(line); match != nil {
			if inOption {
				break
			}
			inOption = match[1] == want.Flag
		}
		if inOption {
			description.WriteString(strings.TrimSpace(line))
			description.WriteByte(' ')
		}
	}
	if !inOption {
		return fmt.Errorf("missing exact option %s", want.Flag)
	}
	if want.Alias != "" && !slices.Contains(splitHelpList(helpAliases, description.String()), want.Alias) {
		return fmt.Errorf("%s does not advertise alias %s", want.Flag, want.Alias)
	}
	if want.Choices != nil {
		got := splitHelpList(helpChoices, description.String())
		wantChoices := slices.Clone(want.Choices)
		slices.Sort(got)
		slices.Sort(wantChoices)
		if !slices.Equal(got, wantChoices) {
			return fmt.Errorf("%s choices: got %v, want %v", want.Flag, got, wantChoices)
		}
	}
	return nil
}

func splitHelpList(pattern *regexp.Regexp, text string) []string {
	match := pattern.FindStringSubmatch(text)
	if match == nil {
		return nil
	}
	fields := strings.Split(match[1], ",")
	for i := range fields {
		fields[i] = strings.TrimSpace(fields[i])
	}
	return fields
}

func checkCapabilityEvidence(t *testing.T, provider ProviderCapabilities, output func(...string) string) {
	t.Helper()
	if got := strings.TrimSpace(output("--version")); got != provider.Version {
		t.Errorf("provider version: got %q, want %q", got, provider.Version)
	}
	for _, route := range provider.Help {
		help := output(route.Args...)
		routeName := provider.Binary + " " + strings.Join(route.Args, " ")
		if route.UsagePrefix != "" && !strings.Contains(help, "\nUsage: "+route.UsagePrefix) {
			t.Errorf("%s: missing usage prefix %q", routeName, route.UsagePrefix)
		}
		for _, name := range route.Commands {
			pattern := regexp.MustCompile(`(?m)^  ` + regexp.QuoteMeta(name) + ` +[^[:space:]]`)
			if !pattern.MatchString(help) {
				t.Errorf("%s: missing command %q", routeName, name)
			}
		}
		for _, option := range route.Options {
			if err := checkHelpOption(help, option); err != nil {
				t.Errorf("%s: %v", routeName, err)
			}
		}
	}
}

func TestCapabilityHelpFixture(t *testing.T) {
	fixtures := map[string]string{
		"--version":          "version.txt",
		"--help":             "root-help.txt",
		"agent --help":       "agent-help.txt",
		"agent stdio --help": "stdio-help.txt",
	}
	checkCapabilityEvidence(t, grokCapabilities(), func(args ...string) string {
		name, ok := fixtures[strings.Join(args, " ")]
		if !ok {
			t.Fatalf("no fixture for %v", args)
		}
		raw, err := os.ReadFile(filepath.Join("testdata", "grok", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	})
}

func TestCapabilityHelpDriftDetectsExactOptionsAndValues(t *testing.T) {
	mode := HelpOption{Flag: "--permission-mode", Choices: []string{"default", "bypassPermissions"}}
	for _, tt := range []struct {
		name string
		help string
	}{
		{"longer flag", "      --permission-mode-extra <MODE>\n          [possible values: default, bypassPermissions]"},
		{"wrong enum value", "      --permission-mode <MODE>\n          [possible values: default, bypassPermissionsElse]"},
		{"enum moved to different option", "      --permission-mode <MODE>\n          Sets permissions\n      --other\n          [possible values: default, bypassPermissions]"},
		{"added enum value", "      --permission-mode <MODE>\n          [possible values: default, bypassPermissions, plan]"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := checkHelpOption(tt.help, mode); err == nil {
				t.Fatal("drift went undetected")
			}
		})
	}
	if err := checkHelpOption("      --permission-mode <MODE>\n          [possible values: bypassPermissions, default]", mode); err != nil {
		t.Fatal(err)
	}
}

func TestCapabilityHelpKeepsFullAutoAndYOLOSeparate(t *testing.T) {
	modes := grokCapabilities().Modes
	full := slices.IndexFunc(modes, func(mode Capability) bool { return mode.ID == "bypassPermissions" })
	yolo := slices.IndexFunc(modes, func(mode Capability) bool { return mode.ID == "yolo" })
	if full == -1 || yolo == -1 {
		t.Fatal("Grok must record both Full auto and YOLO")
	}
	if modes[full].Status != CapabilitySupported || modes[yolo].Status != CapabilityUnsupported {
		t.Fatalf("Full auto and YOLO status changed: %s and %s", modes[full].Status, modes[yolo].Status)
	}
}

func TestInstalledGrokCapabilityHelp(t *testing.T) {
	path := os.Getenv("COMMANDEM_TEST_INSTALLED_GROK_HELP")
	if path == "" {
		t.Skip("set COMMANDEM_TEST_INSTALLED_GROK_HELP to an absolute Grok binary path")
	}
	if !filepath.IsAbs(path) {
		t.Fatal("COMMANDEM_TEST_INSTALLED_GROK_HELP must be an absolute path")
	}
	checkCapabilityEvidence(t, grokCapabilities(), func(args ...string) string {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, path, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("grok %v failed: %v", args, err)
		}
		return string(out)
	})
}
