//go:build !darwin && !linux

package announce

import "errors"

func appendArchiveLine(directory, name string, line []byte) error {
	return errors.New("archive write refused: safe descriptor-relative append is unavailable on this platform; record kept live")
}
