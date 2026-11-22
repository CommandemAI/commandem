package acpmodelcache

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testCache(t *testing.T, now *time.Time) Cache {
	t.Helper()
	return Cache{Dir: filepath.Join(t.TempDir(), "acp_model_cache"), Now: func() time.Time { return *now }}
}

var k1 = Key{Agent: "copilot", Account: "", Version: "1.0.0"}

func entry() Entry {
	return Entry{Status: "available", Models: []string{"a", "b"}, ModelLabels: map[string]string{"a": "A"}, Current: "a"}
}

func TestRoundTripAndPermissions(t *testing.T) {
	now := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	c := testCache(t, &now)
	if _, ok := c.Read(k1); ok {
		t.Fatal("empty cache hit")
	}
	stamp, err := c.Write(k1, entry())
	if err != nil || stamp != "2026-11-22T10:00:00Z" {
		t.Fatalf("write: %q %v", stamp, err)
	}
	got, ok := c.Read(k1)
	if !ok || got.Models[1] != "b" || got.ModelLabels["a"] != "A" || got.Current != "a" || got.Schema != 1 {
		t.Fatalf("read: %+v %v", got, ok)
	}
	if st, _ := os.Stat(c.Path(k1)); st.Mode().Perm() != 0o600 {
		t.Fatalf("file mode %v", st.Mode())
	}
	if st, _ := os.Stat(c.Dir); st.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode %v", st.Mode())
	}
}

func TestTTLUsesTheInjectedClock(t *testing.T) {
	now := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	c := testCache(t, &now)
	if _, err := c.Write(k1, entry()); err != nil {
		t.Fatal(err)
	}
	now = now.Add(12*time.Hour - time.Second)
	if _, ok := c.Read(k1); !ok {
		t.Fatal("miss just inside the TTL")
	}
	now = now.Add(time.Second)
	if _, ok := c.Read(k1); ok {
		t.Fatal("hit at the TTL")
	}
	// A clock that moved backwards (entry in the future) is not trusted.
	now = now.Add(-13 * time.Hour)
	if _, ok := c.Read(k1); ok {
		t.Fatal("hit on a future-dated entry")
	}
}

func TestKeyPartsDoNotShareAnEntry(t *testing.T) {
	now := time.Now().UTC()
	c := testCache(t, &now)
	if _, err := c.Write(k1, entry()); err != nil {
		t.Fatal(err)
	}
	for _, k := range []Key{{"copilot", "work", "1.0.0"}, {"copilot", "", "1.0.1"}, {"opencode", "", "1.0.0"}} {
		if _, ok := c.Read(k); ok {
			t.Fatalf("key %+v read another key's entry", k)
		}
	}
	if c.Path(Key{"a", "bc", "d"}) == c.Path(Key{"ab", "c", "d"}) {
		t.Fatal("key parts collide")
	}
}

func TestUnknownVersionIsNeverCached(t *testing.T) {
	now := time.Now().UTC()
	c := testCache(t, &now)
	if _, err := c.Write(Key{Agent: "copilot"}, entry()); err == nil {
		t.Fatal("wrote under an unknown version")
	}
	if _, err := os.Stat(c.Dir); !os.IsNotExist(err) {
		t.Fatal("cache dir created for an unknown version")
	}
	if _, ok := c.Read(Key{Agent: "copilot"}); ok {
		t.Fatal("read under an unknown version")
	}
}

func TestCorruptFileIsQuarantinedAndReadAsMiss(t *testing.T) {
	now := time.Now().UTC()
	c := testCache(t, &now)
	if err := os.MkdirAll(c.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.Path(k1), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Read(k1); ok {
		t.Fatal("corrupt file hit")
	}
	if b, err := os.ReadFile(c.Path(k1) + ".corrupt"); err != nil || string(b) != "{not json" {
		t.Fatalf("quarantine: %q %v", b, err)
	}
	if _, err := os.Stat(c.Path(k1)); !os.IsNotExist(err) {
		t.Fatal("corrupt file left in place")
	}
	// A fresh write after quarantine works.
	if _, err := c.Write(k1, entry()); err != nil {
		t.Fatal(err)
	}
}

func TestNewerSchemaIsAMissAndNeverOverwritten(t *testing.T) {
	now := time.Now().UTC()
	c := testCache(t, &now)
	if err := os.MkdirAll(c.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	future := []byte(`{"schema": 2, "agent": "copilot", "version": "1.0.0", "fetched_at": "` + now.Format(time.RFC3339) + `", "status": "available", "models": ["x"], "new_field": true}`)
	if err := os.WriteFile(c.Path(k1), future, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Read(k1); ok {
		t.Fatal("read a newer-schema entry")
	}
	if _, err := c.Write(k1, entry()); err != ErrNewerSchema {
		t.Fatalf("write over newer schema: %v", err)
	}
	if b, _ := os.ReadFile(c.Path(k1)); string(b) != string(future) {
		t.Fatal("newer-schema file was modified")
	}
	if _, err := os.Stat(c.Path(k1) + ".corrupt"); !os.IsNotExist(err) {
		t.Fatal("newer-schema file was quarantined")
	}
}
