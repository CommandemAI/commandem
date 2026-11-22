package chatcopy

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func mustAppend(t *testing.T, sup, agent, sid string, e ...Entry) {
	t.Helper()
	if err := Append(sup, agent, sid, e...); err != nil {
		t.Fatalf("Append: %v", err)
	}
}

func TestEligibleSkipList(t *testing.T) {
	for _, a := range []string{"claude", "codex", "gemini", "antigravity", "local", "Claude", " codex "} {
		if Eligible(a) {
			t.Errorf("Eligible(%q) = true, want false", a)
		}
	}
	for _, a := range []string{"grok", "acp:copilot", "acp:opencode", "acp:custom", "muse", "goose", "brand-new-agent"} {
		if !Eligible(a) {
			t.Errorf("Eligible(%q) = false, want true", a)
		}
	}
	if Eligible("") {
		t.Error("empty agent must not be eligible")
	}
}

func TestPathsAndValidation(t *testing.T) {
	sup := t.TempDir()
	p, err := SessionPath(sup, "acp:copilot", "abc-123")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(sup, "chat_copy", "acp-copilot", "abc-123.jsonl")
	if p != want {
		t.Fatalf("path %q want %q", p, want)
	}
	bad := [][2]string{
		{"grok", ""}, {"grok", "../x"}, {"grok", "a/b"}, {"grok", ".hidden"}, {"grok", "a b"},
		{"grok", strings.Repeat("a", 200)}, {"", "id"}, {"../grok", "id"}, {"a/b", "id"},
		{"acp-copilot", "id"}, {"acp:", "id"}, {"acp:a:b", "id"},
	}
	for _, b := range bad {
		if _, err := SessionPath(sup, b[0], b[1]); err == nil {
			t.Errorf("SessionPath(%q,%q) accepted", b[0], b[1])
		}
		if err := Append(sup, b[0], b[1], Entry{Role: "user", Text: "x"}); err == nil {
			t.Errorf("Append(%q,%q) accepted", b[0], b[1])
		}
		if _, err := Read(sup, b[0], b[1]); err == nil {
			t.Errorf("Read(%q,%q) accepted", b[0], b[1])
		}
	}
	if _, err := os.Stat(filepath.Join(sup, "chat_copy")); !os.IsNotExist(err) {
		t.Fatalf("invalid ids created state: %v", err)
	}
}

func TestAppendReadAndModes(t *testing.T) {
	sup := t.TempDir()
	mustAppend(t, sup, "grok", "s1",
		Entry{Role: "user", Text: "hello", Ts: "2026-11-22T10:00:00Z"},
		Entry{Role: "assistant", Text: "hi there", Ts: "2026-11-22T10:00:05Z"})
	mustAppend(t, sup, "grok", "s1", Entry{Role: "user", Text: "again", Ts: "2026-11-22T10:01:00Z"})
	h, err := Read(sup, "grok", "s1")
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Messages) != 3 || h.Messages[0].Role != "user" || h.Messages[0].Text != "hello" ||
		h.Messages[1].Role != "assistant" || h.Messages[1].Timestamp != "2026-11-22T10:00:05Z" || h.Messages[2].Text != "again" {
		t.Fatalf("messages: %+v", h.Messages)
	}
	p, _ := SessionPath(sup, "grok", "s1")
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Errorf("file mode %v", fi.Mode().Perm())
	}
	if fi, _ := os.Stat(filepath.Dir(p)); fi.Mode().Perm() != 0o700 {
		t.Errorf("agent dir mode %v", fi.Mode().Perm())
	}
	if fi, _ := os.Stat(filepath.Join(sup, "chat_copy")); fi.Mode().Perm() != 0o700 {
		t.Errorf("root dir mode %v", fi.Mode().Perm())
	}
	first := strings.SplitN(readFile(t, p), "\n", 2)[0]
	if !strings.Contains(first, `"schema":1`) || !strings.Contains(first, `"agent":"grok"`) || !strings.Contains(first, `"session":"s1"`) {
		t.Errorf("header %q", first)
	}
	// Missing session reads as empty.
	if h, err := Read(sup, "grok", "nope"); err != nil || len(h.Messages) != 0 {
		t.Errorf("missing: %v %+v", err, h)
	}
	// Roles other than user/assistant and empty text are not saved.
	mustAppend(t, sup, "grok", "s1", Entry{Role: "system", Text: "x"}, Entry{Role: "user", Text: "  "})
	if h, _ := Read(sup, "grok", "s1"); len(h.Messages) != 3 {
		t.Errorf("system/empty saved: %+v", h.Messages)
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestMessageCountCapDropsOldest(t *testing.T) {
	sup := t.TempDir()
	total := MaxMessages + 25
	for i := 0; i < total; i++ {
		mustAppend(t, sup, "acp:x", "s", Entry{Role: "user", Text: "m" + strconv.Itoa(i)})
	}
	h, _ := Read(sup, "acp:x", "s")
	if len(h.Messages) != MaxMessages {
		t.Fatalf("len %d want %d", len(h.Messages), MaxMessages)
	}
	if h.Messages[0].Text != "m25" || h.Messages[len(h.Messages)-1].Text != "m"+strconv.Itoa(total-1) {
		t.Fatalf("ends: %q %q", h.Messages[0].Text, h.Messages[len(h.Messages)-1].Text)
	}
}

func TestByteCapDropsOldest(t *testing.T) {
	sup := t.TempDir()
	chunk := strings.Repeat("x", 50<<10)
	for i := 0; i < 60; i++ { // 3 MB offered
		mustAppend(t, sup, "muse", "s", Entry{Role: "user", Text: strconv.Itoa(i) + chunk})
	}
	p, _ := SessionPath(sup, "muse", "s")
	fi, _ := os.Stat(p)
	if fi.Size() > MaxBytes {
		t.Fatalf("size %d exceeds cap %d", fi.Size(), MaxBytes)
	}
	h, _ := Read(sup, "muse", "s")
	if len(h.Messages) == 0 || len(h.Messages) >= 60 {
		t.Fatalf("len %d", len(h.Messages))
	}
	if !strings.HasPrefix(h.Messages[len(h.Messages)-1].Text, "59") {
		t.Fatal("newest message dropped")
	}
	if strings.HasPrefix(h.Messages[0].Text, "0x") {
		t.Fatal("oldest message kept")
	}
}

func TestPerMessageCap(t *testing.T) {
	sup := t.TempDir()
	mustAppend(t, sup, "grok", "s", Entry{Role: "assistant", Text: strings.Repeat("é", MaxTextBytes)})
	h, _ := Read(sup, "grok", "s")
	if len(h.Messages) != 1 {
		t.Fatal("no message")
	}
	got := h.Messages[0].Text
	if len(got) > MaxTextBytes+len(TruncationMarker) || !strings.HasSuffix(got, TruncationMarker) {
		t.Fatalf("len %d suffix ok=%v", len(got), strings.HasSuffix(got, TruncationMarker))
	}
	if strings.ContainsRune(got, '�') {
		t.Fatal("cut inside a rune")
	}
}

func TestCorruptIsQuarantined(t *testing.T) {
	cases := map[string]string{
		"bad line":   `{"schema":1,"agent":"grok","session":"s"}` + "\n" + `{"role":"user","text":"ok"}` + "\nnot json\n",
		"bad header": "garbage\n" + `{"role":"user","text":"ok"}` + "\n",
		"wrong id":   `{"schema":1,"agent":"grok","session":"other"}` + "\n",
		"no schema":  `{"agent":"grok","session":"s"}` + "\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			sup := t.TempDir()
			p, _ := SessionPath(sup, "grok", "s")
			os.MkdirAll(filepath.Dir(p), 0o700)
			os.WriteFile(p, []byte(content), 0o600)
			h, err := Read(sup, "grok", "s")
			if err != nil || len(h.Messages) != 0 {
				t.Fatalf("read %v %+v", err, h)
			}
			if _, err := os.Stat(p); !os.IsNotExist(err) {
				t.Fatal("corrupt file left in place")
			}
			if readFile(t, p+".corrupt") != content {
				t.Fatal("quarantine bytes differ")
			}
			// A later write starts a fresh file and keeps the quarantine.
			mustAppend(t, sup, "grok", "s", Entry{Role: "user", Text: "new"})
			if h, _ := Read(sup, "grok", "s"); len(h.Messages) != 1 || h.Messages[0].Text != "new" {
				t.Fatalf("fresh: %+v", h.Messages)
			}
			if readFile(t, p+".corrupt") != content {
				t.Fatal("quarantine overwritten")
			}
		})
	}
}

func TestCorruptDetectedOnAppend(t *testing.T) {
	sup := t.TempDir()
	p, _ := SessionPath(sup, "grok", "s")
	os.MkdirAll(filepath.Dir(p), 0o700)
	content := "garbage\n"
	os.WriteFile(p, []byte(content), 0o600)
	mustAppend(t, sup, "grok", "s", Entry{Role: "user", Text: "x"})
	if readFile(t, p+".corrupt") != content {
		t.Fatal("not quarantined on append")
	}
}

func TestNewerSchemaIsByteIdentical(t *testing.T) {
	sup := t.TempDir()
	p, _ := SessionPath(sup, "grok", "s")
	os.MkdirAll(filepath.Dir(p), 0o700)
	content := []byte(`{"schema":2,"agent":"grok","session":"s","future":true}` + "\n" + `{"role":"user","text":"from the future","new":1}` + "\n")
	os.WriteFile(p, content, 0o600)
	h, err := Read(sup, "grok", "s")
	if err != nil || len(h.Messages) != 0 {
		t.Fatalf("read %v %+v", err, h)
	}
	if err := Append(sup, "grok", "s", Entry{Role: "user", Text: "x"}); err == nil {
		t.Fatal("append to newer schema accepted")
	}
	got, _ := os.ReadFile(p)
	if !bytes.Equal(got, content) {
		t.Fatal("newer-schema file changed")
	}
	if _, err := os.Stat(p + ".corrupt"); !os.IsNotExist(err) {
		t.Fatal("newer-schema file quarantined")
	}
}

func TestDeleteAndDeleteAgent(t *testing.T) {
	sup := t.TempDir()
	for _, s := range []string{"a", "b"} {
		mustAppend(t, sup, "grok", s, Entry{Role: "user", Text: "x"})
	}
	mustAppend(t, sup, "muse", "a", Entry{Role: "user", Text: "x"})
	pa, _ := SessionPath(sup, "grok", "a")
	os.WriteFile(pa+".corrupt", []byte("old"), 0o600)

	ok, err := Delete(sup, "grok", "a")
	if err != nil || !ok {
		t.Fatalf("delete: %v %v", ok, err)
	}
	if _, err := os.Stat(pa + ".corrupt"); !os.IsNotExist(err) {
		t.Fatal("quarantine left behind")
	}
	if ok, _ := Delete(sup, "grok", "a"); ok {
		t.Fatal("second delete reported removal")
	}
	if h, _ := Read(sup, "grok", "b"); len(h.Messages) != 1 {
		t.Fatal("other session touched")
	}
	if _, err := Delete(sup, "grok", "../x"); err == nil {
		t.Fatal("invalid id accepted")
	}
	n, err := DeleteAgent(sup, "grok")
	if err != nil || n != 1 {
		t.Fatalf("deleteagent %d %v", n, err)
	}
	if h, _ := Read(sup, "muse", "a"); len(h.Messages) != 1 {
		t.Fatal("other agent touched")
	}
	if n, err := DeleteAgent(sup, "grok"); err != nil || n != 0 {
		t.Fatalf("repeat deleteagent %d %v", n, err)
	}
	if _, err := DeleteAgent(sup, "../muse"); err == nil {
		t.Fatal("invalid agent accepted")
	}
}

func TestOversizeFileIsQuarantinedNotLoaded(t *testing.T) {
	sup := t.TempDir()
	p, _ := SessionPath(sup, "grok", "s")
	os.MkdirAll(filepath.Dir(p), 0o700)
	os.WriteFile(p, bytes.Repeat([]byte("x"), 3*MaxBytes+10), 0o600)
	if h, err := Read(sup, "grok", "s"); err != nil || len(h.Messages) != 0 {
		t.Fatalf("%v %+v", err, h)
	}
	if _, err := os.Stat(p + ".corrupt"); err != nil {
		t.Fatal("oversize file not quarantined")
	}
}
