package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

const gitWorkspaceCLIFlag610 = "--inspect-git-workspace"

type gitWorkspaceCLIRequest610 struct {
	SchemaVersion int    `json:"schema_version"`
	Repository    string `json:"repository"`
	Branch        string `json:"branch"`
	Namespace     string `json:"namespace"`
}

// Use the existing TestMain private build, but do not use cli.run: these
// standalone fixtures retain actual HOME and isolate explicit support/provider
// homes instead. Git writes occur only during synthetic fixture preparation.
type gitWorkspaceCLI610 struct {
	t              *testing.T
	root, repo     string
	support, tools string
	git, gitLog    string
	tripwire       string
	request        gitWorkspaceCLIRequest610
}

func newGitWorkspaceCLI610(t *testing.T) *gitWorkspaceCLI610 {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal("Git unavailable: real CLI prerequisite fixture cannot be validated")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	logs := t.TempDir() // instrumentation writes must not alter the observed tree
	f := &gitWorkspaceCLI610{t: t, root: root, repo: filepath.Join(root, "private-repository-canary-610"),
		support: filepath.Join(root, "support"), tools: filepath.Join(root, "tools"), git: git,
		gitLog: filepath.Join(logs, "readonly-git-calls"), tripwire: filepath.Join(logs, "forbidden-call")}
	for _, dir := range []string{f.repo, f.support, f.tools, filepath.Join(root, "codex"), filepath.Join(root, "gemini"), filepath.Join(root, "receipts")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	f.request = gitWorkspaceCLIRequest610{1, f.repo, "private-branch-canary-610", "private-scope-canary-610"}
	f.write(filepath.Join(f.repo, f.request.Namespace, "private-file-canary-610.md"), []byte("PRIVATE_MANAGED_BODY_CANARY_610\n"))
	f.write(filepath.Join(f.repo, "unrelated.md"), []byte("UNRELATED_BODY_CANARY_610\n"))
	f.fixtureGit("init", "-b", f.request.Branch)
	f.fixtureGit("add", "--all")
	f.fixtureGit("commit", "-m", "Initialize synthetic inspection fixture")
	f.fixtureGit("config", "remote.origin.url", "https://SYNTHETIC_REMOTE_TOKEN_CANARY_610@example.invalid/private.git")
	for _, name := range []string{"collaboration.json", "collaboration-operations.json", "collaboration-watch-health.json"} {
		f.write(filepath.Join(f.support, name), []byte("{CORRUPT_PRIVATE_STATE_CANARY_610"))
	}
	for _, name := range []string{"claude", "codex", "gemini", "gh", "curl", "wget", "ssh", "git-remote-http", "git-remote-https", "ollama", "open", "osascript"} {
		f.write(filepath.Join(f.tools, name), []byte(fmt.Sprintf("#!/bin/sh\nprintf 'provider-or-network\\n' >> %q\nexit 97\n", f.tripwire)))
		if err := os.Chmod(filepath.Join(f.tools, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	// Parse a function-local argv copy and allow only the inspector's actual
	// read forms. The outer argv retains every protective -c/-C option.
	wrapper := fmt.Sprintf(`#!/bin/sh
fixture_refuse() { printf 'mutating-git\n' >> %q; exit 97; }
fixture_check_args() {
while [ $# -gt 0 ]; do
  case "$1" in
    -c|-C) shift; [ $# -gt 0 ] || fixture_refuse; shift ;;
    --no-optional-locks) shift ;;
    *) break ;;
  esac
done
[ $# -gt 0 ] || fixture_refuse
case "$1" in
  check-ref-format|rev-parse|show-ref|check-ignore|ls-files) ;;
  symbolic-ref)
    [ $# = 3 ] && [ "$2" = --quiet ] && [ "$3" = HEAD ] || fixture_refuse
    ;;
  config)
    [ $# = 4 ] && [ "$2" = --name-only ] && [ "$3" = --get-regexp ] || fixture_refuse
    ;;
  status)
    [ $# = 7 ] && [ "$2" = --porcelain=v1 ] && [ "$3" = -z ] && [ "$4" = --untracked-files=all ] && [ "$5" = --ignored=matching ] && [ "$6" = -- ] || fixture_refuse
    ;;
  *) fixture_refuse ;;
esac
printf '%%s\n' "$1" >> %q
}
fixture_check_args "$@" || exit $?
exec %q "$@"
`, f.tripwire, f.gitLog, f.git)
	f.write(filepath.Join(f.tools, "git"), []byte(wrapper))
	if err := os.Chmod(filepath.Join(f.tools, "git"), 0700); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *gitWorkspaceCLI610) write(path string, raw []byte) {
	f.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		f.t.Fatal(err)
	}
}

func (f *gitWorkspaceCLI610) env() []string {
	env := []string{"PATH=" + f.tools, "COMMANDEM_HOME=" + f.support, "COMMANDEM_NO_ROADMAP_AUTOSYNC=1",
		"COMMANDEM_CLAUDE_BIN=" + filepath.Join(f.tools, "claude"), "COMMANDEM_CODEX_BIN=" + filepath.Join(f.tools, "codex"),
		"COMMANDEM_GEMINI_BIN=" + filepath.Join(f.tools, "gemini"), "CODEX_HOME=" + filepath.Join(f.root, "codex"),
		"GEMINI_CLI_HOME=" + filepath.Join(f.root, "gemini"), "COMMANDEM_PRIVACY_RECEIPT_HOME=" + filepath.Join(f.root, "receipts"),
		"COMMANDEM_NO_DOTENV=1", "COMMANDEM_LANG=en"}
	if home, present := os.LookupEnv("HOME"); present {
		env = append(env, "HOME="+home) // preserve, never redirect the user's HOME
	}
	return env
}

func (f *gitWorkspaceCLI610) fixtureGit(args ...string) string {
	f.t.Helper()
	cmd := exec.Command(f.git, append([]string{"--no-optional-locks", "-c", "core.hooksPath=" + os.DevNull, "-C", f.repo}, args...)...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_NAME=Fixture", "GIT_COMMITTER_NAME=Fixture", "GIT_AUTHOR_EMAIL=fixture@users.noreply.github.com", "GIT_COMMITTER_EMAIL=fixture@users.noreply.github.com"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Fatalf("synthetic Git preparation %v failed: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (f *gitWorkspaceCLI610) run(input []byte, args ...string) (string, string, int) {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, args...)
	cmd.Env, cmd.Dir, cmd.Stdin = f.env(), f.repo, bytes.NewReader(input)
	var out, diagnostic bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &diagnostic
	err := cmd.Run()
	if ctx.Err() != nil {
		f.t.Fatal("bounded real CLI inspection timed out")
	}
	code := 0
	if exit, ok := err.(*exec.ExitError); ok {
		code = exit.ExitCode()
	} else if err != nil {
		f.t.Fatal(err)
	}
	return out.String(), diagnostic.String(), code
}

func (f *gitWorkspaceCLI610) unchanged(before map[string]collaborationFileModesEntry) {
	f.t.Helper()
	if !reflect.DeepEqual(before, collaborationFileModesTree(f.t, f.root)) {
		f.t.Fatal("real CLI changed fixture bytes, modes, mtimes, symlink targets, inventory or Git index")
	}
	if _, err := os.Stat(f.tripwire); !os.IsNotExist(err) {
		f.t.Fatal("provider/network/mutating-Git tripwire fired")
	}
}

func (f *gitWorkspaceCLI610) noGit() {
	f.t.Helper()
	if _, err := os.Stat(f.gitLog); !os.IsNotExist(err) {
		f.t.Fatal("early refusal reached Git")
	}
}

func (f *gitWorkspaceCLI610) contentFree(output string) {
	f.t.Helper()
	for _, value := range []string{f.root, f.request.Repository, f.request.Branch, f.request.Namespace,
		"private-file-canary-610.md", "PRIVATE_MANAGED_BODY_CANARY_610", "UNRELATED_BODY_CANARY_610", "CORRUPT_PRIVATE_STATE_CANARY_610",
		"SYNTHETIC_REMOTE_TOKEN_CANARY_610", "example.invalid", "PRIVATE_IMPORTED_CANARY_610"} {
		if value != "" && strings.Contains(output, value) {
			f.t.Fatal("real CLI output leaked supplied path/ref/content/configuration")
		}
	}
}

func gitWorkspaceCLIReport610(t *testing.T, output string) collabsync.GitWorkspaceInspection {
	t.Helper()
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal([]byte(output), &envelope); err != nil || len(envelope) != 4 || string(envelope["schema_version"]) != "1" || string(envelope["action"]) != `"preview"` || string(envelope["collaboration_sync"]) != "null" {
		t.Fatal("real CLI changed the exact standalone schema-1 preview envelope")
	}
	var report collabsync.GitWorkspaceInspection
	if err := json.Unmarshal(envelope["git_workspace"], &report); err != nil || report.SchemaVersion != 1 || report.Authentication != "unknown" || report.Synchronization != "unsupported" {
		t.Fatal("real CLI omitted the content-free prerequisite-only report")
	}
	return report
}

func (f *gitWorkspaceCLI610) packageReport() collabsync.GitWorkspaceInspection {
	f.t.Helper()
	r := f.request
	report, err := collabsync.InspectGitWorkspace(context.Background(), collabsync.GitWorkspaceRequest{Repository: r.Repository, Branch: r.Branch, Namespace: r.Namespace})
	if err != nil {
		f.t.Fatal(err)
	}
	return report
}

func TestGitWorkspaceInspectionCLIFileStdinCoreParityAndPlain(t *testing.T) {
	t.Parallel()
	for _, missing := range []bool{false, true} {
		t.Run(fmt.Sprintf("missing_namespace_%t", missing), func(t *testing.T) {
			t.Parallel()
			f := newGitWorkspaceCLI610(t)
			if missing {
				f.request.Namespace = "missing-private-scope-canary-610/notes"
			}
			raw := bindingSetupJSON(t, f.request)
			path := filepath.Join(f.root, "request.json")
			f.write(path, raw)
			before := collaborationFileModesTree(t, f.root)
			want := f.packageReport()
			stdin, diagnostic, code := f.run(raw, "sync", "collaboration", gitWorkspaceCLIFlag610, "-", "--json", "--dry-run=false")
			if code != 0 || diagnostic != "" {
				t.Fatalf("actual stdin inspection: exit=%d diagnostic=%s", code, diagnostic)
			}
			got := gitWorkspaceCLIReport610(t, stdin)
			file, diagnostic, code := f.run(nil, "sync", "collaboration", gitWorkspaceCLIFlag610, path, "--json", "--dry-run")
			if code != 0 || diagnostic != "" || file != stdin || !bytes.Equal(bindingSetupJSON(t, want), bindingSetupJSON(t, got)) || !got.LocalPrerequisite || got.NamespaceExists == missing {
				t.Fatal("actual file/stdin/core report or namespace-existence parity drifted")
			}
			f.contentFree(file)
			plain, diagnostic, code := f.run(raw, "sync", "collaboration", gitWorkspaceCLIFlag610, "-", "--json=false")
			if code != 0 || diagnostic != "" || !strings.HasPrefix(plain, "Git workspace prerequisite inspection\n") || !strings.Contains(plain, "authentication: unknown\n") || !strings.Contains(plain, "synchronization: unsupported\n") {
				t.Fatal("actual plain output hid prerequisite/auth/sync boundaries")
			}
			for _, limit := range want.Limitations {
				if !strings.Contains(plain, "  limit: "+limit+"\n") {
					t.Fatal("actual plain inspection omitted an existing core limitation")
				}
			}
			f.contentFree(plain)
			calls, err := os.ReadFile(f.gitLog)
			if err != nil || !bytes.Contains(calls, []byte("status\n")) || !bytes.Contains(calls, []byte("show-ref\n")) {
				t.Fatal("real CLI did not deliver actual read-only Git treatment")
			}
			f.unchanged(before)
		})
	}
}

func TestGitWorkspaceInspectionCLIBlockedAndUnrelatedDirtyParity(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"managed-dirty", "wrong-branch", "detached", "filter", "repository-alias", "managed-symlink", "unrelated-dirty"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			f := newGitWorkspaceCLI610(t)
			reason := "local_prerequisite_only"
			switch kind {
			case "managed-dirty":
				f.write(filepath.Join(f.repo, f.request.Namespace, "private-file-canary-610.md"), []byte("PRIVATE_IMPORTED_CANARY_610"))
				reason = "namespace_not_clean"
			case "wrong-branch":
				f.fixtureGit("branch", "other-private-branch-canary-610")
				f.request.Branch = "other-private-branch-canary-610"
				reason = "branch_not_checked_out"
			case "detached":
				f.fixtureGit("checkout", "--detach", "HEAD")
				reason = "repository_detached"
			case "filter":
				f.fixtureGit("config", "filter.fixture.clean", filepath.Join(f.tools, "curl"))
				reason = "repository_executable_filter"
			case "repository-alias":
				alias := filepath.Join(f.root, "repository-alias")
				if err := os.Symlink(f.repo, alias); err != nil {
					t.Fatal(err)
				}
				f.request.Repository = alias
				reason = "repository_path_invalid"
			case "managed-symlink":
				if err := os.Symlink("../unrelated.md", filepath.Join(f.repo, f.request.Namespace, "alias.md")); err != nil {
					t.Fatal(err)
				}
				reason = "namespace_unsafe"
			case "unrelated-dirty":
				f.write(filepath.Join(f.repo, "unrelated.md"), []byte("PRIVATE_IMPORTED_CANARY_610"))
				f.write(filepath.Join(f.repo, "outside-untracked.md"), []byte("UNRELATED_BODY_CANARY_610"))
			}
			before := collaborationFileModesTree(t, f.root)
			want := f.packageReport()
			out, diagnostic, code := f.run(bindingSetupJSON(t, f.request), "sync", "collaboration", gitWorkspaceCLIFlag610, "-", "--json")
			if code != 0 || diagnostic != "" {
				t.Fatalf("actual blocked report disappeared: exit=%d diagnostic=%s", code, diagnostic)
			}
			got := gitWorkspaceCLIReport610(t, out)
			if got.Reason != reason || !bytes.Equal(bindingSetupJSON(t, got), bindingSetupJSON(t, want)) || got.LocalPrerequisite != (kind == "unrelated-dirty") {
				t.Fatal("actual binary did not preserve the core's meaningful blocked/healthy distinction")
			}
			f.contentFree(out)
			f.unchanged(before)
		})
	}
}

func TestGitWorkspaceInspectionCLIChangedFlagsAndRoutingPrecedeInput(t *testing.T) {
	t.Parallel()
	for _, extra := range []string{"--apply-local-markdown=", "--preview-binding-removal=", "--preview-saved-local-markdown-comment=", "--approve-digest=", "--apply-migration=false", "--inspect-obsidian-vault=", "--connection-profile=", "--preview-task="} {
		t.Run(extra, func(t *testing.T) {
			t.Parallel()
			f := newGitWorkspaceCLI610(t)
			before := collaborationFileModesTree(t, f.root)
			out, diagnostic, code := f.run(nil, "sync", "collaboration", gitWorkspaceCLIFlag610, "PRIVATE_IMPORTED_CANARY_610-nonexistent-input", extra)
			name, _, _ := strings.Cut(strings.TrimPrefix(extra, "--"), "=")
			cause := "commandem: --" + name + " is not used by standalone Git workspace inspection\n"
			if name == "preview-task" {
				cause = "commandem: --preview-task is only used with sync planning\n"
			}
			if code != 2 || out != "" || diagnostic != cause {
				t.Fatalf("Changed-flag refusal must precede input: exit=%d diagnostic=%s", code, diagnostic)
			}
			f.noGit()
			f.unchanged(before)
		})
	}
	for _, args := range [][]string{
		{"sync", "planning", gitWorkspaceCLIFlag610, "PRIVATE_IMPORTED_CANARY_610"},
		{"sync", "notion", gitWorkspaceCLIFlag610, "PRIVATE_IMPORTED_CANARY_610"},
		{"sync", "linear", gitWorkspaceCLIFlag610, "PRIVATE_IMPORTED_CANARY_610"},
		{"sync", "collaboration", gitWorkspaceCLIFlag610 + "="},
		{"sync", "collaboration", gitWorkspaceCLIFlag610, "PRIVATE_IMPORTED_CANARY_610", "extra"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			f := newGitWorkspaceCLI610(t)
			before := collaborationFileModesTree(t, f.root)
			out, diagnostic, code := f.run(nil, args...)
			if code != 2 || out != "" || diagnostic == "" || strings.Contains(diagnostic, "cannot open") {
				t.Fatal("wrong target/blank path/extra arguments reached input instead of early refusal")
			}
			f.contentFree(diagnostic)
			f.noGit()
			f.unchanged(before)
		})
	}
}

func TestGitWorkspaceInspectionCLIStrictInputsAreContentFreeAndPreGit(t *testing.T) {
	t.Parallel()
	f := newGitWorkspaceCLI610(t)
	raw := bindingSetupJSON(t, f.request)
	controls := []struct {
		name  string
		raw   []byte
		cause string
	}{
		{"missing", []byte(`{"schema_version":1,"branch":"PRIVATE_IMPORTED_CANARY_610","namespace":"notes"}`), "requires repository, branch and namespace strings"},
		{"null", bytes.Replace(raw, bindingSetupJSON(t, f.request.Repository), []byte("null"), 1), "requires repository, branch and namespace strings"},
		{"wrong type", bytes.Replace(raw, bindingSetupJSON(t, f.request.Repository), []byte("42"), 1), "does not match its required schema"},
		{"future schema", bytes.Replace(raw, []byte(`"schema_version":1`), []byte(`"schema_version":2`), 1), "unsupported Git workspace inspection request schema"},
		{"case alias", bytes.Replace(raw, []byte(`"branch"`), []byte(`"Branch"`), 1), "does not match its required schema"},
		{"unknown", append([]byte(`{"PRIVATE_IMPORTED_CANARY_610":true,`), raw[1:]...), "does not match its required schema"},
		{"duplicate escaped", append([]byte(`{"\u0062ranch":"PRIVATE_IMPORTED_CANARY_610",`), raw[1:]...), "duplicate object members"},
		{"UTF8", bytes.Replace(raw, []byte(f.request.Branch), []byte{0xff}, 1), "must be valid UTF-8"},
		{"surrogate", bytes.Replace(raw, []byte(f.request.Branch), []byte(`PRIVATE_IMPORTED_CANARY_610\ud800`), 1), "malformed Unicode escapes"},
		{"trailing", append(append([]byte{}, raw...), []byte(` {"PRIVATE_IMPORTED_CANARY_610":true}`)...), "one strict JSON object"},
		{"depth", []byte(`{"private":` + strings.Repeat("[", 65) + "0" + strings.Repeat("]", 65) + "}"), "exceeds its nesting limit"},
		{"oversize", append(append([]byte{}, raw...), bytes.Repeat([]byte(" "), (2<<20)+1-len(raw))...), "exceeds 2097152 bytes"},
	}
	for _, control := range controls {
		t.Run(control.name, func(t *testing.T) {
			for _, outputFlag := range []string{"--json", "--json=false"} {
				before := collaborationFileModesTree(t, f.root)
				out, diagnostic, code := f.run(control.raw, "sync", "collaboration", gitWorkspaceCLIFlag610, "-", outputFlag)
				if code != 1 || out != "" || !strings.Contains(diagnostic, control.cause) {
					t.Fatalf("real strict %s refusal: exit=%d diagnostic=%s", control.name, code, diagnostic)
				}
				f.contentFree(diagnostic)
				f.noGit()
				f.unchanged(before)
			}
		})
	}
	// The inclusive input bound needs a healthy opposite control, not merely
	// an oversized refusal that might instead be a schema failure.
	inclusive := append(append([]byte{}, raw...), bytes.Repeat([]byte(" "), (2<<20)-len(raw))...)
	before := collaborationFileModesTree(t, f.root)
	out, diagnostic, code := f.run(inclusive, "sync", "collaboration", gitWorkspaceCLIFlag610, "-", "--json")
	if code != 0 || diagnostic != "" || !gitWorkspaceCLIReport610(t, out).LocalPrerequisite {
		t.Fatal("real CLI rejected the valid inclusive two-MiB input")
	}
	f.unchanged(before)
}

func TestGitWorkspaceInspectionCLITripwireAndTreeWitnessDiscriminate(t *testing.T) {
	t.Parallel()
	f := newGitWorkspaceCLI610(t)
	witnessBefore := collaborationFileModesTree(t, f.root)
	for _, arguments := range [][]string{
		{"codex"}, {"curl"}, {"git", "add", "--all"},
		{"git", "symbolic-ref", "HEAD", "refs/heads/fixture-substitution"},
		{"git", "config", "fixture.setting", "fixture-value"},
		{"git", "status", "--porcelain=v1", "-z"},
	} {
		// Resolve the available tool through the exact child PATH, not only an
		// absolute fixture path that could bypass the provider lookup witness.
		cmd := exec.Command("/bin/sh", append([]string{"-c", `"$@"`, "inspection-tripwire-control"}, arguments...)...)
		cmd.Env, cmd.Dir = f.env(), f.repo
		err := cmd.Run()
		if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 97 {
			t.Fatalf("known forbidden-call witness did not return actual exit 97: args=%v err=%v", arguments, err)
		}
		if marker, err := os.ReadFile(f.tripwire); err != nil || len(marker) == 0 {
			t.Fatal("available provider/network/mutating-Git fixture failed to record a real call")
		}
		if err := os.Remove(f.tripwire); err != nil {
			t.Fatal(err)
		}
		f.noGit()
		f.unchanged(witnessBefore)
	}
	path := filepath.Join(f.repo, "unrelated.md")
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	before := collaborationFileModesTree(t, f.root)
	f.write(path, []byte("DELIBERATE_PRIVATE_MUTATION_CONTROL_610"))
	if reflect.DeepEqual(before, collaborationFileModesTree(t, f.root)) {
		t.Fatal("no-write tree witness failed to detect known mutation")
	}
	f.write(path, original)
	before = collaborationFileModesTree(t, f.root)
	out, diagnostic, code := f.run(bindingSetupJSON(t, f.request), "sync", "collaboration", gitWorkspaceCLIFlag610, "-", "--json")
	if code != 0 || diagnostic != "" || !gitWorkspaceCLIReport610(t, out).LocalPrerequisite {
		t.Fatal("healthy real CLI control failed after witness calibration")
	}
	f.unchanged(before)
}
