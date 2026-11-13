package runcapture

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestZZMeasureCaptureOnThisRepo(t *testing.T) {
	if os.Getenv("BENCH_CLONE") == "" {
		t.Skip()
	}
	need(t)
	repo, tree := os.Getenv("BENCH_CLONE"), os.Getenv("BENCH_TREE")
	base, _ := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output()
	a, _ := AnchorOf(repo + "/.git")
	in := Input{TreeDir: tree, Base: strings.TrimSpace(string(base)), Branch: "polaris/bench/work", Primary: a, ScratchRoot: t.TempDir(), KeepHistory: true}
	for i := 0; i < 3; i++ {
		_ = os.WriteFile(tree+"/zz-new.txt", []byte("changed "+time.Now().String()+"\n"), 0o644)
		start := time.Now()
		res, err := Capture(context.Background(), in)
		t.Logf("run %d: %v changed=%v err=%v", i, time.Since(start), res.Changed, err)
	}
}
