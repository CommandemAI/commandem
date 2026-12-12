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

// pythonFor returns the interpreter that runs the wrapper. Under "python3
// ..." it is that word. A bare "pytest" is a script with its own shebang, so
// it is run under that script's interpreter (looked up on PATH from env), and
// only if that interpreter can import pytest; otherwise ok is false and the
// command stays unwrapped rather than running under an unrelated python3.
func pythonFor(original string, env []string) (py string, ok bool) {
	first := strings.Fields(original)[0]
	if !isPytestWord(first) {
		return first, true
	}
	path := lookOn(pathOf(env), first)
	if path == "" {
		return "", false
	}
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	line, _ := bufio.NewReader(f).ReadString('\n')
	rest, found := strings.CutPrefix(strings.TrimSpace(line), "#!")
	if !found {
		return "", false
	}
	parts := strings.Fields(rest)
	if len(parts) == 0 {
		return "", false
	}
	interp := parts[0]
	if filepath.Base(interp) == "env" && len(parts) > 1 {
		interp = lookOn(pathOf(env), parts[1])
	}
	if interp == "" || !pySafeWord.MatchString(interp) {
		return "", false
	}
	cmd := exec.Command(interp, "-c", "import pytest")
	cmd.Env = env
	if cmd.Run() != nil {
		return "", false
	}
	return interp, true
}

func pathOf(env []string) string {
	for _, e := range env {
		if v, found := strings.CutPrefix(e, "PATH="); found {
			return v
		}
	}
	return ""
}

func lookOn(path, name string) string {
	for _, d := range filepath.SplitList(path) {
		p := filepath.Join(d, name)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	return ""
}

// pycheckPrepare writes the wrapper into a private directory outside the
// scratch checkout and returns the wrapped command plus a cleanup. The nonce
// travels in an environment variable the wrapper deletes before it imports
// the work, so it is in neither argv nor the environment the work sees.
func pycheckPrepare(command string, env []string) (wrapped, nonce string, cleanup func(), ok bool) {
	words := pycheckWords(command)
	if words == nil {
		return "", "", nil, false
	}
	py, ok := pythonFor(command, env)
	if !ok {
		return "", "", nil, false
	}
	dir, err := os.MkdirTemp("", "commandem-pycheck-")
	if err != nil {
		return "", "", nil, false
	}
	path := filepath.Join(dir, "commandem_pycheck.py")
	if err := os.WriteFile(path, []byte(pycheckSource), 0o600); err != nil {
		os.RemoveAll(dir)
		return "", "", nil, false
	}
	var rb [12]byte
	if _, err := rand.Read(rb[:]); err != nil {
		os.RemoveAll(dir)
		return "", "", nil, false
	}
	nonce = hex.EncodeToString(rb[:])
	wrapped = "COMMANDEM_PYCHECK_NONCE=" + nonce + " " + py + " '" + path + "' " + strings.Join(words, " ")
	return wrapped, nonce, func() { os.RemoveAll(dir) }, true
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
