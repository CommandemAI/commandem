//go:build !windows

package e2e

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSlotRunShowsLiveGoTestProgress(t *testing.T) {
	c := newCLI(t)
	fakeGo := filepath.Join(c.home, "go")
	script := `#!/bin/sh
test "$1 $2" = "test -json" || exit 2
shift 2
for pkg do
    printf '{"Action":"start","Package":"%s"}\n' "$pkg"
    printf '{"Action":"pass","Package":"%s","Test":"TestExample"}\n' "$pkg"
    read -r advance || exit 3
    printf '{"Action":"pass","Package":"%s"}\n' "$pkg"
done
`
	if err := os.WriteFile(fakeGo, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, "slot", "run", "--priority", "fast", "--label", "fake-suite",
		"--", fakeGo, "test", "-json", "example/a", "example/b", "example/c", "example/d", "example/e")
	cmd.Env = baseEnv(c.home)
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stdin.Close(); _ = cmd.Wait() }()
	lines := bufio.NewScanner(stdout)
	next := func(want string) {
		t.Helper()
		if !lines.Scan() || !strings.Contains(lines.Text(), want) {
			t.Fatalf("expected raw child output containing %q, got %q (%v)", want, lines.Text(), lines.Err())
		}
	}
	for index, suffix := range []string{"a", "b", "c", "d", "e"} {
		pkg := "example/" + suffix
		next(`"Action":"start","Package":"` + pkg)
		next(`"Test":"TestExample"`)
		deadline := time.Now().Add(4 * time.Second)
		for {
			out, stderr, code := c.run("slot", "status", "--json")
			var status struct {
				Jobs []struct {
					State    string
					Progress *struct {
						Done    *int    `json:"progress_done"`
						Total   int     `json:"progress_total"`
						Current string  `json:"progress_current"`
						Kind    string  `json:"progress_kind"`
						Elapsed float64 `json:"elapsed_s"`
					}
				}
			}
			if err := json.Unmarshal([]byte(out), &status); code != 0 || err != nil || len(status.Jobs) != 1 {
				t.Fatalf("slot status --json exit %d: %s %s (%v)", code, out, stderr, err)
			}
			job := status.Jobs[0]
			if p := job.Progress; job.State == "running" && p != nil && p.Done != nil && *p.Done == index &&
				p.Total == 5 && p.Current == pkg && p.Kind == "go-test" && p.Elapsed > 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("expected running progress %d/5 at %s: %s", index, pkg, out)
			}
			time.Sleep(100 * time.Millisecond)
		}
		out, stderr, code := c.run("slot", "status")
		if want := fmt.Sprintf("go test %d/5 · pkg %s", index, pkg); code != 0 || !strings.Contains(out, want) {
			t.Fatalf("slot status exit %d, want %q: %s %s", code, want, out, stderr)
		}
		if _, err := fmt.Fprintln(stdin, "advance"); err != nil {
			t.Fatal(err)
		}
		next(`"Action":"pass","Package":"` + pkg)
	}
	if lines.Scan() || lines.Err() != nil {
		t.Fatalf("unexpected trailing stdout %q (%v)", lines.Text(), lines.Err())
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	out, stderr, code := c.run("slot", "status")
	if code != 0 || !strings.Contains(out, "done  fake-suite  exit 0 · go test 5/5") {
		t.Fatalf("expected persisted final progress: exit %d, %s %s", code, out, stderr)
	}
}
