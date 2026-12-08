package e2e

import (
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// SDK Preview WHOLE-ENVELOPE goldens. Where sdk_preview_json_test.go pins key
// names only, these pin every key AND every value (or a documented placeholder
// for a volatile value) of the preview-stable --json envelopes, plus the full
// environment a plugin receives. A renamed, removed or retyped field fails; an
// additive new field fails too, so the change is explicit in review: update the
// fixture with the release note (go test ./test/e2e -run SDKPreview -update-sdk-fixtures).
//
// Volatile-value placeholders (same set in every fixture):
//
//	<SUPPORT>       the support dir under the private HOME (platform specific path)
//	<HOME>          the private test HOME (also its symlink-resolved form)
//	<TIME>          an RFC3339 timestamp
//	<BIN>           the commandem binary under test
//	<PATH>          the PATH handed to the plugin (a harness value)
var updateSDKFixtures = flag.Bool("update-sdk-fixtures", false, "rewrite the sdk_preview whole-envelope fixtures")

var rfc3339 = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})$`)

type sdkNormalizer struct{ roots [][2]string }

func newSDKNormalizer(home string) sdkNormalizer {
	var roots [][2]string
	homes := []string{home}
	if r, err := filepath.EvalSymlinks(home); err == nil && r != home {
		homes = append([]string{r}, homes...) // resolved form first
	}
	for _, h := range homes { // support dir first: it is the longer prefix
		roots = append(roots, [2]string{supportPath(h), "<SUPPORT>"})
	}
	for _, h := range homes {
		roots = append(roots, [2]string{h, "<HOME>"})
	}
	return sdkNormalizer{roots: roots}
}

func (n sdkNormalizer) str(s string) string {
	if rfc3339.MatchString(s) {
		return "<TIME>"
	}
	for _, r := range n.roots {
		s = strings.ReplaceAll(s, r[0], r[1])
	}
	return s
}

func (n sdkNormalizer) walk(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[n.str(k)] = n.walk(e) // map keys can be paths too
		}
		return out
	case []any:
		for i, e := range x {
			x[i] = n.walk(e)
		}
		return x
	case string:
		return n.str(x)
	}
	return v
}

func (n sdkNormalizer) envelope(t *testing.T, raw string) string {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, raw)
	}
	var buf strings.Builder
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false) // keep <TIME> style placeholders readable
	enc.SetIndent("", "  ")
	if err := enc.Encode(n.walk(v)); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func checkSDKFixture(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "sdk_preview", name)
	if *updateSDKFixtures {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("%s drifted (rename, removal, retype, additive field or value change).\ngot:\n%s\nwant:\n%s", name, got, want)
	}
}

func TestSDKPreviewJSONEnvelopeGoldens(t *testing.T) {
	c := newCLI(t)
	dir := c.gitRepo("demo")
	// Pin the branch name: the host's init.defaultBranch must not leak in.
	if out, err := exec.Command("git", "-C", dir, "branch", "-M", "main").CombinedOutput(); err != nil {
		t.Fatalf("git branch -M: %v\n%s", err, out)
	}
	n := newSDKNormalizer(c.home)
	for _, tc := range []struct {
		golden string
		args   []string
	}{
		{"status.envelope.json", []string{"status", "--json"}},
		{"projects.envelope.json", []string{"projects", "--json"}},
		{"queue.envelope.json", []string{"queue", "--json"}},
	} {
		out, stderr, code := c.run(tc.args...)
		if code != 0 {
			t.Fatalf("%v exited %d: %s", tc.args, code, stderr)
		}
		checkSDKFixture(t, tc.golden, n.envelope(t, out))
	}
}

// TestSDKPreviewPluginEnvGolden compares the entire environment of both
// dispatch paths with a literal contract. A managed fixture also proves that
// the allowlist keeps a declared variable and excludes an undeclared one.
func TestSDKPreviewPluginEnvGolden(t *testing.T) {
	if *updateSDKFixtures {
		t.Skip("plugin env fixture is hand-maintained")
	}
	for _, managed := range []bool{false, true} {
		name := "hand-dropped"
		if managed {
			name = "managed"
		}
		t.Run(name, func(t *testing.T) {
			c := newCLI(t)
			readBinaryInputs()
			const pathEnv = "/usr/bin:/bin"
			const script = "#!/bin/sh\nexec /usr/bin/env\n"
			dir := filepath.Join(c.home, ".config", "commandem", "plugins")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "commandem-envdump"), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			env := []string{"HOME=" + c.home, "PATH=" + pathEnv}
			if managed {
				root := supportPath(c.home)
				if err := os.MkdirAll(root, 0o700); err != nil {
					t.Fatal(err)
				}
				lock := fmt.Sprintf(`{"schema_version":1,"plugins":{"envdump":{"version":"1.0.0","sha256":"%x","capabilities":{"network":true,"env":["SDK_DECLARED_FIXTURE"]}}}}`, sha256.Sum256([]byte(script)))
				if err := os.WriteFile(filepath.Join(root, "plugins.lock.json"), []byte(lock), 0o600); err != nil {
					t.Fatal(err)
				}
				env = append(env, "SDK_DECLARED_FIXTURE=visible", "SDK_UNDECLARED_FIXTURE=hidden")
			}
			cmd := exec.Command(binPath, "envdump")
			cmd.Env = env
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("envdump plugin: %v", err)
			}
			checkSDKPluginEnv(t, newSDKNormalizer(c.home), string(out), pathEnv, managed)
		})
	}
}

func checkSDKPluginEnv(t *testing.T, n sdkNormalizer, output, pathEnv string, managed bool) {
	t.Helper()
	got := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		k, v, _ := strings.Cut(line, "=")
		switch k {
		case "PWD", "OLDPWD", "SHLVL", "_": // added by the shell/env
			continue
		case "COMMANDEM_BIN":
			gotBin, gotErr := filepath.EvalSymlinks(v)
			wantBin, wantErr := filepath.EvalSymlinks(binPath)
			if v == binPath || gotErr == nil && wantErr == nil && gotBin == wantBin {
				v = "<BIN>"
			}
		case "PATH":
			if v == pathEnv {
				v = "<PATH>"
			}
		}
		got[k] = n.str(v)
	}

	raw, err := os.ReadFile(filepath.Join("testdata", "sdk_preview", "plugin_env.golden"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || k == "" {
			t.Fatalf("invalid plugin environment fixture line %q", line)
		}
		want[k] = v
	}
	if managed {
		want["SDK_DECLARED_FIXTURE"] = "visible"
	}
	keys := func(m map[string]string) []string {
		var ks []string
		for k := range m {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		return ks
	}
	for _, k := range keys(want) {
		g, ok := got[k]
		if !ok {
			t.Errorf("plugin env lost %s (want %q)", k, want[k])
		} else if g != want[k] {
			t.Errorf("plugin env %s = %q, want %q", k, g, want[k])
		}
	}
	for _, k := range keys(got) {
		if _, ok := want[k]; !ok {
			t.Errorf("plugin env gained %s=%q: add it to plugin_env.golden with the release note", k, got[k])
		}
	}
}
