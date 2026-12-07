//go:build darwin

package main

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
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
	maxSlotEnvironment = 1 << 20
)

// slotLaunchctl runs launchctl. A var so tests never touch the real launchd.
var slotLaunchctl = func(args ...string) ([]byte, error) {
	lc, err := exec.LookPath("launchctl")
	if err != nil {
		return nil, err
	}
	return exec.Command(lc, args...).CombinedOutput()
}

func slotLaunchdDomain() string { return "gui/" + strconv.Itoa(os.Getuid()) }

// slotLaunchdPlist is the one-shot job definition: it runs once at load and
// launchd never relaunches it. `launchctl submit` has no such option, so a
// finished job came back 241 times per entry (2026-12-06). KeepAlive is stated
// false rather than omitted so the intent survives a reader's doubt.
func slotLaunchdPlist(label string, argv []string, logPath string) []byte {
	esc := func(s string) string {
		var b bytes.Buffer
		_ = xml.EscapeText(&b, []byte(s))
		return b.String()
	}
	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	b.WriteString("<plist version=\"1.0\"><dict>\n")
	b.WriteString("<key>Label</key><string>" + esc(label) + "</string>\n")
	b.WriteString("<key>ProgramArguments</key><array>")
	for _, a := range argv {
		b.WriteString("<string>" + esc(a) + "</string>")
	}
	b.WriteString("</array>\n")
	b.WriteString("<key>StandardOutPath</key><string>" + esc(logPath) + "</string>\n")
	b.WriteString("<key>StandardErrorPath</key><string>" + esc(logPath) + "</string>\n")
	b.WriteString("<key>RunAtLoad</key><true/>\n<key>KeepAlive</key><false/>\n<key>LaunchOnlyOnce</key><true/>\n")
	b.WriteString("</dict></plist>\n")
	return b.Bytes()
}

func slotPlistPath(envFile string) string {
	return strings.TrimSuffix(envFile, ".env") + ".plist"
}

// slotLaunchdSubmit starts `exe args...` as a one-shot launchd job and returns
// its label. A refused bootstrap is an error naming the launchctl failure; it
// never falls back to `launchctl submit`, which would bring the relaunch loop
// back. The environment and working directory travel in a 0600 file the child
// reads and deletes (launchd's own environment is minimal, and a value with a
// newline or a secret should not sit on a command line).
func slotLaunchdSubmit(id, exe string, args, env []string, cwd, logPath, envFile string) (string, error) {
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
	// launchd gives the job its own minimal environment, so the path to the
	// env file (not a secret) rides on the command line via env(1).
	argv := append([]string{"/usr/bin/env", slotEnvFileEnv + "=" + envFile, exe}, args...)
	plist := slotPlistPath(envFile)
	if err := os.WriteFile(plist, slotLaunchdPlist(label, argv, logPath), 0o600); err != nil {
		_ = os.Remove(envFile)
		return "", err
	}
	if out, err := slotLaunchctl("bootstrap", slotLaunchdDomain(), plist); err != nil {
		// Retract: nothing loaded, so nothing may be left to run later.
		_ = os.Remove(plist)
		_ = os.Remove(envFile)
		return "", fmt.Errorf("launchctl bootstrap %s failed: %v: %s; the detached start is refused (run `commandem slot run` without detaching)", slotLaunchdDomain(), err, strings.TrimSpace(string(out)))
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
		// A launchd respawn of a finished job finds its handoff already
		// consumed. Only that case, with an explicit label that matches the
		// path launchd was given, returns the label so the entry removes
		// itself; a mismatched, legacy or malformed request still returns none
		// and can never remove another job's registration.
		if !legacy && errors.Is(err, errSlotEnvMissing) && slotJobRecordExists(path, id) {
			slotAdoptedDir = filepath.Dir(path)
			return label, err
		}
		return "", err
	}
	slotAdoptedDir = filepath.Dir(path)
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

// slotJobRecordExists proves the label belongs to a real job: the job's own
// record sits beside its handoff path.
func slotJobRecordExists(path, id string) bool {
	info, err := os.Lstat(filepath.Join(filepath.Dir(path), id+".json"))
	return err == nil && info.Mode().IsRegular()
}

var errSlotEnvMissing = errors.New("handoff file not found")

func slotConsumeLaunchdEnvironment(path, id string, legacy bool) (map[string]string, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil, fmt.Errorf("detached slot job environment %s is missing (already consumed by an earlier launch of this job, or never written): %w", path, errSlotEnvMissing)
		case errors.Is(err, fs.ErrPermission):
			return nil, fmt.Errorf("detached slot job environment %s is unreadable: permission denied", path)
		default:
			return nil, fmt.Errorf("detached slot job environment %s cannot be opened: %v", path, err)
		}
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
	if cmd := slotLaunchdForgetCommand(label); cmd != nil {
		_ = cmd.Start()
	}
	slotRemoveAdoptedPlist(label)
}

// slotAdoptedDir is the jobs directory the verified handoff came from, so the
// finished job can delete its own one-shot plist.
var slotAdoptedDir string

func slotRemoveAdoptedPlist(label string) {
	id, ok := strings.CutPrefix(label, slotLaunchdPrefix)
	if ok && slotAdoptedDir != "" && buildslot.ValidJobID(id) {
		_ = os.Remove(filepath.Join(slotAdoptedDir, id+".plist"))
	}
}

// slotLaunchdForgetCommand builds the unload in its own session. launchd kills
// whatever is left in a finished job's process group, so an unload left in the
// job's group never ran. Only a slot-job label is ever unloaded.
func slotLaunchdForgetCommand(label string) *exec.Cmd {
	if label == "" || !strings.HasPrefix(label, slotLaunchdPrefix) || !buildslot.ValidJobID(strings.TrimPrefix(label, slotLaunchdPrefix)) {
		return nil
	}
	lc, err := exec.LookPath("launchctl")
	if err != nil {
		return nil
	}
	cmd := exec.Command(lc, "bootout", slotLaunchdDomain()+"/"+label)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd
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
