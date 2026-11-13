package journal

import (
	"io"
	"os"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/filelock"
	"github.com/CommandemAI/commandem/internal/support"
)

type appendFile interface {
	io.Writer
	Stat() (os.FileInfo, error)
	Sync() error
	Truncate(int64) error
	Close() error
}
type fsOps struct {
	blockLock       func(*os.File) error
	openRead        func(string) (*os.File, error)
	writeCheckpoint func(string, []byte) error
	syncDir         func(string) error
	readDir         func(string) ([]os.DirEntry, error)
	mkdirAll        func(string, os.FileMode) error
	openFile        func(string, int, os.FileMode) (appendFile, error)
	openLock        func(string, int, os.FileMode) (*os.File, error)
	tryLock         func(*os.File) (bool, error)
	unlock          func(*os.File) error
	guard           func(string) error
	testOrigin      func() bool
	isDefault       func(string) bool
}

func (j *Journal) fs() fsOps {
	if j.ops != nil {
		return *j.ops
	}
	return fsOps{blockLock: filelock.Lock, openRead: os.Open, writeCheckpoint: replaceCheckpoint, syncDir: syncJournalDirectory, readDir: os.ReadDir, mkdirAll: os.MkdirAll, openFile: func(p string, f int, m os.FileMode) (appendFile, error) { return os.OpenFile(p, f, m) }, openLock: os.OpenFile, tryLock: filelock.TryLock, unlock: filelock.Unlock, guard: support.GuardTestWrite, testOrigin: func() bool { return testing.Testing() || harnessOrigin() }, isDefault: defaultDir}
}

// The five-second lock budget is intentionally separate from provider timeouts.
const defaultLockBudget = 5 * time.Second
