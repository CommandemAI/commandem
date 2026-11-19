package harnesstest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

var testBin string

func TestMain(m *testing.M) {
	if b := os.Getenv("COMMANDEM_STRESS_BIN"); b != "" {
		testBin = b
		os.Exit(m.Run())
	}
	dir, err := os.MkdirTemp("", "harnesstest-bin")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	testBin = filepath.Join(dir, "commandem")
	build := exec.Command("go", "build", "-o", testBin, "github.com/CommandemAI/commandem/cmd/commandem")
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "harnesstest: build failed:", err)
		os.RemoveAll(dir)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
