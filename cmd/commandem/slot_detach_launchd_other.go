//go:build !darwin

package main

import "errors"

const (
	slotEnvFileEnv = "COMMANDEM_SLOT_ENV_FILE"
)

func slotLaunchdSubmit(id, exe string, args, env []string, cwd, logPath, envFile string) (string, error) {
	return "", errors.New("launchd is macOS only")
}
func slotAdoptLaunchdEnv() (string, error)  { return "", nil }
func slotLaunchdForget(label string)        {}
func slotEnvFilePath(dir, id string) string { return "" }
func slotLaunchdRemove(label string) error  { return nil }
