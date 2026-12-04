package support

import "os"

// DevEnv is the per-process switch for developer-only instruments.
const DevEnv = "COMMANDEM_DEV"

// DevMode reports whether developer-only instruments are on: COMMANDEM_DEV=1
// in the environment, or `dev_mode = true` in settings.toml (`commandem prefs
// dev_mode true`). Off by default and not for normal use. It gates the
// `commandem diag` verbs, the app's "Capture Lag Sample" menu item and the
// app's memory and stall loggers, and nothing else. A read-only preference
// load is used so asking never rewrites or migrates the settings file.
func DevMode() bool {
	return devModeResolve(os.Getenv(DevEnv), func() bool {
		p, err := LoadPreferencesReadOnly()
		return err == nil && p.DevMode
	})
}

// devModeResolve is the pure rule: env "1" wins, otherwise the pref decides.
func devModeResolve(env string, pref func() bool) bool {
	if env == "1" {
		return true
	}
	return pref()
}
