//go:build darwin

package swarmtemplate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

const savePublicationChild = "COMMANDEM_A5_SAVE_PUBLICATION_CHILD"
const savePublicationRoot = "COMMANDEM_A5_SAVE_PUBLICATION_ROOT"
const savePublicationPrefix = "A5_SAVE_PUBLICATION_WITNESS "

type savePublicationWitness struct {
	Mode                       string
	PID                        int
	Store                      string
	ParseValid, PrivateBinding bool
	PrelimitWritable, EFBIG    bool
	OriginalCur, OriginalMax   uint64
	LimitedCur, LimitedMax     uint64
	RestoredCur, RestoredMax   uint64
	Published, ExactBytes      bool
	Version                    int
	Size                       int64
	Perm                       uint32
	Entries                    []string
	SIGXFSZObserved            bool
}

// Qualifies the existing candidate by real Save failure, without changing
// parent limits or claiming crash/power-loss durability.
func TestTemplateSaveWriteFailureDoesNotPublish(t *testing.T) {
	if mode := os.Getenv(savePublicationChild); mode != "" {
		savePublicationChildCheck(t, mode)
		return
	}
	var parentBefore syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &parentBefore); err != nil {
		t.Fatal(err)
	}
	defer func() {
		var parentAfter syscall.Rlimit
		if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &parentAfter); err != nil || parentAfter != parentBefore {
			t.Errorf("parent limit changed: before=%+v after=%+v err=%v", parentBefore, parentAfter, err)
		}
	}()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"healthy", "limited"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			home := filepath.Join(root, "home")
			state := filepath.Join(root, "state")
			tmp := filepath.Join(root, "tmp")
			for _, dir := range []string{home, tmp} {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, executable, "-test.run=^TestTemplateSaveWriteFailureDoesNotPublish$", "-test.count=1")
			// Credential-free self child: no inherited injection/coverage variables.
			cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C", "LC_ALL=C", "TZ=UTC",
				"HOME=" + home, "COMMANDEM_HOME=" + state, "TMPDIR=" + tmp,
				savePublicationChild + "=" + mode, savePublicationRoot + "=" + root}
			started := time.Now()
			output, childErr := cmd.CombinedOutput() // pipes, not regular files
			t.Logf("own child %s output:\n%s", mode, output)
			if ctx.Err() != nil {
				t.Fatalf("INCONCLUSIVE child deadline: %v", ctx.Err())
			}
			if cmd.ProcessState == nil {
				t.Fatalf("INCONCLUSIVE child not started/joined: %v", childErr)
			}
			t.Logf("own child %s terminal: pid=%d exit=%d elapsed=%s", mode, cmd.Process.Pid, cmd.ProcessState.ExitCode(), time.Since(started))
			var witnesses []savePublicationWitness
			for _, line := range strings.Split(string(output), "\n") {
				if !strings.HasPrefix(line, savePublicationPrefix) {
					continue
				}
				var w savePublicationWitness
				if err := json.Unmarshal([]byte(strings.TrimPrefix(line, savePublicationPrefix)), &w); err != nil {
					t.Fatalf("INCONCLUSIVE malformed witness: %v", err)
				}
				witnesses = append(witnesses, w)
			}
			if len(witnesses) != 1 {
				t.Fatalf("INCONCLUSIVE expected exactly one %s witness, got %d", mode, len(witnesses))
			}
			w := witnesses[0]
			if w.Mode != mode || w.PID != cmd.Process.Pid || w.Store != filepath.Join(state, "swarm_templates") || !w.ParseValid || !w.PrivateBinding {
				t.Fatalf("INCONCLUSIVE wrong child/delivery binding: %+v", w)
			}
			if childErr != nil || !cmd.ProcessState.Success() {
				t.Fatalf("INCONCLUSIVE child not naturally successful after witness: %v", childErr)
			}
			if mode == "healthy" {
				if !w.Published || !w.ExactBytes || w.Version != 1 || w.Size != int64(len(sample)) || w.Perm != 0600 || len(w.Entries) != 1 || w.Entries[0] != "v1.toml" {
					t.Fatalf("INCONCLUSIVE healthy Save/control failed: %+v", w)
				}
				return
			}
			if !w.PrelimitWritable || !w.EFBIG || w.LimitedCur != 0 || w.LimitedMax != w.OriginalMax || w.RestoredCur != w.OriginalCur || w.RestoredMax != w.OriginalMax {
				t.Fatalf("INCONCLUSIVE write-failure/limit restoration not delivered: %+v", w)
			}
			if w.Published {
				if w.Size != 0 {
					t.Fatalf("INCONCLUSIVE unexpected final-file shape after EFBIG: %+v", w)
				}
				t.Errorf("Save EFBIG exposed empty final v1: published=true size=0")
			}
			if len(w.Entries) != 0 {
				t.Errorf("Save EFBIG left final/staging entries: %v", w.Entries)
			}
		})
	}
}

func savePublicationChildCheck(t *testing.T, mode string) {
	if mode != "healthy" && mode != "limited" {
		t.Fatal("invalid fixture mode")
	}
	root := os.Getenv(savePublicationRoot)
	if root == "" || !filepath.IsAbs(root) {
		t.Fatal("fixture root not absolute")
	}
	expected := filepath.Join(root, "state", "swarm_templates")
	st := Open()
	if st.Dir() != expected {
		t.Fatalf("private binding failed: got=%q want=%q", st.Dir(), expected)
	}
	if _, err := Parse([]byte(sample)); err != nil {
		t.Fatalf("INCONCLUSIVE fixture parse: %v", err)
	}
	dir := filepath.Join(st.Dir(), "dep-audit")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("fresh empty fixture: %v %v", entries, err)
	}
	w := savePublicationWitness{Mode: mode, PID: os.Getpid(), Store: st.Dir(), ParseValid: true, PrivateBinding: true, Size: -1}
	if mode == "healthy" {
		v, err := st.Save("dep-audit", []byte(sample))
		if err != nil {
			t.Fatalf("INCONCLUSIVE healthy Save: %v", err)
		}
		w.Version = v.Version
		b, err := os.ReadFile(filepath.Join(dir, "v1.toml"))
		if err != nil {
			t.Fatal(err)
		}
		w.ExactBytes = string(b) == sample
	} else {
		calibration := filepath.Join(dir, "prelimit-write")
		if err := os.WriteFile(calibration, []byte("x"), 0600); err != nil {
			t.Fatalf("INCONCLUSIVE writable calibration: %v", err)
		}
		if err := os.Remove(calibration); err != nil {
			t.Fatal(err)
		}
		w.PrelimitWritable = true
		var original syscall.Rlimit
		if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &original); err != nil {
			t.Fatalf("INCONCLUSIVE getlimit: %v", err)
		}
		w.OriginalCur, w.OriginalMax = uint64(original.Cur), uint64(original.Max)
		signals := make(chan os.Signal, 1)
		signal.Notify(signals, syscall.SIGXFSZ) // OWN child only
		defer signal.Stop(signals)
		limited := original
		limited.Cur = 0
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limited); err != nil {
			t.Fatalf("INCONCLUSIVE setlimit: %v", err)
		}
		defer func() { // Fallback also runs on an early child assertion.
			if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &original); err != nil {
				t.Errorf("restore own child limit: %v", err)
			}
		}()
		var delivered syscall.Rlimit
		if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &delivered); err != nil || delivered.Cur != 0 || delivered.Max != original.Max {
			t.Fatalf("INCONCLUSIVE undelivered limit: %+v %v", delivered, err)
		}
		_, saveErr := st.Save("dep-audit", []byte(sample))
		if !errors.Is(saveErr, syscall.EFBIG) {
			t.Fatalf("INCONCLUSIVE not write-size failure: %v", saveErr)
		}
		w.EFBIG = true
		var after syscall.Rlimit
		if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &after); err != nil || after.Cur != 0 || after.Max != original.Max {
			t.Fatalf("INCONCLUSIVE post-call limit drift: %+v %v", after, err)
		}
		w.LimitedCur, w.LimitedMax = uint64(after.Cur), uint64(after.Max)
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &original); err != nil {
			t.Fatalf("INCONCLUSIVE restore own child limit: %v", err)
		}
		var restored syscall.Rlimit
		if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &restored); err != nil || restored != original {
			t.Fatalf("INCONCLUSIVE restored limit mismatch: %+v %v", restored, err)
		}
		w.RestoredCur, w.RestoredMax = uint64(restored.Cur), uint64(restored.Max)
		select {
		case <-signals:
			w.SIGXFSZObserved = true
		default:
		}
	}
	info, statErr := os.Lstat(filepath.Join(dir, "v1.toml"))
	if statErr == nil {
		w.Published, w.Size, w.Perm = true, info.Size(), uint32(info.Mode().Perm())
	} else if !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("INCONCLUSIVE final-file inspection: %v", statErr)
	}
	entries, err = os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		w.Entries = append(w.Entries, e.Name())
	}
	encoded, err := json.Marshal(w)
	if err != nil {
		t.Fatal(err)
	}
	// Report facts after restoring limits; parent owns behavioral assertions.
	fmt.Printf("%s%s\n", savePublicationPrefix, encoded)
}
