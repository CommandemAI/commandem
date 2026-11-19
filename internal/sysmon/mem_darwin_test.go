//go:build darwin

package sysmon

import (
	"runtime"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

// freeRAMGB's parser keys off substrings before the colon ("Pages free",
// "Pages inactive", "Pages speculative") and a "page size of N bytes"
// header; everything else in real vm_stat output is deliberately ignored.
func TestFreeRAMGBParsesVMStatOutput(t *testing.T) {
	bin := writeFakeBin(t, "vm_stat", `cat <<'EOF'
Mach Virtual Memory Statistics: (page size of 4096 bytes)
Pages free:                             1000.
Pages active:                            500.
Pages inactive:                         2000.
Pages speculative:                       500.
Pages wired down:                      45678.
EOF
`)
	t.Setenv("PATH", bin+":/bin")

	got, ok := freeRAMGB()
	if !ok {
		t.Fatal("freeRAMGB() ok = false, want true")
	}
	want := (1000.0 + 2000.0 + 500.0) * 4096 / (1 << 30)
	if got != want {
		t.Errorf("freeRAMGB() = %v, want %v", got, want)
	}
}

// Missing fields must default to 0 contribution rather than erroring -- the
// command still succeeded, so ok stays true.
func TestFreeRAMGBMissingFieldsDefaultToZero(t *testing.T) {
	bin := writeFakeBin(t, "vm_stat", `cat <<'EOF'
Mach Virtual Memory Statistics: (page size of 4096 bytes)
Pages wired down:                      45678.
EOF
`)
	t.Setenv("PATH", bin+":/bin")

	got, ok := freeRAMGB()
	if !ok {
		t.Fatal("freeRAMGB() ok = false, want true (command succeeded with no matching fields)")
	}
	if got != 0 {
		t.Errorf("freeRAMGB() = %v, want 0 with no free/inactive/speculative lines", got)
	}
}

// A vm_stat failure is the ONLY case that must report ok=false -- distinct
// from a genuinely empty/zero machine.
func TestFreeRAMGBCommandFailureReportsNotOK(t *testing.T) {
	bin := writeFakeBin(t, "vm_stat", "exit 1")
	t.Setenv("PATH", bin+":/bin")

	got, ok := freeRAMGB()
	if ok {
		t.Fatal("freeRAMGB() ok = true, want false when vm_stat fails")
	}
	if got != 0 {
		t.Errorf("freeRAMGB() = %v, want 0 on failure", got)
	}
}

// With no parseable "page size of ..." header, freeRAMGB must fall back to
// its baked-in Apple Silicon default (16384) rather than erroring.
func TestFreeRAMGBDefaultPageSizeWhenHeaderMissing(t *testing.T) {
	bin := writeFakeBin(t, "vm_stat", `cat <<'EOF'
Pages free:                              100.
EOF
`)
	t.Setenv("PATH", bin+":/bin")

	got, ok := freeRAMGB()
	if !ok {
		t.Fatal("freeRAMGB() ok = false, want true")
	}
	want := 100.0 * 16384 / (1 << 30)
	if got != want {
		t.Errorf("freeRAMGB() = %v, want %v (default page size)", got, want)
	}
}

// memUsedPct's normal path: a forced total (COMMANDEM_SYSTEM_RAM_GB) plus a
// faked vm_stat free reading must combine into (total-free)/total*100.
func TestMemUsedPctNormal(t *testing.T) {
	t.Setenv("COMMANDEM_SYSTEM_RAM_GB", "16")
	bin := writeFakeBin(t, "vm_stat", `cat <<'EOF'
Mach Virtual Memory Statistics: (page size of 4096 bytes)
Pages free:                             1000000.
Pages inactive:                               0.
Pages speculative:                             0.
EOF
`)
	t.Setenv("PATH", bin+":/bin")

	total := 16.0
	free := 1000000.0 * 4096 / (1 << 30)
	want := (total - free) / total * 100

	if got := memUsedPct(); got != want {
		t.Errorf("memUsedPct() = %v, want %v", got, want)
	}
}

// When the free-memory reader fails, memUsedPct must report 0 (genuinely
// unknown) rather than fabricating a percentage from a stale/zero free value.
func TestMemUsedPctFreeReadFailureReturnsZero(t *testing.T) {
	t.Setenv("COMMANDEM_SYSTEM_RAM_GB", "16")
	bin := writeFakeBin(t, "vm_stat", "exit 1")
	t.Setenv("PATH", bin+":/bin")

	if got := memUsedPct(); got != 0 {
		t.Errorf("memUsedPct() = %v, want 0 when the free-memory reader fails", got)
	}
}

// A faked free reading larger than the declared total forces used < 0;
// memUsedPct must clamp to 0 rather than report a negative percentage.
func TestMemUsedPctClampsNegativeUsedToZero(t *testing.T) {
	t.Setenv("COMMANDEM_SYSTEM_RAM_GB", "1")
	bin := writeFakeBin(t, "vm_stat", `cat <<'EOF'
Mach Virtual Memory Statistics: (page size of 4096 bytes)
Pages free:                             100000000.
Pages inactive:                                 0.
Pages speculative:                               0.
EOF
`)
	t.Setenv("PATH", bin+":/bin")

	if got := memUsedPct(); got != 0 {
		t.Errorf("memUsedPct() = %v, want 0 when free exceeds total", got)
	}
}

// Read's own computed fields (Cores, LoadPerCore, Saturated, MemUsedPct) and
// its process attribution must be internally consistent, with ps + vm_stat
// faked so nothing here touches real ambient processes or memory state.
// Load1 itself comes from a real (read-only, side-effect-free) sysctl call
// that has no test-env override, so this asserts structure, not an exact
// load value.
func TestReadComputesConsistentSnapshot(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_SYSTEM_RAM_GB", "16")

	dir := t.TempDir()
	writeFakeBinIn(t, dir, "ps", `cat <<'EOF'
  111  90.0  204800 /tmp/readtest-proj/bin/worker
  222  10.0   10240 /usr/bin/true
EOF
`)
	writeFakeBinIn(t, dir, "vm_stat", `cat <<'EOF'
Mach Virtual Memory Statistics: (page size of 4096 bytes)
Pages free:                             1000000.
EOF
`)
	t.Setenv("PATH", dir+":/bin")

	if _, err := registry.Register(registry.ProjectConfig{Name: "ReadTestProj", WorkingDir: "/tmp/readtest-proj"}); err != nil {
		t.Fatalf("Register: %v", err)
	}

	snap := Read(5)

	if snap.Cores != runtime.NumCPU() {
		t.Errorf("Cores = %d, want %d", snap.Cores, runtime.NumCPU())
	}
	wantLoadPerCore := safeDiv(snap.Load1, float64(snap.Cores))
	if snap.LoadPerCore != wantLoadPerCore {
		t.Errorf("LoadPerCore = %v, want %v (Load1/Cores)", snap.LoadPerCore, wantLoadPerCore)
	}
	wantSaturated := snap.LoadPerCore > saturationThreshold
	if snap.Saturated != wantSaturated {
		t.Errorf("Saturated = %v, want %v", snap.Saturated, wantSaturated)
	}
	wantMemPct := (16.0 - 1000000.0*4096/(1<<30)) / 16.0 * 100
	if snap.MemUsedPct != wantMemPct {
		t.Errorf("MemUsedPct = %v, want %v", snap.MemUsedPct, wantMemPct)
	}
	if len(snap.Top) != 2 {
		t.Fatalf("Top = %+v, want 2 processes", snap.Top)
	}
	if snap.Top[0].PID != 111 || snap.Top[0].Project != "ReadTestProj" {
		t.Errorf("Top[0] = %+v, want pid 111 attributed to ReadTestProj", snap.Top[0])
	}
	if snap.Top[1].PID != 222 || snap.Top[1].Project != "" {
		t.Errorf("Top[1] = %+v, want pid 222 unattributed", snap.Top[1])
	}
}
