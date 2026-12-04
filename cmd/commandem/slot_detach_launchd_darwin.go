//go:build darwin

package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
	slotEnvFileEnv  = "COMMANDEM_SLOT_ENV_FILE"
	slotLaunchdEnv  = "COMMANDEM_SLOT_LAUNCHD_LABEL"
	slotCwdEnvEntry = "COMMANDEM_SLOT_CWD"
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
	label := "com.commandem.slotjob." + id
	var b bytes.Buffer
	for _, e := range env {
		if strings.HasPrefix(e, slotEnvFileEnv+"=") || strings.HasPrefix(e, slotDetachEnv+"=") {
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
		_ = os.Remove(envFile)
		return "", fmt.Errorf("launchctl submit: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return label, nil
}

// slotAdoptLaunchdEnv runs first in a job started by slotLaunchdSubmit: it
// restores the caller's environment and directory, then deletes the file.
// It returns the launchd label to remove when the job ends ("" otherwise).
func slotAdoptLaunchdEnv() string {
	path := os.Getenv(slotEnvFileEnv)
	if path == "" {
		return ""
	}
	_ = os.Unsetenv(slotEnvFileEnv)
	b, err := os.ReadFile(path)
	_ = os.Remove(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: slot: cannot read the detached job's environment: %v\n", err)
		return ""
	}
	label := ""
	for _, kv := range strings.Split(string(b), "\x00") {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			continue
		}
		switch k {
		case slotCwdEnvEntry:
			_ = os.Chdir(v)
		case slotLaunchdEnv:
			label = v
		default:
			_ = os.Setenv(k, v)
		}
	}
	return label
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
