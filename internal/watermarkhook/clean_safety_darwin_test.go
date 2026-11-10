//go:build darwin

package watermarkhook

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const cleanWitness = `{"version":1,"outcome":"clean_attempted","residual":false}`

func runClean(t *testing.T, body string, content []byte, perm os.FileMode) (ownedFixture, string, Result) {
	t.Helper()
	f, path, gen, file := witnessedFixture(t, body+"\nprintf '%s\\n' "+shellQuote(cleanWitness), "clean")
	if os.WriteFile(file, content, perm) != nil || os.Chmod(file, perm) != nil {
		t.Fatal("INSTRUMENT_INVALID: target")
	}
	return f, file, Handle(t.Context(), f.root, path, gen, strings.NewReader(payloadFor(file)))
}

func backupsFor(t *testing.T, f ownedFixture) []string {
	t.Helper()
	_, _, cfg, _ := readConfig(f.root)
	m, _ := filepath.Glob(filepath.Join(filepath.Dir(cfg), "backups", digest([]byte(f.root)), "*"))
	return m
}

func TestCleanKeepsRecoverableBackupAndPreservesMode(t *testing.T) {
	original := []byte("original owner bytes\n")
	// Simulates upstream rewriting the file and losing its mode.
	f, file, res := runClean(t, `printf cleaned > "$9"; /bin/chmod 644 "$9"`, original, 0640)
	if res.ExitCode != 0 {
		t.Fatalf("clean failed: %q", res.Stderr)
	}
	b := backupsFor(t, f)
	if len(b) != 1 {
		t.Fatalf("WATERMARK_CLEAN_NO_BACKUP: %v", b)
	}
	got, _ := os.ReadFile(b[0])
	if string(got) != string(original) {
		t.Fatal("WATERMARK_BACKUP_NOT_ORIGINAL")
	}
	if st, _ := os.Stat(b[0]); st.Mode().Perm() != 0600 {
		t.Fatal("WATERMARK_BACKUP_NOT_PRIVATE")
	}
	if st, _ := os.Stat(file); st.Mode().Perm() != 0640 {
		t.Fatalf("WATERMARK_CLEAN_LOST_MODE: %v", st.Mode().Perm())
	}
}

func TestCleanBackupRetentionIsBounded(t *testing.T) {
	f, path, gen, file := witnessedFixture(t, "printf '%s\\n' "+shellQuote(cleanWitness), "clean")
	for i := 0; i < maxBackups+5; i++ {
		os.WriteFile(file, []byte{byte('a' + i%26), '\n'}, 0600)
		if r := Handle(t.Context(), f.root, path, gen, strings.NewReader(payloadFor(file))); r.ExitCode != 0 {
			t.Fatalf("run %d: %q", i, r.Stderr)
		}
	}
	if n := len(backupsFor(t, f)); n != maxBackups {
		t.Fatalf("WATERMARK_BACKUPS_UNBOUNDED: %d", n)
	}
}

// The upstream cleaner is not vendored and its treatment of joiners is not
// characterised, so Clean is REFUSED for files carrying ZWJ/ZWNJ.
func TestCleanRefusesFilesWithZWJAndZWNJ(t *testing.T) {
	for name, content := range map[string]string{
		"emoji ZWJ sequence": "family: \U0001F468‍\U0001F469‍\U0001F467\n",
		"Persian ZWNJ":       "می‌خواهم\n",
	} {
		t.Run(name, func(t *testing.T) {
			f, file, res := runClean(t, `echo ran > `+shellQuote(filepath.Join(t.TempDir(), "x")), []byte(content), 0600)
			if res.ExitCode == 0 || !strings.Contains(res.Stderr, "ZWJ/ZWNJ") {
				t.Fatalf("WATERMARK_CLEAN_ALLOWED_JOINERS: %+v", res)
			}
			if _, err := os.Lstat(f.marker); !os.IsNotExist(err) {
				t.Fatal("WATERMARK_JOINER_FILE_REACHED_RUNTIME")
			}
			if got, _ := os.ReadFile(file); string(got) != content {
				t.Fatal("WATERMARK_JOINER_FILE_MODIFIED")
			}
		})
	}
}

func TestCheckModeStillScansJoinerFiles(t *testing.T) {
	w, _ := json.Marshal(driverReport{Version: 1, Outcome: "checked_clear"})
	f, path, gen, file := witnessedFixture(t, "printf '%s\\n' "+shellQuote(string(w)), "check")
	os.WriteFile(file, []byte("a‍b\n"), 0600)
	if r := Handle(t.Context(), f.root, path, gen, strings.NewReader(payloadFor(file))); r.ExitCode != 0 {
		t.Fatalf("check must still run: %q", r.Stderr)
	}
}
