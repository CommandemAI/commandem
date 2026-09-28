package planningsync

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
)

// adversarialObject is the pure three-way state used by the conformance fake.
// It is deliberately not a persisted sync record: Mission 609 owns accepted
// revisions, tombstones, event ids, and retries.
type adversarialObject struct {
	Ref      ObjectRef
	Parent   *ObjectRef
	Fields   map[Field]string
	Revision string
	Deleted  bool
}

type adversarialConflict struct {
	Class string
	Field Field
}

func adversarialConflicts(base, local, remote adversarialObject) ([]adversarialConflict, error) {
	if base.Ref != local.Ref || base.Ref != remote.Ref {
		return nil, fmt.Errorf("three-way object identities do not match")
	}
	if strings.TrimSpace(base.Revision) == "" || strings.TrimSpace(local.Revision) == "" || strings.TrimSpace(remote.Revision) == "" {
		return nil, fmt.Errorf("three-way revisions are required")
	}
	localChanged := objectChanged(base, local)
	remoteChanged := objectChanged(base, remote)
	var conflicts []adversarialConflict
	if local.Deleted && remoteChanged && !remote.Deleted {
		conflicts = append(conflicts, adversarialConflict{Class: "local_delete_remote_edit"})
	}
	if remote.Deleted && localChanged && !local.Deleted {
		conflicts = append(conflicts, adversarialConflict{Class: "remote_delete_local_edit"})
	}
	if !local.Deleted && !remote.Deleted {
		if !sameRef(local.Parent, base.Parent) && !sameRef(remote.Parent, base.Parent) && !sameRef(local.Parent, remote.Parent) {
			conflicts = append(conflicts, adversarialConflict{Class: "concurrent_reparent", Field: FieldParent})
		}
		for _, field := range unionFields(base.Fields, local.Fields, remote.Fields) {
			baseValue := base.Fields[field]
			localValue := local.Fields[field]
			remoteValue := remote.Fields[field]
			if localValue != baseValue && remoteValue != baseValue && localValue != remoteValue {
				conflicts = append(conflicts, adversarialConflict{Class: "concurrent_field_edit", Field: field})
			}
		}
	}
	sort.Slice(conflicts, func(i, j int) bool {
		if conflicts[i].Class != conflicts[j].Class {
			return conflicts[i].Class < conflicts[j].Class
		}
		return conflicts[i].Field < conflicts[j].Field
	})
	return conflicts, nil
}

func objectChanged(base, other adversarialObject) bool {
	return base.Deleted != other.Deleted || !sameRef(base.Parent, other.Parent) || !reflect.DeepEqual(base.Fields, other.Fields)
}

func sameRef(left, right *ObjectRef) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func unionFields(values ...map[Field]string) []Field {
	seen := map[Field]bool{}
	for _, fields := range values {
		for field := range fields {
			seen[field] = true
		}
	}
	out := make([]Field, 0, len(seen))
	for field := range seen {
		out = append(out, field)
	}
	sortFields(out)
	return out
}

// adversarialCycle returns a stable cycle path across parent and dependency
// edges. The live graph/revision store is intentionally not modeled here.
func adversarialCycle(objects []PlanningObject) []ObjectRef {
	byRef := make(map[ObjectRef]PlanningObject, len(objects))
	for _, object := range objects {
		byRef[object.Ref] = object
	}
	state := map[ObjectRef]uint8{}
	stack := []ObjectRef{}
	stackIndex := map[ObjectRef]int{}
	var visit func(ObjectRef) []ObjectRef
	visit = func(ref ObjectRef) []ObjectRef {
		if state[ref] == 1 {
			start := stackIndex[ref]
			return append(append([]ObjectRef(nil), stack[start:]...), ref)
		}
		if state[ref] == 2 {
			return nil
		}
		state[ref] = 1
		stackIndex[ref] = len(stack)
		stack = append(stack, ref)
		object := byRef[ref]
		for _, next := range adversarialEdges(object, byRef) {
			if cycle := visit(next); len(cycle) > 0 {
				return cycle
			}
		}
		stack = stack[:len(stack)-1]
		delete(stackIndex, ref)
		state[ref] = 2
		return nil
	}
	refs := make([]ObjectRef, 0, len(byRef))
	for ref := range byRef {
		refs = append(refs, ref)
	}
	sort.Slice(refs, func(i, j int) bool { return objectRefLess(refs[i], refs[j]) })
	for _, ref := range refs {
		if cycle := visit(ref); len(cycle) > 0 {
			return cycle
		}
	}
	return []ObjectRef{}
}

func adversarialEdges(object PlanningObject, known map[ObjectRef]PlanningObject) []ObjectRef {
	var edges []ObjectRef
	if object.Parent != nil {
		if _, ok := known[*object.Parent]; ok {
			edges = append(edges, *object.Parent)
		}
	}
	for _, relation := range object.Relations {
		if relation.Kind != RelationDependsOn && relation.Kind != RelationBlocks {
			continue
		}
		if _, ok := known[relation.Target]; ok {
			edges = append(edges, relation.Target)
		}
	}
	sort.Slice(edges, func(i, j int) bool { return objectRefLess(edges[i], edges[j]) })
	return edges
}

func objectRefLess(left, right ObjectRef) bool {
	if left.Project != right.Project {
		return left.Project < right.Project
	}
	if left.Kind != right.Kind {
		return left.Kind < right.Kind
	}
	return left.ID < right.ID
}

func duplicateEventIDs(ids []string) ([]string, error) {
	seen := map[string]bool{}
	duplicates := map[string]bool{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			return nil, fmt.Errorf("event id is required")
		}
		if seen[id] {
			duplicates[id] = true
		}
		seen[id] = true
	}
	out := make([]string, 0, len(duplicates))
	for id := range duplicates {
		out = append(out, id)
	}
	sort.Strings(out)
	return out, nil
}

type adversarialApplyResult struct {
	OperationID string
	Succeeded   bool
}

func retrySet(results []adversarialApplyResult) ([]string, error) {
	seen := map[string]bool{}
	var retry []string
	for _, result := range results {
		id := strings.TrimSpace(result.OperationID)
		if id == "" {
			return nil, fmt.Errorf("operation id is required")
		}
		if seen[id] {
			return nil, fmt.Errorf("duplicate operation result %q", id)
		}
		seen[id] = true
		if !result.Succeeded {
			retry = append(retry, id)
		}
	}
	sort.Strings(retry)
	return retry, nil
}

// migrateMapping is an idempotent pure migration probe. It changes only the
// saved mapping; durable revision history and rollback remain runtime work.
func migrateMapping(binding Binding, fromVersion string, next MappingProfile) (Binding, bool, error) {
	if strings.TrimSpace(fromVersion) == "" || strings.TrimSpace(next.Version) == "" {
		return Binding{}, false, fmt.Errorf("migration versions are required")
	}
	if binding.Mapping.Version == next.Version {
		if !reflect.DeepEqual(binding.Mapping, next) {
			return Binding{}, false, fmt.Errorf("mapping version %q has different content", next.Version)
		}
		return binding, false, nil
	}
	if binding.Mapping.Version != fromVersion {
		return Binding{}, false, fmt.Errorf("mapping version %q does not match migration source %q", binding.Mapping.Version, fromVersion)
	}
	migrated, err := cloneValue(binding)
	if err != nil {
		return Binding{}, false, err
	}
	migrated.Mapping = next
	if err := ValidateBinding(migrated); err != nil {
		return Binding{}, false, fmt.Errorf("migrated binding: %w", err)
	}
	return migrated, true, nil
}
