//go:build !darwin && !linux

package matrixrefreshjournal

import "os"

func supported() bool                                             { return false }
func privateRegular(os.FileInfo) bool                             { return false }
func privateDirectory(os.FileInfo) bool                           { return false }
func openRoot(string, bool) (*os.File, error)                     { return nil, errUnavailable }
func openAt(*os.File, string, int, os.FileMode) (*os.File, error) { return nil, errUnavailable }
func tryLock(*os.File, bool) error                                { return errUnavailable }
func unlock(*os.File) error                                       { return errUnavailable }
func renameAt(*os.File, string, string) error                     { return errUnavailable }
