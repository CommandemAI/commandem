package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// binaryInputs lists the files the e2e binary was built from (every in-module
// Go, embed and assembly file of cmd/commandem's dependency graph, plus go.mod
// and go.sum). TestMain builds that binary with a `go build` subprocess, which
// Go's test cache cannot see, so without this a cached test/e2e pass could
// survive a change under cmd/commandem (Mission m-a7a462a7, Fable review of
// the -count=1 policy). TestMain reads each file through os.ReadFile: Go's test
// cache records files a test process opens and keys on their contents, so any
// edit to the binary's sources invalidates the cached run, while an unchanged
// tree still hits the cache.
var binaryInputs []string

const e2eBinaryPackage = "github.com/CommandemAI/commandem/cmd/commandem"

func collectBinaryInputs() ([]string, error) {
	format := `{{if .Module}}{{if .Module.Main}}{{.Dir}}{{"\t"}}{{join .GoFiles ","}}{{"\t"}}{{join .EmbedFiles ","}}{{"\t"}}{{join .SFiles ","}}{{end}}{{end}}`
	out, err := exec.Command("go", "list", "-deps", "-f", format, e2eBinaryPackage).Output()
	if err != nil {
		return nil, err
	}
	var files []string
	for _, line := range strings.Split(string(out), "\n") {
		parts := strings.Split(line, "\t")
		if len(parts) != 4 || parts[0] == "" {
			continue
		}
		for _, group := range parts[1:] {
			for _, f := range strings.Split(group, ",") {
				if f != "" {
					files = append(files, filepath.Join(parts[0], f))
				}
			}
		}
	}
	if mod, err := exec.Command("go", "env", "GOMOD").Output(); err == nil {
		gomod := strings.TrimSpace(string(mod))
		if gomod != "" && gomod != os.DevNull {
			files = append(files, gomod, filepath.Join(filepath.Dir(gomod), "go.sum"))
		}
	}
	return files, nil
}

// collectInputsForMain is called by TestMain (before m.Run, where the test log
// is not yet installed, so a read here would NOT reach the cache key). It only
// records the list; readBinaryInputs does the tracked reads from inside tests.
func collectInputsForMain() {
	files, err := collectBinaryInputs()
	if err != nil {
		os.Stderr.WriteString("e2e: could not list the binary's inputs: " + err.Error() + "\n")
		return
	}
	binaryInputs = files
}

var readInputsOnce sync.Once

// readBinaryInputs reads every input from inside a running test (newCLI and the
// run helpers call it, and TestBinaryInputsCoverTheBuiltBinarySources always
// does), so the test cache records them. A filtered `-run` that never touches
// the binary has no inputs to track; a full package run always includes the
// tracker test, so a cached pass cannot outlive a change to the binary.
func readBinaryInputs() {
	readInputsOnce.Do(func() {
		for _, f := range binaryInputs {
			_, _ = os.ReadFile(f)
		}
	})
}
