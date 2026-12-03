package main

import "github.com/CommandemAI/commandem/internal/registry"

// swarmAssignmentMissionRefs links a project board only when all its initial
// assignments used the same verified Mission. Other projects are independent.
func swarmAssignmentMissionRefs(assignments []projectAssignment, options map[int]acrossRunOpts) map[string]string {
	refs := make(map[string]string)
	projects := make(map[string]registry.ProjectConfig)
	for i, assignment := range assignments {
		project := assignment.proj
		ref := options[i+1].missionRef
		if first, seen := refs[project.Name]; seen {
			if first != ref || projects[project.Name].WorkingDir != project.WorkingDir {
				refs[project.Name] = ""
			}
			continue
		}
		refs[project.Name] = ref
		projects[project.Name] = project
	}
	for name, ref := range refs {
		if !swarmCanonicalMissionRef(projects[name], ref) {
			delete(refs, name)
		}
	}
	return refs
}

func swarmCanonicalMissionRef(project registry.ProjectConfig, ref string) bool {
	if ref == "" {
		return false
	}
	canonical, err := resolveMissionRefFlag(ref, project.Name, project.WorkingDir)
	return err == nil && canonical == ref
}
