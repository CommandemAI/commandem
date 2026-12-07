//go:build !unix

package main

import "os"

func inheritedSlotVMFiles() []*os.File { return nil }
