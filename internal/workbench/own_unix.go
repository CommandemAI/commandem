//go:build darwin || linux

package workbench

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/store"
	"golang.org/x/sys/unix"
)

const ownRecordLimit = 4096

type ownFileIdentity struct {
	Device uint64 `json:"device"`
	Inode  uint64 `json:"inode"`
}

type ownWorkbenchRecord struct {
	Version  int             `json:"version"`
	Base     string          `json:"base"`
	Bench    string          `json:"bench"`
	Metadata string          `json:"metadata"`
	BaseID   ownFileIdentity `json:"base_id"`
	BenchID  ownFileIdentity `json:"bench_id"`
	MetaID   ownFileIdentity `json:"meta_id"`
	LinkID   ownFileIdentity `json:"link_id"`
}

// RecordOwnWorkbench records provenance immediately after trusted workbench
// creation. An ordinary workbench outside the personal Code tree gains no
// personal-write exemption and does not need a record.
func RecordOwnWorkbench(supportDir, home, baseDir, benchDir string) error {
	code := ownCodeDir(home)
	base, bench := canonicalOwnDir(baseDir), canonicalOwnDir(benchDir)
	if !filepath.IsAbs(home) || code == "" || !ownDescendant(code, base) || !ownDescendant(code, bench) {
		return nil
	}
	record, ok := inspectOwnWorkbench(base, bench)
	if !ok {
		return errors.New("could not verify the new workbench's Git identity")
	}
	if !filepath.IsAbs(supportDir) {
		return errors.New("workbench provenance needs an absolute support directory")
	}
	support, err := filepath.EvalSymlinks(supportDir)
	if err != nil {
		return fmt.Errorf("resolve workbench provenance directory: %w", err)
	}
	dir := filepath.Join(support, "projects")
	if !ownStateDirectory(dir) {
		return errors.New("workbench provenance directory is unavailable or unsafe")
	}
	payload, err := json.Marshal(record)
	if err != nil {
		return err
	}
	return store.WriteAtomic(filepath.Join(dir, ownRecordName(bench)), append(payload, '\n'), 0o600)
}

// OwnWorkbenchWriteOK answers only the classifier's personal-write question.
// It never repairs records and verifies current filesystem identities and Git
// linkage each time. The caller still enforces every other policy check.
func OwnWorkbenchWriteOK(supportDir, home, projectRoot, target string) bool {
	if !filepath.IsAbs(supportDir) || !filepath.IsAbs(home) ||
		!filepath.IsAbs(projectRoot) || !filepath.IsAbs(target) || target != filepath.Clean(target) {
		return false
	}
	code := ownCodeDir(home)
	project := canonicalOwnDir(projectRoot)
	if code == "" || !ownDescendant(code, project) {
		return false
	}
	// Accept the real Code root and the ordinary home spelling only. A
	// lexically unrelated path that happens to symlink into Code is not proof.
	if lexicalCode := filepath.Join(home, "Code"); lexicalCode != code && ownDescendant(lexicalCode, target) {
		rel, err := filepath.Rel(lexicalCode, target)
		if err != nil {
			return false
		}
		target = filepath.Join(code, rel)
	}
	if !ownDescendant(code, target) {
		return false
	}
	support, err := filepath.EvalSymlinks(supportDir)
	if err != nil {
		return false
	}
	dir := filepath.Join(support, "projects")
	if !ownStateDirectory(dir) {
		return false
	}
	// A workbench is a direct child of a directory named worktrees. Resolve
	// candidate records from the target's ancestors without scanning a store.
	for bench := filepath.Dir(target); ownDescendant(code, bench); bench = filepath.Dir(bench) {
		if filepath.Base(filepath.Dir(bench)) != DirName {
			continue
		}
		record, ok := readOwnRecord(dir, bench)
		if !ok || (project != record.Base && project != record.Bench) {
			continue
		}
		actual, ok := inspectOwnWorkbench(record.Base, bench)
		return ok && actual == record && ownPlainTarget(bench, target, record.BenchID)
	}
	return false
}

// BackfillOwnWorkbenches records provenance for every listed workbench that
// has no current record. Workbenches made before provenance existed are
// reused for weeks (the pool is never one per task), so without this the
// own-workbench write exemption never reaches them and every redirect or
// heredoc inside a lane's own slot raises an approval:wipe card. It runs only
// from trusted workbench verbs, re-verifies Git linkage on each entry, and
// returns how many records it wrote. Failures are skipped: no record means no
// exemption, the safe default.
func BackfillOwnWorkbenches(supportDir, home, baseDir string, benches []State) int {
	wrote := 0
	for _, b := range benches {
		if b.Missing || b.Dir == "" {
			continue
		}
		if ownRecordCurrent(supportDir, baseDir, b.Dir) {
			continue
		}
		if RecordOwnWorkbench(supportDir, home, baseDir, b.Dir) == nil && ownRecordCurrent(supportDir, baseDir, b.Dir) {
			wrote++
		}
	}
	return wrote
}

func ownRecordCurrent(supportDir, baseDir, benchDir string) bool {
	base, bench := canonicalOwnDir(baseDir), canonicalOwnDir(benchDir)
	support, err := filepath.EvalSymlinks(supportDir)
	if err != nil || base == "" || bench == "" {
		return false
	}
	record, ok := readOwnRecord(filepath.Join(support, "projects"), bench)
	if !ok {
		return false
	}
	actual, ok := inspectOwnWorkbench(base, bench)
	return ok && actual == record
}

func ownRecordName(bench string) string {
	return fmt.Sprintf("own-workbench-%x.json", sha256.Sum256([]byte(bench)))
}

func canonicalOwnDir(path string) string {
	if !filepath.IsAbs(path) {
		return ""
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return ""
	}
	fi, err := os.Lstat(real)
	if err != nil || !fi.IsDir() {
		return ""
	}
	return real
}

func ownCodeDir(home string) string {
	realHome := canonicalOwnDir(home)
	if realHome == "" {
		return ""
	}
	code := filepath.Join(realHome, "Code")
	if canonicalOwnDir(code) != code {
		return ""
	}
	return code
}

func ownDescendant(root, path string) bool {
	return root != "" && strings.HasPrefix(path, root+string(os.PathSeparator))
}

func ownStateDirectory(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0o022 != 0 {
		return false
	}
	var stat unix.Stat_t
	return unix.Lstat(path, &stat) == nil && stat.Uid == uint32(os.Geteuid()) && stat.Mode&unix.S_IFMT == unix.S_IFDIR
}

func readOwnRecord(dir, bench string) (ownWorkbenchRecord, bool) {
	var record ownWorkbenchRecord
	dfd, err := unix.Open(dir, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return record, false
	}
	defer unix.Close(dfd)
	var stat unix.Stat_t
	if err := unix.Fstat(dfd, &stat); err != nil || stat.Uid != uint32(os.Geteuid()) || stat.Mode&0o022 != 0 {
		return record, false
	}
	fd, err := unix.Openat(dfd, ownRecordName(bench), unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return record, false
	}
	if err := unix.Fstat(fd, &stat); err != nil || stat.Uid != uint32(os.Geteuid()) ||
		stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Mode&0o777 != 0o600 || stat.Nlink != 1 {
		unix.Close(fd)
		return record, false
	}
	body, _, ok := readOwnFile(fd)
	if !ok || json.Unmarshal(body, &record) != nil || record.Version != 1 || record.Bench != bench {
		return record, false
	}
	return record, true
}

func ownDirectoryID(path string) (ownFileIdentity, bool) {
	var stat unix.Stat_t
	if err := unix.Lstat(path, &stat); err != nil || stat.Mode&unix.S_IFMT != unix.S_IFDIR {
		return ownFileIdentity{}, false
	}
	return ownFileIdentity{Device: uint64(stat.Dev), Inode: uint64(stat.Ino)}, true
}

func readOwnFile(fd int) ([]byte, ownFileIdentity, bool) {
	f := os.NewFile(uintptr(fd), "workbench-provenance")
	defer f.Close()
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil || stat.Mode&unix.S_IFMT != unix.S_IFREG ||
		stat.Nlink != 1 || stat.Size <= 0 || stat.Size > ownRecordLimit {
		return nil, ownFileIdentity{}, false
	}
	body, err := io.ReadAll(io.LimitReader(f, ownRecordLimit+1))
	if err != nil || len(body) > ownRecordLimit {
		return nil, ownFileIdentity{}, false
	}
	return body, ownFileIdentity{Device: uint64(stat.Dev), Inode: uint64(stat.Ino)}, true
}

func readOwnLinkFile(path string) ([]byte, ownFileIdentity, bool) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, ownFileIdentity{}, false
	}
	return readOwnFile(fd)
}

func inspectOwnWorkbench(base, bench string) (ownWorkbenchRecord, bool) {
	var empty ownWorkbenchRecord
	if base == "" || bench == "" || base == bench ||
		filepath.Dir(bench) != filepath.Join(filepath.Dir(base), DirName) ||
		canonicalOwnDir(base) != base || canonicalOwnDir(bench) != bench {
		return empty, false
	}
	baseID, baseOK := ownDirectoryID(base)
	benchID, benchOK := ownDirectoryID(bench)
	common := filepath.Join(base, ".git")
	if !baseOK || !benchOK || canonicalOwnDir(common) != common {
		return empty, false
	}
	dotGit := filepath.Join(bench, ".git")
	link, dotGitID, ok := readOwnLinkFile(dotGit)
	if !ok {
		return empty, false
	}
	loc, ok := strings.CutPrefix(strings.TrimSpace(string(link)), "gitdir: ")
	if !ok || !filepath.IsAbs(loc) || loc != filepath.Clean(loc) ||
		filepath.Dir(loc) != filepath.Join(common, "worktrees") || canonicalOwnDir(loc) != loc {
		return empty, false
	}
	metaID, ok := ownDirectoryID(loc)
	if !ok {
		return empty, false
	}
	back, _, ok := readOwnLinkFile(filepath.Join(loc, "gitdir"))
	if !ok || strings.TrimSpace(string(back)) != dotGit {
		return empty, false
	}
	commonLink, _, ok := readOwnLinkFile(filepath.Join(loc, "commondir"))
	if !ok || strings.TrimSpace(string(commonLink)) != "../.." {
		return empty, false
	}
	return ownWorkbenchRecord{Version: 1, Base: base, Bench: bench, Metadata: loc,
		BaseID: baseID, BenchID: benchID, MetaID: metaID, LinkID: dotGitID}, true
}

func ownPlainTarget(bench, target string, benchID ownFileIdentity) bool {
	rel, err := filepath.Rel(bench, target)
	if err != nil || !ownDescendant(bench, target) {
		return false
	}
	const dirFlags = unix.O_RDONLY | unix.O_NOFOLLOW | unix.O_DIRECTORY | unix.O_CLOEXEC
	fd, err := unix.Open(bench, dirFlags, 0)
	if err != nil {
		return false
	}
	defer func() { unix.Close(fd) }()
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil ||
		(ownFileIdentity{Device: uint64(stat.Dev), Inode: uint64(stat.Ino)}) != benchID {
		return false
	}
	parts := strings.Split(rel, string(os.PathSeparator))
	for i, part := range parts {
		// A linked worktree's own .git file is part of the proof.
		if strings.EqualFold(part, ".git") {
			return false
		}
		last := i == len(parts)-1
		if last {
			err := unix.Fstatat(fd, part, &stat, unix.AT_SYMLINK_NOFOLLOW)
			return errors.Is(err, unix.ENOENT) ||
				(err == nil && uint64(stat.Dev) == benchID.Device &&
					stat.Mode&unix.S_IFMT == unix.S_IFREG && stat.Nlink == 1)
		}
		next, err := unix.Openat(fd, part, dirFlags, 0)
		if err != nil {
			return false
		}
		unix.Close(fd)
		fd = next
		if err := unix.Fstat(fd, &stat); err != nil || uint64(stat.Dev) != benchID.Device {
			return false
		}
	}
	return false
}
