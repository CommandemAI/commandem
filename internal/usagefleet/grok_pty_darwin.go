//go:build darwin

package usagefleet

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"unsafe"
)

// startGrokPty starts cmd with a new pseudo-terminal as its controlling
// terminal (stdlib only: /dev/ptmx and ioctls). The caller owns the master.
func startGrokPty(cmd *exec.Cmd, rows, cols uint16) (*os.File, error) {
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	ioctl := func(req uintptr, arg unsafe.Pointer) error {
		if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), req, uintptr(arg)); e != 0 {
			return e
		}
		return nil
	}
	const (
		tiocptygrant = 0x20007454
		tiocptyunlk  = 0x20007452
		tiocptygname = 0x40807453
	)
	var name [128]byte
	if err := firstErr(ioctl(tiocptygrant, nil), ioctl(tiocptyunlk, nil), ioctl(tiocptygname, unsafe.Pointer(&name[0]))); err != nil {
		master.Close()
		return nil, fmt.Errorf("pty setup: %w", err)
	}
	n := 0
	for n < len(name) && name[n] != 0 {
		n++
	}
	slave, err := os.OpenFile(string(name[:n]), os.O_RDWR, 0)
	if err != nil {
		master.Close()
		return nil, err
	}
	defer slave.Close()
	ws := struct{ Row, Col, X, Y uint16 }{Row: rows, Col: cols}
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, slave.Fd(), 0x80087467, uintptr(unsafe.Pointer(&ws))); e != 0 {
		master.Close()
		return nil, e
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := cmd.Start(); err != nil {
		master.Close()
		return nil, err
	}
	return master, nil
}

func firstErr(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}
