//go:build !windows

package actions

import "syscall"

func execProviderSignIn(bin string, args, env []string) error {
	return syscall.Exec(bin, append([]string{bin}, args...), env)
}
