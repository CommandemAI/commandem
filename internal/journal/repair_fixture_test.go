package journal

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// repairFixtureSuffix is an explicit administrative treatment on owned data.
// It is never called by Append/Scan and does not change any production default.
func repairFixtureSuffix(t *testing.T, j *Journal, start int64, suffix []byte) RepairResult {
	t.Helper()
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result, err := j.Repair(ctx, false)
	if err != nil || !result.Changed || len(result.Actions) != 1 {
		t.Fatalf("explicit repair: %+v %v", result, err)
	}
	a := result.Actions[0]
	sum := sha256.Sum256(suffix)
	if !a.Applied || a.Start != start || a.End != start+int64(len(suffix)) || a.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("wrong exact suffix receipt: %+v", a)
	}
	qdir := filepath.Join(filepath.Dir(j.Dir), filepath.Base(j.Dir)+".quarantine")
	artifact := filepath.Join(qdir, a.Artifact)
	got, err := os.ReadFile(artifact)
	if err != nil || !bytes.Equal(got, suffix) {
		t.Fatalf("repair did not preserve whole suffix: %q %v", got, err)
	}
	if fi, err := os.Lstat(artifact); err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm() != 0600 {
		t.Fatalf("repair artifact not private regular: %v %v", fi, err)
	}
	if fi, err := os.Lstat(qdir); err != nil || !fi.IsDir() || fi.Mode().Perm() != 0700 {
		t.Fatalf("repair quarantine not private: %v %v", fi, err)
	}
	return result
}
