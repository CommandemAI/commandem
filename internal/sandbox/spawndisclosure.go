package sandbox

import (
	"errors"
	"fmt"
	"strings"
)

// NoSandbox is the profile value disclosed for an explicitly unconfined launch.
const NoSandbox = "NONE"

// SpawnOptions describes a provider route after it selects its normal sandbox
// and gate. Callers must leave existing routes unchanged when the new shared
// policy is disabled or the lane's role is exempt.
type SpawnOptions struct {
	Mode, Profile, ApprovalGate string
	WritableRoots               []string
	ConfinementAvailable        bool
	YOLO, AllowUnconfinedYOLO   bool
	Watched, Plan, AgentRun     bool
}

// SpawnDisclosure records the selected mode and actual filesystem posture for
// the caller to disclose on spawn. WritableRoots excludes unconfined launches.
type SpawnDisclosure struct {
	Mode          string   `json:"mode"`
	Profile       string   `json:"sandbox_profile"`
	WritableRoots []string `json:"writable_roots,omitempty"`
	ApprovalGate  string   `json:"approval_gate"`
}

// Select refuses a missing sandbox unless both YOLO controls are explicit and
// the watched interactive route retains an independent approval gate.
func (o SpawnOptions) Select() (SpawnDisclosure, error) {
	d := SpawnDisclosure{
		Mode: labelOrNone(o.Mode), Profile: labelOrNone(o.Profile),
		ApprovalGate: labelOrNone(o.ApprovalGate),
	}
	// Plan has more than one representation at providers' spawn seams.
	plan := o.Plan || strings.EqualFold(d.Mode, "plan")
	if o.YOLO && o.AllowUnconfinedYOLO {
		if !o.Watched || plan || o.AgentRun || d.ApprovalGate == NoSandbox {
			return SpawnDisclosure{}, errors.New("unconfined YOLO requires a watched interactive run with an independent approval gate")
		}
		d.Profile = NoSandbox
		return d, nil
	}
	if !o.ConfinementAvailable || d.Profile == NoSandbox {
		return SpawnDisclosure{}, errors.New("requested sandbox is unavailable; refusing to start without confinement")
	}
	d.WritableRoots = append([]string(nil), o.WritableRoots...)
	return d, nil
}

// ApprovalGateLabel is the gate to disclose for a spawn: the gate's name when
// one is live for this launch, NoSandbox ("NONE") when it is not. Every engine
// routes its disclosed gate through here so the banner states the real posture.
func ApprovalGateLabel(name string, live bool) string {
	if !live {
		return NoSandbox
	}
	return labelOrNone(name)
}

func labelOrNone(value string) string {
	value = strings.TrimSpace(value)
	switch strings.ToLower(value) {
	case "", "none", "off", "disabled", "danger-full-access", "unknown":
		return NoSandbox
	}
	return value
}

// Notice summarizes the selected posture without exposing provider arguments.
func (d SpawnDisclosure) Notice() string {
	roots := NoSandbox
	if len(d.WritableRoots) != 0 {
		quoted := make([]string, 0, len(d.WritableRoots))
		for _, root := range d.WritableRoots {
			quoted = append(quoted, fmt.Sprintf("%q", root))
		}
		roots = strings.Join(quoted, ", ")
	}
	return fmt.Sprintf("Provider launch selected mode %q, sandbox %q, writable roots %s, and approval gate %q.",
		d.Mode, d.Profile, roots, d.ApprovalGate)
}

// CustomAutoNoticeText is the Custom auto spawn notice, pinned against
// contract/vocab.json custom_auto_spawn_notice. {lifted} and {sandbox} are
// replaced at spawn.
const CustomAutoNoticeText = "Custom auto lifts approval cards for ordinary work. These outward tools run and are logged: {lifted}. Your Deny rules, the approval list (erasing your home folder or a disk, Commandem's own permission files) and publishing or going public still stop. Sandbox: {sandbox}."

// CustomAutoNotice is the Notice variant for a Custom auto (bypassPermissions
// with the gate) spawn: what the mode lifts, what still stops, and the actual
// sandbox (NONE when the launch is not confined). Blocker 5, Mission m-625f8d30.
func (d SpawnDisclosure) CustomAutoNotice(lifted []string) string {
	l := "none"
	if len(lifted) != 0 {
		l = strings.Join(lifted, ", ")
	}
	return strings.NewReplacer("{lifted}", l, "{sandbox}", labelOrNone(d.Profile)).Replace(CustomAutoNoticeText)
}
