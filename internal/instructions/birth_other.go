//go:build !darwin

package instructions

import (
	"os"
	"time"
)

func birthTime(fi os.FileInfo) time.Time { return fi.ModTime() }
