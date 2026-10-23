//go:build darwin || linux

package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

const opRouteFIFOObservationBound = 2 * time.Second

type opRouteFIFOObservation struct {
	source              string
	err                 error
	blockedUntilRelease bool
}

func opRouteFIFORegisteredRoot(t *testing.T) registry.ProjectConfig {
	t.Helper()
	opGateFixtureEnv(t)
	root := t.TempDir()
	cfg := registry.ProjectConfig{Name: "route-fifo-fixture", WorkingDir: root}
	if _, err := registry.Register(cfg); err != nil {
		t.Fatal("INSTRUMENT_INVALID_FIFO_REGISTRY:", err)
	}
	actual, err := opResolveRegistryProject(cfg.Name)
	if err != nil || actual.Name != cfg.Name || !sameHome(actual.WorkingDir, root) {
		t.Fatalf("INSTRUMENT_INVALID_FIFO_REGISTRY_READBACK: cfg=%+v err=%v", actual, err)
	}
	return actual
}

func opRouteFIFOMake(t *testing.T, path string) {
	t.Helper()
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal("INSTRUMENT_INVALID_FIFO_CREATE:", err)
	}
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeNamedPipe == 0 || info.Mode()&os.ModeSymlink != 0 {
		t.Fatal("INSTRUMENT_INVALID_FIFO_ADMISSION")
	}
}

// The release descriptor belongs to this fixture alone. It stays open until
// the read-open has naturally returned, so no foreign writer or signal is used.
func opRouteFIFOObserve(t *testing.T, path string, run func() (string, error)) opRouteFIFOObservation {
	t.Helper()
	entered := make(chan struct{})
	done := make(chan opRouteFIFOObservation, 1)
	go func() {
		close(entered)
		source, err := run()
		done <- opRouteFIFOObservation{source: source, err: err}
	}()
	<-entered
	timer := time.NewTimer(opRouteFIFOObservationBound)
	defer timer.Stop()
	select {
	case result := <-done:
		return result
	case <-timer.C:
	}
	release, err := syscall.Open(path, syscall.O_RDWR|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal("INSTRUMENT_INVALID_FIFO_RELEASE:", err)
	}
	join := time.NewTimer(opRouteFIFOObservationBound)
	defer join.Stop()
	select {
	case result := <-done:
		result.blockedUntilRelease = true
		if err := syscall.Close(release); err != nil {
			t.Fatal("INSTRUMENT_INVALID_FIFO_RELEASE_CLOSE:", err)
		}
		t.Log("FIFO_OWNED_RELEASE_AND_NATURAL_JOIN")
		return result
	case <-join.C:
		closeErr := syscall.Close(release)
		t.Fatalf("INSTRUMENT_INVALID_FIFO_JOIN: owned release did not yield natural completion; close=%v", closeErr)
		return opRouteFIFOObservation{}
	}
}

func TestOpRouteFIFOBlockingOpenControlReleasesAndJoins(t *testing.T) {
	path := filepath.Join(t.TempDir(), "known-blocking-fifo")
	opRouteFIFOMake(t, path)
	result := opRouteFIFOObserve(t, path, func() (string, error) {
		file, err := os.Open(path)
		if err != nil {
			return "", err
		}
		return "", file.Close()
	})
	if !result.blockedUntilRelease || result.err != nil {
		t.Fatalf("INSTRUMENT_INVALID_FIFO_BLOCKING_CONTROL: blocked=%t err=%v", result.blockedUntilRelease, result.err)
	}
}

func TestOpRouteProjectConfigurationFIFORefusesWithoutBlocking(t *testing.T) {
	cfg := opRouteFIFORegisteredRoot(t)
	path := filepath.Join(cfg.WorkingDir, registry.ManifestName)
	opRouteFIFOMake(t, path)
	result := opRouteFIFOObserve(t, path, func() (string, error) {
		_, source, err := opRouteProjectConfiguration(cfg)
		return source, err
	})
	if result.blockedUntilRelease {
		t.Errorf("FIFO_ADMISSION_BLOCKED: configuration admission waited for this test's explicit FIFO release")
	}
	if result.err == nil || !strings.Contains(result.err.Error(), "project_configuration_unavailable") || result.source != "" {
		t.Errorf("FIFO_ADMISSION_NOT_DENIED: source=%q err=%v", result.source, result.err)
	}
}

func TestOpRouteProjectConfigurationMalformedRegularFileDenies(t *testing.T) {
	cfg := opRouteFIFORegisteredRoot(t)
	path := filepath.Join(cfg.WorkingDir, registry.ManifestName)
	if err := os.WriteFile(path, []byte("[invalid\n"), 0o600); err != nil {
		t.Fatal("INSTRUMENT_INVALID_FIFO_REGULAR_CREATE:", err)
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		t.Fatal("INSTRUMENT_INVALID_FIFO_REGULAR_ADMISSION")
	}
	started := time.Now()
	_, source, err := opRouteProjectConfiguration(cfg)
	elapsed := time.Since(started)
	if err == nil || !strings.Contains(err.Error(), "project_configuration_unavailable") || source != "" {
		t.Errorf("REGULAR_MALFORMED_CONFIGURATION_NOT_DENIED: source=%q err=%v", source, err)
	}
	if elapsed > opRouteFIFOObservationBound {
		t.Errorf("REGULAR_CONFIGURATION_OBSERVATION_BOUND: elapsed=%v", elapsed)
	}
}
