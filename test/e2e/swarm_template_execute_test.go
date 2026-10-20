package e2e

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// A standalone owned Python receiver avoids reentering E2E TestMain (which
// builds the CLI). It parses the real adapter argv, observes queue/swarm state
// BEFORE successful output, and has no provider/network implementation.
const swarmExecutionE2EFake = `import json,os,sys,pathlib,hashlib
root=pathlib.Path(sys.argv[1]);args=sys.argv[2:];state=root/'support'/'commandem';cwd=pathlib.Path.cwd()
assert root.is_absolute() and os.environ['COMMANDEM_HOME']==str(state)
assert str(cwd).startswith(str(root.resolve())+os.sep)
i=len(args)-2
assert args[i]=='--'
prompt=args[i+1]
q=json.loads((state/'agents.json').read_text());rs=[r for r in q['runs'] if r['phase']=='executing' and r['task'] in prompt]
assert len(rs)==1
r=rs[0];s=json.loads((state/'swarms'/(r['swarm_id']+'.json')).read_text());ws=[w for w in s['workers'] if w['id']==r['swarm_worker'] and w.get('run_id')==r['run_id'] and w['state']=='launched'];assert len(ws)==1
w={'args':args,'prompt':prompt,'cwd':str(cwd),'ref':s.get('template'),'run_id':r['run_id'],'worker_id':r['swarm_worker'],'queue_before':True,'swarm_before':True,'pid':os.getpid(),'script_sha256':hashlib.sha256(open(__file__,'rb').read()).hexdigest(),'python_sha256':hashlib.sha256(open(sys.executable,'rb').read()).hexdigest(),'actual_global_scope':os.environ.get('COMMANDEM_ALL_WORKSPACES','')}
fd=os.open(root/'actual.json',os.O_WRONLY|os.O_CREAT|os.O_EXCL,0o600)
with os.fdopen(fd,'w') as f:json.dump(w,f)
print(json.dumps({'type':'result','subtype':'success','result':'AUTOPILOT_DONE','session_id':'owned-e2e','total_cost_usd':0.01}))
`

func TestSwarmTemplateExecuteBinaryDelivery(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX owned Python adapter fixture; Windows foreground runtime unqualified")
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("Python 3 is required for the owned Swarm E2E receiver fixture")
	}
	c, env, state, _ := swarmTemplateE2EFixture(t)
	// E2E's minimal baseEnv excludes owner provider keys, support and profiles.
	// Override TMPDIR to keep the shared core's throwaway worktrees in this root.
	tmp := filepath.Join(c.home, "tmp")
	if err := os.Mkdir(tmp, 0700); err != nil {
		t.Fatal(err)
	}
	pythonBytes, err := os.ReadFile(python)
	if err != nil || len(pythonBytes) == 0 {
		t.Fatal("INVALID_S8E_PYTHON_IDENTITY", err)
	}
	pythonSHA := fmt.Sprintf("%x", sha256.Sum256(pythonBytes)) // explicit chosen executable, never vendor lookup
	script := filepath.Join(c.home, "receiver.py")
	swarmTemplateE2EWrite(t, script, swarmExecutionE2EFake)
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
	wrapper := filepath.Join(c.home, "claude-owned")
	swarmTemplateE2EWrite(t, wrapper, "#!/bin/sh\nexec "+quote(python)+" "+quote(script)+" "+quote(c.home)+" \"$@\"\n")
	if err = os.Chmod(wrapper, 0700); err != nil {
		t.Fatal(err)
	}
	env = append(env, "COMMANDEM_CLAUDE_BIN="+wrapper, "COMMANDEM_AGENT_MEM_MB=0", "COMMANDEM_NO_STASH_GUARD=1", "TMPDIR="+tmp, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	project := filepath.Join(c.home, "project")
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.name=fixture", "-c", "user.email=fixture@users.noreply.github.com", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-qm", "fixture"}} {
		cmd := exec.Command("git", append([]string{"-C", project}, args...)...)
		cmd.Env = append(baseEnv(c.home), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal("INVALID_S8E_GIT", err, string(out))
		}
	}
	raw := "name='binary-foreground'\n[params]\n\"--json\"={default='safe'}\n[caps]\nmax_turns=1\nfanout=1\nmax_budget_usd=1\n[targets]\nprojects=['Fixture']\n[task]\ntext=\"delivered binary task with 'quotes'; opaque={{--json}}\"\n[routing]\nagent='claude'\nrole='worker'\nmodel='owned-model'\n"
	source := filepath.Join(c.home, "foreground.toml")
	swarmTemplateE2EWrite(t, source, raw)
	out, se, code := c.runEnv(env, "swarm", "template", "save", "binary-foreground", "--file", source, "--json")
	if code != 0 {
		t.Fatal(code, out, se)
	}
	// A plain preview must not dispatch even though static capability is present.
	out, se, code = c.runEnv(env, "swarm", "run", "binary-foreground", "--json")
	if code != 0 {
		t.Fatal(code, out, se)
	}
	plan := swarmTemplateE2EEnvelope(t, out, "swarm_plan")
	if plan["execution_available"] != true {
		t.Fatal(plan)
	}
	if _, err = os.Stat(filepath.Join(c.home, "actual.json")); !os.IsNotExist(err) {
		t.Fatal("preview dispatched")
	}
	for _, marker := range []string{"COMMANDEM_AGENT_RUN=1", "COMMANDEM_PLUGIN=1"} {
		refusalEnv := append(append([]string(nil), env...), marker)
		out, se, code = c.runEnv(refusalEnv, "swarm", "run", "binary-foreground", "--execute", "--yes", "--json")
		if code == 0 || out != "" {
			t.Fatal("actual startup marker failed", marker, code, out, se)
		}
		if _, err = os.Stat(filepath.Join(c.home, "actual.json")); !os.IsNotExist(err) {
			t.Fatal("actual startup marker dispatched")
		}
	}
	out, se, code = c.runEnv(env, "swarm", "run", "binary-foreground", "--param=--json=fixture", "--json")
	if code != 0 || !strings.Contains(out, "opaque=fixture") {
		t.Fatal("INVALID_TYPED_PARAM_FIXTURE", code, out, se)
	}
	t.Run("post_separator_refusal", func(t *testing.T) {
		before := swarmExecutionE2EState(t, state)
		out, se, code := c.runEnv(env, "swarm", "run", "binary-foreground", "--execute", "--yes", "--json", "--", "--all-workspaces")
		after := swarmExecutionE2EState(t, state)
		if !reflect.DeepEqual(before, after) {
			t.Error("post-separator refusal changed queue/swarm state")
		}
		actualPath := filepath.Join(c.home, "actual.json")
		bad, readErr := os.ReadFile(actualPath)
		if code == 0 || readErr == nil {
			t.Errorf("POST_SEPARATOR_UNINTENDED_DISPATCH code=%d actual_fake=%t out=%s stderr=%s actual=%s", code, readErr == nil, out, se, string(bad))
		}
		if readErr == nil {
			if err := os.Rename(actualPath, filepath.Join(c.home, "post-separator-actual.json")); err != nil {
				t.Fatal(err)
			}
		}
	})
	t.Run("required_operand_refusal", func(t *testing.T) {
		before := swarmExecutionE2EState(t, state)
		out, se, code := c.runEnv(env, "swarm", "run", "binary-foreground", "--execute", "--yes", "--param", "--all-workspaces", "--json=true")
		after := swarmExecutionE2EState(t, state)
		if !reflect.DeepEqual(before, after) {
			t.Error("required-operand refusal changed queue/swarm state")
		}
		path := filepath.Join(c.home, "actual.json")
		bad, readErr := os.ReadFile(path)
		if code == 0 || readErr == nil {
			t.Errorf("REQUIRED_OPERAND_UNINTENDED_DISPATCH code=%d actual_fake=%t out=%s stderr=%s actual=%s", code, readErr == nil, out, se, string(bad))
		}
		if readErr == nil {
			if err := os.Rename(path, filepath.Join(c.home, "required-operand-actual.json")); err != nil {
				t.Fatal(err)
			}
		}
	})
	out, se, code = c.runEnv(env, "swarm", "run", "binary-foreground", "--execute", "--yes", "--json")
	if code != 0 {
		t.Fatal(code, out, se)
	}
	value := swarmTemplateE2EEnvelope(t, out, "swarm_execution")
	if value["swarm_id"] == "" {
		t.Fatal(value)
	}
	b, err := os.ReadFile(filepath.Join(c.home, "actual.json"))
	if err != nil {
		t.Fatal("INVALID_S8E_NO_ACTUAL", err)
	}
	var actual map[string]any
	if err = json.Unmarshal(b, &actual); err != nil {
		t.Fatal(err)
	}
	if actual["python_sha256"] != pythonSHA || actual["script_sha256"] != fmt.Sprintf("%x", sha256.Sum256([]byte(swarmExecutionE2EFake))) {
		t.Fatal("receiver identity changed", actual)
	}
	if !strings.Contains(actual["prompt"].(string), "delivered binary task with 'quotes'") || actual["queue_before"] != true || actual["swarm_before"] != true || actual["run_id"] == "" {
		t.Fatal(actual)
	}
	ref := actual["ref"].(map[string]any)
	want := fmt.Sprintf("%x", sha256.Sum256([]byte(raw)))
	if ref["revision"] != want || ref["version"] != float64(1) {
		t.Fatal(ref)
	}
	b, err = os.ReadFile(filepath.Join(state, "agents.json"))
	if err != nil || !strings.Contains(string(b), actual["run_id"].(string)) {
		t.Fatal("actual run not retained", err)
	}

	t.Run("actual_global_bypass", func(t *testing.T) {
		if err := os.Rename(filepath.Join(c.home, "actual.json"), filepath.Join(c.home, "ordinary-actual.json")); err != nil {
			t.Fatal(err)
		}
		out, se, code := c.runEnv(env, "--all-workspaces", "swarm", "run", "binary-foreground", "--execute", "--yes", "--json")
		if code != 0 {
			t.Fatal("real global scope bypass refused", code, out, se)
		}
		b, err := os.ReadFile(filepath.Join(c.home, "actual.json"))
		if err != nil {
			t.Fatal("INVALID_GLOBAL_FAKE_DELIVERY", err)
		}
		var a map[string]any
		if err = json.Unmarshal(b, &a); err != nil || a["actual_global_scope"] != "1" {
			t.Fatal("global bypass was not actually delivered", err, string(b))
		}
	})
}
func TestSwarmTemplateExecuteBinaryParsingRefusals(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"run", "missing", "--execute=false", "--yes"}, {"run", "missing", "--execute", "--json"}, {"run", "missing", "--execute", "--yes", "--detach=false"}, {"run", "missing", "--execute=invalid"}, {"run", "missing", "--execute", "--yes", "--force"}} {
		c, env, _, marker := swarmTemplateE2EFixture(t)
		out, _, code := c.runEnv(env, append([]string{"swarm"}, args...)...)
		if code == 0 || out != "" {
			t.Fatal(args, code, out)
		}
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Fatal("refusal called vendor fake", args)
		}
	}
}

// Only dispatch authorities are compared: ordinary true-execution startup may
// still write preferences/logs. These malformed invocations must create no run
// or swarm, independently of whether a fake happened to reach its output.
func swarmExecutionE2EState(t *testing.T, state string) map[string]string {
	t.Helper()
	m := map[string]string{}
	b, err := os.ReadFile(filepath.Join(state, "agents.json"))
	if err == nil {
		m["agents.json"] = string(b)
	} else if !os.IsNotExist(err) {
		t.Fatal(err)
	}
	dir := filepath.Join(state, "swarms")
	err = filepath.WalkDir(dir, func(p string, e os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !e.IsDir() {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(state, p)
			m[rel] = string(b)
		}
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return m
}
