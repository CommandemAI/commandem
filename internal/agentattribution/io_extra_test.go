//go:build darwin || linux

package agentattribution

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func extraSettingsDirectory(t *testing.T, raw string) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(raw), 0o640); err != nil {
		t.Fatal(err)
	}
	return dir
}

func extraOpenStore(t *testing.T, targets ...SettingsTarget) *FileStore {
	t.Helper()
	s, err := NewFileStore(targets)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func extraStorePlan(t *testing.T, s *FileStore, scope Scope) (Snapshot, PlanResult) {
	t.Helper()
	id, ok := s.Location(Claude, scope)
	if !ok {
		t.Fatal("selected location missing")
	}
	snap, err := s.Read(context.Background(), id, ReadLimits{MaxBytes: MaxSettingsBytes, MaxDepth: MaxSettingsDepth})
	if err != nil {
		t.Fatal(err)
	}
	req := extraApplyRequest()
	req.Scope = scope
	if scope != User {
		req.Project, req.ProjectExact = "synthetic-project", true
	}
	obs := NewObservation(Claude, scope, Installed, ParseVersion([]byte("2.1.281")), snap)
	p, err := NewService().Plan(context.Background(), req, obs)
	if err != nil || p.Disposition == PlanRefused {
		t.Fatalf("supported synthetic plan refused: disposition=%s err=%v", p.Disposition, err)
	}
	return snap, p
}

func extraAssertFile(t *testing.T, dir, want string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != want {
		t.Fatal("unexpected settings replacement")
	}
}

func TestExtraAttributionIOForeignStoreCannotUseLocationOrPlan(t *testing.T) {
	const raw = `{"attribution":{"commit":"text","pr":"text"},"opaque":900719925474099312345}`
	aDir, bDir := extraSettingsDirectory(t, raw), extraSettingsDirectory(t, raw)
	a := extraOpenStore(t, SettingsTarget{Agent: Claude, Scope: User, Directory: aDir})
	b := extraOpenStore(t, SettingsTarget{Agent: Claude, Scope: User, Directory: bDir})
	snap, plan := extraStorePlan(t, a, User)
	if _, err := b.Read(context.Background(), snap.location, ReadLimits{MaxBytes: MaxSettingsBytes, MaxDepth: MaxSettingsDepth}); err == nil {
		t.Fatal("foreign location capability admitted by another store")
	}
	out, err := NewService().Apply(context.Background(), b, plan)
	if err == nil || out.State != Refused {
		t.Fatalf("foreign plan admitted: state=%s err=%v", out.State, err)
	}
	extraAssertFile(t, aDir, raw)
	extraAssertFile(t, bDir, raw)
}

func TestExtraAttributionIOCrossLocationPreimageCannotBeSubstituted(t *testing.T) {
	const raw = `{"attribution":{"commit":"text","pr":"text"}}`
	aDir, bDir := extraSettingsDirectory(t, raw), extraSettingsDirectory(t, raw)
	s := extraOpenStore(t, SettingsTarget{Agent: Claude, Scope: User, Directory: aDir}, SettingsTarget{Agent: Claude, Scope: Project, Directory: bDir})
	_, plan := extraStorePlan(t, s, User)
	id, ok := s.Location(Claude, Project)
	if !ok {
		t.Fatal("second admitted location missing")
	}
	plan.plan.location, plan.plan.scope = id, Project
	out, err := s.Commit(context.Background(), plan.plan)
	if err == nil || out.State != Refused {
		t.Fatalf("cross-location preimage admitted: state=%s err=%v", out.State, err)
	}
	extraAssertFile(t, aDir, raw)
	extraAssertFile(t, bDir, raw)
}

func TestExtraAttributionIONoopStillRefusesChangedPreimage(t *testing.T) {
	const raw = `{"attribution":false,"opaque":1}`
	const changed = `{"attribution":false,"opaque":2}`
	dir := extraSettingsDirectory(t, raw)
	s := extraOpenStore(t, SettingsTarget{Agent: Claude, Scope: User, Directory: dir})
	_, plan := extraStorePlan(t, s, User)
	if plan.Disposition != AlreadyDisabled {
		t.Fatal("whole-false fixture did not deliver a no-op plan")
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(changed), 0o640); err != nil {
		t.Fatal(err)
	}
	out, err := NewService().Apply(context.Background(), s, plan)
	if err == nil || out.State != Refused {
		t.Fatalf("stale no-op plan admitted: state=%s err=%v", out.State, err)
	}
	extraAssertFile(t, dir, changed)
}

func TestExtraAttributionIOClosedStoreExpiresCapabilities(t *testing.T) {
	const raw = `{"attribution":{"commit":"text","pr":"text"}}`
	dir := extraSettingsDirectory(t, raw)
	s := extraOpenStore(t, SettingsTarget{Agent: Claude, Scope: User, Directory: dir})
	snap, plan := extraStorePlan(t, s, User)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Location(Claude, User); ok {
		t.Fatal("closed store retained a location")
	}
	if _, err := s.Read(context.Background(), snap.location, ReadLimits{MaxBytes: MaxSettingsBytes, MaxDepth: MaxSettingsDepth}); err == nil {
		t.Fatal("closed store admitted read")
	}
	out, err := NewService().Apply(context.Background(), s, plan)
	if err == nil || out.State != Refused {
		t.Fatalf("closed store admitted commit: state=%s err=%v", out.State, err)
	}
	extraAssertFile(t, dir, raw)
}

func TestExtraAttributionIOUnsupportedSelectionPrecedesParentAccess(t *testing.T) {
	dir := extraSettingsDirectory(t, `{}`)
	missing := filepath.Join(dir, "parent-must-not-be-created")
	if s, err := NewFileStore([]SettingsTarget{{Agent: Claude, Scope: User, Directory: missing}}); err == nil {
		s.Close()
		t.Fatal("missing-parent control was not delivered")
	}
	for _, agent := range []Agent{Codex, Gemini, Aider, Grok} {
		t.Run(string(agent), func(t *testing.T) {
			s, err := NewFileStore([]SettingsTarget{{Agent: Claude, Scope: User, Directory: missing}, {Agent: agent, Scope: User, Directory: missing}})
			if s != nil {
				s.Close()
			}
			var safe SafeError
			if !errors.As(err, &safe) || safe.Reason != ScopeUnsupported {
				t.Fatalf("unsupported target did not refuse in selection validation: %v", err)
			}
			if _, err := os.Lstat(missing); !os.IsNotExist(err) {
				t.Fatal("selection validation created a missing parent")
			}
		})
	}
}

func TestExtraAttributionIOFaultPhaseOpposites(t *testing.T) {
	for _, tc := range []struct {
		point     string
		published bool
	}{
		{"stage_write", false}, {"stage_sync", false}, {"before_publish", false},
		{"after_publish", true}, {"directory_sync", true},
	} {
		t.Run(tc.point, func(t *testing.T) {
			const raw = `{"attribution":{"commit":"text","pr":"text"},"opaque":900719925474099312345}`
			dir := extraSettingsDirectory(t, raw)
			s := extraOpenStore(t, SettingsTarget{Agent: Claude, Scope: User, Directory: dir})
			_, plan := extraStorePlan(t, s, User)
			hits := 0
			s.testHook = func(point string) error {
				if point == tc.point {
					hits++
					return errors.New("PRIVATE_RAW_ERROR_SENTINEL")
				}
				return nil
			}
			out, err := NewService().Apply(context.Background(), s, plan)
			if hits != 1 {
				t.Fatalf("fault condition not delivered exactly once: %d", hits)
			}
			if err == nil {
				t.Fatal("injected fault was reported as success")
			}
			if strings.Contains(err.Error(), "PRIVATE_RAW_ERROR_SENTINEL") {
				t.Fatal("raw fault escaped through public error")
			}
			if tc.published {
				if out.State != PossiblyChanged || out.Reason != DurabilityUnknown {
					t.Fatalf("late failure did not disclose possibly changed: state=%s reason=%s", out.State, out.Reason)
				}
				extraAssertFile(t, dir, string(plan.plan.replacement))
			} else {
				if out.State != Refused {
					t.Fatalf("prepublication fault not refused: %s", out.State)
				}
				extraAssertFile(t, dir, raw)
			}
		})
	}
}

func TestExtraAttributionIOBeforePublishPreservesConcurrentWriter(t *testing.T) {
	const raw = `{"attribution":{"commit":"text","pr":"text"}}`
	const concurrent = `{"attribution":{"commit":"new editor value","pr":"text"},"new":1}`
	dir := extraSettingsDirectory(t, raw)
	s := extraOpenStore(t, SettingsTarget{Agent: Claude, Scope: User, Directory: dir})
	_, plan := extraStorePlan(t, s, User)
	hits := 0
	s.testHook = func(point string) error {
		if point == "before_publish" {
			hits++
			return os.WriteFile(filepath.Join(dir, "settings.json"), []byte(concurrent), 0o640)
		}
		return nil
	}
	out, err := NewService().Apply(context.Background(), s, plan)
	if hits != 1 {
		t.Fatal("concurrent write barrier was not delivered")
	}
	if err == nil || out.State != Refused {
		t.Fatalf("observed concurrent edit was overwritten: state=%s err=%v", out.State, err)
	}
	extraAssertFile(t, dir, concurrent)
}

func TestExtraAttributionIOBeforePublishRefusesReplacedParent(t *testing.T) {
	const raw = `{"attribution":{"commit":"text","pr":"text"}}`
	dir := extraSettingsDirectory(t, raw)
	s := extraOpenStore(t, SettingsTarget{Agent: Claude, Scope: User, Directory: dir})
	_, plan := extraStorePlan(t, s, User)
	retired := dir + "-retired"
	hits := 0
	s.testHook = func(point string) error {
		if point != "before_publish" {
			return nil
		}
		hits++
		if err := os.Rename(dir, retired); err != nil {
			return err
		}
		t.Cleanup(func() { _ = os.RemoveAll(retired) })
		if err := os.Mkdir(dir, 0o700); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"foreign":true}`), 0o640)
	}
	out, err := NewService().Apply(context.Background(), s, plan)
	if hits != 1 {
		t.Fatal("parent replacement barrier was not delivered")
	}
	if err == nil || out.State != Refused {
		t.Fatalf("replaced ancestry was accepted: state=%s err=%v", out.State, err)
	}
	extraAssertFile(t, retired, raw)
	extraAssertFile(t, dir, `{"foreign":true}`)
}
