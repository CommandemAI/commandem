package e2e

// Execute the tracked hooks against an owned recording Go receiver. The
// receiver implements only the tiny dependency graph below; no Go compiler,
// provider, owner support directory or network is reached by these controls.
import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

type commitGoJobsResult struct {
	calls  [][]string
	code   int
	output string
	client bool
}

func commitGoJobsRunHook(t *testing.T, hook string, changed []string, extra map[string]string) commitGoJobsResult {
	t.Helper()
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("fixture cannot locate tracked hook")
	}
	script := filepath.Join(filepath.Dir(source), "..", "..", "scripts", "git-hooks", hook)
	if _, err := os.Stat(script); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for _, dir := range []string{"bin", "home", "tmp", "a", "b", "c", "unrelated", "scripts"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	log := filepath.Join(root, "go-argv.jsonl")
	client := filepath.Join(root, "client-check-ran")
	fake := `#!/usr/bin/env python3
import json, os, sys
args = sys.argv[1:]
if args[:1] == ['env']:
    defaults = {'GOCACHE': 'go-cache', 'GOMODCACHE': 'go-mod-cache', 'GOPATH': 'go-path'}
    if len(args) != 2 or args[1] not in defaults:
        raise SystemExit('INSTRUMENT_INVALID: unexpected owned Go env query')
    print(os.environ.get(args[1]) or os.path.join(os.environ['HOME'], defaults[args[1]]))
    raise SystemExit(0)
with open(os.environ['COMMANDEM_OWNED_GO_LOG'], 'a') as out:
    out.write(json.dumps(args) + '\n')
if not args or args[0] not in ('list', 'vet', 'test'):
    raise SystemExit('INSTRUMENT_INVALID: unexpected owned Go subcommand')
if args[0] == os.environ.get('COMMANDEM_OWNED_GO_FAIL'):
    print('OWNED_GO_FAILURE command=' + args[0] + ' exit=61', file=sys.stderr)
    raise SystemExit(61)
if args[0] == 'list':
    if '-deps' in args:
        print('github.com/CommandemAI/commandem/internal/contract/gen')
        print('example.invalid/owned/a')
    elif args[-1] == './...':
        print('example.invalid/owned/a')
        print('example.invalid/owned/b example.invalid/owned/a')
        print('example.invalid/owned/c')
    elif args[-1] in ('./a', './b', './c', './unrelated'):
        print('example.invalid/owned/' + args[-1][2:])
    else:
        raise SystemExit('INSTRUMENT_INVALID: unexpected owned Go list target')
`
	// Contract guard filters its dependency graph to the real module prefix.
	// Use that same prefix for all three graph rows and package resolutions.
	fake = strings.ReplaceAll(fake, "example.invalid/owned/", "github.com/CommandemAI/commandem/")
	if err := os.WriteFile(filepath.Join(root, "bin", "go"), []byte(fake), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "scripts", "check_contract_clients.py"), []byte(
		"import os\nwith open(os.environ['COMMANDEM_OWNED_CLIENT_MARK'], 'x') as f: f.write('checked\\n')\n"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", append([]string{script}, changed...)...)
	cmd.Dir = root
	cmd.WaitDelay = time.Second
	cmd.Env = []string{
		"PATH=" + filepath.Join(root, "bin") + ":/usr/bin:/bin:/usr/sbin:/sbin",
		"HOME=" + filepath.Join(root, "home"), "TMPDIR=" + filepath.Join(root, "tmp"),
		"COMMANDEM_OWNED_GO_LOG=" + log, "COMMANDEM_OWNED_CLIENT_MARK=" + client,
	}
	for key, value := range extra {
		cmd.Env = append(cmd.Env, key+"="+value)
	}
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	err := cmd.Run()
	if ctx.Err() != nil {
		t.Fatalf("INSTRUMENT_INVALID: owned hook exceeded bound: %s", output.String())
	}
	code := 0
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatalf("INSTRUMENT_INVALID: could not start owned hook: %v", err)
		}
		code = exit.ExitCode()
	}
	var calls [][]string
	raw, readErr := os.ReadFile(log)
	if readErr != nil && !os.IsNotExist(readErr) {
		t.Fatal(readErr)
	}
	for _, line := range bytes.Split(raw, []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		var call []string
		if err := json.Unmarshal(line, &call); err != nil {
			t.Fatalf("INSTRUMENT_INVALID: invalid owned argv: %v", err)
		}
		calls = append(calls, call)
	}
	_, clientErr := os.Stat(client)
	return commitGoJobsResult{calls: calls, code: code, output: output.String(), client: clientErr == nil}
}

func commitGoJobsCheckCap(t *testing.T, calls [][]string, want string) {
	t.Helper()
	if len(calls) == 0 {
		t.Fatal("INSTRUMENT_INVALID: expected actual owned Go delivery, got none")
	}
	for _, call := range calls {
		var got []string
		for i := 1; i < len(call); i++ {
			switch {
			case call[i] == "-p":
				if i+1 == len(call) {
					t.Fatalf("incomplete -p flag: %q", call)
				}
				got = append(got, call[i+1])
				i++
			case strings.HasPrefix(call[i], "-p="):
				got = append(got, strings.TrimPrefix(call[i], "-p="))
			}
		}
		if !reflect.DeepEqual(got, []string{want}) {
			t.Errorf("GO_JOBS_NOT_BOUND: actual argv=%q p=%q want exactly %q", call, got, want)
		}
	}
}

func commitGoJobsTargets(calls [][]string, verb string) []string {
	var targets []string
	for _, call := range calls {
		if len(call) == 0 || call[0] != verb {
			continue
		}
		for _, arg := range call[1:] {
			if strings.HasPrefix(arg, "github.com/CommandemAI/commandem/") || arg == "./..." || arg == "./internal/contract/..." {
				targets = append(targets, arg)
			}
		}
	}
	return targets
}

func TestHookCommitGoJobsBindPackageJobsWithoutChangingSelection(t *testing.T) {
	for _, tc := range []struct {
		name, hook, verb string
		changed          []string
		targets          []string
		client           bool
	}{
		{"vet_scoped", "go-vet-changed.sh", "vet", []string{"a/a.go"}, []string{"github.com/CommandemAI/commandem/a", "github.com/CommandemAI/commandem/b"}, false},
		{"vet_full_fallback", "go-vet-changed.sh", "vet", nil, []string{"./..."}, false},
		{"contract_scoped", "contract-guard.sh", "test", []string{"a/a.go"}, []string{"./internal/contract/..."}, true},
		{"contract_full_fallback", "contract-guard.sh", "test", nil, []string{"./internal/contract/..."}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := commitGoJobsRunHook(t, tc.hook, tc.changed, nil)
			if r.code != 0 || r.client != tc.client || !reflect.DeepEqual(commitGoJobsTargets(r.calls, tc.verb), tc.targets) {
				t.Fatalf("owned selection changed: code=%d calls=%q client=%t output=%s", r.code, r.calls, r.client, r.output)
			}
			commitGoJobsCheckCap(t, r.calls, "4")
		})
	}
	for _, hook := range []string{"go-vet-changed.sh", "contract-guard.sh"} {
		for _, setting := range []struct {
			name string
			env  map[string]string
			want string
		}{
			{"explicit_quiet", map[string]string{"COMMANDEM_GO_JOBS": "2"}, "2"},
			{"lower_goflags", map[string]string{"COMMANDEM_GO_JOBS": "4", "GOFLAGS": "-p=1"}, "1"},
		} {
			t.Run(hook+"_"+setting.name, func(t *testing.T) {
				r := commitGoJobsRunHook(t, hook, []string{"a/a.go"}, setting.env)
				if r.code != 0 {
					t.Fatalf("valid quiet override refused: %d %s", r.code, r.output)
				}
				commitGoJobsCheckCap(t, r.calls, setting.want)
			})
		}
	}
}

func TestHookCommitGoJobsPreserveFallbackAndFailure(t *testing.T) {
	r := commitGoJobsRunHook(t, "go-vet-changed.sh", []string{"a/a.go"}, map[string]string{"COMMANDEM_OWNED_GO_FAIL": "list"})
	if r.code != 0 || !reflect.DeepEqual(commitGoJobsTargets(r.calls, "vet"), []string{"./..."}) {
		t.Fatalf("failed package discovery did not fall back to full vet: %+v", r)
	}
	commitGoJobsCheckCap(t, r.calls, "4")
	for _, tc := range []struct {
		hook, fail string
		code       int
	}{
		{"go-vet-changed.sh", "vet", 61},
		{"contract-guard.sh", "test", 1}, // Existing aggregate gate preserves nonzero, not the nested exit.
	} {
		t.Run(tc.hook, func(t *testing.T) {
			r := commitGoJobsRunHook(t, tc.hook, nil, map[string]string{"COMMANDEM_OWNED_GO_FAIL": tc.fail})
			if r.code != tc.code || !strings.Contains(r.output, "OWNED_GO_FAILURE command="+tc.fail+" exit=61") {
				t.Fatalf("real hook lost owned failure61: code=%d output=%s", r.code, r.output)
			}
			if tc.hook == "contract-guard.sh" && !r.client {
				t.Fatal("contract gate must still run the client check after Go failure")
			}
			commitGoJobsCheckCap(t, r.calls, "4")
		})
	}
}

func TestHookCommitGoJobsRefuseInvalidJobsBeforeAnyGo(t *testing.T) {
	for _, hook := range []string{"go-vet-changed.sh", "contract-guard.sh"} {
		for _, value := range []string{"0", "-1", "not-an-integer"} {
			t.Run(hook+"_"+value, func(t *testing.T) {
				r := commitGoJobsRunHook(t, hook, nil, map[string]string{"COMMANDEM_GO_JOBS": value})
				if r.code == 0 || len(r.calls) != 0 || r.client || !strings.Contains(r.output, "COMMANDEM_GO_JOBS") {
					t.Fatalf("INVALID_JOBS_STARTED_GO: value=%q code=%d calls=%q client=%t output=%s", value, r.code, r.calls, r.client, r.output)
				}
			})
		}
	}
}
