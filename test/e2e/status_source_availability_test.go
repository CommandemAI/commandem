//go:build darwin || linux

package e2e

// Actual status --json, with the normal already-built e2e CLI and no network.
import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestStatusJSONInterruptedAggregateReportsPolarisSource(t *testing.T) {
	root := t.TempDir()
	home, support, tools := filepath.Join(root, "home"), filepath.Join(root, "support"), filepath.Join(root, "bin")
	for _, dir := range []string{home, support, tools} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	marker := filepath.Join(root, "git-invoked")
	env := []string{"HOME=" + home, "CFFIXED_USER_HOME=" + home, "COMMANDEM_HOME=" + support, "POLARIS_HOME=" + support,
		"COMMANDEM_SUPPORT_DIR=" + support, "POLARIS_SUPPORT_DIR=" + support, "PATH=" + tools + ":/usr/bin:/bin",
		"COMMANDEM_NO_DOTENV=1", "COMMANDEM_NO_WEEK_BG=1", "COMMANDEM_GH_NO_CACHE=1", "COMMANDEM_WORKSPACE=", "COMMANDEM_TEMP_ATTENTION=1",
		"COMMANDEM_SNAPSHOT_TIMEOUT=50ms", "SOURCE_AVAILABILITY_GIT_MARK=" + marker, "GIT_CONFIG_NOSYSTEM=1"}
	// The interrupted call needs a deadline short enough to cut off the slow git; the
	// recovered call must not share it, or a loaded machine (a healthy git that takes
	// longer than 50ms) turns the healthy source into a fanout_deadline failure. Each
	// call gets the deadline its own assertion needs, well inside the 5s process bound.
	// Condition-based, not clock-based: the deadline clock starts when the fan-out
	// starts, but the CLI only reaches the slow git after process start and earlier
	// sources. At a 50ms deadline on a loaded host the fan-out is cut off before git
	// is ever exec'd, so the marker never appears. The deadline is therefore
	// roomier than a loaded exec, the fake git outlasts it, and the call is retried
	// until the fake git's own marker proves the slow source started.
	deadline := "500ms"
	run := func(args ...string) (int, []byte, []byte) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binPath, args...)
		cmd.Env = append(append([]string{}, env...), "COMMANDEM_SNAPSHOT_TIMEOUT="+deadline)
		cmd.WaitDelay = time.Second
		var out, errOut bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &errOut
		err := cmd.Run()
		if ctx.Err() != nil {
			t.Fatalf("INSTRUMENT_INVALID: actual CLI exceeded finite bound: %s", errOut.Bytes())
		}
		code := 0
		if err != nil {
			if exited, ok := err.(*exec.ExitError); ok {
				code = exited.ExitCode()
			} else {
				t.Fatal(err)
			}
		}
		return code, out.Bytes(), errOut.Bytes()
	}
	project := filepath.Join(home, "owned-project")
	if err := os.Mkdir(project, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "commandem.toml"), []byte(`name = "owned-project"`), 0600); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := run("add", project, "--json"); code != 0 {
		t.Fatalf("INSTRUMENT_INVALID: actual add failed: %s %s", out, errOut)
	}
	if err := os.Mkdir(filepath.Join(project, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	git := filepath.Join(tools, "git")
	if err := os.WriteFile(git, []byte("#!/bin/sh\nprintf invoked > \"$SOURCE_AVAILABILITY_GIT_MARK\"\nexec /bin/sleep 3\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tools, "gh"), []byte("#!/bin/sh\nif [ \"$1\" = api ]; then printf fixture-user; else printf '[]'; fi\n"), 0700); err != nil {
		t.Fatal(err)
	}
	// Actual add may warm unrelated snapshot state; invalidate only this owned
	// support cache so source delivery cannot pass through a fresh-cache shortcut.
	if err := os.Remove(filepath.Join(support, "snapshot-cache.json")); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var code int
	var out, errOut []byte
	delivered := false
	for attempt := 0; attempt < 6 && !delivered; attempt++ {
		os.Remove(marker)
		code, out, errOut = run("status", "--json")
		if code != 0 {
			t.Fatalf("INSTRUMENT_INVALID: actual status failed before JSON: code=%d stderr=%s", code, errOut)
		}
		_, err := os.Stat(marker)
		delivered = err == nil
	}
	if !delivered {
		t.Fatal("INSTRUMENT_INVALID: real slow-git source not delivered")
	}
	var value map[string]json.RawMessage
	if err := json.Unmarshal(out, &value); err != nil {
		t.Fatalf("INSTRUMENT_INVALID: actual stdout is not JSON: %v", err)
	}
	var meta map[string]string
	if err := json.Unmarshal(value["source_availability"], &meta); err != nil {
		t.Errorf("SOURCE_AVAILABILITY_MISSING: actual interrupted status lacks typed metadata: %s", out)
	}
	for key, want := range map[string]string{"source": "polaris", "state": "incomplete", "reason": "fanout_deadline"} {
		if meta[key] != want {
			t.Errorf("source_availability.%s=%q want %q", key, meta[key], want)
		}
	}
	var sources map[string]json.RawMessage
	if err := json.Unmarshal(value["sources"], &sources); err != nil || len(sources["polaris"]) == 0 {
		t.Fatal("frozen sources.polaris shape was lost")
	}
	// Real healthy opposite: the first interrupted result must not have warmed
	// the cache, so this recovered source is actually fetched on the next call.
	if err := os.WriteFile(git, []byte("#!/bin/sh\n/bin/sleep 0.3\nprintf '# branch.head main\\n# branch.oid (initial)\\n'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	deadline = "3s" // not wall-clock sensitive: the healthy fixture answers in ~0.3s even under load
	code, out, errOut = run("status", "--json")
	if code != 0 {
		t.Fatalf("healthy status recovery failed: %s", errOut)
	}
	value = nil
	if err := json.Unmarshal(out, &value); err != nil {
		t.Fatal(err)
	}
	if raw, ok := value["source_availability"]; ok && len(raw) > 0 && string(raw) != "null" {
		t.Errorf("healthy source fabricated an observed failure: %s", raw)
	}
}
