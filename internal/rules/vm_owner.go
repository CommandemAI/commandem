package rules

import (
	"crypto/sha256"
	"fmt"
	"sort"
	"strings"
	"time"
)

// TriggerVMDeadOwner fires for a running VM whose every recorded owner
// process is gone (Mission m-d881024a task 4). vm-run.sh records an owner
// per run (6cb139e41) and internal/vmowner derives dead owners; until this
// trigger nothing surfaced them, so an orphaned VM held memory and a VM
// slot with no one to stop it.
const TriggerVMDeadOwner = "vm_dead_owner"

// AdmDeadOwnerVM is one running VM with no live owner. Label is the last
// owner's run label, when recorded.
type AdmDeadOwnerVM struct {
	VM    string
	Label string
}

// DeadOwnerVMTriggers returns one escalation per dead-owner VM. The ID is a
// hash of the VM name alone, so a VM that stays orphaned wakes the watch once.
func DeadOwnerVMTriggers(now time.Time, vms []AdmDeadOwnerVM) []AdmiralEscalation {
	var hit []AdmDeadOwnerVM
	for _, v := range vms {
		v.VM = strings.TrimSpace(v.VM)
		if v.VM != "" {
			hit = append(hit, v)
		}
	}
	sort.Slice(hit, func(i, j int) bool { return hit[i].VM < hit[j].VM })
	var out []AdmiralEscalation
	for _, v := range hit {
		h := sha256.New()
		fmt.Fprintln(h, v.VM)
		ref := fmt.Sprintf("vm:%x", h.Sum(nil)[:6])
		last := "no run label recorded"
		if v.Label != "" {
			last = "last run " + v.Label
		}
		out = append(out, AdmiralEscalation{
			ID: TriggerVMDeadOwner + ":" + ref, Trigger: TriggerVMDeadOwner, Level: 0,
			Subject: "VM " + v.VM + " is running with no live owner",
			Evidence: fmt.Sprintf("Every process that started %s is gone (%s). If nothing still needs it, stop it with `tart stop %s`.",
				v.VM, last, v.VM),
			Since: now.UTC(), SourceRef: ref,
		})
	}
	return out
}
