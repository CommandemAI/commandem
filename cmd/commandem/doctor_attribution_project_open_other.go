//go:build !darwin && !linux

package main

import "os"

func doctorAttributionProjectOpenFlags(bool) (int, bool)  { return 0, false }
func doctorAttributionProjectSingleLink(os.FileInfo) bool { return false }
