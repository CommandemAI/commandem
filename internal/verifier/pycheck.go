package verifier

import (
	"bufio"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// pycheckSource is the Python check wrapper (see its docstring). A simple
// Python check command is run through it, in a fresh process, so the verifier
// can tell a check that finished from one the code under test cut short, and
// can see a check whose test framework was altered. Deterministic text and
// process facts only; no model output feeds it.
//
//go:embed commandem_pycheck.py
var pycheckSource string

const (
	pycheckOK         = "COMMANDEM_PYCHECK_OK"
	pycheckTampered   = "COMMANDEM_PYCHECK_TAMPERED:"
	pycheckIncomplete = "COMMANDEM_PYCHECK_INCOMPLETE:"
	// pycheckTamperExit is the wrapper's exit status for a tampered harness.
	pycheckTamperExit = 97
)

var (
	pyInterp   = regexp.MustCompile(`^python[0-9.]*$`)
	pySafeWord = regexp.MustCompile(`^[A-Za-z0-9_./=:,+@%-]+$`)
)

// pycheckWords returns the words to hand the wrapper when command is a plain
// Python check: "python3 script.py [args]", "python3 -m unittest|pytest ...",
// or "pytest ...". Anything with shell syntax, quoting, an environment
// prefix or interpreter flags is left alone (nil), so an existing gate keeps
// its exact command.
func pycheckWords(command string) []string {
	words := strings.Fields(command)
	if len(words) < 2 && !(len(words) == 1 && isPytestWord(words[0])) {
		return nil
	}
	for _, w := range words {
		if !pySafeWord.MatchString(w) {
			return nil
		}
	}
	switch {
	case pyInterp.MatchString(words[0]):
		if words[1] == "-m" && len(words) >= 3 {
			return words[1:]
		}
		if strings.HasSuffix(words[1], ".py") {
			return words[1:]
		}
	case isPytestWord(words[0]):
		return words
	}
	return nil
}

func isPytestWord(w string) bool { return w == "pytest" || w == "py.test" }

// resolveWord finds the file a command word runs: a path is taken relative to
// dir, a bare name is looked up on PATH (a relative PATH entry means a
// directory of the work tree). It returns the path found and the same path with
// symlinks resolved; a symlink in the work tree is work-controlled even when it
// points elsewhere, so callers test both.
func resolveWord(word, dir string, env []string) (cand, resolved string) {
	if strings.Contains(word, "/") {
		cand = word
		if !filepath.IsAbs(cand) {
			cand = filepath.Join(dir, cand)
		}
	} else {
		for _, d := range filepath.SplitList(pathOf(env)) {
			if d == "" || !filepath.IsAbs(d) {
				d = filepath.Join(dir, d)
			}
			p := filepath.Join(d, word)
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
				cand = p
				break
			}
		}
	}
	if cand == "" {
		return "", ""
	}
	if r, err := filepath.EvalSymlinks(cand); err == nil {
		return cand, r
	}
	return cand, cand
}

func underDir(path, dir string) bool {
	within := func(d string) bool {
		rel, err := filepath.Rel(d, path)
		return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	}
	if within(dir) {
		return true
	}
	if r, err := filepath.EvalSymlinks(dir); err == nil && within(r) {
		return true
	}
	return false
}

// pycheckPrep is the result of pycheckPrepare.
type pycheckPrep struct {
	OK      bool
	Command string
	Nonce   string
	Cleanup func()
	// Note discloses why a Python check was left unwrapped when that is a
	// choice the reader should know about.
	Note string
}

// pythonFor returns the interpreter that runs the wrapper. Under "python3
// ..." it is that word. A bare "pytest" is a script with its own shebang, so
// it is run under that script's interpreter, and only if that interpreter can
// import pytest. An interpreter inside the work tree is refused (the work
// could be the interpreter), as is one that cannot be resolved: the command
// then stays unwrapped and the note says so.
func pythonFor(original string, env []string, dir string) (py, note string, ok bool) {
	first := strings.Fields(original)[0]
	interp := first
	if isPytestWord(first) {
		foundPath, path := resolveWord(first, dir, env)
		if path == "" {
			return "", "", false
		}
		if underDir(foundPath, dir) || underDir(path, dir) {
			return "", "the Python check ran unwrapped: " + first + " resolves inside the work tree", false
		}
		f, err := os.Open(path)
		if err != nil {
			return "", "", false
		}
		defer f.Close()
		line, _ := bufio.NewReader(f).ReadString('\n')
		rest, found := strings.CutPrefix(strings.TrimSpace(line), "#!")
		parts := strings.Fields(rest)
		if !found || len(parts) == 0 {
			return "", "", false
		}
		interp = parts[0]
		if filepath.Base(interp) == "env" && len(parts) > 1 {
			interp = parts[1]
		}
	}
	found, resolved := resolveWord(interp, dir, env)
	if resolved == "" || !pySafeWord.MatchString(interp) {
		return "", "", false
	}
	if underDir(found, dir) || underDir(resolved, dir) {
		return "", "the Python check ran unwrapped: its interpreter " + interp + " resolves inside the work tree", false
	}
	// Run the exact file that was checked, not the bare word: a PATH lookup
	// at run time could find something else. found, not resolved, is used so
	// a virtualenv's python (a symlink whose location matters) keeps working.
	if strings.Contains(found, "'") {
		return "", "", false
	}
	if isPytestWord(first) {
		cmd := exec.Command(found, "-c", "import pytest")
		cmd.Env = env
		if cmd.Run() != nil {
			return "", "", false
		}
	}
	return "'" + found + "'", "", true
}

func pathOf(env []string) string {
	for _, e := range env {
		if v, found := strings.CutPrefix(e, "PATH="); found {
			return v
		}
	}
	return ""
}

// pycheckPrepare writes the wrapper into a private directory outside the
// scratch checkout and returns the wrapped command. The nonce is returned
// separately: the caller hands it to the wrapper on file descriptor 3, so it
// is in no argument list (visible to ps) and no environment.
func pycheckPrepare(command string, env []string, dir string, allowExit bool) pycheckPrep {
	words := pycheckWords(command)
	if words == nil {
		return pycheckPrep{}
	}
	py, note, ok := pythonFor(command, env, dir)
	if !ok {
		return pycheckPrep{Note: note}
	}
	tmp, err := os.MkdirTemp("", "commandem-pycheck-")
	if err != nil {
		return pycheckPrep{}
	}
	path := filepath.Join(tmp, "commandem_pycheck.py")
	if err := os.WriteFile(path, []byte(pycheckSource), 0o600); err != nil {
		os.RemoveAll(tmp)
		return pycheckPrep{}
	}
	var rb [12]byte
	if _, err := rand.Read(rb[:]); err != nil {
		os.RemoveAll(tmp)
		return pycheckPrep{}
	}
	nonce := hex.EncodeToString(rb[:])
	flag := ""
	if allowExit {
		flag = "--allow-script-exit "
	}
	return pycheckPrep{OK: true, Nonce: nonce, Cleanup: func() { os.RemoveAll(tmp) },
		Command: py + " '" + path + "' " + flag + strings.Join(words, " ")}
}

// pycheckVerdict reads the wrapper's report out of the full output.
// done is true only when the wrapper printed its OK line with this run's
// nonce on a line of its own. tampered is the wrapper's reason, and
// incomplete is its reason for ending without finishing the check.
func pycheckVerdict(out []byte, nonce string) (done bool, tampered, incomplete string) {
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimRight(line, "\r")
		switch {
		case line == pycheckOK+" "+nonce:
			done = true
		case strings.HasPrefix(line, pycheckTampered):
			tampered = strings.TrimSpace(strings.TrimPrefix(line, pycheckTampered))
		case strings.HasPrefix(line, pycheckIncomplete):
			incomplete = strings.TrimSpace(strings.TrimPrefix(line, pycheckIncomplete))
		}
	}
	return done, tampered, incomplete
}
