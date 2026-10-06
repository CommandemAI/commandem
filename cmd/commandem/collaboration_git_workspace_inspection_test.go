package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/spf13/pflag"
)

const gitWorkspaceCLIFlag610 = "--inspect-git-workspace"
const gitWorkspaceCLICanary610 = "PRIVATE_IMPORTED_CANARY_610"

// This independent wire shape compiles before the new handler exists. Tests
// drive the actual Cobra tree, not the proposed dispatcher or decoder directly.
type gitWorkspaceCLIRequest610 struct {
	SchemaVersion int    `json:"schema_version"`
	Repository    string `json:"repository"`
	Branch        string `json:"branch"`
	Namespace     string `json:"namespace"`
}

type gitWorkspaceCLIFixture610 struct {
	root, repository, support, requestPath string
	realGit, tools, diagnostics            string
	request                                gitWorkspaceCLIRequest610
}

func gitWorkspaceCLIWrite610(t *testing.T, path string, raw []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func gitWorkspaceCLIJSON610(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func gitWorkspaceCLIQuote610(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

// Only fixture construction invokes mutating Git, through its captured absolute
// executable. No owner HOME override, global config, hook, signing or network.
func (f gitWorkspaceCLIFixture610) git(t *testing.T, arguments ...string) {
	t.Helper()
	cmd := exec.Command(f.realGit, append([]string{"-c", "core.hooksPath=" + os.DevNull, "-c", "commit.gpgSign=false", "-C", f.repository}, arguments...)...)
	cmd.Env = []string{
		"PATH=/usr/bin:/bin", "LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_NAME=Fixture", "GIT_COMMITTER_NAME=Fixture",
		"GIT_AUTHOR_EMAIL=fixture@users.noreply.github.com", "GIT_COMMITTER_EMAIL=fixture@users.noreply.github.com",
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("local Git fixture construction failed: %v %s", err, out)
	}
}

func newGitWorkspaceCLIFixture610(t *testing.T) gitWorkspaceCLIFixture610 {
	t.Helper()
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal("Git is required for this local CLI acceptance fixture")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := gitWorkspaceCLIFixture610{
		root: root, repository: filepath.Join(root, "PRIVATE_REPOSITORY_CANARY_610"), support: filepath.Join(root, "support"),
		requestPath: filepath.Join(root, "PRIVATE_INPUT_PATH_CANARY_610.json"), realGit: realGit,
		tools: filepath.Join(root, "tools"), diagnostics: t.TempDir(),
	}
	for _, directory := range []string{f.repository, f.support, f.tools, filepath.Join(root, "receipts")} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("COMMANDEM_HOME", f.support)
	t.Setenv("COMMANDEM_PRIVACY_RECEIPT_HOME", filepath.Join(root, "receipts"))
	t.Setenv("CODEX_HOME", filepath.Join(root, "codex"))
	t.Setenv("GEMINI_CLI_HOME", filepath.Join(root, "gemini"))
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	t.Setenv("COMMANDEM_LANG", "en")
	f.git(t, "init", "-b", "main")
	gitWorkspaceCLIWrite610(t, filepath.Join(f.repository, "Commandem", "notes", "PRIVATE_FILENAME_CANARY_610.md"), []byte("PRIVATE_BODY_CANARY_610\n"))
	gitWorkspaceCLIWrite610(t, filepath.Join(f.repository, "unrelated.md"), []byte("Untouched unrelated fixture.\n"))
	f.git(t, "add", "--all")
	f.git(t, "commit", "-m", "Initialize local inspection fixture")
	f.request = gitWorkspaceCLIRequest610{SchemaVersion: 1, Repository: f.repository, Branch: "main", Namespace: "Commandem"}
	gitWorkspaceCLIWrite610(t, f.requestPath, gitWorkspaceCLIJSON610(t, f.request))
	for _, path := range []string{collabsync.DefaultOperationsStore().Path(), collabsync.DefaultNativeStore().Path(), filepath.Join(f.support, "collaboration-watch-health.json")} {
		gitWorkspaceCLIWrite610(t, path, []byte("{CORRUPT_STORE_CANARY_610"))
	}
	// The read log is fixture-owned but outside the protected tree: it witnesses
	// Git delivery without making metadata-preservation assertions vacuous.
	readLog := gitWorkspaceCLIQuote610(filepath.Join(f.diagnostics, "git-read.log"))
	tripwire := gitWorkspaceCLIQuote610(filepath.Join(f.diagnostics, "tripwire.log"))
	wrapper := "#!/bin/sh\n" +
		"fixture_refuse() { printf 'git-write-refused\\n' >> " + tripwire + "; exit 97; }\n" +
		"fixture_check_args() {\n" +
		"fixture_args_done=0\nwhile [ $# -gt 0 ]; do\n" +
		"  case \"$1\" in\n    --no-optional-locks) shift ;;\n    -c|-C) shift; [ $# -gt 0 ] || fixture_refuse; shift ;;\n    *) fixture_args_done=1; break ;;\n  esac\ndone\n" +
		"[ \"$fixture_args_done\" = 1 ] || fixture_refuse\n" +
		"case \"$1\" in\n  check-ref-format|rev-parse|show-ref|check-ignore|ls-files) ;;\n" +
		"  symbolic-ref) [ $# = 3 ] && [ \"$2\" = --quiet ] && [ \"$3\" = HEAD ] || fixture_refuse ;;\n" +
		"  config) [ $# = 4 ] && [ \"$2\" = --name-only ] && [ \"$3\" = --get-regexp ] || fixture_refuse ;;\n" +
		"  status) [ $# = 7 ] && [ \"$2\" = --porcelain=v1 ] && [ \"$3\" = -z ] && [ \"$4\" = --untracked-files=all ] && [ \"$5\" = --ignored=matching ] && [ \"$6\" = -- ] || fixture_refuse ;;\n" +
		"  *) fixture_refuse ;;\nesac\n}\nfixture_check_args \"$@\" || exit $?\n" +
		"printf 'read\\n' >> " + readLog + "\nexec " + gitWorkspaceCLIQuote610(realGit) + " \"$@\"\n"
	// The wrapper must retain all original argv. Parse a copy in a function;
	// shifting the outer argv would remove the inspector's protection options.
	if err := os.WriteFile(filepath.Join(f.tools, "git"), []byte(wrapper), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"claude", "codex", "gemini", "gh", "curl", "wget", "ssh", "git-remote-http", "git-remote-https", "open", "osascript", "launchctl"} {
		path := filepath.Join(f.tools, name)
		if err := os.WriteFile(path, []byte("#!/bin/sh\nprintf 'provider-refused\\n' >> "+tripwire+"\nexit 97\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		if name == "claude" || name == "codex" || name == "gemini" {
			t.Setenv("COMMANDEM_"+strings.ToUpper(name)+"_BIN", path)
		}
	}
	t.Setenv("PATH", f.tools+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	return f
}

func (f gitWorkspaceCLIFixture610) readLog(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(f.diagnostics, "git-read.log"))
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func (f gitWorkspaceCLIFixture610) noTripwire(t *testing.T) {
	t.Helper()
	if raw, err := os.ReadFile(filepath.Join(f.diagnostics, "tripwire.log")); !os.IsNotExist(err) {
		t.Fatalf("inspection unexpectedly invoked a provider/network/mutating-Git tripwire: %q %v", raw, err)
	}
}

func gitWorkspaceCLIReport610(t *testing.T, out string) collabsync.GitWorkspaceInspection {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &fields); err != nil || len(fields) != 4 || string(fields["schema_version"]) != "1" ||
		string(fields["action"]) != `"preview"` || string(fields["collaboration_sync"]) != "null" {
		t.Fatalf("inspection did not use the exact standalone preview envelope: %v %s", err, out)
	}
	var report collabsync.GitWorkspaceInspection
	if err := json.Unmarshal(fields["git_workspace"], &report); err != nil || report.SchemaVersion != 1 ||
		report.Authentication != "unknown" || report.Synchronization != "unsupported" || len(report.Limitations) == 0 {
		t.Fatalf("inspection became a live/supported or empty contract: %v %s", err, out)
	}
	gitWorkspaceCLINoLeak610(t, out)
	return report
}

func gitWorkspaceCLINoLeak610(t *testing.T, out string) {
	t.Helper()
	for _, marker := range []string{gitWorkspaceCLICanary610, "PRIVATE_REPOSITORY_CANARY_610", "PRIVATE_INPUT_PATH_CANARY_610", "PRIVATE_BRANCH_CANARY_610", "PRIVATE_NAMESPACE_CANARY_610", "PRIVATE_FILENAME_CANARY_610", "PRIVATE_BODY_CANARY_610", "CORRUPT_STORE_CANARY_610"} {
		if strings.Contains(out, marker) {
			t.Fatalf("content-free inspection exposed imported or unrelated fixture data: %s", out)
		}
	}
}

type gitWorkspaceCLIFile610 struct {
	Mode fs.FileMode
	Time time.Time
	Data string
}

func gitWorkspaceCLITree610(t *testing.T, root string) map[string]gitWorkspaceCLIFile610 {
	t.Helper()
	result := make(map[string]gitWorkspaceCLIFile610)
	if err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		item := gitWorkspaceCLIFile610{Mode: info.Mode(), Time: info.ModTime()}
		if info.Mode().IsRegular() {
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			item.Data = string(raw)
		} else if info.Mode()&os.ModeSymlink != 0 {
			item.Data, err = os.Readlink(path)
			if err != nil {
				return err
			}
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		result[relative] = item
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return result
}

func gitWorkspaceCLIUnchanged610(t *testing.T, f gitWorkspaceCLIFixture610, before map[string]gitWorkspaceCLIFile610) {
	t.Helper()
	if !reflect.DeepEqual(before, gitWorkspaceCLITree610(t, f.root)) {
		t.Fatal("inspection changed fixture bytes, modes, mtimes, symlink targets or Git metadata")
	}
	f.noTripwire(t)
}

func TestGitWorkspaceInspectionCobraFileStdinExactCoreParity(t *testing.T) {
	for _, namespace := range []string{"Commandem", "Missing/Commandem"} {
		t.Run(namespace, func(t *testing.T) {
			f := newGitWorkspaceCLIFixture610(t)
			f.request.Namespace = namespace
			raw := gitWorkspaceCLIJSON610(t, f.request)
			gitWorkspaceCLIWrite610(t, f.requestPath, raw)
			before := gitWorkspaceCLITree610(t, f.root)
			want, err := collabsync.InspectGitWorkspace(context.Background(), collabsync.GitWorkspaceRequest{Repository: f.request.Repository, Branch: f.request.Branch, Namespace: namespace})
			if err != nil || !want.LocalPrerequisite || want.NamespaceExists != (namespace == "Commandem") || f.readLog(t) == "" {
				t.Fatalf("healthy core/read-delivery control failed: %+v %v", want, err)
			}
			code, out := execVerb(t, "sync", "collaboration", gitWorkspaceCLIFlag610, f.requestPath, "--json")
			if code != 0 || !reflect.DeepEqual(gitWorkspaceCLIReport610(t, out), want) {
				t.Fatalf("file inspection lost exact core report: exit=%d output=%s", code, out)
			}
			withGateStdin(t, string(raw), func() {
				code, stdin := execVerb(t, "sync", gitWorkspaceCLIFlag610, "-", "collaboration", "--json", "--dry-run=false")
				if code != 0 || stdin != out {
					t.Fatalf("real Cobra file/stdin or flag-before-target parity failed: exit=%d output=%s", code, stdin)
				}
			})
			code, dry := execVerb(t, "sync", "collaboration", gitWorkspaceCLIFlag610, f.requestPath, "--json", "--dry-run")
			if code != 0 || dry != out {
				t.Fatal("explicit dry-run changed the read-only report")
			}
			gitWorkspaceCLIUnchanged610(t, f, before)
		})
	}
}

func TestGitWorkspaceInspectionCobraPlainDisclosuresAndHelp(t *testing.T) {
	f := newGitWorkspaceCLIFixture610(t)
	f.git(t, "checkout", "-b", "PRIVATE_BRANCH_CANARY_610")
	f.request.Branch, f.request.Namespace = "PRIVATE_BRANCH_CANARY_610", "PRIVATE_NAMESPACE_CANARY_610"
	gitWorkspaceCLIWrite610(t, f.requestPath, gitWorkspaceCLIJSON610(t, f.request))
	want, err := collabsync.InspectGitWorkspace(context.Background(), collabsync.GitWorkspaceRequest{Repository: f.repository, Branch: f.request.Branch, Namespace: f.request.Namespace})
	if err != nil || !want.LocalPrerequisite {
		t.Fatalf("plain-output healthy treatment failed: %+v %v", want, err)
	}
	before := gitWorkspaceCLITree610(t, f.root)
	code, out := execVerb(t, "sync", "collaboration", gitWorkspaceCLIFlag610, f.requestPath, "--json=false", "--dry-run=false")
	if code != 0 {
		t.Fatalf("plain inspection exit=%d output=%s", code, out)
	}
	for _, text := range []string{"Git workspace prerequisite inspection", "state: inspected", "reason: local_prerequisite_only", "local prerequisite: true", "linked worktree: false", "namespace exists: false", "authentication: unknown", "synchronization: unsupported"} {
		if !strings.Contains(out, text) {
			t.Fatalf("plain inspection omitted fixed state/disclosure %q: %s", text, out)
		}
	}
	for _, limitation := range want.Limitations {
		if !strings.Contains(out, "limit: "+limitation) {
			t.Fatalf("plain inspection omitted actual core limitation %q", limitation)
		}
	}
	gitWorkspaceCLINoLeak610(t, out)
	code, help := execVerb(t, "sync", "--help")
	if code != 0 || !strings.Contains(help, gitWorkspaceCLIFlag610) || !strings.Contains(help, "local") || !strings.Contains(help, "Git") {
		t.Fatalf("actual Cobra help omitted standalone inspection: exit=%d output=%s", code, help)
	}
	gitWorkspaceCLIUnchanged610(t, f, before)
}

func TestGitWorkspaceInspectionCobraBlockedExactCoreParity(t *testing.T) {
	for _, kind := range []string{"dirty", "wrong branch", "detached", "executable filter", "symlink", "empty repository", "empty branch", "empty namespace"} {
		t.Run(kind, func(t *testing.T) {
			f := newGitWorkspaceCLIFixture610(t)
			wantReason := ""
			switch kind {
			case "dirty":
				gitWorkspaceCLIWrite610(t, filepath.Join(f.repository, "Commandem", "notes", "PRIVATE_FILENAME_CANARY_610.md"), []byte("Changed PRIVATE_BODY_CANARY_610\n"))
				wantReason = "namespace_not_clean"
			case "wrong branch":
				f.git(t, "branch", "PRIVATE_BRANCH_CANARY_610")
				f.request.Branch, wantReason = "PRIVATE_BRANCH_CANARY_610", "branch_not_checked_out"
			case "detached":
				f.git(t, "checkout", "--detach")
				wantReason = "repository_detached"
			case "executable filter":
				f.git(t, "config", "filter.fixture.clean", filepath.Join(f.tools, "curl"))
				wantReason = "repository_executable_filter"
			case "symlink":
				alias := filepath.Join(f.root, "alias")
				if err := os.Symlink(f.repository, alias); err != nil {
					t.Fatal(err)
				}
				f.request.Repository, wantReason = alias, "repository_path_invalid"
			case "empty repository":
				f.request.Repository, wantReason = "", "repository_path_invalid"
			case "empty branch":
				f.request.Branch, wantReason = "", "branch_invalid"
			case "empty namespace":
				f.request.Namespace, wantReason = "", "namespace_invalid"
			}
			gitWorkspaceCLIWrite610(t, f.requestPath, gitWorkspaceCLIJSON610(t, f.request))
			before := gitWorkspaceCLITree610(t, f.root)
			want, err := collabsync.InspectGitWorkspace(context.Background(), collabsync.GitWorkspaceRequest{Repository: f.request.Repository, Branch: f.request.Branch, Namespace: f.request.Namespace})
			if err != nil || want.Reason != wantReason || want.LocalPrerequisite {
				t.Fatalf("blocked core treatment failed: want=%s report=%+v err=%v", wantReason, want, err)
			}
			code, out := execVerb(t, "sync", "collaboration", gitWorkspaceCLIFlag610, f.requestPath, "--json")
			if code != 0 || !reflect.DeepEqual(gitWorkspaceCLIReport610(t, out), want) {
				t.Fatalf("blocked CLI report differs from core: exit=%d output=%s", code, out)
			}
			code, plain := execVerb(t, "sync", "collaboration", gitWorkspaceCLIFlag610, f.requestPath, "--json=false")
			if code != 0 || !strings.Contains(plain, "reason: "+wantReason) || !strings.Contains(plain, "local prerequisite: false") || !strings.Contains(plain, "synchronization: unsupported") {
				t.Fatalf("plain blocked report lost cause/limits: exit=%d output=%s", code, plain)
			}
			gitWorkspaceCLINoLeak610(t, plain)
			gitWorkspaceCLIUnchanged610(t, f, before)
		})
	}
}

func TestGitWorkspaceInspectionCobraChangedFlagsBeforeInputAndGit(t *testing.T) {
	f := newGitWorkspaceCLIFixture610(t)
	cmd, _, err := newRootCmd().Find([]string{"sync"})
	if err != nil {
		t.Fatal(err)
	}
	cmd.Flags().VisitAll(func(flag *pflag.Flag) {
		if flag.Name == "inspect-git-workspace" || flag.Name == "json" || flag.Name == "dry-run" {
			return
		}
		t.Run(flag.Name, func(t *testing.T) {
			value := ""
			if flag.Value.Type() == "bool" {
				value = "false"
			} else if flag.Value.Type() != "string" {
				t.Fatalf("unsupported registered sync flag type %s", flag.Value.Type())
			}
			before := gitWorkspaceCLITree610(t, f.root)
			gitBefore := f.readLog(t)
			code, out := execVerb(t, "sync", "collaboration", gitWorkspaceCLIFlag610, filepath.Join(f.root, "absent-input.json"), "--"+flag.Name+"="+value, "--json")
			cause := "--" + flag.Name + " is not used by standalone Git workspace inspection"
			switch flag.Name {
			case "prepare-github-campaign", "preview-mission", "preview-campaign", "preview-task", "github-login":
				cause = "--" + flag.Name + " is only used with sync planning"
			}
			if code != 2 || !strings.Contains(out, cause) || f.readLog(t) != gitBefore || strings.Contains(out, "cannot open") {
				t.Fatalf("changed empty/false flag reached input/Git or lost exact routing cause: exit=%d output=%s", code, out)
			}
			gitWorkspaceCLIUnchanged610(t, f, before)
		})
	})
	for _, args := range [][]string{
		{"planning", gitWorkspaceCLIFlag610, f.requestPath}, {"notion", gitWorkspaceCLIFlag610, f.requestPath},
		{"linear", gitWorkspaceCLIFlag610, f.requestPath}, {"Collaboration", gitWorkspaceCLIFlag610, f.requestPath},
		{gitWorkspaceCLIFlag610, f.requestPath}, {"collaboration", "extra", gitWorkspaceCLIFlag610, f.requestPath},
		{"collaboration", gitWorkspaceCLIFlag610 + "="}, {"collaboration", gitWorkspaceCLIFlag610 + "=   "},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			before := gitWorkspaceCLITree610(t, f.root)
			gitBefore := f.readLog(t)
			code, out := execVerb(t, append([]string{"sync"}, args...)...)
			if code != 2 || !strings.HasPrefix(out, "commandem:") || f.readLog(t) != gitBefore {
				t.Fatalf("target/argument/empty-path refusal did not precede Git: exit=%d output=%s", code, out)
			}
			gitWorkspaceCLINoLeak610(t, out)
			gitWorkspaceCLIUnchanged610(t, f, before)
		})
	}
}

func TestGitWorkspaceInspectionCobraStrictInputsBeforeGit(t *testing.T) {
	f := newGitWorkspaceCLIFixture610(t)
	raw := gitWorkspaceCLIJSON610(t, f.request)
	controls := []struct {
		name  string
		raw   []byte
		cause string
	}{
		{"null", []byte(`null`), "must be one strict JSON object"},
		{"array", []byte(`[]`), "must be one strict JSON object"},
		{"truncated", []byte(`{"repository":"` + gitWorkspaceCLICanary610), "must be one strict JSON object"},
		{"unknown", append([]byte(`{"unknown":"`+gitWorkspaceCLICanary610+`",`), raw[1:]...), "does not match its required schema"},
		{"case alias", bytes.Replace(raw, []byte(`"repository"`), []byte(`"Repository"`), 1), "does not match its required schema"},
		{"duplicate", append([]byte(`{"branch":"`+gitWorkspaceCLICanary610+`",`), raw[1:]...), "duplicate object members"},
		{"escaped duplicate", append([]byte(`{"\u0062ranch":"`+gitWorkspaceCLICanary610+`",`), raw[1:]...), "duplicate object members"},
		{"invalid UTF8", bytes.Replace(raw, []byte("main"), []byte{0xff}, 1), "must be valid UTF-8"},
		{"high surrogate", bytes.Replace(raw, []byte(`"main"`), []byte(`"`+gitWorkspaceCLICanary610+`\ud800"`), 1), "malformed Unicode escapes"},
		{"low surrogate", bytes.Replace(raw, []byte(`"main"`), []byte(`"`+gitWorkspaceCLICanary610+`\udfff"`), 1), "malformed Unicode escapes"},
		{"surrogate key", append([]byte(`{"\ud800":"`+gitWorkspaceCLICanary610+`",`), raw[1:]...), "malformed Unicode escapes"},
		{"trailing", append(append([]byte{}, raw...), []byte(` {"private":"`+gitWorkspaceCLICanary610+`"}`)...), "must be one strict JSON object"},
		{"depth64-schema", []byte(`{"unknown":` + strings.Repeat("[", 63) + `"` + gitWorkspaceCLICanary610 + `"` + strings.Repeat("]", 63) + `}`), "does not match its required schema"},
		{"depth65-limit", []byte(`{"unknown":` + strings.Repeat("[", 64) + `"` + gitWorkspaceCLICanary610 + `"` + strings.Repeat("]", 64) + `}`), "exceeds its nesting limit"},
	}
	for _, member := range []string{"repository", "branch", "namespace"} {
		var object map[string]any
		if err := json.Unmarshal(raw, &object); err != nil {
			t.Fatal(err)
		}
		object[member] = nil
		controls = append(controls, struct {
			name  string
			raw   []byte
			cause string
		}{member + " null", gitWorkspaceCLIJSON610(t, object), "requires repository, branch and namespace strings"})
		delete(object, member)
		controls = append(controls, struct {
			name  string
			raw   []byte
			cause string
		}{member + " missing", gitWorkspaceCLIJSON610(t, object), "requires repository, branch and namespace strings"})
	}
	for _, schema := range []any{nil, 0, 2, -1, "1", 1.5} {
		var object map[string]any
		if err := json.Unmarshal(raw, &object); err != nil {
			t.Fatal(err)
		}
		object["schema_version"] = schema
		cause := "unsupported Git workspace inspection request schema"
		if schema == "1" || schema == 1.5 {
			cause = "does not match its required schema"
		}
		controls = append(controls, struct {
			name  string
			raw   []byte
			cause string
		}{fmt.Sprintf("schema_%v", schema), gitWorkspaceCLIJSON610(t, object), cause})
	}
	var missingSchema map[string]any
	if err := json.Unmarshal(raw, &missingSchema); err != nil {
		t.Fatal(err)
	}
	delete(missingSchema, "schema_version")
	controls = append(controls, struct {
		name  string
		raw   []byte
		cause string
	}{"schema missing", gitWorkspaceCLIJSON610(t, missingSchema), "unsupported Git workspace inspection request schema"})
	for _, control := range controls {
		t.Run(control.name, func(t *testing.T) {
			gitWorkspaceCLIWrite610(t, f.requestPath, control.raw)
			before := gitWorkspaceCLITree610(t, f.root)
			gitBefore := f.readLog(t)
			for _, stdin := range []bool{false, true} {
				for _, jsonOutput := range []string{"--json", "--json=false"} {
					check := func(path string) {
						code, out := execVerb(t, "sync", "collaboration", gitWorkspaceCLIFlag610, path, jsonOutput)
						if code != 1 || !strings.HasPrefix(out, "commandem:") || !strings.Contains(out, control.cause) || f.readLog(t) != gitBefore || strings.Contains(out, `"git_workspace"`) {
							t.Fatalf("strict refusal missed its discriminating cause or reached Git: exit=%d expected=%q output=%s", code, control.cause, out)
						}
						gitWorkspaceCLINoLeak610(t, out)
					}
					if stdin {
						withGateStdin(t, string(control.raw), func() { check("-") })
					} else {
						check(f.requestPath)
					}
				}
			}
			gitWorkspaceCLIUnchanged610(t, f, before)
		})
	}
	// Valid escapes must reach the core rather than be blanket-rejected. A
	// literal backslash is decoded validly but refused by namespace selection.
	unicodeBefore := gitWorkspaceCLITree610(t, f.root)
	for _, control := range []struct{ spelling, reason string }{
		{`Missing\ud83d\ude80`, "local_prerequisite_only"}, {`Missing\ufffd`, "local_prerequisite_only"}, {`Missing\\ud800`, "namespace_invalid"},
	} {
		payload := bytes.Replace(raw, []byte(`"Commandem"`), []byte(`"`+control.spelling+`"`), 1)
		withGateStdin(t, string(payload), func() {
			code, out := execVerb(t, "sync", "collaboration", gitWorkspaceCLIFlag610, "-", "--json")
			if code != 0 || gitWorkspaceCLIReport610(t, out).Reason != control.reason {
				t.Fatalf("valid Unicode transport did not reach the intended core selection: exit=%d output=%s", code, out)
			}
		})
	}
	gitWorkspaceCLIUnchanged610(t, f, unicodeBefore)
}

func TestGitWorkspaceInspectionCobraInclusiveInputBudget(t *testing.T) {
	f := newGitWorkspaceCLIFixture610(t)
	raw := gitWorkspaceCLIJSON610(t, f.request)
	for _, size := range []int{planningSyncInputLimit - 1, planningSyncInputLimit, planningSyncInputLimit + 1} {
		t.Run(fmt.Sprintf("bytes_%d", size), func(t *testing.T) {
			payload := append(append([]byte{}, raw...), bytes.Repeat([]byte(" "), size-len(raw))...)
			gitWorkspaceCLIWrite610(t, f.requestPath, payload)
			before := gitWorkspaceCLITree610(t, f.root)
			for _, stdin := range []bool{false, true} {
				check := func(path string) {
					gitBefore := f.readLog(t)
					code, out := execVerb(t, "sync", "collaboration", gitWorkspaceCLIFlag610, path, "--json")
					if size <= planningSyncInputLimit {
						if code != 0 || !gitWorkspaceCLIReport610(t, out).LocalPrerequisite || f.readLog(t) == gitBefore {
							t.Fatalf("inclusive byte budget did not reach actual core: exit=%d output=%s", code, out)
						}
					} else if code != 1 || !strings.Contains(out, fmt.Sprintf("Git workspace input exceeds %d bytes", planningSyncInputLimit)) || f.readLog(t) != gitBefore {
						t.Fatalf("oversized input reached Git or lost byte cause: exit=%d output=%s", code, out)
					}
				}
				if stdin {
					withGateStdin(t, string(payload), func() { check("-") })
				} else {
					check(f.requestPath)
				}
			}
			gitWorkspaceCLIUnchanged610(t, f, before)
		})
	}
}

func TestGitWorkspaceInspectionCobraDispatchPrecedesLegacyApply(t *testing.T) {
	f := newGitWorkspaceCLIFixture610(t)
	// A controlled omission may exercise legacy Apply only inside this fixture.
	// Its operations store must actually be usable, not a corrupt-state refusal.
	if err := os.Remove(collabsync.DefaultOperationsStore().Path()); err != nil {
		t.Fatal(err)
	}
	plan, err := collabsync.PrepareLocalMarkdownWrite(collabsync.LocalMarkdownWriteRequest{
		SchemaVersion: 1, BindingID: "git-inspection-legacy-guard", Account: "fixture-account", Profile: "fixture-profile",
		Directory: filepath.Join(f.root, "legacy-only-destination"), Operation: collabsync.OperationCreate,
		Source: collabsync.Source{Kind: collabsync.ArtifactComment, ID: "fixture-comment", Revision: "fixture-revision", Body: "Synthetic legacy control.",
			Target:     collabsync.TargetRef{Kind: collabsync.TargetProject, ProjectID: "fixture-project", ObjectID: "fixture-project"},
			Visibility: collabsync.VisibilityProject, Provenance: collabsync.Provenance{Origin: collabsync.OriginLocal}},
		PrivacyMode: privacy.ModeStandard, Acknowledged: true,
	})
	if err != nil || !plan.Review.Allowed || plan.Review.Digest == "" {
		t.Fatalf("valid reviewed legacy Apply treatment was not delivered: %v", err)
	}
	planPath := filepath.Join(f.root, "legacy-only-plan.json")
	gitWorkspaceCLIWrite610(t, planPath, gitWorkspaceCLIJSON610(t, plan))
	before := gitWorkspaceCLITree610(t, f.root)
	code, out := execVerb(t, "sync", "collaboration", gitWorkspaceCLIFlag610, f.requestPath,
		"--apply-local-markdown", planPath, "--approve-digest", plan.Review.Digest, "--json")
	changed := !reflect.DeepEqual(before, gitWorkspaceCLITree610(t, f.root))
	if code != 2 || changed || f.readLog(t) != "" || !strings.Contains(out, "is not used by standalone Git workspace inspection") {
		t.Fatalf("first dispatch did not guard actual valid legacy Apply: exit=%d fixture_changed=%t output=%s", code, changed, out)
	}
	f.noTripwire(t)
	// Run the SAME reviewed artifact without inspection to prove the guarded
	// legacy path really can write. A malformed or already-blocked Apply cannot
	// masquerade as dispatch-order discrimination. Writes stay in this TempDir.
	code, out = execVerb(t, "sync", "collaboration", "--apply-local-markdown", planPath,
		"--approve-digest", plan.Review.Digest, "--json")
	var response collaborationSyncResponse
	if err := json.Unmarshal([]byte(out), &response); code != 0 || err != nil || response.LocalMarkdownWrite == nil ||
		response.LocalMarkdownWrite.State != collabsync.DeliveryDone || !response.LocalMarkdownWrite.Created ||
		reflect.DeepEqual(before, gitWorkspaceCLITree610(t, f.root)) {
		t.Fatalf("healthy unguarded legacy Apply did not genuinely write: exit=%d decode=%v output=%s", code, err, out)
	}
	files, err := filepath.Glob(filepath.Join(plan.Request.Directory, "comments", "*.md"))
	if err != nil || len(files) != 1 {
		t.Fatalf("healthy legacy Apply did not create its fixture Markdown: files=%d err=%v", len(files), err)
	}
	body, err := os.ReadFile(files[0])
	if err != nil || !bytes.Contains(body, []byte(plan.Request.Source.Body)) || f.readLog(t) != "" {
		t.Fatalf("healthy legacy Apply missed actual content or unexpectedly invoked Git: err=%v", err)
	}
	f.noTripwire(t)
}

func TestGitWorkspaceInspectionCobraTripwiresDiscriminateAndErrorsRedact(t *testing.T) {
	t.Run("tripwires", func(t *testing.T) {
		f := newGitWorkspaceCLIFixture610(t)
		before := gitWorkspaceCLITree610(t, f.root)
		for _, command := range [][]string{{filepath.Join(f.tools, "git"), "add", "--all"}, {filepath.Join(f.tools, "curl"), "https://fixture.invalid"}} {
			err := exec.Command(command[0], command[1:]...).Run()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 97 {
				t.Fatalf("deliberate local tripwire failed to discriminate: %v", err)
			}
		}
		raw, err := os.ReadFile(filepath.Join(f.diagnostics, "tripwire.log"))
		if err != nil || string(raw) != "git-write-refused\nprovider-refused\n" || f.readLog(t) != "" || !reflect.DeepEqual(before, gitWorkspaceCLITree610(t, f.root)) {
			t.Fatalf("tripwire calibration changed repository or missed delivery: %q %v", raw, err)
		}
	})
	for _, kind := range []string{"missing input", "unreadable input", "missing Git", "raw stderr"} {
		t.Run(kind, func(t *testing.T) {
			f := newGitWorkspaceCLIFixture610(t)
			path := f.requestPath
			wantCode, cause := 1, ""
			switch kind {
			case "missing input":
				path, cause = filepath.Join(f.root, "PRIVATE_INPUT_PATH_CANARY_610.absent"), "cannot open Git workspace input"
			case "unreadable input":
				path, cause = f.repository, "cannot read Git workspace input"
			case "missing Git":
				t.Setenv("PATH", f.diagnostics)
				cause = "Git workspace inspection command unavailable or output unreadable"
			case "raw stderr":
				if err := os.WriteFile(filepath.Join(f.tools, "git"), []byte("#!/bin/sh\nprintf '%s\\n' '"+gitWorkspaceCLICanary610+"' >&2\nexit 128\n"), 0o700); err != nil {
					t.Fatal(err)
				}
				wantCode = 0
			}
			before := gitWorkspaceCLITree610(t, f.root)
			for _, format := range []string{"--json", "--json=false"} {
				code, out := execVerb(t, "sync", "collaboration", gitWorkspaceCLIFlag610, path, format)
				if code != wantCode || (cause != "" && !strings.Contains(out, cause)) {
					t.Fatalf("fixed infrastructure diagnostic lost cause: exit=%d output=%s", code, out)
				}
				if kind == "raw stderr" && format == "--json" && gitWorkspaceCLIReport610(t, out).LocalPrerequisite {
					t.Fatal("failing Git became a local prerequisite success")
				}
				gitWorkspaceCLINoLeak610(t, out)
			}
			gitWorkspaceCLIUnchanged610(t, f, before)
		})
	}
}
