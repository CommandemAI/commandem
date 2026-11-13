package journal

// Fault, crash and no-lock routes exist only in test binaries.
import (
	"os"
	"time"
)

type splitTestFile struct {
	appendFile
	cut         int
	split       bool
	beforeCrash func()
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
	half := len(b) / 2
	n, err := f.appendFile.Write(b[:half])
	if err != nil {
		return n, err
	}
	time.Sleep(time.Millisecond)
	m, err := f.appendFile.Write(b[half:])
	return n + m, err
}
func testFileRoute(j *Journal, cut int, split, noLock bool) {
	ops := j.fs()
	open := ops.openFile
	ops.openFile = func(p string, flags int, mode os.FileMode) (appendFile, error) {
		f, err := open(p, flags, mode)
		if err != nil {
			return nil, err
		}
		return &splitTestFile{appendFile: f, cut: cut, split: split}, nil
	}
	if noLock {
		ops.tryLock = func(*os.File) (bool, error) { return true, nil }
		ops.unlock = func(*os.File) error { return nil }
	}
	j.ops = &ops
}
