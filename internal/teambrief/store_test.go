package teambrief

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func storeText(t *testing.T, objective string) string {
	t.Helper()
	text, err := Render(Brief{SchemaVersion: SchemaVersion, Objective: objective, Gates: []Gate{}, Comms: Comms{Channel: "announce", Format: "report.v1"}}, RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return text
}

func TestStoreSaveLoadRoundTripKeepsExactBytes(t *testing.T) {
	st := NewStore(filepath.Join(t.TempDir(), "team_briefs"))
	text := storeText(t, "ship it")
	id, err := st.Save(text, "proj", "w1", time.Unix(1000, 0))
	if err != nil {
		t.Fatal(err)
	}
	if want, ok := TextID(text); !ok || id != want {
		t.Fatalf("id %q want %q", id, want)
	}
	got, err := st.Load(id)
	if err != nil || got.Text != text || got.Project != "proj" || got.Worker != "w1" {
		t.Fatalf("load: %+v %v", got, err)
	}
	fi, _ := os.Stat(filepath.Join(st.dir, id+".json"))
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode().Perm())
	}
}

func TestStoreRefusesTextWithoutVerifyingID(t *testing.T) {
	st := NewStore(t.TempDir())
	text := storeText(t, "x")
	tampered := strings.Replace(text, "<objective>x", "<objective>y", 1)
	if _, err := st.Save(tampered, "", "", time.Now()); err == nil {
		t.Fatal("tampered text must be refused")
	}
	if _, err := st.Save("plain task", "", "", time.Now()); err == nil {
		t.Fatal("plain text must be refused")
	}
}

func TestStoreNewerSchemaNeverRewritten(t *testing.T) {
	dir := t.TempDir()
	st := NewStore(dir)
	text := storeText(t, "x")
	id, _ := TextID(text)
	future := `{"schema_version": 9, "id": "` + id + `", "text": "future", "extra": 1}`
	p := filepath.Join(dir, id+".json")
	if err := os.WriteFile(p, []byte(future), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Save(text, "", "", time.Now()); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("want ErrNewerSchema, got %v", err)
	}
	if b, _ := os.ReadFile(p); string(b) != future {
		t.Fatalf("newer file rewritten: %s", b)
	}
}

func TestStoreCorruptQuarantinedAndReadAsEmpty(t *testing.T) {
	dir := t.TempDir()
	st := NewStore(dir)
	text := storeText(t, "x")
	id, _ := TextID(text)
	p := filepath.Join(dir, id+".json")
	if err := os.WriteFile(p, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Load(id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if b, err := os.ReadFile(p + ".corrupt"); err != nil || string(b) != "{not json" {
		t.Fatalf("corrupt bytes not preserved: %v", err)
	}
	// Save over a corrupt file quarantines then writes.
	if err := os.WriteFile(p, []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Save(text, "", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if got, err := st.Load(id); err != nil || got.Text != text {
		t.Fatalf("after save: %v", err)
	}
}

func TestStoreListNewestFirstAndSkipsCorruptWithoutWriting(t *testing.T) {
	dir := t.TempDir()
	st := NewStore(dir)
	a, b := storeText(t, "a"), storeText(t, "b")
	ida, _ := st.Save(a, "", "", time.Unix(100, 0))
	idb, _ := st.Save(b, "", "", time.Unix(200, 0))
	bad := filepath.Join(dir, "tb-000000000000.json")
	_ = os.WriteFile(bad, []byte("x"), 0o600)
	got, skipped, err := st.List()
	if err != nil || skipped != 1 || len(got) != 2 || got[0].ID != idb || got[1].ID != ida {
		t.Fatalf("list: %+v skipped=%d err=%v", got, skipped, err)
	}
	if _, err := os.Stat(bad); err != nil {
		t.Fatal("List must not quarantine")
	}
}
