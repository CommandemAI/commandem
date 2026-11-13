package journal

// Fault, crash and no-lock routes exist only in test binaries.
import (
	"io"
	"os"
	"sync"
	"time"
)

type splitTestFile struct {
	appendFile
	cut         int
	split       bool
	beforeCrash func()
	beforeSplit func() error
	afterHalf   func() error
}

func (f *splitTestFile) Write(b []byte) (int, error) {
	if f.cut != 0 {
		k := f.cut
		if k == -2 {
			k = len(b) / 2
		}
		if k == -1 {
			k = len(b) - 1
		}
		if k < 1 {
			k = 1
		}
		if k > len(b) {
			k = len(b)
		}
		n, err := f.appendFile.Write(b[:k])
		if err != nil {
			return n, err
		}
		if f.beforeCrash != nil {
			f.beforeCrash()
		}
		p, _ := os.FindProcess(os.Getpid())
		_ = p.Kill()
		select {}
	}
	if !f.split {
		return f.appendFile.Write(b)
	}
	if f.beforeSplit != nil {
		if err := f.beforeSplit(); err != nil {
			return 0, err
		}
	}
	half := len(b) / 2
	n, err := f.appendFile.Write(b[:half])
	if err != nil {
		return n, err
	}
	if f.afterHalf != nil {
		if n != half {
			return n, io.ErrShortWrite
		}
		if err := f.afterHalf(); err != nil {
			return n, err
		}
	} else {
		time.Sleep(time.Millisecond)
	}
	m, err := f.appendFile.Write(b[half:])
	return n + m, err
}
func testFileRoute(j *Journal, cut int, split, noLock bool, firstSplit ...func(string) error) {
	ops := j.fs()
	open := ops.openFile
	var first sync.Once
	ops.openFile = func(p string, flags int, mode os.FileMode) (appendFile, error) {
		f, err := open(p, flags, mode)
		if err != nil {
			return nil, err
		}
		wrapped := &splitTestFile{appendFile: f, cut: cut, split: split}
		// Only the first unlocked split receives the parent-owned barrier. All
		// normal locked writes retain the exact original split/sync/checkpoint path.
		if split && noLock && len(firstSplit) == 1 && firstSplit[0] != nil {
			first.Do(func() {
				wrapped.beforeSplit = func() error { return firstSplit[0]("ready") }
				wrapped.afterHalf = func() error { return firstSplit[0]("half") }
			})
		}
		return wrapped, nil
	}
	if noLock {
		// Companion fairness implementation routes acquisition through blockLock.
		// This harmful TEST-ONLY arm must bypass that primitive as well.
		ops.blockLock = func(*os.File) error { return nil }
		ops.tryLock = func(*os.File) (bool, error) { return true, nil }
		ops.unlock = func(*os.File) error { return nil }
	}
	j.ops = &ops
}
