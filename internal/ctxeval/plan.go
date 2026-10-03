package ctxeval

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
)

// SelectTasks validates exact IDs and preserves battery order, not flag order.
// An empty selector preserves the legacy battery. Never silently broaden an
// unknown, duplicate, or empty explicit selection into the whole battery.
func SelectTasks(tasks []Task, ids []string) ([]Task, error) {
	if len(ids) == 0 {
		return tasks, nil
	}
	known := make(map[string]bool, len(tasks))
	for _, task := range tasks {
		known[task.ID] = true
	}
	wanted := make(map[string]bool, len(ids))
	for _, id := range ids {
		if strings.TrimSpace(id) == "" || id != strings.TrimSpace(id) {
			return nil, fmt.Errorf("task IDs must be nonempty and have no surrounding whitespace")
		}
		if !known[id] {
			return nil, fmt.Errorf("task %q is not in the selected battery", id)
		}
		if wanted[id] {
			return nil, fmt.Errorf("task %q is selected more than once", id)
		}
		wanted[id] = true
	}
	out := make([]Task, 0, len(ids))
	for _, task := range tasks {
		if wanted[task.ID] {
			out = append(out, task)
		}
	}
	return out, nil
}

// Workload distinguishes scored arm outcomes from Query invocations. One
// multi-turn outcome invokes Query up to 1+len(Steps) times. Provider errors
// can shorten it; this is an upper bound, not a billing or transport-retry cap.
type Workload struct {
	Outcomes int `json:"outcomes"`
	Calls    int `json:"calls"`
}

func PlanWorkload(tasks []Task, trials int) (Workload, error) {
	if trials <= 0 {
		return Workload{}, fmt.Errorf("trials must be positive")
	}
	maxInt := int(^uint(0) >> 1)
	if trials > maxInt/2 {
		return Workload{}, fmt.Errorf("planned workload overflows the call counter")
	}
	perTask := 2 * trials
	if len(tasks) > maxInt/perTask {
		return Workload{}, fmt.Errorf("planned workload overflows the outcome counter")
	}
	work := Workload{Outcomes: len(tasks) * perTask}
	for _, task := range tasks {
		if len(task.Steps) == maxInt || len(task.Steps)+1 > (maxInt-work.Calls)/perTask {
			return Workload{}, fmt.Errorf("planned workload overflows the call counter")
		}
		work.Calls += (len(task.Steps) + 1) * perTask
	}
	return work, nil
}

// TaskDefinitionDigest hashes the data inputs and checker description, NOT the
// executable Check function. Freeze the source commit and binary separately.
// The inputs are intentionally not emitted: a project-brief can contain private
// context. Public plans expose only metadata and the resulting digest.
func TaskDefinitionDigest(task Task) string {
	fields := []string{
		"ctxeval-task-definition-v1", task.ID, task.Kind, task.Artifact,
		task.Family, strconv.Itoa(task.Rung), task.RungName, task.Relevance,
		task.Prompt, task.Context, task.CheckDoc, strconv.Itoa(len(task.Steps)),
	}
	fields = append(fields, task.Steps...)
	return definitionHash(fields)
}

func TaskDefinitionsDigest(tasks []Task) string {
	fields := []string{"ctxeval-task-definitions-v1", BatteryVersion, strconv.Itoa(len(tasks))}
	for _, task := range tasks {
		fields = append(fields, TaskDefinitionDigest(task))
	}
	return definitionHash(fields)
}

// Length-prefixed raw bytes prevent concatenation ambiguity and preserve
// malformed UTF-8 exactly; JSON encoding would replace different invalid
// bytes with the same character. The domain field versions the encoding.
func definitionHash(fields []string) string {
	h := sha256.New()
	for _, field := range fields {
		fmt.Fprintf(h, "%d:", len(field))
		h.Write([]byte(field))
	}
	return hex.EncodeToString(h.Sum(nil))
}
