package main

// Mission-reference migration is intentionally owned by doctor rather than by
// ordinary readers. Legacy Project#N references remain readable, but rewriting
// them implicitly would make a read mutate append-only/session evidence. The
// explicit dry-run/apply boundary keeps the migration inspectable.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

type missionRefFinding struct {
	Project     string `json:"project"`
	Location    string `json:"location"`
	Ref         string `json:"ref"`
	Replacement string `json:"replacement,omitempty"`
	Error       string `json:"error,omitempty"`
}

type missionRefResolver struct {
	config   registry.ProjectConfig
	missions []registry.Mission
	loadErr  error
}

func missionResolvers(projects []registry.ProjectConfig) map[string]missionRefResolver {
	out := make(map[string]missionRefResolver, len(projects))
	for _, project := range projects {
		manifest, err := registry.LoadManifest(project.WorkingDir)
		resolver := missionRefResolver{config: project, loadErr: err}
		if err == nil {
			resolver.missions = manifest.Missions
		}
		out[project.Name] = resolver
	}
	return out
}

func resolveLegacyMissionRef(resolvers map[string]missionRefResolver, contextProject, raw string) (roadmap.MissionRef, int, registry.Mission, error) {
	ref, ok := roadmap.ParseRef(strings.TrimSpace(raw))
	if !ok || ref.ID != "" || ref.N < 1 {
		return roadmap.MissionRef{}, 0, registry.Mission{}, fmt.Errorf("not a legacy Mission reference")
	}
	if contextProject != "" && ref.Project != contextProject {
		return roadmap.MissionRef{}, 0, registry.Mission{}, fmt.Errorf("reference project %q does not match record project %q", ref.Project, contextProject)
	}
	resolver, ok := resolvers[ref.Project]
	if !ok {
		return roadmap.MissionRef{}, 0, registry.Mission{}, fmt.Errorf("project is not registered")
	}
	if resolver.loadErr != nil {
		return roadmap.MissionRef{}, 0, registry.Mission{}, fmt.Errorf("roadmap is unreadable: %v", resolver.loadErr)
	}
	canonical, ok := roadmap.CanonicalizeRef(ref.Project, ref.String(), resolver.missions)
	if !ok {
		return roadmap.MissionRef{}, 0, registry.Mission{}, fmt.Errorf("Mission %d does not resolve", ref.N)
	}
	index, _ := canonical.Resolve(resolver.missions)
	return canonical, index, resolver.missions[index], nil
}

func addMissionFinding(findings *[]missionRefFinding, resolvers map[string]missionRefResolver, project, location, raw string) (roadmap.MissionRef, int, registry.Mission, bool) {
	ref, ok := roadmap.ParseRef(strings.TrimSpace(raw))
	if !ok || ref.ID != "" {
		return roadmap.MissionRef{}, 0, registry.Mission{}, false
	}
	canonical, index, mission, err := resolveLegacyMissionRef(resolvers, project, raw)
	finding := missionRefFinding{Project: project, Location: location, Ref: raw}
	if err != nil {
		finding.Error = err.Error()
	} else {
		finding.Replacement = canonical.String()
	}
	*findings = append(*findings, finding)
	return canonical, index, mission, err == nil
}

func auditMissionRefs(projects []registry.ProjectConfig, apply bool) ([]missionRefFinding, int, error) {
	resolvers := missionResolvers(projects)
	findings := []missionRefFinding{}
	applied := 0
	if n, err := auditRoadmapDependencyRefs(projects, resolvers, apply, &findings); err != nil {
		return findings, applied, err
	} else {
		applied += n
	}
	if n, err := auditAnchorMissionRefs(resolvers, apply, &findings); err != nil {
		return findings, applied, err
	} else {
		applied += n
	}
	if n, err := auditWeekMissionRefs(resolvers, apply, &findings); err != nil {
		return findings, applied, err
	} else {
		applied += n
	}
	if n, err := auditGateMissionRefs(resolvers, apply, &findings); err != nil {
		return findings, applied, err
	} else {
		applied += n
	}
	sort.Slice(findings, func(i, j int) bool { return findings[i].Location < findings[j].Location })
	return findings, applied, nil
}

// auditRoadmapDependencyRefs keeps the dependency writer boundary honest.
// Durable references to projects absent from this machine are intentionally
// accepted (Plan surfaces them as unresolved); refs into a locally registered
// project must resolve, and legacy Project#N entries can be explicitly migrated.
func auditRoadmapDependencyRefs(projects []registry.ProjectConfig, resolvers map[string]missionRefResolver, apply bool, findings *[]missionRefFinding) (int, error) {
	applied := 0
	for _, project := range projects {
		release := func() {}
		if apply {
			var err error
			release, err = registry.LockRoadmap(project.WorkingDir)
			if err != nil {
				return applied, fmt.Errorf("lock %s roadmap: %w", project.Name, err)
			}
		}
		manifest, err := registry.LoadManifest(project.WorkingDir)
		if err != nil {
			release()
			continue
		}
		changed := false
		for missionIndex := range manifest.Missions {
			mission := &manifest.Missions[missionIndex]
			for dependencyIndex, raw := range mission.DependsOn {
				location := fmt.Sprintf("%s:/mission/%d/depends_on/%d", registry.ManifestPath(project.WorkingDir), missionIndex, dependencyIndex)
				ref, ok := roadmap.ParseRef(strings.TrimSpace(raw))
				if !ok {
					*findings = append(*findings, missionRefFinding{Project: project.Name, Location: location, Ref: raw, Error: "invalid Mission reference"})
					continue
				}
				target, locallyRegistered := resolvers[ref.Project]
				if !locallyRegistered {
					if ref.ID == "" {
						*findings = append(*findings, missionRefFinding{Project: project.Name, Location: location, Ref: raw, Error: "legacy reference cannot be canonicalized because the target project is not registered"})
					}
					continue
				}
				if target.loadErr != nil {
					*findings = append(*findings, missionRefFinding{Project: project.Name, Location: location, Ref: raw, Error: fmt.Sprintf("target roadmap is unreadable: %v", target.loadErr)})
					continue
				}
				if ref.ID != "" {
					if _, ok := ref.Resolve(target.missions); !ok {
						*findings = append(*findings, missionRefFinding{Project: project.Name, Location: location, Ref: raw, Error: "target Mission does not resolve"})
					}
					continue
				}
				canonical, ok := roadmap.CanonicalizeRef(ref.Project, ref.String(), target.missions)
				finding := missionRefFinding{Project: project.Name, Location: location, Ref: raw}
				if !ok {
					finding.Error = fmt.Sprintf("Mission %d does not resolve", ref.N)
					*findings = append(*findings, finding)
					continue
				}
				finding.Replacement = canonical.String()
				*findings = append(*findings, finding)
				if apply {
					mission.DependsOn[dependencyIndex] = canonical.String()
					changed = true
					applied++
				}
			}
		}
		if changed {
			if err := registry.WriteMissions(project.WorkingDir, manifest.Missions); err != nil {
				release()
				return applied, fmt.Errorf("write %s roadmap dependencies: %w", project.Name, err)
			}
		}
		release()
	}
	return applied, nil
}

func auditAnchorMissionRefs(resolvers map[string]missionRefResolver, apply bool, findings *[]missionRefFinding) (int, error) {
	path := support.Path("session_anchors.jsonl")
	changed := 0
	run := func() error {
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		lines := bytes.Split(data, []byte("\n"))
		for i, line := range lines {
			if len(bytes.TrimSpace(line)) == 0 {
				continue
			}
			var record map[string]any
			if json.Unmarshal(line, &record) != nil {
				continue // append-only readers deliberately tolerate torn lines
			}
			project, _ := record["project"].(string)
			raw, _ := record["mission_ref"].(string)
			if raw == "" {
				raw, _ = record["phase_ref"].(string)
			}
			canonical, _, _, ok := addMissionFinding(findings, resolvers, project, fmt.Sprintf("%s:%d", path, i+1), raw)
			if !ok || !apply {
				continue
			}
			record["mission_ref"] = canonical.String()
			delete(record, "phase_ref")
			encoded, marshalErr := json.Marshal(record)
			if marshalErr != nil {
				return marshalErr
			}
			lines[i] = encoded
			changed++
		}
		if apply && changed > 0 {
			return store.WriteAtomic(path, bytes.Join(lines, []byte("\n")), 0o644)
		}
		return nil
	}
	if apply {
		if err := store.WithLock(path, run); err != nil {
			return 0, err
		}
	} else if err := run(); err != nil {
		return 0, err
	}
	return changed, nil
}

func auditWeekMissionRefs(resolvers map[string]missionRefResolver, apply bool, findings *[]missionRefFinding) (int, error) {
	changed := 0
	run := func() error {
		paths, err := filepath.Glob(support.Path(filepath.Join("weeks", "*.json")))
		if err != nil {
			return err
		}
		for _, path := range paths {
			data, readErr := os.ReadFile(path)
			if readErr != nil {
				return readErr
			}
			var document map[string]any
			if json.Unmarshal(data, &document) != nil {
				continue
			}
			items, _ := document["committed"].([]any)
			fileChanged := false
			for i, value := range items {
				item, _ := value.(map[string]any)
				project, _ := item["project"].(string)
				raw, _ := item["ref"].(string)
				canonical, index, mission, ok := addMissionFinding(findings, resolvers, project, fmt.Sprintf("%s:/committed/%d/ref", path, i), raw)
				if !ok || !apply {
					continue
				}
				item["ref"] = canonical.String()
				item["mission"] = index + 1
				item["title"] = mission.Title
				fileChanged = true
				changed++
			}
			if fileChanged {
				encoded, marshalErr := json.MarshalIndent(document, "", "  ")
				if marshalErr != nil {
					return marshalErr
				}
				if err := store.WriteAtomic(path, append(encoded, '\n'), 0o600); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if apply {
		if err := store.WithLock(support.Path("weeks.lock"), run); err != nil {
			return 0, err
		}
	} else if err := run(); err != nil {
		return 0, err
	}
	return changed, nil
}

func auditGateMissionRefs(resolvers map[string]missionRefResolver, apply bool, findings *[]missionRefFinding) (int, error) {
	changed := 0
	for _, resolver := range resolvers {
		paths, err := filepath.Glob(filepath.Join(resolver.config.WorkingDir, filepath.FromSlash(gatecontract.ProjectGateDirectory), "*.json"))
		if err != nil {
			return changed, err
		}
		for _, path := range paths {
			n, err := auditGateMissionRef(path, resolvers, apply, findings)
			if err != nil {
				return changed, err
			}
			changed += n
		}
	}
	return changed, nil
}

func auditGateMissionRef(path string, resolvers map[string]missionRefResolver, apply bool, findings *[]missionRefFinding) (int, error) {
	changed := 0
	run := func() error {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		contract, err := gatecontract.DecodeContract(data)
		if err != nil || contract.MissionRef == "" {
			return nil
		}
		canonical, _, _, ok := addMissionFinding(findings, resolvers, contract.Project, path+":/mission_ref", contract.MissionRef)
		if !ok || !apply {
			return nil
		}
		contract.MissionRef = canonical.String()
		contract, err = contract.WithRevision()
		if err != nil {
			return err
		}
		var document map[string]any
		if err := json.Unmarshal(data, &document); err != nil {
			return err
		}
		document["mission_ref"] = contract.MissionRef
		document["revision"] = contract.Revision
		if contract.Preflight == nil {
			delete(document, "preflight")
		}
		encoded, err := json.MarshalIndent(document, "", "  ")
		if err != nil {
			return err
		}
		perm := os.FileMode(0o644)
		if info, statErr := os.Stat(path); statErr == nil {
			perm = info.Mode().Perm()
		}
		if err := store.WriteAtomic(path, append(encoded, '\n'), perm); err != nil {
			return err
		}
		changed = 1
		return nil
	}
	if apply {
		if err := store.WithLock(path, run); err != nil {
			return 0, err
		}
	} else if err := run(); err != nil {
		return 0, err
	}
	return changed, nil
}

func cmdDoctorMissions(apply, asJSON bool) int {
	projects, invalid, err := registry.LoadFromCollect(registry.Dir())
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: load registry: %v\n", err)
		return 1
	}
	findings, applied, err := auditMissionRefs(projects, apply)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: audit Mission references: %v\n", err)
		return 1
	}
	unresolved := 0
	for _, finding := range findings {
		if finding.Error != "" {
			unresolved++
		}
	}
	if asJSON {
		return emitDoctorMissionsJSON(findings, applied, len(invalid), unresolved, apply)
	}
	if len(findings) == 0 {
		fmt.Println("commandem: Mission references are durable and locally resolvable; no migration needed.")
		return 0
	}
	fmt.Printf("commandem: %d Mission reference issue(s) found; %d migratable, %d unresolved.\n", len(findings), len(findings)-unresolved, unresolved)
	for _, finding := range findings {
		if finding.Error != "" {
			fmt.Printf("[x] %s  %s  (%s)\n", finding.Location, finding.Ref, finding.Error)
		} else {
			fmt.Printf("[!] %s  %s -> %s\n", finding.Location, finding.Ref, finding.Replacement)
		}
	}
	if apply {
		fmt.Printf("applied %d Mission reference migration(s).\n", applied)
	} else {
		fmt.Println("Dry run only. Re-run `commandem doctor --missions --apply` to write these migrations.")
	}
	if unresolved > 0 || len(invalid) > 0 || (!apply && len(findings) > 0) {
		return 1
	}
	return 0
}

func emitDoctorMissionsJSON(findings []missionRefFinding, applied, invalid, unresolved int, apply bool) int {
	out := map[string]any{
		"mode": "missions", "apply": apply, "found": len(findings), "applied": applied,
		"unresolved": unresolved, "invalid_registry_files": invalid, "findings": findings,
	}
	data, _ := json.MarshalIndent(out, "", "  ")
	fmt.Println(string(data))
	if unresolved > 0 || invalid > 0 || (!apply && len(findings) > 0) {
		return 1
	}
	return 0
}

func legacyMissionRefsForProject(project registry.ProjectConfig) ([]missionRefFinding, error) {
	findings, _, err := auditMissionRefs([]registry.ProjectConfig{project}, false)
	if err != nil {
		return nil, err
	}
	filtered := findings[:0]
	for _, finding := range findings {
		if finding.Project == project.Name {
			filtered = append(filtered, finding)
		}
	}
	return filtered, nil
}
