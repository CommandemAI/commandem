package agents

// Pure existing-candidate API controls. No shell, provider or tool is run.
import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func literalExecCandidateObservation(t *testing.T, input, target string, want bool) {
	t.Helper()
	actual := codexDenyCandidates(input)
	found := false
	for _, candidate := range actual {
		found = found || candidate == target
	}
	raw, err := json.Marshal(map[string]any{"input": input, "target": target, "candidates": actual, "target_found": found})
	if err != nil {
		t.Fatalf("EXEC_PREFIX_INVALID: actual candidate encoding failed: %v", err)
	}
	t.Logf("EXEC_PREFIX_ACTUAL_JSON %s", raw)
	if found != want {
		t.Errorf("EXEC_PREFIX_COVERAGE_WRONG: input=%q target=%q found=%v want=%v actual=%q", input, target, found, want, actual)
	}
}

func TestLiteralExecPrefixCandidateCoverage(t *testing.T) {
	const target = "ssh fixture-host"
	for _, tc := range []struct{ name, input string }{
		{"command", "command ssh fixture-host"},
		{"exec", "exec ssh fixture-host"},
		{"builtin_command", "builtin command ssh fixture-host"},
		{"builtin_exec", "builtin exec ssh fixture-host"},
		{"nohup", "nohup ssh fixture-host"},
		{"time", "time ssh fixture-host"},
		{"nice_default", "nice ssh fixture-host"},
		{"nice_adjustment", "nice -n 7 ssh fixture-host"},
		{"nice_negative_adjustment", "nice -n -7 ssh fixture-host"},
		{"env_plain", "env ssh fixture-host"},
		{"env_assignment", "env MODE=owned ssh fixture-host"},
		{"env_empty_assignment", "env MODE= ssh fixture-host"},
		{"env_ignore", "env -i MODE=owned ssh fixture-host"},
		{"env_unset", "env -u TOKEN MODE=owned ssh fixture-host"},
		{"env_combined", "env -i -u TOKEN MODE=owned command ssh fixture-host"},
		{"absolute_env", "/usr/bin/env MODE=owned ssh fixture-host"},
		{"prefix_before_shell", "command sh -c 'ssh fixture-host'"},
		{"prefix_inside_shell", "sh -c 'command ssh fixture-host'"},
		{"later_prefixed_segment", "printf owned && command ssh fixture-host"},
		{"repeated_distinct", "env -i MODE=owned nice -n 3 nohup time exec command ssh fixture-host"},
		{"sudo", "sudo ssh fixture-host"},
		{"sudo_user_flag", "sudo -n -u root ssh fixture-host"},
		{"xargs", "xargs ssh fixture-host"},
		{"xargs_value_flags", "xargs -n 1 -I {} ssh fixture-host"},
		{"leading_assignment", "MODE=owned ssh fixture-host"},
		{"eighth_prefix", strings.Repeat("command ", 8) + target},
	} {
		t.Run(tc.name, func(t *testing.T) { literalExecCandidateObservation(t, tc.input, target, true) })
	}
}

func TestLiteralExecPrefixCandidateOpposites(t *testing.T) {
	const target = "ssh fixture-host"
	for _, tc := range []struct{ name, input string }{
		{"command_query_v", "command -v ssh fixture-host"},
		{"command_query_V", "command -V ssh fixture-host"},
		{"nested_env_query", "env MODE=owned command -v ssh fixture-host"},
		{"nested_builtin_query", "builtin command -V ssh fixture-host"},
		{"ordinary_printf", "command printf owned"},
		{"malformed_command_flag", "command -z ssh fixture-host"},
		{"malformed_exec_flag", "exec -z ssh fixture-host"},
		{"malformed_nice_missing_value", "nice -n ssh fixture-host"},
		{"malformed_nice_flag", "nice -x ssh fixture-host"},
		{"malformed_env_flag", "env -z ssh fixture-host"},
		{"malformed_env_unset_missing", "env -u"},
		{"malformed_env_unset_name", "env -u NOT=NAME ssh fixture-host"},
		{"quoted_env_value", "env MODE='two words' ssh fixture-host"},
		{"variable_env_value", "env MODE=$OTHER ssh fixture-host"},
		{"builtin_external_invalid", "builtin ssh fixture-host"},
		{"sudo_unknown_flag_held", "sudo -z ssh fixture-host"},
		{"sudo_alone_held", "sudo -n"},
		{"xargs_alone_held", "xargs -n1"},
		{"assignment_quoted_held", "MODE='two words' ssh fixture-host"},
		{"assignment_variable_held", "MODE=$OTHER ssh fixture-host"},
		{"eval_held", "eval ssh fixture-host"},
		{"find_exec_held", "find . -exec ssh fixture-host {}"},
		{"ninth_prefix_bound", strings.Repeat("command ", 9) + target},
	} {
		t.Run(tc.name, func(t *testing.T) { literalExecCandidateObservation(t, tc.input, target, false) })
	}
}

func TestLiteralExecPrefixLegacyCandidateOrder(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		want        []string
	}{
		{"direct_floor", "ssh fixture-host", []string{"ssh fixture-host"}},
		{"existing_wrapper", "sh -c 'ssh fixture-host'", []string{"sh -c 'ssh fixture-host'", "ssh fixture-host"}},
		{"existing_later", "printf owned && ssh fixture-host", []string{"printf owned && ssh fixture-host", "printf owned", "ssh fixture-host"}},
		{"ordinary", "printf owned", []string{"printf owned"}},
		{"empty", "", []string{""}},
		{"nested_shell_not_expanded", "sh -c 'sh -c \"ssh fixture-host\"'", []string{"sh -c 'sh -c \"ssh fixture-host\"'", "sh -c \"ssh fixture-host\""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			actual := codexDenyCandidates(tc.input)
			raw, _ := json.Marshal(map[string]any{"input": tc.input, "candidates": actual})
			t.Logf("EXEC_PREFIX_LEGACY_ACTUAL_JSON %s", raw)
			if !reflect.DeepEqual(actual, tc.want) {
				t.Errorf("EXEC_PREFIX_LEGACY_ORDER_CHANGED: input=%q actual=%q want=%q", tc.input, actual, tc.want)
			}
		})
	}
}
