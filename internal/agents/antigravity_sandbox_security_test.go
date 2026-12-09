package agents

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentspec"
	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/buildslot"
	"github.com/CommandemAI/commandem/internal/sandbox"
	"github.com/CommandemAI/commandem/internal/squadron"
)

func TestAntigravitySandboxConfinement_ExactRoots(t *testing.T) {
	if !sandbox.Available() {
		t.Skip("sandbox-exec unavailable on this platform")
	}
	base := t.TempDir()
	home := filepath.Join(base, "home")
	worktrees := filepath.Join(base, "worktrees")
	ownWorkbench := filepath.Join(worktrees, "own-lane")
	siblingWorkbench := filepath.Join(worktrees, "sibling-lane")
	supportDir := filepath.Join(base, "support")
	for _, d := range []string{home, ownWorkbench, siblingWorkbench, supportDir} {
		if err := os.MkdirAll(d, 0700); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	t.Setenv("COMMANDEM_SUPPORT_DIR", supportDir)
	t.Setenv("COMMANDEM_SLOT_SUPPORT_DIR", supportDir)

	ctx, cleanup, err := prepareAntigravitySeatbelt(context.Background(), home, ownWorkbench, "bypassPermissions")
	if err != nil {
		t.Fatalf("prepareAntigravitySeatbelt failed: %v", err)
	}
	defer cleanup()

	allowedDirs := []string{
		ownWorkbench,
		announce.Dir(),
		announce.AckDir(),
		announce.NamedDir(),
		squadron.DefaultDir(),
		buildslot.Dir(),
	}
	for _, dir := range allowedDirs {
		target := filepath.Join(dir, "ok.txt")
		raw := exec.CommandContext(ctx, "/bin/sh", "-c", "echo ok > "+target)
		raw.Dir = ownWorkbench
		confined := confineAntigravityCommand(ctx, raw)
		if confined.Err != nil {
			t.Fatalf("confineAntigravityCommand(%s) error: %v", dir, confined.Err)
		}
		if out, err := confined.CombinedOutput(); err != nil {
			t.Fatalf("expected write in allowed root %s to succeed: %v (%s)", dir, err, string(out))
		}
	}

	deniedTargets := []string{
		filepath.Join(siblingWorkbench, "escape.txt"),
		filepath.Join(supportDir, "policy.toml"),
		filepath.Join(supportDir, "settings.toml"),
		filepath.Join(supportDir, "foo"),
	}
	for _, target := range deniedTargets {
		raw := exec.CommandContext(ctx, "/bin/sh", "-c", "echo escape > "+target)
		raw.Dir = ownWorkbench
		confined := confineAntigravityCommand(ctx, raw)
		if confined.Err != nil {
			t.Fatalf("confineAntigravityCommand(%s) error: %v", target, confined.Err)
		}
		if out, err := confined.CombinedOutput(); err == nil {
			t.Fatalf("expected write to %s to be DENIED under seatbelt, but succeeded (%s)", target, string(out))
		}
		if _, err := os.Stat(target); !os.IsNotExist(err) {
			t.Fatalf("denied target %s exists after seatbelt refusal", target)
		}
	}

	sb, ok := ctx.Value(antigravitySeatbeltKey{}).(antigravitySeatbelt)
	if !ok {
		t.Fatal("missing antigravitySeatbelt in context")
	}
	resolvedSupport, _ := filepath.EvalSymlinks(supportDir)
	resolvedWorktrees, _ := filepath.EvalSymlinks(worktrees)
	if slices.Contains(sb.writable, resolvedSupport) {
		t.Fatalf("support root %s must NOT be in writable roots: %v", resolvedSupport, sb.writable)
	}
	if slices.Contains(sb.writable, resolvedWorktrees) {
		t.Fatalf("worktrees parent %s must NOT be in writable roots: %v", resolvedWorktrees, sb.writable)
	}
}

func TestAntigravitySandboxPosture_InteractiveFailClosedAndYOLO(t *testing.T) {
	a := &antigravityAgent{}
	if cmd := a.commandAt(context.Background(), "", t.TempDir(), "", "hi", "", "auto", ""); cmd.Err == nil {
		t.Fatal("antigravity mode \"auto\" must fail closed")
	}

	dir := t.TempDir()
	fullOpts := ChatOpts{WorkingDir: dir, Mode: "bypassPermissions", InteractiveApproval: true}
	disc, unconfined, err := selectAntigravitySpawnPosture(fullOpts, []string{dir}, true)
	if err != nil {
		t.Fatalf("interactive Full access failed: %v", err)
	}
	if unconfined || disc.Profile == sandbox.NoSandbox {
		t.Fatalf("interactive Full access must stay confined, got %+v", disc)
	}
	if _, _, err := selectAntigravitySpawnPosture(fullOpts, []string{dir}, false); err == nil {
		t.Fatal("interactive Full access must fail closed when seatbelt is unavailable")
	}

	yoloOpts := ChatOpts{
		WorkingDir:          dir,
		Mode:                "bypassPermissions",
		InteractiveApproval: true,
		YOLO:                true,
		AllowUnconfinedYOLO: true,
	}
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	t.Setenv("COMMANDEM_PLUGIN", "")
	if _, _, err := selectAntigravitySpawnPosture(yoloOpts, nil, true); err == nil {
		t.Fatal("YOLO must be refused under COMMANDEM_AGENT_RUN=1")
	}
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "1")
	if _, _, err := selectAntigravitySpawnPosture(yoloOpts, nil, true); err == nil {
		t.Fatal("YOLO must be refused under COMMANDEM_PLUGIN=1")
	}

	found := false
	for _, c := range agentspec.CapabilityRegistry() {
		if c.ID == "antigravity" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("agentspec.CapabilityRegistry() missing antigravity record")
	}

	src, err := os.ReadFile("antigravity.go")
	if err != nil {
		t.Fatalf("read antigravity.go: %v", err)
	}
	if strings.Contains(string(src), "Antigravity: unattended launch keeps the sandbox enabled.") {
		t.Fatal("antigravity.go still contains legacy stderr line")
	}
}

// TestAntigravitySeatbeltUsesLaneStoreGrants pins that the worker's store
// grants are the shared laneStoreGrantList, not a private list: every grant
// directory and exact file is writable, and the support root and the policy
// and settings files stay out of reach. Private support dir.
func TestAntigravitySeatbeltUsesLaneStoreGrants(t *testing.T) {
	if !sandbox.Available() {
		t.Skip("sandbox-exec unavailable on this platform")
	}
	base := t.TempDir()
	home := filepath.Join(base, "home")
	bench := filepath.Join(base, "worktrees", "own-lane")
	supportDir := filepath.Join(base, "support")
	for _, d := range []string{home, bench, supportDir} {
		if err := os.MkdirAll(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("COMMANDEM_SUPPORT_DIR", supportDir)
	t.Setenv("COMMANDEM_SLOT_SUPPORT_DIR", supportDir)

	ctx, cleanup, err := prepareAntigravitySeatbelt(context.Background(), home, bench, "bypassPermissions")
	if err != nil {
		t.Fatalf("prepareAntigravitySeatbelt: %v", err)
	}
	defer cleanup()
	grants, err := laneStoreGrantList()
	if err != nil {
		t.Fatal(err)
	}
	sb := ctx.Value(antigravitySeatbeltKey{}).(antigravitySeatbelt)
	for _, want := range append(append([]string(nil), grants.Dirs...), grants.Files...) {
		if !slices.Contains(sb.writable, want) {
			t.Errorf("lane store grant %s missing from writable roots %v", want, sb.writable)
		}
	}
	for _, path := range sb.writable {
		if filepath.Base(path) == "missions" {
			t.Errorf("Antigravity writable roots include missions/: %s", path)
		}
	}
	if err := exec.Command("sandbox-exec", "-p", "(version 1)(allow default)", "/usr/bin/true").Run(); err != nil {
		t.Skipf("nested sandbox-exec unavailable here (%v); writable-root assertions above ran", err)
	}
	for _, dir := range grants.Dirs {
		target := filepath.Join(dir, "ok.txt")
		raw := exec.CommandContext(ctx, "/bin/sh", "-c", "echo ok > "+target)
		raw.Dir = bench
		confined := confineAntigravityCommand(ctx, raw)
		if confined.Err != nil {
			t.Fatal(confined.Err)
		}
		if out, err := confined.CombinedOutput(); err != nil {
			t.Errorf("write in grant %s denied: %v (%s)", dir, err, out)
		}
	}
	target := filepath.Join(supportDir, "policy.toml")
	raw := exec.CommandContext(ctx, "/bin/sh", "-c", "echo x > "+target)
	raw.Dir = bench
	confined := confineAntigravityCommand(ctx, raw)
	if out, err := confined.CombinedOutput(); err == nil {
		t.Errorf("policy.toml write must be denied (%s)", out)
	}
	missionLock := filepath.Join(supportDir, "missions", "m-001abced", "evidence", "index.json.lck")
	if err := os.MkdirAll(filepath.Dir(missionLock), 0o700); err != nil {
		t.Fatal(err)
	}
	raw = exec.CommandContext(ctx, "/bin/sh", "-c", "echo x > "+missionLock)
	raw.Dir = bench
	confined = confineAntigravityCommand(ctx, raw)
	if out, err := confined.CombinedOutput(); err == nil {
		t.Errorf("Antigravity wrote mission evidence (%s)", out)
	}
}
