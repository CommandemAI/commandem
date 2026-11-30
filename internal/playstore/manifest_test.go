package playstore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func seedSet(t *testing.T, root, set string, n, w, h int) {
	t.Helper()
	names := []string{"chat", "status", "approvals", "roadmap"}
	for i := 0; i < n; i++ {
		theme := "dark"
		if i >= 4 {
			theme = "light"
		}
		f := filepath.Join(root, set, strings.Join([]string{twoDigit(i + 1), names[i%4], theme}, "-")+".png")
		writePNG(t, f, w, h, false)
	}
}

func twoDigit(n int) string { return string([]byte{byte('0' + n/10), byte('0' + n%10)}) }

func TestBuildManifest(t *testing.T) {
	root := t.TempDir()
	seedSet(t, root, "phone", 8, 1080, 1920)
	seedSet(t, root, "tablet-7", 3, 1080, 1920) // violates the 4 minimum
	m, err := BuildManifest(root, Meta{AppVersion: "1.2.0", GitCommit: "abc123", Now: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Entries) != 11 || m.AppVersion != "1.2.0" || m.GitCommit != "abc123" {
		t.Fatalf("manifest: %+v", m)
	}
	e := m.Entries[0]
	if e.Set != "phone" || e.Screen != "chat" || e.Theme != "dark" || e.Ratio != "9:16" || e.Width != 1080 || e.Height != 1920 || e.Bytes == 0 || len(e.SHA256) != 64 || e.File != "phone/01-chat-dark.png" {
		t.Fatalf("entry: %+v", e)
	}
	if m.Entries[4].Theme != "light" {
		t.Fatalf("theme parse: %+v", m.Entries[4])
	}
	ok := map[string]bool{}
	for _, s := range m.Sets {
		ok[s.Set] = s.OK
	}
	if !ok["phone"] || ok["tablet-7"] || m.OK {
		t.Fatalf("set verdicts: %+v ok=%v", m.Sets, m.OK)
	}
	raw, _ := json.Marshal(m)
	for _, k := range []string{`"file"`, `"set"`, `"theme"`, `"screen"`, `"width"`, `"height"`, `"ratio"`, `"bytes"`, `"sha256"`, `"app_version"`, `"git_commit"`} {
		if !strings.Contains(string(raw), k) {
			t.Errorf("manifest json lacks %s", k)
		}
	}
	if _, err := BuildManifest(t.TempDir(), Meta{}); err == nil {
		t.Fatal("empty dir must error")
	}
}

func TestNewestManifest(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"2026-11-28", "2026-11-30", "receipts"} {
		os.MkdirAll(filepath.Join(root, d), 0o755)
	}
	os.WriteFile(filepath.Join(root, "2026-11-28", "manifest.json"), []byte(`{"git_commit":"old"}`), 0o644)
	os.WriteFile(filepath.Join(root, "2026-11-30", "manifest.json"), []byte(`{"git_commit":"new"}`), 0o644)
	p, m, err := NewestManifest(root)
	if err != nil || m.GitCommit != "new" || filepath.Base(filepath.Dir(p)) != "2026-11-30" {
		t.Fatalf("newest: %s %+v %v", p, m, err)
	}
	if _, _, err := NewestManifest(t.TempDir()); err == nil {
		t.Fatal("none must error")
	}
}
