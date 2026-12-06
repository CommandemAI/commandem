//go:build darwin

package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/CommandemAI/commandem/internal/buildslot"
)

// A detached `slot run` must outlive a runtime that reaps the whole process
// tree of a turn, not only its process group (Mission m-a7a462a7).
// Trigger: 2026-12-03 a Codex exec harness reaped pathem-codex-2's detached job
// at once. Evidence: with a reaper that samples the launcher's descendants and
// kills the group plus every pid it ever saw, 2 of 5 runs of the setsid child
// were killed (it is a tree member for the milliseconds between start and the
// launcher's exit). Mechanism: a setsid child is still the launcher's child
// until the launcher exits. Change: hand the job to launchd
// (`launchctl submit`), whose jobs are children of launchd, never of the lane.
// No root: the job runs in the user's own launchd domain.

const (
	slotEnvFileEnv     = "COMMANDEM_SLOT_ENV_FILE"
	slotLaunchdEnv     = "COMMANDEM_SLOT_LAUNCHD_LABEL"
	slotCwdEnvEntry    = "COMMANDEM_SLOT_CWD"
	slotLaunchdPrefix  = "com.commandem.slotjob."
	maxSlotEnvironment = 1 << 20
)

// slotLaunchdSubmit starts `exe args...` as a launchd job and returns its label.
// The environment and working directory travel in a 0600 file the child reads
// and deletes (launchd's own environment is minimal, and a value with a newline
// or a secret should not sit on a command line).
func slotLaunchdSubmit(id, exe string, args, env []string, cwd, logPath, envFile string) (string, error) {
	lc, err := exec.LookPath("launchctl")
	if err != nil {
		return "", err
	}
	label := slotLaunchdPrefix + id
	var b bytes.Buffer
	for _, e := range env {
		key, _, _ := strings.Cut(e, "=")
		switch key {
		case slotEnvFileEnv, slotLaunchdEnv, slotCwdEnvEntry, slotDetachEnv, slotHeldEnv:
			continue
		}
		b.WriteString(e)
		b.WriteByte(0)
	}
	b.WriteString(slotCwdEnvEntry + "=" + cwd)
	b.WriteByte(0)
	b.WriteString(slotLaunchdEnv + "=" + label)
	b.WriteByte(0)
	if err := os.WriteFile(envFile, b.Bytes(), 0o600); err != nil {
		return "", err
	}
	// launchd gives the job its own minimal environment, not launchctl's, so the
	// path to the env file (not a secret) rides on the command line via env(1).
	argv := []string{"submit", "-l", label, "-o", logPath, "-e", logPath, "--", "/usr/bin/env", slotEnvFileEnv + "=" + envFile, exe}
	argv = append(argv, args...)
	cmd := exec.Command(lc, argv...)
	if out, err := cmd.CombinedOutput(); err != nil {
		// Without a retracted handoff, launchd may already have claimed it.
		// Do not also start the same command through the setsid fallback.
		if os.Remove(envFile) == nil {
			return "", fmt.Errorf("launchctl submit: %v: %s", err, strings.TrimSpace(string(out)))
		}
	}
	return label, nil
}

func slotLaunchdIdentity(label, path string) (string, error) {
	id, ok := strings.CutPrefix(label, slotLaunchdPrefix)
	if !ok || !buildslot.ValidJobID(id) || !filepath.IsAbs(path) || filepath.Base(path) != id+".env" {
		return "", errors.New("invalid detached launch job identity")
	}
	return id, nil
}

// Return a cleanup label only for a handoff whose private payload was consumed
// and proved the same job ID. A malformed or replayed request cannot remove a
// different job or proceed as a new foreground build.
func slotAdoptLaunchdEnv() (string, error) {
	path, hasPath := os.LookupEnv(slotEnvFileEnv)
	label, hasLabel := os.LookupEnv(slotLaunchdEnv)
	if !hasPath && !hasLabel {
		return "", nil
	}
	// A pre-upgrade launchctl submit request only supplied the file path;
	// its recorded label is inside the private handoff.
	legacy := hasPath && !hasLabel
	if legacy {
		label = slotLaunchdPrefix + strings.TrimSuffix(filepath.Base(path), ".env")
	}
	id, err := slotLaunchdIdentity(label, path)
	if err != nil {
		return "", err
	}
	env, err := slotConsumeLaunchdEnvironment(path, id, legacy)
	if err != nil {
		return "", err
	}
	cwd := env[slotCwdEnvEntry]
	if err := os.Chdir(cwd); err != nil {
		return label, errors.New("cannot enter detached slot job directory")
	}
	_ = os.Unsetenv(slotEnvFileEnv)
	_ = os.Unsetenv(slotLaunchdEnv)
	for k, v := range env {
		if k != slotCwdEnvEntry {
			_ = os.Setenv(k, v)
		}
	}
	return label, nil
}

func slotConsumeLaunchdEnvironment(path, id string, legacy bool) (map[string]string, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, errors.New("detached slot job environment is missing or unreadable")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		return nil, errors.New("detached slot job environment is not a private file")
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != uint32(os.Geteuid()) || st.Nlink != 1 {
		return nil, errors.New("detached slot job environment has unexpected ownership or links")
	}
	payload, err := io.ReadAll(io.LimitReader(f, maxSlotEnvironment+1))
	if err != nil || len(payload) > maxSlotEnvironment || len(payload) == 0 || payload[len(payload)-1] != 0 {
		return nil, errors.New("invalid detached slot job environment")
	}
	env := make(map[string]string)
	for _, entry := range strings.Split(string(payload[:len(payload)-1]), "\x00") {
		key, value, ok := strings.Cut(entry, "=")
		_, duplicate := env[key]
		if !ok || key == "" || duplicate {
			return nil, errors.New("invalid detached slot job environment entry")
		}
		switch key {
		case slotEnvFileEnv, slotDetachEnv, slotHeldEnv:
			return nil, errors.New("detached slot job environment contains an invalid marker")
		case slotLaunchdEnv:
			if !legacy || value != slotLaunchdPrefix+id {
				return nil, errors.New("detached slot job environment contains an invalid label")
			}
		}
		env[key] = value
	}
	if env[slotJobEnv] != id || env[slotDetachedEnv] != "1" || !filepath.IsAbs(env[slotCwdEnvEntry]) ||
		(legacy && env[slotLaunchdEnv] == "") {
		return nil, errors.New("detached slot job environment does not match the job")
	}
	// Two readers can open the same inode. Only one can remove its name and
	// proceed, so neither launchd replay nor setsid fallback can run it twice.
	if err := os.Remove(path); err != nil {
		return nil, errors.New("detached slot job environment could not be claimed")
	}
	delete(env, slotLaunchdEnv)
	return env, nil
}

// slotLaunchdForget drops the finished job from launchd. It is asynchronous:
// removing a running job stops it, and by now the result is recorded.
func slotLaunchdForget(label string) {
	if label == "" {
		return
	}
	if lc, err := exec.LookPath("launchctl"); err == nil {
		_ = exec.Command(lc, "remove", label).Start()
	}
}

func slotEnvFilePath(jobsDir, id string) string { return filepath.Join(jobsDir, id+".env") }

// slotLaunchdRemove drops a launchd job and waits for launchctl to answer.
// A label launchd does not know is not an error: the job already ended.
func slotLaunchdRemove(label string) error {
	if label == "" || !strings.HasPrefix(label, slotLaunchdPrefix) {
		return nil
	}
	lc, err := exec.LookPath("launchctl")
	if err != nil {
		return err
	}
	out, err := exec.Command(lc, "remove", label).CombinedOutput()
	if err != nil && !strings.Contains(string(out), "No such process") && !strings.Contains(string(out), "Could not find") {
		return fmt.Errorf("launchctl remove %s: %v: %s", label, err, strings.TrimSpace(string(out)))
	}
	return nil
}
