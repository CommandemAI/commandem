package agentattribution

import (
	"regexp"
	"strconv"
	"strings"
)

var agentOrder = []Agent{Claude, Codex, Gemini, Copilot, Aider, Grok}
var versionPattern = regexp.MustCompile("(?i)^(?:(?:claude(?: code)?|codex(?:-cli)?|github copilot(?: cli)?|copilot|aider|gemini|grok)[ /:]+)?v?([0-9]+)\\.([0-9]+)\\.([0-9]+)(-[0-9a-z.-]+)?(?: \\(claude code\\))?$")

// ParseVersion accepts bounded, single-line version output, never retaining it.
func ParseVersion(raw []byte) VersionEvidence {
	v := VersionEvidence{State: Unknown, Support: SupportUnknown, Reason: VersionNotObserved}
	if len(raw) == 0 || len(raw) > 256 {
		return v
	}
	s := strings.TrimSpace(string(raw))
	if strings.ContainsAny(s, "\r\n") {
		return v
	}
	m := versionPattern.FindStringSubmatch(s)
	if m == nil {
		return v
	}
	values := [3]uint64{}
	for i := range values {
		n, err := strconv.ParseUint(m[i+1], 10, 64)
		if err != nil {
			return v
		}
		values[i] = n
	}
	return VersionEvidence{State: Known, Version: Version{values[0], values[1], values[2]}, Prerelease: m[4] != "", Support: SupportUnknown}
}

func atLeast(v, min Version) bool {
	if v.Major != min.Major {
		return v.Major > min.Major
	}
	if v.Minor != min.Minor {
		return v.Minor > min.Minor
	}
	return v.Patch >= min.Patch
}

func knownAgent(a Agent) bool {
	for _, v := range agentOrder {
		if a == v {
			return true
		}
	}
	return false
}

func concreteScope(s Scope) bool { return s == User || s == Project || s == ProjectLocal }
func validScope(s Scope) bool    { return concreteScope(s) || s == Effective }

func capability(a Agent) CapabilityContract {
	c := CapabilityContract{Agent: a, CommitControl: ControlUnknown, PRControl: ControlUnknown, RepositoryScopeSupport: SupportUnknown}
	switch a {
	case Claude:
		// Evidence: claude-gemini FACTS b149fa5c, observed 2026-11-01.
		// Rolling documentation establishes configured semantics, not output.
		c.ID, c.CommitControl, c.PRControl = ClaudeContract, Documented, Documented
		c.DecoderImplemented, c.WriterImplemented = true, true
		c.ModernObjectMinimum, c.WholeFalseMinimum = &Version{2, 0, 62}, &Version{2, 1, 281}
		c.RepositoryScopeSupport = Supported
		c.SourceURLs = []string{"https://code.claude.com/docs/en/settings-reference#attribution"}
	case Copilot:
		// Evidence: vendor FINDINGS 207ba6e3. Repository minimum and
		// priority between coexisting aliases remain unestablished.
		c.ID, c.CommitControl, c.DecoderImplemented = CopilotContract, Documented, true
		c.ModernObjectMinimum, c.LegacyControlMinimum = &Version{1, 0, 10}, &Version{0, 0, 411}
		c.SourceURLs = []string{"https://docs.github.com/en/copilot/reference/copilot-cli-reference/cli-config-dir-reference"}
	case Aider:
		c.ID, c.CommitControl = AiderContract, Documented
		c.SourceURLs = []string{"https://aider.chat/docs/config/options.html"}
	case Codex:
		c.ID = CodexContract
	case Gemini:
		c.ID = GeminiContract
	case Grok:
		c.ID = GrokContract
	}
	return c
}

func versionSupport(a Agent, scope Scope, v VersionEvidence) Support {
	// Do not trust an injected Support field: recompute from parsed data.
	if v.State != Known || v.Prerelease {
		return SupportUnknown
	}
	switch a {
	case Claude:
		if atLeast(v.Version, Version{2, 0, 62}) {
			return Supported
		}
		return Unsupported
	case Copilot:
		if scope != User && scope != Effective {
			return SupportUnknown
		}
		if atLeast(v.Version, Version{0, 0, 411}) {
			return Supported
		}
		return Unsupported
	default:
		return SupportUnknown
	}
}

// SettingsReadSupported admits only a documented settings container supported
// by the observed version. Copilot's older legacy key does not establish that
// the current settings.json container existed then; config.json is never read.
func SettingsReadSupported(agent Agent, scope Scope, version VersionEvidence) bool {
	if !concreteScope(scope) || versionSupport(agent, scope, version) != Supported {
		return false
	}
	switch agent {
	case Claude:
		return capability(agent).DecoderImplemented
	case Copilot:
		return scope == User && atLeast(version.Version, *capability(agent).ModernObjectMinimum)
	default:
		return false
	}
}
