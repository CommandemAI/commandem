package privacy

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrivacyScanFilenameIdentity(t *testing.T) {
	const marker = "TRACKED_IDENTITY_SENTINEL\n"
	const ordinary = "ordinary fixture text\n"
	for _, tc := range []struct {
		name, filename, body, twinName, twinBody string
		explicit                                 bool
		wantFinding                              bool
	}{
		{name: "git_leading_space_missed", filename: " record.txt", body: marker, wantFinding: true},
		{name: "git_trailing_space_missed", filename: "record.txt ", body: marker, wantFinding: true},
		{name: "git_spaced_missed_with_healthy_twin", filename: " record.txt ", body: marker, twinName: "record.txt", twinBody: ordinary, wantFinding: true},
		{name: "git_spaced_falsepositive_twin", filename: " record.txt ", body: ordinary, twinName: "record.txt", twinBody: marker},
		{name: "git_whitespace_only_missed", filename: " ", body: marker, wantFinding: true},
		{name: "explicit_spaced_missed", filename: " record.txt ", body: marker, twinName: "record.txt", twinBody: ordinary, explicit: true, wantFinding: true},
		{name: "explicit_spaced_falsepositive", filename: " record.txt ", body: ordinary, twinName: "record.txt", twinBody: marker, explicit: true},
		{name: "git_regular_positive", filename: "record.txt", body: marker, wantFinding: true},
		{name: "git_regular_healthy_ignores_untracked_spaced", filename: "record.txt", body: ordinary, twinName: " record.txt ", twinBody: marker},
		{name: "explicit_regular_positive", filename: "record.txt", body: marker, explicit: true, wantFinding: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("COMMANDEM_HOME", filepath.Join(home, "commandem"))
			for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_COMMON_DIR", "GIT_PREFIX", "GIT_ALTERNATE_OBJECT_DIRECTORIES"} {
				t.Setenv(key, "")
				if err := os.Unsetenv(key); err != nil {
					t.Fatal("INVALID filename fixture Git pin isolation")
				}
			}
			t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
			t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
			t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
			t.Setenv("GIT_CONFIG_COUNT", "0")
			t.Setenv("GIT_TEMPLATE_DIR", filepath.Join(home, "empty-template"))
			if err := os.Mkdir(filepath.Join(home, "empty-template"), 0700); err != nil {
				t.Fatal("INVALID filename fixture Git template isolation")
			}
			root := t.TempDir()
			scanContainmentGit(t, root, "init", "-b", "main")
			scanContainmentWrite(t, filepath.Join(root, tc.filename), tc.body)
			if tc.twinName != "" {
				scanContainmentWrite(t, filepath.Join(root, tc.twinName), tc.twinBody)
			}
			scanContainmentGit(t, root, "add", "--", tc.filename)
			rawNames := scanContainmentGit(t, root, "ls-files", "-z", "--cached", "--exclude-standard")
			if string(rawNames) != tc.filename+"\x00" {
				t.Fatal("INVALID exact NUL-framed Git filename witness")
			}
			indexedBody := scanContainmentGit(t, root, "show", ":"+tc.filename)
			if string(indexedBody) != tc.body {
				t.Fatal("INVALID exact index-body witness")
			}
			t.Logf("GIT_FILENAME_WITNESS raw_nul_quoted=%q indexed_body_sha256=%x", string(rawNames), sha256.Sum256(indexedBody))
			opts := ScanOptions{}
			if tc.explicit {
				opts.Paths = []string{tc.filename}
			}
			got, err := ScanProject(root, ProjectPolicy{SensitivePatterns: []string{"^TRACKED_IDENTITY_SENTINEL$"}}, opts)
			if err != nil {
				t.Fatal("INVALID filename fixture scanner refusal")
			}
			wantFindings := 0
			if tc.wantFinding {
				wantFindings = 1
			}
			t.Logf("filename identity observations files=%d bytes=%d findings=%d; want files=1 bytes=%d findings=%d", got.FilesScanned, got.BytesScanned, len(got.Findings), len(tc.body), wantFindings)
			if got.FilesScanned != 1 || got.BytesScanned != int64(len(tc.body)) || len(got.Findings) != wantFindings || got.Counts["operator_pattern"] != wantFindings {
				t.Error("selected filename identity/content counters differ")
			}
			for _, finding := range got.Findings {
				if finding.Path != tc.filename || finding.Kind != "configured_pattern" || finding.Line != 1 || strings.Contains(finding.Path, strings.TrimSpace(marker)) {
					t.Error("finding did not retain exact selected relative filename identity")
				}
			}
			if got.Truncated || got.RestrictedContext {
				t.Error("unexpected cap or restricted-path state in filename fixture")
			}
		})
	}
}
