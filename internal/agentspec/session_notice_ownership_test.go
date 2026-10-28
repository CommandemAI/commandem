package agentspec

// Baseline-compatible architectural requirement. This invokes no provider and
// requires no proposed fields/types, so current source can reach the assertion.
import (
	"go/ast"
	"go/token"
	"strconv"
	"testing"
)

func TestSessionNoticeCopyNotEmbeddedInProxy(t *testing.T) {
	frozen := map[string]bool{
		"Antigravity uses its native permissions with the terminal sandbox enabled. Headless tools needing approval are denied; choose Full access explicitly for coding turns that require them. Live approval cards and shared project grants are unavailable. Plan mode is an instruction, not a read-only boundary.":                                                                                                                                                                      true,
		"Antigravity approvals are live: Commandem installed a PreToolUse hook into .agents/hooks.json and runs this turn with native permissions fully delegated to Commandem (--dangerously-skip-permissions). Shell and file-writing tool calls show an approval card here, with the same shared project grants other agents use. The hard guardrail floor is never lifted here (no override is wired for Antigravity). Plan mode stays a planning instruction, not a read-only boundary.": true,
		"Antigravity Full access is active: its native --dangerously-skip-permissions mode auto-approves every tool and disables the terminal sandbox. Live approval cards and shared project grants are unavailable.":                                                                                                                                                                                                                                                                        true,
	}
	proxy := sourceFile(t, "internal/agents/agentproxy.go")
	ast.Inspect(proxy, func(node ast.Node) bool {
		literal, ok := node.(*ast.BasicLit)
		if !ok || literal.Kind != token.STRING {
			return true
		}
		value, err := strconv.Unquote(literal.Value)
		if err == nil && frozen[value] {
			t.Fatal("SESSION_NOTICE_COPY_STILL_EMBEDDED_IN_PROXY")
		}
		return true
	})
}
