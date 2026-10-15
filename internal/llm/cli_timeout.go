package llm

import (
	"errors"
	"os"
	"time"
)

const defaultCLIQueryTimeout = 10 * time.Minute
const cliQueryTimeoutEnv = "COMMANDEM_LLM_CLI_TIMEOUT"

// Effective at every call: no environment-derived package global, and no
// parsing error quotes an arbitrary environment value into user output.
func effectiveCLIQueryTimeout() (time.Duration, error) {
	raw, set := os.LookupEnv(cliQueryTimeoutEnv)
	if !set {
		return defaultCLIQueryTimeout, nil
	}
	bound, err := time.ParseDuration(raw)
	if err != nil || bound <= 0 {
		return 0, errors.New("COMMANDEM_LLM_CLI_TIMEOUT must be a positive duration")
	}
	return bound, nil
}
