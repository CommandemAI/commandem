package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSwiftPMDisclosesInheritedCLTSDK(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("Xcode SDK selection is macOS-only")
	}
	clt := "/Library/Developer/CommandLineTools/SDKs/MacOSX.sdk"
	if _, err := os.Stat(clt); err != nil {
		t.Skip("the Command Line Tools SDK is unavailable")
	}
	developer, err := exec.Command("/usr/bin/xcode-select", "-p").Output()
	if err != nil || !strings.Contains(string(developer), ".app/Contents/Developer") {
		t.Skip("full Xcode is not selected")
	}
	wrapper, err := os.ReadFile(filepath.Join("..", "..", "menubar", "swiftpm.sh"))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "swiftpm.sh")
	writeF(t, script, string(wrapper))
	const warning = "inherited Command Line Tools SDKROOT"
	for _, tc := range []struct {
		name, sdk string
		warn      bool
	}{
		{"CLT override", clt, true},
		{"explicit empty", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command("/bin/bash", script, "--version")
			cmd.Env = append(os.Environ(), "DEVELOPER_DIR="+strings.TrimSpace(string(developer)), "SDKROOT="+tc.sdk)
			var stderr strings.Builder
			cmd.Stderr = &stderr
			out, err := cmd.Output()
			if err != nil || !strings.Contains(string(out), "Swift version") {
				t.Fatalf("expected successful Swift version probe: %v, stdout %q, stderr %q", err, out, stderr.String())
			}
			if strings.Contains(stderr.String(), warning) != tc.warn {
				t.Fatalf("warning present should be %t, stderr %q", tc.warn, stderr.String())
			}
		})
	}
}
