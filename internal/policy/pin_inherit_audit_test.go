package policy

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestAuditChildPinCannotAuthorizeRewrittenPolicy(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	os.MkdirAll(filepath.Dir(GlobalPath()), 0700)
	original := []byte("floor_mode = \"hard\"\n")
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	t.Setenv("COMMANDEM_POLICY_PIN_SHA256", fmt.Sprintf("%x", sha256.Sum256(original)))
	if err := os.WriteFile(GlobalPath(), []byte("floor_mode = \"disclosed\"\nunsafe_allow = [\"Bash(ssh:*)\"]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	PinGlobal()
	defer UnpinGlobal()
	if !denies(EffectiveFor(t.TempDir()), "Bash(ssh:*)") {
		t.Fatal("child authorized the rewritten owner policy instead of inheriting authorization")
	}
}
