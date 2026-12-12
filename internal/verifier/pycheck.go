package verifier

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"os"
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

// pycheckCommand builds the wrapped command line. python is the interpreter
// word from the original command ("pytest" runs under python3).
func pycheckCommand(original, wrapperPath, nonce string, words []string) string {
	py := strings.Fields(original)[0]
	if isPytestWord(py) {
		py = "python3"
	}
	return py + " '" + wrapperPath + "' " + nonce + " " + strings.Join(words, " ")
}

// pycheckPrepare writes the wrapper into a private directory outside the
// scratch checkout and returns the wrapped command plus a cleanup.
func pycheckPrepare(command string) (wrapped, nonce string, cleanup func(), ok bool) {
	words := pycheckWords(command)
	if words == nil {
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
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		os.RemoveAll(dir)
		return "", "", nil, false
	}
	nonce = hex.EncodeToString(b[:])
	return pycheckCommand(command, path, nonce, words), nonce, func() { os.RemoveAll(dir) }, true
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
