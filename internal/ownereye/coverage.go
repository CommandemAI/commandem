package ownereye

// RenderSurfaceSpec names one read-only JSON input to the owner's-eye audit.
// This finite catalog is not an inventory of every endpoint read by every app.
// Consumer evidence and known omissions are recorded in
// the owners eye json coverage design note (internal).
type RenderSurfaceSpec struct {
	Name string
	Args []string
}

// RenderSurfaceSpecs preserves the original five audit inputs and includes the
// Week snapshot read by CommandemWeek.fetch in WeekView.swift. Each call owns its
// slices so a caller cannot silently alter the catalog for a later audit.
func RenderSurfaceSpecs() []RenderSurfaceSpec {
	return []RenderSurfaceSpec{
		{Name: "status", Args: []string{"status", "--json"}},
		{Name: "inbox", Args: []string{"inbox", "--no-prs", "--json"}},
		{Name: "queue", Args: []string{"queue", "--json"}},
		{Name: "activity", Args: []string{"activity", "-n", "500", "--json"}},
		{Name: "roadmap", Args: []string{"roadmap", "--json"}},
		{Name: "week", Args: []string{"week", "--json"}},
	}
}
