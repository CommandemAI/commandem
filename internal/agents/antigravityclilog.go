package agents

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const antigravityCLILogTailBytes = 64 * 1024

var (
	agyCLILogLine  = regexp.MustCompile(`^E(\d{4} \d{2}:\d{2}:\d{2}\.\d+)\s+(\d+)\s+\S+:\d+\] (.*)$`)
	agyCLILogQuota = regexp.MustCompile(`(?i)\bcode 429\):\s*(individual quota reached[.,].*)$`)
)

// Antigravity's failed stream can omit the quota diagnostic written to its
// local CLI log. Attribute that evidence to the failed process, profile HOME
// and turn interval. Never use token-source warnings or another process's 429.
func antigravityCLILogQuota(cmd *exec.Cmd, account string, started, finished time.Time) *QuotaExhaustedError {
	if cmd.Process == nil {
		return nil
	}
	home := ""
	for _, entry := range cmd.Environ() {
		if value, ok := strings.CutPrefix(entry, "HOME="); ok {
			home = value
		}
	}
	if !filepath.IsAbs(home) {
		return nil
	}
	dir := filepath.Join(home, ".gemini", "antigravity-cli", "log")
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var latest *QuotaExhaustedError
	var latestAt time.Time
	for _, file := range files {
		if !strings.HasPrefix(file.Name(), "cli-") || !strings.HasSuffix(file.Name(), ".log") || !file.Type().IsRegular() {
			continue
		}
		info, err := file.Info()
		if err != nil || info.ModTime().Before(started.Truncate(time.Second)) {
			continue
		}
		raw, err := antigravityReadCLILogTail(filepath.Join(dir, file.Name()))
		if err != nil {
			continue
		}
		quota, at := parseAntigravityCLILogQuota(raw, account, cmd.Process.Pid, started, finished)
		if quota != nil && at.After(latestAt) {
			latest, latestAt = quota, at
		}
	}
	return latest
}

func antigravityReadCLILogTail(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if _, err := f.Seek(max(0, info.Size()-antigravityCLILogTailBytes), io.SeekStart); err != nil {
		return "", err
	}
	b, err := io.ReadAll(io.LimitReader(f, antigravityCLILogTailBytes))
	return string(b), err
}

func parseAntigravityCLILogQuota(raw, account string, pid int, started, finished time.Time) (*QuotaExhaustedError, time.Time) {
	var latest *QuotaExhaustedError
	var latestAt time.Time
	for _, line := range strings.Split(raw, "\n") {
		entry := agyCLILogLine.FindStringSubmatch(line)
		if entry == nil || entry[2] != strconv.Itoa(pid) {
			continue
		}
		refusal := agyCLILogQuota.FindStringSubmatch(entry[3])
		if refusal == nil {
			continue
		}
		// Glog timestamps carry the local date but omit the year.
		localStart := started.In(time.Local)
		at, err := time.ParseInLocation("2006 0102 15:04:05.999999999",
			strconv.Itoa(localStart.Year())+" "+entry[1], time.Local)
		if err != nil {
			continue
		}
		if at.Before(started.AddDate(0, -6, 0)) {
			at = at.AddDate(1, 0, 0)
		}
		if at.Before(started) || at.After(finished) || !at.After(latestAt) {
			continue
		}
		quota := classifyAntigravityQuota(account, refusal[1], at)
		if quota == nil {
			continue
		}
		quota.Detail = fmt.Sprintf("Antigravity quota reached for %s", quota.Account)
		if reset := agyResetsIn.FindStringSubmatch(refusal[1]); quota.ResetAt != "" && reset != nil {
			quota.Detail += ", resets in " + reset[1]
		}
		latest, latestAt = quota, at
	}
	return latest, latestAt
}
