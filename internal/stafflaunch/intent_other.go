//go:build !darwin && !linux

package stafflaunch

import "os"

type intentDirectory struct{}

func openIntentDirectory(string, bool) (intentDirectory, error) {
	return intentDirectory{}, ErrUnavailable
}

func (intentDirectory) close()                        {}
func (intentDirectory) create(string, []byte) error   { return ErrUnavailable }
func (intentDirectory) open(string) (*os.File, error) { return nil, ErrUnavailable }
func (intentDirectory) remove(string, *os.File) error { return ErrUnavailable }
func lockIntentFile(*os.File) error                   { return ErrUnavailable }
