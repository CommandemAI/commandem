The attention bucket groups projects by whether they need you right now.
`rules.Bucket` (see `internal/rules/rules.go`) sorts each project into
attention, active, or idle based on failing checks, pending approvals, and
agent-planned state; see also docs/design-agent-builder.md section 3.1 for
how this maps into the outcome-optimizing template property.
