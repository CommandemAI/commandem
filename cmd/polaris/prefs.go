package main

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/example-org/private-repo/internal/i18n"
	"github.com/example-org/private-repo/internal/support"
)

// knownPrefs lists every preference key, its description, and valid
// values (empty slice = freeform). The slice is the single source of
// truth for `polaris prefs` listing and validation.
var knownPrefs = []struct {
	Key   string
	Desc  string
	Valid []string // empty = any string accepted
}{
	{
		Key:   "default_mode",
		Desc:  "claude permission mode used when --mode is not explicitly set",
		Valid: []string{"plan", "acceptEdits", "dontAsk", "bypassPermissions", "default"},
	},
	{
		Key:  "worker_mem_limit_mb",
		Desc: "RSS memory limit in MB for worker subprocesses (0 = no limit)",
	},
	{
		Key:  "attention_decay_hours",
		Desc: "auto-snooze projects in attention for longer than this (default 24, 0 = disabled)",
	},
	{
		Key:  "ntfy_topic",
		Desc: "ntfy.sh topic for `polaris digest --send ntfy` (overridden by POLARIS_NTFY_TOPIC env)",
	},
	{
		Key:   "lang",
		Desc:  "preferred UI locale (overridden by POLARIS_LANG env; default: detect from LC_ALL/LANG)",
		Valid: i18n.Locales(),
	},
}

// cmdPrefs is the global preference get/set surface.
//
//	polaris prefs                         # list all
//	polaris prefs default_mode            # show one
//	polaris prefs default_mode plan       # set one
//	polaris prefs default_mode --clear    # reset to built-in default
func cmdPrefs(cmd *cobra.Command, args []string) int {
	clear, _ := cmd.Flags().GetBool("clear")
	rest := args

	prefs, err := support.LoadPreferences()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}

	// No args: list all preferences.
	if len(rest) == 0 && !clear {
		return prefsListAll(prefs)
	}

	if len(rest) == 0 && clear {
		fmt.Fprintln(os.Stderr, "polaris: --clear requires a preference key.")
		return 2
	}

	key := rest[0]
	if !isKnownPref(key) {
		fmt.Fprintf(os.Stderr, "polaris: unknown preference %q.\n", key)
		fmt.Fprintln(os.Stderr, "polaris: known keys:")
		for _, kp := range knownPrefs {
			fmt.Fprintf(os.Stderr, "  %s\n", kp.Key)
		}
		return 2
	}

	// Clear: reset to built-in default.
	if clear {
		if err := prefsClear(&prefs, key); err != nil {
			fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
			return 1
		}
		fmt.Printf("polaris: cleared %s (built-in default applies).\n", key)
		return 0
	}

	// Get: show current value.
	if len(rest) == 1 {
		return prefsGet(prefs, key)
	}

	// Set: validate and write.
	value := rest[1]
	if len(rest) > 2 {
		fmt.Fprintln(os.Stderr, "polaris: too many arguments (expected: polaris prefs <key> <value>).")
		return 2
	}
	if err := prefsSet(&prefs, key, value); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	fmt.Printf("polaris: %s = %s\n", key, value)
	return 0
}

func prefsListAll(prefs support.Preferences) int {
	fmt.Printf("polaris preferences (%s):\n\n", support.PrefsPath())
	for _, kp := range knownPrefs {
		val := prefsGetValue(prefs, kp.Key)
		display := val
		if display == "" {
			display = "(not set)"
		}
		fmt.Printf("  %-20s %s\n", kp.Key, display)
	}
	return 0
}

func prefsGet(prefs support.Preferences, key string) int {
	val := prefsGetValue(prefs, key)
	if val == "" {
		fmt.Printf("polaris: %s is not set (built-in default applies).\n", key)
	} else {
		fmt.Printf("%s\n", val)
	}
	return 0
}

func prefsGetValue(prefs support.Preferences, key string) string {
	switch key {
	case "default_mode":
		return prefs.DefaultMode
	case "worker_mem_limit_mb":
		if prefs.WorkerMemLimitMB > 0 {
			return fmt.Sprintf("%d", prefs.WorkerMemLimitMB)
		}
		return ""
	case "attention_decay_hours":
		if prefs.AttentionDecayHours > 0 {
			return fmt.Sprintf("%d", prefs.AttentionDecayHours)
		}
		return ""
	case "ntfy_topic":
		return prefs.NtfyTopic
	case "lang":
		return prefs.Lang
	}
	return ""
}

func prefsSet(prefs *support.Preferences, key, value string) error {
	kp := lookupPref(key)
	if kp == nil {
		return fmt.Errorf("unknown preference %q", key)
	}
	if len(kp.Valid) > 0 {
		valid := false
		for _, v := range kp.Valid {
			if v == value {
				valid = true
				break
			}
		}
		if !valid {
			sorted := append([]string{}, kp.Valid...)
			sort.Strings(sorted)
			return fmt.Errorf("invalid value %q for %s (valid: %s)",
				value, key, strings.Join(sorted, ", "))
		}
	}
	switch key {
	case "default_mode":
		prefs.DefaultMode = value
	case "worker_mem_limit_mb":
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 {
			return fmt.Errorf("invalid value %q for %s (must be a non-negative integer)", value, key)
		}
		prefs.WorkerMemLimitMB = n
	case "attention_decay_hours":
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 {
			return fmt.Errorf("invalid value %q for %s (must be a non-negative integer)", value, key)
		}
		prefs.AttentionDecayHours = n
	case "ntfy_topic":
		prefs.NtfyTopic = value
	case "lang":
		prefs.Lang = value
	}
	return support.SavePreferences(*prefs)
}

func prefsClear(prefs *support.Preferences, key string) error {
	switch key {
	case "default_mode":
		prefs.DefaultMode = ""
	case "worker_mem_limit_mb":
		prefs.WorkerMemLimitMB = 0
	case "attention_decay_hours":
		prefs.AttentionDecayHours = 0
	case "ntfy_topic":
		prefs.NtfyTopic = ""
	case "lang":
		prefs.Lang = ""
	}
	return support.SavePreferences(*prefs)
}

func isKnownPref(key string) bool {
	return lookupPref(key) != nil
}

func lookupPref(key string) *struct {
	Key   string
	Desc  string
	Valid []string
} {
	for i := range knownPrefs {
		if knownPrefs[i].Key == key {
			return &knownPrefs[i]
		}
	}
	return nil
}
