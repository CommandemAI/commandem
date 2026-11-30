package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func cleanTempFixture(t *testing.T) (oldHome, newHome, midClone, newClone string) {
	t.Helper()
	root := t.TempDir()
	tmp := filepath.Join(root, "T")
	clones := filepath.Join(root, "X", "com.google.Chrome.code_sign_clone")
	for _, d := range []string{tmp, clones} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("COMMANDEM_TEMPCLEAN_ROOT", "") // this fixture drives the real TMPDIR/GOCACHE scan
	t.Setenv("TMPDIR", tmp+"/")
	t.Setenv("GOCACHE", filepath.Join(root, "empty-gocache"))
	mk := func(dir, name string, age time.Duration) string {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		when := time.Now().Add(-age)
		_ = os.Chtimes(p, when, when)
		return p
	}
	oldHome = mk(tmp, "commandem-cmd-test-home-1", 48*time.Hour)
	newHome = mk(tmp, "commandem-cmd-test-home-2", time.Minute)
	mk(tmp, "unrelated-app", 72*time.Hour)
	newClone = mk(clones, "newest", time.Minute)
	midClone = mk(clones, "stale", 48*time.Hour)
	return
}

func TestDoctorCleanTempIsDryRunUnlessApplied(t *testing.T) {
	oldHome, newHome, stale, newest := cleanTempFixture(t)

	code, out := execVerb(t, "doctor", "--clean-temp")
	if code != 0 || !strings.Contains(out, "dry run") || !strings.Contains(out, "--apply") {
		t.Fatalf("dry run must say so and name --apply (exit %d):\n%s", code, out)
	}
	for _, p := range []string{oldHome, stale} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("dry run deleted %s", p)
		}
	}

	code, out = execVerb(t, "doctor", "--clean-temp", "--apply", "--json")
	if code != 0 {
		t.Fatalf("apply exit %d:\n%s", code, out)
	}
	var got struct {
		CleanTemp struct {
			Applied bool     `json:"applied"`
			Items   []string `json:"items"`
		} `json:"clean_temp"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || !got.CleanTemp.Applied || len(got.CleanTemp.Items) != 2 {
		t.Fatalf("json shape %v: %s", err, out)
	}
	for _, gone := range []string{oldHome, stale} {
		if _, err := os.Stat(gone); err == nil {
			t.Errorf("%s should be removed", gone)
		}
	}
	for _, kept := range []string{newHome, newest} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("%s must stay (newer than a day, or the newest clone)", kept)
		}
	}
}
