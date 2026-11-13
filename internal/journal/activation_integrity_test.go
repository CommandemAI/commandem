package journal

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func activationBare(t *testing.T) *Journal {
	t.Helper()
	root := t.TempDir()
	t.Setenv("COMMANDEM_HOME", root)
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("COMMANDEM_CHAT_INCOGNITO", "")
	t.Setenv("COMMANDEM_PRIVACY_MODE", "")
	return &Journal{Dir: filepath.Join(root, "journal"), now: func() time.Time { return time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC) }, AdmitSubject: func(ctx context.Context, s Subject) (SubjectPrivacy, error) {
		if err := ctx.Err(); err != nil {
			return SubjectPrivacyUnknown, err
		}
		if s.Project != "Harbor Desk" {
			return SubjectPrivacyUnknown, nil
		}
		return SubjectPersistent, nil
	}}
}
func TestActivationMissingAllStateIsDisabledReadOnly(t *testing.T) {
	j := activationBare(t)
	_, present, err := j.Birth()
	if present || err != nil {
		t.Fatalf("disabledstate: %v %v", present, err)
	}
	r := j.Verify()
	if !r.NeverWritten || r.HasSevere() {
		t.Fatalf("never-enabled source notempty: %+v", r)
	}
	for _, p := range []string{j.Dir, j.birthPath(), j.checkpointPath()} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("readcreated %s: %v", p, err)
		}
	}
}
func TestActivationIntentExistsBeforeFirstHeaderWrite(t *testing.T) {
	j := activationBare(t)
	ops := j.fs()
	open := ops.openFile
	seen := 0
	ops.openFile = func(path string, flags int, mode os.FileMode) (appendFile, error) {
		if filepath.Ext(path) == ".jsonl" {
			seen++
			c, err := j.readCheckpoint()
			if err != nil || c.Phase != "initializing" || c.Birth.EnabledAt.IsZero() || len(c.InitialHeader) == 0 {
				t.Errorf("headerIO withoutcommittedintent: %+v %v", c, err)
			}
		}
		return open(path, flags, mode)
	}
	j.ops = &ops
	b, err := j.Enable(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if seen != 1 {
		t.Fatalf("headeropennotdelivered: %d", seen)
	}
	c, err := j.readCheckpoint()
	if err != nil || c.Phase != "active" || !sameBirth(b, c.Birth) {
		t.Fatalf("activepublicationmissing: %+v %v", c, err)
	}
	if filepath.Dir(j.checkpointPath()) == j.Dir || filepath.Dir(j.birthPath()) == j.Dir {
		t.Fatal("deletionfence leftmetadatainside tree")
	}
	before, _ := os.ReadFile(j.birthPath())
	j.now = func() time.Time { return b.EnabledAt.Add(time.Hour) }
	again, err := j.Enable(context.Background())
	if err != nil || !sameBirth(b, again) {
		t.Fatalf("enable re-dated: %+v %v", again, err)
	}
	after, _ := os.ReadFile(j.birthPath())
	if !bytes.Equal(before, after) {
		t.Fatal("immutablebirthrewritten")
	}
}

type activationShortFile struct {
	appendFile
	fired *bool
}

func (f *activationShortFile) Write(b []byte) (int, error) {
	if !*f.fired {
		*f.fired = true
		n := 8
		if len(b) < n {
			n = len(b)
		}
		written, err := f.appendFile.Write(b[:n])
		if err != nil {
			return written, err
		}
		return written, io.ErrShortWrite
	}
	return f.appendFile.Write(b)
}
func TestActivationKnownPartialHeaderResumesExactIntent(t *testing.T) {
	j := activationBare(t)
	ops := j.fs()
	open := ops.openFile
	fired := false
	ops.openFile = func(path string, flags int, mode os.FileMode) (appendFile, error) {
		f, err := open(path, flags, mode)
		if err != nil {
			return nil, err
		}
		if filepath.Ext(path) == ".jsonl" {
			return &activationShortFile{appendFile: f, fired: &fired}, nil
		}
		return f, nil
	}
	j.ops = &ops
	if _, err := j.Enable(context.Background()); err == nil || !fired {
		t.Fatalf("partialwritefaultnotdelivered: %v", err)
	}
	c, err := j.readCheckpoint()
	if err != nil || c.Phase != "initializing" {
		t.Fatalf("intentlostafterfault: %+v %v", c, err)
	}
	before := c.Birth
	j.ops = nil
	j.now = func() time.Time { return before.EnabledAt.Add(time.Hour) }
	b, err := j.Enable(context.Background())
	if err != nil || !sameBirth(before, b) {
		t.Fatalf("retrydidnotpreserveoriginalcutover: %+v %v", b, err)
	}
	raw, err := os.ReadFile(filepath.Join(j.Dir, b.FirstSegment))
	if err != nil || !bytes.Equal(raw, append(append([]byte(nil), c.InitialHeader...), '\n')) {
		t.Fatalf("retrychangedtemplate: %q %v", raw, err)
	}
}
func TestActivationUnknownPriorDataCannotMintCutover(t *testing.T) {
	j := activationBare(t)
	if err := os.MkdirAll(j.Dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(j.Dir, "2026-11.jsonl")
	raw := []byte("{unknown prior fragment")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := j.Enable(context.Background()); !errors.Is(err, ErrBirthIntegrity) {
		t.Fatalf("unknownhistory wasre-dated: %v", err)
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(raw, after) {
		t.Fatal("unknownsourcechanged")
	}
	for _, p := range []string{j.birthPath(), j.checkpointPath()} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unknownpriorhistorygainedmetadata: %s %v", p, err)
		}
	}
}
func TestActivationWholeTreeDeletionStaysSevereAndCannotEnableReset(t *testing.T) {
	j := activationBare(t)
	before, err := j.Enable(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.RemoveAll(j.Dir); err != nil {
		t.Fatal(err)
	}
	b, present, err := j.Birth()
	if !present || !errors.Is(err, ErrBirthIntegrity) || !sameBirth(before, b) {
		t.Fatalf("cutoverforgotten: %+v %v %v", b, present, err)
	}
	r := j.Verify()
	if r.NeverWritten || !r.HasSevere() || r.Count("birth_integrity") != 1 {
		t.Fatalf("deletedtree reportedneverwritten/clean: %+v", r)
	}
	if _, err = j.Enable(context.Background()); !errors.Is(err, ErrBirthIntegrity) {
		t.Fatalf("Enable recreateddeletedhistory: %v", err)
	}
	if _, err = os.Stat(j.Dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("refusal recreatedjournal: %v", err)
	}
}
func TestActivationActiveCheckpointSurvivesMissingStampAndTree(t *testing.T) {
	j := activationBare(t)
	before, err := j.Enable(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(j.birthPath()); err != nil {
		t.Fatal(err)
	}
	if err = os.RemoveAll(j.Dir); err != nil {
		t.Fatal(err)
	}
	b, present, err := j.Birth()
	if !present || !errors.Is(err, ErrBirthIntegrity) || !sameBirth(before, b) {
		t.Fatalf("outsidecheckpointforgotoriginalcutover: %+v %v %v", b, present, err)
	}
	if r := j.Verify(); r.NeverWritten || !r.HasSevere() {
		t.Fatalf("knownactivation becameempty: %+v", r)
	}
	if _, err = j.Enable(context.Background()); !errors.Is(err, ErrBirthIntegrity) {
		t.Fatalf("activehistoryreset: %v", err)
	}
	if _, err = os.Stat(j.Dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("activecheckpoint causedautomaticrecreation")
	}
}
func TestActivationMissingStampRequiresExplicitOriginalRestore(t *testing.T) {
	j := activationBare(t)
	before, err := j.Enable(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(j.birthPath()); err != nil {
		t.Fatal(err)
	}
	b, present, err := j.Birth()
	if !present || !errors.Is(err, ErrBirthIntegrity) || !sameBirth(before, b) {
		t.Fatalf("missingstampre-dated: %+v %v %v", b, present, err)
	}
	if _, err = j.Enable(context.Background()); !errors.Is(err, ErrBirthIntegrity) {
		t.Fatalf("Enable silentlyrestoredactivebirth: %v", err)
	}
	if _, err = os.Stat(j.birthPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("stamprestoredimplicitly")
	}
}
func TestActivationPrivateRefusalCreatesNothing(t *testing.T) {
	j := activationBare(t)
	t.Setenv("COMMANDEM_CHAT_INCOGNITO", "1")
	if _, err := j.Enable(context.Background()); !errors.Is(err, ErrSuppressedIncognito) {
		t.Fatalf("privacyadmission: %v", err)
	}
	for _, p := range []string{j.Dir, j.birthPath(), j.checkpointPath()} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("privateenablecreated %s", p)
		}
	}
}
