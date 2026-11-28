package imagecache

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func private(t *testing.T) {
	t.Helper()
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
}

func TestStoreDedupesByContentAndIs0600(t *testing.T) {
	private(t)
	dir := ScopeDir("proj")
	a, err := Store(dir, []byte("\x89PNG\r\n\x1a\nsame"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := Store(dir, []byte("\x89PNG\r\n\x1a\nsame"))
	if err != nil || a != b {
		t.Fatalf("same bytes must map to one path: %q %q %v", a, b, err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("want 1 file, got %d", len(entries))
	}
	if st, _ := os.Stat(a); st.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", st.Mode().Perm())
	}
	if !strings.HasPrefix(a, Root()) {
		t.Fatalf("%q not under cache root %q", a, Root())
	}
}

func TestSurvivesSourceDeletion(t *testing.T) {
	private(t)
	src := filepath.Join(t.TempDir(), "Screenshot.png")
	want := []byte("\x89PNG\r\n\x1a\nscreenshot-bytes")
	os.WriteFile(src, want, 0o600)
	cached, err := StoreFile(ScopeDir("p"), src)
	if err != nil {
		t.Fatal(err)
	}
	os.Remove(src)
	got, err := os.ReadFile(cached)
	if err != nil || string(got) != string(want) {
		t.Fatalf("cached copy unreadable after source delete: %v", err)
	}
}

func TestPruneEvictsOldestFirstThenByAge(t *testing.T) {
	private(t)
	dir := ScopeDir("p")
	now := time.Now()
	mk := func(name string, size int, age time.Duration) string {
		os.MkdirAll(dir, 0o700)
		p := filepath.Join(dir, name)
		os.WriteFile(p, make([]byte, size), 0o600)
		os.Chtimes(p, now.Add(-age), now.Add(-age))
		return p
	}
	ancient := mk("ancient.png", 10, 40*24*time.Hour)
	old := mk("old.png", 100, 3*time.Hour)
	mid := mk("mid.png", 100, 2*time.Hour)
	fresh := mk("fresh.png", 100, time.Hour)

	// Age cap alone removes only the ancient file.
	if n, _ := Prune(Root(), 1<<30, MaxAge, now); n != 1 {
		t.Fatalf("age prune removed %d", n)
	}
	if _, err := os.Stat(ancient); err == nil {
		t.Fatal("ancient file should be gone")
	}
	// Size cap 250: 300 total -> drop the single oldest (old), keep the rest.
	if n, _ := Prune(Root(), 250, MaxAge, now); n != 1 {
		t.Fatalf("size prune removed %d", n)
	}
	if _, err := os.Stat(old); err == nil {
		t.Fatal("oldest file should be evicted first")
	}
	for _, p := range []string{mid, fresh} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s should survive", p)
		}
	}
}

func TestReuseRefreshesMtimeSoActiveImagesAreNotOldest(t *testing.T) {
	private(t)
	dir := ScopeDir("p")
	p, _ := Store(dir, []byte("\x89PNG\r\n\x1a\nx"))
	old := time.Now().Add(-29 * 24 * time.Hour)
	os.Chtimes(p, old, old)
	Store(dir, []byte("\x89PNG\r\n\x1a\nx"))
	if st, _ := os.Stat(p); time.Since(st.ModTime()) > time.Minute {
		t.Fatal("reuse must refresh mtime")
	}
}

func TestScopeIsOneSafePathElementAndPurges(t *testing.T) {
	private(t)
	d := ScopeDir("../../etc/passwd")
	if filepath.Dir(d) != Root() {
		t.Fatalf("scope escaped the cache root: %q", d)
	}
	p, _ := Store(d, []byte("x"))
	if err := PurgeScope("../../etc/passwd"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err == nil {
		t.Fatal("purge should remove the scope")
	}
}
